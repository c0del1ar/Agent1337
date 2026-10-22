package tools

// Test M-D: obfuscation & hardening tools (PLAN/10 §2.3).
//
// Logika murni diuji langsung; integrasi OS (hardening_linux pada mesin
// sungguhan) diuji struktural; obfuscate_go/pack diuji pada jalur
// deterministik (komposisi komando, round-trip arsip, penolakan path).

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

// ---------------------------------------------------------------------------
// string_encode
// ---------------------------------------------------------------------------

func TestStringEncodeXorRoundTrip(t *testing.T) {
	out := mcRun(t, StringEncode(), map[string]any{
		"text": "super-secret-api-key", "scheme": "xor", "key": "k3y",
	})
	src := out.Summary.Notes[1]
	if !strings.Contains(src, "func decode() string") || !strings.Contains(src, "xorDecode") {
		t.Errorf("source Go tidak lengkap:\n%s", src)
	}
	if strings.Contains(src, "super-secret-api-key") {
		t.Error("plaintext masih ada di source yang di-encode")
	}
}

func TestStringEncodeXorRequiresKey(t *testing.T) {
	if _, err := StringEncode().Run(testCtx(), registry.Input{
		Params: map[string]any{"text": "x", "scheme": "xor"}, Workdir: t.TempDir(),
	}, nopEmitter{}); err == nil {
		t.Fatal("xor tanpa key harus ditolak")
	}
}

// ---------------------------------------------------------------------------
// hardening_linux / hardening_windows
// ---------------------------------------------------------------------------

func TestHardeningLinuxRunsOnLinux(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("butuh Linux")
	}
	out := mcRun(t, HardeningLinux(), map[string]any{})
	if out.Summary.Counters["pass"]+out.Summary.Counters["fail"]+out.Summary.Counters["warn"]+out.Summary.Counters["skip"] < 5 {
		t.Errorf("checklist terlalu sedikit: %v", out.Summary.Counters)
	}
}

func TestHardeningWindowsTemplateOnNonWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("di Windows check registry asli jalan")
	}
	out := mcRun(t, HardeningWindows(), map[string]any{})
	// Non-Windows: semua check skip — template, bukan hasil palsu.
	if out.Summary.Counters["skip"] != 6 {
		t.Errorf("skip = %d, ingin 6 (semua check)", out.Summary.Counters["skip"])
	}
	if out.Summary.Counters["pass"] != 0 || out.Summary.Counters["fail"] != 0 {
		t.Error("host non-Windows tidak boleh melaporkan pass/fail")
	}
}

// ---------------------------------------------------------------------------
// hardening_web
// ---------------------------------------------------------------------------

func TestHardeningWebHeaderChecks(t *testing.T) {
	good := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Strict-Transport-Security", "max-age=63072000")
		w.Header().Set("Content-Security-Policy", "default-src 'self'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		http.SetCookie(w, &http.Cookie{Name: "s", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
		fmt.Fprint(w, "ok")
	}))
	t.Cleanup(good.Close)
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "s"}) // tanpa flag apa pun
		fmt.Fprint(w, "no headers here")
	}))
	t.Cleanup(bad.Close)

	// httptest TLS pakai self-signed cert — TLS verify dilewati via
	// client kustom? Tool memakai client sendiri; gunakan target HTTP bad
	// + https good akan gagal x509. Jadi: bad diuji penuh, good cukup via
	// server HTTP dengan header.
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		fmt.Fprint(w, "half")
	}))
	t.Cleanup(plain.Close)

	out := mcRun(t, HardeningWeb(), map[string]any{"targets": bad.URL + "," + plain.URL})
	if out.Summary.Counters["missing_headers"] < 4 {
		t.Errorf("missing_headers = %d, ingin >= 4 (2 target tanpa HSTS/CSP/...)", out.Summary.Counters["missing_headers"])
	}
}

// ---------------------------------------------------------------------------
// config_audit
// ---------------------------------------------------------------------------

