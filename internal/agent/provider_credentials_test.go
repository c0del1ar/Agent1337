package agent

// Credential-isolation tests for ProviderFromSettings. Each test drives a
// real llm.Client StreamChat request to an httptest endpoint so endpoint
// selection and the outbound Authorization header are verified together.
// Synthetic canaries are compared only; raw keys are never logged.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"agent1337/internal/llm"
	"agent1337/internal/providerapi"
	"agent1337/internal/store"
)

type recordedChatRequest struct {
	method string
	path   string
	auth   string
	model  string
}

type chatRequestRecorder struct {
	mu   sync.Mutex
	reqs []recordedChatRequest
}

func (r *chatRequestRecorder) add(req *http.Request, model string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reqs = append(r.reqs, recordedChatRequest{
		method: req.Method,
		path:   req.URL.Path,
		auth:   req.Header.Get("Authorization"),
		model:  model,
	})
}

func (r *chatRequestRecorder) snapshot() []recordedChatRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]recordedChatRequest(nil), r.reqs...)
}

func newChatEndpointTestServer(t *testing.T, rec *chatRequestRecorder) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		rec.add(r, body.Model)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\n")
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func openProviderTestDB(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func setTestSetting(t *testing.T, db *store.DB, key, value string) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal setting %s: %v", key, err)
	}
	if err := db.SetSetting(context.Background(), key, string(raw)); err != nil {
		t.Fatalf("set setting %s: %v", key, err)
	}
}

func configureTestCustomProvider(t *testing.T, db *store.DB, baseURL, apiKey, model string) {
	t.Helper()
	list, err := json.Marshal([]providerapi.CustomProvider{{
		ID:      "cp_test",
		Name:    "Test Custom",
		BaseURL: baseURL,
		APIKey:  apiKey,
		Model:   model,
	}})
	if err != nil {
		t.Fatalf("marshal custom providers: %v", err)
	}
	setTestSetting(t, db, providerapi.SettingCustomProviders, string(list))
	setTestSetting(t, db, providerapi.SettingCustomActive, "cp_test")
}

func runOutboundTestChat(t *testing.T, clientFn ClientFunc) {
	t.Helper()
	client, err := clientFn(context.Background())
	if err != nil {
		t.Fatalf("clientFn: %v", err)
	}
	res, err := client.StreamChat(context.Background(), llm.Request{
		Messages: []llm.Message{{Role: llm.RoleUser, Content: "ping"}},
	}, func(llm.StreamEvent) error { return nil })
	if err != nil {
		t.Fatalf("StreamChat: %v", err)
	}
	if res.Content != "ok" {
		t.Fatalf("StreamChat content mismatch")
	}
}

func assertChatRequests(t *testing.T, label string, got []recordedChatRequest, wantPath, wantAuth, wantModel string, wantCount int) {
	t.Helper()
	if len(got) != wantCount {
		t.Errorf("%s: request count = %d, want %d", label, len(got), wantCount)
		return
	}
	for i, req := range got {
		if req.method != http.MethodPost {
			t.Errorf("%s: request %d method = %q, want POST", label, i, req.method)
		}
		if req.path != wantPath {
			t.Errorf("%s: request %d path = %q, want %q", label, i, req.path, wantPath)
		}
		if req.auth != wantAuth {
			t.Errorf("%s: request %d Authorization did not match expected credential", label, i)
		}
		if req.model != wantModel {
			t.Errorf("%s: request %d model = %q, want %q", label, i, req.model, wantModel)
		}
	}
}

func TestProviderFromSettingsCustomKeyedUsesCustomCredential(t *testing.T) {
	db := openProviderTestDB(t)
	customRec := &chatRequestRecorder{}
	custom := newChatEndpointTestServer(t, customRec)
	const (
		customKey  = "CANARY-CHAT-CUSTOM-1111"
		managedKey = "CANARY-CHAT-MANAGED-2222"
	)
	configureTestCustomProvider(t, db, custom.URL+"/v1", customKey, "custom-model")
	setTestSetting(t, db, "provider.model", "managed-model")
	setTestSetting(t, db, "provider.api_key", managedKey)
	t.Setenv("AGENT1337_API_BASE_URL", "")
	t.Setenv("AGENT1337_API_KEY", managedKey)

	managedKeyCalls := 0
	clientFn := ProviderFromSettings(db, func() (string, error) {
		managedKeyCalls++
		return managedKey, nil
	}, "")
	runOutboundTestChat(t, clientFn)

	if managedKeyCalls != 0 {
		t.Errorf("managed keyFunc called for active custom provider")
	}
	reqs := customRec.snapshot()
	assertChatRequests(t, "custom endpoint", reqs, "/v1/chat/completions", "Bearer "+customKey, "custom-model", 1)
	for _, req := range reqs {
		if strings.Contains(req.auth, managedKey) {
			t.Errorf("managed credential sent to custom chat endpoint")
		}
	}
}

