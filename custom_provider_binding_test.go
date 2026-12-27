package main

// Round-trip custom provider (BYO): simpan → aktivasi (uji /models di
// httptest) → ProviderGet memakai endpoint custom → pilihan model
// tersimpan di entry → deactivate kembali ke Developer API. Key custom
// tidak pernah muncul di audit.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"agent1337/internal/providerapi"
)

func customProviderFixture(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("path = %s, ingin /v1/models", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer cp-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`{"data":[{"id":"mistral-large"},{"id":"mistral-small"}]}`))
	}))
}

func TestCustomProviderFlow(t *testing.T) {
	app := newWorkspaceTestApp(t)
	srv := customProviderFixture(t)
	t.Cleanup(srv.Close)

	// Simpan satu provider.
	saved, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		Name: "Mistral", BaseURL: srv.URL + "/v1", APIKey: "cp-key",
	}})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if len(saved.List) != 1 || saved.List[0].ID == "" {
		t.Fatalf("list = %+v", saved.List)
	}
	id := saved.List[0].ID

	// Aktivasi: /models diuji, model pertama dipilih otomatis.
	res, err := app.CustomProviderActivate(id, ProviderActivationOptions{})
	cp := res.Provider
	if err != nil || res.Outcome != "activated" {
		t.Fatalf("activate: outcome=%q err=%v", res.Outcome, err)
	}
	if cp.Model != "mistral-large" {
		t.Errorf("model otomatis = %q", cp.Model)
	}

	// ProviderGet mencerminkan endpoint custom.
	info, _ := app.ProviderGet()
	if !info.Custom || info.CustomName != "Mistral" || info.BaseURL != srv.URL+"/v1" {
		t.Fatalf("info = %+v", info)
	}
	if info.Model != "mistral-large" {
		t.Errorf("model aktif = %q", info.Model)
	}
	if !contains(info.Models, "mistral-small") {
		t.Errorf("models cache = %v", info.Models)
	}

	// Pilihan model tersimpan ke entry custom.
	if _, err := app.ProviderSetModel("mistral-small"); err != nil {
		t.Fatalf("set model: %v", err)
	}
	cur, _ := app.CustomProvidersList()
	if cur.Active != id || cur.List[0].Model != "mistral-small" {
		t.Errorf("model tidak tersimpan di entry: %+v active=%s", cur.List, cur.Active)
	}
	// Model asing ditolak.
	if _, err := app.ProviderSetModel("gpt-imaginary"); err == nil {
		t.Error("model asing harus ditolak")
	}

	// Deactivate → kembali Developer API.
	if err := app.CustomProviderDeactivate(); err != nil {
		t.Fatalf("deactivate: %v", err)
	}
	info, _ = app.ProviderGet()
	if info.Custom {
		t.Error("harus kembali ke Developer API")
	}

	// Aktivasi id hilang ditolak.
	if res, err := app.CustomProviderActivate("cp_ghost", ProviderActivationOptions{}); err == nil || res.Outcome != "blocked" {
		t.Error("id hilang harus ditolak")
	}
}

func TestCustomProviderActivateTestsEndpoint(t *testing.T) {
	app := newWorkspaceTestApp(t)
	// Server mati: aktivasi gagal dan TIDAK mengubah active.
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(dead.Close)
	saved2, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		Name: "Bad", BaseURL: dead.URL + "/v1", APIKey: "wrong",
	}})
	if err != nil {
		t.Fatal(err)
	}
	act, actErr := app.CustomProviderActivate(saved2.List[0].ID, ProviderActivationOptions{})
	if actErr != nil || act.Outcome != "blocked" || act.FailureKind != string(providerapi.FailureAuth) {
		t.Fatalf("key salah harus gagal aktivasi: outcome=%q kind=%q err=%v", act.Outcome, act.FailureKind, actErr)
	}
	if info, _ := app.ProviderGet(); info.Custom {
		t.Error("aktivasi gagal tidak boleh mengubah provider aktif")
	}
}

func TestCustomProviderKeyNeverAudited(t *testing.T) {
	app := newWorkspaceTestApp(t)
	if _, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		Name: "X", BaseURL: "https://x.example/v1", APIKey: "super-secret-key-123",
	}}); err != nil {
		t.Fatal(err)
	}
	// Audit event settings.change hanya boleh memuat NAMA provider.
	rows, err := app.db.QueryContext(context.Background(),
		`SELECT detail FROM audit ORDER BY rowid DESC LIMIT 10`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var detail string
		if err := rows.Scan(&detail); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(detail, "super-secret-key-123") {
			t.Fatalf("key custom bocor ke audit: %s", detail)
		}
	}
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

