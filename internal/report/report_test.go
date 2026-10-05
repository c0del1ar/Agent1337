package report

// Test M-4: shell trace dalam laporan (PLAN/11 §5). Jejak shell adalah
// janji PLAN/11 §1 — "shell tidak deterministik, dan itu dinyatakan
// eksplisit di laporan" — jadi test menegakkan: section-nya muncul untuk
// task shell, tidak muncul untuk tool native, dan isinya jujur (exit,
// risiko, gate, tail output, escape HTML).

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/store"
)

// writeShellFixtures menulis command.meta.json + stdout/stderr artifacts ke
// disk seperti taskmgr tinggalkan, lalu mengembalikan baris Artifact-nya.
func writeShellFixtures(t *testing.T, dir, metaJSON, stdout, stderr string) []store.Artifact {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	mk := func(name, content string) store.Artifact {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		return store.Artifact{Name: name, Path: p, Kind: "text", SizeBytes: int64(len(content))}
	}
	arts := []store.Artifact{}
	if metaJSON != "" {
		a := mk("command.meta.json", metaJSON)
		a.Kind = "json"
		arts = append(arts, a)
	}
	if stdout != "" {
		arts = append(arts, mk("stdout.txt", stdout))
	}
	if stderr != "" {
		arts = append(arts, mk("stderr.txt", stderr))
	}
	return arts
}

func shellTask(id, command string) store.Task {
	return store.Task{
		ID:           id,
		Tool:         "shell_run",
		Status:       "completed",
		Params:       fmt.Sprintf(`{"command":%q,"shell":"bash","cwd":"","timeout_ms":60000,"env":""}`, command),
		GateLevel:    "high",
		GateReason:   "pola rm -rf terdeteksi",
		GateDecision: "approved",
	}
}

func nativeTask(id string) store.Task {
	return store.Task{
		ID:     id,
		Tool:   "discover_hosts",
		Status: "completed",
		Params: `{"targets":["127.0.0.1"],"method":"tcp"}`,
	}
}

func shellCounters(exit int64) map[string]int64 {
	return map[string]int64{
		"exit_code":    exit,
		"duration_ms":  1234,
		"stdout_bytes": 100,
		"stderr_bytes": 0,
	}
}

const metaFixture = `{
  "command": "PLACEHOLDER",
  "shell": "bash",
  "resolvedBinary": "/bin/bash",
  "cwd": "/workspace/Results/x",
  "exitCode": 0,
  "durationMs": 1234,
  "riskLevel": "high",
  "riskReason": "pola rm -rf terdeteksi",
  "killed": false,
  "stdoutBytes": 100,
  "stderrBytes": 0
}`

// TestShellTraceRenderedInTaskReport: laporan task shell_run memuat jejak
// lengkap — command, exit, risiko, keputusan gate, tail output, dan catatan
// non-determinisme.
func TestShellTraceRenderedInTaskReport(t *testing.T) {
	dir := t.TempDir()
	cmd := "nmap-ish scan; rm -rf /tmp/old"
	arts := writeShellFixtures(t, dir, metaFixture,
		"scan output line 1\nscan output line 2\n", "warning: partial\n")

	dst := filepath.Join(t.TempDir(), "task.html")
	if err := RenderTask(dst, shellTask("t_1", cmd), shellCounters(0), nil, arts); err != nil {
		t.Fatalf("RenderTask: %v", err)
	}
	htmlOut, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	out := string(htmlOut)

	for _, want := range []string{
		"Shell trace",
		"not deterministic",
		"$ " + cmd,
		"risk: high",
		"pola rm -rf terdeteksi",
		"approved",
		"/bin/bash",
		"scan output line 2", // tail stdout ter-embed
		"warning: partial",   // tail stderr ter-embed
	} {
		if !strings.Contains(out, want) {
			t.Errorf("laporan tidak memuat %q", want)
		}
	}
}

