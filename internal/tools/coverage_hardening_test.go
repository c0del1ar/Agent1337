package tools

// Suite tambahan P0 hardening — menutup celah coverage pada tool yang
// sebelumnya 0% (utilities, port_scan, obfuscate_go, pcap_summary).
//
// Semua test di sini deterministik: tanpa jaringan eksternal, tanpa sleep
// tetap, tanpa ketergantungan binary eksternal. port_scan memakai listener
// loopback ephemeral; obfuscate_go memakai stub `garble` di PATH.

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"agent1337/internal/registry"
)

// ---------------------------------------------------------------------------
// utilities.go — read_input / list_results / workspace_info
// ---------------------------------------------------------------------------

func runToolInput(t *testing.T, tool *registry.Tool, in registry.Input) (registry.Output, error) {
	t.Helper()
	if in.Workdir == "" {
		in.Workdir = t.TempDir()
	}
	return tool.Run(testCtx(), in, nopEmitter{})
}

func TestReadInputCountsEntriesAndSamples(t *testing.T) {
	dir := t.TempDir()
	// 3 komentar + 2 baris kosong + 8 baris isi → 8 entry, sampel 5.
	var b strings.Builder
	b.WriteString("# header\n\n")
	for i := 1; i <= 8; i++ {
		fmt.Fprintf(&b, "10.0.0.%d host%d\n", i, i)
		b.WriteString("\n")
	}
	p := filepath.Join(dir, "hosts.txt")
	if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := runToolInput(t, ReadInput(), registry.Input{
		Params:      map[string]any{"attachment_id": "att1"},
		Attachments: []registry.AttachmentFile{{ID: "att1", Filename: "hosts.txt", Path: p}},
	})
	if err != nil {
		t.Fatalf("read_input: %v", err)
	}
	if len(out.Summary.Notes) != 1 {
		t.Fatalf("Notes = %d, ingin 1", len(out.Summary.Notes))
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out.Summary.Notes[0]), &got); err != nil {
		t.Fatalf("note bukan JSON: %v", err)
	}
	if got["entries"] != float64(8) {
		t.Errorf("entries = %v, ingin 8 (komentar/blank harus dilewati)", got["entries"])
	}
	if got["attachment_id"] != "att1" || got["filename"] != "hosts.txt" {
		t.Errorf("metadata salah: %v", got)
	}
	sample, _ := got["sample"].([]any)
	if len(sample) != 5 {
		t.Errorf("len(sample) = %d, ingin 5 (sampel dibatasi)", len(sample))
	}
}

