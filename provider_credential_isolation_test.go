package main

// Regression tests for bidirectional provider credential isolation.
// Synthetic canary credentials are used only for comparison; raw keys are
// never written to audit, logs, or assertion messages.

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"agent1337/internal/providerapi"
)

type recordedProviderRequest struct {
	method string
	path   string
	auth   string
}

type providerRequestRecorder struct {
	mu   sync.Mutex
	reqs []recordedProviderRequest
}

func (r *providerRequestRecorder) add(req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reqs = append(r.reqs, recordedProviderRequest{
		method: req.Method,
		path:   req.URL.Path,
		auth:   req.Header.Get("Authorization"),
	})
}

func (r *providerRequestRecorder) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reqs = nil
}

func (r *providerRequestRecorder) snapshot() []recordedProviderRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]recordedProviderRequest(nil), r.reqs...)
}

func newManagedProviderTestServer(t *testing.T, rec *providerRequestRecorder) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"managed-model-1"},{"id":"managed-model-2"}]}`))
		case "/api/me":
			_, _ = w.Write([]byte(`{"id":"acct-1","credit_balance":7.5,"usage":{"requests":1}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newCustomProviderTestServer(t *testing.T, rec *providerRequestRecorder) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"custom-model-1"},{"id":"custom-model-2"}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func assertRecordedRequests(t *testing.T, label string, got []recordedProviderRequest, wantMethod, wantPath, wantAuth string, wantCount int) {
	t.Helper()
	if len(got) != wantCount {
		t.Errorf("%s: request count = %d, want %d", label, len(got), wantCount)
		return
	}
	for i, req := range got {
		if req.method != wantMethod {
			t.Errorf("%s: request %d method = %q, want %q", label, i, req.method, wantMethod)
		}
		if req.path != wantPath {
			t.Errorf("%s: request %d path = %q, want %q", label, i, req.path, wantPath)
		}
		if req.auth != wantAuth {
			t.Errorf("%s: request %d Authorization did not match expected credential", label, i)
		}
	}
}

func assertNoCredentialInRequests(t *testing.T, label string, got []recordedProviderRequest, canary string) {
	t.Helper()
	for i, req := range got {
		if strings.Contains(req.auth, canary) {
			t.Errorf("%s: request %d carried an unintended credential", label, i)
		}
	}
}

func saveManagedCredentialsForTest(t *testing.T, app *App, key, model string) {
	t.Helper()
	// Test setup writes the persisted managed pair directly; production writes
	// go through ProviderActivate/ProviderSetModel validation and CAS.
	if err := app.db.ApplySettings(app.ctx, map[string]string{
		settingProviderAPIKey: marshalSetting(key),
		settingProviderModel:  marshalSetting(model),
	}, nil); err != nil {
		t.Fatalf("save managed credentials: %v", err)
	}
}

func saveAndActivateCustomProviderForTest(t *testing.T, app *App, name, baseURL, apiKey, model string) string {
	t.Helper()
	saved, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		Name:    name,
		BaseURL: baseURL,
		APIKey:  apiKey,
		Model:   model,
	}})
	if err != nil {
		t.Fatalf("save custom provider: %v", err)
	}
	if len(saved.List) != 1 || saved.List[0].ID == "" {
		t.Fatalf("save custom provider returned invalid list")
	}
	res, err := app.CustomProviderActivate(saved.List[0].ID, ProviderActivationOptions{})
	if err != nil || res.Outcome != "activated" {
		t.Fatalf("activate custom provider: outcome=%q err=%v", res.Outcome, err)
	}
	return saved.List[0].ID
}

