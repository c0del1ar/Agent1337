package tools

// macho_analyze — analisis statis Mach-O (macOS/iOS) (M-B lanjutan,
// PLAN/10 §2.2: "Headers, load commands, entitlements, code signature").
// READ-ONLY: sampel tidak pernah dieksekusi. Parser: debug/macho
// (stdlib, mesin Go matang).
//
// Yang dilaporkan: magic/tipe, CPU, file flags, load commands (khususnya
// segment + dylib + code signature + UUID), section (W+X ditandai),
// entitlements dari blob signature bila ada (best-effort).

import (
	"bytes"
	"context"
	"debug/macho"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"agent1337/internal/registry"
)

// MachoMaxCommands cap daftar load command yang dicatat di artifact.
const MachoMaxCommands = 64

// MachoMaxDylibs cap nama dylib per artifact.
const MachoMaxDylibs = 200

// MachoAnalyze membuat tool `macho_analyze`.
func MachoAnalyze() *registry.Tool {
	return &registry.Tool{
		Name:        "macho_analyze",
		Version:     "1.0.0",
		Category:    "binary",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Statically analyze a macOS Mach-O sample: magic, CPU type, file flags, load commands (segments, dylibs, UUID, code signature), sections, entitlements. Read-only; the sample is never executed. Pass it as \"att:<attachment_id>\".",
		Params: []registry.Param{
			{Name: "sample", Type: registry.ParamFile, Required: true,
				Description: "Sample file reference, \"att:<attachment_id>\""},
		},
		Run: runMachoAnalyze,
	}
}

type machoCmdJSON struct {
	Type string `json:"type"`
	Size uint32 `json:"size"`
	Info string `json:"info,omitempty"`
}

type machoSectionJSON struct {
	Name       string `json:"name"`
	SegName    string `json:"segment"`
	Size       uint64 `json:"size"`
	Writable   bool   `json:"writable"`
	Executable bool   `json:"executable"`
}

type machoReport struct {
	Filename      string             `json:"filename"`
	Magic         string             `json:"magic"`
	CPU           string             `json:"cpu"`
	Type          string             `json:"fileType"`
	Flags         []string           `json:"flags,omitempty"`
	LoadCommands  []machoCmdJSON     `json:"loadCommands"`
	Sections      []machoSectionJSON `json:"sections"`
	Dylibs        []string           `json:"dylibs,omitempty"`
	UUID          string             `json:"uuid,omitempty"`
	CodeSignature bool               `json:"codeSignature"`
	Entitlements  []string           `json:"entitlements,omitempty"`
	Notes         []string           `json:"notes,omitempty"`
}

var machoCPUNames = map[macho.Cpu]string{
	macho.Cpu386:   "x86",
	macho.CpuAmd64: "x86-64",
	macho.CpuArm:   "ARM",
	macho.CpuArm64: "ARM64",
	macho.CpuPpc:   "PowerPC",
}

var machoFlagNames = map[uint32]string{
	0x1:   "NOUNDEFS",
	0x2:   "INCRLINK",
	0x4:   "DYLDLINK",
	0x8:   "BINDATLOAD",
	0x10:  "PREBOUND",
	0x20:  "SPLIT_SEGS",
	0x100: "TWO_LEVEL",
	0x200: "PIE",
	0x400: "NO_HEAP_EXECUTION",
}

var machoCmdNames = map[macho.LoadCmd]string{
	macho.LoadCmdSegment:    "LC_SEGMENT",
	macho.LoadCmdSegment64:  "LC_SEGMENT_64",
	macho.LoadCmdSymtab:     "LC_SYMTAB",
	macho.LoadCmdDysymtab:   "LC_DYSYMTAB",
	macho.LoadCmdDylib:      "LC_LOAD_DYLIB",
	macho.LoadCmdThread:     "LC_THREAD",
	macho.LoadCmdUnixThread: "LC_UNIXTHREAD",
	macho.LoadCmdDylinker:   "LC_LOAD_DYLINKER",
	macho.LoadCmdRpath:      "LC_RPATH",
	// Konstanta tanpa nama di stdlib — angka sesuai mach-o.h.
	0x1b:       "LC_UUID",
	0x1d:       "LC_CODE_SIGNATURE",
	0x1e:       "LC_SEGMENT_SPLIT_INFO",
	0x21:       "LC_ENCRYPTION_INFO",
	0x2a:       "LC_LINKER_OPTIONS",
	0x24:       "LC_VERSION_MIN_MACOSX",
	0x25:       "LC_VERSION_MIN_IPHONEOS",
	0x28:       "LC_MAIN",
	0x2c:       "LC_DYLIB_CODE_SIGN_DRS",
	0x2e:       "LC_SOURCE_VERSION",
	0x33:       "LC_ENCRYPTION_INFO_64",
	0x80000028: "LC_DYLIB_CODE_SIGNING",
}

