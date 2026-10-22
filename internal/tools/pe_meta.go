package tools

// pe_meta — parser PE di luar yang disediakan debug/pe: export directory,
// version resource (RT_VERSION), dan debug directory (PDB path).
//
// Semua pembacaan dilakukan lewat peRVAReader supaya parser murni dan bisa
// diuji dengan image sintetis tanpa file PE sungguhan. RVA dipetakan lewat
// section table; data yang tidak ada di section file-backed dianggap tidak
// ada (bukan error fatal) karena sample PE bisa rusak/padat.

import (
	"debug/pe"
	"encoding/binary"
	"fmt"
	"io"
	"unicode/utf16"
)

const (
	// PEMaxExports membatasi jumlah nama/forwarder yang dicatat; export
	// table DLL besar bisa puluhan ribu entri.
	PEMaxExports = 2000
	// PEMaxDebugEntries membatasi entri debug directory yang dibaca.
	PEMaxDebugEntries = 16
	// PEMaxVersionBlob membatasi ukuran resource version.
	PEMaxVersionBlob = 1 << 20
)

// peRVAReader abstraksi pembacaan image: RVA (section-relative) dan file
// offset mentah (dipakai debug directory, yang menunjuk file offset).
type peRVAReader interface {
	readRVA(rva, n uint32) ([]byte, bool)
	readAt(off int64, n uint32) ([]byte, bool)
	cstringRVA(rva uint32, max int) string
}

// peImage implementasi peRVAReader di atas *pe.File + *os.File.
type peImage struct {
	pf *pe.File
	f  io.ReaderAt
}

func (p *peImage) readRVA(rva, n uint32) ([]byte, bool) {
	if n == 0 {
		return nil, false
	}
	for _, s := range p.pf.Sections {
		if rva < s.VirtualAddress || rva >= s.VirtualAddress+s.VirtualSize {
			continue
		}
		delta := rva - s.VirtualAddress
		if delta >= s.Size {
			return nil, false // di memori saja (BSS), tidak ada di file
		}
		avail := s.Size - delta
		if n > avail {
			n = avail
		}
		buf := make([]byte, n)
		if _, err := p.f.ReadAt(buf, int64(s.Offset+delta)); err != nil {
			return nil, false
		}
		return buf, true
	}
	return nil, false
}

func (p *peImage) readAt(off int64, n uint32) ([]byte, bool) {
	if off < 0 || n == 0 {
		return nil, false
	}
	buf := make([]byte, n)
	if _, err := p.f.ReadAt(buf, off); err != nil {
		return nil, false
	}
	return buf, true
}

func (p *peImage) cstringRVA(rva uint32, max int) string {
	if max <= 0 {
		return ""
	}
	b, ok := p.readRVA(rva, uint32(max))
	if !ok {
		return ""
	}
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}

// peDataDirectory mengembalikan entri data directory ke-idx (0..15).
func peDataDirectory(pf *pe.File, idx int) pe.DataDirectory {
	if idx < 0 || idx > 15 {
		return pe.DataDirectory{}
	}
	switch oh := pf.OptionalHeader.(type) {
	case *pe.OptionalHeader64:
		return oh.DataDirectory[idx]
	case *pe.OptionalHeader32:
		return oh.DataDirectory[idx]
	}
	return pe.DataDirectory{}
}

// ---------------------------------------------------------------- exports

type peExportJSON struct {
	DLLName    string   `json:"dllName,omitempty"`
	Base       uint32   `json:"base"`
	Count      uint32   `json:"count"`
	Names      []string `json:"names,omitempty"`
	Forwarders []string `json:"forwarders,omitempty"`
	Capped     bool     `json:"capped,omitempty"`
}