func TestProviderCredentialIsolationCustomActiveKeyed(t *testing.T) {
	app, _, _ := newLeakTestApp(t)
	managedRec, customRec := &providerRequestRecorder{}, &providerRequestRecorder{}
	managed := newManagedProviderTestServer(t, managedRec)
	custom := newCustomProviderTestServer(t, customRec)
	t.Setenv("AGENT1337_API_BASE_URL", managed.URL+"/v1")

	const (
		managedKey = "CANARY-MANAGED-ACCOUNT-1111"
		customKey  = "CANARY-CUSTOM-PROVIDER-9999"
	)
	saveManagedCredentialsForTest(t, app, managedKey, "managed-model-1")
	saveAndActivateCustomProviderForTest(t, app, "Local", custom.URL+"/v1", customKey, "custom-model-1")
	managedRec.reset()
	customRec.reset()

	info, _ := app.ProviderGet()
	if !info.Custom || !info.HasKey || info.FromEnv || info.KeyMask != maskKey(customKey) {
		t.Fatalf("ProviderGet custom metadata did not reflect only the active custom credential")
	}

	acct, err := app.ProviderBalance()
	if err == nil || acct != nil {
		t.Fatalf("ProviderBalance must fail without HTTP while custom provider is active")
	}
	assertRecordedRequests(t, "managed server", managedRec.snapshot(), http.MethodGet, "/api/me", "", 0)
	assertRecordedRequests(t, "custom server", customRec.snapshot(), http.MethodGet, "/v1/models", "", 0)

	res := app.ProviderTest()
	if !res.Ok {
		t.Fatalf("ProviderTest against custom endpoint failed")
	}
	assertRecordedRequests(t, "custom server", customRec.snapshot(), http.MethodGet, "/v1/models", "Bearer "+customKey, 1)
	assertRecordedRequests(t, "managed server", managedRec.snapshot(), http.MethodGet, "/v1/models", "", 0)
	assertNoCredentialInRequests(t, "managed server", managedRec.snapshot(), customKey)

	customRec.reset()
	models, err := app.ProviderModels()
	if err != nil || len(models) == 0 || models[0] != "custom-model-1" {
		t.Fatalf("ProviderModels did not use custom endpoint")
	}
	assertRecordedRequests(t, "custom server", customRec.snapshot(), http.MethodGet, "/v1/models", "Bearer "+customKey, 1)
	assertRecordedRequests(t, "managed server", managedRec.snapshot(), http.MethodGet, "/v1/models", "", 0)

	customRec.reset()
	updated, err := app.ProviderSetModel("custom-model-2")
	if err != nil || updated.Model != "custom-model-2" {
		t.Fatalf("ProviderSetModel did not route to custom endpoint")
	}
	assertRecordedRequests(t, "custom server", customRec.snapshot(), http.MethodGet, "/v1/models", "Bearer "+customKey, 1)
	assertRecordedRequests(t, "managed server", managedRec.snapshot(), http.MethodGet, "/v1/models", "", 0)
}

func TestProviderCredentialIsolationCustomActiveEmptyKey(t *testing.T) {
	const (
		managedKey = "CANARY-MANAGED-FALLBACK-2222"
		customKey  = ""
	)
	cases := []struct {
		name          string
		storedManaged bool
		envManaged    bool
	}{
		{name: "stored managed key", storedManaged: true},
		{name: "environment managed key", envManaged: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app, _, _ := newLeakTestApp(t)
			managedRec, customRec := &providerRequestRecorder{}, &providerRequestRecorder{}
			managed := newManagedProviderTestServer(t, managedRec)
			custom := newCustomProviderTestServer(t, customRec)
			t.Setenv("AGENT1337_API_BASE_URL", managed.URL+"/v1")
			if tc.envManaged {
				t.Setenv("AGENT1337_API_KEY", managedKey)
			} else {
				t.Setenv("AGENT1337_API_KEY", "")
			}
			if tc.storedManaged {
				saveManagedCredentialsForTest(t, app, managedKey, "managed-model-1")
			}
			saveAndActivateCustomProviderForTest(t, app, "Keyless", custom.URL+"/v1", customKey, "custom-model-1")
			managedRec.reset()
			customRec.reset()

			info, _ := app.ProviderGet()
			if !info.Custom || info.HasKey || info.FromEnv || info.KeyMask != "" {
				t.Fatalf("ProviderGet keyless custom metadata must not inherit managed credential")
			}

			acct, err := app.ProviderBalance()
			if err == nil || acct != nil {
				t.Fatalf("ProviderBalance must fail without HTTP while keyless custom is active")
			}
			assertRecordedRequests(t, "managed server", managedRec.snapshot(), http.MethodGet, "/api/me", "", 0)
			assertRecordedRequests(t, "custom server", customRec.snapshot(), http.MethodGet, "/v1/models", "", 0)

			res := app.ProviderTest()
			if !res.Ok {
				t.Fatalf("ProviderTest against keyless custom endpoint failed")
			}
			assertRecordedRequests(t, "custom server", customRec.snapshot(), http.MethodGet, "/v1/models", "", 1)
			assertRecordedRequests(t, "managed server", managedRec.snapshot(), http.MethodGet, "/v1/models", "", 0)
			assertNoCredentialInRequests(t, "custom server", customRec.snapshot(), managedKey)

			customRec.reset()
			if _, err := app.ProviderModels(); err != nil {
				t.Fatalf("ProviderModels against keyless custom endpoint failed")
			}
			assertRecordedRequests(t, "custom server", customRec.snapshot(), http.MethodGet, "/v1/models", "", 1)
			assertRecordedRequests(t, "managed server", managedRec.snapshot(), http.MethodGet, "/v1/models", "", 0)

			customRec.reset()
			if _, err := app.ProviderSetModel("custom-model-2"); err != nil {
				t.Fatalf("ProviderSetModel against keyless custom endpoint failed")
			}
			assertRecordedRequests(t, "custom server", customRec.snapshot(), http.MethodGet, "/v1/models", "", 1)
			assertRecordedRequests(t, "managed server", managedRec.snapshot(), http.MethodGet, "/v1/models", "", 0)
			assertNoCredentialInRequests(t, "custom server", customRec.snapshot(), managedKey)
		})
	}
}