func TestReadInputTruncatesLongLine(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "long.txt")
	if err := os.WriteFile(p, []byte(strings.Repeat("A", 500)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := runToolInput(t, ReadInput(), registry.Input{
		Params:      map[string]any{"attachment_id": "att1"},
		Attachments: []registry.AttachmentFile{{ID: "att1", Filename: "long.txt", Path: p}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	_ = json.Unmarshal([]byte(out.Summary.Notes[0]), &got)
	sample, _ := got["sample"].([]any)
	if len(sample) != 1 {
		t.Fatalf("sample = %v", sample)
	}
	s := sample[0].(string)
	if len([]rune(s)) != 101 { // 100 char + ellipsis
		t.Errorf("baris panjang tidak dipotong: len=%d", len([]rune(s)))
	}
	if !strings.HasSuffix(s, "…") {
		t.Errorf("potongan tidak ditandai ellipsis: %q", s)
	}
}

func TestReadInputUnknownAttachmentRejected(t *testing.T) {
	_, err := runToolInput(t, ReadInput(), registry.Input{
		Params:      map[string]any{"attachment_id": "tidak-ada"},
		Attachments: []registry.AttachmentFile{{ID: "att1", Filename: "a", Path: "/tmp/a"}},
	})
	if err == nil || !strings.Contains(err.Error(), "tidak ditemukan") {
		t.Errorf("err = %v, ingin penolakan attachment tak dikenal", err)
	}
}

func TestReadInputMissingFileRejected(t *testing.T) {
	_, err := runToolInput(t, ReadInput(), registry.Input{
		Params:      map[string]any{"attachment_id": "att1"},
		Attachments: []registry.AttachmentFile{{ID: "att1", Filename: "gone", Path: "/nonexistent/x"}},
	})
	if err == nil || !strings.Contains(err.Error(), "baca attachment") {
		t.Errorf("err = %v, ingin error baca file", err)
	}
}

func TestListResultsEmpty(t *testing.T) {
	out, err := runToolInput(t, ListResults(), registry.Input{})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Summary.Notes) != 1 || out.Summary.Notes[0] != "no tasks yet in this conversation" {
		t.Errorf("Notes = %v, ingin pesan kosong", out.Summary.Notes)
	}
}

func TestListResultsSortedAndCapped(t *testing.T) {
	in := []registry.ConversationResults{
		{TaskID: "t3", Tool: "c", Status: "ok"},
		{TaskID: "t1", Tool: "a", Status: "ok"},
		{TaskID: "t2", Tool: "b", Status: "failed"},
	}
	out, err := runToolInput(t, ListResults(), registry.Input{
		Extra: map[string]any{"results": in},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Summary.Samples) != 3 || !strings.HasPrefix(out.Summary.Samples[0], "t1") {
		t.Errorf("Samples tidak terurut: %v", out.Summary.Samples)
	}
	var back []registry.ConversationResults
	if err := json.Unmarshal([]byte(out.Summary.Notes[0]), &back); err != nil {
		t.Fatalf("note bukan JSON: %v", err)
	}
	if back[0].TaskID != "t1" || back[2].TaskID != "t3" {
		t.Errorf("payload tidak terurut: %+v", back)
	}
}

func TestSamplesFromResultsRespectsMax(t *testing.T) {
	in := make([]registry.ConversationResults, 25)
	for i := range in {
		in[i] = registry.ConversationResults{TaskID: fmt.Sprintf("t%02d", i), Tool: "x", Status: "ok"}
	}
	got := samplesFromResults(in, 20)
	if len(got) != 20 {
		t.Errorf("len = %d, ingin 20", len(got))
	}
	if got[0] != "t00 · x · ok" {
		t.Errorf("format sample salah: %q", got[0])
	}
}

func TestWorkspaceInfoCleansPathAndReportsSize(t *testing.T) {
	// Input & ekspektasi memakai separator platform: Clean("/a/b/../c")
	// di Windows menghasilkan `\a\c` (bukan "/a/c"), jadi string literal
	// POSIX tidak portabel.
	in := filepath.FromSlash("/a/b/../c")
	want := filepath.Clean(in)
	out, err := runToolInput(t, WorkspaceInfo(), registry.Input{
		Extra: map[string]any{"workspace_path": in, "db_size_bytes": int64(4096)},
	})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out.Summary.Notes[0]), &got); err != nil {
		t.Fatal(err)
	}
	if got["workspace_path"] != want {
		t.Errorf("path tidak dibersihkan: %v (ingin %v)", got["workspace_path"], want)
	}
	if got["db_size_bytes"] != float64(4096) {
		t.Errorf("db_size_bytes = %v, ingin 4096", got["db_size_bytes"])
	}
}

func TestWorkspaceInfoWithoutExtra(t *testing.T) {
	out, err := runToolInput(t, WorkspaceInfo(), registry.Input{})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out.Summary.Notes[0]), &got); err != nil {
		t.Fatal(err)
	}
	if got["workspace_path"] != "." || got["db_size_bytes"] != float64(0) {
		t.Errorf("default salah: %v", got)
	}
}

func TestTruncateStr(t *testing.T) {
	if got := truncateStr("pendek", 10); got != "pendek" {
		t.Errorf("tidak dipotong: %q", got)
	}
	if got := truncateStr("0123456789", 4); got != "0123…" {
		t.Errorf("got %q, ingin %q", got, "0123…")
	}
}