func machoCmdName(c macho.LoadCmd) string {
	if n, ok := machoCmdNames[c]; ok {
		return n
	}
	return fmt.Sprintf("0x%08x", c)
}

func runMachoAnalyze(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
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
	ev.Log("info", "Mach-O static analysis: "+name)

	mf, err := macho.NewFile(f)
	if err != nil {
		return registry.Output{}, fmt.Errorf("bukan Mach-O yang valid: %w", err)
	}

	rep := machoReport{Filename: name, CodeSignature: false}

	switch mf.Magic {
	case macho.Magic32:
		rep.Magic = "MachO32"
	case macho.Magic64:
		rep.Magic = "MachO64"
	default:
		rep.Magic = fmt.Sprintf("0x%08x", mf.Magic)
	}
	switch t := mf.Type; {
	case t == macho.TypeObj:
		rep.Type = "MH_OBJECT"
	case t == macho.TypeExec:
		rep.Type = "MH_EXECUTE"
	case t == macho.TypeDylib:
		rep.Type = "MH_DYLIB"
	case t == macho.TypeBundle:
		rep.Type = "MH_BUNDLE"
	default:
		rep.Type = fmt.Sprintf("0x%08x", uint32(t))
	}
	if n, ok := machoCPUNames[mf.Cpu]; ok {
		rep.CPU = n
	} else {
		rep.CPU = fmt.Sprintf("cpu=%d", mf.Cpu)
	}
	rep.Flags = decodeFlagsU32(uint32(mf.Flags), machoFlagNames)

	// Load commands — cap MachoMaxCommands. Stdlib mem-parse segmen dan
	// dylib; command lain (UUID, code signature) dibaca dari bytes mentah
	// via lc.Raw(). Writability per segmen dicatat untuk penilaian W+X
	// section (mf.Sections datar, tanpa hubungan eksplisit ke segmen).
	var wxSections []string
	segWritable := map[string]bool{}
	for _, lc := range mf.Loads {
		if len(rep.LoadCommands) >= MachoMaxCommands {
			break
		}
		raw := lc.Raw()
		if len(raw) < 8 {
			continue
		}
		cmd := macho.LoadCmd(mf.ByteOrder.Uint32(raw[0:4]))
		sz := mf.ByteOrder.Uint32(raw[4:8])
		entry := machoCmdJSON{Type: machoCmdName(cmd), Size: sz}
		switch c := lc.(type) {
		case *macho.Segment:
			entry.Info = fmt.Sprintf("%s vm=0x%x", c.Name, c.Memsz)
			segWritable[c.Name] = c.Flag&0x2 != 0 // SG_WRITE
		case *macho.Dylib:
			if len(rep.Dylibs) < MachoMaxDylibs {
				rep.Dylibs = append(rep.Dylibs, c.Name)
			}
			entry.Info = c.Name
		}
		if cmd == 0x1b && len(raw) >= 24 { // LC_UUID
			rep.UUID = hex.EncodeToString(raw[8:24])
			entry.Info = rep.UUID
		}
		if cmd == 0x1d { // LC_CODE_SIGNATURE
			rep.CodeSignature = true
		}
		rep.LoadCommands = append(rep.LoadCommands, entry)
	}
	for _, s := range mf.Sections {
		// Executable dari flag section (S_ATTR_PURE_INSTRUCTIONS /
		// S_ATTR_SOME_INSTRUCTIONS); writable dari segmen induknya.
		sec := machoSectionJSON{
			Name: s.Name, SegName: s.Seg, Size: s.Size,
			Writable:   segWritable[s.Seg],
			Executable: s.Flags&0x80000000 != 0 || s.Flags&0x400 != 0,
		}
		rep.Sections = append(rep.Sections, sec)
		if sec.Writable && sec.Executable {
			wxSections = append(wxSections, sec.Name)
		}
	}

	// Entitlements: blob LC_CODE_SIGNATURE berisi CMS — cari XML ASCI
	// di dalamnya (best-effort, tanpa verifikasi kriptografi).
	if rep.CodeSignature {
		rep.Entitlements = machoEntitlements(f)
	}

	if b, err := json.MarshalIndent(rep, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "macho.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	ev.Counter("load_commands", int64(len(rep.LoadCommands)))
	ev.Counter("sections", int64(len(rep.Sections)))
	ev.Counter("dylibs", int64(len(rep.Dylibs)))

	ev.Row(registry.Row{Target: name, State: rep.Type,
		Detail: fmt.Sprintf("%s %s flags=%v sections=%d dylibs=%d", rep.Magic, rep.CPU, rep.Flags, len(rep.Sections), len(rep.Dylibs))})
	for _, s := range wxSections {
		ev.Row(registry.Row{Target: name, State: "wx_section",
			Detail: "section writable+executable: " + s + " — mencurigakan (self-modifying?)"})
	}
	if rep.CodeSignature {
		detail := "LC_CODE_SIGNATURE ada"
		if len(rep.Entitlements) > 0 {
			detail += fmt.Sprintf(" — entitlements: %s", strings.Join(rep.Entitlements, ", "))
		} else {
			detail += " — entitlements tidak terbaca (CMS/XML best-effort)"
		}
		ev.Row(registry.Row{Target: name, State: "code_signature", Detail: detail})
	} else {
		ev.Row(registry.Row{Target: name, State: "no_code_signature",
			Detail: "tidak ada LC_CODE_SIGNATURE — tidak ditandatangani"})
	}

	notes := []string{"read-only: sampel tidak dieksekusi"}
	if len(mf.Loads) > MachoMaxCommands {
		notes = append(notes, fmt.Sprintf("daftar load command dipotong pada %d", MachoMaxCommands))
	}
	if len(rep.Dylibs) >= MachoMaxDylibs {
		notes = append(notes, fmt.Sprintf("daftar dylib dipotong pada %d", MachoMaxDylibs))
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "macho_analyze", Status: "ok",
			Counters: map[string]int64{
				"load_commands": int64(len(rep.LoadCommands)),
				"sections":      int64(len(rep.Sections)),
				"dylibs":        int64(len(rep.Dylibs)),
			},
			Samples: []string{fmt.Sprintf("%s: %s %s, %d load command, %d section, %d dylib", name, rep.Magic, rep.CPU, len(rep.LoadCommands), len(rep.Sections), len(rep.Dylibs))},
			Notes:   notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "macho.json", Kind: "json"}},
	}, nil
}