// parseExportDirectory membaca IMAGE_EXPORT_DIRECTORY. Return nil bila
// direktori tidak ada atau tidak bisa dipetakan.
func parseExportDirectory(r peRVAReader, dir pe.DataDirectory) *peExportJSON {
	if dir.VirtualAddress == 0 || dir.Size == 0 {
		return nil
	}
	hdr, ok := r.readRVA(dir.VirtualAddress, 40)
	if !ok || len(hdr) < 40 {
		return nil
	}
	le := binary.LittleEndian
	out := &peExportJSON{
		DLLName: r.cstringRVA(le.Uint32(hdr[12:16]), 512),
		Base:    le.Uint32(hdr[16:20]),
		Count:   le.Uint32(hdr[20:24]),
	}
	numNames := le.Uint32(hdr[24:28])
	addrFuncs := le.Uint32(hdr[28:32])
	addrNames := le.Uint32(hdr[32:36])
	addrOrds := le.Uint32(hdr[36:40])
	if out.Count == 0 || addrFuncs == 0 {
		return out
	}

	funcCap := out.Count
	if funcCap > PEMaxExports*4 {
		funcCap = PEMaxExports * 4
	}
	funcsRaw, ok := r.readRVA(addrFuncs, funcCap*4)
	if !ok {
		return out
	}
	funcRVA := func(idx uint32) (uint32, bool) {
		if idx >= uint32(len(funcsRaw)/4) {
			return 0, false
		}
		return binary.LittleEndian.Uint32(funcsRaw[idx*4 : idx*4+4]), true
	}

	// Kapasitas map dibatasi: NumberOfNames berasal dari file dan bisa
	// 0xffffffff pada sample rusak/hostile — make() dengan kapasitas itu
	// menghabiskan memori sebelum satu pun entri divalidasi.
	namedCap := numNames
	if namedCap > PEMaxExports {
		namedCap = PEMaxExports
	}
	named := make(map[uint32]bool, namedCap)
	if numNames > 0 && addrNames != 0 && addrOrds != 0 {
		n := numNames
		if n > PEMaxExports {
			n = PEMaxExports
			out.Capped = true
		}
		namesRaw, okN := r.readRVA(addrNames, n*4)
		ordsRaw, okO := r.readRVA(addrOrds, n*2)
		if okN && okO {
			// readRVA memotong pada batas section: tabel yang diklaim lebih
			// panjang dari isi file menghasilkan slice pendek, jadi loop
			// dibatasi oleh data yang benar-benar ada.
			limit := n
			if lim := uint32(len(namesRaw) / 4); lim < limit {
				limit = lim
			}
			if lim := uint32(len(ordsRaw) / 2); lim < limit {
				limit = lim
			}
			for i := uint32(0); i < limit; i++ {
				nameRVA := binary.LittleEndian.Uint32(namesRaw[i*4 : i*4+4])
				ord := uint32(binary.LittleEndian.Uint16(ordsRaw[i*2 : i*2+2]))
				name := r.cstringRVA(nameRVA, 512)
				if name == "" {
					continue
				}
				named[ord] = true
				target, okf := funcRVA(ord)
				if !okf || target == 0 {
					continue
				}
				// Fungsi yang RVA-nya jatuh DI DALAM export directory adalah
				// forwarder: alamat itu menunjuk string "DLL.func".
				if target >= dir.VirtualAddress && target < dir.VirtualAddress+dir.Size {
					if fwd := r.cstringRVA(target, 512); fwd != "" {
						out.Forwarders = append(out.Forwarders, name+" -> "+fwd)
					}
					continue
				}
				out.Names = append(out.Names, name)
			}
		}
	}

	// Export tanpa nama (by ordinal) tetap dilaporkan supaya jumlahnya
	// cocok dengan header.
	for idx := uint32(0); idx < funcCap; idx++ {
		if named[idx] {
			continue
		}
		target, okf := funcRVA(idx)
		if !okf || target == 0 {
			continue
		}
		if len(out.Names)+len(out.Forwarders) >= PEMaxExports {
			out.Capped = true
			break
		}
		out.Names = append(out.Names, fmt.Sprintf("#%d", out.Base+idx))
	}
	return out
}

// ---------------------------------------------------------------- version

