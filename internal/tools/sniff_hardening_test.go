package tools

// Suite kedua P0 hardening: sniff/format file + evaluator condition yara_lite.
// Fungsi-fungsi ini murni (tanpa I/O) tapi sebelumnya 0% — dan salah satunya
// PANIC pada input pendek.

import (
	"strings"
	"testing"
)

// TestSniffFormatMagicBytes memetakan magic → format untuk tiap keluarga file
// yang dipakai file_identify.
func TestSniffFormatMagicBytes(t *testing.T) {
	elf := make([]byte, 64)
	copy(elf, []byte{0x7f, 'E', 'L', 'F', 2, 1, 1, 0})

	cases := []struct {
		name   string
		head   []byte
		format string
	}{
		{"ELF", elf, "ELF"},
		{"PE/DOS", []byte("MZ\x90\x00\x03\x00\x00\x00"), "PE/DOS"},
		{"Mach-O 64 BE", []byte{0xfe, 0xed, 0xfa, 0xcf}, "Mach-O"},
		{"Mach-O 64 LE", []byte{0xcf, 0xfa, 0xed, 0xfe}, "Mach-O"},
		{"Mach-O 32 BE", []byte{0xfe, 0xed, 0xfa, 0xce}, "Mach-O"},
		{"Java class", []byte{0xca, 0xfe, 0xba, 0xbe, 0, 0, 0, 0}, "Java class"},
		{"ZIP", []byte("PK\x03\x04rest"), "ZIP"},
		{"PDF", []byte("%PDF-1.7"), "PDF"},
		{"GZIP", []byte{0x1f, 0x8b, 0x08, 0x00}, "GZIP"},
		{"BZIP2", []byte("BZh91AY"), "BZIP2"},
		{"XZ", []byte("\xfd7zXZ\x00"), "XZ"},
		{"RAR", []byte("Rar!\x1a\x07\x00"), "RAR"},
		{"PNG", []byte("\x89PNG\r\n\x1a\n"), "PNG"},
		{"JPEG", []byte{0xff, 0xd8, 0xff, 0xe0}, "JPEG"},
		{"WEBP", []byte("RIFF\x00\x00\x00\x00WEBP"), "WEBP"},
		{"MP4", []byte("\x00\x00\x00\x18ftypisom"), "MP4/MOV (ISO BMFF)"},
		{"OGG", []byte("OggS\x00\x02"), "OGG"},
		{"RIFF", []byte("RIFF\x00\x00\x00\x00AVI "), "RIFF (WAV/AVI)"},
		{"SQLite", []byte("SQLite format 3\x00"), "SQLite"},
		{"XML", []byte("<?xml version=\"1.0\"?>"), "XML"},
		{"script", []byte("#!/usr/bin/env bash\necho hi\n"), "script"},
		{"PostScript", []byte("%PS-Adobe-3.0\n"), "PostScript"},
		{"WebAssembly", []byte("\x00asm\x01\x00\x00\x00"), "WebAssembly"},
		{"DEX", []byte("dex\n035\x00"), "DEX (Android dalvik)"},
	}
	for _, tc := range cases {
		if tc.format == "" {
			continue
		}
		got, details, _, _ := sniffFormat(tc.head, int64(len(tc.head)))
		if got != tc.format {
			t.Errorf("%s: format = %q, ingin %q (details %v)", tc.name, got, tc.format, details)
		}
	}
}

// TestSniffFormatShortInputNeverPanics: guard panjang di setiap case harus
// cocok dengan indeks yang diaksesnya. "%P" (2 byte) dulu meledakkan
// sniffFormat: case PostScript meng-access head[3] di bawah guard len>=2.
func TestSniffFormatShortInputNeverPanics(t *testing.T) {
	tricky := []string{
		"", "%", "%P", "%PS", "%PS-", "MZ", "M", "#", "#!", "PK", "RI",
		"RIFF", "\x1f", "\x1f\x8b", "\x89PNG", "\x89PN", "B", "BZ", "Rar",
		"\xff\xd8", "\xff\xd8\xff", "Ogg", "SQL", "SQLi", "<?", "< ?x",
		"\xfe\xed", "\xfe\xed\xfa", "\xfe\xed\xfa\xce", "dex", "d", "d\n",
		"\xfd7", "\xfd7z", "\x00as",
	}
	for _, s := range tricky {
		head := []byte(s)
		format, details, arch, endian := sniffFormat(head, int64(len(head)))
		if format == "" && len(details) == 0 && arch == "" && endian == "" {
			continue // tidak dikenali — hasil sah
		}
	}
	// Head ELF terpotong setelah magic juga harus aman.
	for n := 1; n < 12; n++ {
		head := append([]byte{0x7f, 'E', 'L', 'F'}, make([]byte, n)...)
		sniffFormat(head, int64(len(head)))
	}
}

func TestSniffFormatELFReportsClassAndEndian(t *testing.T) {
	head := make([]byte, 64)
	copy(head, []byte{0x7f, 'E', 'L', 'F', 2, 1, 1, 0})
	format, details, arch, endian := sniffFormat(head, 64)
	if format != "ELF" {
		t.Fatalf("format = %q", format)
	}
	if !strings.HasPrefix(arch, "64-bit") || endian != "little" {
		t.Errorf("arch = %q, endian = %q, ingin 64-bit/little", arch, endian)
	}
	if len(details) == 0 {
		t.Error("detail ELF kosong")
	}
}

