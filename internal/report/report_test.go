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
// berapa teknik yang SUDAH dinilai deteksinya. Tanpa skor, matriks dengan 1
// dari 3 teknik dinilai tampak sama "hijau"-nya dengan engagement yang
// dinilai penuh.
func TestCoverageScoreInMatrix(t *testing.T) {
	rated := nativeTask("t_1")
	rated.Detection = "detected"
	unrated := nativeTask("t_2")
	unrated.Detection = ""
	missed := nativeTask("t_3")
	missed.Detection = "not_detected"

	dst := filepath.Join(t.TempDir(), "conv.html")
	if err := RenderConversation(dst, store.Conversation{}, []TaskReport{
		{Task: rated, MitreID: "T1018"},
		{Task: unrated, MitreID: "T1046"},
		{Task: missed, MitreID: "T1190"},
	}); err != nil {
		t.Fatalf("RenderConversation: %v", err)
	}
	b, _ := os.ReadFile(dst)
	out := string(b)

	if !strings.Contains(out, "Coverage: <strong>2/3</strong> techniques rated · <strong>1</strong> detected") {
		t.Errorf("skor coverage tidak benar: cari 'Coverage: 2/3 techniques rated · 1 detected'")
	}
}

// TestAttackMatrixOneRowPerTechnique: teknik yang dijalankan dua kali dengan
// verdict berlawanan harus jadi SATU baris dengan verdict agregat. Tabel
// yang menampilkan T1046 dua kali — sekali hijau, sekali merah — tidak
// menjawab pertanyaan yang membuat tabel itu ada.
func TestAttackMatrixOneRowPerTechnique(t *testing.T) {
	det := nativeTask("t_det")
	det.Detection = "detected"
	det.DetectionRule = "ET SCAN"
	miss := nativeTask("t_miss")
	miss.Detection = "not_detected"
	miss.DetectionRule = "none"

	dst := filepath.Join(t.TempDir(), "conv.html")
	if err := RenderConversation(dst, store.Conversation{}, []TaskReport{
		{Task: det, MitreID: "T1046", MitreName: "Network Service Discovery"},
		{Task: miss, MitreID: "T1046", MitreName: "Network Service Discovery"},
	}); err != nil {
		t.Fatalf("RenderConversation: %v", err)
	}
	b, _ := os.ReadFile(dst)
	out := string(b)

	if got := strings.Count(out, "T1046"); got != 1 {
		t.Errorf("T1046 muncul %d kali, ingin 1 baris agregat", got)
	}
	if strings.Contains(out, "NOT detected") {
		t.Error("verdict agregat harus detected — detected menang atas not_detected")
	}
	if !strings.Contains(out, `<td>2</td>`) {
		t.Error("baris teknik harus menyebut jumlah run (2)")
	}
	if !strings.Contains(out, "Coverage: <strong>1/1</strong> techniques rated") {
		t.Error("coverage dihitung per teknik, bukan per task")
	}
	// Kedua aturan deteksi ikut terbawa, supaya pembaca tahu run mana
	// yang terdeteksi.
	for _, want := range []string{"ET SCAN", "none"} {
		if !strings.Contains(out, want) {
			t.Errorf("aturan deteksi %q hilang dari baris agregat", want)
		}
	}
}

// TestAttackMatrixReportsUnmappedTools: tool tanpa MitreID tidak boleh
// hilang diam-diam dari tabel — pembaca perlu tahu cakupannya tidak penuh.
func TestAttackMatrixReportsUnmappedTools(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "conv.html")
	if err := RenderConversation(dst, store.Conversation{}, []TaskReport{
		{Task: nativeTask("t_u")},
	}); err != nil {
		t.Fatalf("RenderConversation: %v", err)
	}
	b, _ := os.ReadFile(dst)
	if !strings.Contains(string(b), "have no technique mapping") {
		t.Error("tool tanpa teknik harus disebut di catatan")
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

// --- Ekspor streaming (audit #2) ---------------------------------------
//
// Laporan proyek besar tidak boleh memuat semua baris hasil ke memori.
// Test di bawah menegakkan tiga janji jalur exporter: tabel yang dipotong
// menyebut pemotongannya, jalur streaming menghasilkan HTML yang sama
// dengan jalur in-memory, dan ekspor yang gagal tidak meninggalkan file
// setengah jadi.

// TestResultsTruncationNote: judul Results menyebut jumlah baris TOTAL dan
// catatan menyebut berapa yang tidak ikut, supaya tabel yang dipotong
// tidak terbaca sebagai tabel lengkap.
func TestResultsTruncationNote(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "truncated.html")
	tr := TaskReport{
		Task: nativeTask("t_cut"),
		Rows: []store.ResultRow{{Target: "10.0.0.1", Port: 22, State: "open"}},
		// 5.500 baris di database, 1 yang dirender.
		RowsTotal: MaxRowsPerTask + 500,
	}
	if err := RenderTaskReport(dst, tr); err != nil {
		t.Fatalf("RenderTaskReport: %v", err)
	}
	raw, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	for _, want := range []string{
		"<h2>Results (5500)</h2>",
		"Showing the first 1 of 5500 rows",
		"The remaining 5499",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("laporan tidak memuat %q", want)
		}
	}
}

