package programs

// Tes watcher scope (issue #30): diff entri (tambah/hapus/ubah field),
// sync ganda tanpa delta ganda, hanya proyek opt-in yang di-watch, dan
// berhenti setelah settings scope dihapus (detach).

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"time"
)

func entry(kind, value string, bounty bool) ScopeEntry {
	return ScopeEntry{ID: "se_" + kind + value, Kind: kind, Value: value,
		Bounty: bounty, Source: "synced"}
}

func TestDiffScopes(t *testing.T) {
	old := []ScopeEntry{entry(KindDomain, "a.com", true), entry(KindDomain, "b.com", false), entry(KindWildcardDomain, "*.c.com", false)}
	cur := []ScopeEntry{entry(KindDomain, "a.com", false), entry(KindWildcardDomain, "*.d.com", true), entry(KindDomain, "Extra.COM", false)}
	d := DiffScopes(old, cur)
	if len(d.Added) != 2 { // baru: *.d.com dan Extra.COM (case-insensitive)
		t.Fatalf("added = %+v, ingin 2", d.Added)
	}
	if len(d.Removed) != 2 { // hilang: b.com dan *.c.com
		t.Fatalf("removed = %+v, ingin 2", d.Removed)
	}
	if len(d.Changed) != 1 || d.Changed[0].Field != "bounty" || d.Changed[0].From != "true" || d.Changed[0].To != "false" {
		t.Fatalf("changed = %+v, ingin bounty a.com true→false", d.Changed)
	}
	if (DeltaScope{}).Empty() != true || d.Empty() {
		t.Error("Empty salah")
	}
}

// h1ScopeServer fixture H1 dengan scope yang bisa diganti antar panggilan.
func h1ScopeServer(t *testing.T, scopes func() []string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"data": map[string]any{
				"team": map[string]any{
					"name": "Acme", "handle": "acme", "policy_url": "https://hackerone.com/acme",
					"structured_scopes": map[string]any{
						"pageInfo": map[string]any{"hasNextPage": false},
						"edges":    []any{},
					},
				},
			},
		}
		edges := []any{}
		for _, v := range scopes() {
			edges = append(edges, map[string]any{"node": map[string]any{
				"asset_identifier": v, "asset_type": "DOMAIN",
				"eligibility": "eligible", "eligibility_for_bounty": true,
			}})
		}
		resp["data"].(map[string]any)["team"].(map[string]any)["structured_scopes"].(map[string]any)["edges"] = edges
		_ = json.NewEncoder(w).Encode(resp)
	}))
}

