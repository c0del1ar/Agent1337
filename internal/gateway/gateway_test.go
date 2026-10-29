package gateway

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"agent1337/internal/audit"
	"agent1337/internal/registry"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
	"agent1337/internal/tools"
)

func newTestGateway(t *testing.T) *Gateway {
	g, _ := newTestGatewayDir(t)
	return g
}

// newTestGatewayDir mengembalikan gateway test BESERTA foldernya —
// test kelas offensive (offensive_test.go) membaca jejak audit JSONL
// dari folder yang sama untuk memastikan setiap blok terekam.
func newTestGatewayDir(t *testing.T) (*Gateway, string) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	aud, err := audit.Open(dir, db, nil)
	if err != nil {
		t.Fatalf("audit.Open: %v", err)
	}
	m := taskmgr.New(db, dir, nil)
	m.SetSink(nopSink{})
	m.Recover()
	ctx, cancel := context.WithCancel(context.Background())
	m.Start(ctx)
	// Manager HARUS berhenti sebelum DB ditutup: task yang masih berjalan
	// menulis artifact/counters, dan DB tertutup → error lintas test.
	t.Cleanup(func() {
		cancel()
		m.Stop()
		db.Close()
	})
	g := New(db, aud, m, nil)
	// Wiring produksi (main.go): task MCP ber-gate yang disetujui
	// dieksekusi lewat runner eksternal gateway. Tanpa ini, approve
	// selalu berakhir "tool not found" — test helper harus mencerminkan
	// wiring nyata supaya regresi tertangkap di sini.
	m.SetExternalRunner(g)
	// Workspace HARUS disetel: resolusi sampel (M-A) menulis/membaca di
	// dalam workspace — tanpa ini path relatif jatuh ke CWD test dan
	// fixture bocor ke folder source.
	g.SetContext(ContextProvider{WorkspacePath: dir})
	return g, dir
}

type nopSink struct{}

func (nopSink) Emit(string, any) {}

// registerDiscoverHosts sekali saja — Register panic untuk duplicate.
var registerOnce sync.Once

func registerDiscoverHosts() { registerOnce.Do(func() { registry.Register(tools.DiscoverHosts()) }) }

var portScanOnce sync.Once

func registerPortScan() { portScanOnce.Do(func() { registry.Register(tools.PortScan()) }) }

func TestParseHostlist(t *testing.T) {
	hosts, err := ParseHostlist("192.168.1.0/30, 10.0.0.1\n# comment\n10.0.0.1", 4096)
	if err != nil {
		t.Fatalf("ParseHostlist: %v", err)
	}
	// /30 usable = 2 (skip network+broadcast), dedup 10.0.0.1.
	want := map[string]bool{"192.168.1.1": true, "192.168.1.2": true, "10.0.0.1": true}
	if len(hosts) != len(want) {
		t.Fatalf("hosts = %v, want %v", hosts, want)
	}
	for _, h := range hosts {
		if !want[h] {
			t.Fatalf("host tak diharapkan: %s", h)
		}
	}
}

func TestParseHostlistCaps(t *testing.T) {
	if _, err := ParseHostlist("10.0.0.0/16", 1000); err == nil {
		t.Fatal("ekspansi /16 dengan cap 1000 harus ditolak")
	}
	if _, err := ParseHostlist("10.0.0.0/15", 0); err == nil {
		t.Fatal("/15 harus ditolak (terlalu lebar)")
	}
}