// TestResultsNoTruncationNoteWhenComplete: task yang barisnya utuh tidak
// mendapat catatan pemotongan — catatan itu hanya jujur kalau memang ada
// yang dipotong.
func TestResultsNoTruncationNoteWhenComplete(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "complete.html")
	tr := TaskReport{
		Task: nativeTask("t_full"),
		Rows: []store.ResultRow{{Target: "10.0.0.1", State: "open"}},
	}
	if err := RenderTaskReport(dst, tr); err != nil {
		t.Fatalf("RenderTaskReport: %v", err)
	}
	raw, _ := os.ReadFile(dst)
	doc := string(raw)
	if !strings.Contains(doc, "<h2>Results (1)</h2>") {
		t.Error("judul Results harus menyebut jumlah baris")
	}
	if strings.Contains(doc, "Showing the first") {
		t.Error("tabel lengkap tidak boleh menyebut pemotongan")
	}
}

// fakeProvider memasok summary tanpa baris, lalu melengkapi tiap task saat
// diminta — persis kontrak exporter.
type fakeProvider struct {
	full     map[string]TaskReport
	summary  map[string][]TaskReport
	sumCalls []string
	details  []string
	err      error
}

func (p *fakeProvider) Summary(convID string) ([]TaskReport, error) {
	p.sumCalls = append(p.sumCalls, convID)
	if p.err != nil {
		return nil, p.err
	}
	return p.summary[convID], nil
}

func (p *fakeProvider) Detail(tr TaskReport) (TaskReport, error) {
	if p.err != nil {
		return tr, p.err
	}
	p.details = append(p.details, tr.Task.ID)
	if full, ok := p.full[tr.Task.ID]; ok {
		return full, nil
	}
	return tr, nil
}

// TestRenderConversationFromMatchesInMemory: jalur streaming harus
// menghasilkan dokumen yang sama dengan jalur in-memory untuk data yang
// sama. Kalau keduanya berbeda, exporter diam-diam mengubah deliverable.
func TestRenderConversationFromMatchesInMemory(t *testing.T) {
	conv := store.Conversation{ID: "c1", Title: "Engagement", CreatedAt: 1000}
	full := []TaskReport{
		{
			Task:     store.Task{ID: "t1", Tool: "port_scan", Status: "completed"},
			Counters: map[string]int64{"open": 2},
			Rows: []store.ResultRow{
				{Target: "10.0.0.1", Port: 22, State: "open"},
				{Target: "10.0.0.2", Port: 443, State: "closed"},
			},
		},
		{
			Task:     store.Task{ID: "t2", Tool: "discover_hosts", Status: "completed"},
			Counters: map[string]int64{"live": 1},
			Rows:     []store.ResultRow{{Target: "10.0.0.3", State: "responded"}},
		},
	}

	dir := t.TempDir()
	memPath := filepath.Join(dir, "memory.html")
	if err := RenderConversation(memPath, conv, full); err != nil {
		t.Fatalf("RenderConversation: %v", err)
	}

	p := &fakeProvider{
		full: map[string]TaskReport{"t1": full[0], "t2": full[1]},
		summary: map[string][]TaskReport{"c1": {
			{Task: full[0].Task, Counters: full[0].Counters},
			{Task: full[1].Task, Counters: full[1].Counters},
		}},
	}
	streamPath := filepath.Join(dir, "stream.html")
	summaries, err := RenderConversationFrom(streamPath, conv, p)
	if err != nil {
		t.Fatalf("RenderConversationFrom: %v", err)
	}

	if len(summaries) != 2 {
		t.Fatalf("summary = %d task, ingin 2", len(summaries))
	}
	if len(p.sumCalls) != 1 || p.sumCalls[0] != "c1" {
		t.Errorf("Summary dipanggil %v, ingin sekali untuk c1", p.sumCalls)
	}
	// Detail dipanggil sekali per task, berurutan — bukan di muka.
	if strings.Join(p.details, ",") != "t1,t2" {
		t.Errorf("Detail dipanggil %v, ingin [t1 t2]", p.details)
	}

	memDoc := stripFooter(t, memPath)
	streamDoc := stripFooter(t, streamPath)
	if memDoc != streamDoc {
		t.Errorf("HTML streaming berbeda dari in-memory\n--- memory ---\n%s\n--- stream ---\n%s",
			memDoc, streamDoc)
	}
}