// ---------------------------------------------------------------------------
// port_scan.go
// ---------------------------------------------------------------------------

func TestParsePortSpecVariants(t *testing.T) {
	got, err := ParsePortSpec("22,80,443")
	if err != nil || len(got) != 3 || got[0] != 22 || got[2] != 443 {
		t.Errorf("daftar = %v, err = %v", got, err)
	}
	got, err = ParsePortSpec("20-23,22")
	if err != nil || len(got) != 4 {
		t.Errorf("range+duplikat = %v (%d), err = %v", got, len(got), err)
	}
	for _, bad := range []string{"0", "65536", "abc", "22-", "99-1"} {
		if _, err := ParsePortSpec(bad); err == nil {
			t.Errorf("ParsePortSpec(%q) diterima, ingin error", bad)
		}
	}
}

func TestServiceForKnownAndUnknown(t *testing.T) {
	if got := serviceFor(22); got != "ssh" {
		t.Errorf("serviceFor(22) = %q, ingin ssh", got)
	}
	if got := serviceFor(65000); got != "unknown" {
		t.Errorf("serviceFor(65000) = %q, ingin unknown", got)
	}
}

func TestScanTCPClassifies(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	openPort := ln.Addr().(*net.TCPAddr).Port

	if got := scanTCP(testCtx(), "127.0.0.1", openPort, 2*time.Second); got != "open" {
		t.Errorf("port hidup = %q, ingin open", got)
	}

	// Port yang ditutup: bind lalu lepas → connect ditolak (refused).
	dead, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadPort := dead.Addr().(*net.TCPAddr).Port
	dead.Close()
	if got := scanTCP(testCtx(), "127.0.0.1", deadPort, 2*time.Second); got == "open" {
		t.Error("port tertutup dilaporkan open")
	}

	// Konteks batal → canceled, bukan error.
	ctx, cancel := context.WithCancel(testCtx())
	cancel()
	if got := scanTCP(ctx, "127.0.0.1", openPort, time.Second); got != "canceled" {
		t.Errorf("konteks batal = %q, ingin canceled", got)
	}
}