// TestShellTraceTailTruncation: output lebih besar dari batas tail hanya
// ter-embed N byte terakhir, DAN pemotongannya disebut — laporan yang
// diam-diam memotong bukan laporan yang jujur.
func TestShellTraceTailTruncation(t *testing.T) {
	dir := t.TempDir()
	big := "START-MARKER\n" + strings.Repeat("A", shellTailMax+500) + "THE-END\n"
	arts := writeShellFixtures(t, dir, metaFixture, big, "")

	dst := filepath.Join(t.TempDir(), "task.html")
	if err := RenderTask(dst, shellTask("t_1", "echo big"), shellCounters(0), nil, arts); err != nil {
		t.Fatalf("RenderTask: %v", err)
	}
	b, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	out := string(b)

	if !strings.Contains(out, "THE-END") {
		t.Error("tail tidak memuat akhir output — tail salah ujung")
	}
	if strings.Contains(out, "START-MARKER") {
		t.Error("awal output ikut ter-embed — tail tidak dipotong")
	}
	want := fmt.Sprintf("last %d of %d bytes", shellTailMax, len(big))
	if !strings.Contains(out, want) {
		t.Errorf("pemotongan tidak disebut (ingin %q)", want)
	}
}

// TestShellTraceSummaryInConversationReport: laporan percakapan memuat
// tabel agregat Shell trace — hanya untuk task shell.
func TestShellTraceSummaryInConversationReport(t *testing.T) {
	dir := t.TempDir()
	arts := writeShellFixtures(t, dir, metaFixture, "out\n", "")

	tasks := []TaskReport{
		{Task: shellTask("t_1", "first command"), Counters: shellCounters(0), Arts: arts,
			MitreID: "T1059.004", MitreName: "Unix Shell"},
		{Task: nativeTask("t_2"), Counters: map[string]int64{"live": 1}},
	}
	dst := filepath.Join(t.TempDir(), "conv.html")
	if err := RenderConversation(dst, store.Conversation{Title: "Engagement X"}, tasks); err != nil {
		t.Fatalf("RenderConversation: %v", err)
	}
	b, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	out := string(b)

	if !strings.Contains(out, "Shell trace (1)") {
		t.Error("tabel agregat Shell trace tidak muncul / jumlah salah")
	}
	if !strings.Contains(out, "first command") {
		t.Error("command shell tidak ada di tabel agregat")
	}
	// Tabel agregat harus muncul SEBELUM section task pertama. Marker
	// section task = heading dengan id task (bukan displayName, yang juga
	// muncul di TOC dan matriks ATT&CK jauh sebelum section task).
	iTrace := strings.Index(out, "Shell trace (1)")
	if iTrace < 0 {
		t.Fatal("unreachable")
	}
	if j := strings.Index(out, `id="t_2"`); j >= 0 && j < iTrace {
		t.Error("tabel agregat shell muncul setelah section task pertama — posisi salah")
	}
}

// TestNoShellTraceForNativeTool: tool native TIDAK boleh dapat section
// Shell trace, dan laporan tanpa shell sama sekali tidak boleh punya tabel
// agregatnya — section kosong adalah kebisingan yang menurunkan kepercayaan.
func TestNoShellTraceForNativeTool(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "task.html")
	if err := RenderTask(dst, nativeTask("t_1"), map[string]int64{"live": 1}, nil, nil); err != nil {
		t.Fatalf("RenderTask: %v", err)
	}
	b, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	if strings.Contains(string(b), "Shell trace") {
		t.Error("tool native mendapat section Shell trace")
	}

	dst2 := filepath.Join(t.TempDir(), "conv.html")
	if err := RenderConversation(dst2, store.Conversation{}, []TaskReport{
		{Task: nativeTask("t_1"), Counters: map[string]int64{"live": 1}},
	}); err != nil {
		t.Fatalf("RenderConversation: %v", err)
	}
	b2, _ := os.ReadFile(dst2)
	if strings.Contains(string(b2), "Shell trace") {
		t.Error("laporan tanpa shell tetap menulis tabel agregat Shell trace")
	}
}

