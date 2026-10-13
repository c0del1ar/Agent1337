package tools

// Test M-B: entropy_scan, pe_analyze, elf_analyze, crypto_identify,
// disasm_view, diff_binary — domain binary lanjutan (PLAN/10 §2.2).
//
// Fixture: ELF asli dari `go build` (Linux) dan PE asli dari
// `GOOS=windows go build` — struktur section/symbol/imports yang GENUINE,
// bukan byte palsu; test skip bila toolchain tidak ada (mis. sandbox tanpa
// go binary di PATH). Untuk entropy/crypto, fixture byte sintetis cukup.

import (
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

// buildFixture mengompilasi program Go kecil — ELF di Linux, PE di Windows
// target. Menghasilkan biner dengan section table + symbols sungguhan.
func buildFixture(t *testing.T, goos string) string {
	t.Helper()
	return buildFixtureArch(t, goos, runtime.GOARCH)
}

// buildFixtureArch memaksa arsitektur. Test yang mengunci struktur format
// spesifik (section ELF, PE x86-64) WAJIB memakai ini: runner macOS arm64
// menghasilkan Mach-O/arm64 bila arsitektur dibiarkan mengikuti host, dan
// asersi x86-64 gagal karena arsitektur, bukan karena bug tool.
func buildFixtureArch(t *testing.T, goos, goarch string) string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skipf("toolchain go tidak ada: %v", err)
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "main.go")
	if err := os.WriteFile(src, []byte("package main\n\nfunc main() { println(\"mb-fixture\") }\n"), 0o644); err != nil {
		t.Fatalf("write src: %v", err)
	}
	out := filepath.Join(dir, "fixture")
	if goos == "windows" {
		out += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", out, src)
	cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build (%s/%s): %v\n%s", goos, goarch, err, b)
	}
	return out
}

func runMTool(t *testing.T, tool *registry.Tool, params map[string]any) registry.Output {
	t.Helper()
	dir := t.TempDir()
	out, err := tool.Run(testCtx(), registry.Input{Params: params, Workdir: dir}, nopEmitter{})
	if err != nil {
		t.Fatalf("run %s: %v", tool.Name, err)
	}
	return out
}

// TestEntropyScanHighLowWindows: region acak (entropy ~8) ditandai high,
// region nol (entropy 0) tidak.
func TestEntropyScanHighLowWindows(t *testing.T) {
	big := make([]byte, 8192)
	if _, err := rand.Read(big); err != nil {
		t.Fatalf("rand: %v", err)
	}
	content := append(append([]byte{}, big...), make([]byte, 4096)...) // 8KB acak + 4KB nol
	p := writeSample(t, "mixed.bin", content)

	out := runMTool(t, EntropyScan(), map[string]any{"sample": p, "window_size": int64(1024)})
	if out.Summary.Counters["windows_total"] != 12 {
		t.Errorf("windows_total = %d, ingin 12", out.Summary.Counters["windows_total"])
	}
	// 8 window acak high; window nol tidak.
	if out.Summary.Counters["windows_high"] != 8 {
		t.Errorf("windows_high = %d, ingin 8", out.Summary.Counters["windows_high"])
	}
}

// TestEntropyScanSectionsOnELF: entropy per-section terisi untuk ELF asli.
// Fixture DI-PIN ke linux/amd64: runtime.GOOS di macOS menghasilkan Mach-O
// (section table beda) dan di windows menghasilkan PE — asersi ".text"
// ELF hanya bermakna untuk ELF sungguhan.
func TestEntropyScanSectionsOnELF(t *testing.T) {
	fixture := buildFixtureArch(t, "linux", "amd64")
	dir := t.TempDir()
	out, err := EntropyScan().Run(testCtx(), registry.Input{
		Params:  map[string]any{"sample": fixture, "window_size": int64(entropyWindowDef)},
		Workdir: dir,
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "entropy.json"))
	if err != nil {
		t.Fatalf("read entropy.json: %v", err)
	}
	if !strings.Contains(string(b), "\"sections\"") || !strings.Contains(string(b), ".text") {
		t.Error("entropy.json tidak memuat section .text — section table ELF tidak terbaca")
	}
	_ = out
}

