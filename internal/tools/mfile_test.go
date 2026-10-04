package tools

// Test dex_analyze + dotnet_analyze (PLAN/10 §2.2, domain binary lanjutan).
//
// DEX diuji dengan fixture SINTETIS minimal-but-valid yang dirakit sesuai
// spec Android DEX: little-endian, uleb128, MUTF-8 berterminasi NUL, heap
// string terurut, checksum adler32 (offset 12..end) + signature SHA-1
// (offset 32..end) dihitung ulang. Parser-nya memang implementasi spec,
// jadi fixture yang mengikuti spec adalah fixture yang sah.
//
// .NET diuji lewat fungsi parser PURE (parseMetaDataRoot, parseTableRows,
// dotnetHeapStrings) dengan blob BSJB sintetis, plus path error integrasi
// (bukan PE; PE asli tanpa direktori COM). Assembly .NET asli tidak
// tersedia sebagai fixture — keterbatasan ini disebut di laporan.

import (
	"bytes"
	"crypto/sha1"
	"encoding/binary"
	"fmt"
	"hash/adler32"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

// ------------------------------------------------------------------ DEX

// appendUleb menambahkan nilai uleb128 ke slice (spec DEX: 7 bit per byte,
// bit tinggi = masih lanjut).
func appendUleb(b []byte, v uint32) []byte {
	for {
		c := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			c |= 0x80
		}
		b = append(b, c)
		if v == 0 {
			return b
		}
	}
}

