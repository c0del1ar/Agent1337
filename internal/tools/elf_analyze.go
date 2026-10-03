package tools

// elf_analyze — analisis statis file ELF (M-B, PLAN/10 §2.2).
// READ-ONLY: parser debug/elf (stdlib). Tidak ada eksekusi.
//
// Yang dilaporkan: header (class, machine, type), section table, dynamic
// dependencies (DT_NEEDED), dynamic symbols, dan mitigasi compiler/loader:
// NX (PT_GNU_STACK tidak executable), RELRO (PT_GNU_RELRO), PIE (ET_DYN),
// stack canary (simbol __stack_chk_fail), plus Go build info bila ada.

import (
	"context"
	"debug/elf"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"agent1337/internal/registry"
)

// ELFMaxSymbols cap simbol dinamis yang dicatat.
const ELFMaxSymbols = 2000

// ELFAnalyze membuat tool `elf_analyze`.
func ELFAnalyze() *registry.Tool {
	return &registry.Tool{
		Name:        "elf_analyze",
		Version:     "1.0.0",
		Category:    "binary",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Statically analyze an ELF sample: headers, sections, dynamic dependencies, symbols, and hardening mitigations (NX, PIE, RELRO, stack canary), plus Go build info when present. Read-only; the sample is never executed. Pass it as \"att:<attachment_id>\".",
		Params: []registry.Param{
			{Name: "sample", Type: registry.ParamFile, Required: true,
				Description: "Sample file reference, \"att:<attachment_id>\""},
		},
		Run: runELFAnalyze,
	}
}

type elfSectionJSON struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Addr uint64 `json:"addr"`
	Size uint64 `json:"size"`
}

type elfReport struct {
	Filename    string           `json:"filename"`
	Class       string           `json:"class"`
	Endian      string           `json:"endian"`
	Machine     string           `json:"machine"`
	Type        string           `json:"type"`
	Entry       uint64           `json:"entry"`
	PIE         bool             `json:"pie"`
	NX          *bool            `json:"nx,omitempty"`     // PT_GNU_STACK tanpa PF_X
	Relro       string           `json:"relro,omitempty"`  // full | partial | none
	Canary      *bool            `json:"canary,omitempty"` // __stack_chk_fail
	GoBuildInfo string           `json:"goBuildInfo,omitempty"`
	Deps        []string         `json:"dependencies,omitempty"`
	Sections    []elfSectionJSON `json:"sections"`
	SymbolCount int              `json:"symbolCount"`
	Symbols     []string         `json:"symbols,omitempty"` // capped
	Notes       []string         `json:"notes,omitempty"`
}

