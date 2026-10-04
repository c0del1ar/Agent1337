package tools

// dex_analyze — analisis statis file DEX (Dalvik Executable) (PLAN/10 §2.2:
// "Manifest, permissions, classes/methods, native libs" — bagian DEX;
// apk_extract adalah tool terpisah di masa depan, bukan bagian scope ini).
//
// READ-ONLY: parser DEX minimal ditulis tangan mengikuti spec format Android
// (source.android.com/docs/core/runtime/dex-format). Tidak ada eksekusi,
// tidak ada load. Semua multi-byte read LITTLE-ENDIAN (DEX little-endian),
// panjang ter-encode uleb128, string MUTF-8 diakhiri byte NUL.
//
// Yang dilaporkan: header (checksum adler32 diverifikasi — mismatch jadi
// row, signature SHA-1, file_size, endian_tag), jumlah id table, permission
// (android.permission.*, dedup+sort), string menarik (reflection, crypto,
// HTTP, libcore, native lib ".so"), daftar class (dari class_defs), dan
// jumlah method native/abstract (walk class_data_item).

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/adler32"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"agent1337/internal/registry"
)

// Cap DEX — nilai tetap (aturan determinisme: cap fix dengan counter
// overflow, bukan iterasi map dengan kuota bersama).
const (
	// dexMaxStringList cap per kategori string menarik di JSON.
	dexMaxStringList = 50
	// dexMaxPermissions cap daftar permission di artifact JSON.
	dexMaxPermissions = 200
	// dexMaxPermRows cap baris permission yang dipancarkan.
	dexMaxPermRows = 50
	// dexMaxClasses cap daftar nama class di artifact.
	dexMaxClasses = 64
	// dexMaxClassData batas class_def yang class_data-nya di-walk.
	dexMaxClassData = 512
	// dexMaxStrData batas baca satu string_data_item (anti loop panjang).
	dexMaxStrData = 4096
	// dexMaxStringsDecoded hard cap decode heap string — string_ids_size
	// korup bisa bernilai miliaran; decode hanya sebagian + note.
	dexMaxStringsDecoded = 1_000_000
)

// Flag akses method (spec DEX: class_data_item → encoded_method).
const (
	dexAccNative   = 0x0100
	dexAccAbstract = 0x0400
)

// DexAnalyze membuat tool `dex_analyze`.
func DexAnalyze() *registry.Tool {
	return &registry.Tool{
		Name:        "dex_analyze",
		Version:     "1.0.0",
		Category:    "binary",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Statically analyze a Dalvik Executable (DEX) sample: header (adler32 checksum verified, SHA-1 signature), table counts, permissions (android.permission.*), interesting strings (reflection, crypto, HTTP, native libraries), class list, and native/abstract method counts. Read-only; the sample is never executed. Pass it as \"att:<attachment_id>\".",
		Params: []registry.Param{
			{Name: "sample", Type: registry.ParamFile, Required: true,
				Description: "Sample file reference, \"att:<attachment_id>\""},
		},
		Run: runDexAnalyze,
	}
}

// dexReport isi artifact dex.json.
type dexReport struct {
	Filename        string    `json:"filename"`
	Version         string    `json:"version"` // "035", "038", "039", ...
	Checksum        uint32    `json:"checksum"`
	ChecksumOK      bool      `json:"checksumOK"`
	Sha1Signature   string    `json:"sha1Signature"`
	FileSize        uint32    `json:"fileSize"`
	ActualSize      int64     `json:"actualSize"`
	HeaderSize      uint32    `json:"headerSize"`
	EndianTag       string    `json:"endianTag"`
	Counts          dexCounts `json:"counts"`
	Permissions     []string  `json:"permissions,omitempty"`
	Reflection      []string  `json:"reflectionStrings,omitempty"`
	Crypto          []string  `json:"cryptoStrings,omitempty"`
	HTTP            []string  `json:"httpStrings,omitempty"`
	Libcore         []string  `json:"libcoreStrings,omitempty"`
	NativeLibs      []string  `json:"nativeLibs,omitempty"`
	Classes         []string  `json:"classes,omitempty"`
	NativeMethods   int       `json:"nativeMethods"`
	AbstractMethods int       `json:"abstractMethods"`
	Notes           []string  `json:"notes,omitempty"`
}