func TestSniffFormatSelfExtractingZIP(t *testing.T) {
	head := make([]byte, 300)
	copy(head, "MZ")
	copy(head[250:], "PK\x05\x06")
	_, details, _, _ := sniffFormat(head, int64(len(head)))
	found := false
	for _, d := range details {
		if d == "berisi data ZIP (self-extracting?)" {
			found = true
		}
	}
	if !found {
		t.Errorf("MZ+eocd tidak ditandai self-extracting: %v", details)
	}
}

func TestParsePEMachine(t *testing.T) {
	// Header terlalu pendek → tidak ada machine.
	if got := parsePEMachine([]byte("MZ")); got != "" {
		t.Errorf("header pendek = %q, ingin kosong", got)
	}
	mk := func(machine uint16) []byte {
		h := make([]byte, 0x100)
		copy(h, "MZ")
		h[0x3c], h[0x3d], h[0x3e], h[0x3f] = 0x80, 0, 0, 0 // e_lfanew
		copy(h[0x80:], "PE\x00\x00")
		h[0x84] = byte(machine)
		h[0x85] = byte(machine >> 8)
		return h
	}
	for machine, want := range map[uint16]string{
		0x014c: "x86", 0x8664: "x86-64", 0x01c0: "ARM", 0xaa64: "ARM64",
		0x01c4: "ARMNT", 0x0200: "IA-64", 0x9999: "machine=0x9999",
	} {
		if got := parsePEMachine(mk(machine)); got != want {
			t.Errorf("machine 0x%04x = %q, ingin %q", machine, got, want)
		}
	}
	// e_lfanew di luar jangkauan → kosong, bukan panic.
	bad := make([]byte, 0x100)
	copy(bad, "MZ")
	bad[0x3c] = 0xff
	if got := parsePEMachine(bad); got != "" {
		t.Errorf("e_lfanout-of-range = %q, ingin kosong", got)
	}
	// Tanda PE tidak cocok → kosong.
	noPE := make([]byte, 0x100)
	copy(noPE, "MZ")
	noPE[0x3c] = 0x80
	copy(noPE[0x80:], "XX\x00\x00")
	if got := parsePEMachine(noPE); got != "" {
		t.Errorf("tanpa tanda PE = %q, ingin kosong", got)
	}
}

func TestIsZipTailAndIndexByteLimit(t *testing.T) {
	if !isZipTail([]byte("....PK\x05\x06....")) {
		t.Error("eocd tidak dikenali")
	}
	if isZipTail([]byte("PK\x03\x04")) {
		t.Error("local header dianggap eocd")
	}
	if isZipTail([]byte("PK")) {
		t.Error("input 2 byte terlalu pendek untuk eocd")
	}
	if got := indexByteLimit([]byte("abc\ndef"), '\n', 128); got != 3 {
		t.Errorf("indexByteLimit = %d, ingin 3", got)
	}
	if got := indexByteLimit([]byte("abcdef"), '\n', 128); got != -1 {
		t.Errorf("tidak ditemukan = %d, ingin -1", got)
	}
	if got := indexByteLimit([]byte("a\nb"), '\n', 1); got != -1 {
		t.Errorf("limit dihormati = %d, ingin -1", got)
	}
}

func TestIsMostlyText(t *testing.T) {
	if isMostlyText(nil) {
		t.Error("input kosong dianggap teks")
	}
	if !isMostlyText([]byte("halo dunia\nini file teks biasa\n")) {
		t.Error("ASCII murni bukan teks")
	}
	if isMostlyText([]byte{0x00, 0x01, 0x02, 0x03, 0x04, 0x05}) {
		t.Error("biner tidak boleh dianggap teks")
	}
}

func TestYaraConditionMet(t *testing.T) {
	strs := map[string]yaraPattern{"a": {}, "b": {}}
	cases := []struct {
		cond string
		hits []string
		want bool
	}{
		{"any of them", []string{"$a match"}, true},
		{"any of them", nil, false},
		{"all of them", []string{"$a x", "$b y"}, true},
		{"all of them", []string{"$a x"}, false},
		{"2 of them", []string{"$a x", "$b y"}, true},
		{"2 of them", []string{"$a x"}, false},
		{"3 of them", []string{"$a x", "$b y"}, false},
		{"$a and $b", []string{"$a x", "$b y"}, true},
		{"$a and $z", []string{"$a x", "$b y"}, false},
		{"$a or $z", []string{"$a x"}, true},
		{"$a or $z", []string{"$b x"}, false},
		{"$a", []string{"$a x"}, true},
		{"$a", []string{"$b x"}, false},
		{"unknown condition", []string{"$a x"}, false},
	}
	for _, tc := range cases {
		if got := yaraConditionMet(tc.cond, strs, tc.hits); got != tc.want {
			t.Errorf("yaraConditionMet(%q, %v) = %v, ingin %v", tc.cond, tc.hits, got, tc.want)
		}
	}
}

func TestRuleNamesRespectsLimit(t *testing.T) {
	ms := []yaraMatch{{Rule: "r1"}, {Rule: "r2"}, {Rule: "r3"}}
	if got := ruleNames(ms, 2); len(got) != 2 || got[0] != "r1" {
		t.Errorf("ruleNames = %v", got)
	}
	if got := ruleNames(nil, 5); len(got) != 0 {
		t.Errorf("ruleNames(nil) = %v", got)
	}
}