// machoEntitlements membaca ulang hingga 4MB dari file, mencari XML
// plist entitlement di dalam blob signature (stdlib tidak mengekspos
// offset blob, jadi scan ASCII "<?xml") dan mengambil <key> entitlement.
// Best-effort dan deterministik.
func machoEntitlements(f *os.File) []string {
	const capBytes = 4 << 20
	head := make([]byte, capBytes)
	n, _ := f.ReadAt(head, 0)
	head = head[:n]

	var out []string
	idx := 0
	for {
		i := bytes.Index(head[idx:], []byte("<?xml"))
		if i < 0 {
			break
		}
		start := idx + i
		end := bytes.Index(head[start:], []byte("</plist>"))
		if end < 0 {
			end = len(head) - start
		} else {
			end += len("</plist>")
		}
		xmlPart := head[start : start+end]
		for {
			k := bytes.Index(xmlPart, []byte("<key>"))
			if k < 0 {
				break
			}
			rest := xmlPart[k+len("<key>"):]
			e := bytes.Index(rest, []byte("</key>"))
			if e < 0 {
				break
			}
			key := string(rest[:e])
			if key != "" && !containsStr(out, key) {
				out = append(out, key)
			}
			xmlPart = rest[e:]
		}
		if start+end >= len(head) {
			break
		}
		idx = start + end
	}
	sort.Strings(out)
	return out
}

func containsStr(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// decodeFlagsU32 sama dengan decodeFlags (pe_analyze) tapi untuk flag
// 32-bit; diurutkan berdasarkan mask agar deterministik.
func decodeFlagsU32(v uint32, names map[uint32]string) []string {
	masks := make([]uint32, 0, len(names))
	for mask := range names {
		masks = append(masks, mask)
	}
	sort.Slice(masks, func(i, j int) bool { return masks[i] < masks[j] })
	var out []string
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
