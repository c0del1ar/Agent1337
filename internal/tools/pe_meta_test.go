package tools

// Test parser PE lanjutan (export/version/debug). Fixture dibangun
// sintetis: satu fake reader untuk unit test parser, dan satu file PE
// utuh untuk menguji wiring data directory → artifact.

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"agent1337/internal/registry"
)

// ---------------------------------------------------------------- fake reader

// fakeImage menyajikan satu region RVA (base) plus file offset mentah.
type fakeImage struct {
	base uint32
	data []byte
	raw  map[int64][]byte
}

func (f *fakeImage) readRVA(rva, n uint32) ([]byte, bool) {
	if rva < f.base {
		return nil, false
	}
	d := rva - f.base
	if d >= uint32(len(f.data)) || n == 0 {
		return nil, false
	}
	end := d + n
	if end > uint32(len(f.data)) {
		end = uint32(len(f.data))
	}
	return f.data[d:end], true
}

func (f *fakeImage) readAt(off int64, n uint32) ([]byte, bool) {
	b, ok := f.raw[off]
	if !ok {
		return nil, false
	}
	if n < uint32(len(b)) {
		b = b[:n]
	}
	return b, true
}

func (f *fakeImage) cstringRVA(rva uint32, max int) string {
	b, ok := f.readRVA(rva, uint32(max))
	if !ok {
		return ""
	}
	return cstringBytes(b)
}

// put menulis bytes di offset RVA relatif base.
func (f *fakeImage) put(rva uint32, b []byte) {
	d := int(rva - f.base)
	copy(f.data[d:], b)
}

func (f *fakeImage) putU32(rva, v uint32) {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], v)
	f.put(rva, b[:])
}

func (f *fakeImage) putU16(rva uint32, v uint16) {
	var b [2]byte
	binary.LittleEndian.PutUint16(b[:], v)
	f.put(rva, b[:])
}

// ---------------------------------------------------------------- export

func buildExportImage() *fakeImage {
	f := &fakeImage{base: 0x1000, data: make([]byte, 0x800), raw: map[int64][]byte{}}
	// IMAGE_EXPORT_DIRECTORY @0x1000, Size 0x80.
	f.putU32(0x1000+12, 0x1500) // Name RVA
	f.putU32(0x1000+16, 1)      // Base
	f.putU32(0x1000+20, 3)      // NumberOfFunctions
	f.putU32(0x1000+24, 2)      // NumberOfNames
	f.putU32(0x1000+28, 0x1400) // AddressOfFunctions
	f.putU32(0x1000+32, 0x1420) // AddressOfNames
	f.putU32(0x1000+36, 0x1440) // AddressOfNameOrdinals

	f.putU32(0x1400, 0x1600) // index 0 → Alpha
	f.putU32(0x1404, 0x1050) // index 1 → forwarder (dalam export dir)
	f.putU32(0x1408, 0x1620) // index 2 → ordinal-only
	f.putU32(0x1420, 0x1510)
	f.putU32(0x1424, 0x1520)
	f.putU16(0x1440, 0)
	f.putU16(0x1442, 1)
	f.put(0x1500, []byte("synthetic.dll\x00"))
	f.put(0x1510, []byte("Alpha\x00"))
	f.put(0x1520, []byte("Forwarded\x00"))
	f.put(0x1050, []byte("other.dll.Func\x00"))
	return f
}

func TestParseExportDirectory(t *testing.T) {
	f := buildExportImage()
	exp := parseExportDirectory(f, pe.DataDirectory{VirtualAddress: 0x1000, Size: 0x80})
	if exp == nil {
		t.Fatal("export directory tidak terbaca")
	}
	if exp.DLLName != "synthetic.dll" || exp.Base != 1 || exp.Count != 3 {
		t.Errorf("header = %+v", exp)
	}
	if got := strings.Join(exp.Names, ","); got != "Alpha,#3" {
		t.Errorf("names = %q", got)
	}
	if got := strings.Join(exp.Forwarders, ","); got != "Forwarded -> other.dll.Func" {
		t.Errorf("forwarders = %q", got)
	}
	if exp.Capped {
		t.Error("capped tanpa alasan")
	}
}