func TestProviderCredentialIsolationManagedActive(t *testing.T) {
	app, _, _ := newLeakTestApp(t)
	managedRec, customRec := &providerRequestRecorder{}, &providerRequestRecorder{}
	managed := newManagedProviderTestServer(t, managedRec)
	custom := newCustomProviderTestServer(t, customRec)
	t.Setenv("AGENT1337_API_BASE_URL", managed.URL+"/v1")
	t.Setenv("AGENT1337_API_KEY", "")

	const (
		managedKey = "CANARY-MANAGED-ACTIVE-3333"
		customKey  = "CANARY-CUSTOM-IDLE-4444"
	)
	saveManagedCredentialsForTest(t, app, managedKey, "managed-model-1")
	if _, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		Name: "Idle Custom", BaseURL: custom.URL + "/v1", APIKey: customKey, Model: "custom-model-1",
	}}); err != nil {
		t.Fatalf("save inactive custom provider: %v", err)
	}
	managedRec.reset()
	customRec.reset()

	info, _ := app.ProviderGet()
	if info.Custom || !info.HasKey || info.FromEnv || info.KeyMask != maskKey(managedKey) {
		t.Fatalf("ProviderGet managed metadata mismatch")
	}

	acct, err := app.ProviderBalance()
	if err != nil || acct == nil || acct.CreditBalance == nil || *acct.CreditBalance != 7.5 {
		t.Fatalf("ProviderBalance failed for managed route")
	}
	assertRecordedRequests(t, "managed server", managedRec.snapshot(), http.MethodGet, "/api/me", "Bearer "+managedKey, 1)
	assertRecordedRequests(t, "custom server", customRec.snapshot(), http.MethodGet, "/v1/models", "", 0)

	managedRec.reset()
	res := app.ProviderTest()
	if !res.Ok {
		t.Fatalf("ProviderTest failed for managed route")
	}
	assertRecordedRequests(t, "managed server", managedRec.snapshot(), http.MethodGet, "/v1/models", "Bearer "+managedKey, 1)
	assertRecordedRequests(t, "custom server", customRec.snapshot(), http.MethodGet, "/v1/models", "", 0)

	managedRec.reset()
	if _, err := app.ProviderModels(); err != nil {
		t.Fatalf("ProviderModels failed for managed route")
	}
	assertRecordedRequests(t, "managed server", managedRec.snapshot(), http.MethodGet, "/v1/models", "Bearer "+managedKey, 1)
	assertRecordedRequests(t, "custom server", customRec.snapshot(), http.MethodGet, "/v1/models", "", 0)

	managedRec.reset()
	if _, err := app.ProviderSetModel("managed-model-2"); err != nil {
		t.Fatalf("ProviderSetModel failed for managed route")
	}
	assertRecordedRequests(t, "managed server", managedRec.snapshot(), http.MethodGet, "/v1/models", "Bearer "+managedKey, 1)
	assertRecordedRequests(t, "custom server", customRec.snapshot(), http.MethodGet, "/v1/models", "", 0)
}