func TestWritePortScanArtifactsSortsAndWrites(t *testing.T) {
	dir := t.TempDir()
	rows := []portResult{
		{IP: "10.0.0.2", Port: 443, State: "open", Service: "https"},
		{IP: "10.0.0.1", Port: 80, State: "open", Service: "http"},
		{IP: "10.0.0.1", Port: 22, State: "open", Service: "ssh"},
	}
	refs, err := writePortScanArtifacts(dir, rows)
	if err != nil {
		t.Fatalf("writePortScanArtifacts: %v", err)
	}
	if len(refs) != 2 || refs[0].Entries != 3 || refs[0].SizeBytes == 0 {
		t.Errorf("refs = %+v", refs)
	}
	txt, err := os.ReadFile(filepath.Join(dir, "open-ports.txt"))
	if err != nil {
		t.Fatal(err)
	}
	want := "10.0.0.1:22 ssh\n10.0.0.1:80 http\n10.0.0.2:443 https\n"
	if string(txt) != want {
		t.Errorf("open-ports.txt =\n%q\ningin\n%q", string(txt), want)
	}
	jsonl, err := os.ReadFile(filepath.Join(dir, "open-ports.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(strings.TrimSpace(string(jsonl)), "\n") + 1; n != 3 {
		t.Errorf("jsonl punya %d baris, ingin 3", n)
	}
}

func TestWritePortScanArtifactsBadWorkdir(t *testing.T) {
	if _, err := writePortScanArtifacts(filepath.Join(t.TempDir(), "tidak-ada"), nil); err == nil {
		t.Error("workdir tak ada seharusnya error")
	}
}

func TestRunPortScanFindsOpenPortAndDegradesSyn(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port

	workdir := t.TempDir()
	out, err := runToolInput(t, PortScan(), registry.Input{
		Params: map[string]any{
			"targets":     []string{"127.0.0.1"},
			"ports":       fmt.Sprintf("%d", port),
			"mode":        "syn", // harus degrade ke connect scan
			"timeout_ms":  int64(2000),
			"concurrency": int64(4),
		},
		Workdir: workdir,
	})
	if err != nil {
		t.Fatalf("port_scan: %v", err)
	}
	if out.Summary.Counters["open_ports"] != 1 {
		t.Errorf("open_ports = %d, ingin 1 (ports: %v)", out.Summary.Counters["open_ports"], out.Summary.Samples)
	}
	if out.Summary.Counters["hosts"] != 1 || out.Summary.Counters["ports_each"] != 1 {
		t.Errorf("counter salah: %v", out.Summary.Counters)
	}
	if len(out.Artifacts) != 2 {
		t.Errorf("artifacts = %d, ingin 2", len(out.Artifacts))
	}
	if _, err := os.Stat(filepath.Join(workdir, "open-ports.jsonl")); err != nil {
		t.Errorf("jsonl tidak ditulis: %v", err)
	}
}

func TestRunPortScanRejectsBadSpec(t *testing.T) {
	_, err := runToolInput(t, PortScan(), registry.Input{
		Params: map[string]any{"targets": []string{"127.0.0.1"}, "ports": "70000"},
	})
	if err == nil {
		t.Error("port spec tak valid diterima")
	}
}

// ---------------------------------------------------------------------------
// obfuscate_go.go — determinisme argv + orkestrasi dengan stub garble
// ---------------------------------------------------------------------------

func TestBuildGarbleCmdIsDeterministic(t *testing.T) {
	got := buildGarbleCmd("deadbeef", "/w/out.bin")
	want := []string{"garble", "-seed=deadbeef", "build", "-o", "/w/out.bin", "./..."}
	if len(got) != len(want) {
		t.Fatalf("argv = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("argv = %v, ingin %v", got, want)
		}
	}
}

func TestValidGarbleSeed(t *testing.T) {
	for _, ok := range []string{"deadbeef", "DEADBEEF", "0123456789abcdef", "0123456789abcdef0123456789abcdef"} {
		if !validGarbleSeed(ok) {
			t.Errorf("validGarbleSeed(%q) = false, ingin true", ok)
		}
	}
	for _, bad := range []string{"", "random", "abc", "deadbeeg", "0123456789abcdef0", "0123456789abcdef0123456789abcdef0"} {
		if validGarbleSeed(bad) {
			t.Errorf("validGarbleSeed(%q) = true, ingin false", bad)
		}
	}
}

func TestFileSHA256(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(p, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := fileSHA256(p); got != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Errorf("sha256 = %q", got)
	}
	if got := fileSHA256("/tidak/ada"); got != "" {
		t.Errorf("file hilang = %q, ingin kosong", got)
	}
}

func TestGarbleVersionUnknownWhenMissing(t *testing.T) {
	if got := garbleVersion("/tidak/ada/garble"); got != "unknown" {
		t.Errorf("garbleVersion = %q, ingin unknown", got)
	}
}

// garbleStubSource mengembalikan isi stub garble untuk platform ini.
// Windows butuh .bat — skrip sh tidak dieksekusi cmd.exe (LookPath juga
// hanya menemukan nama via PATHEXT). Fail-mode mengembalikan exit 3.
func garbleStubSource(fail bool) string {
	if runtime.GOOS == "windows" {
		if fail {
			return "@echo off\r\n" +
				"if \"%1\"==\"--version\" (echo garble v0& exit /b 0)\r\n" +
				"echo boom 1>&2\r\n" +
				"exit /b 3\r\n"
		}
		return "@echo off\r\n" +
			"if \"%1\"==\"--version\" (echo garble v0.0.0-fake& exit /b 0)\r\n" +
			"setlocal enabledelayedexpansion\r\n" +
			"set \"out=\"\r\n" +
			"set \"prev=\"\r\n" +
			"for %%a in (%*) do (\r\n" +
			"  if \"!prev!\"==\"-o\" set \"out=%%a\"\r\n" +
			"  set \"prev=%%a\"\r\n" +
			")\r\n" +
			"if \"!out!\"==\"\" (echo stub: -o hilang 1>&2& exit /b 2)\r\n" +
			"<nul set /p=\"FAKE-OBFUSCATED\" > \"!out!\"\r\n" +
			"exit /b 0\r\n"
	}
	if fail {
		return "#!/bin/sh\n" +
			"if [ \"$1\" = \"--version\" ]; then echo 'garble v0'; exit 0; fi\n" +
			"echo 'boom' >&2\nexit 3\n"
	}
	return "#!/bin/sh\n" +
		"if [ \"$1\" = \"--version\" ]; then echo 'garble v0.0.0-fake'; exit 0; fi\n" +
		"out=\"\"; prev=\"\"\n" +
		"for a in \"$@\"; do if [ \"$prev\" = \"-o\" ]; then out=\"$a\"; fi; prev=\"$a\"; done\n" +
		"if [ -z \"$out\" ]; then echo 'stub: -o hilang' >&2; exit 2; fi\n" +
		"printf 'FAKE-OBFUSCATED' > \"$out\"\n" +
		"exit 0\n"
}

// installGarbleStub menaruh stub garble di PATH; nama file mengikuti
// platform (garble vs garble.bat).
func installGarbleStub(t *testing.T, fail bool) {
	t.Helper()
	dir := t.TempDir()
	name := "garble"
	if runtime.GOOS == "windows" {
		name = "garble.bat"
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(garbleStubSource(fail)), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// fakeGarble installs stub garble di PATH dan mengembalikan PATH asli.
func fakeGarble(t *testing.T) {
	t.Helper()
	installGarbleStub(t, false)
}

func writeTrivialModule(t *testing.T, dir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/fake\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"hi\") }\n"
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRunObfuscateGoRejectsBadInput(t *testing.T) {
	workdir := t.TempDir()
	cases := []struct {
		name   string
		params map[string]any
		want   string
	}{
		{"source_dir kosong", map[string]any{"source_dir": "  "}, "source_dir kosong"},
		{"source_dir tidak ada", map[string]any{"source_dir": filepath.Join(workdir, "missing")}, "tidak bisa dibaca"},
		{"seed tak valid", map[string]any{"source_dir": workdir, "seed": "zzz"}, "tidak valid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := runToolInput(t, ObfuscateGo(), registry.Input{
				Params: tc.params, Workdir: workdir,
			})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, ingin memuat %q", err, tc.want)
			}
		})
	}
}

