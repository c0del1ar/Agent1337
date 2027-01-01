package main

// Turn 3 corrective regression tests: revision-aware catalog writes,
// active custom model validity, tolerant legacy catalog failure/recovery,
// runtime fail-closed route resolution, and consistent model/verification
// semantics.

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"agent1337/internal/providerapi"
	"agent1337/internal/store"
)

func rawCatalogSettings(t *testing.T, app *App, rawList, activeID string) {
	t.Helper()
	set := map[string]string{
		providerapi.SettingCustomProviders: marshalSetting(rawList),
		providerapi.SettingCustomActive:    marshalSetting(activeID),
	}
	if err := app.db.ApplySettings(app.ctx, set, nil); err != nil {
		t.Fatalf("write raw catalog: %v", err)
	}
}

func storedCustomProviders(t *testing.T, app *App) []providerapi.CustomProvider {
	t.Helper()
	settings, err := app.db.AllSettings(app.ctx)
	if err != nil {
		t.Fatalf("AllSettings: %v", err)
	}
	return providerapi.InspectCustomProviders(settings[providerapi.SettingCustomProviders]).Providers
}

func storedCustomActiveID(t *testing.T, app *App) string {
	t.Helper()
	settings, err := app.db.AllSettings(app.ctx)
	if err != nil {
		t.Fatalf("AllSettings: %v", err)
	}
	return strings.TrimSpace(unquoteSetting(settings[providerapi.SettingCustomActive]))
}

func TestCustomProviderCatalogRevisionRejectsStaleWrites(t *testing.T) {
	app := newWorkspaceTestApp(t)
	srvA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"m1"}]}`))
	}))
	t.Cleanup(srvA.Close)
	srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"m2"}]}`))
	}))
	t.Cleanup(srvB.Close)

	view1, err := app.CustomProvidersList()
	if err != nil || view1.Revision == "" {
		t.Fatalf("initial view revision missing: %+v err=%v", view1, err)
	}
	if _, err := app.CustomProvidersSaveWithRevision(CustomProvidersSaveRequest{
		Providers: []providerapi.CustomProvider{{
			Name: "A", BaseURL: srvA.URL + "/v1", APIKey: "CANARY-A-KEY-1111", Model: "m1",
		}},
		ExpectedRevision: view1.Revision,
	}); err != nil {
		t.Fatalf("save A: %v", err)
	}
	viewA, _ := app.CustomProvidersList()
	if viewA.Revision == "" || viewA.Revision == view1.Revision {
		t.Fatalf("revision did not change after save")
	}
	aID := viewA.List[0].ID

	// Another client adds B using the current revision.
	if _, err := app.CustomProvidersSaveWithRevision(CustomProvidersSaveRequest{
		Providers: append(append([]providerapi.CustomProvider(nil), viewA.List...), providerapi.CustomProvider{
			Name: "B", BaseURL: srvB.URL + "/v1", APIKey: "CANARY-B-KEY-2222", Model: "m2",
		}),
		ExpectedRevision: viewA.Revision,
	}); err != nil {
		t.Fatalf("save A+B: %v", err)
	}
	viewAB, _ := app.CustomProvidersList()
	if len(viewAB.List) != 2 {
		t.Fatalf("expected two providers, got %+v", viewAB.List)
	}

	// Stale snapshot A (before B was added) must not delete B.
	_, err = app.CustomProvidersSaveWithRevision(CustomProvidersSaveRequest{
		Providers:        viewA.List,
		ExpectedRevision: viewA.Revision,
	})
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "changed since it was loaded") {
		t.Fatalf("stale add/remove save must be rejected, got %v", err)
	}
	if got := storedCustomProviders(t, app); len(got) != 2 {
		t.Fatalf("stale save altered catalog: %+v", got)
	}

	// Another client removes B.
	var remaining []providerapi.CustomProvider
	for _, p := range viewAB.List {
		if p.ID != aID {
			continue
		}
		remaining = append(remaining, p)
	}
	viewAfterRemove, err := app.CustomProvidersSaveWithRevision(CustomProvidersSaveRequest{
		Providers:        remaining,
		ExpectedRevision: viewAB.Revision,
	})
	if err != nil || len(viewAfterRemove.List) != 1 {
		t.Fatalf("remove B: view=%+v err=%v", viewAfterRemove, err)
	}

	// Stale snapshot A+B (before B removal) must not resurrect B.
	_, err = app.CustomProvidersSaveWithRevision(CustomProvidersSaveRequest{
		Providers:        viewAB.List,
		ExpectedRevision: viewAB.Revision,
	})
	if err == nil {
		t.Fatal("stale save after removal must be rejected")
	}
	if got := storedCustomProviders(t, app); len(got) != 1 || got[0].ID != aID {
		t.Fatalf("stale save resurrected/removed providers: %+v", got)
	}

	// A newer credential update must not be overwritten by a stale masked edit.
	viewOldCred, _ := app.CustomProvidersList()
	updatedCred := append([]providerapi.CustomProvider(nil), viewOldCred.List...)
	updatedCred[0].APIKey = "CANARY-A-KEY-NEW-3333"
	viewNewCred, err := app.CustomProvidersSaveWithRevision(CustomProvidersSaveRequest{
		Providers:        updatedCred,
		ExpectedRevision: viewOldCred.Revision,
	})
	if err != nil {
		t.Fatalf("credential update: %v", err)
	}
	_, err = app.CustomProvidersSaveWithRevision(CustomProvidersSaveRequest{
		Providers:        viewOldCred.List, // masked old key
		ExpectedRevision: viewOldCred.Revision,
	})
	if err == nil {
		t.Fatal("stale credential edit must be rejected")
	}
	gotA := storedCustomProviders(t, app)[0]
	if gotA.APIKey != "CANARY-A-KEY-NEW-3333" {
		t.Fatalf("stale edit changed newer credential")
	}

	// Missing revision is always rejected.
	if _, err := app.CustomProvidersSaveWithRevision(CustomProvidersSaveRequest{
		Providers: viewNewCred.List,
	}); err == nil {
		t.Fatal("missing revision must be rejected")
	}

	// Recovery: reload revision and retry succeeds.
	viewRecovered, _ := app.CustomProvidersList()
	renamed := append([]providerapi.CustomProvider(nil), viewRecovered.List...)
	renamed[0].Name = "A renamed"
	if _, err := app.CustomProvidersSaveWithRevision(CustomProvidersSaveRequest{
		Providers:        renamed,
		ExpectedRevision: viewRecovered.Revision,
	}); err != nil {
		t.Fatalf("recovery save failed: %v", err)
	}
	if got := storedCustomProviders(t, app)[0]; got.Name != "A renamed" {
		t.Fatalf("recovery save not applied: %+v", got)
	}
}