// TestELFAnalyzeOnRealBinary: ELF hasil go build dianalisis — mitigasi
// NX/PIE, section, dan simbol FUNC terbaca. Fixture di-pin linux/amd64:
// host macOS menghasilkan Mach-O, host windows PE — bukan ELF.
func TestELFAnalyzeOnRealBinary(t *testing.T) {
	fixture := buildFixtureArch(t, "linux", "amd64")
	dir := t.TempDir()
	out, err := ELFAnalyze().Run(testCtx(), registry.Input{
		Params: map[string]any{"sample": fixture}, Workdir: dir,
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "elf.json"))
	if err != nil {
		t.Fatalf("read elf.json: %v", err)
	}
	rep := string(b)
	// Go binary (buildmode=exe default): PIE false (ET_EXEC), NX on,
	// RELRO aktif, simbol main.main ada. Jangan asumsikan PIE.
	for _, want := range []string{`"pie": false`, `"nx": true`, ".text", "main.main"} {
		if !strings.Contains(rep, want) {
			t.Errorf("elf.json tidak memuat %q", want)
		}
	}
	if out.Summary.Counters["sections"] < 5 {
		t.Errorf("sections = %d, ingin lebih banyak untuk Go binary", out.Summary.Counters["sections"])
	}
}

// TestPEAnalyzeOnWindowsBinary: PE hasil cross-compile GOOS=windows —
// format PE32+, machine x86-64, section .text. Arsitektur di-pin amd64:
// runner macOS arm64 menghasilkan PE arm64 bila dibiarkan host-default.
func TestPEAnalyzeOnWindowsBinary(t *testing.T) {
	fixture := buildFixtureArch(t, "windows", "amd64")
	dir := t.TempDir()
	if _, err := PEAnalyze().Run(testCtx(), registry.Input{
		Params: map[string]any{"sample": fixture}, Workdir: dir,
	}, nopEmitter{}); err != nil {
		t.Fatalf("run: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "pe.json"))
	if err != nil {
		t.Fatalf("read pe.json: %v", err)
	}
	rep := string(b)
	for _, want := range []string{`"format": "PE32+"`, `"machine": "x86-64"`, ".text"} {
		if !strings.Contains(rep, want) {
			t.Errorf("pe.json tidak memuat %q", want)
		}
	}
}

// TestELFAnalyzeRejectsNonELF: sampel bukan ELF ditolak dengan error jelas.
func TestELFAnalyzeRejectsNonELF(t *testing.T) {
	p := writeSample(t, "plain.txt", []byte("just text"))
	_, err := ELFAnalyze().Run(testCtx(), registry.Input{
		Params: map[string]any{"sample": p}, Workdir: t.TempDir(),
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "bukan ELF") {
		t.Errorf("err = %v, ingin penolakan bukan-ELF", err)
	}
}

// TestCryptoIdentifySignatures: sampel yang ditanami konstanta AES S-box +
// SHA-256 K + RSA OID terdeteksi dengan offset.
func TestCryptoIdentifySignatures(t *testing.T) {
	content := []byte("junk header\n\x00\x01")
	// AES S-box 16 byte pertama.
	sbox := []byte{0x63, 0x7c, 0x77, 0x7b, 0xf2, 0x6b, 0x6f, 0xc5, 0x30, 0x01, 0x67, 0x2b, 0xfe, 0xd7, 0xab, 0x76}
	off := int64(len(content))
	content = append(content, sbox...)
	// RSA OID.
	oid := []byte{0x2a, 0x86, 0x48, 0x86, 0xf7, 0x0d, 0x01, 0x01, 0x01}
	content = append(content, oid...)

	p := writeSample(t, "with-crypto.bin", content)
	dir := t.TempDir()
	out, err := CryptoIdentify().Run(testCtx(), registry.Input{
		Params: map[string]any{"sample": p}, Workdir: dir,
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if out.Summary.Counters["algorithms"] < 2 {
		t.Errorf("algorithms = %d, ingin >= 2 (AES + RSA)", out.Summary.Counters["algorithms"])
	}
	b, err := os.ReadFile(filepath.Join(dir, "crypto.json"))
	if err != nil {
		t.Fatalf("read crypto.json: %v", err)
	}
	rep := string(b)
	if !strings.Contains(rep, "\"AES\"") || !strings.Contains(rep, "\"RSA\"") {
		t.Error("crypto.json tidak memuat AES dan RSA")
	}
	// Offset S-box harus tepat (strconv untuk kontrak JSON angka).
	if !strings.Contains(rep, `"offset": `+strconv.FormatInt(off, 10)) {
		t.Errorf("offset AES S-box tidak tercatat pada %d", off)
	}
}

// TestCryptoIdentifyCleanFile: file tanpa konstanta → algorithms=0, dan
// notes menjelaskan bahwa itu bukan bukti ketiadaan kripto.
func TestCryptoIdentifyCleanFile(t *testing.T) {
	p := writeSample(t, "clean.txt", []byte(strings.Repeat("hello world ", 100)))
	out := runMTool(t, CryptoIdentify(), map[string]any{"sample": p})
	if out.Summary.Counters["algorithms"] != 0 {
		t.Errorf("algorithms = %d, ingin 0", out.Summary.Counters["algorithms"])
	}
	found := false
	for _, n := range out.Summary.Notes {
		if strings.Contains(n, "bukan bukti") {
			found = true
		}
	}
	if !found {
		t.Error("notes tidak menjelaskan keterbatasan deteksi")
	}
}

// TestDisasmViewOnRealBinary: ELF go build didekode — ada fungsi main.main
// dengan instruksi ter-dekode. Fixture di-pin linux/amd64 (x86 ELF) supaya
// asersi simbol & instruksi x86 berlaku sama di runner macOS/windows —
// disasm_view mendekode byte, tidak peduli host.
func TestDisasmViewOnRealBinary(t *testing.T) {
	fixture := buildFixtureArch(t, "linux", "amd64")
	dir := t.TempDir()
	out, err := DisasmView().Run(testCtx(), registry.Input{
		Params:  map[string]any{"sample": fixture, "max_funcs": int64(8), "filter": `main\.`},
		Workdir: dir,
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if out.Summary.Counters["functions"] == 0 {
		t.Fatal("tidak ada fungsi ter-dekode")
	}
	if out.Summary.Counters["instructions"] == 0 {
		t.Error("tidak ada instruksi ter-dekode")
	}
	b, err := os.ReadFile(filepath.Join(dir, "disasm.json"))
	if err != nil {
		t.Fatalf("read disasm.json: %v", err)
	}
	if !strings.Contains(string(b), "main.main") {
		t.Error("disasm.json tidak memuat main.main")
	}
}

// TestDiffBinaryDetectsDifferences: dua build beda-ubah → perbedaan
// terdeteksi; file identik → same.
func TestDiffBinaryDetectsDifferences(t *testing.T) {
	a := buildFixture(t, runtime.GOOS)
	// B: ELF yang sama tapi ditambah byte di akhir (append junk) — format
	// sama, size beda, hash beda, section table beda ukuran .text? Tidak —
	// append di akhir tidak mengubah section table. Gunakan file kedua:
	// salin + flip satu byte pada area data supaya hash berbeda namun
	// ukuran sama.
	bBytes, err := os.ReadFile(a)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	bBytes[len(bBytes)-10] ^= 0xff
	b := writeSample(t, "b-flip", bBytes)

	out := runMTool(t, DiffBinary(), map[string]any{"sample": a, "sample2": b})
	if out.Summary.Counters["differences"] == 0 {
		t.Fatal("perbedaan tidak terdeteksi")
	}
	// Same-shape variant: identik → same.
	c := writeSample(t, "c-same", bBytes)
	out2 := runMTool(t, DiffBinary(), map[string]any{"sample": b, "sample2": c})
	if out2.Summary.Counters["differences"] != 0 {
		t.Errorf("file identik dilaporkan beda: %d", out2.Summary.Counters["differences"])
	}
}