func TestValidateParams(t *testing.T) {
	tool := tools.DiscoverHosts()

	clean, err := ValidateParams(tool, map[string]any{"targets": "10.0.0.0/29"})
	if err != nil {
		t.Fatalf("ValidateParams: %v", err)
	}
	// ValidateParams tidak lagi mengekspansi hostlist — itu tugas
	// finalizeTargets (task-ref + scope). Bentuk string dipertahankan.
	if clean["targets"] != "10.0.0.0/29" {
		t.Fatalf("targets = %v, want raw string", clean["targets"])
	}
	if clean["method"] != "icmp" {
		t.Fatalf("default method = %v", clean["method"])
	}
	if clean["timeout_ms"] != int64(1000) {
		t.Fatalf("default timeout = %v", clean["timeout_ms"])
	}

	if _, err := ValidateParams(tool, map[string]any{}); err == nil {
		t.Fatal("targets wajib")
	}
	if _, err := ValidateParams(tool, map[string]any{
		"targets": "10.0.0.1", "bogus": 1,
	}); err == nil {
		t.Fatal("param tak dikenal harus ditolak")
	}
	if _, err := ValidateParams(tool, map[string]any{
		"targets": "10.0.0.1", "method": "arp",
	}); err == nil {
		t.Fatal("enum tidak valid harus ditolak")
	}
	if _, err := ValidateParams(tool, map[string]any{
		"targets": "10.0.0.1", "timeout_ms": 99999,
	}); err == nil {
		t.Fatal("timeout di atas max harus ditolak")
	}
	if _, err := ValidateParams(tool, map[string]any{
		"targets": "10.0.0.1", "concurrency": "64",
	}); err != nil {
		t.Fatalf("concurrency sebagai string harus diterima: %v", err)
	}
}