func TestProviderFromSettingsKeylessCustomNeverUsesManagedCredential(t *testing.T) {
	db := openProviderTestDB(t)
	customRec := &chatRequestRecorder{}
	custom := newChatEndpointTestServer(t, customRec)
	const managedKey = "CANARY-CHAT-MANAGED-3333"
	configureTestCustomProvider(t, db, custom.URL+"/v1", "", "local-model")
	setTestSetting(t, db, "provider.model", "managed-model")
	setTestSetting(t, db, "provider.api_key", managedKey)
	t.Setenv("AGENT1337_API_BASE_URL", "")
	t.Setenv("AGENT1337_API_KEY", managedKey)

	managedKeyCalls := 0
	clientFn := ProviderFromSettings(db, func() (string, error) {
		managedKeyCalls++
		return managedKey, nil
	}, "")
	runOutboundTestChat(t, clientFn)

	if managedKeyCalls != 0 {
		t.Errorf("managed keyFunc called for keyless active custom provider")
	}
	reqs := customRec.snapshot()
	assertChatRequests(t, "custom endpoint", reqs, "/v1/chat/completions", "", "local-model", 1)
	for _, req := range reqs {
		if req.auth != "" || strings.Contains(req.auth, managedKey) {
			t.Errorf("managed Authorization header sent to keyless custom endpoint")
		}
	}
}

func TestProviderFromSettingsManagedActiveUsesManagedCredential(t *testing.T) {
	db := openProviderTestDB(t)
	managedRec, customRec := &chatRequestRecorder{}, &chatRequestRecorder{}
	managed := newChatEndpointTestServer(t, managedRec)
	_ = newChatEndpointTestServer(t, customRec)
	const managedKey = "CANARY-CHAT-MANAGED-4444"
	setTestSetting(t, db, "provider.model", "managed-model")
	t.Setenv("AGENT1337_API_BASE_URL", managed.URL+"/v1")

	managedKeyCalls := 0
	clientFn := ProviderFromSettings(db, func() (string, error) {
		managedKeyCalls++
		return managedKey, nil
	}, "")
	runOutboundTestChat(t, clientFn)

	if managedKeyCalls != 1 {
		t.Errorf("managed keyFunc calls = %d, want 1", managedKeyCalls)
	}
	assertChatRequests(t, "managed endpoint", managedRec.snapshot(), "/v1/chat/completions", "Bearer "+managedKey, "managed-model", 1)
	assertChatRequests(t, "custom endpoint", customRec.snapshot(), "/v1/chat/completions", "", "", 0)
}

func TestProviderFromSettingsEndpointOverridePrecedence(t *testing.T) {
	db := openProviderTestDB(t)
	overrideRec, customRec := &chatRequestRecorder{}, &chatRequestRecorder{}
	override := newChatEndpointTestServer(t, overrideRec)
	_ = newChatEndpointTestServer(t, customRec)
	const (
		customKey  = "CANARY-CHAT-CUSTOM-5555"
		managedKey = "CANARY-CHAT-MANAGED-6666"
	)
	configureTestCustomProvider(t, db, "https://custom.invalid/v1", customKey, "custom-model")
	setTestSetting(t, db, "provider.model", "managed-model")
	t.Setenv("AGENT1337_API_BASE_URL", override.URL)

	managedKeyCalls := 0
	clientFn := ProviderFromSettings(db, func() (string, error) {
		managedKeyCalls++
		return managedKey, nil
	}, "")
	runOutboundTestChat(t, clientFn)

	if managedKeyCalls != 1 {
		t.Errorf("managed keyFunc calls = %d, want 1 for override", managedKeyCalls)
	}
	assertChatRequests(t, "override endpoint", overrideRec.snapshot(), "/chat/completions", "Bearer "+managedKey, "managed-model", 1)
	assertChatRequests(t, "custom endpoint", customRec.snapshot(), "/v1/chat/completions", "", "", 0)
	for _, req := range overrideRec.snapshot() {
		if strings.Contains(req.auth, customKey) {
			t.Errorf("custom credential sent to override endpoint")
		}
	}
}