type peVersionJSON struct {
	CompanyName      string `json:"companyName,omitempty"`
	ProductName      string `json:"productName,omitempty"`
	FileDescription  string `json:"fileDescription,omitempty"`
	FileVersion      string `json:"fileVersion,omitempty"`
	ProductVersion   string `json:"productVersion,omitempty"`
	OriginalFilename string `json:"originalFilename,omitempty"`
	InternalName     string `json:"internalName,omitempty"`
	LegalCopyright   string `json:"legalCopyright,omitempty"`
}

// versionFields memetakan key StringFileInfo yang diambil.
var versionFields = map[string]func(*peVersionJSON, string){
	"CompanyName":      func(v *peVersionJSON, s string) { v.CompanyName = s },
	"ProductName":      func(v *peVersionJSON, s string) { v.ProductName = s },
	"FileDescription":  func(v *peVersionJSON, s string) { v.FileDescription = s },
	"FileVersion":      func(v *peVersionJSON, s string) { v.FileVersion = s },
	"ProductVersion":   func(v *peVersionJSON, s string) { v.ProductVersion = s },
	"OriginalFilename": func(v *peVersionJSON, s string) { v.OriginalFilename = s },
	"InternalName":     func(v *peVersionJSON, s string) { v.InternalName = s },
	"LegalCopyright":   func(v *peVersionJSON, s string) { v.LegalCopyright = s },
}

// parseVersionInfo mem-parse blob VS_VERSIONINFO. Return nil bila tidak ada
// field yang berguna (sample tanpa version resource tetap sah).
func parseVersionInfo(blob []byte) *peVersionJSON {
	if len(blob) < 6 {
		return nil
	}
	out := &peVersionJSON{}
	walkVersionNode(blob, 0, out)
	if *out == (peVersionJSON{}) {
		return nil
	}
	return out
}

func walkVersionNode(b []byte, depth int, out *peVersionJSON) {
	for len(b) >= 6 {
		wLen := int(binary.LittleEndian.Uint16(b[0:2]))
		if wLen < 6 || wLen > len(b) {
			return
		}
		node := b[:wLen]
		wValLen := int(binary.LittleEndian.Uint16(node[2:4]))
		wType := binary.LittleEndian.Uint16(node[4:6])

		key, keyBytes := utf16zOffset(node[6:])
		if keyBytes <= 0 {
			return
		}
		valueStart := align4(6 + keyBytes)
		valueLen := wValLen
		if wType == 1 {
			valueLen *= 2 // string: wValueLength dalam karakter UTF-16
		}
		if valueStart > len(node) {
			return
		}
		if valueStart+valueLen > len(node) {
			valueLen = len(node) - valueStart
		}
		value := node[valueStart : valueStart+valueLen]

		if key == "VS_VERSION_INFO" && valueLen >= 52 {
			applyFixedFileInfo(value, out)
		}
		if wType == 1 && valueLen > 0 {
			if set, ok := versionFields[key]; ok {
				set(out, trimUTF16NUL(utf16leString(value)))
			}
		}

		childStart := align4(valueStart + valueLen)
		if depth < 8 && childStart < len(node) {
			walkVersionNode(node[childStart:], depth+1, out)
		}
		// Maju ke sibling berikutnya di buffer INDUK, bukan di `node`:
		// node sudah dipotong sepanjang wLen, jadi node[wLen:] selalu kosong
		// dan hanya child pertama yang pernah diproses.
		b = b[wLen:]
	}
}

// applyFixedFileInfo mengisi versi dari VS_FIXEDFILEINFO bila field string
// tidak ada. Struktur: signature(4) strucVersion(4) fileMS(4) fileLS(4)
// prodMS(4) prodLS(4) ...
func applyFixedFileInfo(v []byte, out *peVersionJSON) {
	if binary.LittleEndian.Uint32(v[0:4]) != 0xFEEF04BD {
		return
	}
	le := binary.LittleEndian
	fileMS, fileLS := le.Uint32(v[8:12]), le.Uint32(v[12:16])
	prodMS, prodLS := le.Uint32(v[16:20]), le.Uint32(v[20:24])
	if out.FileVersion == "" {
		out.FileVersion = fmt.Sprintf("%d.%d.%d.%d",
			fileMS>>16, fileMS&0xffff, fileLS>>16, fileLS&0xffff)
	}
	if out.ProductVersion == "" {
		out.ProductVersion = fmt.Sprintf("%d.%d.%d.%d",
			prodMS>>16, prodMS&0xffff, prodLS>>16, prodLS&0xffff)
	}
}

