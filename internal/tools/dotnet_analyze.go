package tools

// dotnet_analyze — analisis statis assembly .NET (PE + CLI header)
// (PLAN/10 §2.2: ".NET metadata, namespaces/types/methods summary").
//
// READ-ONLY: PE dibuka dengan debug/pe (stdlib), sisanya parser metadata
// CLI minimal ditulis tangan mengikuti ECMA-335 Partition II (§24) dan
// Partiton IIA tidak disentuh. Tidak ada eksekusi, tidak ada load.
//
// Yang dilaporkan: data directory index 14 (COM descriptor) → CLR runtime
// header (versi runtime, flags ILONLY/32BITREQUIRED/STRONGNAMESIGNED,
// EntryPointToken), metadata root BSJB (versi, stream headers), jumlah
// baris tabel menarik dari stream #~/#-, dan sampel heap #Strings.
//
// Batas jujur: HANYA jumlah baris tabel — nama tipe/metode tidak
// di-resolve karena butuh perhitungan row-size tabel penuh (heap index
// sized, coded index, dst.) yang tidak diimplementasi. Hal ini dinyatakan
// di Notes.

import (
	"bytes"
	"context"
	"debug/pe"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"agent1337/internal/registry"
)

// Cap .NET — nilai tetap.
const (
	// dotnetMaxHeapStrings cap sampel heap #Strings di artifact.
	dotnetMaxHeapStrings = 64
	// dotnetMaxHeapRows cap baris heap_string yang dipancarkan.
	dotnetMaxHeapRows = 8
	// dotnetMaxMetaRead batas baca metadata root (assembly besar bisa
	// punya metadata puluhan MB; parse hanya butuh root + header stream).
	dotnetMaxMetaRead = 8 << 20 // 8 MiB
)

// dotnetTables tabel metadata menarik (ECMA-335 II.22) — daftar tetap urut
// nomor naik (bukan iterasi map, aturan determinisme).
var dotnetTables = []struct {
	num  int32
	name string
}{
	{0x00, "Module"}, {0x01, "TypeRef"}, {0x02, "TypeDef"},
	{0x04, "Field"}, {0x06, "MethodDef"}, {0x08, "Param"},
	{0x0A, "MemberRef"}, {0x1B, "TypeSpec"},
	{0x20, "Assembly"}, {0x35, "AssemblyRef"},
}

// DotnetAnalyze membuat tool `dotnet_analyze`.
func DotnetAnalyze() *registry.Tool {
	return &registry.Tool{
		Name:        "dotnet_analyze",
		Version:     "1.0.0",
		Category:    "binary",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Statically analyze a .NET assembly (PE with CLI header): runtime version, flags (ILOnly/32BitRequired/StrongNameSigned), entrypoint token, metadata root streams, metadata table row counts, and #Strings heap sample. Row counts only — type/method names are not resolved. Read-only; the sample is never executed. Pass it as \"att:<attachment_id>\".",
		Params: []registry.Param{
			{Name: "sample", Type: registry.ParamFile, Required: true,
				Description: "Sample file reference, \"att:<attachment_id>\""},
		},
		Run: runDotnetAnalyze,
	}
}

// dotnetReport isi artifact dotnet.json.
type dotnetReport struct {
	Filename        string            `json:"filename"`
	Format          string            `json:"format"` // PE32 / PE32+
	RuntimeVersion  string            `json:"runtimeVersion"`
	Flags           []string          `json:"flags,omitempty"`
	EntryPointToken string            `json:"entryPointToken,omitempty"`
	CLIHeaderSize   uint32            `json:"cliHeaderSize"`
	MetaData        dotnetMetaLoc     `json:"metaData"`
	MetaRoot        *dotnetMetaRoot   `json:"metadataRoot,omitempty"`
	Tables          []dotnetTableJSON `json:"tables,omitempty"`
	HeapStrings     []string          `json:"heapStrings,omitempty"`
	Notes           []string          `json:"notes,omitempty"`
}

// dotnetMetaLoc lokasi metadata root di file (RVA + size dari CLI header).
type dotnetMetaLoc struct {
	RVA  uint32 `json:"rva"`
	Size uint32 `json:"size"`
}

// dotnetTableJSON jumlah baris satu tabel metadata.
type dotnetTableJSON struct {
	Table int32  `json:"table"`
	Name  string `json:"name"`
	Rows  uint32 `json:"rows"`
}

// dotnetStreamHdr satu stream header metadata root (ECMA-335 II.24.2.2).
type dotnetStreamHdr struct {
	Name   string `json:"name"`
	Offset uint32 `json:"offset"` // dari awal metadata root
	Size   uint32 `json:"size"`
}