// dexCounts nilai header_item (jumlah entri per id table).
type dexCounts struct {
	Strings uint32 `json:"strings"`
	Types   uint32 `json:"types"`
	Protos  uint32 `json:"protos"`
	Fields  uint32 `json:"fields"`
	Methods uint32 `json:"methods"`
	Classes uint32 `json:"classes"`
}

func runDexAnalyze(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	path, _ := in.Params["sample"].(string)
	if path == "" {
		return registry.Output{}, fmt.Errorf("sample kosong — isi param sample dengan att:<id>")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return registry.Output{}, fmt.Errorf("baca sampel: %w", err)
	}
	name := filepath.Base(path)
	ev.Log("info", "DEX static analysis: "+name)

	rep, err := parseDex(name, data)
	if err != nil {
		return registry.Output{}, err
	}

	if b, err := json.MarshalIndent(rep, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "dex.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	ev.Counter("strings_total", int64(rep.Counts.Strings))
	ev.Counter("types_total", int64(rep.Counts.Types))
	ev.Counter("methods_total", int64(rep.Counts.Methods))
	ev.Counter("classes_total", int64(rep.Counts.Classes))
	ev.Counter("native_methods", int64(rep.NativeMethods))
	ev.Counter("permissions", int64(len(rep.Permissions)))

	ev.Row(registry.Row{Target: name, State: "dex_summary",
		Detail: fmt.Sprintf("DEX %s: %d class, %d method (%d native, %d abstract), %d permission",
			rep.Version, rep.Counts.Classes, rep.Counts.Methods, rep.NativeMethods, rep.AbstractMethods, len(rep.Permissions))})
	for i, p := range rep.Permissions {
		if i >= dexMaxPermRows {
			break
		}
		ev.Row(registry.Row{Target: name, State: "permission", Detail: p})
	}
	if !rep.ChecksumOK {
		ev.Row(registry.Row{Target: name, State: "checksum_mismatch",
			Detail: fmt.Sprintf("adler32 header=0x%08x tidak cocok dengan isi file — sampel rusak/modifikasi", rep.Checksum)})
	}

	notes := append([]string{"read-only: sampel tidak dieksekusi"}, rep.Notes...)
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "dex_analyze", Status: "ok",
			Counters: map[string]int64{
				"strings_total":  int64(rep.Counts.Strings),
				"types_total":    int64(rep.Counts.Types),
				"methods_total":  int64(rep.Counts.Methods),
				"classes_total":  int64(rep.Counts.Classes),
				"native_methods": int64(rep.NativeMethods),
				"permissions":    int64(len(rep.Permissions)),
			},
			Samples: []string{fmt.Sprintf("%s: DEX %s, %d class, %d method (%d native), %d permission",
				name, rep.Version, rep.Counts.Classes, rep.Counts.Methods, rep.NativeMethods, len(rep.Permissions))},
			Notes: notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "dex.json", Kind: "json"}},
	}, nil
}

// dexBucket daftar string dengan cap tetap + penanda overflow. Urutan isi
// mengikuti urutan heap string DEX (yang sudah terurut per spec).
type dexBucket struct {
	list []string
	full bool
}

func (b *dexBucket) add(s string) {
	if len(b.list) >= dexMaxStringList {
		b.full = true
		return
	}
	b.list = append(b.list, s)
}