func TestParseExportDirectoryHostileCounts(t *testing.T) {
	f := buildExportImage()
	f.putU32(0x1000+20, 0xffffffff) // NumberOfFunctions
	f.putU32(0x1000+24, 0xffffffff) // NumberOfNames
	exp := parseExportDirectory(f, pe.DataDirectory{VirtualAddress: 0x1000, Size: 0x80})
	if exp == nil {
		t.Fatal("harus mengembalikan data parsial, bukan nil")
	}
	// Tidak boleh alokasi besar / panic; nama yang terbaca tetap valid.
	if len(exp.Names)+len(exp.Forwarders) > PEMaxExports {
		t.Errorf("entri melebihi cap: %d", len(exp.Names)+len(exp.Forwarders))
	}
}

func TestParseExportDirectoryMissing(t *testing.T) {
	f := &fakeImage{base: 0x1000, data: make([]byte, 16)}
	if exp := parseExportDirectory(f, pe.DataDirectory{}); exp != nil {
		t.Errorf("direktori kosong menghasilkan %+v", exp)
	}
	if exp := parseExportDirectory(f, pe.DataDirectory{VirtualAddress: 0x9000, Size: 0x40}); exp != nil {
		t.Errorf("RVA di luar image menghasilkan %+v", exp)
	}
}

// ---------------------------------------------------------------- version

// vsNode merakit satu node VS_VERSIONINFO.
func vsNode(key string, valueLen int, typ uint16, value []byte, children ...[]byte) []byte {
	keyBytes := utf16.Encode([]rune(key))
	keyRaw := make([]byte, 0, 2*(len(keyBytes)+1))
	for _, u := range keyBytes {
		var b [2]byte
		binary.LittleEndian.PutUint16(b[:], u)
		keyRaw = append(keyRaw, b[:]...)
	}
	keyRaw = append(keyRaw, 0, 0) // NUL

	body := make([]byte, 6)
	body = append(body, keyRaw...)
	for len(body)%4 != 0 {
		body = append(body, 0)
	}
	body = append(body, value...)
	for len(body)%4 != 0 {
		body = append(body, 0)
	}
	for _, c := range children {
		body = append(body, c...)
	}
	binary.LittleEndian.PutUint16(body[0:2], uint16(len(body)))
	binary.LittleEndian.PutUint16(body[2:4], uint16(valueLen))
	binary.LittleEndian.PutUint16(body[4:6], typ)
	return body
}

func vsString(key, val string) []byte {
	units := utf16.Encode([]rune(val + "\x00"))
	raw := make([]byte, 0, 2*len(units))
	for _, u := range units {
		var b [2]byte
		binary.LittleEndian.PutUint16(b[:], u)
		raw = append(raw, b[:]...)
	}
	return vsNode(key, len(units), 1, raw)
}

func fixedFileInfo() []byte {
	b := make([]byte, 52)
	le := binary.LittleEndian
	le.PutUint32(b[0:4], 0xFEEF04BD)
	le.PutUint32(b[8:12], 0x00010002)  // file 1.2
	le.PutUint32(b[12:16], 0x00030004) // file .3.4
	le.PutUint32(b[16:20], 0x00050006) // product 5.6
	le.PutUint32(b[20:24], 0x00070008) // product .7.8
	return b
}

func buildVersionBlob(withStrings bool) []byte {
	var children [][]byte
	if withStrings {
		table := vsNode("040904B0", 0, 1, nil,
			vsString("CompanyName", "Synthetic Corp"),
			vsString("ProductName", "Agent Fixture"),
			vsString("FileVersion", "1.2.3.4"),
			vsString("OriginalFilename", "fixture.exe"),
		)
		children = append(children, vsNode("StringFileInfo", 0, 1, nil, table))
	}
	return vsNode("VS_VERSION_INFO", 52, 0, fixedFileInfo(), children...)
}