// TestShellTraceEscapesCommand: command adalah input tak terpercaya (datang
// dari model). Tanpa escape, laporan HTML jadi vektor injeksi kedua.
func TestShellTraceEscapesCommand(t *testing.T) {
	dir := t.TempDir()
	cmd := `echo "<script>alert('xss')</script>" & cat /etc/passwd > out.txt`
	arts := writeShellFixtures(t, dir, metaFixture, "ok\n", "")

	dst := filepath.Join(t.TempDir(), "task.html")
	if err := RenderTask(dst, shellTask("t_1", cmd), shellCounters(0), nil, arts); err != nil {
		t.Fatalf("RenderTask: %v", err)
	}
	b, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	out := string(b)
	if strings.Contains(out, "<script>alert") {
		t.Error("command tidak ter-escape — XSS di laporan HTML")
	}
	if !strings.Contains(out, "&lt;script&gt;alert") {
		t.Error("command ter-escape tidak ditemukan")
	}
}

// TestShellTraceFallbackWithoutMeta: task yang tidak pernah menulis
// command.meta.json (gagal sebelum exec, data lama) tetap dilaporkan —
// risiko jatuh ke "unknown", atau level gate kalau tersedia. Laporan yang
// melewatkan task shell hanya karena metanya hilang akan menyembunyikan
// jejak persis saat terjadi masalah.
func TestShellTraceFallbackWithoutMeta(t *testing.T) {
	// Tanpa meta dan tanpa gate: risk unknown.
	plain := shellTask("t_1", "some command")
	plain.GateLevel, plain.GateReason, plain.GateDecision = "", "", ""
	dst := filepath.Join(t.TempDir(), "a.html")
	if err := RenderTask(dst, plain, shellCounters(2), nil, nil); err != nil {
		t.Fatalf("RenderTask: %v", err)
	}
	b, _ := os.ReadFile(dst)
	out := string(b)
	if !strings.Contains(out, "risk: unknown") {
		t.Error("task tanpa meta tidak jatuh ke risk unknown")
	}
	if !strings.Contains(out, "some command") {
		t.Error("command dari params tidak dirender")
	}

	// Ditambah gate decision denied (task ditolak user sebelum jalan):
	// level harus dari gate, bukan unknown — jejak penolakan juga jejak.
	t2 := shellTask("t_2", "denied command")
	t2.Status = "canceled"
	dst2 := filepath.Join(t.TempDir(), "b.html")
	if err := RenderTask(dst2, t2, nil, nil, nil); err != nil {
		t.Fatalf("RenderTask: %v", err)
	}
	b2, _ := os.ReadFile(dst2)
	out2 := string(b2)
	if !strings.Contains(out2, "risk: high") {
		t.Error("level gate high tidak dipakai sebagai fallback risiko")
	}
	if !strings.Contains(out2, "denied") {
		t.Error("keputusan gate denied tidak dirender")
	}
}

// ---- M-A: coverage score + hardening checklist ----

// TestCoverageScoreInMatrix: matriks ATT&CK membawa skor coverage —
// berapa task yang SUDAH dinilai deteksinya. Tanpa skor, matriks dengan 1
// dari 3 task dinilai tampak sama "hijau"-nya dengan engagement yang penuh.
func TestCoverageScoreInMatrix(t *testing.T) {
	rated := nativeTask("t_1")
	rated.Detection = "detected"
	unrated := nativeTask("t_2")
	unrated.Detection = ""
	missed := nativeTask("t_3")
	missed.Detection = "not_detected"

	dst := filepath.Join(t.TempDir(), "conv.html")
	if err := RenderConversation(dst, store.Conversation{}, []TaskReport{
		{Task: rated}, {Task: unrated}, {Task: missed},
	}); err != nil {
		t.Fatalf("RenderConversation: %v", err)
	}
	b, _ := os.ReadFile(dst)
	out := string(b)

	if !strings.Contains(out, "Coverage: <strong>2/3</strong> rated · <strong>1</strong> detected") {
		t.Errorf("skor coverage tidak benar: cari 'Coverage: 2/3 rated · 1 detected'")
	}
}