// findVersionBlob menelusuri resource directory: type 16 (RT_VERSION),
// name pertama, bahasa pertama. Return RVA+size blob version.
func (p *peImage) findVersionBlob(rootRVA uint32) (uint32, uint32, bool) {
	typeOff, ok := p.resourceSubdir(rootRVA, 16)
	if !ok {
		return 0, 0, false
	}
	nameOff, ok := p.resourceFirstSubdir(rootRVA, typeOff)
	if !ok {
		return 0, 0, false
	}
	langOff, ok := p.resourceFirstData(rootRVA, nameOff)
	if !ok {
		return 0, 0, false
	}
	entry, ok := p.readRVA(langOff, 16)
	if !ok || len(entry) < 8 {
		return 0, 0, false
	}
	rva := binary.LittleEndian.Uint32(entry[0:4])
	size := binary.LittleEndian.Uint32(entry[4:8])
	if size > PEMaxVersionBlob {
		size = PEMaxVersionBlob
	}
	return rva, size, rva != 0 && size != 0
}

// resourceDirEntries membaca entri IMAGE_RESOURCE_DIRECTORY pada dirRVA.
type resEntry struct {
	id      uint32
	named   bool
	subdir  bool
	dirOff  uint32 // offset relatif root bila subdir
	dataOff uint32 // offset relatif root bila data
}

func (p *peImage) resourceDirEntries(dirRVA uint32) ([]resEntry, bool) {
	hdr, ok := p.readRVA(dirRVA, 16)
	if !ok || len(hdr) < 16 {
		return nil, false
	}
	le := binary.LittleEndian
	nNamed := int(le.Uint16(hdr[12:14]))
	nID := int(le.Uint16(hdr[14:16]))
	total := nNamed + nID
	if total <= 0 || total > 4096 {
		return nil, false
	}
	raw, ok := p.readRVA(dirRVA+16, uint32(total*8))
	if !ok {
		return nil, false
	}
	out := make([]resEntry, 0, total)
	for i := 0; i < total; i++ {
		nameField := le.Uint32(raw[i*8 : i*8+4])
		offField := le.Uint32(raw[i*8+4 : i*8+8])
		e := resEntry{
			named:  nameField&0x80000000 != 0,
			subdir: offField&0x80000000 != 0,
			id:     nameField & 0x7fffffff,
		}
		if e.subdir {
			e.dirOff = offField & 0x7fffffff
		} else {
			e.dataOff = offField & 0x7fffffff
		}
		out = append(out, e)
	}
	return out, true
}

func (p *peImage) resourceSubdir(rootRVA, id uint32) (uint32, bool) {
	entries, ok := p.resourceDirEntries(rootRVA)
	if !ok {
		return 0, false
	}
	for _, e := range entries {
		if !e.named && e.id == id && e.subdir {
			return rootRVA + e.dirOff, true
		}
	}
	return 0, false
}

func (p *peImage) resourceFirstSubdir(rootRVA, dirRVA uint32) (uint32, bool) {
	entries, ok := p.resourceDirEntries(dirRVA)
	if !ok {
		return 0, false
	}
	for _, e := range entries {
		if e.subdir {
			return rootRVA + e.dirOff, true
		}
	}
	return 0, false
}

func (p *peImage) resourceFirstData(rootRVA, dirRVA uint32) (uint32, bool) {
	entries, ok := p.resourceDirEntries(dirRVA)
	if !ok {
		return 0, false
	}
	for _, e := range entries {
		if !e.subdir {
			return rootRVA + e.dataOff, true
		}
	}
	return 0, false
}

// ---------------------------------------------------------------- debug

type peDebugJSON struct {
	Type string `json:"type"`
	PDB  string `json:"pdb,omitempty"`
	GUID string `json:"guid,omitempty"`
	Age  uint32 `json:"age,omitempty"`
}

