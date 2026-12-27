package main

// P0.2/P0.3 backend regression tests: model ownership separation,
// session-only verification lifecycle, activation classification,
// manual-model confirmation token lifecycle, and stale-mutation races.

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"agent1337/internal/providerapi"
)

func newJSONModelServer(t *testing.T, rec *providerRequestRecorder, models string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rec != nil {
			rec.add(r)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, models)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestProviderModelOwnershipAndCacheIsolation(t *testing.T) {
	app := newWorkspaceTestApp(t)
	managedRec, customRec := &providerRequestRecorder{}, &providerRequestRecorder{}
	managed := newManagedProviderTestServer(t, managedRec)
	custom := newCustomProviderTestServer(t, customRec)
	t.Setenv("AGENT1337_API_BASE_URL", managed.URL+"/v1")

	saveManagedCredentialsForTest(t, app, "CANARY-MANAGED-MODEL-1111", "managed-model-1")
	cpID := saveAndActivateCustomProviderForTest(t, app, "Local", custom.URL+"/v1", "CANARY-CUSTOM-MODEL-2222", "custom-model-1")

	info, err := app.ProviderGet()
	if err != nil {
		t.Fatalf("ProviderGet: %v", err)
	}
	if !info.Custom || info.Model != "custom-model-1" {
		t.Fatalf("active custom provider must report its own model: %+v", info)
	}
	if len(info.Models) != 2 || info.Models[0] != "custom-model-1" {
		t.Fatalf("custom model cache mismatch: %+v", info.Models)
	}
	settings, _ := app.db.AllSettings(app.ctx)
	if got := unquoteSetting(settings[settingProviderModel]); got != "managed-model-1" {
		t.Fatalf("custom activation overwrote managed model preference: %q", got)
	}

	if _, err := app.ProviderSetModel("custom-model-2"); err != nil {
		t.Fatalf("ProviderSetModel custom: %v", err)
	}
	settings, _ = app.db.AllSettings(app.ctx)
	if got := unquoteSetting(settings[settingProviderModel]); got != "managed-model-1" {
		t.Fatalf("custom model selection overwrote managed model preference: %q", got)
	}
	list, err := providerapi.LoadCustomProviders(settings)
	if err != nil {
		t.Fatalf("LoadCustomProviders: %v", err)
	}
	if list[0].Model != "custom-model-2" {
		t.Fatalf("custom model selection not persisted in custom entry: %+v", list[0])
	}
	if _, err := app.ProviderModels(); err != nil {
		t.Fatalf("ProviderModels custom: %v", err)
	}
	settings, _ = app.db.AllSettings(app.ctx)
	if got := unquoteSetting(settings[settingProviderModel]); got != "managed-model-1" {
		t.Fatalf("ProviderModels overwrote managed model preference: %q", got)
	}

	if err := app.CustomProviderDeactivate(); err != nil {
		t.Fatalf("deactivate: %v", err)
	}
	info, err = app.ProviderGet()
	if err != nil {
		t.Fatalf("ProviderGet managed: %v", err)
	}
	if info.Custom || info.Model != "managed-model-1" {
		t.Fatalf("managed route did not restore managed model: %+v", info)
	}
	if len(info.Models) != 0 {
		t.Fatalf("custom model list leaked into managed route cache: %+v", info.Models)
	}
	ids, err := app.ProviderModels()
	if err != nil || len(ids) != 2 || ids[0] != "managed-model-1" {
		t.Fatalf("managed ProviderModels: ids=%v err=%v", ids, err)
	}
	info, _ = app.ProviderGet()
	if len(info.Models) != 2 || info.Models[0] != "managed-model-1" {
		t.Fatalf("managed cache mismatch: %+v", info.Models)
	}

	// Reactivating the same custom provider keeps custom model selection and
	// never rewrites the managed preference.
	act, err := app.CustomProviderActivate(cpID, ProviderActivationOptions{})
	if err != nil || act.Outcome != "activated" {
		t.Fatalf("reactivate custom: outcome=%q err=%v", act.Outcome, err)
	}
	info, _ = app.ProviderGet()
	if !info.Custom || info.Model != "custom-model-2" {
		t.Fatalf("reactivated custom should use its own saved model: %+v", info)
	}
	settings, _ = app.db.AllSettings(app.ctx)
	if got := unquoteSetting(settings[settingProviderModel]); got != "managed-model-1" {
		t.Fatalf("reactivation changed managed model: %q", got)
	}
}

func TestCustomProviderActivationAuthAndFailureBlockWithoutConfirmation(t *testing.T) {
	cases := []struct {
		name      string
		handler   http.HandlerFunc
		wantKind  providerapi.FailureKind
		wantError string
	}{
		{
			name: "auth 401 always blocks even with manual model",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusUnauthorized)
			},
			wantKind: providerapi.FailureAuth,
		},
		{
			name: "auth 403 always blocks",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusForbidden)
			},
			wantKind: providerapi.FailureAuth,
		},
		{
			name: "server error blocks (no manual fallback)",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte("boom"))
			},
			wantKind: providerapi.FailureConnection,
		},
		{
			name: "redirect blocks",
			handler: func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "http://127.0.0.1:1/elsewhere", http.StatusFound)
			},
			wantKind: providerapi.FailureRedirectBlocked,
		},
		{
			name: "malformed models response blocks",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte("not-json"))
			},
			wantKind: providerapi.FailureVerificationUnavailable,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := newWorkspaceTestApp(t)
			goodRec := &providerRequestRecorder{}
			good := newCustomProviderTestServer(t, goodRec)
			goodSaved, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
				Name: "Good", BaseURL: good.URL + "/v1", APIKey: "good-key", Model: "custom-model-1",
			}})
			if err != nil {
				t.Fatalf("save good provider: %v", err)
			}
			goodID := goodSaved.List[0].ID
			if res, err := app.CustomProviderActivate(goodID, ProviderActivationOptions{}); err != nil || res.Outcome != "activated" {
				t.Fatalf("activate good provider: outcome=%q err=%v", res.Outcome, err)
			}
			bad := httptest.NewServer(tc.handler)
			t.Cleanup(bad.Close)
			saved, err := app.CustomProvidersSave(append([]providerapi.CustomProvider{{
				ID: goodID, Name: "Good", BaseURL: good.URL + "/v1", APIKey: maskKey("good-key"), Model: "custom-model-1",
			}}, providerapi.CustomProvider{
				Name: "Bad", BaseURL: bad.URL + "/v1", APIKey: "bad-secret-key", Model: "manual-model",
			}))
			if err != nil {
				t.Fatalf("save bad provider: %v", err)
			}
			badID := ""
			for _, p := range saved.List {
				if p.Name == "Bad" {
					badID = p.ID
				}
			}
			if badID == "" {
				t.Fatal("bad provider id missing")
			}
			res, err := app.CustomProviderActivate(badID, ProviderActivationOptions{})
			if err != nil {
				t.Fatalf("activation returned internal error: %v", err)
			}
			if res.Outcome != "blocked" {
				t.Fatalf("outcome = %q, want blocked", res.Outcome)
			}
			if res.FailureKind != string(tc.wantKind) {
				t.Fatalf("failureKind = %q, want %q", res.FailureKind, tc.wantKind)
			}
			if res.ConfirmationToken != "" {
				t.Fatal("non-discovery failures must not issue a confirmation token")
			}
			if strings.Contains(res.Error, "bad-secret-key") {
				t.Fatal("activation error leaked credential")
			}
			info, _ := app.ProviderGet()
			if !info.Custom || info.CustomName != "Good" {
				t.Fatalf("failed activation changed active provider: %+v", info)
			}
		})
	}
}