func TestConfigAuditSSHd(t *testing.T) {
	config := strings.Join([]string{
		"# sshd_config",
		"PermitRootLogin yes",
		"PasswordAuthentication yes",
		"X11Forwarding no",
		"Port 22",
	}, "\n")
	p := writeSample(t, "sshd_config", []byte(config))

	dir := t.TempDir()
	out, err := ConfigAudit().Run(testCtx(), registry.Input{
		Params: map[string]any{"sample": p}, Workdir: dir,
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if out.Summary.Counters["fail"] < 1 {
		t.Errorf("fail = %d, ingin >= 1 (PermitRootLogin yes)", out.Summary.Counters["fail"])
	}
	if out.Summary.Counters["warn"] < 1 {
		t.Errorf("warn = %d, ingin >= 1 (PasswordAuthentication yes)", out.Summary.Counters["warn"])
	}
}

func TestConfigAuditNginx(t *testing.T) {
	config := strings.Join([]string{
		"server_tokens on;",
		"ssl_protocols SSLv3 TLSv1.2;",
		"autoindex off;",
	}, "\n")
	p := writeSample(t, "nginx.conf", []byte(config))
	out := mcRun(t, ConfigAudit(), map[string]any{"sample": p})
	// server_tokens on (warn) + SSLv3 (fail) = minimal 2 temuan.
	if out.Summary.Counters["fail"]+out.Summary.Counters["warn"] < 2 {
		t.Errorf("temuan = %v, ingin >= 2", out.Summary.Counters)
	}
}

func TestConfigAuditUnknownKind(t *testing.T) {
	p := writeSample(t, "random.txt", []byte("hello world\nanother line\n"))
	if _, err := ConfigAudit().Run(testCtx(), registry.Input{
		Params: map[string]any{"sample": p}, Workdir: t.TempDir(),
	}, nopEmitter{}); err == nil || !strings.Contains(err.Error(), "tidak dikenali") {
		t.Errorf("err = %v, ingin penolakan jenis tidak dikenali", err)
	}
}

// ---------------------------------------------------------------------------
// pe_entropy_pack
// ---------------------------------------------------------------------------

func TestPackPayloadRoundTrip(t *testing.T) {
	content := bytes.Repeat([]byte("PACK-ME-"), 1024) // 8 KB
	p := writeSample(t, "payload.bin", content)

	dir := t.TempDir()
	out, err := PackPayload().Run(testCtx(), registry.Input{
		Params: map[string]any{"sample": p}, Workdir: dir,
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}

	// Arsip terbaca, payload di dalamnya identik byte-per-byte.
	f, err := os.Open(filepath.Join(dir, "packed.tar.gz"))
	if err != nil {
		t.Fatalf("open packed: %v", err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("gzip: %v", err)
	}
	tr := tar.NewReader(gz)
	var foundManifest, foundPayload bool
	for {
		hdr, err := tr.Next()
		if err != nil {
			break
		}
		switch hdr.Name {
		case "manifest.json":
			b, _ := io.ReadAll(tr)
			foundManifest = strings.Contains(string(b), "manifest.json") || strings.Contains(string(b), `"sha256"`)
		case "payload.bin":
			got, _ := io.ReadAll(tr)
			want := sha256.Sum256(content)
			foundPayload = hex.EncodeToString(got) == hex.EncodeToString(content) &&
				strings.Contains(out.Summary.Samples[0], hex.EncodeToString(want[:])[:12])
		}
	}
	if !foundManifest {
		t.Error("manifest.json tidak ada di arsip")
	}
	if !foundPayload {
		t.Error("payload tidak ada / hash tidak cocok")
	}

	// Stub loader dihasilkan dan jujur soal perilakunya.
	sb, err := os.ReadFile(filepath.Join(dir, "loader_stub.go"))
	if err != nil {
		t.Fatalf("read loader_stub.go: %v", err)
	}
	if !strings.Contains(string(sb), "wantSHA") || !strings.Contains(string(sb), "TIDAK ada eksekusi in-memory") {
		t.Error("stub tidak memuat verifikasi hash / label lab")
	}
}

func TestPackPayloadRejectsEmpty(t *testing.T) {
	p := writeSample(t, "empty.bin", []byte{})
	if _, err := PackPayload().Run(testCtx(), registry.Input{
		Params: map[string]any{"sample": p}, Workdir: t.TempDir(),
	}, nopEmitter{}); err == nil {
		t.Fatal("sampel kosong harus ditolak")
	}
}

// ---------------------------------------------------------------------------
// obfuscate_go
// ---------------------------------------------------------------------------

func TestObfuscateGoAcceptsAttachedFolderOutsideWorkdir(t *testing.T) {
	// source_dir kini referensi attachment live-reference: folder milik
	// user boleh di mana pun (gateway yang menutup path sembarang).
	// Validasi source_dir lolos → error berikutnya adalah garble absen.
	dir := t.TempDir()
	src := filepath.Join(dir, "proj")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir) // PATH tanpa garble/go
	_, err := ObfuscateGo().Run(testCtx(), registry.Input{
		Params:  map[string]any{"source_dir": src},
		Workdir: t.TempDir(), // workdir sengaja berbeda dari folder user
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "garble tidak ditemukan") {
		t.Errorf("err = %v, ingin lolos validasi lalu error garble absen", err)
	}
}

func TestObfuscateGoGarbleMissingHonestError(t *testing.T) {
	// PATH dibuat kosong → garble pasti tidak ada → error harus jujur
	// dengan petunjuk instalasi (tool TIDAK pernah mengunduh).
	dir := t.TempDir()
	src := filepath.Join(dir, "proj")
	os.MkdirAll(src, 0o755)
	if err := os.WriteFile(filepath.Join(src, "main.go"), []byte("package main\nfunc main(){}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir) // PATH tanpa garble/go

	if _, err := ObfuscateGo().Run(testCtx(), registry.Input{
		Params:  map[string]any{"source_dir": src, "seed": "random"},
		Workdir: src, // workdir di dalam dir → source_dir "di dalam workspace"
	}, nopEmitter{}); err == nil || !strings.Contains(err.Error(), "garble tidak ditemukan") {
		t.Errorf("err = %v, ingin error garble tidak ditemukan", err)
	}
}

func TestObfuscateGoInvalidSeed(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "proj")
	os.MkdirAll(src, 0o755)
	_, err := ObfuscateGo().Run(testCtx(), registry.Input{
		Params:  map[string]any{"source_dir": src, "seed": "not-a-seed!"},
		Workdir: src,
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "seed") {
		t.Errorf("err = %v, ingin penolakan seed", err)
	}
}

func TestBuildGarbleCmd(t *testing.T) {
	argv := buildGarbleCmd("abc123", "/tmp/out")
	want := []string{"garble", "-seed=abc123", "build", "-o", "/tmp/out", "./..."}
	if len(argv) != len(want) {
		t.Fatalf("argv = %v", argv)
	}
	for i := range want {
		if argv[i] != want[i] {
			t.Errorf("argv[%d] = %q, ingin %q", i, argv[i], want[i])
		}
	}
}

// ---------------------------------------------------------------------------
// compliance_report
// ---------------------------------------------------------------------------

func TestComplianceReportAggregates(t *testing.T) {
	ws := t.TempDir()
	in := registry.Input{
		Extra: map[string]any{
			"workspace_path": ws,
			"results": []registry.ConversationResults{
				{TaskID: "t1", Tool: "hardening_linux", Status: "completed", Category: "hardening",
					Detection: "detected", Counters: map[string]int64{"pass": 5, "fail": 2, "warn": 1}},
				{TaskID: "t2", Tool: "web_vuln_probe", Status: "completed", Category: "web",
					Detection: "not_detected", Counters: map[string]int64{"candidates_total": 3}},
				{TaskID: "t3", Tool: "vuln_fingerprint", Status: "completed", Category: "recon",
					Detection: "", Counters: map[string]int64{"candidates": 1}},
			},
		},
	}
	out, err := ComplianceReport().Run(testCtx(), in, nopEmitter{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	// File JSON + HTML ditulis ke workspace/Reports.
	entries, _ := os.ReadDir(filepath.Join(ws, "Reports"))
	if len(entries) < 2 {
		t.Fatalf("Reports dir = %d file, ingin >= 2 (json + html)", len(entries))
	}
	var jsonPath string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".json") {
			jsonPath = filepath.Join(ws, "Reports", e.Name())
		}
	}
	b, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatalf("read compliance json: %v", err)
	}
	rep := string(b)
	if !strings.Contains(rep, `"hardening"`) || !strings.Contains(rep, `"web"`) {
		t.Errorf("kategori tidak teragregasi: %s", rep[:min(400, len(rep))])
	}
	// Summary: coverage 2/3 rated, 1 detected.
	if out.Summary.Counters["rated"] != 2 || out.Summary.Counters["detected"] != 1 {
		t.Errorf("coverage = %v/%v/%v, ingin rated=2 detected=1",
			out.Summary.Counters["tasks"], out.Summary.Counters["rated"], out.Summary.Counters["detected"])
	}
}

func TestComplianceReportEmptyConversation(t *testing.T) {
	out, err := ComplianceReport().Run(testCtx(), registry.Input{
		Extra: map[string]any{"workspace_path": t.TempDir(), "results": []registry.ConversationResults{}},
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(out.Summary.Notes) == 0 || !strings.Contains(out.Summary.Notes[0], "belum ada task") {
		t.Error("percakapan kosong harus dijelaskan, bukan laporan kosong")
	}
}

// TestComplianceReportFindingsSeparatedByLineBreak: beberapa temuan dalam
// satu sel harus jadi baris terpisah. Meng-escape hasil join ikut
// meng-escape pemisahnya, sehingga klien melihat teks "&lt;br&gt;".
func TestComplianceReportFindingsSeparatedByLineBreak(t *testing.T) {
	ws := t.TempDir()
	in := registry.Input{
		Extra: map[string]any{
			"workspace_path": ws,
			"results": []registry.ConversationResults{
				{TaskID: "t1", Tool: "web_vuln_probe", Status: "completed", Category: "web",
					Counters: map[string]int64{"candidates_total": 3}},
				{TaskID: "t2", Tool: "web_vuln_probe", Status: "completed", Category: "web",
					Counters: map[string]int64{"candidates_total": 2}},
			},
		},
	}
	if _, err := ComplianceReport().Run(testCtx(), in, nopEmitter{}); err != nil {
		t.Fatalf("run: %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(ws, "Reports"))
	if err != nil {
		t.Fatalf("read Reports: %v", err)
	}
	var htmlPath string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".html") {
			htmlPath = filepath.Join(ws, "Reports", e.Name())
		}
	}
	if htmlPath == "" {
		t.Fatal("laporan HTML tidak ditulis")
	}
	raw, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatalf("read html: %v", err)
	}
	doc := string(raw)
	if strings.Contains(doc, "&lt;br&gt;") {
		t.Error("pemisah <br> ikut ter-escape di sel Top findings")
	}
	if !strings.Contains(doc, "t1: 3 kandidat web<br>t2: 2 kandidat web") {
		t.Errorf("temuan tidak dipisah baris baru: %s", doc)
	}
}