func TestWatchOnceOptInAndDelta(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	if err := db.SetSetting(ctx, "workspaces.list", `[{"id":"ws_1","name":"a","path":"/tmp/a"}]`); err != nil {
		t.Fatal(err)
	}
	if err := Save(ctx, db, "ws_1", ScopeConfig{Watch: true, Handle: "acme"}); err != nil {
		t.Fatal(err)
	}
	// ws_1 belum terdaftar di settings-list? sudah. Tapi ws_1 config: watch on.

	// Holder slice: closure fixture membaca ISI variabel saat request —
	// mengganti `cur` di test mengubah respons server berikutnya.
	cur := []string{"acme.com", "api.acme.com"}
	srv := h1ScopeServer(t, func() []string { return cur })
	t.Cleanup(srv.Close)
	hackerOneEndpoint = srv.URL
	t.Cleanup(func() { hackerOneEndpoint = "https://api.hackerone.com/graphql" })

	// Sinkron PERTAMA: baseline, delta kosong (impor awal bukan perubahan).
	if n := WatchOnce(ctx, db, "tok", srv.Client(), nil); n != 0 {
		t.Fatalf("sync pertama tidak boleh dihitung delta: n=%d", n)
	}
	cfg, _ := Load(ctx, db, "ws_1")
	if len(cfg.Entries) != 2 {
		t.Fatalf("entri sync pertama salah: %+v", cfg.Entries)
	}

	// Majukan waktu supaya interval 6 jam sudah lewat (WatchOnce
	// memakai LastCheckAt dari config).
	cfg.LastCheckAt = time.Now().Add(-7 * time.Hour).Unix()
	if err := Save(ctx, db, "ws_1", cfg); err != nil {
		t.Fatal(err)
	}

	// Scope berubah: api.acme.com hilang, new.acme.com muncul.
	cur = []string{"acme.com", "new.acme.com"}
	var audited []DeltaScope
	if n := WatchOnce(ctx, db, "tok", srv.Client(), func(_ string, d DeltaScope) { audited = append(audited, d) }); n != 1 {
		t.Fatalf("delta kedua harus terdeteksi: n=%d", n)
	}
	if len(audited) != 1 {
		t.Fatalf("audit callback: %d", len(audited))
	}
	d := audited[0]
	if len(d.Added) != 1 || d.Added[0].Value != "new.acme.com" {
		t.Errorf("added = %+v", d.Added)
	}
	if len(d.Removed) != 1 || d.Removed[0].Value != "api.acme.com" {
		t.Errorf("removed = %+v", d.Removed)
	}
	// Delta tersimpan di config.
	cfg, _ = Load(ctx, db, "ws_1")
	if cfg.LastDelta.Empty() || len(cfg.LastDelta.Added) != 1 {
		t.Errorf("lastDelta tidak tersimpan: %+v", cfg.LastDelta)
	}

	// Sync ulang TANPA perubahan (interval dimajukan lagi): tidak ada
	// delta/audit baru.
	cfg, _ = Load(ctx, db, "ws_1")
	cfg.LastCheckAt = time.Now().Add(-7 * time.Hour).Unix()
	if err := Save(ctx, db, "ws_1", cfg); err != nil {
		t.Fatal(err)
	}
	if n := WatchOnce(ctx, db, "tok", srv.Client(), func(_ string, d DeltaScope) { audited = append(audited, d) }); n != 0 {
		t.Errorf("sync tanpa perubahan tidak boleh delta: n=%d", n)
	}
	// Delta lama TIDAK terhapus (belum tentu sudah dibaca).
	cfg, _ = Load(ctx, db, "ws_1")
	if cfg.LastDelta.Empty() {
		t.Error("delta lama tidak boleh terhapus oleh sync tanpa perubahan")
	}
}

func TestWatchOnlyOptInAndStopsAfterDetach(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	if err := db.SetSetting(ctx, "workspaces.list",
		`[{"id":"ws_on","name":"a","path":"/tmp/a"},{"id":"ws_off","name":"b","path":"/tmp/b"}]`); err != nil {
		t.Fatal(err)
	}
	if err := Save(ctx, db, "ws_on", ScopeConfig{Watch: true, Handle: "acme"}); err != nil {
		t.Fatal(err)
	}
	if err := Save(ctx, db, "ws_off", ScopeConfig{Handle: "acme"}); err != nil {
		t.Fatal(err)
	}
	watched := WatchedProjects(ctx, db)
	if len(watched) != 1 || watched[0].ID != "ws_on" {
		t.Fatalf("watched = %+v, ingin hanya ws_on", watched)
	}
	// Detach: hapus settings scope (yang WorkspaceRemove lakukan).
	if err := db.DeleteSetting(ctx, Key("ws_on")); err != nil {
		t.Fatal(err)
	}
	if got := WatchedProjects(ctx, db); len(got) != 0 {
		t.Fatalf("setelah detach masih diawasi: %+v", got)
	}
	// Interval: belum jatuh tempo → dilewati.
	if err := Save(ctx, db, "ws_on", ScopeConfig{Watch: true, Handle: "acme",
		LastCheckAt: time.Now().Unix()}); err != nil {
		t.Fatal(err)
	}
	srv := h1ScopeServer(t, func() []string { return []string{"acme.com"} })
	t.Cleanup(srv.Close)
	hackerOneEndpoint = srv.URL
	t.Cleanup(func() { hackerOneEndpoint = "https://api.hackerone.com/graphql" })
	if n := WatchOnce(ctx, db, "tok", srv.Client(), nil); n != 0 {
		t.Errorf("interval belum jatuh tempo tidak boleh sync: n=%d", n)
	}
}