// TestRenderProjectFromStreamsAndReturnsSummaries: proyek besar memakai
// jalur yang sama, dan groups yang dikembalikan sudah berisi summary —
// itu yang dipakai menyusun snapshot tanpa query ulang.
func TestRenderProjectFromStreamsAndReturnsSummaries(t *testing.T) {
	convA := store.Conversation{ID: "c_a", Title: "A", CreatedAt: 1}
	convB := store.Conversation{ID: "c_b", Title: "B", CreatedAt: 2}
	p := &fakeProvider{
		full: map[string]TaskReport{
			"t1": {Task: store.Task{ID: "t1", Tool: "port_scan", Status: "completed"},
				Rows: []store.ResultRow{{Target: "10.0.0.1", State: "open"}}},
			"t2": {Task: store.Task{ID: "t2", Tool: "discover_hosts", Status: "completed"},
				Rows: []store.ResultRow{{Target: "10.0.0.2", State: "responded"}}},
		},
		summary: map[string][]TaskReport{
			"c_a": {{Task: store.Task{ID: "t1", Tool: "port_scan", Status: "completed"}}},
			"c_b": {{Task: store.Task{ID: "t2", Tool: "discover_hosts", Status: "completed"}}},
		},
	}

	dst := filepath.Join(t.TempDir(), "project.html")
	filled, err := RenderProjectFrom(dst, "clientA", []ConvGroup{{Conv: convA}, {Conv: convB}}, p, nil)
	if err != nil {
		t.Fatalf("RenderProjectFrom: %v", err)
	}
	if len(filled) != 2 || len(filled[0].Tasks) != 1 || len(filled[1].Tasks) != 1 {
		t.Fatalf("groups terisi = %+v", filled)
	}
	if strings.Join(p.sumCalls, ",") != "c_a,c_b" {
		t.Errorf("Summary dipanggil %v", p.sumCalls)
	}
	if strings.Join(p.details, ",") != "t1,t2" {
		t.Errorf("Detail dipanggil %v", p.details)
	}
	raw, _ := os.ReadFile(dst)
	doc := string(raw)
	for _, want := range []string{"Project: clientA", "10.0.0.1", "10.0.0.2"} {
		if !strings.Contains(doc, want) {
			t.Errorf("laporan tidak memuat %q", want)
		}
	}
}

// TestRenderProjectFromFailureLeavesNoFile: ekspor yang gagal di tengah
// jalan tidak boleh meninggalkan file setengah jadi yang terlihat seperti
// deliverable valid.
func TestRenderProjectFromFailureLeavesNoFile(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "broken.html")
	conv := store.Conversation{ID: "c1", Title: "x"}
	p := &fakeProvider{
		summary: map[string][]TaskReport{"c1": {
			{Task: store.Task{ID: "t1", Tool: "port_scan", Status: "completed"}},
		}},
		err: fmt.Errorf("db hilang"),
	}
	if _, err := RenderProjectFrom(dst, "p", []ConvGroup{{Conv: conv}}, p, nil); err == nil {
		t.Fatal("ekspor gagal harus mengembalikan error")
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Errorf("file tujuan ada setelah kegagalan: %v", err)
	}
	if _, err := os.Stat(dst + ".tmp"); !os.IsNotExist(err) {
		t.Errorf("file sementara tertinggal: %v", err)
	}
}