// dotnetMetaRoot metadata root BSJB (ECMA-335 II.24.2.1).
type dotnetMetaRoot struct {
	Signature    string            `json:"signature"`
	MajorVersion uint16            `json:"majorVersion"`
	MinorVersion uint16            `json:"minorVersion"`
	Version      string            `json:"version,omitempty"`
	Streams      []dotnetStreamHdr `json:"streams"`
}

func runDotnetAnalyze(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	path, _ := in.Params["sample"].(string)
	if path == "" {
		return registry.Output{}, fmt.Errorf("sample kosong — isi param sample dengan att:<id>")
	}
	f, err := os.Open(path)
	if err != nil {
		return registry.Output{}, fmt.Errorf("buka sampel: %w", err)
	}
	defer f.Close()
	name := filepath.Base(path)
	ev.Log("info", ".NET static analysis: "+name)

	pf, err := pe.NewFile(f)
	if err != nil {
		return registry.Output{}, fmt.Errorf("bukan PE yang valid: %w", err)
	}
	defer pf.Close()

	// Data directory index 14 = IMAGE_DIRECTORY_ENTRY_COMHEADER. PE tanpa
	// entry ini bukan assembly .NET (kecuali managed C++ tanpa metadata —
	// tetap dilaporkan jujur sebagai bukan-.NET).
	var comDir pe.DataDirectory
	switch oh := pf.OptionalHeader.(type) {
	case *pe.OptionalHeader64:
		comDir = oh.DataDirectory[14]
	case *pe.OptionalHeader32:
		comDir = oh.DataDirectory[14]
	}
	if comDir.VirtualAddress == 0 || comDir.Size == 0 {
		return registry.Output{}, fmt.Errorf("bukan assembly .NET (tidak ada direktori COM)")
	}

	rep := dotnetReport{Filename: name}
	if _, is64 := pf.OptionalHeader.(*pe.OptionalHeader64); is64 {
		rep.Format = "PE32+"
	} else {
		rep.Format = "PE32"
	}

	// ---- CLR runtime header (ECMA-335 II.25.3.3) di RVA direktori COM.
	cliOff, ok := peRvaToOffset(pf, f, comDir.VirtualAddress)
	if !ok {
		return registry.Output{}, fmt.Errorf("RVA CLR header 0x%x tidak ter-map ke section mana pun", comDir.VirtualAddress)
	}
	cli := make([]byte, 24)
	if n, _ := f.ReadAt(cli, cliOff); n < 24 {
		return registry.Output{}, fmt.Errorf("CLR header terpotong (%d dari 24 byte)", n)
	}
	rep.CLIHeaderSize = le32(cli[0:4]) // cb
	if rep.CLIHeaderSize != 0 && rep.CLIHeaderSize < 24 {
		rep.Notes = append(rep.Notes, fmt.Sprintf("ukuran CLI header %d byte lebih kecil dari minimum (24)", rep.CLIHeaderSize))
	}
	rep.RuntimeVersion = fmt.Sprintf("%d.%d", le16(cli[4:6]), le16(cli[6:8]))
	rep.MetaData.RVA = le32(cli[8:12])
	rep.MetaData.Size = le32(cli[12:16])
	flags := le32(cli[16:20])
	epToken := le32(cli[20:24])

	// Flags (ECMA-335 II.25.3.3.1) — decode urutan tetap.
	if flags&0x1 != 0 {
		rep.Flags = append(rep.Flags, "ILOnly")
	}
	if flags&0x2 != 0 {
		rep.Flags = append(rep.Flags, "32BitRequired")
	}
	if flags&0x8 != 0 {
		rep.Flags = append(rep.Flags, "StrongNameSigned")
	}
	if flags&0x20000 != 0 {
		rep.Flags = append(rep.Flags, "32BitPreferred")
	}
	if epToken != 0 {
		rep.EntryPointToken = fmt.Sprintf("0x%08x", epToken)
	}

	// ---- Metadata root BSJB (ECMA-335 II.24.2.1).
	if rep.MetaData.RVA == 0 || rep.MetaData.Size == 0 {
		return registry.Output{}, fmt.Errorf("assembly .NET tanpa metadata (RVA/size CLR header 0)")
	}
	readLen := int64(rep.MetaData.Size)
	if readLen > dotnetMaxMetaRead {
		rep.Notes = append(rep.Notes, fmt.Sprintf("metadata %d byte — hanya %d byte pertama di-parse", rep.MetaData.Size, dotnetMaxMetaRead))
		readLen = dotnetMaxMetaRead
	}
	mdOff, ok := peRvaToOffset(pf, f, rep.MetaData.RVA)
	if !ok {
		return registry.Output{}, fmt.Errorf("RVA metadata 0x%x tidak ter-map ke section mana pun", rep.MetaData.RVA)
	}
	md := make([]byte, readLen)
	nr, _ := f.ReadAt(md, mdOff)
	if nr < 20 {
		return registry.Output{}, fmt.Errorf("metadata root terpotong (%d byte terbaca)", nr)
	}
	md = md[:nr]

	root, err := parseMetaDataRoot(md)
	if err != nil {
		return registry.Output{}, fmt.Errorf("metadata .NET tidak valid: %w", err)
	}
	rep.MetaRoot = &root

	// Stream #~ (compressed) atau #- (uncompressed/ENC) — struktur header
	// row counts identik. Heap #Strings untuk sampel string.
	var tablesStream, stringsStream *dotnetStreamHdr
	for i := range root.Streams {
		switch s := &root.Streams[i]; s.Name {
		case "#~", "#-":
			if tablesStream == nil {
				tablesStream = s
			}
		case "#Strings":
			if stringsStream == nil {
				stringsStream = s
			}
		}
	}

	var types, methods, fields, assemblies uint32
	if tablesStream == nil {
		rep.Notes = append(rep.Notes, "stream tabel (#~/#-) tidak ditemukan di metadata root")
	} else if tb := dotnetStreamBytes(md, tablesStream); len(tb) < 24 {
		rep.Notes = append(rep.Notes, "stream tabel terlalu pendek untuk di-parse")
	} else {
		valid := le64(tb[8:16])
		rows, terr := parseTableRows(tb, valid)
		if terr != nil {
			rep.Notes = append(rep.Notes, "row counts tidak lengkap: "+terr.Error())
		}
		// Urutan tetap dotnetTables (nomor naik) — bukan iterasi map.
		for _, t := range dotnetTables {
			if rc, present := rows[t.num]; present {
				rep.Tables = append(rep.Tables, dotnetTableJSON{Table: t.num, Name: t.name, Rows: rc})
			}
		}
		types, methods, fields, assemblies = rows[0x02], rows[0x06], rows[0x04], rows[0x20]
	}

	heapTotal := 0
	if stringsStream == nil {
		rep.Notes = append(rep.Notes, "heap #Strings tidak ditemukan di metadata root")
	} else {
		rep.HeapStrings, heapTotal = dotnetHeapStrings(dotnetStreamBytes(md, stringsStream), dotnetMaxHeapStrings)
		if heapTotal > len(rep.HeapStrings) {
			rep.Notes = append(rep.Notes, fmt.Sprintf("sampel heap #Strings dipotong pada %d dari %d string", dotnetMaxHeapStrings, heapTotal))
		}
	}

	if b, err := json.MarshalIndent(rep, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "dotnet.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	ev.Counter("types", int64(types))
	ev.Counter("methods", int64(methods))
	ev.Counter("fields", int64(fields))
	ev.Counter("assemblies", int64(assemblies))
	ev.Counter("heap_strings", int64(heapTotal))

	ev.Row(registry.Row{Target: name, State: "runtime",
		Detail: fmt.Sprintf(".NET runtime %s (%s)", rep.RuntimeVersion, rep.Format)})
	if len(rep.Flags) > 0 {
		ev.Row(registry.Row{Target: name, State: "flags", Detail: strings.Join(rep.Flags, ", ")})
	}
	ev.Row(registry.Row{Target: name, State: "entrypoint",
		Detail: orDefault(rep.EntryPointToken, "tidak ada")})
	if len(rep.Tables) > 0 {
		parts := make([]string, 0, len(rep.Tables))
		for _, t := range rep.Tables {
			parts = append(parts, fmt.Sprintf("%s=%d", t.Name, t.Rows))
		}
		ev.Row(registry.Row{Target: name, State: "tables", Detail: strings.Join(parts, ", ")})
	}
	for i, s := range rep.HeapStrings {
		if i >= dotnetMaxHeapRows {
			break
		}
		ev.Row(registry.Row{Target: name, State: "heap_string", Detail: s})
	}

	notes := append([]string{
		"read-only: sampel tidak dieksekusi",
		"row counts only; names not resolved (row-size computation not implemented)",
	}, rep.Notes...)
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "dotnet_analyze", Status: "ok",
			Counters: map[string]int64{
				"types":        int64(types),
				"methods":      int64(methods),
				"fields":       int64(fields),
				"assemblies":   int64(assemblies),
				"heap_strings": int64(heapTotal),
			},
			Samples: []string{fmt.Sprintf("%s: .NET runtime %s (%s), %d types, %d methods, %d flags, %d heap string sampel",
				name, rep.RuntimeVersion, rep.Format, types, methods, len(rep.Flags), len(rep.HeapStrings))},
			Notes: notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "dotnet.json", Kind: "json"}},
	}, nil
}