func TestRunObfuscateGoHappyPath(t *testing.T) {
	fakeGarble(t)
	workdir := t.TempDir()
	src := filepath.Join(workdir, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTrivialModule(t, src)

	out, err := runToolInput(t, ObfuscateGo(), registry.Input{
		Params:  map[string]any{"source_dir": src, "seed": "deadbeef"},
		Workdir: workdir,
	})
	if err != nil {
		t.Fatalf("obfuscate_go: %v", err)
	}
	if out.Summary.Counters["output_bytes"] == 0 {
		t.Errorf("counter output_bytes = 0: %v", out.Summary.Counters)
	}
	if len(out.Artifacts) != 2 {
		t.Errorf("artifacts = %d, ingin 2 (binary + manifest)", len(out.Artifacts))
	}
	b, err := os.ReadFile(filepath.Join(workdir, "obfuscated.bin"))
	if err != nil || string(b) != "FAKE-OBFUSCATED" {
		t.Errorf("stub garble tidak dipanggil: %v %q", err, string(b))
	}
	raw, err := os.ReadFile(filepath.Join(workdir, "garble_manifest.json"))
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	var man map[string]any
	if err := json.Unmarshal(raw, &man); err != nil {
		t.Fatal(err)
	}
	if man["seed"] != "deadbeef" || man["garbleVersion"] != "garble v0.0.0-fake" {
		t.Errorf("manifest salah: %v", man)
	}
	obf, _ := man["obfuscated"].(map[string]any)
	if obf == nil || obf["sha256"] == "" {
		t.Errorf("manifest tidak mencatat hash hasil: %v", man)
	}
}

func TestRunObfuscateGoGarbleMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // tanpa garble sama sekali
	workdir := t.TempDir()
	_, err := runToolInput(t, ObfuscateGo(), registry.Input{
		Params:  map[string]any{"source_dir": workdir, "seed": "random"},
		Workdir: workdir,
	})
	if err == nil || !strings.Contains(err.Error(), "tidak ditemukan di PATH") {
		t.Errorf("err = %v, ingin penolakan garble absen", err)
	}
}