// stripFooter membaca laporan tanpa footer, karena footer memuat waktu
// render dan kedua jalur dirender pada detik yang bisa berbeda.
func stripFooter(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	if i := strings.Index(doc, "<footer>"); i >= 0 {
		return doc[:i]
	}
	return doc
}

// --- Screenshot embed cap (audit #6) -----------------------------------
//
// Screenshot di-embed supaya laporan tetap satu file, tapi satu task
// web_crawl bisa menyimpan PNG untuk ratusan halaman. Tanpa batas, file
// deliverable menjadi ratusan MB dan tidak bisa dibuka atau dikirim.

// pngArtifact menulis file PNG kecil dan mengembalikan Artifact-nya.
func pngArtifact(t *testing.T, dir, name string, size int) store.Artifact {
	t.Helper()
	data := make([]byte, size)
	copy(data, []byte("\x89PNG\r\n\x1a\n"))
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return store.Artifact{Name: name, Path: p, Kind: "image", SizeBytes: int64(size)}
}

// TestScreenshotEmbedCapByCount: hanya MaxEmbeddedShots gambar pertama yang
// di-embed, sisanya disebut namanya.
func TestScreenshotEmbedCapByCount(t *testing.T) {
	dir := t.TempDir()
	var arts []store.Artifact
	for i := 0; i < MaxEmbeddedShots+3; i++ {
		arts = append(arts, pngArtifact(t, dir, fmt.Sprintf("page-%02d.png", i), 64))
	}

	dst := filepath.Join(t.TempDir(), "conv.html")
	if err := RenderConversation(dst, store.Conversation{}, []TaskReport{
		{Task: nativeTask("t_shots"), Arts: arts},
	}); err != nil {
		t.Fatalf("RenderConversation: %v", err)
	}
	raw, _ := os.ReadFile(dst)
	doc := string(raw)

	if got := strings.Count(doc, "data:image/png;base64,"); got != MaxEmbeddedShots {
		t.Errorf("gambar ter-embed = %d, ingin %d", got, MaxEmbeddedShots)
	}
	if !strings.Contains(doc, fmt.Sprintf("Embedded %d of %d screenshots", MaxEmbeddedShots, len(arts))) {
		t.Error("laporan harus menyebut berapa screenshot yang di-embed")
	}
	// Yang dilewati tetap bisa ditemukan pembaca.
	if !strings.Contains(doc, fmt.Sprintf("page-%02d.png", MaxEmbeddedShots)) {
		t.Error("screenshot yang dilewati harus disebut namanya")
	}
}

// TestScreenshotEmbedCapBySize: file yang lebih besar dari sisa anggaran
// dilewati utuh, bukan dipotong — PNG terpotong tidak bisa dirender.
func TestScreenshotEmbedCapBySize(t *testing.T) {
	dir := t.TempDir()
	big := pngArtifact(t, dir, "huge.png", MaxEmbeddedShotBytes+1)
	small := pngArtifact(t, dir, "small.png", 128)

	dst := filepath.Join(t.TempDir(), "conv.html")
	if err := RenderConversation(dst, store.Conversation{}, []TaskReport{
		{Task: nativeTask("t_big_shot"), Arts: []store.Artifact{big, small}},
	}); err != nil {
		t.Fatalf("RenderConversation: %v", err)
	}
	raw, _ := os.ReadFile(dst)
	doc := string(raw)

	if got := strings.Count(doc, "data:image/png;base64,"); got != 1 {
		t.Errorf("gambar ter-embed = %d, ingin 1 (hanya yang kecil)", got)
	}
	if !strings.Contains(doc, "huge.png") {
		t.Error("file yang terlalu besar harus tetap disebut namanya")
	}
}

// TestScreenshotEmbedNoNoteUnderCap: di bawah batas tidak ada catatan —
// catatan pemotongan hanya jujur kalau memang ada yang dipotong.
func TestScreenshotEmbedNoNoteUnderCap(t *testing.T) {
	dir := t.TempDir()
	arts := []store.Artifact{
		pngArtifact(t, dir, "a.png", 64),
		pngArtifact(t, dir, "b.png", 64),
	}
	dst := filepath.Join(t.TempDir(), "conv.html")
	if err := RenderConversation(dst, store.Conversation{}, []TaskReport{
		{Task: nativeTask("t_few_shots"), Arts: arts},
	}); err != nil {
		t.Fatalf("RenderConversation: %v", err)
	}
	raw, _ := os.ReadFile(dst)
	if strings.Contains(string(raw), "Embedded") {
		t.Error("tanpa pemotongan tidak boleh ada catatan embed")
	}
}