func TestActiveCustomProviderModelCannotBeCleared(t *testing.T) {
	app := newWorkspaceTestApp(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"m1"},{"id":"m2"}]}`))
	}))
	t.Cleanup(srv.Close)
	saved, err := app.CustomProvidersSave([]providerapi.CustomProvider{
		{Name: "Active", BaseURL: srv.URL + "/v1", APIKey: "canary-active-key", Model: "m1"},
		{Name: "Inactive", BaseURL: srv.URL + "/v1", APIKey: "canary-inactive-key", Model: ""},
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	activeID := ""
	for _, p := range saved.List {
		if p.Name == "Active" {
			activeID = p.ID
		}
	}
	if res, err := app.CustomProviderActivate(activeID, ProviderActivationOptions{}); err != nil || res.Outcome != "activated" {
		t.Fatalf("activate: outcome=%q err=%v", res.Outcome, err)
	}
	view, _ := app.CustomProvidersList()

	clearing := append([]providerapi.CustomProvider(nil), view.List...)
	for i := range clearing {
		if clearing[i].ID == activeID {
			clearing[i].Model = ""
		}
	}
	if _, err := app.CustomProvidersSaveWithRevision(CustomProvidersSaveRequest{
		Providers: clearing, ExpectedRevision: view.Revision,
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "requires a model") {
		t.Fatalf("clearing active model must fail, got %v", err)
	}
	if got := storedCustomProviders(t, app); got[0].Model != "m1" {
		t.Fatalf("failed clear changed stored active model: %+v", got)
	}

	whitespace := append([]providerapi.CustomProvider(nil), view.List...)
	for i := range whitespace {
		if whitespace[i].ID == activeID {
			whitespace[i].Model = "   "
		}
	}
	if _, err := app.CustomProvidersSaveWithRevision(CustomProvidersSaveRequest{
		Providers: whitespace, ExpectedRevision: view.Revision,
	}); err == nil {
		t.Fatal("whitespace-only active model must be rejected")
	}

	// Inactive provider remains allowed to be model-less.
	editInactive := append([]providerapi.CustomProvider(nil), view.List...)
	for i := range editInactive {
		if editInactive[i].ID != activeID {
			editInactive[i].Name = "Inactive renamed"
			editInactive[i].Model = "   "
		}
	}
	if _, err := app.CustomProvidersSaveWithRevision(CustomProvidersSaveRequest{
		Providers: editInactive, ExpectedRevision: view.Revision,
	}); err != nil {
		t.Fatalf("inactive model-less edit should be allowed: %v", err)
	}

	// Valid replacement persists and clears stale verification.
	view2, _ := app.CustomProvidersList()
	replace := append([]providerapi.CustomProvider(nil), view2.List...)
	for i := range replace {
		if replace[i].ID == activeID {
			replace[i].Model = "m2"
		}
	}
	if _, err := app.CustomProvidersSaveWithRevision(CustomProvidersSaveRequest{
		Providers: replace, ExpectedRevision: view2.Revision,
	}); err != nil {
		t.Fatalf("valid active model replacement: %v", err)
	}
	info, err := app.ProviderGet()
	if err != nil {
		t.Fatalf("ProviderGet: %v", err)
	}
	if info.Model != "m2" || info.Verification != providerapi.VerificationNotChecked {
		t.Fatalf("replacement model/verification mismatch: %+v", info)
	}
}

func TestLegacyActiveCustomMissingModelRecovery(t *testing.T) {
	app := newWorkspaceTestApp(t)
	raw := `[{"id":"cp_legacy","name":"Legacy","baseUrl":"http://127.0.0.1:1/v1","apiKey":"","model":""}]`
	rawCatalogSettings(t, app, raw, "cp_legacy")

	info, err := app.ProviderGet()
	if err != nil {
		t.Fatalf("ProviderGet legacy: %v", err)
	}
	if !info.Custom || info.Model != "" || info.Verification != providerapi.VerificationModelUnavailable {
		t.Fatalf("legacy active missing model status mismatch: %+v", info)
	}

	view, _ := app.CustomProvidersList()
	repaired := append([]providerapi.CustomProvider(nil), view.List...)
	repaired[0].Model = "manual-model"
	if _, err := app.CustomProvidersSaveWithRevision(CustomProvidersSaveRequest{
		Providers: repaired, ExpectedRevision: view.Revision,
	}); err != nil {
		t.Fatalf("repair legacy active model: %v", err)
	}
	info, err = app.ProviderGet()
	if err != nil || info.Model != "manual-model" {
		t.Fatalf("repaired ProviderGet: %+v err=%v", info, err)
	}

	// Removal of the legacy active provider remains possible.
	rawCatalogSettings(t, app, raw, "cp_legacy")
	view2, _ := app.CustomProvidersList()
	removed, err := app.CustomProvidersSaveWithRevision(CustomProvidersSaveRequest{
		Providers: []providerapi.CustomProvider{}, ExpectedRevision: view2.Revision,
	})
	if err != nil {
		t.Fatalf("remove legacy active provider: %v", err)
	}
	if removed.Active != "" || storedCustomActiveID(t, app) != "" {
		t.Fatalf("removing active provider did not clear active setting")
	}
}

func TestLegacyInvalidActiveConfigFailsClosedWithoutOutbound(t *testing.T) {
	app, _, _ := newLeakTestApp(t)
	var managedHits, legacyHits atomic.Int32
	managed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		managedHits.Add(1)
		_, _ = w.Write([]byte(`{"id":"acct","credit_balance":1}`))
	}))
	t.Cleanup(managed.Close)
	legacy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		legacyHits.Add(1)
		_, _ = w.Write([]byte(`{"data":[{"id":"m1"}]}`))
	}))
	t.Cleanup(legacy.Close)
	t.Setenv("AGENT1337_API_BASE_URL", managed.URL+"/v1")
	t.Setenv("AGENT1337_API_KEY", "")
	saveManagedCredentialsForTest(t, app, "CANARY-MANAGED-4444", "m1")

	const legacyKey = "CANARY-LEGACY-KEY-7777"
	raw := fmt.Sprintf(`[{"id":"cp_legacy","name":"Legacy","baseUrl":%q,"apiKey":%q,"model":"m1"}]`,
		legacy.URL+"/v1?token=secret", legacyKey)
	rawCatalogSettings(t, app, raw, "cp_legacy")

	view, err := app.CustomProvidersList()
	if err != nil {
		t.Fatalf("CustomProvidersList: %v", err)
	}
	if view.Revision == "" || view.Active != "cp_legacy" || len(view.Issues) != 1 || view.ActiveError == "" {
		t.Fatalf("invalid catalog view mismatch: %+v", view)
	}
	issue := view.Issues[0]
	if strings.Contains(issue.Error+issue.BaseURL, "token=secret") || strings.Contains(issue.Error+issue.BaseURL, legacyKey) {
		t.Fatalf("issue metadata leaked URL query or key: %+v", issue)
	}

	if _, err := app.ProviderGet(); err == nil || !strings.Contains(strings.ToLower(err.Error()), "repair or deactivate") {
		t.Fatalf("ProviderGet must fail closed with config error, got %v", err)
	}
	res := app.ProviderTest()
	if res.Ok || res.FailureKind != string(providerapi.FailureConfiguration) || res.Verification != providerapi.VerificationConfigurationError {
		t.Fatalf("ProviderTest must fail closed without outbound: %+v", res)
	}
	if _, err := app.ProviderModels(); err == nil {
		t.Fatal("ProviderModels must fail closed")
	}
	if _, err := app.ProviderSetModel("m1"); err == nil {
		t.Fatal("ProviderSetModel must fail closed")
	}
	if _, err := app.ProviderBalance(); err == nil {
		t.Fatal("ProviderBalance must fail closed")
	}
	act, err := app.CustomProviderActivate("cp_legacy", ProviderActivationOptions{})
	if err != nil || act.Outcome != "blocked" || act.FailureKind != string(providerapi.FailureConfiguration) {
		t.Fatalf("activation of invalid entry must block: outcome=%q kind=%q err=%v", act.Outcome, act.FailureKind, err)
	}
	if managedHits.Load() != 0 || legacyHits.Load() != 0 {
		t.Fatalf("invalid active config triggered outbound requests: managed=%d legacy=%d", managedHits.Load(), legacyHits.Load())
	}

	// Explicit repair drops invalid entries and clears invalid active state.
	repaired, err := app.CustomProvidersSaveWithRevision(CustomProvidersSaveRequest{
		Providers:        []providerapi.CustomProvider{},
		ExpectedRevision: view.Revision,
		DropInvalid:      true,
	})
	if err != nil {
		t.Fatalf("repair catalog: %v", err)
	}
	if len(repaired.Issues) != 0 || repaired.Active != "" || repaired.ActiveError != "" {
		t.Fatalf("repair did not clear invalid catalog state: %+v", repaired)
	}
	info, err := app.ProviderGet()
	if err != nil || info.Custom {
		t.Fatalf("managed route should work after repair: %+v err=%v", info, err)
	}
}

func TestInvalidInactiveEntryPreservedAlongsideValidActive(t *testing.T) {
	app := newWorkspaceTestApp(t)
	var validHits atomic.Int32
	valid := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		validHits.Add(1)
		_, _ = w.Write([]byte(`{"data":[{"id":"m1"},{"id":"m2"}]}`))
	}))
	t.Cleanup(valid.Close)
	raw := fmt.Sprintf(`[{"id":"cp_bad","name":"Bad","baseUrl":%q,"apiKey":"bad-key","model":"x"},`+
		`{"id":"cp_good","name":"Good","baseUrl":%q,"apiKey":"good-key","model":"m1"}]`,
		"http://user:pass@127.0.0.1:1/v1", valid.URL+"/v1")
	rawCatalogSettings(t, app, raw, "cp_good")
	t.Setenv("AGENT1337_API_BASE_URL", "")

	info, err := app.ProviderGet()
	if err != nil || !info.Custom || info.CustomName != "Good" || info.Model != "m1" {
		t.Fatalf("valid active route should work despite invalid inactive entry: %+v err=%v", info, err)
	}
	res := app.ProviderTest()
	if !res.Ok || res.Verification != providerapi.VerificationEndpointVerified {
		t.Fatalf("valid active ProviderTest failed: %+v", res)
	}
	if _, err := app.ProviderSetModel("m2"); err != nil {
		t.Fatalf("ProviderSetModel with invalid inactive entry: %v", err)
	}
	settings, _ := app.db.AllSettings(app.ctx)
	rawAfterModel := settings[providerapi.SettingCustomProviders]
	if !strings.Contains(rawAfterModel, "cp_bad") {
		t.Fatalf("ProviderSetModel dropped invalid inactive entry")
	}
	view, _ := app.CustomProvidersList()
	if len(view.Issues) != 1 || len(view.List) != 1 {
		t.Fatalf("view issues/list mismatch: %+v", view)
	}
	// Editing the valid provider preserves the invalid raw entry.
	edit := append([]providerapi.CustomProvider(nil), view.List...)
	edit[0].Name = "Good renamed"
	view2, err := app.CustomProvidersSaveWithRevision(CustomProvidersSaveRequest{
		Providers: edit, ExpectedRevision: view.Revision,
	})
	if err != nil {
		t.Fatalf("edit valid provider: %v", err)
	}
	if len(view2.Issues) != 1 || len(view2.List) != 1 || view2.List[0].Name != "Good renamed" {
		t.Fatalf("edit did not preserve invalid entry: %+v", view2)
	}
	settings, _ = app.db.AllSettings(app.ctx)
	if !strings.Contains(settings[providerapi.SettingCustomProviders], "cp_bad") {
		t.Fatalf("save dropped invalid inactive entry")
	}
	if validHits.Load() == 0 {
		t.Fatal("valid active endpoint was not contacted")
	}
}

func TestMissingActiveCustomIDFailsClosedAndDeactivates(t *testing.T) {
	app := newWorkspaceTestApp(t)
	var managedHits atomic.Int32
	managed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		managedHits.Add(1)
		_, _ = w.Write([]byte(`{"data":[{"id":"m1"}]}`))
	}))
	t.Cleanup(managed.Close)
	t.Setenv("AGENT1337_API_BASE_URL", managed.URL+"/v1")
	saveManagedCredentialsForTest(t, app, "CANARY-MANAGED-5555", "m1")
	rawCatalogSettings(t, app, `[{"id":"cp_good","name":"Good","baseUrl":"http://127.0.0.1:1/v1","apiKey":"k","model":"m1"}]`, "cp_missing")

	view, err := app.CustomProvidersList()
	if err != nil || view.Active != "cp_missing" || !strings.Contains(strings.ToLower(view.ActiveError), "missing") {
		t.Fatalf("missing active view mismatch: %+v err=%v", view, err)
	}
	if _, err := app.ProviderGet(); err == nil || !strings.Contains(strings.ToLower(err.Error()), "missing") {
		t.Fatalf("ProviderGet missing active must fail closed, got %v", err)
	}
	if res := app.ProviderTest(); res.Ok || res.FailureKind != string(providerapi.FailureConfiguration) {
		t.Fatalf("ProviderTest missing active must fail closed: %+v", res)
	}
	if _, err := app.ProviderBalance(); err == nil {
		t.Fatal("ProviderBalance missing active must fail closed")
	}
	if managedHits.Load() != 0 {
		t.Fatalf("missing active ID caused outbound managed request")
	}
	// Deactivation is the safe recovery path.
	if err := app.CustomProviderDeactivate(); err != nil {
		t.Fatalf("deactivate: %v", err)
	}
	info, err := app.ProviderGet()
	if err != nil || info.Custom || !info.HasKey {
		t.Fatalf("managed route after deactivate: %+v err=%v", info, err)
	}
}

func TestPersistedManagedEndpointCollisionFailsClosed(t *testing.T) {
	app := newWorkspaceTestApp(t)
	var hits atomic.Int32
	managed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"data":[{"id":"m1"}]}`))
	}))
	t.Cleanup(managed.Close)
	t.Setenv("AGENT1337_API_BASE_URL", managed.URL+"/v1")
	saveManagedCredentialsForTest(t, app, "CANARY-MANAGED-6666", "m1")
	raw := fmt.Sprintf(`[{"id":"cp_collide","name":"Collide","baseUrl":%q,"apiKey":"CANARY-CUSTOM-COLLIDE","model":"m1"}]`, managed.URL+"/v1")
	rawCatalogSettings(t, app, raw, "cp_collide")

	if _, err := app.ProviderGet(); err == nil || !strings.Contains(strings.ToLower(err.Error()), "managed agent1337 developer api endpoint") {
		t.Fatalf("ProviderGet collision must fail closed, got %v", err)
	}
	if res := app.ProviderTest(); res.Ok || res.FailureKind != string(providerapi.FailureConfiguration) {
		t.Fatalf("ProviderTest collision must fail closed: %+v", res)
	}
	if _, err := app.ProviderModels(); err == nil {
		t.Fatal("ProviderModels collision must fail closed")
	}
	if _, err := app.ProviderBalance(); err == nil {
		t.Fatal("ProviderBalance collision must fail closed")
	}
	if hits.Load() != 0 {
		t.Fatalf("collision triggered outbound request")
	}
	view, _ := app.CustomProvidersList()
	if len(view.Issues) != 1 || !strings.Contains(strings.ToLower(view.Issues[0].Error), "managed agent1337 developer api endpoint") {
		t.Fatalf("collision not reported as issue: %+v", view)
	}
}

