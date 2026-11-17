package programs

// Tes matcher scope + blok prompt guard (issue #21).

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/store"
)

func newTestDB(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func scopeFixture() []ScopeEntry {
	return []ScopeEntry{
		{Kind: KindDomain, Value: "example.com", Bounty: true},
		{Kind: KindWildcardDomain, Value: "*.example.com"},
		{Kind: KindURL, Value: "https://shop.example.org/admin"},
		{Kind: KindCIDR, Value: "203.0.113.0/24"},
		{Kind: KindCIDR, Value: "2001:db8::/32"},
		{Kind: KindDomain, Value: "evil.example.com", Excluded: true},
		{Kind: KindMobileApp, Value: "com.example.app"},
	}
}

func TestEvaluate(t *testing.T) {
	cases := []struct {
		target       string
		wantIn       bool
		wantExcluded bool
	}{
		{"example.com", true, false},
		{"EXAMPLE.COM", true, false},                          // case-insensitive
		{"example.com:443", true, false},                      // port dibuang
		{"api.example.com", true, false},                      // wildcard satu label
		{"a.b.example.com", false, false},                     // dua label tidak cocok
		{"example.org", false, false},                         // domain lain
		{"https://api.example.com/login", true, false},        // URL di bawah wildcard
		{"https://shop.example.org/admin/users", true, false}, // prefix path
		{"https://shop.example.org/other", false, false},      // path di luar prefix
		{"shop.example.org", false, false},                    // host-only vs entry path
		{"203.0.113.5", true, false},                          // IP dalam CIDR
		{"203.0.113.0/25", true, false},                       // CIDR subset
		{"203.0.113.0/23", false, false},                      // CIDR superset ditolak
		{"198.51.100.1", false, false},
		{"2001:db8::1", true, false}, // IPv6
		{"2001:db9::1", false, false},
		{"[2001:db8::2]:443", true, false}, // IPv6 + port + kurung
		{"com.example.app", false, false},  // mobile_app tidak pernah cocok
		{"evil.example.com", false, true},  // exclusion menang
	}
	entries := scopeFixture()
	for _, c := range cases {
		in, excluded := Evaluate(c.target, entries)
		if in != c.wantIn || excluded != c.wantExcluded {
			t.Errorf("Evaluate(%q) = (in=%v excluded=%v), want (%v %v)",
				c.target, in, excluded, c.wantIn, c.wantExcluded)
		}
	}
	// Scope kosong = semua target di luar scope (allowlist kosong menolak).
	if in, _ := Evaluate("example.com", nil); in {
		t.Error("entri kosong tidak boleh meloloskan target")
	}
}

func TestValidate(t *testing.T) {
	if err := Validate(ScopeConfig{Entries: scopeFixture()}); err != nil {
		t.Fatalf("fixture valid: %v", err)
	}
	if err := Validate(ScopeConfig{Entries: []ScopeEntry{{Kind: "bogus", Value: "x"}}}); err == nil {
		t.Error("kind tak dikenal harus ditolak")
	}
	if err := Validate(ScopeConfig{Entries: []ScopeEntry{{Kind: KindCIDR, Value: "not-a-cidr"}}}); err == nil {
		t.Error("cidr rusak harus ditolak (guard tidak boleh salah loloskan)")
	}
	if err := Validate(ScopeConfig{Entries: []ScopeEntry{{Kind: KindDomain}}}); err == nil {
		t.Error("value kosong harus ditolak")
	}
}

func TestGuardBlock(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "test", "ws_1")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	cfg := ScopeConfig{Guard: true, Platform: "hackerone", Handle: "acme",
		Name: "Acme", PolicyURL: "https://hackerone.com/acme", Entries: scopeFixture()}
	if err := Save(ctx, db, "ws_1", cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	block := GuardBlock(ctx, db, conv.ID)
	for _, want := range []string{
		"SCOPE GUARD ACTIVE", "rule 9 is superseded", "*.example.com",
		"EXCLUDED domain evil.example.com", "hackerone.com/acme",
	} {
		if !strings.Contains(block, want) {
			t.Errorf("blok guard tidak memuat %q:\n%s", want, block)
		}
	}

	// Guard mati / percakapan umum → kosong, pemanggil tidak menyuntik.
	cfg.Guard = false
	if err := Save(ctx, db, "ws_1", cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if b := GuardBlock(ctx, db, conv.ID); b != "" {
		t.Errorf("guard mati harus menghasilkan blok kosong, dapat %q", b)
	}
	other, _ := db.CreateConversation(ctx, "umum", "")
	if b := GuardBlock(ctx, db, other.ID); b != "" {
		t.Errorf("percakapan tanpa proyek harus kosong, dapat %q", b)
	}
}

func TestWorkspaceIDFor(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	conv, _ := db.CreateConversation(ctx, "test", "ws_42")
	if got := WorkspaceIDFor(ctx, db, conv.ID); got != "ws_42" {
		t.Errorf("WorkspaceIDFor = %q, want ws_42", got)
	}
	if got := WorkspaceIDFor(ctx, db, "c_tidak_ada"); got != "" {
		t.Errorf("percakapan tak dikenal harus \"\", dapat %q", got)
	}
	if got := WorkspaceIDFor(ctx, db, ""); got != "" {
		t.Errorf("convID kosong harus \"\", dapat %q", got)
	}
}

func TestAuthProfilesRoundTrip(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	profiles := []AuthProfile{
		{Alias: "admin", Kind: AuthKindCookie, Value: "sess=topsecret"},
		{Alias: "api", Kind: AuthKindBearer, Value: "tok123"},
		{Alias: "key", Kind: AuthKindHeader, Name: "X-API-Key", Value: "k3"},
	}
	if err := SaveAuthProfiles(ctx, db, "ws_1", profiles); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got := LoadAuthProfiles(ctx, db, "ws_1")
	if len(got) != 3 || got[0].Alias != "admin" {
		t.Fatalf("load = %+v", got)
	}
	if n, v, ok := ResolveAuthProfile(ctx, db, "ws_1", "admin"); !ok || n != "Cookie" || v != "sess=topsecret" {
		t.Errorf("cookie resolve salah: %q %q %v", n, v, ok)
	}
	if n, v, ok := ResolveAuthProfile(ctx, db, "ws_1", "api"); !ok || n != "Authorization" || v != "Bearer tok123" {
		t.Errorf("bearer resolve salah: %q %q %v", n, v, ok)
	}
	if n, _, ok := ResolveAuthProfile(ctx, db, "ws_1", "key"); !ok || n != "X-API-Key" {
		t.Errorf("header resolve salah: %q %v", n, ok)
	}
	if _, _, ok := ResolveAuthProfile(ctx, db, "ws_1", "nope"); ok {
		t.Error("alias asing tidak boleh resolve")
	}
	if _, _, ok := ResolveAuthProfile(ctx, db, "ws_lain", "admin"); ok {
		t.Error("profil terikat proyek")
	}
	// Validasi.
	if err := SaveAuthProfiles(ctx, db, "ws_1", []AuthProfile{{Alias: "x", Kind: "digest", Value: "v"}}); err == nil {
		t.Error("kind asing ditolak")
	}
	if err := SaveAuthProfiles(ctx, db, "ws_1", []AuthProfile{{Alias: "a", Kind: AuthKindCookie, Value: "v"}, {Alias: "a", Kind: AuthKindCookie, Value: "w"}}); err == nil {
		t.Error("alias dobel ditolak")
	}
	if err := SaveAuthProfiles(ctx, db, "ws_1", []AuthProfile{{Alias: "h", Kind: AuthKindHeader, Value: "v"}}); err == nil {
		t.Error("kind header tanpa nama ditolak")
	}
}

func TestScopeBriefBlock(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "test", "ws_1")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	cfg := ScopeConfig{Guard: false, Platform: "hackerone", Handle: "acme",
		Name: "Acme", Entries: scopeFixture()}
	if err := Save(ctx, db, "ws_1", cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Guard MATI: blok konteks tetap ada — inilah perbaikan keluhan
	// lapangan (agent tidak tahu scope bila guard belum dinyalakan).
	block := ScopeBriefBlock(ctx, db, conv.ID)
	for _, want := range []string{
		"PROGRAM SCOPE", "scope guard is NOT enforcing", "hackerone",
		"*.example.com", "EXCLUDED domain evil.example.com",
		"auth profile", "HackerOne API token",
	} {
		if !strings.Contains(block, want) {
			t.Errorf("blok scope brief tidak memuat %q:\n%s", want, block)
		}
	}
	if strings.Contains(block, "SCOPE GUARD ACTIVE") {
		t.Error("blok brief tidak boleh mengklaim enforcement")
	}

	// Guard AKTIF: GuardBlock yang membawa konteks + enforcement — blok
	// brief sengaja kosong (tidak ada duplikasi).
	cfg.Guard = true
	if err := Save(ctx, db, "ws_1", cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if b := ScopeBriefBlock(ctx, db, conv.ID); b != "" {
		t.Errorf("guard aktif → blok brief harus kosong, got:\n%s", b)
	}

	// Tanpa entri → kosong.
	cfg.Guard = false
	cfg.Entries = nil
	if err := Save(ctx, db, "ws_1", cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if b := ScopeBriefBlock(ctx, db, conv.ID); b != "" {
		t.Errorf("scope kosong → blok brief harus kosong, got:\n%s", b)
	}
}