func TestParseVersionInfoStrings(t *testing.T) {
	v := parseVersionInfo(buildVersionBlob(true))
	if v == nil {
		t.Fatal("version info tidak terbaca")
	}
	if v.CompanyName != "Synthetic Corp" || v.ProductName != "Agent Fixture" {
		t.Errorf("strings = %+v", v)
	}
	if v.FileVersion != "1.2.3.4" || v.OriginalFilename != "fixture.exe" {
		t.Errorf("file fields = %+v", v)
	}
	// String eksplisit menang atas VS_FIXEDFILEINFO.
	if v.ProductVersion != "5.6.7.8" {
		t.Errorf("product version = %q", v.ProductVersion)
	}
}

func TestParseVersionInfoFixedFileInfoFallback(t *testing.T) {
	v := parseVersionInfo(buildVersionBlob(false))
	if v == nil {
		t.Fatal("fixed file info tidak terbaca")
	}
	if v.FileVersion != "1.2.3.4" || v.ProductVersion != "5.6.7.8" {
		t.Errorf("versi fallback = %+v", v)
	}
}

func TestParseVersionInfoMalformed(t *testing.T) {
	blob := buildVersionBlob(true)
	for _, b := range [][]byte{
		nil,
		{1, 0, 0, 0, 0, 0},
		blob[:len(blob)/2], // terpotong di tengah child
		blob[:8],           // header saja
		append(blob, 0xff), // ekor rusak
	} {
		_ = parseVersionInfo(b) // tidak boleh panic
	}
	// Node dengan wLength 0 harus berhenti, bukan loop.
	if v := parseVersionInfo([]byte{0, 0, 0, 0, 0, 0}); v != nil {
		t.Errorf("node kosong menghasilkan %+v", v)
	}
}

// ---------------------------------------------------------------- debug

func codeViewRSDS(pdb string, age uint32) []byte {
	b := []byte("RSDS")
	guid := []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08,
		0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10}
	b = append(b, guid...)
	var a [4]byte
	binary.LittleEndian.PutUint32(a[:], age)
	b = append(b, a[:]...)
	return append(b, []byte(pdb+"\x00")...)
}

func buildDebugImage(cv []byte) *fakeImage {
	f := &fakeImage{base: 0x1000, data: make([]byte, 0x800), raw: map[int64][]byte{}}
	// IMAGE_DEBUG_DIRECTORY @0x1080: type CodeView, data @RVA 0x1700.
	f.putU32(0x1080+12, 2)
	f.putU32(0x1080+16, uint32(len(cv)))
	f.putU32(0x1080+20, 0x1700)
	f.putU32(0x1080+24, 0x900) // file offset = 0x200 + (0x1700-0x1000)
	f.raw[0x900] = cv
	return f
}

func TestParseDebugDirectoryRSDS(t *testing.T) {
	f := buildDebugImage(codeViewRSDS(`C:\build\fixture.pdb`, 7))
	entries := parseDebugDirectory(f, pe.DataDirectory{VirtualAddress: 0x1080, Size: 28})
	if len(entries) != 1 {
		t.Fatalf("entries = %+v", entries)
	}
	e := entries[0]
	if e.Type != "codeview" || e.PDB != `C:\build\fixture.pdb` || e.Age != 7 {
		t.Errorf("entry = %+v", e)
	}
	if e.GUID != "{04030201-0605-0807-090A-0B0C0D0E0F10}" {
		t.Errorf("GUID = %q", e.GUID)
	}
}