// TestSectionsBalanced: setiap <section> harus ditutup tepat sekali. HTML
// yang tidak seimbang masih "jalan" di browser, tapi rusak begitu ada yang
// mem-parse-nya (konversi PDF, ekstraksi data).
func TestSectionsBalanced(t *testing.T) {
	dir := t.TempDir()
	tr := TaskReport{
		Task:     shellTask("t_bal", "id"),
		Counters: shellCounters(0),
		Arts:     writeShellFixtures(t, dir, strings.ReplaceAll(metaFixture, "PLACEHOLDER", "id"), "uid=0\n", ""),
		Rows:     []store.ResultRow{{Target: "x", State: "ok"}},
	}
	dst := filepath.Join(t.TempDir(), "conv.html")
	if err := RenderConversation(dst, store.Conversation{}, []TaskReport{tr}); err != nil {
		t.Fatalf("RenderConversation: %v", err)
	}
	raw, _ := os.ReadFile(dst)
	doc := string(raw)
	if open, closed := strings.Count(doc, "<section>"), strings.Count(doc, "</section>"); open != closed {
		t.Errorf("section tidak seimbang: %d buka, %d tutup", open, closed)
	}
}

// TestSeveritySummaryFromRowExtras: jalur in-memory menghitung rollup dari
// payload tool. Rating di luar skala ("unknown", "info") tidak boleh ikut —
// memasukkannya membuat "temuan" berarti "ada baris".
func TestSeveritySummaryFromRowExtras(t *testing.T) {
	rows := []store.ResultRow{
		{Target: "pkg:npm/lodash@4", State: "vulnerable", Extra: `{"severity":"critical"}`},
		{Target: "pkg:npm/lodash@4", State: "vulnerable", Extra: `{"severity":"HIGH"}`},
		{Target: "pkg:npm/minimist@1", State: "vulnerable", Extra: `{"severity":"Moderate"}`},
		{Target: "CVE-2030-0001", State: "known", Extra: `{"cvss_severity":"low"}`},
		{Target: "CVE-2030-0002", State: "unknown", Extra: `{"cvss_severity":"unknown"}`},
		{Target: "plain", State: "ok"},
	}
	dst := filepath.Join(t.TempDir(), "task.html")
	tr := TaskReport{Task: store.Task{ID: "t_sev", Tool: "osv_query", Status: "completed"}, Rows: rows}
	if err := RenderTaskReport(dst, tr); err != nil {
		t.Fatalf("RenderTaskReport: %v", err)
	}
	raw, _ := os.ReadFile(dst)
	doc := string(raw)

	if !strings.Contains(doc, "<h2>Findings by severity</h2>") {
		t.Fatal("laporan satu task harus punya rollup severity")
	}
	for level, want := range map[string]int{"critical": 1, "high": 1, "medium": 1, "low": 1} {
		needle := fmt.Sprintf(`<div class="counter sev-%s"><span class="n">%d</span>`, level, want)
		if !strings.Contains(doc, needle) {
			t.Errorf("severity %s: ingin %d, tidak ditemukan %q", level, want, needle)
		}
	}
	if !strings.Contains(doc, "<strong>4</strong> findings rated by severity") {
		t.Error("total temuan harus 4; rating di luar skala tidak dihitung")
	}
}

// TestSeveritySummaryPrefersSQLCounts: angka dari GROUP BY menang atas baris
// yang dipegang. Inilah yang menjaga rollup tetap benar ketika tabel task
// dipotong ke MaxRowsPerTask.
func TestSeveritySummaryPrefersSQLCounts(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "conv.html")
	tr := TaskReport{
		Task: store.Task{ID: "t_cut", Tool: "osv_query", Status: "completed"},
		// Hanya dua baris yang ikut dirender...
		Rows: []store.ResultRow{
			{Target: "a", State: "vulnerable", Extra: `{"severity":"high"}`},
			{Target: "b", State: "vulnerable", Extra: `{"severity":"high"}`},
		},
		RowsTotal: 900,
		// ...tapi seluruh database berisi 900 temuan.
		Severity: map[string]int{"critical": 12, "high": 888},
	}
	if err := RenderConversation(dst, store.Conversation{Title: "cut"}, []TaskReport{tr}); err != nil {
		t.Fatalf("RenderConversation: %v", err)
	}
	raw, _ := os.ReadFile(dst)
	doc := string(raw)

	if !strings.Contains(doc, `<div class="counter sev-critical"><span class="n">12</span>`) {
		t.Error("critical harus 12 dari GROUP BY, bukan 0 dari baris yang dipotong")
	}
	if !strings.Contains(doc, `<div class="counter sev-high"><span class="n">888</span>`) {
		t.Error("high harus 888 dari GROUP BY, bukan 2 dari baris yang dipotong")
	}
	if !strings.Contains(doc, "<strong>900</strong> findings rated by severity") {
		t.Error("total harus 900")
	}
}

