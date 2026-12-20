package gateway

// Scope guard proyek (issue #21): penolakan di Execute untuk target di
// luar scope program (termasuk hasil ekspansi task:<id>), allow-path
// lewat checkScope langsung (port_scan sungguhan tidak boleh jalan di
// test), dan regresi guard-mati.

import (
	"context"
	"strings"
	"testing"

	"agent1337/internal/programs"
	"agent1337/internal/registry"
	"agent1337/internal/store"
)

func saveGuardScope(t *testing.T, db *store.DB, wsID string, guard bool) {
	t.Helper()
	cfg := programs.ScopeConfig{
		Guard: guard, Platform: "hackerone", Handle: "acme",
		Entries: []programs.ScopeEntry{
			{Kind: programs.KindDomain, Value: "example.com", Bounty: true},
			{Kind: programs.KindWildcardDomain, Value: "*.example.com"},
			{Kind: programs.KindDomain, Value: "forbidden.example.com", Excluded: true},
		},
	}
	if err := programs.Save(context.Background(), db, wsID, cfg); err != nil {
		t.Fatalf("programs.Save: %v", err)
	}
}

func TestScopeGuardBlocksOutOfScopeAtExecute(t *testing.T) {
	g := newTestGateway(t)
	registerPortScan()
	ctx := context.Background()
	conv, err := g.db.CreateConversation(ctx, "test", "ws_guard")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	saveGuardScope(t, g.db, "ws_guard", true)

	res := g.Execute(ctx, "port_scan", map[string]any{
		"targets": "scanme.nmap.org",
	}, conv.ID, nil)
	if res.Status != "rejected" {
		t.Fatalf("status = %s, ingin rejected (out of scope)", res.Status)
	}
	if !strings.Contains(res.Error, "scanme.nmap.org") || !strings.Contains(res.Error, "scope") {
		t.Errorf("error harus menyebut target + scope: %s", res.Error)
	}
	// Penolakan terjadi SEBELUM task dibuat — tidak ada task yang jalan.
	if res.TaskID != "" {
		t.Errorf("tidak boleh ada task untuk panggilan diblok: %s", res.TaskID)
	}
}

func TestScopeGuardBlocksExclusion(t *testing.T) {
	g := newTestGateway(t)
	registerPortScan()
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "test", "ws_guard")
	saveGuardScope(t, g.db, "ws_guard", true)

	res := g.Execute(ctx, "port_scan", map[string]any{
		"targets": "forbidden.example.com",
	}, conv.ID, nil)
	if res.Status != "rejected" || !strings.Contains(res.Error, "EXCLUSION") {
		t.Fatalf("exclusion harus ditolak dengan alasan exclusion: %+v", res)
	}
}

func TestScopeGuardCheckScopeAllows(t *testing.T) {
	g := newTestGateway(t)
	registerPortScan()
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "test", "ws_guard")
	saveGuardScope(t, g.db, "ws_guard", true)

	tool, ok := registry.Get("port_scan")
	if !ok {
		t.Fatal("port_scan tidak terdaftar")
	}
	for _, targets := range [][]string{
		{"example.com"},
		{"api.example.com", "example.com"},
	} {
		v := g.applyScopeGuard(ctx, conv.ID, tool, map[string]any{"targets": targets})
		if !v.ok {
			t.Errorf("target di dalam scope harus lolos: %v (%v)", targets, v.target)
		}
	}
	// Guard mati / percakapan umum: semua target lolos.
	saveGuardScope(t, g.db, "ws_guard", false)
	if v := g.applyScopeGuard(ctx, conv.ID, tool, map[string]any{"targets": []string{"anything.net"}}); !v.ok {
		t.Errorf("guard mati harus meloloskan: %v", v.target)
	}
	other, _ := g.db.CreateConversation(ctx, "umum", "")
	if v := g.applyScopeGuard(ctx, other.ID, tool, map[string]any{"targets": []string{"anything.net"}}); !v.ok {
		t.Errorf("percakapan umum tidak tersentuh guard: %v", v.target)
	}
}

// TestScopeGuardAutoEnforcedInBugHuntingMode: mode ON menegakkan scope
// otomatis selama scope dimuat, walau field Guard lama false.
func TestScopeGuardAutoEnforcedInBugHuntingMode(t *testing.T) {
	g := newTestGateway(t)
	registerPortScan()
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "test", "ws_mode_auto")
	if err := programs.Save(ctx, g.db, "ws_mode_auto", programs.ScopeConfig{
		BugHunting: programs.BugHuntingOn,
		Entries: []programs.ScopeEntry{
			{Kind: programs.KindDomain, Value: "example.com"},
		},
	}); err != nil {
		t.Fatalf("programs.Save: %v", err)
	}

	res := g.Execute(ctx, "port_scan", map[string]any{
		"targets": "scanme.nmap.org",
	}, conv.ID, nil)
	if res.Status != "rejected" || !strings.Contains(res.Error, "scope") {
		t.Fatalf("mode ON harus auto-enforce scope: %+v", res)
	}
}

// TestScopeGuardInactiveWhenModeOff: override off mematikan enforcement
// walau field Guard lama true dan scope berisi entri.
func TestScopeGuardInactiveWhenModeOff(t *testing.T) {
	g := newTestGateway(t)
	registerPortScan()
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "test", "ws_mode_off")
	if err := programs.Save(ctx, g.db, "ws_mode_off", programs.ScopeConfig{
		Guard: true, BugHunting: programs.BugHuntingOff,
		Entries: []programs.ScopeEntry{
			{Kind: programs.KindDomain, Value: "example.com"},
		},
	}); err != nil {
		t.Fatalf("programs.Save: %v", err)
	}

	tool, ok := registry.Get("port_scan")
	if !ok {
		t.Fatal("port_scan tidak terdaftar")
	}
	if v := g.applyScopeGuard(ctx, conv.ID, tool, map[string]any{"targets": []string{"anything.net"}}); !v.ok {
		t.Fatalf("mode OFF harus mematikan scope guard: %v", v.target)
	}
}