func TestCustomProviderActivationValidatesDiscoveredModel(t *testing.T) {
	app := newWorkspaceTestApp(t)
	srv := newJSONModelServer(t, nil, `{"data":[{"id":"m1"},{"id":"m2"}]}`)

	// Selected model absent from successful discovery => block.
	v, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		Name: "Local", BaseURL: srv.URL + "/v1", APIKey: "k", Model: "missing-model",
	}})
	if err != nil {
		t.Fatal(err)
	}
	res, err := app.CustomProviderActivate(v.List[0].ID, ProviderActivationOptions{})
	if err != nil {
		t.Fatalf("activate: %v", err)
	}
	if res.Outcome != "blocked" || res.FailureKind != string(providerapi.FailureModelUnavailable) {
		t.Fatalf("absent model must block: outcome=%q kind=%q", res.Outcome, res.FailureKind)
	}
	if res.ConfirmationToken != "" {
		t.Fatal("model_unavailable after discovery success must not offer manual confirmation")
	}
	if info, _ := app.ProviderGet(); info.Custom {
		t.Fatal("blocked model activation changed active route")
	}

	// Empty model on healthy discovery picks first model, persists it, and
	// activates endpoint_verified.
	v, err = app.CustomProvidersSave([]providerapi.CustomProvider{{
		ID: v.List[0].ID, Name: "Local", BaseURL: srv.URL + "/v1", APIKey: "k", Model: "missing-model",
	}})
	if err != nil {
		t.Fatal(err)
	}
	// Clear model in a separate provider to test first-model pick.
	v2, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		Name: "PicksFirst", BaseURL: srv.URL + "/v1", APIKey: "k2", Model: "",
	}})
	if err != nil {
		t.Fatal(err)
	}
	// The existing provider still conflicts on endpoint change? Both target
	// distinct providers at the same endpoint; find PicksFirst by name.
	var picksID string
	for _, p := range v2.List {
		if p.Name == "PicksFirst" {
			picksID = p.ID
		}
	}
	act, err := app.CustomProviderActivate(picksID, ProviderActivationOptions{})
	if err != nil || act.Outcome != "activated" {
		t.Fatalf("activate picks-first: outcome=%q err=%v", act.Outcome, err)
	}
	if act.Model != "m1" || !act.Verified || act.Verification != providerapi.VerificationEndpointVerified {
		t.Fatalf("unexpected verified result: %+v", act)
	}
	settings, _ := app.db.AllSettings(app.ctx)
	list, _ := providerapi.LoadCustomProviders(settings)
	for _, p := range list {
		if p.ID == picksID && p.Model != "m1" {
			t.Fatalf("picked model not persisted: %+v", p)
		}
	}
	info, _ := app.ProviderGet()
	if !info.Custom || info.Model != "m1" || info.Verification != providerapi.VerificationEndpointVerified {
		t.Fatalf("active route mismatch after discovery: %+v", info)
	}
	_ = v
}