func TestProviderGetManagedKeySourceMetadata(t *testing.T) {
	const (
		storedKey = "CANARY-MANAGED-STORED-5555"
		envKey    = "CANARY-MANAGED-ENV-6666"
	)

	t.Run("environment only", func(t *testing.T) {
		app, _, _ := newLeakTestApp(t)
		managedRec := &providerRequestRecorder{}
		managed := newManagedProviderTestServer(t, managedRec)
		t.Setenv("AGENT1337_API_BASE_URL", managed.URL+"/v1")
		t.Setenv("AGENT1337_API_KEY", envKey)

		info, _ := app.ProviderGet()
		if info.HasKey != true || info.FromEnv != true || info.KeyMask != maskKey(envKey) {
			t.Fatalf("ProviderGet must report environment managed key as fromEnv")
		}
		if err := app.db.ApplySettings(app.ctx, map[string]string{
			settingProviderModel: marshalSetting("managed-model-1"),
		}, nil); err != nil {
			t.Fatalf("set managed model: %v", err)
		}
		managedRec.reset()
		if res := app.ProviderTest(); !res.Ok {
			t.Fatalf("ProviderTest with environment key failed: %+v", res)
		}
		assertRecordedRequests(t, "managed server", managedRec.snapshot(), http.MethodGet, "/v1/models", "Bearer "+envKey, 1)
	})

	t.Run("not configured", func(t *testing.T) {
		app, _, _ := newLeakTestApp(t)
		t.Setenv("AGENT1337_API_KEY", "")
		info, _ := app.ProviderGet()
		if info.HasKey || info.FromEnv || info.KeyMask != "" {
			t.Fatalf("ProviderGet must not report a missing credential as present/fromEnv")
		}
	})

	t.Run("stored key wins over environment", func(t *testing.T) {
		app, _, _ := newLeakTestApp(t)
		managedRec := &providerRequestRecorder{}
		managed := newManagedProviderTestServer(t, managedRec)
		t.Setenv("AGENT1337_API_BASE_URL", managed.URL+"/v1")
		t.Setenv("AGENT1337_API_KEY", envKey)
		saveManagedCredentialsForTest(t, app, storedKey, "managed-model-1")
		managedRec.reset()

		info, _ := app.ProviderGet()
		if !info.HasKey || info.FromEnv || info.KeyMask != maskKey(storedKey) {
			t.Fatalf("ProviderGet must prefer stored managed key and report fromEnv=false")
		}
		if res := app.ProviderTest(); !res.Ok {
			t.Fatalf("ProviderTest with stored managed key failed")
		}
		assertRecordedRequests(t, "managed server", managedRec.snapshot(), http.MethodGet, "/v1/models", "Bearer "+storedKey, 1)
	})
}

