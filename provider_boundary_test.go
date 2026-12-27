package main

// P0.1a regression tests: endpoint-bound credential preservation,
// explicit clear, URL component rejection, managed/custom collision,
// redirect blocking, redaction before truncation, and fail-closed settings
// reads. Synthetic canary credentials only; no real endpoints.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"agent1337/internal/llm"
	"agent1337/internal/providerapi"
)

func TestCustomProviderCredentialBoundToEndpoint(t *testing.T) {
	app := newWorkspaceTestApp(t)
	srv1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[{"id":"m1"}]}`))
	}))
	t.Cleanup(srv1.Close)
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[{"id":"m2"}]}`))
	}))
	t.Cleanup(srv2.Close)

	const canary = "CANARY-ENDPOINT-KEY-1234567890"
	saved, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		Name: "Local", BaseURL: srv1.URL + "/v1/", APIKey: canary, Model: "m1",
	}})
	if err != nil {
		t.Fatalf("save initial: %v", err)
	}
	id := saved.List[0].ID
	if saved.List[0].APIKey == canary || saved.List[0].BaseURL != srv1.URL+"/v1" {
		t.Fatalf("save response must mask key and canonicalize URL")
	}

	// Same ID + equivalent endpoint (trailing slash, masked round-trip)
	// preserves the stored credential even when the name changes.
	if _, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		ID: id, Name: "Renamed", BaseURL: srv1.URL + "/v1/", APIKey: maskKey(canary), Model: "m1",
	}}); err != nil {
		t.Fatalf("masked round-trip should preserve key: %v", err)
	}
	storedKey := func() string {
		t.Helper()
		settings, err := app.db.AllSettings(app.ctx)
		if err != nil {
			t.Fatalf("AllSettings: %v", err)
		}
		list, err := providerapi.LoadCustomProviders(settings)
		if err != nil || len(list) != 1 {
			t.Fatalf("LoadCustomProviders: %v len=%d", err, len(list))
		}
		return list[0].APIKey
	}
	if got := storedKey(); got != canary {
		t.Fatalf("equivalent endpoint round-trip lost stored key")
	}

	// Empty credential on the same endpoint also preserves.
	if _, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		ID: id, Name: "Renamed", BaseURL: srv1.URL + "/v1", APIKey: "", Model: "m1",
	}}); err != nil {
		t.Fatalf("empty key same endpoint should preserve: %v", err)
	}
	if got := storedKey(); got != canary {
		t.Fatalf("empty key same endpoint cleared credential")
	}

	// Changing the endpoint with an empty key must fail; the previous
	// saved config and key remain intact.
	_, err = app.CustomProvidersSave([]providerapi.CustomProvider{{
		ID: id, Name: "Local", BaseURL: srv2.URL + "/v1", APIKey: "", Model: "m1",
	}})
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "endpoint changed") {
		t.Fatalf("endpoint change without explicit key decision must fail, got %v", err)
	}
	if got := storedKey(); got != canary {
		t.Fatalf("failed endpoint change altered stored credential")
	}
	settings, _ := app.db.AllSettings(app.ctx)
	list, _ := providerapi.LoadCustomProviders(settings)
	if list[0].BaseURL != srv1.URL+"/v1" {
		t.Fatalf("failed endpoint change altered stored endpoint: %q", list[0].BaseURL)
	}

	// Masked placeholder for a changed endpoint is rejected.
	_, err = app.CustomProvidersSave([]providerapi.CustomProvider{{
		ID: id, Name: "Local", BaseURL: srv2.URL + "/v1", APIKey: maskKey(canary),
	}})
	if err == nil {
		t.Fatal("masked placeholder for changed endpoint must be rejected")
	}

	// Explicit clearApiKey allows moving to a keyless endpoint and the
	// request-only flag is never persisted.
	res, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		ID: id, Name: "Local", BaseURL: srv2.URL + "/v1", APIKey: "", ClearAPIKey: true,
	}})
	if err != nil {
		t.Fatalf("explicit clear endpoint change: %v", err)
	}
	if res.List[0].APIKey != "" || res.List[0].BaseURL != srv2.URL+"/v1" {
		t.Fatalf("clear result mismatch: %+v", res.List[0])
	}
	if got := storedKey(); got != "" {
		t.Fatalf("clearApiKey did not clear stored key")
	}
	settings, _ = app.db.AllSettings(app.ctx)
	if raw := settings[providerapi.SettingCustomProviders]; strings.Contains(raw, "clearApiKey") || strings.Contains(raw, canary) {
		t.Fatalf("clearApiKey or credential persisted unexpectedly")
	}

	// Masked placeholder for a brand-new provider is rejected.
	if _, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		Name: "New", BaseURL: srv1.URL + "/v1", APIKey: "abcd…wxyz",
	}}); err == nil {
		t.Fatal("masked placeholder for new provider must be rejected")
	}
}