func TestRunObfuscateGoGarbleFailurePropagates(t *testing.T) {
	installGarbleStub(t, true)

	workdir := t.TempDir()
	_, err := runToolInput(t, ObfuscateGo(), registry.Input{
		Params:  map[string]any{"source_dir": workdir, "seed": "random"},
		Workdir: workdir,
	})
	if err == nil || !strings.Contains(err.Error(), "garble build gagal") {
		t.Errorf("err = %v, ingin propagasi exit garble", err)
	}
}

// ---------------------------------------------------------------------------
// pcap_summary.go — parser Ethernet/IPv4/IPv6 + blok pcapng
// ---------------------------------------------------------------------------

func newStats() *pcapStats {
	return &pcapStats{
		Hosts:      map[string]int64{},
		Protocols:  map[string]int64{},
		Talkers:    map[string]int64{},
		DNSQueries: map[string]int64{},
		HTTPReqs:   map[string]int64{},
	}
}

const httpReqLine = "GET / HTTP/1.1\r\nHost: example.com\r\n\r\n"

// ethIPv4TCP menyusun frame Ethernet(14) + IPv4(20) + TCP(20) + payload.
func ethIPv4TCP() []byte {
	f := make([]byte, 14+20+20+len(httpReqLine))
	binary.BigEndian.PutUint16(f[12:14], 0x0800) // IPv4
	ip := f[14:]
	ip[0] = 0x45 // v4, ihl=5
	binary.BigEndian.PutUint16(ip[2:4], 40)
	ip[8] = 64
	ip[9] = 6 // TCP
	copy(ip[12:16], []byte{10, 1, 2, 3})
	copy(ip[16:20], []byte{93, 184, 216, 34})
	tcp := ip[20:]
	binary.BigEndian.PutUint16(tcp[0:2], 1234)
	binary.BigEndian.PutUint16(tcp[2:4], 80)
	tcp[12] = 0x50 // data offset 5
	copy(tcp[20:], httpReqLine)
	return f
}

func TestParseEthernetIPv4TCPHTTP(t *testing.T) {
	st := newStats()
	parseEthernet(ethIPv4TCP(), st)
	if st.Protocols["TCP"] != 1 {
		t.Errorf("Protocols = %v, ingin TCP=1", st.Protocols)
	}
	if st.Hosts["10.1.2.3"] != 1 || st.Hosts["93.184.216.34"] != 1 {
		t.Errorf("Hosts = %v", st.Hosts)
	}
	if got := st.Talkers["10.1.2.3 -> 93.184.216.34"]; got != int64(len(httpReqLine)) {
		t.Errorf("Talkers = %v", st.Talkers)
	}
	if st.Protocols["HTTP"] != 1 || st.HTTPReqs["example.com/"] != 1 {
		t.Errorf("HTTP tidak dihitung: %v %v", st.Protocols, st.HTTPReqs)
	}
}

