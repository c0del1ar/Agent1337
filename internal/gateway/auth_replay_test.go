package gateway

// Replay terautentikasi (issue #28): alias auth_profile diparkir ber-gate
// high di mode standar, alias tak dikenal/proyek tanpa percakapan ditolak
// keras, dan nilai sesi tidak pernah muncul di audit.

import (
	"context"
	"strings"
	"testing"

	"agent1337/internal/programs"
	"agent1337/internal/registry"
	"agent1337/internal/store"
	"agent1337/internal/tools"
)

var registerHTTPProbeOnce func()

func ensureHTTPProbe(t *testing.T) *registry.Tool {
	t.Helper()
	tool := tools.HTTPProbe()
	if _, ok := registry.Get(tool.Name); !ok {
		registry.Register(tool)
	}
	got, _ := registry.Get(tool.Name)
	return got
}

func saveAuthProfile(t *testing.T, db *store.DB, wsID string) {
	t.Helper()
	if err := programs.SaveAuthProfiles(context.Background(), db, wsID,
		[]programs.AuthProfile{{Alias: "admin", Kind: programs.AuthKindCookie, Value: "sess=topsecret"}}); err != nil {
		t.Fatalf("SaveAuthProfiles: %v", err)
	}
}

func TestAuthReplayParksForApproval(t *testing.T) {
	g := newTestGateway(t)
	tool := ensureHTTPProbe(t)
	ctx := context.Background()
	conv, err := g.db.CreateConversation(ctx, "t", "ws_auth")
	if err != nil {
		t.Fatal(err)
	}
	saveAuthProfile(t, g.db, "ws_auth")

	res := g.Execute(ctx, tool.Name, map[string]any{
		"targets": "example.com", "auth_profile": "admin",
	}, conv.ID, nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %s (err=%s), ingin pending_confirmation", res.Status, res.Error)
	}
	// Verdict menyebut auth profile (kolom gate_reason di baris DB).
	row, err := g.db.GetTask(ctx, res.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(row.GateReason, "admin") {
		t.Errorf("gate reason = %q, ingin menyebut alias", row.GateReason)
	}
}

func TestAuthReplayRejectsUnknownAliasAndNonProject(t *testing.T) {
	g := newTestGateway(t)
	tool := ensureHTTPProbe(t)
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "t", "ws_auth")
	saveAuthProfile(t, g.db, "ws_auth")

	// Alias tidak terdaftar.
	res := g.Execute(ctx, tool.Name, map[string]any{
		"targets": "example.com", "auth_profile": "ghost",
	}, conv.ID, nil)
	if res.Status != "rejected" || !strings.Contains(res.Error, "ghost") {
		t.Fatalf("alias asing harus ditolak: %+v", res)
	}
	if res.TaskID != "" {
		t.Error("penolakan tidak boleh membuat task")
	}
	// Percakapan umum: auth profile tidak berlaku.
	other, _ := g.db.CreateConversation(ctx, "umum", "")
	res = g.Execute(ctx, tool.Name, map[string]any{
		"targets": "example.com", "auth_profile": "admin",
	}, other.ID, nil)
	if res.Status != "rejected" || !strings.Contains(res.Error, "proyek") {
		t.Fatalf("percakapan umum harus ditolak: %+v", res)
	}
}