// buildDexFixture merakit DEX minimal-but-valid: header 0x70, 9 string_ids
// (heap terurut, termasuk 2 permission + kelas reflection), 5 type_ids,
// 1 proto_id, 2 method_ids, 1 class_def ("Lcom/foo/Bar;") dengan
// class_data berisi 1 method ACC_NATIVE + 1 method ACC_ABSTRACT.
func buildDexFixture(t *testing.T, version string) []byte {
	t.Helper()
	strs := []string{
		"Lcom/foo/Bar;",
		"Ldalvik/system/DexClassLoader;",
		"Ljava/lang/Object;",
		"Ljava/lang/reflect/Method;",
		"V",
		"android.permission.CAMERA",
		"android.permission.INTERNET",
		"main",
		"run",
	}
	const (
		hdrSize     = 0x70
		offStrIDs   = hdrSize
		offTypeIDs  = offStrIDs + 9*4
		offProtoIDs = offTypeIDs + 5*4
		offMethIDs  = offProtoIDs + 1*12
		offClassDef = offMethIDs + 2*8
		offStrData  = offClassDef + 1*32
	)

	// String data + class_data dirakit dulu agar offset & ukuran total
	// diketahui sebelum header ditulis.
	var strData []byte
	strOffs := make([]uint32, len(strs))
	for i, s := range strs {
		strOffs[i] = uint32(offStrData + len(strData))
		strData = appendUleb(strData, uint32(len(s))) // ASCII: utf16 len == byte len
		strData = append(strData, s...)
		strData = append(strData, 0x00) // terminator string_data_item
	}
	classData := appendUleb(nil, 0)          // static_fields_size
	classData = appendUleb(classData, 0)     // instance_fields_size
	classData = appendUleb(classData, 1)     // direct_methods_size
	classData = appendUleb(classData, 1)     // virtual_methods_size
	classData = appendUleb(classData, 0)     // direct: method_idx_diff → 0
	classData = appendUleb(classData, 0x100) // ACC_NATIVE
	classData = appendUleb(classData, 0)     // code_off
	classData = appendUleb(classData, 1)     // virtual: method_idx_diff → 1
	classData = appendUleb(classData, 0x400) // ACC_ABSTRACT
	classData = appendUleb(classData, 0)     // code_off
	offClassData := offStrData + len(strData)

	total := offClassData + len(classData)
	buf := make([]byte, total)
	copy(buf, "dex\n"+version+"\x00")
	binary.LittleEndian.PutUint32(buf[32:36], uint32(total)) // file_size
	binary.LittleEndian.PutUint32(buf[36:40], 0x70)          // header_size
	binary.LittleEndian.PutUint32(buf[40:44], 0x12345678)    // endian_tag little
	binary.LittleEndian.PutUint32(buf[56:60], uint32(len(strs)))
	binary.LittleEndian.PutUint32(buf[60:64], offStrIDs)
	binary.LittleEndian.PutUint32(buf[64:68], 5) // type_ids_size
	binary.LittleEndian.PutUint32(buf[68:72], offTypeIDs)
	binary.LittleEndian.PutUint32(buf[72:76], 1) // proto_ids_size
	binary.LittleEndian.PutUint32(buf[76:80], offProtoIDs)
	// field_ids_size/off tetap 0.
	binary.LittleEndian.PutUint32(buf[88:92], 2) // method_ids_size
	binary.LittleEndian.PutUint32(buf[92:96], offMethIDs)
	binary.LittleEndian.PutUint32(buf[96:100], 1) // class_defs_size
	binary.LittleEndian.PutUint32(buf[100:104], offClassDef)

	for i, o := range strOffs {
		binary.LittleEndian.PutUint32(buf[offStrIDs+4*i:offStrIDs+4*i+4], o)
	}
	for i := 0; i < 5; i++ { // type_ids: descriptor_idx naik (aturan spec)
		binary.LittleEndian.PutUint32(buf[offTypeIDs+4*i:offTypeIDs+4*i+4], uint32(i))
	}
	// proto_ids: shorty_idx=4 ("V"), return_type_idx=4 (type "V"), params_off=0.
	binary.LittleEndian.PutUint32(buf[offProtoIDs:offProtoIDs+4], 4)
	binary.LittleEndian.PutUint32(buf[offProtoIDs+4:offProtoIDs+8], 4)
	binary.LittleEndian.PutUint32(buf[offProtoIDs+8:offProtoIDs+12], 0)
	// method_ids: (class_idx u16, proto_idx u16, name_idx u32).
	binary.LittleEndian.PutUint16(buf[offMethIDs:offMethIDs+2], 0)
	binary.LittleEndian.PutUint16(buf[offMethIDs+2:offMethIDs+4], 0)
	binary.LittleEndian.PutUint32(buf[offMethIDs+4:offMethIDs+8], 7) // "main"
	binary.LittleEndian.PutUint16(buf[offMethIDs+8:offMethIDs+10], 0)
	binary.LittleEndian.PutUint16(buf[offMethIDs+10:offMethIDs+12], 0)
	binary.LittleEndian.PutUint32(buf[offMethIDs+12:offMethIDs+16], 8) // "run"
	// class_def: class_idx, access_flags=public, superclass_idx,
	// interfaces_off, source_file_idx=NO_INDEX, annotations_off,
	// class_data_off, static_values_off.
	binary.LittleEndian.PutUint32(buf[offClassDef:offClassDef+4], 0)
	binary.LittleEndian.PutUint32(buf[offClassDef+4:offClassDef+8], 0x1)
	binary.LittleEndian.PutUint32(buf[offClassDef+8:offClassDef+12], 2) // Ljava/lang/Object;
	binary.LittleEndian.PutUint32(buf[offClassDef+20:offClassDef+24], 0xFFFFFFFF)
	binary.LittleEndian.PutUint32(buf[offClassDef+24:offClassDef+28], uint32(offClassData))
	copy(buf[offStrData:], strData)
	copy(buf[offClassData:], classData)

	// Signature SHA-1 atas data SETELAH field signature (32..end), lalu
	// checksum adler32 atas data setelah field checksum (12..end).
	sig := sha1.Sum(buf[32:])
	copy(buf[12:32], sig[:])
	binary.LittleEndian.PutUint32(buf[8:12], adler32.Checksum(buf[12:]))
	return buf
}

