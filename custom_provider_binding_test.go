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
	cp, err := app.CustomProviderActivate(id)
	if err != nil {
		t.Fatalf("activate: %v", err)
	}
	if cp.Model != "mistral-large" {
		t.Errorf("model otomatis = %q", cp.Model)
	}

	// ProviderGet mencerminkan endpoint custom.
	info := app.ProviderGet()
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
	info = app.ProviderGet()
	if info.Custom {
		t.Error("harus kembali ke Developer API")
	}

	// Aktivasi id hilang ditolak.
	if _, err := app.CustomProviderActivate("cp_ghost"); err == nil {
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
	if _, err := app.CustomProviderActivate(saved2.List[0].ID); err == nil {
		t.Fatal("key salah harus gagal aktivasi")
	}
	if info := app.ProviderGet(); info.Custom {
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