func TestMalformedCatalogRepairAndKeylessLegacyProvider(t *testing.T) {
	app := newWorkspaceTestApp(t)
	// Malformed JSON catalog with explicit active setting fails closed.
	if err := app.db.ApplySettings(app.ctx, map[string]string{
		providerapi.SettingCustomProviders: marshalSetting("{not-json"),
		providerapi.SettingCustomActive:    marshalSetting("cp_old"),
	}, nil); err != nil {
		t.Fatal(err)
	}
	view, err := app.CustomProvidersList()
	if err != nil || len(view.Issues) == 0 || !strings.Contains(strings.ToLower(view.ActiveError), "malformed") {
		t.Fatalf("malformed view mismatch: %+v err=%v", view, err)
	}
	if _, err := app.ProviderGet(); err == nil {
		t.Fatal("malformed active catalog must fail closed")
	}
	if _, err := app.CustomProvidersSaveWithRevision(CustomProvidersSaveRequest{
		ExpectedRevision: view.Revision,
	}); err == nil {
		t.Fatal("ordinary save must not replace malformed data")
	}
	after, err := app.CustomProvidersList()
	if err != nil || after.Revision != view.Revision || len(after.Issues) == 0 {
		t.Fatalf("rejected save changed malformed catalog: %+v err=%v", after, err)
	}
	if _, err := app.CustomProvidersSaveWithRevision(CustomProvidersSaveRequest{
		Providers:        []providerapi.CustomProvider{},
		ExpectedRevision: view.Revision,
		DropInvalid:      true,
	}); err != nil {
		t.Fatalf("repair malformed catalog: %v", err)
	}

	// Valid keyless local legacy persisted provider still works.
	keylessSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Errorf("keyless provider received Authorization header")
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"llama"}]}`))
	}))
	t.Cleanup(keylessSrv.Close)
	raw := fmt.Sprintf(`[{"id":"cp_local","name":"Local","baseUrl":%q,"apiKey":"","model":"llama"}]`, keylessSrv.URL+"/v1")
	rawCatalogSettings(t, app, raw, "cp_local")
	info, err := app.ProviderGet()
	if err != nil || !info.Custom || info.HasKey || info.Model != "llama" {
		t.Fatalf("keyless legacy provider failed: %+v err=%v", info, err)
	}
	if res := app.ProviderTest(); !res.Ok {
		t.Fatalf("keyless legacy provider test failed: %+v", res)
	}
}

func TestModelDiscoveryAndVerificationConsistency(t *testing.T) {
	// providerapi unit filtering.
	if _, err := providerapi.PickModel(nil); err == nil {
		t.Fatal("empty discovery list must fail PickModel")
	}
	models := []providerapi.ModelInfo{{ID: ""}, {ID: "   "}, {ID: " m1 "}, {ID: "m2"}}
	picked, err := providerapi.PickModel(models)
	if err != nil || picked != "m1" {
		t.Fatalf("PickModel invalid-first selection = %q err=%v", picked, err)
	}
	if ids := providerapi.ModelIDs(models); len(ids) != 2 || ids[0] != "m1" || ids[1] != "m2" {
		t.Fatalf("ModelIDs filtering = %v", ids)
	}
	if providerapi.ContainsModel(models, "") || providerapi.ContainsModel(models, "   ") || !providerapi.ContainsModel(models, "m1") {
		t.Fatalf("ContainsModel filtering mismatch")
	}

	t.Run("empty discovery and empty model are model_unavailable consistently", func(t *testing.T) {
		app := newWorkspaceTestApp(t)
		srv := newJSONModelServer(t, nil, `{"data":[{"id":"m1"},{"id":"m2"}]}`)
		raw := fmt.Sprintf(`[{"id":"cp1","name":"Local","baseUrl":%q,"apiKey":"k","model":""}]`, srv.URL+"/v1")
		rawCatalogSettings(t, app, raw, "cp1")
		info, err := app.ProviderGet()
		if err != nil || info.Verification != providerapi.VerificationModelUnavailable {
			t.Fatalf("empty active model ProviderGet: %+v err=%v", info, err)
		}
		res := app.ProviderTest()
		if res.Ok || res.FailureKind != string(providerapi.FailureModelUnavailable) || res.Verification != providerapi.VerificationModelUnavailable {
			t.Fatalf("empty active model ProviderTest must fail model_unavailable: %+v", res)
		}
		info, _ = app.ProviderGet()
		if info.Verification != providerapi.VerificationModelUnavailable {
			t.Fatalf("ProviderGet after failed ProviderTest mismatch: %+v", info)
		}
		ids, err := app.ProviderModels()
		if err != nil || len(ids) != 2 {
			t.Fatalf("ProviderModels discovery list: ids=%v err=%v", ids, err)
		}
		info, _ = app.ProviderGet()
		if info.Verification != providerapi.VerificationModelUnavailable {
			t.Fatalf("ProviderModels must not mark empty model endpoint_verified: %+v", info)
		}
	})

	t.Run("empty discovery list marks active test/models model_unavailable", func(t *testing.T) {
		app := newWorkspaceTestApp(t)
		srv := newJSONModelServer(t, nil, `{"data":[]}`)
		raw := fmt.Sprintf(`[{"id":"cp1","name":"Empty","baseUrl":%q,"apiKey":"k","model":"m1"}]`, srv.URL+"/v1")
		rawCatalogSettings(t, app, raw, "cp1")
		res := app.ProviderTest()
		if res.Ok || res.FailureKind != string(providerapi.FailureModelUnavailable) || res.Verification != providerapi.VerificationModelUnavailable {
			t.Fatalf("empty discovery ProviderTest mismatch: %+v", res)
		}
		ids, err := app.ProviderModels()
		if err != nil || len(ids) != 0 {
			t.Fatalf("empty discovery ProviderModels: ids=%v err=%v", ids, err)
		}
		info, _ := app.ProviderGet()
		if info.Verification != providerapi.VerificationModelUnavailable {
			t.Fatalf("empty discovery ProviderGet mismatch: %+v", info)
		}
	})

	t.Run("empty discovery list blocks activation and test", func(t *testing.T) {
		app := newWorkspaceTestApp(t)
		srv := newJSONModelServer(t, nil, `{"data":[]}`)
		saved, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
			Name: "Empty", BaseURL: srv.URL + "/v1", APIKey: "k", Model: "",
		}})
		if err != nil {
			t.Fatal(err)
		}
		act, err := app.CustomProviderActivate(saved.List[0].ID, ProviderActivationOptions{})
		if err != nil || act.Outcome != "blocked" || act.FailureKind != string(providerapi.FailureModelUnavailable) {
			t.Fatalf("empty discovery activation: outcome=%q kind=%q err=%v", act.Outcome, act.FailureKind, err)
		}
	})

	t.Run("failed attempted selection preserves previous valid verification", func(t *testing.T) {
		app := newWorkspaceTestApp(t)
		srv := newJSONModelServer(t, nil, `{"data":[{"id":"m1"},{"id":"m2"}]}`)
		saved, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
			Name: "Local", BaseURL: srv.URL + "/v1", APIKey: "k", Model: "m1",
		}})
		if err != nil {
			t.Fatal(err)
		}
		act, err := app.CustomProviderActivate(saved.List[0].ID, ProviderActivationOptions{})
		if err != nil || act.Outcome != "activated" || act.Verification != providerapi.VerificationEndpointVerified {
			t.Fatalf("activate: %+v err=%v", act, err)
		}
		if _, err := app.ProviderSetModel("m_rogue"); err == nil {
			t.Fatal("unknown model must be rejected")
		}
		if _, err := app.ProviderSetModel("   "); err == nil {
			t.Fatal("whitespace model must be rejected")
		}
		info, err := app.ProviderGet()
		if err != nil || info.Model != "m1" || info.Verification != providerapi.VerificationEndpointVerified {
			t.Fatalf("rejected alternate selection corrupted previous model verification: %+v err=%v", info, err)
		}
	})

	t.Run("missing selected model is model_unavailable", func(t *testing.T) {
		app := newWorkspaceTestApp(t)
		srv := newJSONModelServer(t, nil, `{"data":[{"id":"m1"}]}`)
		raw := fmt.Sprintf(`[{"id":"cp1","name":"Local","baseUrl":%q,"apiKey":"k","model":"m_missing"}]`, srv.URL+"/v1")
		rawCatalogSettings(t, app, raw, "cp1")
		res := app.ProviderTest()
		if res.Ok || res.FailureKind != string(providerapi.FailureModelUnavailable) || res.Verification != providerapi.VerificationModelUnavailable {
			t.Fatalf("missing selected model test: %+v", res)
		}
		info, _ := app.ProviderGet()
		if info.Verification != providerapi.VerificationModelUnavailable {
			t.Fatalf("ProviderGet mismatch after missing model test: %+v", info)
		}
		sel, err := app.ProviderSetModel("m1")
		if err != nil || sel.Model != "m1" || sel.Verification != providerapi.VerificationEndpointVerified {
			t.Fatalf("valid replacement: %+v err=%v", sel, err)
		}
	})

	t.Run("managed key without model is model_unavailable not endpoint_verified", func(t *testing.T) {
		app := newWorkspaceTestApp(t)
		srv := newManagedProviderTestServer(t, &providerRequestRecorder{})
		t.Setenv("AGENT1337_API_BASE_URL", srv.URL+"/v1")
		t.Setenv("AGENT1337_API_KEY", "")
		if err := app.db.ApplySettings(app.ctx, map[string]string{
			settingProviderAPIKey: marshalSetting("CANARY-MANAGED-NOMODEL"),
		}, nil); err != nil {
			t.Fatal(err)
		}
		res := app.ProviderTest()
		if res.Ok || res.FailureKind != string(providerapi.FailureModelUnavailable) || res.Verification != providerapi.VerificationModelUnavailable {
			t.Fatalf("managed no-model ProviderTest: %+v", res)
		}
		info, _ := app.ProviderGet()
		if info.Verification != providerapi.VerificationModelUnavailable {
			t.Fatalf("managed no-model ProviderGet: %+v", info)
		}
	})
}

func TestLateBackendVerificationAndModelCacheDoNotOverwriteNewerRoute(t *testing.T) {
	t.Run("late verification response", func(t *testing.T) {
		app := newWorkspaceTestApp(t)
		var holdA atomic.Bool
		startedA := make(chan struct{}, 1)
		releaseA := make(chan struct{})
		startedB := make(chan struct{})
		releaseB := make(chan struct{})
		var holdNextB atomic.Bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/a/v1/models":
				if holdA.Load() {
					startedA <- struct{}{}
					<-releaseA
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				_, _ = w.Write([]byte(`{"data":[{"id":"mA"}]}`))
			case "/b/v1/models":
				if holdNextB.CompareAndSwap(true, false) {
					close(startedB)
					<-releaseB
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				_, _ = w.Write([]byte(`{"data":[{"id":"mB"}]}`))
			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(srv.Close)
		saved, err := app.CustomProvidersSave([]providerapi.CustomProvider{
			{Name: "A", BaseURL: srv.URL + "/a/v1", APIKey: "ka", Model: "mA"},
			{Name: "B", BaseURL: srv.URL + "/b/v1", APIKey: "kb", Model: "mB"},
		})
		if err != nil {
			t.Fatal(err)
		}
		idA, idB := saved.List[0].ID, saved.List[1].ID
		if res, err := app.CustomProviderActivate(idA, ProviderActivationOptions{}); err != nil || res.Outcome != "activated" {
			t.Fatalf("activate A: %+v err=%v", res, err)
		}
		holdA.Store(true)
		oldDone := make(chan ProviderTestResult, 1)
		go func() { oldDone <- app.ProviderTest() }()
		<-startedA
		if res, err := app.CustomProviderActivate(idB, ProviderActivationOptions{}); err != nil || res.Outcome != "activated" {
			t.Fatalf("activate B: %+v err=%v", res, err)
		}
		if res := app.ProviderTest(); !res.Ok || res.Verification != providerapi.VerificationEndpointVerified {
			t.Fatalf("new route ProviderTest failed: %+v", res)
		}
		close(releaseA)
		oldRes := <-oldDone
		if oldRes.Ok {
			t.Fatalf("blocked old route should fail, got %+v", oldRes)
		}
		info, err := app.ProviderGet()
		if err != nil || info.CustomName != "B" || info.Verification != providerapi.VerificationEndpointVerified {
			t.Fatalf("late old verification overwrote newer route: %+v err=%v", info, err)
		}

		// Same-fingerprint race: an older serialized probe finishing late must
		// not overwrite a newer successful check on the current route.
		holdNextB.Store(true)
		olderDone := make(chan ProviderTestResult, 1)
		go func() { olderDone <- app.ProviderTest() }()
		<-startedB
		if res := app.ProviderTest(); !res.Ok {
			t.Fatalf("newer same-route ProviderTest failed: %+v", res)
		}
		close(releaseB)
		lateRes := <-olderDone
		if lateRes.Ok {
			t.Fatalf("blocked older probe should fail, got %+v", lateRes)
		}
		info, err = app.ProviderGet()
		if err != nil || info.Verification != providerapi.VerificationEndpointVerified {
			t.Fatalf("late same-route verification overwrote newer success: %+v err=%v", info, err)
		}
	})

	t.Run("late model cache response", func(t *testing.T) {
		app := newWorkspaceTestApp(t)
		var holdA atomic.Bool
		startedA := make(chan struct{}, 1)
		releaseA := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/a/v1/models":
				if holdA.Load() {
					startedA <- struct{}{}
					<-releaseA
					_, _ = w.Write([]byte(`{"data":[{"id":"mA"}]}`))
					return
				}
				_, _ = w.Write([]byte(`{"data":[{"id":"mA"}]}`))
			case "/b/v1/models":
				_, _ = w.Write([]byte(`{"data":[{"id":"mB"}]}`))
			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(srv.Close)
		saved, err := app.CustomProvidersSave([]providerapi.CustomProvider{
			{Name: "A", BaseURL: srv.URL + "/a/v1", APIKey: "ka", Model: "mA"},
			{Name: "B", BaseURL: srv.URL + "/b/v1", APIKey: "kb", Model: "mB"},
		})
		if err != nil {
			t.Fatal(err)
		}
		idA, idB := saved.List[0].ID, saved.List[1].ID
		if res, err := app.CustomProviderActivate(idA, ProviderActivationOptions{}); err != nil || res.Outcome != "activated" {
			t.Fatalf("activate A: %+v err=%v", res, err)
		}
		holdA.Store(true)
		oldDone := make(chan []string, 1)
		go func() {
			ids, _ := app.ProviderModels()
			oldDone <- ids
		}()
		<-startedA
		if res, err := app.CustomProviderActivate(idB, ProviderActivationOptions{}); err != nil || res.Outcome != "activated" {
			t.Fatalf("activate B: %+v err=%v", res, err)
		}
		idsB, err := app.ProviderModels()
		if err != nil || len(idsB) != 1 || idsB[0] != "mB" {
			t.Fatalf("new route ProviderModels: ids=%v err=%v", idsB, err)
		}
		close(releaseA)
		<-oldDone
		info, err := app.ProviderGet()
		if err != nil || info.CustomName != "B" || len(info.Models) != 1 || info.Models[0] != "mB" {
			t.Fatalf("late old model cache overwrote/leaked into new route: %+v err=%v", info, err)
		}
	})
}

func TestManagedBalanceWithEnvironmentOnlyKey(t *testing.T) {
	app := newWorkspaceTestApp(t)
	rec := &providerRequestRecorder{}
	srv := newManagedProviderTestServer(t, rec)
	t.Setenv("AGENT1337_API_BASE_URL", srv.URL+"/v1")
	t.Setenv("AGENT1337_API_KEY", "CANARY-ENV-BALANCE-9999")
	acct, err := app.ProviderBalance()
	if err != nil || acct == nil || acct.CreditBalance == nil {
		t.Fatalf("env-only balance failed: %+v err=%v", acct, err)
	}
	assertRecordedRequests(t, "managed account", rec.snapshot(), http.MethodGet, "/api/me", "Bearer CANARY-ENV-BALANCE-9999", 1)
	settings, _ := app.db.AllSettings(app.ctx)
	if strings.TrimSpace(unquoteSetting(settings[settingProviderAPIKey])) != "" {
		t.Fatalf("environment-only balance persisted a stored key")
	}
}

func TestProviderAuditMetadataRedactionJSONLAndSQLite(t *testing.T) {
	app, logBuf, workspace := newLeakTestApp(t)
	const key = "CANARY-METADATA-KEY-5588"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = fmt.Fprint(w, "echo "+r.Header.Get("Authorization"))
	}))
	t.Cleanup(server.Close)

	// Saving a provider whose metadata embeds the credential redacts audit names.
	saved, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		Name: "Meta " + key, BaseURL: server.URL + "/v1", APIKey: key, Model: "model-" + key,
	}})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	act, err := app.CustomProviderActivate(saved.List[0].ID, ProviderActivationOptions{})
	if err != nil || act.Outcome != "blocked" {
		t.Fatalf("activation should block on 500: %+v err=%v", act, err)
	}
	// Persisted provider metadata remains available through masked view; ProviderTest
	// audit metadata must also redact embedded credential text.
	view, _ := app.CustomProvidersList()
	res := app.ProviderTest()
	if res.Ok {
		t.Fatal("ProviderTest should fail on 500")
	}

	var details strings.Builder
	rows, err := app.db.Query(`SELECT detail FROM audit`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			t.Fatal(err)
		}
		details.WriteString(d)
		details.WriteByte('\n')
	}
	rows.Close()
	if strings.Contains(details.String(), key) {
		t.Fatalf("SQLite audit metadata leaked credential")
	}
	entries, err := os.ReadDir(filepath.Join(workspace, "audit"))
	if err != nil {
		t.Fatal(err)
	}
	var jsonl strings.Builder
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".jsonl") {
			raw, err := os.ReadFile(filepath.Join(workspace, "audit", e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			jsonl.Write(raw)
		}
	}
	if strings.Contains(jsonl.String(), key) {
		t.Fatalf("audit JSONL metadata leaked credential")
	}
	if strings.Contains(logBuf.String(), key) {
		t.Fatalf("application log leaked credential metadata")
	}
	if view.List[0].APIKey == key || strings.Contains(view.List[0].APIKey, key) {
		t.Fatalf("provider view API key field leaked raw key: %q", view.List[0].APIKey)
	}
}

func TestExplicitCustomKeyRemovalSameEndpointAndConflict(t *testing.T) {
	app := newWorkspaceTestApp(t)
	var sawAuth atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth.Store(r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{"data":[{"id":"m1"}]}`))
	}))
	t.Cleanup(srv.Close)
	saved, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		Name: "Local", BaseURL: srv.URL + "/v1", APIKey: "CANARY-CLEAR-KEY-1234", Model: "m1",
	}})
	if err != nil {
		t.Fatal(err)
	}
	id := saved.List[0].ID
	// Conflicting clear + replacement is rejected without mutating stored key.
	conflictView, _ := app.CustomProvidersList()
	conflict := append([]providerapi.CustomProvider(nil), conflictView.List...)
	conflict[0].APIKey = "replacement-key"
	conflict[0].ClearAPIKey = true
	if _, err := app.CustomProvidersSaveWithRevision(CustomProvidersSaveRequest{
		Providers: conflict, ExpectedRevision: conflictView.Revision,
	}); err == nil {
		t.Fatal("conflicting clear and replacement must be rejected")
	}
	if got := storedCustomProviders(t, app)[0].APIKey; got != "CANARY-CLEAR-KEY-1234" {
		t.Fatalf("conflicting clear/replace mutated stored key")
	}

	// Activate keyed, then explicitly clear on the unchanged endpoint.
	if res, err := app.CustomProviderActivate(id, ProviderActivationOptions{}); err != nil || res.Outcome != "activated" {
		t.Fatalf("activate: %+v err=%v", res, err)
	}
	if info, _ := app.ProviderGet(); info.Verification != providerapi.VerificationEndpointVerified {
		t.Fatalf("expected verified after activation: %+v", info)
	}
	view, _ := app.CustomProvidersList()
	clear := append([]providerapi.CustomProvider(nil), view.List...)
	clear[0].APIKey = ""
	clear[0].ClearAPIKey = true
	after, err := app.CustomProvidersSaveWithRevision(CustomProvidersSaveRequest{
		Providers: clear, ExpectedRevision: view.Revision,
	})
	if err != nil {
		t.Fatalf("explicit clear same endpoint: %v", err)
	}
	if after.List[0].APIKey != "" || after.List[0].BaseURL != srv.URL+"/v1" || after.List[0].Model != "m1" {
		t.Fatalf("same-endpoint clear altered endpoint/model: %+v", after.List[0])
	}
	if got := storedCustomProviders(t, app)[0].APIKey; got != "" {
		t.Fatalf("stored key not cleared")
	}
	info, err := app.ProviderGet()
	if err != nil || !info.Custom || info.HasKey || info.Model != "m1" || info.Verification != providerapi.VerificationNotChecked {
		t.Fatalf("verification not invalidated after key removal: %+v err=%v", info, err)
	}
	// Subsequent request uses no Authorization header.
	sawAuth.Store("unset")
	if res := app.ProviderTest(); !res.Ok {
		t.Fatalf("keyless ProviderTest failed: %+v", res)
	}
	if got, _ := sawAuth.Load().(string); got != "" {
		t.Fatalf("keyless request carried Authorization header: %q", got)
	}
}