func TestProviderFromSettingsInvalidOrMissingActiveCustomFailsClosed(t *testing.T) {
	t.Run("invalid active route never falls back to managed credentials", func(t *testing.T) {
		db := openProviderTestDB(t)
		const managedKey = "CANARY-CHAT-MANAGED-INVALID-1111"
		const customKey = "CANARY-CHAT-CUSTOM-INVALID-2222"
		setTestSetting(t, db, providerapi.SettingCustomProviders,
			fmt.Sprintf(`[{"id":"cp_bad","name":"Bad","baseUrl":"http://127.0.0.1:1/v1?token=x","apiKey":%q,"model":"m1"}]`, customKey))
		setTestSetting(t, db, providerapi.SettingCustomActive, "cp_bad")
		setTestSetting(t, db, "provider.model", "managed-model")
		setTestSetting(t, db, "provider.api_key", managedKey)
		t.Setenv("AGENT1337_API_BASE_URL", "")
		t.Setenv("AGENT1337_API_KEY", "")

		keyFuncCalls := 0
		clientFn := ProviderFromSettings(db, func() (string, error) {
			keyFuncCalls++
			return managedKey, nil
		}, "")
		if _, err := clientFn(context.Background()); err == nil {
			t.Fatal("invalid active custom route must fail closed")
		} else if strings.Contains(err.Error(), customKey) || strings.Contains(err.Error(), managedKey) {
			t.Fatalf("configuration error leaked credential: %v", err)
		}
		if keyFuncCalls != 0 {
			t.Fatalf("managed credential consulted for invalid active custom route")
		}
	})

	t.Run("missing active provider id fails closed", func(t *testing.T) {
		db := openProviderTestDB(t)
		const managedKey = "CANARY-CHAT-MANAGED-MISSING-3333"
		setTestSetting(t, db, providerapi.SettingCustomProviders,
			`[{"id":"cp1","name":"Valid","baseUrl":"http://127.0.0.1:1/v1","apiKey":"k","model":"m1"}]`)
		setTestSetting(t, db, providerapi.SettingCustomActive, "cp_missing")
		setTestSetting(t, db, "provider.api_key", managedKey)
		t.Setenv("AGENT1337_API_BASE_URL", "")
		t.Setenv("AGENT1337_API_KEY", "")

		keyFuncCalls := 0
		clientFn := ProviderFromSettings(db, func() (string, error) {
			keyFuncCalls++
			return managedKey, nil
		}, "")
		if _, err := clientFn(context.Background()); err == nil {
			t.Fatal("missing active custom ID must fail closed")
		}
		if keyFuncCalls != 0 {
			t.Fatalf("managed credential consulted for missing active custom route")
		}
	})

	t.Run("active custom without model fails closed without managed model fallback", func(t *testing.T) {
		db := openProviderTestDB(t)
		custom := newChatEndpointTestServer(t, &chatRequestRecorder{})
		const customKey = "CANARY-CHAT-CUSTOM-NOMODEL-4444"
		const managedKey = "CANARY-CHAT-MANAGED-NOMODEL-5555"
		configureTestCustomProvider(t, db, custom.URL+"/v1", customKey, "")
		setTestSetting(t, db, "provider.model", "managed-model")
		setTestSetting(t, db, "provider.api_key", managedKey)
		t.Setenv("AGENT1337_API_BASE_URL", "")
		t.Setenv("AGENT1337_API_KEY", "")

		keyFuncCalls := 0
		clientFn := ProviderFromSettings(db, func() (string, error) {
			keyFuncCalls++
			return managedKey, nil
		}, "")
		if _, err := clientFn(context.Background()); err == nil || !strings.Contains(err.Error(), "no model") {
			t.Fatalf("active custom without model must fail, got %v", err)
		}
		if keyFuncCalls != 0 {
			t.Fatalf("managed credential/model used for active custom route")
		}
	})

	t.Run("persisted managed endpoint collision fails before credentials", func(t *testing.T) {
		db := openProviderTestDB(t)
		const managedKey = "CANARY-CHAT-MANAGED-COLLIDE-6666"
		const customKey = "CANARY-CHAT-CUSTOM-COLLIDE-7777"
		setTestSetting(t, db, providerapi.SettingCustomProviders,
			fmt.Sprintf(`[{"id":"cp_collide","name":"Collide","baseUrl":%q,"apiKey":%q,"model":"m1"}]`,
				providerapi.BaseURL, customKey))
		setTestSetting(t, db, providerapi.SettingCustomActive, "cp_collide")
		setTestSetting(t, db, "provider.model", "managed-model")
		setTestSetting(t, db, "provider.api_key", managedKey)
		t.Setenv("AGENT1337_API_BASE_URL", "")
		t.Setenv("AGENT1337_API_KEY", "")

		keyFuncCalls := 0
		clientFn := ProviderFromSettings(db, func() (string, error) {
			keyFuncCalls++
			return managedKey, nil
		}, "")
		if _, err := clientFn(context.Background()); err == nil ||
			!strings.Contains(strings.ToLower(err.Error()), "managed agent1337 developer api endpoint") {
			t.Fatalf("collision must fail closed, got %v", err)
		}
		if keyFuncCalls != 0 {
			t.Fatalf("managed credential consulted for colliding custom endpoint")
		}
	})
}

