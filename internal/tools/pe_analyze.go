package tools

// pe_analyze — analisis statis file PE/COFF (M-B, PLAN/10 §2.2).
// READ-ONLY: tidak ada eksekusi, tidak ada load. Parser: debug/pe (stdlib,
// mesin Go matang — mitigasi risiko "RE engine" PLAN/10 §5).
//
// Yang dilaporkan: header (machine, timestamp, characteristics), section
// table, import table (fungsi + library), TLS callbacks, export table
// (nama + forwarder), version resource (RT_VERSION), dan debug directory
// (path PDB). Resource lain tidak diinventarisasi.

import (
	"context"
	"debug/pe"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"agent1337/internal/registry"
)

// PEMaxImports cap jumlah fungsi import yang dicatat (import table sampel
// packer bisa ribuan; sisanya tetap terhitung di counter).
const PEMaxImports = 2000

// PEAnalyze membuat tool `pe_analyze`.
func PEAnalyze() *registry.Tool {
	return &registry.Tool{
		Name:        "pe_analyze",
		Version:     "1.1.0",
		Category:    "binary",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Statically analyze a Windows PE sample: headers, machine, timestamp, sections, imports (functions + libraries), exports (names, ordinals, forwarders), version resource (company/product/file version/original filename), debug directory (PDB path, GUID, age), TLS callbacks, and integrity flags. Read-only; the sample is never executed. Pass it as \"att:<attachment_id>\".",
		Params: []registry.Param{
			{Name: "sample", Type: registry.ParamFile, Required: true,
				Description: "Sample file reference, \"att:<attachment_id>\""},
		},
		Run: runPEAnalyze,
	}
}

// peReport isi artifact pe.json.
type peReport struct {
	Filename        string          `json:"filename"`
	Format          string          `json:"format"` // PE32 / PE32+
	Machine         string          `json:"machine"`
	LinkTime        string          `json:"linkTime,omitempty"`
	EntryRVA        uint32          `json:"entryRVA"`
	Characteristics []string        `json:"characteristics,omitempty"`
	Sections        []peSectionJSON `json:"sections"`
	ImportLibs      []string        `json:"importLibraries,omitempty"`
	ImportCount     int             `json:"importCount"`
	Imports         []string        `json:"imports,omitempty"` // lib!function, capped
	Exports         *peExportJSON   `json:"exports,omitempty"`
	VersionInfo     *peVersionJSON  `json:"versionInfo,omitempty"`
	Debug           []peDebugJSON   `json:"debug,omitempty"`
	TLSCallbacks    []string        `json:"tlsCallbacks,omitempty"`
	Notes           []string        `json:"notes,omitempty"`
}

type peSectionJSON struct {
	Name        string `json:"name"`
	VirtualAddr uint32 `json:"virtualAddress"`
	VirtualSize uint32 `json:"virtualSize"`
	RawSize     uint32 `json:"rawSize"`
	Writable    bool   `json:"writable"`
	Executable  bool   `json:"executable"`
}

var peMachineNames = map[uint16]string{
	0x014c: "x86", 0x8664: "x86-64", 0x01c0: "ARM", 0xaa64: "ARM64",
	0x01c4: "ARMNT", 0x0200: "IA-64", 0x01f0: "PowerPC",
}

var peCharacteristics = map[uint16]string{
	0x0002: "EXECUTABLE_IMAGE", 0x0020: "LARGE_ADDRESS_AWARE",
	0x0100: "32BIT_MACHINE", 0x2000: "DLL",
	0x0102: "32BIT+EXEC", 0x0022: "LARGE_ADDRESS+AWARE",
}