var peDebugTypes = map[uint32]string{
	0: "unknown", 1: "coff", 2: "codeview", 3: "fpo", 4: "misc",
	5: "exception", 9: "borland", 11: "clsid", 12: "vcfeature",
	13: "pogo", 14: "iltcg", 16: "repro", 17: "embedded-portable-pdb",
}

// parseDebugDirectory membaca IMAGE_DEBUG_DIRECTORY. CodeView memuat path
// PDB — sinyal atribusi build yang kuat (path developer/build server).
func parseDebugDirectory(r peRVAReader, dir pe.DataDirectory) []peDebugJSON {
	if dir.VirtualAddress == 0 || dir.Size == 0 {
		return nil
	}
	n := int(dir.Size / 28)
	if n <= 0 {
		return nil
	}
	if n > PEMaxDebugEntries {
		n = PEMaxDebugEntries
	}
	raw, ok := r.readRVA(dir.VirtualAddress, uint32(n*28))
	if !ok {
		return nil
	}
	var out []peDebugJSON
	for i := 0; i < n; i++ {
		e := raw[i*28 : i*28+28]
		le := binary.LittleEndian
		typ := le.Uint32(e[12:16])
		size := le.Uint32(e[16:20])
		ptr := le.Uint32(e[24:28])
		name, known := peDebugTypes[typ]
		if !known {
			name = fmt.Sprintf("type_%d", typ)
		}
		entry := peDebugJSON{Type: name}
		if typ == 2 && size > 0 && ptr > 0 {
			if size > 4096 {
				size = 4096
			}
			if cv, ok := r.readAt(int64(ptr), size); ok {
				entry.PDB, entry.GUID, entry.Age = parseCodeView(cv)
			}
		}
		out = append(out, entry)
	}
	return out
}

// parseCodeView membaca record CodeView RSDS (PDB 7.0) atau NB10 (lama).
func parseCodeView(b []byte) (pdb, guid string, age uint32) {
	if len(b) < 4 {
		return "", "", 0
	}
	switch string(b[0:4]) {
	case "RSDS":
		if len(b) < 24 {
			return "", "", 0
		}
		guid = formatGUID(b[4:20])
		age = binary.LittleEndian.Uint32(b[20:24])
		pdb = cstringBytes(b[24:])
	case "NB10":
		if len(b) < 16 {
			return "", "", 0
		}
		age = binary.LittleEndian.Uint32(b[12:16])
		pdb = cstringBytes(b[16:])
	}
	return pdb, guid, age
}

func formatGUID(b []byte) string {
	if len(b) < 16 {
		return ""
	}
	le := binary.LittleEndian
	return fmt.Sprintf("{%08X-%04X-%04X-%02X%02X-%02X%02X%02X%02X%02X%02X}",
		le.Uint32(b[0:4]), le.Uint16(b[4:6]), le.Uint16(b[6:8]),
		b[8], b[9], b[10], b[11], b[12], b[13], b[14], b[15])
}

// ---------------------------------------------------------------- helpers

func align4(n int) int { return (n + 3) &^ 3 }

func cstringBytes(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}

// utf16zOffset membaca string UTF-16LE null-terminated; return string dan
// panjang byte TERMASUK terminator (0 bila tidak ada terminator).
func utf16zOffset(b []byte) (string, int) {
	var units []uint16
	for i := 0; i+2 <= len(b); i += 2 {
		u := binary.LittleEndian.Uint16(b[i : i+2])
		if u == 0 {
			return string(utf16.Decode(units)), i + 2
		}
		units = append(units, u)
	}
	return "", 0
}

func utf16leString(b []byte) string {
	if len(b)%2 != 0 {
		b = b[:len(b)-1]
	}
	units := make([]uint16, 0, len(b)/2)
	for i := 0; i+2 <= len(b); i += 2 {
		units = append(units, binary.LittleEndian.Uint16(b[i:i+2]))
	}
	return string(utf16.Decode(units))
}

func trimUTF16NUL(s string) string {
	for len(s) > 0 && s[len(s)-1] == 0 {
		s = s[:len(s)-1]
	}
	return s
}