func TestParseEthernetShortFrameIgnored(t *testing.T) {
	st := newStats()
	parseEthernet([]byte{1, 2, 3}, st)
	if len(st.Protocols) != 0 || len(st.Hosts) != 0 {
		t.Errorf("frame pendek tidak boleh dihitung: %v %v", st.Protocols, st.Hosts)
	}
}

func TestParseEthernetVLANAndARP(t *testing.T) {
	st := newStats()
	vlan := make([]byte, 18)
	binary.BigEndian.PutUint16(vlan[12:14], 0x8100) // 802.1Q
	binary.BigEndian.PutUint16(vlan[16:18], 0x0806) // ARP setelah tag
	parseEthernet(vlan, st)
	if st.Protocols["ARP"] != 1 {
		t.Errorf("VLAN+ARP tidak dikenali: %v", st.Protocols)
	}

	st2 := newStats()
	trunc := make([]byte, 15)
	binary.BigEndian.PutUint16(trunc[12:14], 0x8100)
	parseEthernet(trunc, st2) // VLAN tanpa payload → return
	if len(st2.Protocols) != 0 {
		t.Errorf("VLAN terpotong tidak boleh dihitung: %v", st2.Protocols)
	}
}

func TestParseIPv4RejectsMalformed(t *testing.T) {
	for _, b := range [][]byte{
		{},               // terlalu pendek
		make([]byte, 20), // version 0
		append([]byte{0x45}, make([]byte, 10)...), // ihlclaims lebih besar dari data
	} {
		st := newStats()
		parseIPv4(b, st)
		if len(st.Hosts) != 0 {
			t.Errorf("frame IPv4 cacat dihitung: %v", st.Hosts)
		}
	}
}

func TestParseIPv4UDPAndUnknownProto(t *testing.T) {
	mk := func(proto byte) []byte {
		b := make([]byte, 20)
		b[0] = 0x45
		b[9] = proto
		copy(b[12:16], []byte{192, 168, 0, 1})
		copy(b[16:20], []byte{192, 168, 0, 2})
		return b
	}
	st := newStats()
	parseIPv4(mk(17), st)
	if st.Protocols["UDP"] != 1 {
		t.Errorf("UDP = %v", st.Protocols)
	}
	st2 := newStats()
	parseIPv4(mk(99), st2)
	if st2.Protocols["IP proto 99"] != 1 {
		t.Errorf("proto tak dikenal = %v", st2.Protocols)
	}
}

func TestParseIPv6(t *testing.T) {
	b := make([]byte, 40)
	b[0] = 0x60
	b[6] = 6 // next header TCP
	binary.BigEndian.PutUint16(b[8:10], 0x2001)
	binary.BigEndian.PutUint16(b[10:12], 0xdb8)
	copy(b[24:26], []byte{0x20, 0x01})
	st := newStats()
	parseIPv6(b, st)
	if st.Protocols["IPv6"] != 1 {
		t.Errorf("Protocols = %v", st.Protocols)
	}
	if len(st.Hosts) != 2 {
		t.Errorf("Hosts IPv6 = %v", st.Hosts)
	}
	st2 := newStats()
	parseIPv6([]byte{0x60, 0, 0}, st2)                                               // terpotong
	parseIPv6(func() []byte { c := make([]byte, 40); c[0] = 0x40; return c }(), st2) // bukan v6
	if len(st2.Hosts) != 0 {
		t.Errorf("IPv6 cacat dihitung: %v", st2.Hosts)
	}
}

// pcapngBlock membungkus body jadi blok pcapng lengkap (len|type|body|len).
func pcapngBlock(blockType uint32, body []byte) []byte {
	total := uint32(12 + len(body))
	out := make([]byte, 0, total)
	var hdr [8]byte
	binary.LittleEndian.PutUint32(hdr[0:4], total)
	binary.LittleEndian.PutUint32(hdr[4:8], blockType)
	out = append(out, hdr[:]...)
	out = append(out, body...)
	var tail [4]byte
	binary.LittleEndian.PutUint32(tail[:], total)
	return append(out, tail[:]...)
}