func TestParseDebugDirectoryNB10(t *testing.T) {
	cv := []byte("NB10")
	cv = append(cv, 0, 0, 0, 0) // offset
	cv = append(cv, 0, 0, 0, 0) // timestamp
	var age [4]byte
	binary.LittleEndian.PutUint32(age[:], 3)
	cv = append(cv, age[:]...)
	cv = append(cv, []byte("legacy.pdb\x00")...)

	entries := parseDebugDirectory(buildDebugImage(cv), pe.DataDirectory{VirtualAddress: 0x1080, Size: 28})
	if len(entries) != 1 || entries[0].PDB != "legacy.pdb" || entries[0].Age != 3 {
		t.Errorf("entries = %+v", entries)
	}
}

func TestParseDebugDirectoryHostileSize(t *testing.T) {
	f := buildDebugImage(codeViewRSDS("x.pdb", 1))
	f.putU32(0x1080+16, 0xffffffff) // SizeOfData
	f.putU32(0x1080+12, 2)
	entries := parseDebugDirectory(f, pe.DataDirectory{VirtualAddress: 0x1080, Size: 28})
	if len(entries) != 1 {
		t.Fatalf("entries = %+v", entries)
	}
	// Pointer tetap valid; data dipotong, parser tidak boleh panic.
	if !strings.Contains(entries[0].PDB, "x.pdb") {
		t.Errorf("PDB = %q", entries[0].PDB)
	}
}

// ---------------------------------------------------------------- PE utuh

// buildSyntheticPE merakit PE32+ minimal dengan satu section berisi
// export directory, debug directory, resource tree (RT_VERSION), dan
// string/array pendukung.
func buildSyntheticPE(t *testing.T) []byte {
	t.Helper()
	const (
		peOff      = 0x40
		optOff     = peOff + 4 + 20
		optSize    = 240
		secOff     = optOff + optSize
		rawOff     = 0x200
		sectionRVA = 0x1000
		sectionSz  = 0x800
	)
	buf := make([]byte, rawOff+sectionSz)
	le := binary.LittleEndian

	copy(buf[0:], "MZ")
	le.PutUint32(buf[0x3c:], peOff)
	coOff := peOff + 4 // COFF header tepat setelah signature 4 byte
	copy(buf[peOff:], "PE\x00\x00")
	le.PutUint16(buf[coOff:], 0x8664) // machine
	le.PutUint16(buf[coOff+2:], 1)    // sections
	le.PutUint16(buf[coOff+16:], optSize)
	le.PutUint16(buf[coOff+18:], 0x0022) // executable + large address aware

	oh := buf[optOff:]
	le.PutUint16(oh[0:], 0x20b)
	le.PutUint32(oh[16:], 0x1000)      // entry point
	le.PutUint64(oh[24:], 0x140000000) // image base
	le.PutUint32(oh[32:], 0x1000)      // section alignment
	le.PutUint32(oh[36:], 0x200)       // file alignment
	le.PutUint32(oh[56:], 0x2000)      // size of image
	le.PutUint32(oh[60:], rawOff)      // size of headers
	le.PutUint32(oh[108:], 16)         // number of rva and sizes
	dirs := oh[112:]
	setDir := func(i int, rva, size uint32) {
		le.PutUint32(dirs[i*8:], rva)
		le.PutUint32(dirs[i*8+4:], size)
	}
	setDir(0, 0x1000, 0x80) // export
	setDir(2, 0x1100, 0x80) // resource
	setDir(6, 0x1080, 28)   // debug

	sec := buf[secOff:]
	copy(sec[0:8], ".rdata")
	le.PutUint32(sec[8:], sectionSz)   // virtual size
	le.PutUint32(sec[12:], sectionRVA) // virtual address
	le.PutUint32(sec[16:], sectionSz)  // raw size
	le.PutUint32(sec[20:], rawOff)     // raw pointer
	le.PutUint32(sec[36:], 0x40000040) // initialized, readable

	img := &fakeImage{base: sectionRVA, data: buf[rawOff : rawOff+sectionSz], raw: map[int64][]byte{}}
	// Export directory (sama seperti buildExportImage).
	src := buildExportImage()
	copy(img.data, src.data)
	img.putU32(0x1000+12, 0x1500)
	// Debug directory @0x1080.
	cv := codeViewRSDS(`C:\build\fixture.pdb`, 7)
	img.putU32(0x1080+12, 2)
	img.putU32(0x1080+16, uint32(len(cv)))
	img.putU32(0x1080+20, 0x1700)
	img.putU32(0x1080+24, uint32(rawOff+0x700))
	// Resource tree @0x1100.
	img.putU16(0x1100+12, 0) // named
	img.putU16(0x1100+14, 1) // ids
	img.putU32(0x1110, 16)   // type RT_VERSION
	img.putU32(0x1114, 0x80000018)
	img.putU16(0x1118+12, 0)
	img.putU16(0x1118+14, 1)
	img.putU32(0x1128, 1) // name id
	img.putU32(0x112c, 0x80000030)
	img.putU16(0x1130+12, 0)
	img.putU16(0x1130+14, 1)
	img.putU32(0x1140, 0x409) // language
	img.putU32(0x1144, 0x48)
	img.putU32(0x1148, 0x1200) // data RVA
	img.putU32(0x114c, uint32(len(buildVersionBlob(true))))
	// Blob version @0x1200, CodeView @0x1700.
	img.put(0x1200, buildVersionBlob(true))
	img.put(0x1700, cv)
	img.raw[int64(rawOff+0x700)] = cv
	return buf
}

