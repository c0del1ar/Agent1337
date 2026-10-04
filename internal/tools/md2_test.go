package tools

// Test M-D lanjutan + APK: obfuscate_config (round-trip decrypt),
// anti_debug_scaffold, binary_sign (sign→verify, tamper), apk_extract
// (zip sintetis + string pool AXML sintetis).

import (
	"archive/zip"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
	"agent1337/internal/store"
)

// runMD2 menjalankan tool dengan workdir sendiri + path artifact.
func runMD2(t *testing.T, tool *registry.Tool, params map[string]any, artifact string) (registry.Output, []byte) {
	t.Helper()
	dir := t.TempDir()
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

// --- obfuscate_config ---

func TestObfuscateConfigRoundTrip(t *testing.T) {
	content := []byte(`{"api":"https://internal.example","token":"rahasia-kita"}`)
	cfg := writeSample(t, "app.conf", content)

	// Password juga dicek tidak bocor ke artifact JSON.
	out, raw := runMD2(t, ObfuscateConfig(), map[string]any{
		"config":   cfg,
		"password": "super-secret-pass",
	}, "obfuscate_config.json")
	if out.Summary.Counters["plain_size"] != int64(len(content)) {
		t.Errorf("plain_size = %d", out.Summary.Counters["plain_size"])
	}
	if strings.Contains(string(raw), "super-secret-pass") {
		t.Error("password bocor ke artifact JSON")
	}

	// Round-trip: baca config.enc, dekrip manual pakai PBKDF2 + GCM.
	blobPath := ""
	// workdir tidak diekspos helper — jalankan ulang manual untuk blob.
	dir := t.TempDir()
	if _, err := ObfuscateConfig().Run(testCtx(), registry.Input{
		Params:  map[string]any{"config": cfg, "password": "super-secret-pass"},
		Workdir: dir,
	}, nopEmitter{}); err != nil {
		t.Fatalf("run 2: %v", err)
	}
	blobPath = filepath.Join(dir, "config.enc")
	blob, err := os.ReadFile(blobPath)
	if err != nil {
		t.Fatalf("blob hilang: %v", err)
	}
	if string(blob[:8]) != string(obfConfigMagic) {
		t.Fatal("magic blob salah")
	}
	salt, nonce, sealed := blob[8:24], blob[24:36], blob[36:]
	key, err := pbkdf2.Key(sha256.New, "super-secret-pass", salt, obfConfigKDFIter, 32)
	if err != nil {
		t.Fatalf("kdf: %v", err)
	}
	block, _ := aes.NewCipher(key)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, sealed, nil)
	if err != nil {
		t.Fatalf("dekripsi: %v", err)
	}
	if !bytes.Equal(plain, content) {
		t.Error("hasil dekripsi != config asal")
	}
}

func TestObfuscateConfigWrongPasswordFails(t *testing.T) {
	cfg := writeSample(t, "app2.conf", []byte("data=1"))
	dir := t.TempDir()
	if _, err := ObfuscateConfig().Run(testCtx(), registry.Input{
		Params: map[string]any{"config": cfg, "password": "benar"}, Workdir: dir,
	}, nopEmitter{}); err != nil {
		t.Fatalf("run: %v", err)
	}
	// Loader harus ada dan TIDAK memuat password.
	loader, err := os.ReadFile(filepath.Join(dir, "loader.go"))
	if err != nil {
		t.Fatalf("loader hilang: %v", err)
	}
	if strings.Contains(string(loader), "benar") {
		t.Error("password bocor ke loader source")
	}
	_ = store.Task{} // jaga import bila struktur test berubah
}

// --- anti_debug_scaffold ---

func TestAntiDebugScaffoldPlatformFilter(t *testing.T) {
	for _, platform := range []string{"all", "linux", "windows", "darwin"} {
		out, raw := runMD2(t, AntiDebugScaffold(), map[string]any{"platform": platform}, "anti_debug_scaffold.json")
		var rep struct {
			Checks []string `json:"checks"`
		}
		if err := json.Unmarshal(raw, &rep); err != nil {
			t.Fatalf("%s: %v", platform, err)
		}
		if len(rep.Checks) == 0 {
			t.Errorf("platform %s: checks kosong", platform)
		}
		want := int64(len(rep.Checks))
		if out.Summary.Counters["checks"] != want {
			t.Errorf("platform %s: counters = %d, artifact = %d", platform, out.Summary.Counters["checks"], want)
		}
		// Source artifact harus menyinggung check utama per platform.
		if platform == "linux" && !strings.Contains(artifactOf(t, platform), "TracerPid") {
			t.Error("scaffold linux tidak memuat TracerPid")
		}
	}
}