func runPEAnalyze(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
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
	ev.Log("info", "PE static analysis: "+name)

	pf, err := pe.NewFile(f)
	if err != nil {
		return registry.Output{}, fmt.Errorf("bukan PE yang valid: %w", err)
	}
	defer pf.Close()

	rep := peReport{Filename: name, Format: "PE32"}
	if oh64, ok := pf.OptionalHeader.(*pe.OptionalHeader64); ok {
		rep.Format = "PE32+"
		rep.EntryRVA = oh64.AddressOfEntryPoint
	} else if oh32, ok := pf.OptionalHeader.(*pe.OptionalHeader32); ok {
		rep.EntryRVA = oh32.AddressOfEntryPoint
	}
	// Timestamp ada di FileHeader (bukan optional header) di stdlib.
	if ts := pf.FileHeader.TimeDateStamp; ts > 0 {
		rep.LinkTime = time.Unix(int64(ts), 0).UTC().Format(time.RFC3339)
	}
	if m, ok := peMachineNames[pf.FileHeader.Machine]; ok {
		rep.Machine = m
	} else {
		rep.Machine = fmt.Sprintf("0x%04x", pf.FileHeader.Machine)
	}
	rep.Characteristics = decodeFlags(pf.FileHeader.Characteristics, peCharacteristics)

	for _, s := range pf.Sections {
		flagStr := s.Characteristics
		rep.Sections = append(rep.Sections, peSectionJSON{
			Name: s.Name, VirtualAddr: s.VirtualAddress,
			VirtualSize: s.VirtualSize, RawSize: s.Size,
			Writable:   flagStr&0x80000000 != 0,
			Executable: flagStr&0x20000000 != 0,
		})
	}

	// Import table (stdlib mem-parse IAT).
	if syms, err := pf.ImportedSymbols(); err == nil {
		rep.ImportCount = len(syms)
		for i, sym := range syms {
			if i >= PEMaxImports {
				break
			}
			rep.Imports = append(rep.Imports, sym)
			if lib, _, found := strings.Cut(sym, "!"); found {
				rep.ImportLibs = appendUnique(rep.ImportLibs, strings.ToLower(lib)+".dll")
			}
		}
	}
	sort.Strings(rep.ImportLibs)

	// TLS callbacks: direktori TLS di data directory index 9. stdlib tidak
	// mengekspos; cek keberadaan section/information ringan via header
	// data directory (OptionalHeader64/32 punya DataDirectory).
	rep.TLSCallbacks = peTLSCallbacks(pf, f)

	img := &peImage{pf: pf, f: f}
	if dir := peDataDirectory(pf, 0); dir.VirtualAddress != 0 {
		rep.Exports = parseExportDirectory(img, dir)
	}
	if dir := peDataDirectory(pf, 6); dir.VirtualAddress != 0 {
		rep.Debug = parseDebugDirectory(img, dir)
	}
	if resDir := peDataDirectory(pf, 2); resDir.VirtualAddress != 0 {
		if rva, size, ok := img.findVersionBlob(resDir.VirtualAddress); ok {
			if blob, ok := img.readRVA(rva, size); ok {
				rep.VersionInfo = parseVersionInfo(blob)
			}
		}
	}

	if b, err := json.MarshalIndent(rep, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "pe.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	ev.Counter("sections", int64(len(rep.Sections)))
	ev.Counter("imports", int64(rep.ImportCount))
	if rep.Exports != nil {
		ev.Counter("exports", int64(len(rep.Exports.Names)+len(rep.Exports.Forwarders)))
	}

	ev.Row(registry.Row{Target: name, State: rep.Format, Detail: fmt.Sprintf("machine=%s entry_rva=0x%x", rep.Machine, rep.EntryRVA)})
	wx := []string{}
	for _, s := range rep.Sections {
		if s.Writable && s.Executable {
			wx = append(wx, s.Name)
		}
	}
	if len(wx) > 0 {
		ev.Row(registry.Row{Target: name, State: "wx_section",
			Detail: "section writable+executable: " + strings.Join(wx, ", ") + " — mencurigakan (self-modifying?)"})
	}
	if len(rep.ImportLibs) > 0 {
		ev.Row(registry.Row{Target: name, State: "imports",
			Detail: fmt.Sprintf("%d libraries, %d functions", len(rep.ImportLibs), rep.ImportCount)})
	}
	if rep.Exports != nil {
		ev.Row(registry.Row{Target: name, State: "exports",
			Detail: fmt.Sprintf("dll=%s base=%d count=%d named=%d forwarders=%d",
				rep.Exports.DLLName, rep.Exports.Base, rep.Exports.Count,
				len(rep.Exports.Names), len(rep.Exports.Forwarders))})
		for _, fwd := range rep.Exports.Forwarders {
			ev.Row(registry.Row{Target: name, State: "export_forwarder", Detail: fwd})
		}
	}
	if rep.VersionInfo != nil {
		ev.Row(registry.Row{Target: name, State: "version_info",
			Detail: fmt.Sprintf("company=%s product=%s version=%s",
				orDash(rep.VersionInfo.CompanyName), orDash(rep.VersionInfo.ProductName),
				orDash(rep.VersionInfo.FileVersion))})
	}
	for _, d := range rep.Debug {
		if d.PDB != "" {
			ev.Row(registry.Row{Target: name, State: "pdb", Detail: d.PDB})
		}
	}
	for _, cb := range rep.TLSCallbacks {
		ev.Row(registry.Row{Target: name, State: "tls_callback", Detail: cb})
	}

	notes := []string{"read-only: sampel tidak dieksekusi"}
	if rep.ImportCount > PEMaxImports {
		notes = append(notes, fmt.Sprintf("import list dipotong pada %d entri", PEMaxImports))
	}
	if rep.Exports != nil && rep.Exports.Capped {
		notes = append(notes, fmt.Sprintf("export list dipotong pada %d entri", PEMaxExports))
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "pe_analyze", Status: "ok",
			Counters: map[string]int64{
				"sections": int64(len(rep.Sections)), "imports": int64(rep.ImportCount),
				"exports": exportCount(rep.Exports),
			},
			Samples: peSamples(name, rep),
			Notes:   notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "pe.json", Kind: "json"}},
	}, nil
}

