package tools

// Test M-B lanjutan: macho_analyze, sample_meta, unpack_hint.
// Fixture: binari asli dari `go build` (GOOS=darwin/windows) + sintetis
// untuk path UPX! trailer. Pola sama dengan mb_test.go.

import (
	"bytes"
	"crypto/md5" //nolint:gosec // fingerprint test, bukan kripto keamanan
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

// runRe2 menjalankan tool RE dengan param sample + workdir sendiri,
// mengembalikan Output dan isi JSON artifact utamanya.
func runRe2(t *testing.T, tool *registry.Tool, sample, artifact string, extra map[string]any) (registry.Output, []byte) {
	t.Helper()
	dir := t.TempDir()
	params := map[string]any{"sample": sample}
	for k, v := range extra {
		params[k] = v
	}
	out, err := tool.Run(testCtx(), registry.Input{Params: params, Workdir: dir}, nopEmitter{})
	if err != nil {
		t.Fatalf("run %s: %v", tool.Name, err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, artifact))
	if err != nil {
		t.Fatalf("artifact %s: %v", artifact, err)
	}
	return out, raw
}

// --- macho_analyze ---

func TestMachoAnalyzeRealFixture(t *testing.T) {
	fixture := buildFixture(t, "darwin")
	out, raw := runRe2(t, MachoAnalyze(), fixture, "macho.json", nil)

	if out.Summary.Counters["load_commands"] < 3 {
		t.Errorf("load_commands = %d, terlalu sedikit untuk binary asli", out.Summary.Counters["load_commands"])
	}
	if out.Summary.Counters["sections"] == 0 {
		t.Error("sections kosong — parse gagal diam-diam")
	}
	var rep struct {
		Magic         string                  `json:"magic"`
		CPU           string                  `json:"cpu"`
		Type          string                  `json:"fileType"`
		Sections      []struct{ Name string } `json:"sections"`
		CodeSignature bool                    `json:"codeSignature"`
	}
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if rep.Magic != "MachO64" {
		t.Errorf("magic = %s, ingin MachO64 (go build darwin = 64-bit)", rep.Magic)
	}
	if rep.Type != "MH_EXECUTE" {
		t.Errorf("type = %s, ingin MH_EXECUTE", rep.Type)
	}
	if len(rep.Sections) == 0 {
		t.Error("sections kosong di artifact")
	}
	if !strings.Contains(strings.ToLower(rep.CPU), "arm") && !strings.Contains(strings.ToLower(rep.CPU), "x86") {
		t.Errorf("cpu = %s, tidak dikenali", rep.CPU)
	}
}

func TestMachoAnalyzeRejectsNonMacho(t *testing.T) {
	p := writeSample(t, "not-macho.bin", []byte("definitely not a mach-o file, just text"))
	if _, err := MachoAnalyze().Run(testCtx(), registry.Input{Params: map[string]any{"sample": p}, Workdir: t.TempDir()}, nopEmitter{}); err == nil {
		t.Fatal("file teks harusnya ditolak sebagai bukan Mach-O")
	}
}

// --- sample_meta ---

func TestSampleMetaHashesAndFormat(t *testing.T) {
	content := bytes.Repeat([]byte("agent1337-sample-meta\n"), 1000)
	p := writeSample(t, "meta-fixture.txt", content)

	out, raw := runRe2(t, SampleMeta(), p, "sample_meta.json", nil)

	s256 := sha256.Sum256(content)
	s1 := sha1.Sum(content)
	m5 := md5.Sum(content)
	if out.Summary.Counters["size_bytes"] != int64(len(content)) {
		t.Errorf("size_bytes = %d, ingin %d", out.Summary.Counters["size_bytes"], len(content))
	}
	var rep struct {
		SHA256 string `json:"sha256"`
		SHA1   string `json:"sha1"`
		MD5    string `json:"md5"`
		Format string `json:"format"`
	}
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if rep.SHA256 != hex.EncodeToString(s256[:]) {
		t.Errorf("sha256 = %s", rep.SHA256)
	}
	if rep.SHA1 != hex.EncodeToString(s1[:]) {
		t.Errorf("sha1 = %s", rep.SHA1)
	}
	if rep.MD5 != hex.EncodeToString(m5[:]) {
		t.Errorf("md5 = %s", rep.MD5)
	}
	if rep.Format != "unknown" {
		t.Errorf("format = %s, ingin unknown untuk teks biasa", rep.Format)
	}
}

func TestSampleMetaDetectsZip(t *testing.T) {
	zip := append([]byte("PK\x03\x04"), bytes.Repeat([]byte{0}, 512)...)
	p := writeSample(t, "thing.zip", zip)
	_, raw := runRe2(t, SampleMeta(), p, "sample_meta.json", nil)
	var rep struct {
		Format    string  `json:"format"`
		ZeroRatio float64 `json:"zeroRatio"`
	}
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if rep.Format != "ZIP" {
		t.Errorf("format = %s, ingin ZIP", rep.Format)
	}
	// 512 byte nol dari 516 → zero ratio hampir 1.
	if rep.ZeroRatio < 0.9 {
		t.Errorf("zeroRatio = %.2f, ingin >= 0.9", rep.ZeroRatio)
	}
}

// --- unpack_hint ---

func TestUnpackHintUpxTrailer(t *testing.T) {
	content := append(bytes.Repeat([]byte{0xAA}, 2048), []byte("UPX!\x02\x03")...)
	p := writeSample(t, "packed-fake.bin", content)

	out, raw := runRe2(t, UnpackHint(), p, "unpack_hint.json", nil)

	if out.Summary.Counters["markers_found"] != 1 {
		t.Errorf("markers_found = %d, ingin 1 (UPX! trailer)", out.Summary.Counters["markers_found"])
	}
	var rep struct {
		Verdict string `json:"verdict"`
		Markers []struct {
			Packer string `json:"packer"`
		} `json:"markers"`
	}
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if rep.Verdict != "packed" {
		t.Errorf("verdict = %s, ingin packed", rep.Verdict)
	}
	if len(rep.Markers) != 1 || rep.Markers[0].Packer != "UPX" {
		t.Errorf("markers = %+v, ingin [UPX]", rep.Markers)
	}
}

func TestUnpackHintNoMarkerOnCleanPE(t *testing.T) {
	fixture := buildFixture(t, "windows")
	_, raw := runRe2(t, UnpackHint(), fixture, "unpack_hint.json", nil)
	var rep struct {
		Verdict string            `json:"verdict"`
		Markers []json.RawMessage `json:"markers"`
	}
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if rep.Verdict != "no_marker" {
		t.Errorf("verdict = %s, ingin no_marker untuk binary Go polos", rep.Verdict)
	}
	if len(rep.Markers) != 0 {
		t.Errorf("markers = %d, ingin 0", len(rep.Markers))
	}
}

func TestUnpackHintErrorOnEmptySample(t *testing.T) {
	if _, err := UnpackHint().Run(testCtx(), registry.Input{Params: map[string]any{"sample": ""}, Workdir: t.TempDir()}, nopEmitter{}); err == nil {
		t.Fatal("sample kosong harusnya error")
	}
}
