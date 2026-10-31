package gateway

// Kelas offensive di produksi (ticket #65): payload_craft adalah tool
// pertama yang menyatakan Offensive di luar fixture — mesin yang sama
// (class.block tanpa scope, parkir dengan scope) kini terbukti pada
// tool nyata. encode_chain (benign, RiskInfo) sebagai pembanding:
// jalan di mana saja tanpa scope.

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"agent1337/internal/registry"
	"agent1337/internal/store"
	"agent1337/internal/tools"
)

var productionClassOnce sync.Once

func registerProductionClassTools() {
	productionClassOnce.Do(func() {
		registry.Register(tools.PayloadCraft())
		registry.Register(tools.EncodeChain())
		registry.Register(tools.HashCrack())
		registry.Register(tools.ListenerControl())
		registry.Register(tools.BeaconSimulate())
		registry.Register(tools.PayloadGenerate())
	})
}

func TestPayloadCraftBlockedWithoutScopeAtGateway(t *testing.T) {
	registerProductionClassTools()
	g, dir := newTestGatewayDir(t)
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "pc-umum", "")

	res := g.Execute(ctx, "payload_craft", map[string]any{"kind": "sqli"}, conv.ID, nil)
	if res.Status != "rejected" {
		t.Fatalf("status = %s, ingin rejected (kelas offensive tanpa scope)", res.Status)
	}
	if !auditHasEvent(t, dir, "class.block") {
		t.Error("blok kelas harus teraudit (class.block)")
	}
}

func TestPayloadCraftParksWithScopeLoaded(t *testing.T) {
	registerProductionClassTools()
	g, _ := newTestGatewayDir(t)
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "pc-scope", "ws_guard")
	saveGuardScope(t, g.db, "ws_guard", true)

	res := g.Execute(ctx, "payload_craft", map[string]any{"kind": "sqli"}, conv.ID, nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %s, ingin pending_confirmation (kelas selalu ber-gate)", res.Status)
	}
	if err := g.tasks.Approve(res.TaskID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	// Utility ber-gate: setelah disetujui, ringkasan korpus dikembalikan.
	spec, _, err := g.TaskSummary(ctx, res.TaskID)
	if err != nil {
		t.Fatalf("TaskSummary: %v", err)
	}
	// Status taskmgr terminal ("completed"); counter dari emitter.
	if spec.Status != "completed" || spec.Counters["payloads"] == 0 {
		t.Errorf("ringkasan payload_craft salah: %+v", spec)
	}
}

func TestEncodeChainNeedsNoScopeAnywhere(t *testing.T) {
	registerProductionClassTools()
	g, _ := newTestGatewayDir(t)
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "ec-umum", "")

	// RiskInfo + bukan kelas: jalan di percakapan umum tanpa scope.
	res := g.Execute(ctx, "encode_chain", map[string]any{
		"input": "a b", "ops": "url,base64",
	}, conv.ID, nil)
	if res.Status != "ok" || res.Summary == nil {
		t.Fatalf("encode_chain harus jalan tanpa scope: %+v", res)
	}
	if got, _ := res.Summary.Fields["result"].(string); got == "" {
		t.Errorf("hasil transformasi kosong: %+v", res.Summary.Fields)
	}
}

func TestHashCrackClassGating(t *testing.T) {
	registerProductionClassTools()
	g, dir := newTestGatewayDir(t)
	ctx := context.Background()

	// Tanpa scope: ditolak kelas + teraudit — meski binary engine juga
	// tidak ada, kelas menang lebih dulu (blok otorisasi sebelum presence).
	conv, _ := g.db.CreateConversation(ctx, "hc-umum", "")
	res := g.Execute(ctx, "hash_crack", nil, conv.ID, nil)
	if res.Status != "rejected" {
		t.Fatalf("status = %s, ingin rejected (kelas tanpa scope)", res.Status)
	}
	if !auditHasEvent(t, dir, "class.block") {
		t.Error("blok kelas harus teraudit")
	}

	// Dengan scope: diparkir (kelas selalu ber-gate). Presence check
	// (hashcat|john) berjalan SEBELUM gate — lingkungan test dipinati
	// fake john supaya test tidak bergantung pada engine nyata mesin.
	conv2, _ := g.db.CreateConversation(ctx, "hc-scope", "ws_guard")
	saveGuardScope(t, g.db, "ws_guard", true)
	engineDir := t.TempDir()
	hashPath := filepath.Join(engineDir, "h.txt")
	wordPath := filepath.Join(engineDir, "w.txt")
	if err := os.WriteFile(hashPath, []byte("user:$6$salt$abc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wordPath, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(engineDir, "john"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", engineDir)
	atts := []store.Attachment{
		{ID: "a_hc1", Filename: "h.txt", Path: hashPath, Kind: "file", CreatedAt: 1},
		{ID: "a_hc2", Filename: "w.txt", Path: wordPath, Kind: "file", CreatedAt: 2},
	}
	res = g.Execute(ctx, "hash_crack", map[string]any{
		"hashes": "att:a_hc1", "wordlist": "att:a_hc2",
	}, conv2.ID, atts)
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %s, ingin pending_confirmation", res.Status)
	}
}