func exportCount(e *peExportJSON) int64 {
	if e == nil {
		return 0
	}
	return int64(len(e.Names) + len(e.Forwarders))
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// peSamples merangkum hasil dalam urutan tetap supaya deterministik.
func peSamples(name string, rep peReport) []string {
	out := []string{fmt.Sprintf("%s: %s %s, %d section, %d import dari %d library",
		name, rep.Format, rep.Machine, len(rep.Sections), rep.ImportCount, len(rep.ImportLibs))}
	if rep.Exports != nil {
		out = append(out, fmt.Sprintf("exports: %d named, %d forwarder (base %d)",
			len(rep.Exports.Names), len(rep.Exports.Forwarders), rep.Exports.Base))
	}
	if v := rep.VersionInfo; v != nil {
		out = append(out, fmt.Sprintf("version: %s / %s %s",
			orDash(v.CompanyName), orDash(v.ProductName), orDash(v.FileVersion)))
	}
	for _, d := range rep.Debug {
		if d.PDB != "" {
			out = append(out, "pdb: "+d.PDB)
			break
		}
	}
	return out
}

// peTLSCallbacks membaca alamat callback TLS bila data directory TLS ada.
// Return list berisi alamat callback (hex) — kosong bila tidak ada/gagal.
func peTLSCallbacks(pf *pe.File, f *os.File) []string {
	var dir pe.DataDirectory
	switch oh := pf.OptionalHeader.(type) {
	case *pe.OptionalHeader64:
		dir = oh.DataDirectory[9]
	case *pe.OptionalHeader32:
		dir = oh.DataDirectory[9]
	default:
		return nil
	}
	if dir.VirtualAddress == 0 || dir.Size == 0 {
		return nil
	}
	rva := dir.VirtualAddress
	off, ok := peRvaToOffset(pf, f, rva)
	if !ok {
		return nil
	}
	// IMAGE_TLS_DIRECTORY64: StartAddressOfRawData(8), EndAddressOfRawData(8),
	// AddressOfIndex(8), AddressOfCallBacks(8), Size... AddressOfCallBacks
	// di offset 24 (PE32+). Baca pointer VA, lalu baca array of pointers.
	if _, err := f.Seek(off, 0); err != nil {
		return nil
	}
	tlsDir := make([]byte, 64)
	if _, err := io.ReadFull(f, tlsDir); err != nil {
		return nil
	}
	callbacksVA := le64(tlsDir[24:32])
	if callbacksVA == 0 {
		return nil
	}
	cbOff, ok := peRvaToOffset(pf, f, uint32(callbacksVA))
	if !ok {
		return nil
	}
	if _, err := f.Seek(cbOff, 0); err != nil {
		return nil
	}
	ptrs := make([]byte, 8*32)
	n, _ := io.ReadFull(f, ptrs)
	var out []string
	for i := 0; i+8 <= n; i += 8 {
		va := le64(ptrs[i : i+8])
		if va == 0 {
			break // array null-terminated
		}
		out = append(out, fmt.Sprintf("0x%x", va))
		if len(out) >= 16 {
			break
		}
	}
	return out
}

// peRvaToOffset memetakan RVA → file offset lewat section table.
func peRvaToOffset(pf *pe.File, f *os.File, rva uint32) (int64, bool) {
	for _, s := range pf.Sections {
		if rva >= s.VirtualAddress && rva < s.VirtualAddress+maxU32(s.VirtualSize, s.Size) {
			return int64(rva - s.VirtualAddress + s.Offset), true
		}
	}
	return 0, false
}

func le64(b []byte) uint64 {
	var v uint64
	for i := 7; i >= 0; i-- {
		v = v<<8 | uint64(b[i])
	}
	return v
}

func maxU32(a, b uint32) uint32 {
	if a > b {
		return a
	}
	return b
}

func appendUnique(list []string, s string) []string {
	for _, x := range list {
		if x == s {
			return list
		}
	}
	return append(list, s)
}

func decodeFlags(v uint16, names map[uint16]string) []string {
	var out []string
	// `names` map: urutkan mask dulu, kalau tidak daftar flag pada pe.json
	// dan kolom detail berubah urutan tiap run.
	masks := make([]uint16, 0, len(names))
	for mask := range names {
		masks = append(masks, mask)
	}
	sort.Slice(masks, func(i, j int) bool { return masks[i] < masks[j] })
	for _, mask := range masks {
		if v&mask == mask {
			out = append(out, names[mask])
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