// parseMetaDataRoot mem-parse metadata root BSJB (ECMA-335 II.24.2.1):
// signature, versi, version string (Length byte termasuk null, lebar
// di-pad ke kelipatan 4), Flags, jumlah stream, lalu stream headers
// (Offset dari awal root, Size, nama ASCII null-terminated di-pad ke
// kelipatan 4).
func parseMetaDataRoot(b []byte) (dotnetMetaRoot, error) {
	var root dotnetMetaRoot
	if len(b) < 20 {
		return root, fmt.Errorf("metadata root terlalu pendek (%d byte)", len(b))
	}
	if sig := le32(b[0:4]); sig != 0x424A5342 {
		return root, fmt.Errorf("signature metadata 0x%08x, bukan BSJB", sig)
	}
	root.Signature = "BSJB"
	root.MajorVersion = le16(b[4:6])
	root.MinorVersion = le16(b[6:8])
	vlen := int(le32(b[12:16]))
	pos := 16
	if vlen < 0 || vlen > len(b)-pos {
		return root, fmt.Errorf("panjang version string %d melebihi metadata (%d byte)", vlen, len(b))
	}
	root.Version = strings.TrimRight(string(b[pos:pos+vlen]), "\x00")
	pos += (vlen + 3) &^ 3 // lebar version string di-pad ke 4
	if len(b)-pos < 4 {
		return root, fmt.Errorf("metadata terpotong sebelum stream headers")
	}
	pos += 2 // Flags
	nStream := int(le16(b[pos : pos+2]))
	pos += 2
	for i := 0; i < nStream; i++ {
		if len(b)-pos < 8 {
			return root, fmt.Errorf("stream header ke-%d terpotong", i)
		}
		off := le32(b[pos : pos+4])
		size := le32(b[pos+4 : pos+8])
		pos += 8
		nameStart := pos
		nul := bytes.IndexByte(b[nameStart:], 0)
		if nul < 0 {
			return root, fmt.Errorf("nama stream ke-%d tidak null-terminated", i)
		}
		name := string(b[nameStart : nameStart+nul])
		pos = nameStart + ((nul + 1 + 3) &^ 3) // nama + NUL, pad ke 4
		root.Streams = append(root.Streams, dotnetStreamHdr{Name: name, Offset: off, Size: size})
	}
	return root, nil
}