func TestExecuteSubmitsTaskAndAudits(t *testing.T) {
	g := newTestGateway(t)
	registerDiscoverHosts()

	// Server dummy lokal: TCP ping ke sana harus "live".
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()

	port := ln.Addr().(*net.TCPAddr).Port
	res := g.Execute(context.Background(), "discover_hosts", map[string]any{
		"targets":    "127.0.0.1",
		"probe_port": port,
		"method":     "tcp",
		"timeout_ms": 500,
	}, "", nil)
	if res.Status != "ok" || res.TaskID == "" {
		t.Fatalf("Execute = %+v", res)
	}

	// Tunggu task selesai, cek hasil live.
	db := g.db
	deadline := time.After(5 * time.Second)
	for {
		task, _ := db.GetTask(context.Background(), res.TaskID)
		if task.Status == "completed" || task.Status == "failed" {
			if task.Status != "completed" {
				t.Fatalf("task status = %s", task.Status)
			}
			break
		}
		select {
		case <-deadline:
			t.Fatalf("timeout menunggu task; status terakhir %s", task.Status)
		case <-time.After(20 * time.Millisecond):
		}
	}
	rows, _ := db.QueryResults(context.Background(), res.TaskID, "", 0, 10)
	if len(rows) != 1 || rows[0].State != "live" {
		t.Fatalf("rows = %+v, want 1 live", rows)
	}

	// Audit: invoke tercatat.
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM audit WHERE event = 'tool.invoke'`).Scan(&n)
	if n != 1 {
		t.Fatalf("audit invoke rows = %d", n)
	}
}

func TestExecuteRejectsInvalid(t *testing.T) {
	g := newTestGateway(t)
	registerDiscoverHosts()

	res := g.Execute(context.Background(), "discover_hosts", map[string]any{}, "", nil)
	if res.Status != "rejected" || res.Error == "" {
		t.Fatalf("Execute = %+v, want rejected", res)
	}
	res = g.Execute(context.Background(), "tidak_ada", map[string]any{}, "", nil)
	if res.Status != "rejected" {
		t.Fatalf("unknown tool = %+v, want rejected", res)
	}
	var n int
	_ = g.db.QueryRow(`SELECT COUNT(*) FROM audit WHERE event = 'tool.reject'`).Scan(&n)
	if n != 2 {
		t.Fatalf("audit reject rows = %d, want 2", n)
	}
}

func TestChainTaskRef(t *testing.T) {
	g := newTestGateway(t)
	registerDiscoverHosts()
	registerPortScan()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port

	// Task 1: discover (127.0.0.1 live via refused/dial).
	first := g.Execute(context.Background(), "discover_hosts", map[string]any{
		"targets": "127.0.0.1", "method": "tcp", "probe_port": port, "timeout_ms": 300,
	}, "", nil)
	if first.Status != "ok" {
		t.Fatalf("task1 = %+v", first)
	}
	// Tunggu selesai.
	deadline := time.After(5 * time.Second)
	for {
		row, _ := g.db.GetTask(context.Background(), first.TaskID)
		if row.Status == "completed" || row.Status == "completed_with_errors" || row.Status == "failed" {
			break
		}
		select {
		case <-deadline:
			t.Fatal("task1 timeout")
		case <-time.After(20 * time.Millisecond):
		}
	}

	// Task 2: chain lewat task:<id>.
	second := g.Execute(context.Background(), "port_scan", map[string]any{
		"targets": "task:" + first.TaskID, "ports": "443", "timeout_ms": 200,
	}, "", nil)
	if second.Status != "ok" {
		t.Fatalf("chain = %+v, want ok", second)
	}
	row, _ := g.db.GetTask(context.Background(), second.TaskID)
	var params map[string]any
	_ = json.Unmarshal([]byte(row.Params), &params)
	targets, _ := params["targets"].([]any)
	if len(targets) != 1 || targets[0] != "127.0.0.1" {
		t.Fatalf("params targets = %v, want [127.0.0.1]", params["targets"])
	}
}

func TestChainTaskRefUnfinished(t *testing.T) {
	g := newTestGateway(t)
	registerPortScan()

	res := g.Execute(context.Background(), "port_scan", map[string]any{
		"targets": "task:t_missing", "ports": "443",
	}, "", nil)
	if res.Status != "rejected" || !strings.Contains(res.Error, "tidak ditemukan") {
		t.Fatalf("ref invalid = %+v", res)
	}
}

func TestAttachmentRefExpansion(t *testing.T) {
	g := newTestGateway(t)
	registerDiscoverHosts()

	// File target user: 3 host + komentar.
	dir := t.TempDir()
	targets := filepath.Join(dir, "targets.txt")
	if err := os.WriteFile(targets, []byte("# lab targets\n10.0.0.5\n10.0.0.6\n\n10.0.0.7\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	att := store.Attachment{
		ID: "a_01TEST", Filename: "targets.txt", Path: targets,
		SizeBytes: 40, LineCount: 3, CreatedAt: time.Now().Unix(),
	}
	if err := g.db.InsertAttachment(context.Background(), att); err != nil {
		t.Fatal(err)
	}

	// att: + host manual dicampur.
	res := g.Execute(context.Background(), "discover_hosts", map[string]any{
		"targets": "att:a_01TEST,127.0.0.1", "method": "tcp", "timeout_ms": 200,
	}, "", []store.Attachment{att})
	if res.Status != "ok" {
		t.Fatalf("att: expansion = %+v", res)
	}
	row, _ := g.db.GetTask(context.Background(), res.TaskID)
	var params map[string]any
	_ = json.Unmarshal([]byte(row.Params), &params)
	targetsOut, _ := params["targets"].([]any)
	if len(targetsOut) != 4 {
		t.Fatalf("targets = %v, want 4 entri", params["targets"])
	}

	// att: tanpa lampiran pada giliran ini → ditolak jelas.
	res = g.Execute(context.Background(), "discover_hosts", map[string]any{
		"targets": "att:a_01TEST", "method": "tcp",
	}, "", nil)
	if res.Status != "rejected" || !strings.Contains(res.Error, "tidak dilampirkan") {
		t.Fatalf("att: tanpa lampiran = %+v", res)
	}
}

// registerShellRun mendaftarkan shell_run sekali saja.
var shellRunOnce sync.Once

func registerShellRun() { shellRunOnce.Do(func() { registry.Register(tools.ShellRun()) }) }

// TestHighRiskShellIsParkedNotRun adalah uji keamanan inti M-1: perintah
// berisiko tinggi TIDAK BOLEH dieksekusi sebelum user menyetujui. Kalau
// test ini gagal berarti confirmation gate hanya dekoratif.
//
// Perintah yang dipakai benar-benar destruktif supaya efek sampingnya bisa
// diamati: kalau gate bocor, direktori victim hilang.
func TestHighRiskShellIsParkedNotRun(t *testing.T) {
	registerShellRun()
	g := newTestGateway(t)
	convID := newTestConv(t, g)

	victim := t.TempDir()
	keep := filepath.Join(victim, "keepme")
	if err := os.WriteFile(keep, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}

	res := g.Execute(context.Background(), "shell_run", map[string]any{
		"command": "rm -rf " + victim,
	}, convID, nil)

	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %q, ingin pending_confirmation", res.Status)
	}
	if res.TaskID == "" {
		t.Fatal("taskID kosong")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("PERINTAH BERJALAN tanpa persetujuan user — gate tidak bekerja: %v", err)
	}

	// Task harus tercatat, terlihat di UI, dan TIDAK berjalan.
	task, ok := g.tasks.Get(res.TaskID)
	if !ok {
		t.Fatalf("task %s tidak ada di manager", res.TaskID)
	}
	if got := task.GetStatus(); got != taskmgr.StatusPendingConfirmation {
		t.Errorf("status task = %q, ingin %s", got, taskmgr.StatusPendingConfirmation)
	}
	level, reason, subject, decision := task.GateSnapshot()
	if level != "high" || reason == "" || subject == "" {
		t.Errorf("gate tidak menyimpan level/alasan/subject: level=%q reason=%q subject=%q", level, reason, subject)
	}
	if decision != "" {
		t.Errorf("decision harus kosong sebelum user memutuskan, dapat %q", decision)
	}
	// DTO harus membawa info gate ke frontend.
	dto := task.SnapshotDTO()
	if dto.GateLevel != "high" || dto.GateReason == "" {
		t.Errorf("DTO tidak membawa gate ke UI: %+v", dto)
	}
}

// TestSensitiveEnvOverrideParksShell: perintah biasa (low) harus tetap
// meminta persetujuan ketika env mengarahkan ke binary lain, karena
// meng-exec PATH miliknya sendiri adalah cara klasik menutupi PROGRAM.
func TestSensitiveEnvOverrideParksShell(t *testing.T) {
	registerShellRun()
	g := newTestGateway(t)
	convID := newTestConv(t, g)

	res := g.Execute(context.Background(), "shell_run", map[string]any{
		"command": "touch marker-prod.txt",
		"env":     "PATH=/tmp/attacker",
	}, convID, nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %q, ingin pending_confirmation saat PATH dioverride", res.Status)
	}
}

// TestMediumShellStillRunsButIsMarked: perintah berisiko sedang berjalan
// otomatis (hanya disorot), supaya gate tidak memblokir semua shell.
func TestMediumShellStillRunsButIsMarked(t *testing.T) {
	registerShellRun()
	g := newTestGateway(t)
	convID := newTestConv(t, g)
	marker := filepath.Join(t.TempDir(), "made")

	// Redirect tulis = medium di semua platform; echo adalah shell
	// builtin, jadi tidak butuh binary eksternal (portabel cmd/sh).
	res := g.Execute(context.Background(), "shell_run", map[string]any{
		"command": writeRedirectCmd(marker),
	}, convID, nil)
	if res.Status != "ok" {
		t.Fatalf("status = %q, ingin ok (medium tidak boleh minta persetujuan)", res.Status)
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(marker); err == nil {
			return // berhasil dijalankan
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("perintah medium tidak menghasilkan side effect dalam 20s")
}

// writeRedirectCmd menyusun `echo <marker>` dengan redirect tulis.
// Di Windows target redirect TIDAK boleh dikutip: Go meng-escape tanda
// kutip ganda sebagai \" saat membangun command line, dan cmd.exe tidak
// menganggap \" sebagai kutip — target jadi literal `\"path\"` dan
// redirect gagal "Path not found" (terverifikasi di wine). Path temp
// test tidak mengandung spasi, jadi bentuk tanpa kutip aman.
func writeRedirectCmd(marker string) string {
	if runtime.GOOS == "windows" {
		return "echo gated > " + marker
	}
	return `echo gated > "` + marker + `"`
}

// newTestConv membuat percakapan sungguhan di DB; task punya FK ke
// conversation, jadi convID fiktif akan ditolak store.
func newTestConv(t *testing.T, g *Gateway) string {
	t.Helper()
	conv, err := g.db.CreateConversation(context.Background(), "", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	return conv.ID
}

// newGatedWriteCase mengembalikan perintah tulis yang DIJAMIN high
// (via override PATH di env — gate level high) dan path marker yang
// efeknya bisa diamati: kalau gate bocor, marker muncul; kalau tidak,
// marker tidak pernah ada sampai disetujui.
//
// Perintah memakai `echo` (shell builtin di sh dan cmd.exe), jadi
// override PATH tidak membuat perintah gagal — beda dengan rm/touch yang
// butuh binary eksternal dan akan exit 127/9009 sehingga test bisa lulus
// karena gagal, bukan karena gate bekerja.
func newGatedWriteCase(t *testing.T) (command, env, marker string) {
	t.Helper()
	marker = filepath.Join(t.TempDir(), "gated.txt")
	command = writeRedirectCmd(marker)
	env = "PATH=" + filepath.Join(t.TempDir(), "empty")
	return command, env, marker
}

// TestParkedShellRunsAfterApprove adalah uji siklus penuh M-1: perintah
// berisiko tinggi → diparkir → user menyetujui → BARU jalan. Kalau test
// ini gagal berarti persetujuan tidak pernah melepas task (fitur mati),
// bukan sekadar tidak aman.
func TestParkedShellRunsAfterApprove(t *testing.T) {
	registerShellRun()
	g := newTestGateway(t)
	convID := newTestConv(t, g)
	command, env, marker := newGatedWriteCase(t)

	res := g.Execute(context.Background(), "shell_run", map[string]any{
		"command": command, "env": env,
	}, convID, nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %q, ingin pending_confirmation", res.Status)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("marker muncul sebelum disetujui — gate bocor")
	}

	// Task harus tetap parked meski worker sempat memproses antrean.
	time.Sleep(300 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("task berjalan tanpa Approve — gate bocor")
	}

	if err := g.tasks.Approve(res.TaskID); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	// Tunggu task terminal (marker muncul di ujung perintah; finalize
	// menyusul) lalu verifikasi efek samping + keputusan gate.
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		task, ok := g.tasks.Get(res.TaskID)
		if ok && task.GetStatus().Terminal() {
			if _, err := os.Stat(marker); err != nil {
				t.Fatalf("status terminal tapi marker tidak ada: %v", err)
			}
			if got := task.GetStatus(); got != taskmgr.StatusCompleted {
				t.Errorf("status = %q, ingin completed setelah jalan", got)
			}
			if _, _, _, decision := task.GateSnapshot(); decision != "approved" {
				t.Errorf("decision = %q, ingin approved", decision)
			}
			return // benar-benar berjalan setelah disetujui
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("task tidak berjalan setelah disetujui")
}

// TestDenyPreventsExecution: menolak harus benar-benar mencegah jalan.
func TestDenyPreventsExecution(t *testing.T) {
	registerShellRun()
	g := newTestGateway(t)
	convID := newTestConv(t, g)
	command, env, marker := newGatedWriteCase(t)

	res := g.Execute(context.Background(), "shell_run", map[string]any{
		"command": command, "env": env,
	}, convID, nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %q", res.Status)
	}
	if err := g.tasks.Deny(res.TaskID, "user_declined"); err != nil {
		t.Fatalf("Deny: %v", err)
	}
	time.Sleep(500 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("marker muncul padahal ditolak")
	}
	task, ok := g.tasks.Get(res.TaskID)
	if !ok {
		t.Fatal("task hilang")
	}
	if got := task.GetStatus(); got != taskmgr.StatusCanceled {
		t.Errorf("status = %q, ingin canceled", got)
	}
	if _, _, _, decision := task.GateSnapshot(); decision != "denied" {
		t.Errorf("decision = %q, ingin denied", decision)
	}
	// Second decision harus ditolak: user tidak bisa approve lalu deny.
	if err := g.tasks.Approve(res.TaskID); err == nil {
		t.Error("approve setelah deny seharusnya error")
	}
}

// TestDoubleApproveRejected: dua klik Approve tidak boleh menjalankan dua
// kali (atau melewati batas satu-keputusan).
func TestDoubleApproveRejected(t *testing.T) {
	registerShellRun()
	g := newTestGateway(t)
	convID := newTestConv(t, g)
	command, env, marker := newGatedWriteCase(t)

	res := g.Execute(context.Background(), "shell_run", map[string]any{
		"command": command, "env": env,
	}, convID, nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %q", res.Status)
	}
	if err := g.tasks.Approve(res.TaskID); err != nil {
		t.Fatalf("Approve pertama: %v", err)
	}
	if err := g.tasks.Approve(res.TaskID); err == nil {
		t.Error("Approve kedua seharusnya error (sudah diputuskan)")
	}
	// Tetap harus benar-benar berjalan: duplikasi tidak boleh menggagalkan
	// atau menggandakan eksekusi.
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		task, ok := g.tasks.Get(res.TaskID)
		if ok && task.GetStatus().Terminal() {
			if _, err := os.Stat(marker); err != nil {
				t.Fatalf("status terminal tapi marker tidak ada: %v", err)
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("task tidak berjalan setelah satu Approve")
}