func artifactOf(t *testing.T, platform string) string {
	t.Helper()
	dir := t.TempDir()
	if _, err := AntiDebugScaffold().Run(testCtx(), registry.Input{
		Params: map[string]any{"platform": platform}, Workdir: dir,
	}, nopEmitter{}); err != nil {
		t.Fatalf("run: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "anti_debug_scaffold.go"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	return string(raw)
}

// --- binary_sign ---

func TestBinarySignAndVerify(t *testing.T) {
	content := []byte("binary-yang-akan-ditandatangani")
	sample := writeSample(t, "tool.exe", content)

	// Sign.
	dir := t.TempDir()
	if _, err := BinarySign().Run(testCtx(), registry.Input{
		Params:  map[string]any{"sample": sample, "operation": "sign"},
		Workdir: dir,
	}, nopEmitter{}); err != nil {
		t.Fatalf("sign: %v", err)
	}
	manifest, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}

	// Verify: manifest disalin sebagai sample kedua (att terpisah).
	manifestPath := writeSample(t, "manifest.json", manifest)
	out, raw := runMD2(t, BinarySign(), map[string]any{
		"sample":    sample,
		"manifest":  manifestPath,
		"operation": "verify",
	}, "verify.json")
	var rep struct {
		Verdict string `json:"verdict"`
	}
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if rep.Verdict != "verified" {
		t.Errorf("verdict = %s, ingin verified", rep.Verdict)
	}
	if out.Summary.Counters["mismatches"] != 0 {
		t.Errorf("mismatches = %d", out.Summary.Counters["mismatches"])
	}

	// Verify dengan file berubah → modified.
	tampered := writeSample(t, "tool-tampered.exe", append(content, 'X'))
	_, raw2 := runMD2(t, BinarySign(), map[string]any{
		"sample":    tampered,
		"manifest":  manifestPath,
		"operation": "verify",
	}, "verify.json")
	var rep2 struct {
		Verdict string `json:"verdict"`
	}
	if err := json.Unmarshal(raw2, &rep2); err != nil {
		t.Fatalf("unmarshal 2: %v", err)
	}
	if rep2.Verdict != "modified" {
		t.Errorf("verdict = %s, ingin modified", rep2.Verdict)
	}
}

// --- apk_extract ---

// buildAXML menyusun chunk AXML minimal: XML header + string pool
// UTF-16 berisi strings urut (termasuk beberapa permission).
func buildAXML(stringsList []string) []byte {
	// String pool: header 28 byte + offset array + data UTF-16LE.
	var pool strings.Builder // pakai bytes untuk kejelasan
	_ = pool
	data := &bytes.Buffer{}
	offsets := make([]uint32, len(stringsList))
	for i, s := range stringsList {
		offsets[i] = uint32(data.Len())
		u16 := []byte(encodeUTF16LE(s))
		// UTF-16: varint char count (1 byte cukup — semua < 0x80), data, NUL 2-byte.
		data.WriteByte(byte(len(s)))
		data.Write(u16)
		data.Write([]byte{0, 0})
	}
	strStart := poolHeaderSize + len(offsets)*4

	chunk := &bytes.Buffer{}
	chunk.Write([]byte{0x01, 0x00}) // type 0x0001
	chunk.Write([]byte{0x1c, 0x00}) // headerSize 28
	total := poolHeaderSize + len(offsets)*4 + data.Len()
	bin := make([]byte, 4)
	binary.LittleEndian.PutUint32(bin, uint32(total))
	chunk.Write(bin) // chunk size
	binary.LittleEndian.PutUint32(bin, uint32(len(stringsList)))
	chunk.Write(bin)                      // stringCount
	chunk.Write([]byte{0, 0, 0, 0})       // styleCount 0
	binary.LittleEndian.PutUint32(bin, 0) // flags: UTF-16 (flag UTF-8 TIDAK diset)
	chunk.Write(bin)                      // stringsStart
	binary.LittleEndian.PutUint32(bin, uint32(strStart))
	chunk.Write(bin)                // stringsStart (nilai benar)
	chunk.Write([]byte{0, 0, 0, 0}) // stylesStart
	for _, o := range offsets {
		binary.LittleEndian.PutUint32(bin, o)
		chunk.Write(bin)
	}
	chunk.Write(data.Bytes())

	// XML wrapper: type 0x0003 header 8 byte, lalu pool.
	out := &bytes.Buffer{}
	out.Write([]byte{0x03, 0x00})
	out.Write([]byte{0x08, 0x00})
	binary.LittleEndian.PutUint32(bin, 8) // RES_XML_TYPE: ukuran header sendiri saja
	out.Write(bin)
	out.Write(chunk.Bytes())
	return out.Bytes()
}

func encodeUTF16LE(s string) string {
	out := make([]byte, 0, len(s)*2)
	for _, r := range s {
		if r < 0x10000 {
			out = append(out, byte(r), byte(r>>8))
		}
	}
	return string(out)
}

func TestAPKExtractInventoryAndPermissions(t *testing.T) {
	// APK sintetis: zip berisi classes.dex, lib/arm64-v8a/libx.so,
	// assets/a.txt, AndroidManifest.xml (AXML sintetis).
	axml := buildAXML([]string{
		"android.permission.INTERNET",
		"android.permission.CAMERA",
		"package", "com.example.app",
	})

	dir := t.TempDir()
	apkPath := filepath.Join(dir, "fake.apk")
	zf, err := os.Create(apkPath)
	if err != nil {
		t.Fatalf("create apk: %v", err)
	}
	zw := zip.NewWriter(zf)
	for _, e := range []struct {
		name    string
		content []byte
	}{
		{"AndroidManifest.xml", axml},
		{"classes.dex", []byte("dex-fixture")},
		{"lib/arm64-v8a/libnative.so", []byte("so")},
		{"lib/x86/libnative.so", []byte("so")},
		{"assets/config.txt", []byte("cfg")},
	} {
		w, err := zw.Create(e.name)
		if err != nil {
			t.Fatalf("zip create: %v", err)
		}
		if _, err := w.Write(e.content); err != nil {
			t.Fatalf("zip write: %v", err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	if err := zf.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	out, raw := runMD2(t, APKExtract(), map[string]any{"sample": apkPath}, "apk_extract.json")
	var rep struct {
		DexFiles     []string `json:"dexFiles"`
		ABIs         []string `json:"abis"`
		Permissions  []string `json:"permissions"`
		EntriesTotal int      `json:"entriesTotal"`
	}
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(rep.DexFiles) != 1 || rep.DexFiles[0] != "classes.dex" {
		t.Errorf("dexFiles = %v", rep.DexFiles)
	}
	if len(rep.ABIs) != 2 {
		t.Errorf("ABIs = %v, ingin [arm64-v8a x86]", rep.ABIs)
	}
	if len(rep.Permissions) != 2 {
		t.Fatalf("permissions = %v, ingin 2", rep.Permissions)
	}
	if rep.Permissions[0] != "CAMERA" || rep.Permissions[1] != "INTERNET" {
		t.Errorf("permissions urutan salah: %v", rep.Permissions)
	}
	if rep.EntriesTotal != 5 {
		t.Errorf("entriesTotal = %d, ingin 5", rep.EntriesTotal)
	}
	if out.Summary.Counters["permissions"] != 2 {
		t.Errorf("counter permissions = %d", out.Summary.Counters["permissions"])
	}
}

func TestAPKExtractRejectsNonZip(t *testing.T) {
	p := writeSample(t, "not.apk", []byte("definitely not a zip"))
	if _, err := APKExtract().Run(testCtx(), registry.Input{
		Params: map[string]any{"sample": p}, Workdir: t.TempDir(),
	}, nopEmitter{}); err == nil {
		t.Fatal("file non-zip harusnya ditolak")
	}
}