// TestHardeningSectionRendering: task ber-kategori hardening dirender
// sebagai checklist pass/fail; kategori lain tidak.
func TestHardeningSectionRendering(t *testing.T) {
	hard := TaskReport{
		Task:     store.Task{ID: "t_h", Tool: "hardening_linux", Status: "completed", Params: "{}"},
		Category: "hardening",
		Rows: []store.ResultRow{
			{Target: "ssh PermitRootLogin", State: "fail", Detail: "root login dibolehkan"},
			{Target: "permissions /etc/shadow", State: "pass", Detail: "640 root:shadow"},
			{Target: "auditd", State: "warn", Detail: "terinstal, tidak aktif"},
		},
	}
	dst := filepath.Join(t.TempDir(), "conv.html")
	if err := RenderConversation(dst, store.Conversation{}, []TaskReport{hard}); err != nil {
		t.Fatalf("RenderConversation: %v", err)
	}
	b, _ := os.ReadFile(dst)
	out := string(b)
	for _, want := range []string{
		"Hardening — Hardening Linux",
		"ssh PermitRootLogin",
		"root login dibolehkan",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("checklist hardening tidak memuat %q", want)
		}
	}

	// Task non-hardening tidak mendapat section.
	dst2 := filepath.Join(t.TempDir(), "native.html")
	if err := RenderConversation(dst2, store.Conversation{}, []TaskReport{{Task: nativeTask("t_9")}}); err != nil {
		t.Fatalf("RenderConversation: %v", err)
	}
	b2, _ := os.ReadFile(dst2)
	if strings.Contains(string(b2), "Hardening —") {
		t.Error("task non-hardening mendapat section hardening")
	}
}

func TestRenderProject(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "project-report.html")
	convA := store.Conversation{ID: "c_a", Title: "External scan", CreatedAt: 1000, UpdatedAt: 2000}
	convB := store.Conversation{ID: "c_b", Title: "", CreatedAt: 3000, UpdatedAt: 4000}
	groups := []ConvGroup{
		{Conv: convA, Tasks: []TaskReport{
			{Task: store.Task{ID: "t_1", Tool: "discover_hosts", Status: "completed", ConversationID: &convA.ID},
				Counters: map[string]int64{"live": 3}},
		}},
		{Conv: convB, Tasks: []TaskReport{
			{Task: store.Task{ID: "t_2", Tool: "port_scan", Status: "completed", ConversationID: &convB.ID}},
		}},
	}
	if err := RenderProject(dst, "clientA", groups); err != nil {
		t.Fatalf("RenderProject: %v", err)
	}
	raw, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	htmlDoc := string(raw)
	for _, want := range []string{
		"Project: clientA", "2 chats", "2 tasks",
		"External scan", "Untitled chat (1970-01-01)",
		"t_1", "t_2", "Discover Hosts", "Port Scan",
		"MITRE ATT&CK",
	} {
		if !strings.Contains(htmlDoc, want) {
			t.Errorf("laporan tidak memuat %q", want)
		}
	}
	// Task ID = anchor unik per task, dua-duanya harus ada.
	if !strings.Contains(htmlDoc, `id="t_1"`) || !strings.Contains(htmlDoc, `id="t_2"`) {
		t.Error("anchor task hilang")
	}
}

func TestRenderProjectEmpty(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "empty.html")
	conv := store.Conversation{ID: "c_x", Title: "fresh", CreatedAt: 1, UpdatedAt: 1}
	if err := RenderProject(dst, "new-project", []ConvGroup{{Conv: conv}}); err != nil {
		t.Fatalf("RenderProject: %v", err)
	}
	raw, _ := os.ReadFile(dst)
	if !strings.Contains(string(raw), "No tasks in this project yet") {
		t.Error("laporan kosong harus menyebut belum ada task")
	}
}