// TestSeveritySummaryOmittedWhenNothingRated: engagement tanpa rating tidak
// boleh menampilkan "0 findings", yang akan terbaca sebagai "bersih".
func TestSeveritySummaryOmittedWhenNothingRated(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "conv.html")
	tr := TaskReport{
		Task: store.Task{ID: "t_plain", Tool: "port_scan", Status: "completed"},
		Rows: []store.ResultRow{{Target: "10.0.0.1", Port: 80, State: "open"}},
	}
	if err := RenderConversation(dst, store.Conversation{Title: "plain"}, []TaskReport{tr}); err != nil {
		t.Fatalf("RenderConversation: %v", err)
	}
	raw, _ := os.ReadFile(dst)
	if strings.Contains(string(raw), "Findings by severity") {
		t.Error("tanpa rating, section severity harus tidak muncul")
	}
}

// TestSeveritySummaryAggregatesAcrossTasks: rollup percakapan menjumlahkan
// semua task, dan urutannya mengikuti skala (critical lebih dulu).
func TestSeveritySummaryAggregatesAcrossTasks(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "conv.html")
	tasks := []TaskReport{
		{Task: store.Task{ID: "a", Tool: "osv_query", Status: "completed"},
			Severity: map[string]int{"high": 2}},
		{Task: store.Task{ID: "b", Tool: "credential_exposed", Status: "completed"},
			Severity: map[string]int{"critical": 1, "high": 1}},
	}
	if err := RenderConversation(dst, store.Conversation{Title: "multi"}, tasks); err != nil {
		t.Fatalf("RenderConversation: %v", err)
	}
	raw, _ := os.ReadFile(dst)
	doc := string(raw)

	if !strings.Contains(doc, `<div class="counter sev-critical"><span class="n">1</span>`) {
		t.Error("critical harus 1")
	}
	if !strings.Contains(doc, `<div class="counter sev-high"><span class="n">3</span>`) {
		t.Error("high harus 3 (2+1)")
	}
	crit := strings.Index(doc, "sev-critical")
	high := strings.Index(doc, "sev-high")
	if crit == -1 || high == -1 || crit > high {
		t.Error("critical harus dirender sebelum high")
	}
}

// TestReportHasPrintStyles: laporan ini deliverable yang sering dicetak
// atau disimpan sebagai PDF. Tanpa aturan cetak, tabel terpotong di tengah
// baris dan latar abu-abu menghabiskan tinta.
func TestReportHasPrintStyles(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "conv.html")
	if err := RenderConversation(dst, store.Conversation{Title: "print"},
		[]TaskReport{{Task: store.Task{ID: "a", Tool: "port_scan", Status: "completed"}}}); err != nil {
		t.Fatalf("RenderConversation: %v", err)
	}
	raw, _ := os.ReadFile(dst)
	doc := string(raw)

	for _, needle := range []string{
		"@media print",
		"@page{margin:16mm}",
		"break-inside:avoid",
		"thead{display:table-header-group}",
		"body{max-width:none;padding:0;background:#fff;color:#000}",
	} {
		if !strings.Contains(doc, needle) {
			t.Errorf("style cetak tidak memuat %q", needle)
		}
	}
}