func TestCustomProviderRejectsUnsafeURLAndManagedCollision(t *testing.T) {
	app := newWorkspaceTestApp(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	t.Cleanup(srv.Close)

	for _, base := range []string{
		srv.URL + "/v1?token=secret",
		srv.URL + "/v1#fragment",
		"http://user:pass@" + strings.TrimPrefix(srv.URL, "http://") + "/v1",
	} {
		if _, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
			Name: "Unsafe", BaseURL: base, APIKey: "k",
		}}); err == nil {
			t.Errorf("unsafe base URL accepted: %q", base)
		}
	}

	managed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	t.Cleanup(managed.Close)
	t.Setenv("AGENT1337_API_BASE_URL", managed.URL+"/v1")
	if _, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		Name: "Collision", BaseURL: managed.URL + "/v1", APIKey: "k",
	}}); err == nil {
		t.Fatal("custom provider targeting managed endpoint must be rejected")
	}
}

func TestProviderRedirectsAreBlocked(t *testing.T) {
	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"leaked-model"}]}`))
	}))
	t.Cleanup(target.Close)
	var originHits atomic.Int32
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		originHits.Add(1)
		http.Redirect(w, r, target.URL+"/redirected", http.StatusFound)
	}))
	t.Cleanup(origin.Close)
	customOrigin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/redirected", http.StatusFound)
	}))
	t.Cleanup(customOrigin.Close)

	const canary = "CANARY-REDIRECT-KEY-123456"
	t.Setenv("AGENT1337_API_BASE_URL", origin.URL+"/v1")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	checks := []struct {
		name string
		call func() error
	}{
		{"managed models", func() error { _, err := providerapi.ListModels(ctx, canary); return err }},
		{"managed account", func() error { _, err := providerapi.GetAccount(ctx, canary); return err }},
		{"custom models", func() error { _, err := providerapi.ListModelsAt(ctx, customOrigin.URL+"/v1", canary); return err }},
	}
	for _, tc := range checks {
		err := tc.call()
		if err == nil {
			t.Fatalf("%s: redirect must be rejected", tc.name)
		}
		kind, _ := providerapi.ClassifyFailure(err)
		if kind != providerapi.FailureRedirectBlocked {
			t.Errorf("%s: failure kind = %q, want redirect_blocked", tc.name, kind)
		}
		if strings.Contains(err.Error(), canary) {
			t.Errorf("%s: error leaked credential", tc.name)
		}
	}
	if targetHits.Load() != 0 {
		t.Fatalf("redirect target was contacted %d times", targetHits.Load())
	}
	if http.DefaultClient.CheckRedirect != nil {
		t.Fatal("redirect blocking must not mutate http.DefaultClient")
	}

	// LLM streaming and ping use the same no-redirect policy and do not retry.
	client := llm.New(llm.Config{BaseURL: origin.URL + "/v1", APIKey: canary, Model: "m"})
	_, err := client.StreamChat(ctx, llm.Request{Messages: []llm.Message{{Role: llm.RoleUser, Content: "hi"}}}, func(llm.StreamEvent) error { return nil })
	var redirectErr *llm.ErrRedirect
	if !errors.As(err, &redirectErr) {
		t.Fatalf("StreamChat redirect error = %v, want *ErrRedirect", err)
	}
	if strings.Contains(err.Error(), canary) {
		t.Fatal("StreamChat redirect error leaked credential")
	}
	beforePing := originHits.Load()
	if _, err := client.Ping(ctx); !errors.As(err, &redirectErr) {
		t.Fatalf("Ping redirect error = %v, want *ErrRedirect", err)
	}
	if originHits.Load()-beforePing != 1 {
		t.Fatalf("Ping redirect should issue exactly one request, got %d", originHits.Load()-beforePing)
	}
	if targetHits.Load() != 0 {
		t.Fatalf("LLM redirect target was contacted %d times", targetHits.Load())
	}
}

func TestProviderRedactionHappensBeforeTruncation(t *testing.T) {
	const canary = "CANARY-BOUNDARY-SECRET-ABCD-9876"
	body := strings.Repeat("x", 282) + canary + strings.Repeat("y", 80)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)

	_, err := providerapi.ListModelsAt(context.Background(), srv.URL+"/v1", canary)
	if err == nil {
		t.Fatal("expected HTTP 500 error")
	}
	msg := err.Error()
	if strings.Contains(msg, canary) || strings.Contains(msg, canary[4:len(canary)-4]) {
		t.Fatalf("truncated error leaked raw credential material")
	}
	if strings.Contains(msg, "CANARY-BOUNDARY-SECR") {
		t.Fatalf("credential prefix leaked across truncation boundary")
	}
	kind, status := providerapi.ClassifyFailure(err)
	if kind != providerapi.FailureConnection || status != http.StatusInternalServerError {
		t.Fatalf("classification = %q/%d, want connection_failed/500", kind, status)
	}
}

func TestProviderSettingsReadFailuresAreFailClosed(t *testing.T) {
	app, _, _ := newLeakTestApp(t)
	if err := app.db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if _, err := app.ProviderGet(); err == nil {
		t.Error("ProviderGet must fail when settings cannot be read")
	}
	if _, err := app.ProviderModels(); err == nil {
		t.Error("ProviderModels must fail when settings cannot be read")
	}
	if _, err := app.ProviderActivate("key"); err == nil {
		t.Error("ProviderActivate must fail when settings cannot be read")
	}
	if _, err := app.CustomProvidersList(); err == nil {
		t.Error("CustomProvidersList must fail when settings cannot be read")
	}
	if _, err := app.CustomProvidersSave(nil); err == nil {
		t.Error("CustomProvidersSave must fail when settings cannot be read")
	}
	if _, err := app.ProviderSetModel("m"); err == nil {
		t.Error("ProviderSetModel must fail when settings cannot be read")
	}
	if _, err := app.ProviderBalance(); err == nil {
		t.Error("ProviderBalance must fail when settings cannot be read")
	}
	res := app.ProviderTest()
	if res.Ok || res.FailureKind == "" || res.Verification == "" {
		t.Errorf("ProviderTest read failure must be classified, got %+v", res)
	}
}

func TestProviderTimeoutClassified(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(250 * time.Millisecond):
		case <-r.Context().Done():
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := providerapi.ListModelsAt(ctx, srv.URL+"/v1", "timeout-key")
	if err == nil {
		t.Fatal("expected timeout error")
	}
	if kind, _ := providerapi.ClassifyFailure(err); kind != providerapi.FailureTimeout {
		t.Fatalf("timeout classification = %q", kind)
	}
}

func TestLLMErrorTextRedactsCredential(t *testing.T) {
	const canary = "CANARY-LLM-ERROR-SECRET-123456"
	statusSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprint(w, "bad request echo "+r.Header.Get("Authorization"))
	}))
	t.Cleanup(statusSrv.Close)
	client := llm.New(llm.Config{BaseURL: statusSrv.URL + "/v1", APIKey: canary, Model: "m"})
	_, err := client.StreamChat(context.Background(), llm.Request{
		Messages: []llm.Message{{Role: llm.RoleUser, Content: "hi"}},
	}, func(llm.StreamEvent) error { return nil })
	if err == nil {
		t.Fatal("expected HTTP 400 error")
	}
	if strings.Contains(err.Error(), canary) || strings.Contains(err.Error(), canary[4:len(canary)-4]) {
		t.Fatalf("LLM status error leaked credential: %v", err)
	}

	sseSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, "data: {\"error\":{\"message\":\"upstream echo %s\"}}\n\n", canary)
	}))
	t.Cleanup(sseSrv.Close)
	client = llm.New(llm.Config{BaseURL: sseSrv.URL + "/v1", APIKey: canary, Model: "m"})
	_, err = client.StreamChat(context.Background(), llm.Request{
		Messages: []llm.Message{{Role: llm.RoleUser, Content: "hi"}},
	}, func(llm.StreamEvent) error { return nil })
	if err == nil {
		t.Fatal("expected provider stream error")
	}
	if strings.Contains(err.Error(), canary) || strings.Contains(err.Error(), canary[4:len(canary)-4]) {
		t.Fatalf("LLM stream error leaked credential: %v", err)
	}
}

func TestGenericSettingsSaveCannotBypassProviderValidation(t *testing.T) {
	app := newWorkspaceTestApp(t)
	for _, key := range []string{
		providerapi.SettingCustomProviders,
		providerapi.SettingCustomActive,
		settingProviderAPIKey,
		settingProviderModel,
	} {
		if _, err := app.SettingsSave(map[string]string{key: marshalSetting("")}); err == nil {
			t.Errorf("generic SettingsSave accepted managed provider key %q", key)
		}
	}
	// Non-provider settings controlled by composer/UI still save normally.
	if _, err := app.SettingsSave(map[string]string{
		"provider.reasoning_effort": marshalSetting("high"),
	}); err != nil {
		t.Fatalf("generic SettingsSave rejected reasoning effort: %v", err)
	}
}