func runELFAnalyze(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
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
	ev.Log("info", "ELF static analysis: "+name)

	ef, err := elf.NewFile(f)
	if err != nil {
		return registry.Output{}, fmt.Errorf("bukan ELF yang valid: %w", err)
	}
	defer ef.Close()

	rep := elfReport{
		Filename: name,
		Class:    elfClassString(ef.Class),
		Endian:   elfDataString(ef.Data),
		Machine:  ef.Machine.String(),
		Type:     ef.Type.String(),
		Entry:    ef.Entry,
	}
	rep.PIE = ef.Type == elf.ET_DYN

	// Mitigasi dari program headers.
	for _, p := range ef.Progs {
		switch p.Type {
		case elf.PT_GNU_STACK:
			nx := p.Flags&elf.PF_X == 0
			rep.NX = &nx
		case elf.PT_GNU_RELRO:
			rep.Relro = "partial" // full RELRO butuh BIND_NOW di DT_FLAGS
		}
	}
	if rep.Relro == "partial" {
		// DF_BIND_NOW (0x8) di DT_FLAGS = full RELRO.
		if hasDynFlag(ef, elf.DT_FLAGS, 0x8) {
			rep.Relro = "full"
		}
	}

	// Canary: simbol __stack_chk_fail di symtab/dynsym.
	var symbols []elf.Symbol
	if ss, err := ef.Symbols(); err == nil {
		symbols = ss
	} else if ds, err := ef.DynamicSymbols(); err == nil {
		symbols = ds
	}
	rep.SymbolCount = len(symbols)
	for _, s := range symbols {
		if strings.Contains(s.Name, "stack_chk") {
			yes := true
			rep.Canary = &yes
			break
		}
	}
	if rep.SymbolCount > 0 {
		sort.Slice(symbols, func(i, j int) bool { return symbols[i].Name < symbols[j].Name })
		for i, s := range symbols {
			if i >= ELFMaxSymbols {
				break
			}
			if s.Name == "" || s.Info&0xf != uint8(elf.STT_FUNC) {
				continue
			}
			rep.Symbols = append(rep.Symbols, s.Name)
		}
	}

	// Dependencies (DT_NEEDED).
	if libs, err := ef.ImportedLibraries(); err == nil {
		rep.Deps = libs
	}

	// Section table (skip NOBITS).
	for _, s := range ef.Sections {
		if s.Type == elf.SHT_NOBITS {
			continue
		}
		rep.Sections = append(rep.Sections, elfSectionJSON{
			Name: s.Name, Type: s.Type.String(), Addr: s.Addr, Size: s.Size,
		})
	}

	// Go build info (binari Go memuat versi toolchain + module).
	if v, err := goVersion(ef); err == nil && v != "" {
		rep.GoBuildInfo = v
	}

	// Catatan mitigasi.
	mit := []string{}
	if rep.PIE {
		mit = append(mit, "PIE")
	}
	if rep.NX != nil && *rep.NX {
		mit = append(mit, "NX")
	}
	if rep.Relro != "" {
		mit = append(mit, "RELRO="+rep.Relro)
	}
	if rep.Canary != nil && *rep.Canary {
		mit = append(mit, "canary")
	}
	missing := []string{}
	if !rep.PIE {
		missing = append(missing, "PIE")
	}
	if rep.NX != nil && !*rep.NX {
		missing = append(missing, "NX")
	}
	if rep.Relro == "" {
		missing = append(missing, "RELRO")
	}
	if rep.Canary != nil && !*rep.Canary {
		missing = append(missing, "canary")
	}

	if b, err := json.MarshalIndent(rep, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "elf.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	ev.Counter("sections", int64(len(rep.Sections)))
	ev.Counter("symbols", int64(rep.SymbolCount))

	rows := []registry.Row{
		{Target: name, State: rep.Type, Detail: fmt.Sprintf("%s %s %s entry=0x%x", rep.Class, rep.Machine, rep.Endian, rep.Entry)},
	}
	if len(mit) > 0 {
		rows = append(rows, registry.Row{Target: name, State: "missing_mitigation",
			Detail: "tidak ditemukan: " + strings.Join(mit, ", ")})
	}
	rows = append(rows, registry.Row{Target: name, State: "mitigations",
		Detail: "aktif: " + orNone(mit)})
	if len(rep.Deps) > 0 {
		rows = append(rows, registry.Row{Target: name, State: "dependencies",
			Detail: strings.Join(rep.Deps, ", ")})
	}

	notes := []string{"read-only: sampel tidak dieksekusi"}
	if rep.GoBuildInfo != "" {
		notes = append(notes, "binari Go: "+rep.GoBuildInfo)
	}
	if rep.SymbolCount > ELFMaxSymbols {
		notes = append(notes, fmt.Sprintf("daftar simbol dipotong pada %d", ELFMaxSymbols))
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "elf_analyze", Status: "ok",
			Counters: map[string]int64{"sections": int64(len(rep.Sections)), "symbols": int64(rep.SymbolCount)},
			Samples:  []string{fmt.Sprintf("%s: %s %s %s (PIE=%v NX=%v RELRO=%s canary=%v)", name, rep.Type, rep.Class, rep.Machine, rep.PIE, rep.NX != nil && *rep.NX, orDefault(rep.Relro, "none"), rep.Canary != nil && *rep.Canary)},
			Notes:    notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "elf.json", Kind: "json"}},
	}, nil
}

// goVersion mengekstrak versi Go dari runtime buildinfo section.
func goVersion(ef *elf.File) (string, error) {
	sec := ef.Section(".go.buildinfo")
	if sec == nil {
		return "", fmt.Errorf("tidak ada .go.buildinfo")
	}
	b := make([]byte, 64)
	if n, err := sec.ReadAt(b, 0); err != nil && n == 0 {
		return "", err
	} else {
		b = b[:n]
	}
	// Header magic 0xff Go buildinf, lalu versi string di offsets standar.
	if len(b) < 32 || b[0] != 0xff || b[1] != 0x47 || b[2] != 0x6f {
		return "", fmt.Errorf("bukan buildinfo Go")
	}
	// Format v2: ptrSize di byte 7, endian di byte 6; versi di offset 16.
	s := strings.TrimRight(string(b[16:]), "\x00")
	if s == "" || !strings.HasPrefix(s, "go") {
		return "", fmt.Errorf("versi tidak terbaca")
	}
	return s, nil
}

func elfClassString(c elf.Class) string {
	switch c {
	case elf.ELFCLASS32:
		return "32-bit"
	case elf.ELFCLASS64:
		return "64-bit"
	}
	return "unknown"
}

func elfDataString(d elf.Data) string {
	switch d {
	case elf.ELFDATA2LSB:
		return "little-endian"
	case elf.ELFDATA2MSB:
		return "big-endian"
	}
	return "unknown"
}

func hasDynFlag(ef *elf.File, tag elf.DynTag, val uint64) bool {
	vals, err := ef.DynValue(tag)
	if err != nil {
		return false
	}
	for _, v := range vals {
		if v&val != 0 {
			return true
		}
	}
	return false
}

func orNone(list []string) string {
	if len(list) == 0 {
		return "—"
	}
	return strings.Join(list, ", ")
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
