package gateway

// Test mode otonomi (PLAN/13): empat mode × tool representatif,
// resolusi per-conversation > global > standard, dan audit mode.

import (
	"context"
	"strings"
	"testing"
	"time"

	"agent1337/internal/store"
)

func mustConv(t *testing.T, db *store.DB, id string) {
	t.Helper()
	// ID eksplisit (CreateConversation men-generate sendiri).
	now := time.Now().Unix()
	if _, err := db.ExecContext(context.Background(),
		`INSERT INTO conversations (id, title, created_at, updated_at) VALUES (?, 'mode test', ?, ?)`,
		id, now, now); err != nil {
		t.Fatalf("insert conversation %s: %v", id, err)
	}
}

func setModeSetting(t *testing.T, g *Gateway, db *store.DB, key, mode string) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(),
		`INSERT INTO settings (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, mode); err != nil {
		t.Fatalf("set setting %s: %v", key, err)
	}
}

func TestModeForResolution(t *testing.T) {
	g, db := newBareGateway(t)
	ctx := context.Background()

	if got := ModeFor(ctx, db, "conv-1"); got != ModeStandard {
		t.Fatalf("default = %s, ingin standard", got)
	}
	setModeSetting(t, g, db, SettingModeGlobal, "cautious")
	if got := ModeFor(ctx, db, "conv-1"); got != ModeCautious {
		t.Fatalf("global = %s, ingin cautious", got)
	}
	setModeSetting(t, g, db, settingModePerConv+"conv-1", "plan")
	if got := ModeFor(ctx, db, "conv-1"); got != ModePlan {
		t.Fatalf("per-conv = %s, ingin plan (menimpa global)", got)
	}
	if got := ModeFor(ctx, db, "conv-lain"); got != ModeCautious {
		t.Fatalf("conv tanpa override = %s, ingin ikut global", got)
	}
	setModeSetting(t, g, db, settingModePerConv+"conv-1", "mode-bodoh")
	if got := ModeFor(ctx, db, "conv-1"); got != ModeCautious {
		t.Fatalf("nilai tidak valid harus diabaikan → global; dapat %s", got)
	}
}

func TestPlanModeRejectsExecutionAllowsReadOnly(t *testing.T) {
	g, db := newBareGateway(t)
	registerChainTools()
	registerPortScan()
	setModeSetting(t, g, db, settingModePerConv+"conv-p", "plan")
	ctx := context.Background()

	res := g.Execute(ctx, "port_scan", map[string]any{"targets": "127.0.0.1"}, "conv-p", nil)
	if res.Status != "rejected" || !strings.Contains(res.Error, "plan mode") {
		t.Fatalf("port_scan di plan mode = %+v, ingin rejected + pesan plan", res)
	}

	// Tool read-only (RiskInfo) tetap jalan — utility workspace_info
	// mengeksekusi inline tanpa task.
	res2 := g.Execute(ctx, "workspace_info", map[string]any{}, "conv-p", nil)
	if res2.Status == "rejected" && strings.Contains(res2.Error, "plan mode") {
		t.Fatalf("tool read-only tidak boleh ditolak plan mode: %+v", res2)
	}
}

func TestCautiousModeGatesEverything(t *testing.T) {
	g, db := newBareGateway(t)
	registerChainTools()
	registerPortScan()
	// port_scan tanpa gate manifest (medium) — di standard jalan langsung;
	// di cautious harus diparkir minta persetujuan.
	setModeSetting(t, g, db, settingModePerConv+"conv-c", "cautious")
	mustConv(t, db, "conv-c")

	res := g.Execute(context.Background(), "port_scan",
		map[string]any{"targets": "127.0.0.1", "ports": "1", "timeout_ms": 100}, "conv-c", nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("port_scan di cautious = %+v, ingin pending_confirmation", res)
	}

	// Utility tool tetap jalan tanpa gate.
	res2 := g.Execute(context.Background(), "workspace_info", map[string]any{}, "conv-c", nil)
	if res2.Status == "pending_confirmation" {
		t.Fatalf("utility tool tidak boleh digate di cautious: %+v", res2)
	}
}

func TestFullModeSkipsGateButRecordsMode(t *testing.T) {
	g, db := newBareGateway(t)
	registerChainTools()
	registerShellRun()
	// shell_run: gate selalu high (shellrisk) — di standard pasti parkir.
	setModeSetting(t, g, db, settingModePerConv+"conv-f", "full")
	mustConv(t, db, "conv-f")

	res := g.Execute(context.Background(), "shell_run",
		map[string]any{"command": "rm -rf /tmp/gwtest-mode-full"}, "conv-f", nil)
	if res.Status != "ok" && res.Status != "error" {
		t.Fatalf("shell_run di full = %+v, ingin dieksekusi (ok) — bukan parkir gate", res)
	}
	if res.Status == "pending_confirmation" {
		t.Fatal("full mode tidak boleh memarkir gate")
	}

	// Audit invoke membawa mode.
	var detail string
	if err := db.QueryRow(`SELECT detail FROM audit WHERE event = 'tool.invoke' ORDER BY rowid DESC LIMIT 1`).
		Scan(&detail); err != nil {
		t.Fatalf("audit query: %v", err)
	}
	if !strings.Contains(detail, `"mode":"full"`) {
		t.Errorf("detail audit = %s, ingin memuat mode full", detail)
	}
}

func TestStandardModeUnchanged(t *testing.T) {
	g, db := newBareGateway(t)
	registerShellRun()
	registerChainTools()
	mustConv(t, db, "conv-s")

	// shell_run berisiko tinggi → parkir (perilaku awal dipertahankan).
	res := g.Execute(context.Background(), "shell_run",
		map[string]any{"command": "rm -rf /tmp/gwtest-mode-standard"}, "conv-s", nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("standard shell high = %+v, ingin pending_confirmation", res)
	}

	// port_scan medium → jalan langsung (task dibuat).
	res2 := g.Execute(context.Background(), "port_scan",
		map[string]any{"targets": "127.0.0.1", "ports": "1", "timeout_ms": 100}, "conv-s", nil)
	if res2.Status != "ok" {
		t.Fatalf("standard port_scan = %+v, ingin ok (auto-run)", res2)
	}
}

func TestParseMode(t *testing.T) {
	for _, m := range []string{"plan", "cautious", "standard", "full"} {
		if _, err := ParseMode(m); err != nil {
			t.Errorf("ParseMode(%q): %v", m, err)
		}
	}
	if _, err := ParseMode("yolo"); err == nil {
		t.Error("mode tak dikenal harus ditolak")
	}
}
