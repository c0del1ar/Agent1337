package providerapi

// Tes custom provider (BYO endpoint): parse/validasi, ActiveCustom,
// dan ListModelsAt terhadap httptest (dengan/tanpa key, 401).

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseCustomProviders(t *testing.T) {
	raw := `[{"id":"cp_1","name":"Ollama","baseUrl":"http://localhost:11434/v1/","apiKey":"","model":""}]`
	list, err := ParseCustomProviders(raw)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(list) != 1 || list[0].BaseURL != "http://localhost:11434/v1" {
		t.Fatalf("trailing slash harus dibuang: %+v", list)
	}
	// ID kosong diisi otomatis.
	list2, err := ParseCustomProviders(`[{"name":"x","baseUrl":"https://a.example/v1"}]`)
	if err != nil || list2[0].ID == "" {
		t.Fatalf("id otomatis: %+v err=%v", list2, err)
	}
	// Bentuk salah ditolak.
	for _, bad := range []string{
		`[{"name":"","baseUrl":"https://a.example/v1"}]`,
		`[{"name":"x","baseUrl":"ftp://a.example"}]`,
		`[{"name":"x","baseUrl":"bukan-url"}]`,
		`[{"id":"a","name":"x","baseUrl":"https://a/v1"},{"id":"a","name":"y","baseUrl":"https://b/v1"}]`,
	} {
		if _, err := ParseCustomProviders(bad); err == nil {
			t.Errorf("harus ditolak: %s", bad)
		}
	}
	// Kosong/rusak = daftar kosong / error jelas.
	if l, err := ParseCustomProviders(""); err != nil || l != nil {
		t.Errorf("kosong harus nil-nil: %v %v", l, err)
	}
	if _, err := ParseCustomProviders("not-json"); err == nil {
		t.Error("rusak harus error")
	}
}

func TestActiveCustom(t *testing.T) {
	settings := map[string]string{
		SettingCustomProviders: `[{"id":"cp_1","name":"A","baseUrl":"https://a.example/v1","apiKey":"k1"},
			{"id":"cp_2","name":"B","baseUrl":"http://127.0.0.2:8080/v1"}]`,
		SettingCustomActive: `"cp_2"`, // JSON string bentuk settings
	}
	cp, ok := ActiveCustom(settings)
	if !ok || cp.ID != "cp_2" || cp.BaseURL != "http://127.0.0.2:8080/v1" {
		t.Fatalf("active = %+v ok=%v", cp, ok)
	}
	// Tanpa active → developer API.
	delete(settings, SettingCustomActive)
	if _, ok := ActiveCustom(settings); ok {
		t.Error("tanpa active harus false")
	}
	// Active menunjuk id hilang → false.
	settings[SettingCustomActive] = `"cp_ghost"`
	if _, ok := ActiveCustom(settings); ok {
		t.Error("id hilang harus false")
	}
}

func TestListModelsAt(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("path = %s, ingin /v1/models", r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		w.Write([]byte(`{"data":[{"id":"llama3"},{"id":"qwen2.5"}]}`))
	}))
	defer srv.Close()

	models, err := ListModelsAt(context.Background(), srv.URL+"/v1", "sekret")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if gotAuth != "Bearer sekret" {
		t.Errorf("auth header salah: %q", gotAuth)
	}
	if ModelIDs(models)[0] != "llama3" {
		t.Errorf("models = %v", models)
	}
	// Tanpa key (server lokal) — tanpa header Authorization.
	if _, err := ListModelsAt(context.Background(), srv.URL+"/v1", ""); err != nil {
		t.Fatalf("tanpa key harus boleh: %v", err)
	}
	// 401 → error auth.
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv2.Close()
	if _, err := ListModelsAt(context.Background(), srv2.URL+"/v1", "bad"); err == nil {
		t.Error("401 harus error")
	}
}

func TestEffectiveChatEndpointInfoCredentialOwnership(t *testing.T) {
	settings := map[string]string{
		SettingCustomProviders: `[{"id":"cp_1","name":"Local","baseUrl":"http://127.0.0.1:11434/v1","apiKey":""}]`,
		SettingCustomActive:    `"cp_1"`,
	}

	t.Run("custom active keyless keeps empty key and custom ownership", func(t *testing.T) {
		t.Setenv("AGENT1337_API_BASE_URL", "")
		base, key, custom, err := EffectiveChatEndpointInfo(settings)
		if err != nil {
			t.Fatalf("unexpected config error: %v", err)
		}
		if base != "http://127.0.0.1:11434/v1" || key != "" || !custom {
			t.Fatalf("custom endpoint ownership/precedence mismatch")
		}
	})

	t.Run("custom active keyed", func(t *testing.T) {
		t.Setenv("AGENT1337_API_BASE_URL", "")
		keyed := map[string]string{
			SettingCustomProviders: `[{"id":"cp_1","name":"Local","baseUrl":"http://127.0.0.1:11434/v1","apiKey":"custom-k"}]`,
			SettingCustomActive:    `"cp_1"`,
		}
		base, key, custom, err := EffectiveChatEndpointInfo(keyed)
		if err != nil {
			t.Fatalf("unexpected config error: %v", err)
		}
		if base != "http://127.0.0.1:11434/v1" || key != "custom-k" || !custom {
			t.Fatalf("keyed custom endpoint ownership mismatch")
		}
	})

	t.Run("explicit override keeps precedence and managed ownership", func(t *testing.T) {
		t.Setenv("AGENT1337_API_BASE_URL", "https://override.example/v1")
		base, key, custom, err := EffectiveChatEndpointInfo(settings)
		if err != nil {
			t.Fatalf("unexpected config error: %v", err)
		}
		if base != "https://override.example/v1" || key != "" || custom {
			t.Fatalf("override precedence/ownership mismatch")
		}
	})

	t.Run("managed default", func(t *testing.T) {
		t.Setenv("AGENT1337_API_BASE_URL", "")
		base, key, custom, err := EffectiveChatEndpointInfo(map[string]string{})
		if err != nil {
			t.Fatalf("unexpected config error: %v", err)
		}
		if base != BaseURL || key != "" || custom {
			t.Fatalf("managed default ownership mismatch")
		}
	})
}

func TestAnthropicKeylessDiscoveryAndPartialFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("anthropic-version") != "2023-06-01" || r.Header.Get("x-api-key") != "" || r.Header.Get("Authorization") != "" {
			t.Error("expected a keyless native request")
		}
		if r.URL.Path == "/unsupported/models" || r.URL.Query().Get("after_id") == "m1" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write([]byte(`{"data":[{"id":"m1"}],"last_id":"m1","has_more":true}`))
	}))
	defer srv.Close()
	if ids, err := ListModelsFor(context.Background(), srv.URL, "", ProtocolAnthropic); err == nil || len(ids) > 0 || IsDiscoveryUnsupported(err) {
		t.Fatal("partial discovery must fail closed", ids, err)
	}
	if _, err := ListModelsFor(context.Background(), srv.URL+"/unsupported", "", ProtocolAnthropic); !IsDiscoveryUnsupported(err) {
		t.Fatal("genuine unsupported discovery lost manual fallback", err)
	}
}