// parseDex mem-parse satu file DEX dari byte mentah. Error hanya untuk
// file yang bukan DEX; kerusakan struktural lain dilaporkan lewat Notes
// agar hasil sebagian tetap berguna.
func parseDex(name string, data []byte) (dexReport, error) {
	rep := dexReport{Filename: name, ActualSize: int64(len(data))}
	if len(data) < 112 {
		return rep, fmt.Errorf("bukan DEX yang valid: terlalu pendek (%d byte, header 112)", len(data))
	}
	if string(data[0:4]) != "dex\n" || data[7] != 0x00 {
		return rep, fmt.Errorf("bukan DEX yang valid: magic %q", string(data[0:8]))
	}
	// Magic terima 035+: 3 char versi numerik >= 035 ("035", "038", "039", ...).
	ver := string(data[4:7])
	verNum, verr := strconv.Atoi(ver)
	if verr != nil || verNum < 35 {
		return rep, fmt.Errorf("bukan DEX yang valid: versi magic %q tidak didukung (butuh 035+)", ver)
	}
	rep.Version = ver

	rep.Checksum = le32(data[8:12])
	rep.Sha1Signature = hex.EncodeToString(data[12:32])
	rep.FileSize = le32(data[32:36])
	rep.HeaderSize = le32(data[36:40])
	switch tag := le32(data[40:44]); tag {
	case 0x12345678:
		rep.EndianTag = "little"
	case 0x78563412:
		// Big-endian DEX legal per spec tapi nyaris tidak ada; parser ini
		// tetap membaca little-endian — laporkan jujur.
		rep.EndianTag = "big"
		rep.Notes = append(rep.Notes, "endian_tag big-endian: parser membaca little-endian, hasil bisa tidak akurat")
	default:
		rep.EndianTag = fmt.Sprintf("0x%08x", tag)
		rep.Notes = append(rep.Notes, "endian_tag tidak standar: "+rep.EndianTag)
	}
	if rep.HeaderSize != 0x70 {
		rep.Notes = append(rep.Notes, fmt.Sprintf("header_size 0x%x tidak standar (0x70)", rep.HeaderSize))
	}

	// Checksum adler32 atas seluruh file SETELAH field checksum (offset 12
	// .. file_size). file_size > ukuran aktual → pakai seluruh data + note.
	end := len(data)
	if rep.FileSize >= 12 && int64(rep.FileSize) <= int64(len(data)) {
		end = int(rep.FileSize)
	} else {
		rep.Notes = append(rep.Notes, fmt.Sprintf("file_size header (%d) tidak cocok dengan ukuran file (%d)", rep.FileSize, len(data)))
	}
	rep.ChecksumOK = adler32.Checksum(data[12:end]) == rep.Checksum

	rep.Counts.Strings = le32(data[56:60])
	strIDsOff := le32(data[60:64])
	rep.Counts.Types = le32(data[64:68])
	typeIDsOff := le32(data[68:72])
	rep.Counts.Protos = le32(data[72:76])
	rep.Counts.Fields = le32(data[80:84])
	rep.Counts.Methods = le32(data[88:92])
	rep.Counts.Classes = le32(data[96:100])
	classDefsOff := le32(data[100:104])

	// ---- String heap: kategori berdasar prefix (heap DEX terurut per spec,
	// jadi urutan hasil deterministik). Permission dedup + sort (daftar
	// permission adalah set).
	decoded := rep.Counts.Strings
	if decoded > dexMaxStringsDecoded {
		rep.Notes = append(rep.Notes, fmt.Sprintf("string_ids_size %d terlalu besar (header korup?) — hanya %d string pertama di-decode", rep.Counts.Strings, dexMaxStringsDecoded))
		decoded = dexMaxStringsDecoded
	}
	strs := dexStrings(data, decoded, strIDsOff)
	var (
		refl, cry, ht, lib, so dexBucket
		permSeen               = map[string]bool{}
		permTotal              = 0
		permOverflow           = false
	)
	for _, s := range strs {
		switch {
		case strings.HasPrefix(s, "android.permission."):
			if !permSeen[s] {
				permSeen[s] = true
				permTotal++
				if len(rep.Permissions) < dexMaxPermissions {
					rep.Permissions = append(rep.Permissions, s)
				} else {
					permOverflow = true
				}
			}
		case strings.HasPrefix(s, "Ldalvik/system") || strings.HasPrefix(s, "Ljava/lang/reflect"):
			refl.add(s)
		case strings.HasPrefix(s, "Ljavax/crypto"):
			cry.add(s)
		case strings.HasPrefix(s, "Lorg/apache/http"):
			ht.add(s)
		case strings.HasPrefix(s, "Llibcore"):
			lib.add(s)
		case strings.Contains(s, ".so"):
			so.add(s)
		}
	}
	sort.Strings(rep.Permissions)
	rep.Reflection = refl.list
	rep.Crypto = cry.list
	rep.HTTP = ht.list
	rep.Libcore = lib.list
	rep.NativeLibs = so.list
	for _, t := range []struct {
		name  string
		table *dexBucket
	}{
		{"reflection", &refl}, {"crypto", &cry}, {"http", &ht},
		{"libcore", &lib}, {"native_libs", &so},
	} {
		if t.table.full {
			rep.Notes = append(rep.Notes, fmt.Sprintf("string kategori %s dipotong pada %d entri", t.name, dexMaxStringList))
		}
	}
	if permOverflow {
		rep.Notes = append(rep.Notes, fmt.Sprintf("daftar permission dipotong pada %d entri (total %d unik)", dexMaxPermissions, permTotal))
	}

	// ---- class_defs: nama class (cap) + walk class_data untuk hitung
	// method native/abstract.
	nWalk := int(rep.Counts.Classes)
	if rep.Counts.Classes > dexMaxClassData {
		rep.Notes = append(rep.Notes, fmt.Sprintf("class_data di-walk hanya untuk %d class pertama (%d dilewati)", dexMaxClassData, int(rep.Counts.Classes)-dexMaxClassData))
		nWalk = dexMaxClassData
	}
	classBroken := 0
	for i := 0; i < nWalk; i++ {
		p := int(classDefsOff) + i*32
		if p < 0 || p+32 > len(data) {
			rep.Notes = append(rep.Notes, "class_defs table terpotong — sisa class dilewati")
			break
		}
		classIdx := le32(data[p : p+4])
		classDataOff := le32(data[p+24 : p+28])
		if len(rep.Classes) < dexMaxClasses {
			if nm := dexTypeName(data, strs, typeIDsOff, classIdx); nm != "" {
				rep.Classes = append(rep.Classes, nm)
			}
		}
		if classDataOff != 0 {
			native, abstract, ok := dexClassData(data, int(classDataOff))
			rep.NativeMethods += native
			rep.AbstractMethods += abstract
			if !ok {
				classBroken++
			}
		}
	}
	if rep.Counts.Classes > dexMaxClasses {
		rep.Notes = append(rep.Notes, fmt.Sprintf("daftar class dipotong pada %d entri", dexMaxClasses))
	}
	if classBroken > 0 {
		rep.Notes = append(rep.Notes, fmt.Sprintf("class_data tidak dapat di-parse untuk %d class", classBroken))
	}
	return rep, nil
}