func pcapngIDB(linkType uint16) []byte {
	body := make([]byte, 8)
	binary.LittleEndian.PutUint16(body[0:2], linkType)
	return pcapngBlock(0x00000001, body)
}

func pcapngEPB(frame []byte) []byte {
	body := make([]byte, 16+len(frame))
	binary.LittleEndian.PutUint32(body[12:16], uint32(len(frame)))
	copy(body[16:], frame)
	return pcapngBlock(0x00000006, body)
}

const pcapngSHB = 0x0A0D0D0A

func TestParsePcapngEthernetLinktype(t *testing.T) {
	st := newStats()
	var stream []byte
	stream = append(stream, pcapngBlock(pcapngSHB, nil)...)
	stream = append(stream, pcapngIDB(1)...)
	stream = append(stream, pcapngEPB(ethIPv4TCP())...)
	stream = append(stream, pcapngEPB(ethIPv4TCP())...)

	count, dropped, err := parsePcapng(testCtx(), strings.NewReader(string(stream)), 10, st, nopEmitter{})
	if err != nil {
		t.Fatalf("parsePcapng: %v", err)
	}
	if count != 2 || dropped != 0 {
		t.Errorf("count=%d dropped=%d, ingin 2/0", count, dropped)
	}
	if st.Protocols["TCP"] != 2 {
		t.Errorf("Protocols = %v", st.Protocols)
	}
}

func TestParsePcapngDropsBeyondMaxPackets(t *testing.T) {
	st := newStats()
	var stream []byte
	stream = append(stream, pcapngBlock(pcapngSHB, nil)...)
	stream = append(stream, pcapngIDB(1)...)
	for i := 0; i < 4; i++ {
		stream = append(stream, pcapngEPB(ethIPv4TCP())...)
	}
	count, dropped, err := parsePcapng(testCtx(), strings.NewReader(string(stream)), 2, st, nopEmitter{})
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 || dropped != 2 {
		t.Errorf("count=%d dropped=%d, ingin 2/2", count, dropped)
	}
}

func TestParsePcapngRejectsUnsupportedLinktype(t *testing.T) {
	st := newStats()
	stream := append(pcapngBlock(pcapngSHB, nil), pcapngIDB(101)...) // LINKTYPE_RAW
	_, _, err := parsePcapng(testCtx(), strings.NewReader(string(stream)), 10, st, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "belum didukung") {
		t.Errorf("err = %v, ingin penolakan linktype", err)
	}
}

func TestParsePcapngRejectsBadBlockLength(t *testing.T) {
	st := newStats()
	var hdr [8]byte
	binary.LittleEndian.PutUint32(hdr[0:4], 8) // < 12
	binary.LittleEndian.PutUint32(hdr[4:8], pcapngSHB)
	_, _, err := parsePcapng(testCtx(), strings.NewReader(string(hdr[:])), 10, st, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "panjang block") {
		t.Errorf("err = %v, ingin penolakan panjang block", err)
	}
}

func TestParsePcapngSkipsShortEPBAndBeforeIDB(t *testing.T) {
	st := newStats()
	var stream []byte
	// EPB sebelum IDB harus diabaikan.
	stream = append(stream, pcapngEPB(ethIPv4TCP())...)
	stream = append(stream, pcapngIDB(1)...)
	stream = append(stream, pcapngBlock(0x00000006, make([]byte, 4))...) // EPB terlalu pendek
	stream = append(stream, pcapngEPB(ethIPv4TCP())...)
	count, _, err := parsePcapng(testCtx(), strings.NewReader(string(stream)), 10, st, nopEmitter{})
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("count = %d, ingin 1", count)
	}
}