func TestListenerClassGating(t *testing.T) {
	registerProductionClassTools()
	g, dir := newTestGatewayDir(t)
	ctx := context.Background()

	// Tanpa scope: listener_control ditolak kelas + teraudit.
	conv, _ := g.db.CreateConversation(ctx, "lc-umum", "")
	res := g.Execute(ctx, "listener_control", map[string]any{"action": "start"}, conv.ID, nil)
	if res.Status != "rejected" {
		t.Fatalf("status = %s, ingin rejected (kelas tanpa scope)", res.Status)
	}
	if !auditHasEvent(t, dir, "class.block") {
		t.Error("blok kelas harus teraudit")
	}

	// Dengan scope: parkir (kelas selalu ber-gate) — dan beacon (scanner
	// kelas) juga parkir sebelum sempat menyentuh jaringan.
	conv2, _ := g.db.CreateConversation(ctx, "lc-scope", "ws_guard")
	saveGuardScope(t, g.db, "ws_guard", true)
	res = g.Execute(ctx, "listener_control", map[string]any{"action": "start"}, conv2.ID, nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("listener status = %s, ingin pending_confirmation", res.Status)
	}
	res = g.Execute(ctx, "beacon_simulate", map[string]any{"listener_id": "lst_x"}, conv2.ID, nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("beacon status = %s, ingin pending_confirmation", res.Status)
	}
	// Serve: gate yang sama, aksi berbeda.
	res = g.Execute(ctx, "listener_control", map[string]any{
		"action": "serve", "listener_id": "lst_x", "content": "x",
	}, conv2.ID, nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("serve status = %s, ingin pending_confirmation", res.Status)
	}
}

// TestBeaconRowsEndToEnd: alur operator penuh untuk arena latihan —
// listener diparkir lalu disetujui, beacon diparkir lalu disetujui, dan
// check-in masuk task_results. AC-1 #67 dengan bukti langsung, bukan
// warisan jalur scanner generik.
func TestBeaconRowsEndToEnd(t *testing.T) {
	registerProductionClassTools()
	g := newTestGateway(t)
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "beacon-e2e", "ws_guard")
	saveGuardScope(t, g.db, "ws_guard", true)

	// Listener: parkir → approve → id dari Fields.
	res := g.Execute(ctx, "listener_control", map[string]any{"action": "start"}, conv.ID, nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("listener status = %s", res.Status)
	}
	if err := g.tasks.Approve(res.TaskID); err != nil {
		t.Fatalf("Approve listener: %v", err)
	}
	var listenerID string
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		spec, _, err := g.TaskSummary(ctx, res.TaskID)
		if err == nil && spec.Fields != nil {
			if id, ok := spec.Fields["listener_id"].(string); ok && id != "" {
				listenerID = id
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if listenerID == "" {
		t.Fatal("listener_id tidak pernah muncul di ringkasan")
	}

	// Beacon: parkir → approve → task terminal → rows di task_results.
	res = g.Execute(ctx, "beacon_simulate", map[string]any{
		"listener_id": listenerID, "count": int64(2), "interval_ms": int64(0),
	}, conv.ID, nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("beacon status = %s", res.Status)
	}
	if err := g.tasks.Approve(res.TaskID); err != nil {
		t.Fatalf("Approve beacon: %v", err)
	}
	terminal := false
	deadline = time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if task, ok := g.tasks.Get(res.TaskID); ok && task.GetStatus().Terminal() {
			terminal = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !terminal {
		t.Fatal("task beacon tidak terminal")
	}
	rows, err := g.db.QueryContext(ctx,
		`SELECT state FROM task_results WHERE task_id = ?`, res.TaskID)
	if err != nil {
		t.Fatalf("query task_results: %v", err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var state string
		if err := rows.Scan(&state); err != nil {
			t.Fatalf("scan: %v", err)
		}
		if state == "beacon_ok" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("beacon_ok rows = %d, ingin 2", n)
	}
}

func TestPayloadGenerateClassGating(t *testing.T) {
	registerProductionClassTools()
	g, dir := newTestGatewayDir(t)
	ctx := context.Background()

	// Tanpa scope: ditolak kelas + teraudit — sebelum sempat menyentuh
	// registry listener.
	conv, _ := g.db.CreateConversation(ctx, "pg-umum", "")
	res := g.Execute(ctx, "payload_generate", map[string]any{
		"artifact": "bash-script", "listener_id": "lst_x",
	}, conv.ID, nil)
	if res.Status != "rejected" {
		t.Fatalf("status = %s, ingin rejected (kelas tanpa scope)", res.Status)
	}
	if !auditHasEvent(t, dir, "class.block") {
		t.Error("blok kelas harus teraudit")
	}
}
