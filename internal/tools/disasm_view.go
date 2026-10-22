package tools

// disasm_view — disassembly ringkas per-fungsi (M-B, PLAN/10 §2.2).
// READ-ONLY: mendekode byte instruksi, TIDAK pernah menjalankannya.
//
// Engine: golang.org/x/arch — x86/x86-64 lewat x86asm, ARM64 lewat
// arm64asm. Mesin Go matang, mitigasi risiko PLAN/10 §5.
//
// ARM64 memakai lebar instruksi tetap 4 byte: resync setelah word yang
// tidak bisa didekode juga 4 byte (bukan 1), supaya instruksi berikutnya
// tidak ikut bergeser. Mnemonic ditampilkan dalam sintaks GNU.
//
// Sumber "fungsi":
//   - ELF non-stripped: simbol STT_FUNC dari symtab/dynsym.
//   - ELF stripped: entry point + section .text (linear, capped).
//   - PE: entry point (AddressOfEntryPoint) via section mapping.
//
// Output: ringkasan instruksi per fungsi — cukup untuk memahami struktur
// (calls, ret, xor-clearing, push string), bukan pengganti IDA.

import (
	"context"
	"debug/elf"
	"debug/pe"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"agent1337/internal/registry"
	"golang.org/x/arch/arm64/arm64asm"
	"golang.org/x/arch/x86/x86asm"
)

// Batas runtime disasm_view: analisis desktop, bukan disassembler komersial.
const (
	disasmMaxFuncs      = 64
	disasmMaxInstrPerFn = 48
	disasmMaxBytes      = 2 << 20 // cap byte yang didekode per region
)

// DisasmView membuat tool `disasm_view`.
func DisasmView() *registry.Tool {
	return &registry.Tool{
		Name:        "disasm_view",
		Version:     "1.1.0",
		Category:    "binary",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Compact per-function disassembly of an x86/x86-64 or ARM64 ELF or PE sample (decode only, never executed). Lists functions from the symbol table (or entry point when stripped) with their first instructions. ARM64 uses fixed 4-byte instructions and GNU syntax. Read-only. Pass the sample as \"att:<attachment_id>\".",
		Params: []registry.Param{
			{Name: "sample", Type: registry.ParamFile, Required: true,
				Description: "Sample file reference, \"att:<attachment_id>\""},
			{Name: "max_funcs", Type: registry.ParamInt, Default: int64(16),
				Min: i64(1), Max: i64(disasmMaxFuncs),
				Description: "Maximum functions to disassemble (default 16)"},
			{Name: "filter", Type: registry.ParamString, Default: "",
				Description: "Optional regex to select functions by name (e.g. \"main\\.\")"},
		},
		Run: runDisasmView,
	}
}

type disasmFunc struct {
	Name  string   `json:"name"`
	Addr  uint64   `json:"addr"`
	Instr []string `json:"instructions"`
}

type disasmReport struct {
	Filename string       `json:"filename"`
	Mode     string       `json:"mode"`   // x86-64 | x86-32 | arm64
	Source   string       `json:"source"` // symtab | entrypoint
	Funcs    []disasmFunc `json:"functions"`
}