func TestCustomProviderActivateWithoutModelsEndpoint(t *testing.T) {
	app := newWorkspaceTestApp(t)
	// Endpoint tanpa /models yang berfungsi (mis. lapisan kompat
	// Anthropic): aktivasi sah hanya bila user memasang model manual.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)

	// Tanpa model → ditolak.
	v, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		Name: "Anthropic", BaseURL: srv.URL + "/v1", APIKey: "sk-ant-x",
	}})
	if err != nil {
		t.Fatal(err)
	}
	blocked, err := app.CustomProviderActivate(v.List[0].ID, ProviderActivationOptions{})
	if err != nil || blocked.Outcome != "blocked" || blocked.FailureKind != string(providerapi.FailureModelUnavailable) {
		t.Fatalf("tanpa model + /models mati harus ditolak: outcome=%q kind=%q err=%v", blocked.Outcome, blocked.FailureKind, err)
	}

	// Dengan model manual → aktif tak terverifikasi, model dipakai apa adanya.
	v, err = app.CustomProvidersSave([]providerapi.CustomProvider{{
		Name: "Anthropic", BaseURL: srv.URL + "/v1", APIKey: "sk-ant-x",
		Model: "claude-sonnet-4-5",
	}})
	if err != nil {
		t.Fatal(err)
	}
	confirm, err := app.CustomProviderActivate(v.List[0].ID, ProviderActivationOptions{})
	if err != nil || confirm.Outcome != "confirmation_required" || confirm.ConfirmationToken == "" {
		t.Fatalf("manual model activation must request confirmation: outcome=%q token=%q err=%v", confirm.Outcome, confirm.ConfirmationToken, err)
	}
	if info, _ := app.ProviderGet(); info.Custom {
		t.Fatal("confirmation_required must not activate the provider")
	}
	res, err := app.CustomProviderActivate(v.List[0].ID, ProviderActivationOptions{ConfirmationToken: confirm.ConfirmationToken})
	if err != nil || res.Outcome != "activated" || res.Verification != providerapi.VerificationActiveUnverified {
		t.Fatalf("activate unverified: outcome=%q verification=%q err=%v", res.Outcome, res.Verification, err)
	}
	cp := res.Provider
	if cp.Model != "claude-sonnet-4-5" {
		t.Errorf("model manual tertimpa: %q", cp.Model)
	}
	info, _ := app.ProviderGet()
	if !info.Custom || info.Model != "claude-sonnet-4-5" || info.Verification != providerapi.VerificationActiveUnverified {
		t.Errorf("info = %+v", info)
	}
}

func TestProviderPresetsCatalog(t *testing.T) {
	presets := providerapi.ProviderPresets()
	found := map[string]bool{}
	for _, p := range presets {
		found[p.ID] = true
		if p.Name == "" || !strings.HasPrefix(p.BaseURL, "http") {
			t.Errorf("preset %q tidak lengkap: %+v", p.ID, p)
		}
	}
	for _, want := range []string{"anthropic", "openai", "gemini", "xai", "mistral", "openrouter", "ollama"} {
		if !found[want] {
			t.Errorf("preset %q hilang", want)
		}
	}
	// Anthropic: endpoint kompatibilitas OpenAI + model default terisi.
	for _, p := range presets {
		if p.ID == "anthropic" && (p.DefaultModel == "" || !strings.Contains(p.BaseURL, "anthropic.com/v1")) {
			t.Errorf("preset anthropic salah: %+v", p)
		}
	}
}

func TestCustomProviderModels(t *testing.T) {
	app := newWorkspaceTestApp(t)
	srv := customProviderFixture(t)
	t.Cleanup(srv.Close)
	v, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		Name: "Mistral", BaseURL: srv.URL + "/v1", APIKey: "cp-key",
	}})
	if err != nil {
		t.Fatal(err)
	}
	ids, err := app.CustomProviderModels(v.List[0].ID)
	if err != nil || len(ids) != 2 || ids[0] != "mistral-large" {
		t.Fatalf("models = %v err=%v", ids, err)
	}
	if _, err := app.CustomProviderModels("cp_ghost"); err == nil {
		t.Error("id asing harus error")
	}
}

func TestCustomProviderEmptyKey(t *testing.T) {
	app := newWorkspaceTestApp(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[{"id":"llama3:8b"},{"id":"qwen2.5:14b"}]}`))
	}))
	t.Cleanup(srv.Close)

	// Ollama/local style: no API key
	saved, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		Name: "Ollama", BaseURL: srv.URL + "/v1", APIKey: "",
	}})
	if err != nil {
		t.Fatal(err)
	}

	_, err = app.CustomProviderActivate(saved.List[0].ID, ProviderActivationOptions{})
	if err != nil {
		t.Fatalf("activate: %v", err)
	}

	// Should not error with "belum ada API key"
	models, err := app.ProviderModels()
	if err != nil {
		t.Fatalf("ProviderModels failed with empty API key on active custom provider: %v", err)
	}
	if len(models) != 2 || models[0] != "llama3:8b" {
		t.Fatalf("unexpected models: %v", models)
	}

	// Should allow selecting model
	info, err := app.ProviderSetModel("qwen2.5:14b")
	if err != nil {
		t.Fatalf("ProviderSetModel failed with empty API key on active custom provider: %v", err)
	}
	if info.Model != "qwen2.5:14b" {
		t.Fatalf("expected model qwen2.5:14b, got %s", info.Model)
	}
}