func TestProviderSettingsDatabaseFailureRecovery(t *testing.T) {
	app, _, workspace := newLeakTestApp(t)
	if err := app.db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if _, err := app.ProviderGet(); err == nil {
		t.Fatal("ProviderGet must fail while settings DB is unavailable")
	}
	reopened, err := store.Open(filepath.Join(workspace, "app.db"), nil)
	if err != nil {
		t.Fatalf("reopen db: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	restarted := NewApp(Deps{Logger: app.logger, DB: reopened, Audit: app.audit})
	restarted.ctx = context.Background()
	info, err := restarted.ProviderGet()
	if err != nil {
		t.Fatalf("ProviderGet after settings DB recovery: %v", err)
	}
	if info.Verification == "" {
		t.Fatalf("recovered ProviderGet missing verification state: %+v", info)
	}
	if _, err := restarted.CustomProvidersList(); err != nil {
		t.Fatalf("catalog read after settings DB recovery: %v", err)
	}
}

func TestDuplicateCatalogIDsRemainQuarantined(t *testing.T) {
	app := newWorkspaceTestApp(t)
	raw := `[{"id":"dup","name":"A","baseUrl":"http://localhost:1/v1","apiKey":"first","model":"m"},
		{"id":" dup ","name":"B","baseUrl":"http://localhost:1/v1","apiKey":"second","model":"m"},
		{"id":"ok","name":"C","baseUrl":"http://localhost:2/v1","model":"m"}]`
	rawCatalogSettings(t, app, raw, "dup")
	view, err := app.CustomProvidersList()
	if err != nil || len(view.List) != 1 || view.List[0].ID != "ok" || len(view.Issues) != 2 || view.ActiveError == "" {
		t.Fatalf("expected both duplicates to be isolated: %+v err=%v", view, err)
	}
	if _, err := app.ProviderGet(); err == nil {
		t.Fatal("ambiguous active provider must fail closed")
	}
	if _, err := providerapi.UpdateCustomProviderRaw(raw, "dup", func(*providerapi.CustomProvider) error {
		t.Fatal("ambiguous provider reached mutation")
		return nil
	}); err == nil {
		t.Fatal("ambiguous update succeeded")
	}
	conflict := providerapi.CustomProvider{ID: "dup", Name: "A", BaseURL: "http://localhost:1/v1", Model: "m"}
	if _, err := app.CustomProvidersSaveWithRevision(CustomProvidersSaveRequest{
		Providers:        []providerapi.CustomProvider{conflict},
		ExpectedRevision: view.Revision,
	}); err == nil {
		t.Fatal("invalid ID was silently reclaimed")
	}
	view.List[0].Name = "Updated"
	saved, err := app.CustomProvidersSaveWithRevision(CustomProvidersSaveRequest{
		Providers:        view.List,
		ExpectedRevision: view.Revision,
	})
	if err != nil || len(saved.Issues) != 2 || len(saved.List) != 1 || saved.List[0].APIKey != "" {
		t.Fatalf("unrelated edit must retain duplicate issues without inheriting keys: %+v err=%v", saved, err)
	}
}

func TestSameRouteModelCacheRejectsLateWrites(t *testing.T) {
	app := newWorkspaceTestApp(t)
	cfg := providerRouteConfig{Fingerprint: "same"}
	old := app.beginProviderVerification()
	newer := app.beginProviderVerification()
	app.setModelsCacheAt(newer, cfg, []providerapi.ModelInfo{{ID: "new"}})
	app.setModelsCacheAt(old, cfg, []providerapi.ModelInfo{{ID: "old"}})
	if got, _ := app.cachedModels(cfg); len(got) != 1 || got[0] != "new" {
		t.Fatalf("late result replaced newer models: %v", got)
	}
	pending := app.beginProviderVerification()
	app.clearModelsCache()
	app.setModelsCacheAt(pending, cfg, []providerapi.ModelInfo{{ID: "stale"}})
	if got, _ := app.cachedModels(cfg); len(got) != 0 {
		t.Fatalf("late result repopulated cleared cache: %v", got)
	}
}