func runDisasmView(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	path, _ := in.Params["sample"].(string)
	if path == "" {
		return registry.Output{}, fmt.Errorf("sample kosong — isi param sample dengan att:<id>")
	}
	maxFuncs := int(intParam(in.Params, "max_funcs", 16))
	if maxFuncs < 1 || maxFuncs > disasmMaxFuncs {
		maxFuncs = 16
	}
	filterRaw, _ := in.Params["filter"].(string)
	var filter *regexp.Regexp
	if strings.TrimSpace(filterRaw) != "" {
		re, err := regexp.Compile(filterRaw)
		if err != nil {
			return registry.Output{}, fmt.Errorf("filter regex tidak valid: %w", err)
		}
		filter = re
	}

	f, err := os.Open(path)
	if err != nil {
		return registry.Output{}, fmt.Errorf("buka sampel: %w", err)
	}
	defer f.Close()
	name := filepath.Base(path)
	ev.Log("info", "disassembly (decode-only): "+name)

	rep := &disasmReport{Filename: name}

	// ELF dulu, lalu PE.
	if ef, err := elf.NewFile(f); err == nil {
		defer ef.Close()
		mode, merr := modeFromELF(ef)
		if merr != nil {
			return registry.Output{}, merr
		}
		rep.Mode = mode
		funcs, src := elfFunctions(ef, filter)
		if len(funcs) == 0 {
			return registry.Output{}, fmt.Errorf("tidak ada simbol fungsi atau entry point di ELF ini")
		}
		rep.Source = src
		for i, fn := range funcs {
			if i >= maxFuncs {
				break
			}
			if err := ctx.Err(); err != nil {
				return registry.Output{}, fmt.Errorf("dibatalkan")
			}
			code, err := readVaddr(ef, f, fn.addr, disasmMaxBytes)
			if err != nil || len(code) == 0 {
				continue
			}
			rep.Funcs = append(rep.Funcs, disasmFunction(fn.name, fn.addr, code, mode, disasmMaxInstrPerFn))
			ev.Progress(int64(i+1), int64(min(maxFuncs, len(funcs))))
		}
	} else if pf, perr := pe.NewFile(f); perr == nil {
		defer pf.Close()
		mode, merr := modeFromPE(pf)
		if merr != nil {
			return registry.Output{}, merr
		}
		rep.Mode = mode
		ep, merr := peEntry(pf, f)
		if merr != nil {
			return registry.Output{}, merr
		}
		rep.Source = "entrypoint"
		rep.Funcs = append(rep.Funcs, disasmFunction("entry_point", ep.addr, ep.code, mode, disasmMaxInstrPerFn))
		ev.Progress(1, 1)
	} else {
		return registry.Output{}, fmt.Errorf("bukan ELF/PE x86 yang valid: %w", perr)
	}

	if b, err := json.MarshalIndent(rep, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "disasm.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	total := 0
	for _, fn := range rep.Funcs {
		total += len(fn.Instr)
	}

	for _, fn := range rep.Funcs {
		ev.Row(registry.Row{Target: fn.Name,
			State:  fmt.Sprintf("@0x%x", fn.Addr),
			Detail: strings.Join(fn.Instr[:min(3, len(fn.Instr))], "; ")})
	}

	notes := []string{
		"decode-only: instruksi DIDEKODE, tidak pernah dieksekusi",
		"linear sweep dari awal fungsi — jump mid-instruction bisa menggeser dekode (bukan analisis data-flow)",
	}
	if rep.Mode == "arm64" {
		notes = append(notes, "ARM64: lebar instruksi tetap 4 byte, sintaks GNU; sweep berhenti di ret/b/br")
	}
	// Counter lewat emitter: finalize menimpa Summary.Counters dengan snapshot
	// emitter (taskmgr), jadi nilai Summary saja hilang di produksi.
	ev.Counter("functions", int64(len(rep.Funcs)))
	ev.Counter("instructions", int64(total))
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "disasm_view", Status: "ok",
			Counters: map[string]int64{"functions": int64(len(rep.Funcs)), "instructions": int64(total)},
			Samples:  funcNames(rep.Funcs, 5),
			Notes:    notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "disasm.json", Kind: "json"}},
	}, nil
}

type fnRef struct {
	name string
	addr uint64
}

// elfFunctions mengumpulkan fungsi dari symtab (fallback: dynsym, lalu
// entry point). Urut alamat; besar dulu supaya "yang menarik" tampil.
func elfFunctions(ef *elf.File, filter *regexp.Regexp) ([]fnRef, string) {
	var syms []elf.Symbol
	src := "symtab"
	if ss, err := ef.Symbols(); err == nil {
		syms = ss
	} else if ds, err := ef.DynamicSymbols(); err == nil {
		syms = ds
		src = "dynsym"
	}
	var out []fnRef
	for _, s := range syms {
		if s.Info&0xf != uint8(elf.STT_FUNC) || s.Value == 0 {
			continue
		}
		if filter != nil && !filter.MatchString(s.Name) {
			continue
		}
		out = append(out, fnRef{name: s.Name, addr: s.Value})
	}
	if len(out) > 0 {
		// Fungsi terbesar (by address density tidak tersedia) — urut alamat
		// supaya deterministic, tapi mulai dari entry.
		sort.Slice(out, func(i, j int) bool { return out[i].addr < out[j].addr })
		return out, src
	}
	// Stripped: entry point saja.
	if ef.Entry != 0 {
		return []fnRef{{name: "entry_point", addr: ef.Entry}}, "entrypoint"
	}
	return nil, ""
}

// disasmFunction mendekode instruksi dari code sampai max instr atau
// instruksi terminal (ret / lompat tak bersyarat).
func disasmFunction(name string, addr uint64, code []byte, mode string, maxInstr int) disasmFunc {
	if mode == "arm64" {
		return disasmARM64Function(name, addr, code, maxInstr)
	}
	return disasmX86Function(name, addr, code, mode, maxInstr)
}

func disasmX86Function(name string, addr uint64, code []byte, mode string, maxInstr int) disasmFunc {
	fn := disasmFunc{Name: name, Addr: addr, Instr: []string{}}
	pos := 0
	for len(fn.Instr) < maxInstr && pos < len(code) {
		ins, err := x86asm.Decode(code[pos:], x86ModeBits(mode))
		if err != nil {
			// byte tidak didekode: skip 1 (padding/data) — sudah dicatat di notes.
			pos++
			continue
		}
		fn.Instr = append(fn.Instr, fmt.Sprintf("0x%x: %s", addr+uint64(pos), ins.String()))
		pos += ins.Len
		if ins.Op == x86asm.RET || ins.Op == x86asm.JMP {
			break
		}
	}
	return fn
}