func TestCustomProviderManualConfirmationTokenLifecycle(t *testing.T) {
	app, _, _ := newLeakTestApp(t)
	notFound := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(notFound.Close)
	const key = "CANARY-MANUAL-CONFIRM-5555"
	saved, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		Name: "Compat", BaseURL: notFound.URL + "/v1", APIKey: key, Model: "manual-model",
	}})
	if err != nil {
		t.Fatal(err)
	}
	id := saved.List[0].ID

	first, err := app.CustomProviderActivate(id, ProviderActivationOptions{})
	if err != nil || first.Outcome != "confirmation_required" || first.ConfirmationToken == "" {
		t.Fatalf("first probe: outcome=%q token=%q err=%v", first.Outcome, first.ConfirmationToken, err)
	}
	if info, _ := app.ProviderGet(); info.Custom {
		t.Fatal("confirmation_required must not mutate active provider")
	}
	if first.Verification == providerapi.VerificationEndpointVerified {
		t.Fatal("unsupported discovery cannot be endpoint_verified")
	}

	// Config change invalidates the pending token.
	if _, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		ID: id, Name: "Compat", BaseURL: notFound.URL + "/v1", APIKey: maskKey(key), Model: "different-model",
	}}); err != nil {
		t.Fatalf("edit provider: %v", err)
	}
	if res, err := app.CustomProviderActivate(id, ProviderActivationOptions{ConfirmationToken: first.ConfirmationToken}); err != nil {
		t.Fatalf("stale token call: %v", err)
	} else if res.Outcome != "blocked" || res.FailureKind != string(providerapi.FailureVerificationUnavailable) {
		t.Fatalf("stale token must be rejected: %+v", res)
	}
	if info, _ := app.ProviderGet(); info.Custom {
		t.Fatal("stale confirmation changed active route")
	}

	// Fresh token activates active_unverified and is single-use.
	second, err := app.CustomProviderActivate(id, ProviderActivationOptions{})
	if err != nil || second.Outcome != "confirmation_required" || second.ConfirmationToken == "" {
		t.Fatalf("fresh confirmation: %+v err=%v", second, err)
	}
	// Expire a cloned fresh token to test bounded expiry check directly.
	expiring, err := app.CustomProviderActivate(id, ProviderActivationOptions{})
	if err != nil || expiring.Outcome != "confirmation_required" {
		t.Fatalf("expiring confirmation: %+v err=%v", expiring, err)
	}
	app.providerConfirmMu.Lock()
	rec := app.providerConfirms[expiring.ConfirmationToken]
	rec.ExpiresAt = time.Now().Add(-time.Second)
	app.providerConfirms[expiring.ConfirmationToken] = rec
	app.providerConfirmMu.Unlock()
	if res, err := app.CustomProviderActivate(id, ProviderActivationOptions{ConfirmationToken: expiring.ConfirmationToken}); err != nil || res.Outcome != "blocked" {
		t.Fatalf("expired token must block: %+v err=%v", res, err)
	}
	if info, _ := app.ProviderGet(); info.Custom {
		t.Fatal("expired token activated provider")
	}

	confirmed, err := app.CustomProviderActivate(id, ProviderActivationOptions{ConfirmationToken: second.ConfirmationToken})
	if err != nil || confirmed.Outcome != "activated" {
		t.Fatalf("confirmed activation: outcome=%q err=%v", confirmed.Outcome, err)
	}
	if confirmed.Verified || confirmed.Verification != providerapi.VerificationActiveUnverified {
		t.Fatalf("manual activation must be active_unverified: %+v", confirmed)
	}
	if confirmed.Model != "different-model" {
		t.Fatalf("confirmed model = %q", confirmed.Model)
	}
	info, _ := app.ProviderGet()
	if !info.Custom || info.Verification != providerapi.VerificationActiveUnverified || info.Model != "different-model" {
		t.Fatalf("active manual verification state mismatch: %+v", info)
	}

	// Replaying the consumed token blocks.
	if res, err := app.CustomProviderActivate(id, ProviderActivationOptions{ConfirmationToken: second.ConfirmationToken}); err != nil || res.Outcome != "blocked" {
		t.Fatalf("replayed token must block: %+v err=%v", res, err)
	}

	// Token/key must never appear in audit.
	rows, err := app.db.Query(`SELECT detail FROM audit`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var detail string
		if err := rows.Scan(&detail); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(detail, key) || strings.Contains(detail, second.ConfirmationToken) {
			t.Fatalf("secret material leaked into audit detail")
		}
	}
}