// dexStrings men-decode string_ids → string_data_item: tiap entry adalah
// offset 4-byte (LE) ke uleb128 utf16_size + data MUTF-8 berterminasi NUL.
// Panjang byte TIDAK diambil dari utf16_size — terminator NUL yang dipakai
// (utf16_size menghitung code unit UTF-16, bukan byte). Entry rusak → "".
func dexStrings(data []byte, n, off uint32) []string {
	out := make([]string, 0, min(int(n), 1<<20))
	for i := uint32(0); i < n; i++ {
		p := int(off) + int(i)*4
		if p < 0 || p+4 > len(data) {
			out = append(out, "")
			continue
		}
		sOff := int(le32(data[p : p+4]))
		if sOff <= 0 || sOff >= len(data) {
			out = append(out, "")
			continue
		}
		// Lewati uleb128 utf16_size; mulai data MUTF-8 setelahnya.
		_, next, ok := dexUleb(data, sOff)
		if !ok || next >= len(data) {
			out = append(out, "")
			continue
		}
		e := next
		for e < len(data) && data[e] != 0x00 && e-next < dexMaxStrData {
			e++
		}
		out = append(out, mutf8String(data[next:e]))
	}
	return out
}

// dexUleb men-decode satu uleb128 (7 bit per byte, bit tinggi = lanjut,
// maksimal 5 byte untuk 32 bit). Return (nilai, posisi berikut, ok).
func dexUleb(b []byte, pos int) (uint32, int, bool) {
	var v uint32
	shift := uint(0)
	for i := 0; i < 5 && pos+i < len(b); i++ {
		c := b[pos+i]
		v |= uint32(c&0x7f) << shift
		if c&0x80 == 0 {
			return v, pos + i + 1, true
		}
		shift += 7
	}
	return 0, pos, false
}