func TestProviderFromSettingsValidCustomWithInvalidInactiveEntry(t *testing.T) {
	db := openProviderTestDB(t)
	customRec := &chatRequestRecorder{}
	custom := newChatEndpointTestServer(t, customRec)
	const customKey = "CANARY-CHAT-VALID-CUSTOM-8888"
	const managedKey = "CANARY-CHAT-MANAGED-UNUSED-9999"
	list := fmt.Sprintf(`[{"id":"cp_bad","name":"Bad","baseUrl":"http://127.0.0.1:1/v1?token=x","apiKey":"bad-key","model":"x"},`+
		`{"id":"cp_good","name":"Good","baseUrl":%q,"apiKey":%q,"model":"custom-model"}]`, custom.URL+"/v1", customKey)
	setTestSetting(t, db, providerapi.SettingCustomProviders, list)
	setTestSetting(t, db, providerapi.SettingCustomActive, "cp_good")
	setTestSetting(t, db, "provider.model", "managed-model")
	setTestSetting(t, db, "provider.api_key", managedKey)
	t.Setenv("AGENT1337_API_BASE_URL", "")
	t.Setenv("AGENT1337_API_KEY", "")

	keyFuncCalls := 0
	clientFn := ProviderFromSettings(db, func() (string, error) {
		keyFuncCalls++
		return managedKey, nil
	}, "")
	runOutboundTestChat(t, clientFn)
	if keyFuncCalls != 0 {
		t.Fatalf("managed keyFunc called for valid active custom route")
	}
	assertChatRequests(t, "valid custom", customRec.snapshot(), "/v1/chat/completions", "Bearer "+customKey, "custom-model", 1)
}

func TestProviderFromSettingsExplicitOverrideWinsOverInvalidActiveCustom(t *testing.T) {
	db := openProviderTestDB(t)
	overrideRec := &chatRequestRecorder{}
	override := newChatEndpointTestServer(t, overrideRec)
	const (
		customKey  = "CANARY-CHAT-CUSTOM-OVERRIDE-1313"
		managedKey = "CANARY-CHAT-MANAGED-OVERRIDE-1414"
	)
	setTestSetting(t, db, providerapi.SettingCustomProviders,
		fmt.Sprintf(`[{"id":"cp_bad","name":"Bad","baseUrl":"http://127.0.0.1:1/v1?token=x","apiKey":%q,"model":"custom-model"}]`, customKey))
	setTestSetting(t, db, providerapi.SettingCustomActive, "cp_bad")
	setTestSetting(t, db, "provider.model", "managed-model")
	t.Setenv("AGENT1337_API_BASE_URL", override.URL+"/v1")

	keyFuncCalls := 0
	clientFn := ProviderFromSettings(db, func() (string, error) {
		keyFuncCalls++
		return managedKey, nil
	}, "")
	runOutboundTestChat(t, clientFn)
	if keyFuncCalls != 1 {
		t.Fatalf("explicit override should use managed credential once, got %d", keyFuncCalls)
	}
	assertChatRequests(t, "override", overrideRec.snapshot(), "/v1/chat/completions", "Bearer "+managedKey, "managed-model", 1)
	for _, req := range overrideRec.snapshot() {
		if strings.Contains(req.auth, customKey) {
			t.Fatalf("custom credential sent to explicit override endpoint")
		}
	}
}