func TestProviderCredentialRedactionCustomActive(t *testing.T) {
	app, logBuf, workspace := newLeakTestApp(t)
	managedRec, customRec := &providerRequestRecorder{}, &providerRequestRecorder{}
	managed := newManagedProviderTestServer(t, managedRec)
	t.Setenv("AGENT1337_API_BASE_URL", managed.URL+"/v1")

	const customKey = "CANARY-CUSTOM-REDACT-7777"
	var failCustom atomic.Bool
	custom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		customRec.add(r)
		if failCustom.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = fmt.Fprint(w, "upstream echo "+r.Header.Get("Authorization"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"custom-model-1"},{"id":"custom-model-2"}]}`))
	}))
	t.Cleanup(custom.Close)
	// Activate against a healthy discovery endpoint, then make the endpoint
	// echo the Authorization header on 500 for error-path assertions.
	saveAndActivateCustomProviderForTest(t, app, "Echo", custom.URL+"/v1", customKey, "custom-model-1")
	failCustom.Store(true)
	managedRec.reset()
	customRec.reset()

	assertRedacted := func(label, text string) {
		t.Helper()
		if text == "" {
			return
		}
		if strings.Contains(text, customKey) || strings.Contains(text, "CANARY-CUSTOM-REDACT-7777") {
			t.Errorf("%s leaked raw custom credential", label)
		}
	}

	res := app.ProviderTest()
	if res.Ok {
		t.Fatalf("ProviderTest against failing custom endpoint should fail")
	}
	assertRedacted("ProviderTest error", res.Error)
	assertRecordedRequests(t, "custom server", customRec.snapshot(), http.MethodGet, "/v1/models", "Bearer "+customKey, 1)
	assertRecordedRequests(t, "managed server", managedRec.snapshot(), http.MethodGet, "/v1/models", "", 0)
	assertNoCredentialInRequests(t, "managed server", managedRec.snapshot(), customKey)

	customRec.reset()
	errModels := func() string {
		_, err := app.ProviderModels()
		if err == nil {
			return ""
		}
		return err.Error()
	}()
	if errModels == "" {
		t.Fatalf("ProviderModels against failing custom endpoint should fail")
	}
	assertRedacted("ProviderModels error", errModels)
	assertRecordedRequests(t, "custom server", customRec.snapshot(), http.MethodGet, "/v1/models", "Bearer "+customKey, 1)
	assertRecordedRequests(t, "managed server", managedRec.snapshot(), http.MethodGet, "/v1/models", "", 0)

	customRec.reset()
	errSet := func() string {
		_, err := app.ProviderSetModel("custom-model-2")
		if err == nil {
			return ""
		}
		return err.Error()
	}()
	if errSet == "" {
		t.Fatalf("ProviderSetModel against failing custom endpoint should fail")
	}
	assertRedacted("ProviderSetModel error", errSet)
	assertRecordedRequests(t, "custom server", customRec.snapshot(), http.MethodGet, "/v1/models", "Bearer "+customKey, 1)
	assertRecordedRequests(t, "managed server", managedRec.snapshot(), http.MethodGet, "/v1/models", "", 0)

	// Audit and application log must not contain the raw custom key.
	rows, err := app.db.QueryContext(context.Background(), `SELECT detail FROM audit`)
	if err != nil {
		t.Fatalf("query audit: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var detail string
		if err := rows.Scan(&detail); err != nil {
			t.Fatalf("scan audit: %v", err)
		}
		assertRedacted("audit detail", detail)
	}
	assertRedacted("app log", logBuf.String())

	// Audit JSONL files must also never contain the raw custom key.
	entries, err := os.ReadDir(filepath.Join(workspace, "audit"))
	if err != nil {
		t.Fatalf("readdir audit: %v", err)
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(workspace, "audit", e.Name()))
		if err != nil {
			t.Fatalf("read audit JSONL: %v", err)
		}
		assertRedacted("audit JSONL", string(raw))
	}
}

func TestProviderActivateWhileCustomActiveUsesSubmittedKeyOnly(t *testing.T) {
	app, _, _ := newLeakTestApp(t)
	managedRec, customRec := &providerRequestRecorder{}, &providerRequestRecorder{}
	managed := newManagedProviderTestServer(t, managedRec)
	custom := newCustomProviderTestServer(t, customRec)
	t.Setenv("AGENT1337_API_BASE_URL", managed.URL+"/v1")

	const (
		customKey     = "CANARY-CUSTOM-ACTIVATE-8888"
		activationKey = "CANARY-MANAGED-ACTIVATE-9999"
	)
	saveAndActivateCustomProviderForTest(t, app, "Local", custom.URL+"/v1", customKey, "custom-model-1")
	managedRec.reset()
	customRec.reset()

	info, err := app.ProviderActivate(activationKey)
	if err != nil {
		t.Fatalf("ProviderActivate failed: %v", err)
	}
	if info.Custom {
		t.Fatalf("ProviderActivate must clear active custom provider")
	}
	assertRecordedRequests(t, "managed server", managedRec.snapshot(), http.MethodGet, "/v1/models", "Bearer "+activationKey, 1)
	assertRecordedRequests(t, "custom server", customRec.snapshot(), http.MethodGet, "/v1/models", "", 0)
	assertNoCredentialInRequests(t, "managed server", managedRec.snapshot(), customKey)

	managedRec.reset()
	if _, err := app.ProviderBalance(); err != nil {
		t.Fatalf("ProviderBalance after managed activation failed: %v", err)
	}
	assertRecordedRequests(t, "managed server", managedRec.snapshot(), http.MethodGet, "/api/me", "Bearer "+activationKey, 1)
	assertRecordedRequests(t, "custom server", customRec.snapshot(), http.MethodGet, "/v1/models", "", 0)

	managedRec.reset()
	if res := app.ProviderTest(); !res.Ok {
		t.Fatalf("ProviderTest after managed activation failed")
	}
	assertRecordedRequests(t, "managed server", managedRec.snapshot(), http.MethodGet, "/v1/models", "Bearer "+activationKey, 1)
	assertRecordedRequests(t, "custom server", customRec.snapshot(), http.MethodGet, "/v1/models", "", 0)
}