// mutf8String mengubah data MUTF-8 (tanpa terminator) menjadi string Go.
// MUTF-8 = UTF-8 dengan NUL di-encode 0xC0 0x80 dan karakter di luar BMP
// di-encode sebagai pasangan surrogate 3-byte. Byte invalid → U+FFFD
// (decoder longgar; cukup untuk tampilan string).
func mutf8String(raw []byte) string {
	var sb strings.Builder
	sb.Grow(len(raw))
	for i := 0; i < len(raw); {
		c := raw[i]
		switch {
		case c < 0x80:
			sb.WriteByte(c)
			i++
		case c == 0xC0 && i+1 < len(raw) && raw[i+1] == 0x80:
			sb.WriteRune(0) // MUTF-8: NUL ter-encode
			i += 2
		case c >= 0xC2 && c <= 0xDF && i+1 < len(raw) && raw[i+1]&0xC0 == 0x80:
			sb.WriteRune(rune(c&0x1F)<<6 | rune(raw[i+1]&0x3F))
			i += 2
		case c >= 0xE0 && c <= 0xEF && i+2 < len(raw) &&
			raw[i+1]&0xC0 == 0x80 && raw[i+2]&0xC0 == 0x80:
			r := rune(c&0x0F)<<12 | rune(raw[i+1]&0x3F)<<6 | rune(raw[i+2]&0x3F)
			if r >= 0xD800 && r <= 0xDBFF {
				// Pasangan surrogate MUTF-8: 0xED [A0-BF] xx 0xED [B0-BF] xx.
				if i+5 < len(raw) && raw[i+3] == 0xED &&
					raw[i+4] >= 0xB0 && raw[i+4] <= 0xBF && raw[i+5]&0xC0 == 0x80 {
					lo := rune(raw[i+4]&0x0F)<<6 | rune(raw[i+5]&0x3F)
					sb.WriteRune(0x10000 + (r-0xD800)<<10 + lo)
					i += 6
				} else {
					sb.WriteRune(utf8.RuneError) // surrogate tinggi tunggal
					i += 3
				}
			} else if r >= 0xD800 && r <= 0xDFFF {
				sb.WriteRune(utf8.RuneError) // surrogate rendah tunggal
				i += 3
			} else {
				sb.WriteRune(r)
				i += 3
			}
		default:
			// Byte lanjutan tanpa lead, 0xC0/0xC1, atau 4-byte (tidak ada
			// di MUTF-8) — invalid, konsumsi 1 byte.
			sb.WriteRune(utf8.RuneError)
			i++
		}
	}
	return sb.String()
}

// dexTypeName me-resolve type_id ke nama Java: type_ids[idx] → descriptor
// string. idx == 0xFFFFFFFF (NO_INDEX) atau out-of-bounds → "".
func dexTypeName(data []byte, strs []string, typeIDsOff, idx uint32) string {
	if idx == 0xFFFFFFFF {
		return ""
	}
	p := int(typeIDsOff) + int(idx)*4
	if p < 0 || p+4 > len(data) {
		return ""
	}
	descIdx := le32(data[p : p+4])
	if int(descIdx) >= len(strs) {
		return ""
	}
	return dexJavaName(strs[descIdx])
}

// dexJavaName mengubah descriptor "Lcom/foo/Bar;" menjadi "com.foo.Bar";
// bentuk lain (primitif "V", array "[...") dikembalikan apa adanya.
func dexJavaName(desc string) string {
	if len(desc) >= 3 && desc[0] == 'L' && desc[len(desc)-1] == ';' {
		return strings.ReplaceAll(desc[1:len(desc)-1], "/", ".")
	}
	return desc
}

// dexClassData menghitung method native/abstract dari satu class_data_item
// (4 uleb size, lalu array encoded_field 2 uleb dan encoded_method 3 uleb
// — semuanya dilewati kecuali access_flags method). Return ok=false bila
// data berakhir di tengah item.
func dexClassData(data []byte, off int) (native, abstract int, ok bool) {
	if off <= 0 || off >= len(data) {
		return 0, 0, false
	}
	pos := off
	read := func() (uint32, bool) {
		v, np, o := dexUleb(data, pos)
		if !o {
			return 0, false
		}
		pos = np
		return v, true
	}
	staticFields, ok1 := read()
	instanceFields, ok2 := read()
	directMethods, ok3 := read()
	virtualMethods, ok4 := read()
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return 0, 0, false
	}
	for i := uint32(0); i < staticFields+instanceFields; i++ { // encoded_field
		if _, o := read(); !o {
			return native, abstract, false
		}
		if _, o := read(); !o {
			return native, abstract, false
		}
	}
	for i := uint32(0); i < directMethods+virtualMethods; i++ { // encoded_method
		if _, o := read(); !o { // method_idx_diff
			return native, abstract, false
		}
		flags, o := read() // access_flags
		if !o {
			return native, abstract, false
		}
		if _, o2 := read(); !o2 { // code_off
			return native, abstract, false
		}
		if flags&dexAccNative != 0 {
			native++
		}
		if flags&dexAccAbstract != 0 {
			abstract++
		}
	}
	return native, abstract, true
}