// runDexTool menjalankan dex_analyze dan mengembalikan output + isi
// artifact dex.json.
func runDexTool(t *testing.T, data []byte, name string) (registry.Output, string) {
	t.Helper()
	p := writeSample(t, name, data)
	dir := t.TempDir()
	out, err := DexAnalyze().Run(testCtx(), registry.Input{
		Params: map[string]any{"sample": p}, Workdir: dir,
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("run dex_analyze: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "dex.json"))
	if err != nil {
		t.Fatalf("read dex.json: %v", err)
	}
	return out, string(b)
}

// TestDexAnalyzeSyntheticFixture: counter, permission terurut, nama class,
// string reflection, dan status checksum terbaca dari fixture valid.
func TestDexAnalyzeSyntheticFixture(t *testing.T) {
	out, rep := runDexTool(t, buildDexFixture(t, "035"), "sample.dex")
	wantCounters := map[string]int64{
		"strings_total": 9, "types_total": 5, "methods_total": 2,
		"classes_total": 1, "native_methods": 1, "permissions": 2,
	}
	for k, v := range wantCounters {
		if out.Summary.Counters[k] != v {
			t.Errorf("counter %s = %d, ingin %d", k, out.Summary.Counters[k], v)
		}
	}
	for _, want := range []string{
		`"checksumOK": true`, `"version": "035"`,
		`"com.foo.Bar"`, `"nativeMethods": 1`, `"abstractMethods": 1`,
		`"android.permission.CAMERA"`, `"android.permission.INTERNET"`,
		`"Ldalvik/system/DexClassLoader;"`, `"Ljava/lang/reflect/Method;"`,
	} {
		if !strings.Contains(rep, want) {
			t.Errorf("dex.json tidak memuat %q", want)
		}
	}
	// Permission harus terurut (dedup+sort): CAMERA sebelum INTERNET.
	if strings.Index(rep, "CAMERA") > strings.Index(rep, "INTERNET") {
		t.Error("permission tidak terurut di dex.json")
	}
}

// TestDexAnalyzeDeterministic039: versi 039 diterima dan output byte-per-
// byte identik antar run (aturan determinisme).
func TestDexAnalyzeDeterministic039(t *testing.T) {
	data := buildDexFixture(t, "039")
	var first string
	for i := 0; i < 3; i++ {
		_, rep := runDexTool(t, data, "a.dex")
		if i == 0 {
			first = rep
			continue
		}
		if rep != first {
			t.Fatal("dex.json berubah antar run — output tidak deterministik")
		}
	}
	if !strings.Contains(first, `"version": "039"`) {
		t.Error("versi 039 tidak dikenali")
	}
}

// TestDexAnalyzeRejectsWrongMagic: file dengan magic salah/versi < 035
// ditolak dengan error jelas, seperti pola "bukan ELF/PE yang valid".
func TestDexAnalyzeRejectsWrongMagic(t *testing.T) {
	cases := []struct {
		name string
		data []byte
	}{
		{"garbage.bin", []byte("hello world, ini bukan dex sama sekali")},
		{"old.dex", append([]byte("dex\n031\x00"), make([]byte, 120)...)},
	}
	for _, c := range cases {
		p := writeSample(t, c.name, c.data)
		_, err := DexAnalyze().Run(testCtx(), registry.Input{
			Params: map[string]any{"sample": p}, Workdir: t.TempDir(),
		}, nopEmitter{})
		if err == nil || !strings.Contains(err.Error(), "bukan DEX yang valid") {
			t.Errorf("%s: err = %v, ingin penolakan bukan-DEX", c.name, err)
		}
	}
}

// rowCatcher emitter test lokal — independen dari helper test file lain.
type rowCatcher struct{ rows []registry.Row }

func (rowCatcher) Log(level, msg string)           {}
func (rowCatcher) Counter(key string, delta int64) {}
func (rowCatcher) Progress(done, total int64)      {}
func (c *rowCatcher) Row(r registry.Row)           { c.rows = append(c.rows, r) }

// TestDexAnalyzeChecksumMismatchRow: satu byte dikorupsi → row
// checksum_mismatch dipancarkan dan checksumOK false di artifact.
func TestDexAnalyzeChecksumMismatchRow(t *testing.T) {
	data := buildDexFixture(t, "035")
	data[300] ^= 0xFF // area string data — tidak merusak struktur tabel
	p := writeSample(t, "corrupt.dex", data)
	em := &rowCatcher{}
	if _, err := DexAnalyze().Run(testCtx(), registry.Input{
		Params: map[string]any{"sample": p}, Workdir: t.TempDir(),
	}, em); err != nil {
		t.Fatalf("run: %v", err)
	}
	found := false
	for _, r := range em.rows {
		if r.State == "checksum_mismatch" {
			found = true
		}
	}
	if !found {
		t.Error("row checksum_mismatch tidak dipancarkan")
	}
}

// TestDexUlebAndMutf8: unit test primitif encoding — uleb128 multi-byte dan
// MUTF-8 (NUL ter-encode 0xC0 0x80, 2-byte, 3-byte).
func TestDexUlebAndMutf8(t *testing.T) {
	cases := []struct {
		in   []byte
		want uint32
	}{
		{[]byte{0x00}, 0},
		{[]byte{0x7f}, 127},
		{[]byte{0x80, 0x02}, 256},  // 0x100 (ACC_NATIVE)
		{[]byte{0x80, 0x08}, 1024}, // 0x400 (ACC_ABSTRACT)
		{[]byte{0xff, 0xff, 0x7f}, 2097151},
	}
	for _, c := range cases {
		v, next, ok := dexUleb(c.in, 0)
		if !ok || v != c.want || next != len(c.in) {
			t.Errorf("dexUleb % x = %d (next %d, ok %v), ingin %d", c.in, v, next, ok, c.want)
		}
	}
	if _, _, ok := dexUleb([]byte{0x80, 0x80, 0x80, 0x80, 0x80, 0x80}, 0); ok {
		t.Error("uleb > 5 byte diterima")
	}
	got := mutf8String([]byte{'a', 0xC0, 0x80, 0xC3, 0xA9, 0xE2, 0x82, 0xAC, 'b'})
	if got != "a\x00é€b" {
		t.Errorf("mutf8String = %q, ingin %q", got, "a\x00é€b")
	}
}

// ------------------------------------------------------------------ .NET

// appendLe16/appendLe32 menambahkan integer little-endian ke slice test.
func appendLe16(b []byte, v uint16) []byte {
	return append(b, byte(v), byte(v>>8))
}

func appendLe32(b []byte, v uint32) []byte {
	return append(b, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
}

// buildDotnetMetaFixture merakit metadata root BSJB sintetis: versi
// "v4.0.30319", dua stream (#~ berisi 7 tabel + #Strings). Return
// (root bytes, isi stream #~, valid mask).
func buildDotnetMetaFixture() ([]byte, []byte, uint64) {
	valid := uint64(1<<0 | 1<<1 | 1<<2 | 1<<4 | 1<<6 | 1<<32 | 1<<53)
	var validLE [8]byte
	binary.LittleEndian.PutUint64(validLE[:], valid)

	tables := []byte{0, 0, 0, 0}  // Reserved
	tables = append(tables, 2, 0) // Major/Minor version stream tabel
	tables = append(tables, 0)    // HeapSizes
	tables = append(tables, 0)    // Reserved
	tables = append(tables, validLE[:]...)
	tables = append(tables, make([]byte, 8)...)       // Sorted = 0
	for _, c := range []uint32{1, 2, 3, 5, 7, 1, 2} { // tabel 0,1,2,4,6,0x20,0x35
		tables = appendLe32(tables, c)
	}
	heap := append([]byte{0}, []byte("System\x00Console\x00")...) // index 0 kosong

	ver := "v4.0.30319"
	verBytes := append([]byte(ver), 0)
	verBytes = append(verBytes, make([]byte, (4-len(verBytes)%4)%4)...)

	b := appendLe32(nil, 0x424A5342) // "BSJB"
	b = appendLe16(b, 1)             // MajorVersion
	b = appendLe16(b, 1)             // MinorVersion
	b = appendLe32(b, 0)             // Reserved
	b = appendLe32(b, uint32(len(ver)+1))
	b = append(b, verBytes...)
	b = appendLe16(b, 0) // Flags
	b = appendLe16(b, 2) // Streams

	offTildePos := len(b)
	b = appendLe32(b, 0) // offset #~ — di-patch setelah header selesai
	b = appendLe32(b, uint32(len(tables)))
	b = append(b, "#~"...)
	b = append(b, 0, 0) // nama 3 byte → pad ke 4
	offStringsPos := len(b)
	b = appendLe32(b, 0) // offset #Strings
	b = appendLe32(b, uint32(len(heap)))
	b = append(b, "#Strings"...)
	b = append(b, 0)
	for len(b)%4 != 0 { // nama 9 byte → pad ke 12
		b = append(b, 0)
	}
	binary.LittleEndian.PutUint32(b[offTildePos:], uint32(len(b)))
	b = append(b, tables...)
	binary.LittleEndian.PutUint32(b[offStringsPos:], uint32(len(b)))
	b = append(b, heap...)
	return b, tables, valid
}

// TestDotnetParseMetaDataRootAndTables: seam pure parser — root BSJB,
// stream headers (offset/size), row counts per tabel, dan heap strings.
func TestDotnetParseMetaDataRootAndTables(t *testing.T) {
	rootBytes, tablesBytes, valid := buildDotnetMetaFixture()
	root, err := parseMetaDataRoot(rootBytes)
	if err != nil {
		t.Fatalf("parseMetaDataRoot: %v", err)
	}
	if root.Signature != "BSJB" || root.MajorVersion != 1 || root.MinorVersion != 1 || root.Version != "v4.0.30319" {
		t.Errorf("root salah: %+v", root)
	}
	if len(root.Streams) != 2 {
		t.Fatalf("streams = %d, ingin 2", len(root.Streams))
	}
	if root.Streams[0].Name != "#~" || root.Streams[1].Name != "#Strings" {
		t.Errorf("nama stream salah: %+v", root.Streams)
	}
	tilde := rootBytes[root.Streams[0].Offset : root.Streams[0].Offset+root.Streams[0].Size]
	if !bytes.Equal(tilde, tablesBytes) {
		t.Error("offset/size stream #~ tidak menunjuk isi yang benar")
	}

	rows, err := parseTableRows(tablesBytes, valid)
	if err != nil {
		t.Fatalf("parseTableRows: %v", err)
	}
	wantRows := map[int32]uint32{0x00: 1, 0x01: 2, 0x02: 3, 0x04: 5, 0x06: 7, 0x20: 1, 0x35: 2}
	if len(rows) != len(wantRows) {
		t.Errorf("len(rows) = %d, ingin %d", len(rows), len(wantRows))
	}
	for k, v := range wantRows {
		if rows[k] != v {
			t.Errorf("rows[0x%02x] = %d, ingin %d", k, rows[k], v)
		}
	}

	hstr, total := dotnetHeapStrings(rootBytes[root.Streams[1].Offset:], dotnetMaxHeapStrings)
	if total != 2 || len(hstr) != 2 || hstr[0] != "System" || hstr[1] != "Console" {
		t.Errorf("heap strings = %v (total %d), ingin [System Console] (2)", hstr, total)
	}
}

// TestDotnetParsersRejectCorrupt: metadata terpendek, signature salah,
// stream header terpotong, dan row counts terpotong ditolak dengan error.
func TestDotnetParsersRejectCorrupt(t *testing.T) {
	if _, err := parseMetaDataRoot([]byte{0x42, 0x53, 0x4A, 0x42, 0x01}); err == nil {
		t.Error("metadata root terpendek diterima")
	}
	bad := appendLe32(nil, 0xDEADBEEF)
	bad = append(bad, make([]byte, 32)...)
	if _, err := parseMetaDataRoot(bad); err == nil {
		t.Error("signature bukan BSJB diterima")
	}
	trunc := appendLe32(nil, 0x424A5342)
	trunc = appendLe16(trunc, 1)
	trunc = appendLe16(trunc, 1)
	trunc = appendLe32(trunc, 0)
	trunc = appendLe32(trunc, 4) // Length versi 4
	trunc = append(trunc, 0, 0, 0, 0)
	trunc = appendLe16(trunc, 0) // Flags
	trunc = appendLe16(trunc, 2) // 2 stream, tapi header hanya 1 + nama tanpa konten cukup
	trunc = appendLe32(trunc, 24)
	trunc = appendLe32(trunc, 4)
	trunc = append(trunc, '#', '~', 0, 0)
	if _, err := parseMetaDataRoot(trunc); err == nil {
		t.Error("stream header terpotong diterima")
	}
	_, tablesBytes, _ := buildDotnetMetaFixture()
	if _, err := parseTableRows(tablesBytes[:26], 1); err == nil {
		t.Error("row counts terpotong diterima")
	}
	if _, err := parseTableRows(tablesBytes[:10], 1); err == nil {
		t.Error("stream tabel terpendek diterima")
	}
}

// TestDotnetHeapStringsCapAndOrder: urutan heap dipertahankan, entry
// kosong difilter, cap max bekerja, heap tanpa NUL penutup tetap terbaca.
func TestDotnetHeapStringsCapAndOrder(t *testing.T) {
	heap := []byte{0} // index 0 = string kosong (konvensi heap)
	for i := 0; i < 10; i++ {
		heap = append(heap, []byte(fmt.Sprintf("name%02d", i))...)
		heap = append(heap, 0)
	}
	got, total := dotnetHeapStrings(heap, 5)
	if total != 10 {
		t.Errorf("total = %d, ingin 10", total)
	}
	if len(got) != 5 {
		t.Fatalf("len = %d, ingin 5 (cap)", len(got))
	}
	if got[0] != "name00" || got[4] != "name04" {
		t.Errorf("urutan heap berubah: %v", got)
	}
	got2, total2 := dotnetHeapStrings([]byte{0, 'x', 'y'}, 8)
	if total2 != 1 || len(got2) != 1 || got2[0] != "xy" {
		t.Errorf("heap tanpa terminator: %v total %d", got2, total2)
	}
}

// TestDotnetAnalyzeRejectsNonPE: sampel bukan PE ditolak seperti pola
// pe_analyze ("bukan PE yang valid").
func TestDotnetAnalyzeRejectsNonPE(t *testing.T) {
	p := writeSample(t, "plain.txt", []byte("bukan PE, cuma teks"))
	_, err := DotnetAnalyze().Run(testCtx(), registry.Input{
		Params: map[string]any{"sample": p}, Workdir: t.TempDir(),
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "bukan PE yang valid") {
		t.Errorf("err = %v, ingin penolakan bukan-PE", err)
	}
}

// TestDotnetAnalyzeNonDotnetPE: PE asli hasil `go build` (GOOS=windows)
// tidak punya data directory COM → error "bukan assembly .NET". Sekaligus
// membuktikan tool tidak crash pada PE native yang valid.
func TestDotnetAnalyzeNonDotnetPE(t *testing.T) {
	fixture := buildFixture(t, "windows")
	_, err := DotnetAnalyze().Run(testCtx(), registry.Input{
		Params: map[string]any{"sample": fixture}, Workdir: t.TempDir(),
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "bukan assembly .NET (tidak ada direktori COM)") {
		t.Errorf("err = %v, ingin penolakan bukan-assembly-.NET", err)
	}
}
