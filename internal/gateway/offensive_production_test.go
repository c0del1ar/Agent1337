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
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"agent1337/internal/programs"
	"agent1337/internal/registry"
	"agent1337/internal/store"
	"agent1337/internal/testutil"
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
		registry.Register(tools.DeliveryFetch())
		registry.Register(tools.PrivescLinux())
		registry.Register(tools.PrivescVerify())
		registry.Register(tools.PasswordSpray())
		registry.Register(tools.CredDumpInventory())
		registry.Register(tools.PrivescWindows())
		registry.Register(tools.SSHAccessVerify())
		registry.Register(tools.SMBShareEnum())
	})
}

func TestPayloadCraftBlockedWithoutScopeAtGateway(t *testing.T) {
	registerProductionClassTools()
	g, dir := newTestGatewayDir(t)
	enableBugHunting(t, g)
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "pc-umum", "")

	res := g.Execute(ctx, "payload_craft", map[string]any{"kind": "sqli"}, conv.ID, nil)
	if res.Status != "rejected" {
		t.Fatalf("status = %s, ingin rejected (kelas offensive tanpa scope)", res.Status)
	}
	if !testutil.AuditHasEvent(t, dir, "class.block") {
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
	enableBugHunting(t, g)
	ctx := context.Background()

	// Tanpa scope: ditolak kelas + teraudit — meski binary engine juga
	// tidak ada, kelas menang lebih dulu (blok otorisasi sebelum presence).
	conv, _ := g.db.CreateConversation(ctx, "hc-umum", "")
	res := g.Execute(ctx, "hash_crack", nil, conv.ID, nil)
	if res.Status != "rejected" {
		t.Fatalf("status = %s, ingin rejected (kelas tanpa scope)", res.Status)
	}
	if !testutil.AuditHasEvent(t, dir, "class.block") {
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
	if runtime.GOOS == "windows" {
		if err := os.WriteFile(filepath.Join(engineDir, "john.bat"), []byte("@exit /b 0\r\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(engineDir, "john"), []byte("@exit /b 0\r\n"), 0o755)
		t.Setenv("PATH", engineDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	} else {
		if err := os.WriteFile(filepath.Join(engineDir, "john"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", engineDir)
	}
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
	enableBugHunting(t, g)
	ctx := context.Background()

	// Tanpa scope: listener_control ditolak kelas + teraudit.
	conv, _ := g.db.CreateConversation(ctx, "lc-umum", "")
	res := g.Execute(ctx, "listener_control", map[string]any{"action": "start"}, conv.ID, nil)
	if res.Status != "rejected" {
		t.Fatalf("status = %s, ingin rejected (kelas tanpa scope)", res.Status)
	}
	if !testutil.AuditHasEvent(t, dir, "class.block") {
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
	enableBugHunting(t, g)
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
	if !testutil.AuditHasEvent(t, dir, "class.block") {
		t.Error("blok kelas harus teraudit")
	}
}

// TestDeliverySliceEndToEnd: VERTICAL SLICE spec #71 — generate → serve
// → fetch → rows, tiga kali parkir lalu approval, T1105 di task untuk
// matriks ATT&CK, dan body ter-fetch tersimpan di workdir task (data
// saja, ADR 0002).
func TestDeliverySliceEndToEnd(t *testing.T) {
	registerProductionClassTools()
	g := newTestGateway(t)
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "delivery-e2e", "ws_guard")
	saveGuardScope(t, g.db, "ws_guard", true)

	runAndApprove := func(tool string, args map[string]any) (string, registry.SummarySpec) {
		res := g.Execute(ctx, tool, args, conv.ID, nil)
		if res.Status != "pending_confirmation" {
			t.Fatalf("%s status = %s, ingin pending_confirmation", tool, res.Status)
		}
		if err := g.tasks.Approve(res.TaskID); err != nil {
			t.Fatalf("Approve %s: %v", tool, err)
		}
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			if task, ok := g.tasks.Get(res.TaskID); ok && task.GetStatus().Terminal() {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		spec, _, err := g.TaskSummary(ctx, res.TaskID)
		if err != nil {
			t.Fatalf("%s TaskSummary: %v", tool, err)
		}
		return res.TaskID, spec
	}

	// 1. Listener hidup.
	_, lstSpec := runAndApprove("listener_control", map[string]any{"action": "start"})
	listenerID, _ := lstSpec.Fields["listener_id"].(string)
	if listenerID == "" {
		t.Fatal("listener_id kosong")
	}

	// 2. Generate artifact dari listener hidup.
	_, genSpec := runAndApprove("payload_generate", map[string]any{
		"artifact": "bash-script", "listener_id": listenerID,
	})
	content, _ := genSpec.Fields["content"].(string)
	if content == "" || !strings.Contains(content, "agent1337 SIMULATION") {
		t.Fatalf("artifact tidak sah: %q", content)
	}

	// 3. Serve artifact itu.
	_, serveSpec := runAndApprove("listener_control", map[string]any{
		"action": "serve", "listener_id": listenerID,
		"content": content, "name": "sim.sh",
	})
	fetchURL, _ := serveSpec.Fields["fetch_url"].(string)
	if fetchURL == "" {
		t.Fatal("fetch_url kosong")
	}

	// 4. Fetch sebagai target → rows fetched_ok + salinan workdir.
	taskID, fetchSpec := runAndApprove("delivery_fetch", map[string]any{
		"listener_id": listenerID, "count": int64(2), "interval_ms": int64(0),
	})
	if fetchSpec.Counters["fetched_ok"] != 2 {
		t.Fatalf("fetched_ok = %d, ingin 2: %v", fetchSpec.Counters["fetched_ok"], fetchSpec.Counters)
	}
	rows, err := g.db.QueryContext(ctx,
		`SELECT state FROM task_results WHERE task_id = ?`, taskID)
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
		if state == "fetched_ok" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("fetched_ok rows = %d, ingin 2", n)
	}

	// T1105 di task — matriks ATT&CK membacanya dari manifest.
	task, err := g.db.GetTask(ctx, taskID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if tool, ok := registry.Get(task.Tool); ok && tool.MitreID != "T1105" {
		t.Errorf("MitreID = %q, ingin T1105", tool.MitreID)
	}

	// Body ter-fetch ada di workdir task fetch (data saja, ADR 0002).
	if _, err := os.Stat(filepath.Join(strings.TrimSuffix(task.Workdir, ".tmp"), "fetched-sim.sh")); err != nil {
		t.Errorf("salinan fetch tidak ada di workdir task: %v", err)
	}
}

func TestPrivescLinuxClassGating(t *testing.T) {
	registerProductionClassTools()
	g, dir := newTestGatewayDir(t)
	enableBugHunting(t, g)
	ctx := context.Background()

	conv, _ := g.db.CreateConversation(ctx, "pl-umum", "")
	res := g.Execute(ctx, "privesc_linux", nil, conv.ID, nil)
	if res.Status != "rejected" {
		t.Fatalf("status = %s, ingin rejected (kelas tanpa scope)", res.Status)
	}
	if !testutil.AuditHasEvent(t, dir, "class.block") {
		t.Error("blok kelas harus teraudit")
	}

	conv2, _ := g.db.CreateConversation(ctx, "pl-scope", "ws_guard")
	saveGuardScope(t, g.db, "ws_guard", true)
	res = g.Execute(ctx, "privesc_linux", nil, conv2.ID, nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %s, ingin pending_confirmation", res.Status)
	}
}

func TestPrivescVerifyClassGating(t *testing.T) {
	registerProductionClassTools()
	g, dir := newTestGatewayDir(t)
	enableBugHunting(t, g)
	ctx := context.Background()

	conv, _ := g.db.CreateConversation(ctx, "pv-umum", "")
	res := g.Execute(ctx, "privesc_verify", map[string]any{
		"targets": "http://example.com/", "kind": "exposure",
	}, conv.ID, nil)
	if res.Status != "rejected" {
		t.Fatalf("status = %s, ingin rejected (kelas tanpa scope)", res.Status)
	}
	if !testutil.AuditHasEvent(t, dir, "class.block") {
		t.Error("blok kelas harus teraudit")
	}

	conv2, _ := g.db.CreateConversation(ctx, "pv-scope", "ws_guard")
	saveGuardScope(t, g.db, "ws_guard", true)
	res = g.Execute(ctx, "privesc_verify", map[string]any{
		"targets": "http://example.com/", "kind": "exposure",
	}, conv2.ID, nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %s, ingin pending_confirmation", res.Status)
	}
}

func TestPasswordSprayClassGating(t *testing.T) {
	registerProductionClassTools()
	g, dir := newTestGatewayDir(t)
	enableBugHunting(t, g)
	ctx := context.Background()

	conv, _ := g.db.CreateConversation(ctx, "ps-umum", "")
	res := g.Execute(ctx, "password_spray", map[string]any{
		"login_url": "http://example.com/login", "kind": "x",
	}, conv.ID, nil)
	if res.Status != "rejected" {
		t.Fatalf("status = %s, ingin rejected (kelas tanpa scope)", res.Status)
	}
	if !testutil.AuditHasEvent(t, dir, "class.block") {
		t.Error("blok kelas harus teraudit")
	}

	conv2, _ := g.db.CreateConversation(ctx, "ps-scope", "ws_guard")
	saveGuardScope(t, g.db, "ws_guard", true)
	// Param wajib diisi (users/passwords file) — validasi berjalan
	// SEBELUM gate, jadi parkir hanya terjadi bila params sah.
	hashDir := t.TempDir()
	uf := filepath.Join(hashDir, "u.txt")
	pf := filepath.Join(hashDir, "p.txt")
	os.WriteFile(uf, []byte("alice\n"), 0o644)
	os.WriteFile(pf, []byte("pass\n"), 0o644)
	// ParamFile hanya menerima lampiran terdaftar — daftarkan sebagai
	// attachment percakapan (pola hash_crack gating test).
	atts := []store.Attachment{
		{ID: "a_ps1", Filename: "u.txt", Path: uf, Kind: "file", CreatedAt: 1},
		{ID: "a_ps2", Filename: "p.txt", Path: pf, Kind: "file", CreatedAt: 2},
	}
	res = g.Execute(ctx, "password_spray", map[string]any{
		"login_url": "http://example.com/login", "users": "att:a_ps1", "passwords": "att:a_ps2",
		"body_template": `{"u":"{{user}}","p":"{{pass}}"}`,
	}, conv2.ID, atts)
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %s, ingin pending_confirmation", res.Status)
	}
	// Approve → task jalan dengan login_url []string hasil ParamURL:
	// host unreachable → attempt gagal dengan warn, task tetap terminal
	// (bukti jalur gateway nyata, bukan sekadar parkir).
	if err := g.tasks.Approve(res.TaskID); err != nil {
		t.Fatalf("Approve spray: %v", err)
	}
	deadline := time.Now().Add(20 * time.Second)
	terminal := false
	for time.Now().Before(deadline) {
		if task, ok := g.tasks.Get(res.TaskID); ok && task.GetStatus().Terminal() {
			terminal = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !terminal {
		t.Fatal("task spray tidak terminal")
	}
}

func TestCredDumpClassGating(t *testing.T) {
	registerProductionClassTools()
	g, dir := newTestGatewayDir(t)
	enableBugHunting(t, g)
	ctx := context.Background()

	// Tanpa scope: ditolak kelas + teraudit.
	conv, _ := g.db.CreateConversation(ctx, "cd-umum", "")
	res := g.Execute(ctx, "cred_dump_inventory", nil, conv.ID, nil)
	if res.Status != "rejected" {
		t.Fatalf("status = %s, ingin rejected (kelas tanpa scope)", res.Status)
	}
	if !testutil.AuditHasEvent(t, dir, "class.block") {
		t.Error("blok kelas harus teraudit")
	}

	// Dengan scope + dump attachment: parkir (kelas selalu ber-gate).
	conv2, _ := g.db.CreateConversation(ctx, "cd-scope", "ws_guard")
	saveGuardScope(t, g.db, "ws_guard", true)
	dumpPath := filepath.Join(t.TempDir(), "dump.txt")
	os.WriteFile(dumpPath, []byte("admin:$6$salt$abc\n"), 0o644)
	atts := []store.Attachment{
		{ID: "a_cd1", Filename: "dump.txt", Path: dumpPath, Kind: "file", CreatedAt: 1},
	}
	res = g.Execute(ctx, "cred_dump_inventory", map[string]any{"dump": "att:a_cd1"}, conv2.ID, atts)
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %s, ingin pending_confirmation", res.Status)
	}
}

func TestPrivescWindowsClassGating(t *testing.T) {
	registerProductionClassTools()
	g, dir := newTestGatewayDir(t)
	enableBugHunting(t, g)
	ctx := context.Background()

	conv, _ := g.db.CreateConversation(ctx, "pw-umum", "")
	res := g.Execute(ctx, "privesc_windows", nil, conv.ID, nil)
	if res.Status != "rejected" {
		t.Fatalf("status = %s, ingin rejected (kelas tanpa scope)", res.Status)
	}
	if !testutil.AuditHasEvent(t, dir, "class.block") {
		t.Error("blok kelas harus teraudit")
	}

	conv2, _ := g.db.CreateConversation(ctx, "pw-scope", "ws_guard")
	saveGuardScope(t, g.db, "ws_guard", true)
	res = g.Execute(ctx, "privesc_windows", nil, conv2.ID, nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %s, ingin pending_confirmation", res.Status)
	}
}

func TestSSHAccessVerifyClassGating(t *testing.T) {
	registerProductionClassTools()
	g, dir := newTestGatewayDir(t)
	enableBugHunting(t, g)
	ctx := context.Background()

	conv, _ := g.db.CreateConversation(ctx, "sv-umum", "")
	res := g.Execute(ctx, "ssh_access_verify", map[string]any{
		"targets": "127.0.0.1:22",
	}, conv.ID, nil)
	if res.Status != "rejected" {
		t.Fatalf("status = %s, ingin rejected (kelas tanpa scope)", res.Status)
	}
	if !testutil.AuditHasEvent(t, dir, "class.block") {
		t.Error("blok kelas harus teraudit")
	}

	conv2, _ := g.db.CreateConversation(ctx, "sv-scope", "ws_ssh")
	// Scope proyek ini memuat IP 127.0.0.1 (target verifikasi SSH).
	if err := programs.Save(ctx, g.db, "ws_ssh", programs.ScopeConfig{
		Guard: true, Platform: "hackerone", Handle: "lab",
		Entries: []programs.ScopeEntry{
			{Kind: programs.KindURL, Value: "http://127.0.0.1", Bounty: true},
		},
	}); err != nil {
		t.Fatalf("ScopeSave: %v", err)
	}
	// ParamFile butuh attachment terdaftar; params wajib harus sah agar
	// parkir terjadi (validasi berjalan sebelum gate).
	credPath := filepath.Join(t.TempDir(), "creds.txt")
	os.WriteFile(credPath, []byte("bob:pass\n"), 0o644)
	atts := []store.Attachment{
		{ID: "a_sv1", Filename: "creds.txt", Path: credPath, Kind: "file", CreatedAt: 1},
	}
	res = g.Execute(ctx, "ssh_access_verify", map[string]any{
		"targets": "127.0.0.1", "port": int64(22), "creds": "att:a_sv1",
	}, conv2.ID, atts)
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %s, ingin pending_confirmation", res.Status)
	}
}

func TestSMBShareEnumClassGating(t *testing.T) {
	registerProductionClassTools()
	g, dir := newTestGatewayDir(t)
	enableBugHunting(t, g)
	ctx := context.Background()

	conv, _ := g.db.CreateConversation(ctx, "se-umum", "")
	res := g.Execute(ctx, "smb_share_enum", map[string]any{
		"targets": "127.0.0.1",
	}, conv.ID, nil)
	if res.Status != "rejected" {
		t.Fatalf("status = %s, ingin rejected (kelas tanpa scope)", res.Status)
	}
	if !testutil.AuditHasEvent(t, dir, "class.block") {
		t.Error("blok kelas harus teraudit")
	}

	conv2, _ := g.db.CreateConversation(ctx, "se-scope", "ws_smb")
	// Scope proyek ini memuat IP 127.0.0.1 (target enum SMB).
	if err := programs.Save(ctx, g.db, "ws_smb", programs.ScopeConfig{
		Guard: true, Platform: "hackerone", Handle: "lab",
		Entries: []programs.ScopeEntry{
			{Kind: programs.KindURL, Value: "http://127.0.0.1", Bounty: true},
		},
	}); err != nil {
		t.Fatalf("ScopeSave: %v", err)
	}
	credPath := filepath.Join(t.TempDir(), "creds.txt")
	if err := os.WriteFile(credPath, []byte("bob:pass\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	atts := []store.Attachment{
		{ID: "a_se1", Filename: "creds.txt", Path: credPath, Kind: "file", CreatedAt: 1},
	}
	res = g.Execute(ctx, "smb_share_enum", map[string]any{
		"targets": "127.0.0.1", "creds": "att:a_se1",
	}, conv2.ID, atts)
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %s, ingin pending_confirmation", res.Status)
	}
}