// disasmARM64Function melakukan linear sweep dengan lebar tetap 4 byte.
// Word yang gagal didekode dilewati 4 byte: resync 1 byte akan membuat
// semua instruksi sesudahnya salah batas.
func disasmARM64Function(name string, addr uint64, code []byte, maxInstr int) disasmFunc {
	fn := disasmFunc{Name: name, Addr: addr, Instr: []string{}}
	for pos := 0; len(fn.Instr) < maxInstr && pos+4 <= len(code); pos += 4 {
		inst, err := arm64asm.Decode(code[pos:])
		if err != nil {
			continue
		}
		fn.Instr = append(fn.Instr, fmt.Sprintf("0x%x: %s", addr+uint64(pos), arm64asm.GNUSyntax(inst)))
		if arm64Terminal(inst) {
			break
		}
	}
	return fn
}

// arm64Terminal melaporkan instruksi yang mengakhiri alur linear.
// bl/blr dan b.<cond> TIDAK mengakhiri: eksekusi berlanjut.
func arm64Terminal(inst arm64asm.Inst) bool {
	switch inst.Op {
	case arm64asm.RET, arm64asm.BR, arm64asm.ERET:
		return true
	case arm64asm.B:
		_, conditional := inst.Args[0].(arm64asm.Cond)
		return !conditional
	}
	return false
}

func modeFromELF(ef *elf.File) (string, error) {
	return modeFromELFMachine(ef.Machine, ef.Data)
}

func modeFromELFMachine(machine elf.Machine, data elf.Data) (string, error) {
	switch machine {
	case elf.EM_X86_64:
		return "x86-64", nil
	case elf.EM_386:
		return "x86-32", nil
	case elf.EM_AARCH64:
		// arm64asm hanya mendekode little-endian.
		if data != elf.ELFDATA2LSB {
			return "", fmt.Errorf("disasm_view: AArch64 big-endian belum didukung")
		}
		return "arm64", nil
	default:
		return "", fmt.Errorf("disasm_view hanya x86/x86-64/arm64 (machine=%s)", machine)
	}
}

func modeFromPE(pf *pe.File) (string, error) {
	return modeFromPEMachine(pf.FileHeader.Machine)
}

func modeFromPEMachine(machine uint16) (string, error) {
	switch machine {
	case 0x8664:
		return "x86-64", nil
	case 0x014c:
		return "x86-32", nil
	case 0xaa64:
		return "arm64", nil
	default:
		return "", fmt.Errorf("disasm_view hanya x86/x86-64/arm64 (machine=0x%04x)", machine)
	}
}

func x86ModeBits(mode string) int {
	if mode == "x86-64" {
		return 64
	}
	return 32
}

// readVaddr membaca byte file pada virtual address (via section table).
func readVaddr(ef *elf.File, f *os.File, vaddr uint64, max int) ([]byte, error) {
	for _, s := range ef.Sections {
		if s.Type == elf.SHT_NOBITS {
			continue
		}
		if vaddr >= s.Addr && vaddr < s.Addr+s.Size {
			off := int64(vaddr - s.Addr + s.Offset)
			avail := int64(s.Offset+s.Size) - off
			if avail <= 0 {
				return nil, nil
			}
			if avail > int64(max) {
				avail = int64(max)
			}
			buf := make([]byte, avail)
			if _, err := f.ReadAt(buf, off); err != nil && len(buf) == 0 {
				return nil, err
			}
			return buf, nil
		}
	}
	return nil, fmt.Errorf("vaddr 0x%x tidak ada di section mana pun", vaddr)
}

type peEntryInfo struct {
	addr uint64
	code []byte
}

// peEntry membaca byte di entry point PE (RVA → offset via section table).
func peEntry(pf *pe.File, f *os.File) (peEntryInfo, error) {
	var ep uint32
	switch oh := pf.OptionalHeader.(type) {
	case *pe.OptionalHeader64:
		ep = oh.AddressOfEntryPoint
	case *pe.OptionalHeader32:
		ep = oh.AddressOfEntryPoint
	default:
		return peEntryInfo{}, fmt.Errorf("PE tanpa optional header")
	}
	if ep == 0 {
		return peEntryInfo{}, fmt.Errorf("entry point 0")
	}
	for _, s := range pf.Sections {
		if ep >= s.VirtualAddress && ep < s.VirtualAddress+maxU32(s.VirtualSize, s.Size) {
			off := int64(ep - s.VirtualAddress + s.Offset)
			code := make([]byte, 512)
			n, err := f.ReadAt(code, off)
			if err != nil && n == 0 {
				return peEntryInfo{}, err
			}
			return peEntryInfo{addr: uint64(ep), code: code[:n]}, nil
		}
	}
	return peEntryInfo{}, fmt.Errorf("entry RVA 0x%x tidak terpetakan", ep)
}

func funcNames(funcs []disasmFunc, n int) []string {
	var out []string
	for _, fn := range funcs {
		if len(out) >= n {
			break
		}
		out = append(out, fmt.Sprintf("%s@0x%x (%d instr)", fn.Name, fn.Addr, len(fn.Instr)))
	}
	return out
}