// TestReportStylesTocAndLinks: daftar isi dan anchor sebelumnya memakai
// gaya default browser (biru, bergaris bawah) yang tidak cocok dengan
// laporan. Keduanya harus punya aturan sendiri.
func TestReportStylesTocAndLinks(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "conv.html")
	if err := RenderConversation(dst, store.Conversation{Title: "toc"},
		[]TaskReport{{Task: store.Task{ID: "a", Tool: "port_scan", Status: "completed"}}}); err != nil {
		t.Fatalf("RenderConversation: %v", err)
	}
	raw, _ := os.ReadFile(dst)
	doc := string(raw)

	if !strings.Contains(doc, `<ol class="toc">`) {
		t.Fatal("laporan percakapan harus punya daftar isi")
	}
	for _, needle := range []string{".toc{margin", ".toc li{margin", "a{color:#1f5f9e"} {
		if !strings.Contains(doc, needle) {
			t.Errorf("style daftar isi/link tidak memuat %q", needle)
		}
	}
}

func TestRenderProjectFindingsSection(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "r.html")
	findings := []store.Finding{{
		ID: "f_1", ProjectID: "ws_1", Title: "SQLi /login", Severity: "critical",
		Asset: "https://x/login", BodyMD: "1. send payload", VRTID: "server_side_injection.sql_injection",
	}}
	if err := renderProject(dst, "clientA", nil, identityDetail, findings, nil); err != nil {
		t.Fatalf("renderProject: %v", err)
	}
	raw, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	html := string(raw)
	for _, want := range []string{"Findings", "SQLi /login", "server_side_injection.sql_injection", "sev-critical"} {
		if !strings.Contains(html, want) {
			t.Errorf("section findings kehilangan %q", want)
		}
	}
}

func TestRenderProjectFindingsTrafficEvidence(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "r.html")
	findings := []store.Finding{{
		ID: "f_1", ProjectID: "ws_1", Title: "SQLi /login", Severity: "high",
		Asset: "https://x/login", BodyMD: "payload", SourceTool: "sql_inject",
	}}
	traffic := map[string][]store.TrafficFlow{
		"f_1": {{
			ID: "tf_1", Method: "POST", URL: "https://x/login",
			ReqHeaders: "Host: x\r\n", ReqBody: `{"u":"' OR 1=1--"}`,
			RespStatus: 500, RespHeaders: "Content-Type: text/plain\r\n",
			RespBody: "SQL syntax error", DurationMS: 42,
		}},
	}
	if err := renderProject(dst, "clientA", nil, identityDetail, findings, traffic); err != nil {
		t.Fatalf("renderProject: %v", err)
	}
	raw, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	for _, want := range []string{
		"Captured traffic", "POST https://x/login", "tf_1",
		"OR 1=1--", "SQL syntax error", "HTTP 500", "Captured traffic", "Request", "Response",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("bukti traffic kehilangan %q", want)
		}
	}
}

// TestShellTraceSandboxedNote: task shell_run yang berjalan di sandbox
// proctree menyatakan kontainmen di laporan, bukan klaim "not a sandbox".
func TestShellTraceSandboxedNote(t *testing.T) {
	dir := t.TempDir()
	meta := strings.Replace(metaFixture, `"killed": false,`, `"killed": false,`+"\n"+`  "sandboxed": true,`, 1)
	arts := writeShellFixtures(t, dir, meta, "sandbox output\n", "")
	dst := filepath.Join(t.TempDir(), "task.html")
	if err := RenderTask(dst, shellTask("t_sb", "echo sandbox output"), shellCounters(0), nil, arts); err != nil {
		t.Fatalf("RenderTask: %v", err)
	}
	b, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	out := string(b)
	if !strings.Contains(out, "proctree sandbox") {
		t.Errorf("laporan sandboxed tidak menyebut proctree sandbox: %s", out)
	}
	if strings.Contains(out, "not a sandbox") {
		t.Errorf("laporan sandboxed masih mengklaim not a sandbox")
	}
}

// TestShellTraceNonSandboxedNote: task tanpa flag sandbox tetap jujur
// bahwa shell_run bukan sandbox.
func TestShellTraceNonSandboxedNote(t *testing.T) {
	dir := t.TempDir()
	arts := writeShellFixtures(t, dir, metaFixture, "plain output\n", "")
	dst := filepath.Join(t.TempDir(), "task.html")
	if err := RenderTask(dst, shellTask("t_ns", "echo plain output"), shellCounters(0), nil, arts); err != nil {
		t.Fatalf("RenderTask: %v", err)
	}
	b, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	out := string(b)
	if !strings.Contains(out, "not a sandbox") {
		t.Errorf("laporan non-sandbox harus tetap menyatakan bukan sandbox")
	}
}