func TestPEAnalyzeSyntheticPE(t *testing.T) {
	p := writeSample(t, "fixture.exe", buildSyntheticPE(t))
	dir := t.TempDir()
	em := &collectEmitter{}
	out, err := PEAnalyze().Run(testCtx(), registry.Input{
		Params: map[string]any{"sample": p}, Workdir: dir,
	}, em)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "pe.json"))
	if err != nil {
		t.Fatalf("baca pe.json: %v", err)
	}
	var rep peReport
	if err := json.Unmarshal(b, &rep); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if rep.Exports == nil || rep.Exports.DLLName != "synthetic.dll" {
		t.Errorf("exports = %+v", rep.Exports)
	}
	if rep.VersionInfo == nil || rep.VersionInfo.CompanyName != "Synthetic Corp" {
		t.Errorf("version = %+v", rep.VersionInfo)
	}
	if len(rep.Debug) != 1 || rep.Debug[0].PDB != `C:\build\fixture.pdb` {
		t.Errorf("debug = %+v", rep.Debug)
	}
	if out.Summary.Counters["exports"] != 3 {
		t.Errorf("counter exports = %v", out.Summary.Counters)
	}
	states := map[string]int{}
	for _, r := range em.rows {
		states[r.State]++
	}
	for _, want := range []string{"exports", "export_forwarder", "version_info", "pdb"} {
		if states[want] == 0 {
			t.Errorf("row %s tidak ada: %v", want, em.rows)
		}
	}
}

// TestPEAnalyzeGoBinaryNoMetadata memastikan wiring tidak mengarang data
// pada PE tanpa export/version/debug directory.
func TestPEAnalyzeGoBinaryNoMetadata(t *testing.T) {
	fixture := buildFixtureArch(t, "windows", "amd64")
	dir := t.TempDir()
	if _, err := PEAnalyze().Run(testCtx(), registry.Input{
		Params: map[string]any{"sample": fixture}, Workdir: dir,
	}, nopEmitter{}); err != nil {
		t.Fatalf("run: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "pe.json"))
	if err != nil {
		t.Fatalf("baca pe.json: %v", err)
	}
	var rep peReport
	if err := json.Unmarshal(b, &rep); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if rep.Exports != nil {
		t.Errorf("PE Go tidak punya export: %+v", rep.Exports)
	}
	if rep.VersionInfo != nil {
		t.Errorf("PE Go tanpa resource version: %+v", rep.VersionInfo)
	}
	if !bytes.Contains(b, []byte(`"imports"`)) {
		t.Error("import PE Go hilang")
	}
}