// parseTableRows membaca row counts stream tabel #~/#- (ECMA-335
// II.24.2.6): setelah header 24 byte (Reserved, Major, Minor, HeapSizes,
// Reserved, Valid 8 byte, Sorted 8 byte), satu u32 per tabel yang bit-nya
// aktif di mask valid, urut nomor tabel naik.
func parseTableRows(b []byte, valid uint64) (map[int32]uint32, error) {
	out := make(map[int32]uint32)
	if len(b) < 24 {
		return out, fmt.Errorf("stream tabel terlalu pendek (%d byte)", len(b))
	}
	pos := 24
	for t := 0; t < 64; t++ {
		if valid&(1<<uint(t)) == 0 {
			continue
		}
		if len(b)-pos < 4 {
			return out, fmt.Errorf("row counts terpotong pada tabel 0x%02x", t)
		}
		out[int32(t)] = le32(b[pos : pos+4])
		pos += 4
	}
	return out, nil
}

// dotnetHeapStrings memecah heap #Strings (entri dipisah NUL) — urutan
// heap DIPERTAHANKAN (bermakna: index heap dipakai tabel metadata),
// entry kosong difilter, hasil di-cap max. Return (sampel, total non-empty).
func dotnetHeapStrings(b []byte, max int) ([]string, int) {
	var out []string
	total := 0
	for start := 0; start < len(b); {
		nul := bytes.IndexByte(b[start:], 0)
		var chunk []byte
		if nul < 0 {
			chunk = b[start:] // heap tidak berakhir NUL — ambil sisa
		} else {
			chunk = b[start : start+nul]
		}
		if len(chunk) > 0 {
			total++
			if len(out) < max {
				out = append(out, string(chunk))
			}
		}
		if nul < 0 {
			break
		}
		start += nul + 1
	}
	return out, total
}

// dotnetStreamBytes memotong isi satu stream dari byte metadata root
// (bounds-checked; stream korup → apa yang ada).
func dotnetStreamBytes(md []byte, s *dotnetStreamHdr) []byte {
	start := int(s.Offset)
	if start < 0 || start > len(md) {
		return nil
	}
	end := start + int(s.Size)
	if end > len(md) || end < start {
		end = len(md)
	}
	return md[start:end]
}

// le32/le16 membaca integer little-endian (DEX dan metadata CLI/.NET
// sama-sama little-endian). le64 ada di pe_analyze.go.
func le32(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}

func le16(b []byte) uint16 {
	return uint16(b[0]) | uint16(b[1])<<8
}
