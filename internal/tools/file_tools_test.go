package tools

// Test M-A: file_identify + strings_extract — domain binary vertical.
// Aturan domain (PLAN/10 §2.2): READ-ONLY. Test membuktikan identifikasi
// format, hash yang BENAR (hash file, bukan hash baris), entropy/packed
// hint, dan klasifikasi IOC strings_extract.

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

func runTool(t *testing.T, tool *registry.Tool, params map[string]any) registry.Output {
	t.Helper()
	dir := t.TempDir()
	out, err := tool.Run(testCtx(), registry.Input{
		Params: params, Workdir: dir,
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("run %s: %v", tool.Name, err)
	}
	return out
}

func testCtx() context.Context { return context.Background() }

type nopEmitter struct{}

func (nopEmitter) Log(level, msg string)           {}
func (nopEmitter) Counter(key string, delta int64) {}
func (nopEmitter) Progress(done, total int64)      {}
func (nopEmitter) Row(r registry.Row)              {}

// writeSample menulis byte ke file sampel dan mengembalikan path-nya.
func writeSample(t *testing.T, name string, content []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, content, 0o644); err != nil {
		t.Fatalf("write sample: %v", err)
	}
	return p
}

// TestFileIdentifyHashesAreFileHashes: hash yang dilaporkan harus sama
// persis dengan hash file standar (sha256sum). Ini regresi untuk keputusan
// M-A: importAttachment lama meng-hash per baris scanner — bukan hash file.
func TestFileIdentifyHashesAreFileHashes(t *testing.T) {
	content := []byte("MZ\x90\x00 some PE-ish content for hashing\n\x00\x01\x02")
	path := writeSample(t, "sample.exe", content)

	want256 := sha256.Sum256(content)
	want1 := sha1.Sum(content)
	wantmd5 := md5.Sum(content)

	out := runTool(t, FileIdentify(), map[string]any{"sample": path})
	sum, _ := out.Summary.Counters["size_bytes"]
	if sum != int64(len(content)) {
		t.Errorf("size = %d, ingin %d", sum, len(content))
	}
	// identify.json ada di Workdir Input; jalankan dengan workdir eksplisit
	// supaya artifact-nya bisa dibaca.
	dir := t.TempDir()
	if _, err := FileIdentify().Run(testCtx(), registry.Input{
		Params: map[string]any{"sample": path}, Workdir: dir,
	}, nopEmitter{}); err != nil {
		t.Fatalf("run: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "identify.json"))
	if err != nil {
		t.Fatalf("read identify.json: %v", err)
	}
	rep := string(b)
	if !strings.Contains(rep, hex.EncodeToString(want256[:])) {
		t.Errorf("sha256 tidak cocok dengan hash file (ingin %s)", hex.EncodeToString(want256[:])[:16])
	}
	if !strings.Contains(rep, hex.EncodeToString(want1[:])) {
		t.Error("sha1 tidak cocok")
	}
	if !strings.Contains(rep, hex.EncodeToString(wantmd5[:])) {
		t.Error("md5 tidak cocok")
	}
}

// TestFileIdentifyFormats: ELF, PE, dan teks teridentifikasi dari header.
func TestFileIdentifyFormats(t *testing.T) {
	elf := append([]byte{0x7f, 'E', 'L', 'F', 2, 1, 1, 0}, make([]byte, 40)...)
	elf[18] = 62 // e_machine = x86-64 (little endian)
	cases := []struct {
		name, content, wantFormat, wantArch string
	}{
		{"elf.bin", string(elf), "ELF", "64-bit"},
		{"sample.exe", "MZ\x90\x00" + strings.Repeat("\x00", 100), "PE/DOS", ""},
		// sniffFormat mengembalikan "" untuk teks; fallback "text/script"
		// terjadi di runFileIdentify (diuji terpisah di bawah).
		{"notes.txt", "hello world, plain text file\n", "", ""},
	}
	for _, tc := range cases {
		format, _, arch, _ := sniffFormat([]byte(tc.content), int64(len(tc.content)))
		if format != tc.wantFormat {
			t.Errorf("%s format = %q, ingin %q", tc.name, format, tc.wantFormat)
		}
		if tc.wantArch != "" && !strings.Contains(arch, tc.wantArch) {
			t.Errorf("%s arch = %q, ingin mengandung %q", tc.name, arch, tc.wantArch)
		}
	}

	// Fallback teks: file tanpa magic dikenali sebagai text/script lewat
	// jalur run penuh.
	p := writeSample(t, "notes.txt", []byte("hello world, plain text file\n"))
	dir := t.TempDir()
	out, err := FileIdentify().Run(testCtx(), registry.Input{
		Params: map[string]any{"sample": p}, Workdir: dir,
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("run text sample: %v", err)
	}
	if len(out.Summary.Samples) == 0 || !strings.Contains(out.Summary.Samples[0], "text/script") {
		t.Errorf("sampel teks tidak terdeteksi text/script: %v", out.Summary.Samples)
	}
}

// TestFileIdentifyPackedHint: data acak (entropy ~8) ditandai packed.
func TestFileIdentifyPackedHint(t *testing.T) {
	big := make([]byte, 64*1024)
	if _, err := rand.Read(big); err != nil {
		t.Fatalf("rand: %v", err)
	}
	p := writeSample(t, "packed.bin", big)
	out := runTool(t, FileIdentify(), map[string]any{"sample": p})
	found := false
	for _, s := range out.Summary.Notes {
		if strings.Contains(s, "entropy") && strings.Contains(s, "entropy_scan") {
			found = true
		}
	}
	// packed hint ada di Notes.
	if !found {
		t.Errorf("packed hint tidak muncul di notes: %v", out.Summary.Notes)
	}
}

// TestStringsExtractIOCs: URL/IP/path terklasifikasi, filter regex dan
// min_length bekerja.
func TestStringsExtractIOCs(t *testing.T) {
	content := strings.Join([]string{
		"http://malware.example.net/payload.php",
		"192.168.13.37 gateway",
		"C:\\Users\\victim\\AppData\\evil.exe",
		"ab",                        // terlalu pendek, diabaikan
		"ordinari string tanpa ioc", // lolos min_length, tanpa IOC
		"https://second.example.org/x",
	}, "\n") + "\n"
	p := writeSample(t, "dump.bin", []byte(content))

	dir := t.TempDir()
	out, err := StringsExtract().Run(testCtx(), registry.Input{
		Params:  map[string]any{"sample": p, "min_length": int64(4)},
		Workdir: dir,
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if out.Summary.Counters["ioc_count"] < 3 {
		t.Errorf("ioc_count = %d, ingin >= 3 (url, ip, path)", out.Summary.Counters["ioc_count"])
	}
	b, err := os.ReadFile(filepath.Join(dir, "iocs.json"))
	if err != nil {
		t.Fatalf("read iocs.json: %v", err)
	}
	rep := string(b)
	for _, want := range []string{
		"http://malware.example.net/payload.php",
		"192.168.13.37",
		"evil.exe",
		"https://second.example.org/x",
	} {
		if !strings.Contains(rep, want) {
			t.Errorf("iocs.json tidak memuat %q", want)
		}
	}

	// min_length: string pendek "ab" tidak ada di strings.txt.
	sb, err := os.ReadFile(filepath.Join(dir, "strings.txt"))
	if err != nil {
		t.Fatalf("read strings.txt: %v", err)
	}
	if strings.Contains(string(sb), "\nab\n") {
		t.Error("string di bawah min_length ikut ter-ekstrak")
	}
}

// TestStringsExtractFilter: filter regex hanya menyimpan yang cocok.
func TestStringsExtractFilter(t *testing.T) {
	content := "alpha-beta\nhttp://keep.me/x\ngamma-delta\n"
	p := writeSample(t, "f.bin", []byte(content))
	dir := t.TempDir()
	out, err := StringsExtract().Run(testCtx(), registry.Input{
		Params:  map[string]any{"sample": p, "min_length": int64(4), "filter": `^http`},
		Workdir: dir,
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if out.Summary.Counters["strings_total"] != 1 {
		t.Errorf("strings_total = %d, ingin 1 (hanya URL yang lolos filter)", out.Summary.Counters["strings_total"])
	}
}

// TestStringsExtractUnicode: UTF-16LE (string Windows) ter-ekstrak bila
// diminta.
func TestStringsExtractUnicode(t *testing.T) {
	// "HELLO-WORLD" sebagai UTF-16LE.
	var b []byte
	for _, r := range "HELLO-WORLD-UTF16" {
		b = append(b, byte(r), 0x00)
	}
	p := writeSample(t, "u.bin", b)
	dir := t.TempDir()
	_, err := StringsExtract().Run(testCtx(), registry.Input{
		Params:  map[string]any{"sample": p, "min_length": int64(4), "unicode": true},
		Workdir: dir,
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	sb, err := os.ReadFile(filepath.Join(dir, "strings.txt"))
	if err != nil {
		t.Fatalf("read strings.txt: %v", err)
	}
	if !strings.Contains(string(sb), "HELLO-WORLD-UTF16") {
		t.Errorf("string UTF-16LE tidak ter-ekstrak: %q", string(sb))
	}
}