func TestProviderVerificationSessionLifecycle(t *testing.T) {
	app, _, _ := newLeakTestApp(t)
	var status atomic.Int32
	status.Store(http.StatusOK)
	modelsBody := `{"data":[{"id":"managed-model-1"},{"id":"managed-model-2"}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch status.Load() {
		case http.StatusOK:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(modelsBody))
		case http.StatusUnauthorized:
			w.WriteHeader(http.StatusUnauthorized)
		case http.StatusInternalServerError:
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("upstream unavailable"))
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("AGENT1337_API_BASE_URL", srv.URL+"/v1")
	t.Setenv("AGENT1337_API_KEY", "")

	info, err := app.ProviderGet()
	if err != nil {
		t.Fatalf("ProviderGet unconfigured: %v", err)
	}
	if info.Verification != providerapi.VerificationNotConfigured {
		t.Fatalf("unconfigured verification = %q", info.Verification)
	}

	saveManagedCredentialsForTest(t, app, "CANARY-VERIFY-3333", "managed-model-1")
	info, _ = app.ProviderGet()
	if info.Verification != providerapi.VerificationNotChecked {
		t.Fatalf("startup verification = %q, want not_checked", info.Verification)
	}

	res := app.ProviderTest()
	if !res.Ok || res.Verification != providerapi.VerificationEndpointVerified {
		t.Fatalf("healthy test: %+v", res)
	}
	if info, _ := app.ProviderGet(); info.Verification != providerapi.VerificationEndpointVerified {
		t.Fatalf("verified state not reflected: %+v", info)
	}

	status.Store(http.StatusUnauthorized)
	res = app.ProviderTest()
	if res.Ok || res.FailureKind != string(providerapi.FailureAuth) || res.Verification != providerapi.VerificationAuthFailed {
		t.Fatalf("auth failure result: %+v", res)
	}
	if info, _ := app.ProviderGet(); info.Verification != providerapi.VerificationAuthFailed {
		t.Fatalf("auth failure not reflected: %+v", info)
	}

	status.Store(http.StatusInternalServerError)
	res = app.ProviderTest()
	if res.Ok || res.FailureKind != string(providerapi.FailureConnection) || res.Verification != providerapi.VerificationConnectionFailed {
		t.Fatalf("connection failure result: %+v", res)
	}
	if info, _ := app.ProviderGet(); info.Verification != providerapi.VerificationConnectionFailed {
		t.Fatalf("connection failure not reflected: %+v", info)
	}

	// Success with a model absent from /models becomes model_unavailable and
	// does not silently overwrite the saved model.
	status.Store(http.StatusOK)
	modelsBody = `{"data":[{"id":"managed-model-2"}]}`
	res = app.ProviderTest()
	if res.Ok || res.FailureKind != string(providerapi.FailureModelUnavailable) || res.Verification != providerapi.VerificationModelUnavailable {
		t.Fatalf("model absence result: %+v", res)
	}
	ids, err := app.ProviderModels()
	if err != nil || len(ids) != 1 || ids[0] != "managed-model-2" {
		t.Fatalf("ProviderModels: ids=%v err=%v", ids, err)
	}
	settings, _ := app.db.AllSettings(app.ctx)
	if got := unquoteSetting(settings[settingProviderModel]); got != "managed-model-1" {
		t.Fatalf("ProviderModels silently changed saved model to %q", got)
	}
	if info, _ := app.ProviderGet(); info.Verification != providerapi.VerificationModelUnavailable {
		t.Fatalf("model unavailable state missing: %+v", info)
	}
	sel, err := app.ProviderSetModel("managed-model-2")
	if err != nil || sel.Model != "managed-model-2" || sel.Verification != providerapi.VerificationEndpointVerified {
		t.Fatalf("ProviderSetModel valid selection: %+v err=%v", sel, err)
	}

	// Verification is session-only: a fresh App over the same DB starts at
	// not_checked, and nothing verification-related is persisted.
	restarted := NewApp(Deps{Logger: app.logger, DB: app.db})
	restarted.ctx = context.Background()
	info2, err := restarted.ProviderGet()
	if err != nil {
		t.Fatalf("restarted ProviderGet: %v", err)
	}
	if info2.Verification != providerapi.VerificationNotChecked {
		t.Fatalf("restart verification = %q, want not_checked", info2.Verification)
	}
	settings, _ = app.db.AllSettings(app.ctx)
	for k := range settings {
		if strings.Contains(strings.ToLower(k), "verif") || strings.Contains(k, "confirm") {
			t.Fatalf("verification/confirmation state persisted in settings key %q", k)
		}
	}
}

func TestCustomProviderActivationStaleRacePreservesNewerActive(t *testing.T) {
	app := newWorkspaceTestApp(t)
	var raceOnce atomic.Bool
	var otherID string
	var targetID string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if raceOnce.CompareAndSwap(false, true) && otherID != "" {
			// Simulate a newer user selection landing while this activation's
			// network probe is in flight.
			if err := app.db.SetSetting(context.Background(), providerapi.SettingCustomActive, marshalSetting(otherID)); err != nil {
				t.Errorf("race SetSetting: %v", err)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"m1"}]}`))
	}))
	t.Cleanup(srv.Close)
	saved, err := app.CustomProvidersSave([]providerapi.CustomProvider{
		{Name: "Other", BaseURL: srv.URL + "/v1", APIKey: "k1", Model: "m1"},
		{Name: "Target", BaseURL: srv.URL + "/v1", APIKey: "k2", Model: "m1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range saved.List {
		switch p.Name {
		case "Other":
			otherID = p.ID
		case "Target":
			targetID = p.ID
		}
	}
	res, err := app.CustomProviderActivate(targetID, ProviderActivationOptions{})
	if err != nil {
		t.Fatalf("activation returned internal error: %v", err)
	}
	if res.Outcome != "blocked" || res.FailureKind != string(providerapi.FailureSaveFailed) {
		t.Fatalf("stale activation must block save_failed: %+v", res)
	}
	info, _ := app.ProviderGet()
	if !info.Custom || info.CustomName != "Other" {
		t.Fatalf("stale activation overwrote newer active provider: %+v", info)
	}
	settings, _ := app.db.AllSettings(app.ctx)
	if active, ok := providerapi.ActiveCustom(settings); !ok || active.ID != otherID {
		t.Fatalf("persisted active did not keep newer provider")
	}
}

func TestManagedActivationStaleRacePreservesNewerSettings(t *testing.T) {
	app := newWorkspaceTestApp(t)
	var raceOnce atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if raceOnce.CompareAndSwap(false, true) {
			if err := app.db.SetSetting(context.Background(), settingProviderModel, marshalSetting("newer-model")); err != nil {
				t.Errorf("race SetSetting: %v", err)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"activated-model"}]}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("AGENT1337_API_BASE_URL", srv.URL+"/v1")
	saveManagedCredentialsForTest(t, app, "CANARY-OLDER-KEY-4444", "older-model")

	_, err := app.ProviderActivate("CANARY-NEWER-KEY-5555")
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "settings changed") {
		t.Fatalf("stale managed activation must fail with conflict, got %v", err)
	}
	settings, _ := app.db.AllSettings(app.ctx)
	if got := unquoteSetting(settings[settingProviderModel]); got != "newer-model" {
		t.Fatalf("stale activation overwrote newer model: %q", got)
	}
	if got := unquoteSetting(settings[settingProviderAPIKey]); got != "CANARY-OLDER-KEY-4444" {
		t.Fatalf("failed activation persisted new key")
	}
}
