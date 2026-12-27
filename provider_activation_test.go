package main

// Pengujian aktivasi Developer API (PLAN/09): key user divalidasi ke
// gateway, model dipilih gateway, saldo/usage dibaca dari /api/me.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProviderActivateFlow(t *testing.T) {
	app, _, _ := newLeakTestApp(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer dev-key-canary-42" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"gateway-model-7"},{"id":"other"}]}`))
		case "/api/me":
			_, _ = w.Write([]byte(`{"id":"acct-1","credit_balance":42.5,"usage":{"requests":3,"credits_used":1.5}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	t.Setenv("AGENT1337_API_BASE_URL", srv.URL)

	// Key salah → error ramah dari ErrAuth.
	if _, err := app.ProviderActivate("wrong-key"); err == nil {
		t.Fatal("key salah harusnya ditolak")
	} else if want := "api key tidak valid atau dicabut"; !strings.Contains(err.Error(), want) {
		t.Errorf("pesan error = %q, ingin mengandung %q", err.Error(), want)
	}

	// Aktivasi sukses: model DIPILIH GATEWAY (entri pertama).
	info, err := app.ProviderActivate("dev-key-canary-42")
	if err != nil {
		t.Fatalf("ProviderActivate: %v", err)
	}
	if info.Model != "gateway-model-7" {
		t.Errorf("model = %s, ingin gateway-model-7 (pilihan gateway)", info.Model)
	}
	if !info.HasKey || info.KeyMask == "" {
		t.Errorf("info = %+v", info)
	}
	if info.BaseURL != srv.URL {
		t.Errorf("baseUrl = %s, ingin endpoint efektif %s", info.BaseURL, srv.URL)
	}

	// Saldo + usage dari /api/me.
	acct, err := app.ProviderBalance()
	if err != nil {
		t.Fatalf("ProviderBalance: %v", err)
	}
	if acct.CreditBalance == nil || *acct.CreditBalance != 42.5 {
		t.Errorf("balance = %v", acct.CreditBalance)
	}
	if acct.Usage == nil || acct.Usage.Requests != 3 {
		t.Errorf("usage = %+v", acct.Usage)
	}

	// Aktif tanpa key di ProviderActivate → error jelas.
	if _, err := app.ProviderActivate(""); err == nil {
		t.Fatal("aktivasi dengan key kosong harusnya error")
	}

	// Model tersimpan dipakai lagi setelah restart-logika clientFn:
	// verifikasi settings DB berisi model gateway.
	settings, err := app.db.AllSettings(app.ctx)
	if err != nil {
		t.Fatalf("AllSettings: %v", err)
	}
	var stored string
	if err := json.Unmarshal([]byte(settings["provider.model"]), &stored); err != nil || stored != "gateway-model-7" {
		t.Errorf("provider.model tersimpan = %q (%v)", stored, err)
	}
}

// TestProviderModelChoice memverifikasi user bisa memilih model sendiri
// (bukan lagi dipilih gateway diam-diam): ProviderModels mengembalikan
// daftar gateway, ProviderSetModel menyimpan pilihan yang divalidasi ke
// daftar gateway, dan menolak model yang tidak ditawarkan.
func TestProviderModelChoice(t *testing.T) {
	app, _, _ := newLeakTestApp(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer dev-key-canary-42" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"gateway-model-7"},{"id":"big-reasoning"},{"id":"fast-cheap"}]}`))
		case "/api/me":
			_, _ = w.Write([]byte(`{"id":"acct-1","credit_balance":42.5}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	t.Setenv("AGENT1337_API_BASE_URL", srv.URL)

	if _, err := app.ProviderActivate("dev-key-canary-42"); err != nil {
		t.Fatalf("ProviderActivate: %v", err)
	}

	// Daftar model dari gateway muncul di ProviderGet dan ProviderModels.
	got, err := app.ProviderModels()
	if err != nil {
		t.Fatalf("ProviderModels: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("jumlah model = %d, ingin 3", len(got))
	}
	info, _ := app.ProviderGet()
	if len(info.Models) != 3 {
		t.Fatalf("ProviderGet.Models = %v, ingin 3 entri", info.Models)
	}

	// User memilih model ketiga.
	sel, err := app.ProviderSetModel("fast-cheap")
	if err != nil {
		t.Fatalf("ProviderSetModel: %v", err)
	}
	if sel.Model != "fast-cheap" {
		t.Errorf("model terpilih = %q, ingin fast-cheap", sel.Model)
	}

	// Model yang tidak ditawarkan gateway ditolak.
	if _, err := app.ProviderSetModel("rogue-model"); err == nil {
		t.Fatal("ProviderSetModel dengan model ilegal harusnya error")
	}
}
