package tools

// unpack_hint — deteksi packer umum + petunjuk unpack (M-B lanjutan,
// PLAN/10 §2.2: "Detect common packers (UPX etc.) + unpack hints").
// Heuristik read-only: nama section, trailer UPX!, entropy tinggi +
// import sedikit. Sampel tidak pernah dieksekusi, tidak ada unpacking.

import (
	"bytes"
	"context"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"agent1337/internal/registry"
)

// UpHintMaxMarkers cap daftar marker yang dicatat di artifact.
const UpHintMaxMarkers = 32

// unpackHints daftar packer → petunjuk. Slice dengan struct agar urutan
// iterasi deterministik (bukan map).
var unpackHints = []struct {
	marker string // substring nama section / trailer
	packer string
	hint   string
}{
	{"UPX", "UPX", "unpack with `upx -d <file>` (your own copy, isolated lab) — never auto-run"},
	{".aspack", "ASPack", "research ASPack unpackers; run only in an isolated lab"},
	{".adata", "ASPack", "research ASPack unpackers; run only in an isolated lab"},
	{".themida", "Themida", "Themida needs custom unpacking — lab only, expect anti-debug"},
	{"WinLic.", "WinLicense", "WinLicense needs custom unpacking — lab only"},
	{"MPRESS", "MPRESS", "MPRESS: look for the original section table in memory dump"},
	{".petite", "Petite", "Petite: reconstruct imports after unpacking"},
	{".nsp0", "NSPack", "NSPack: strip first section header trick — lab analysis only"},
	{"PEC2", "PECompact", "PECompact: use the matching plugin version to unpack"},
}

type unpackMarker struct {
	Marker string `json:"marker"`
	Packer string `json:"packer"`
	Hint   string `json:"hint"`
}

type unpackReport struct {
	Filename    string         `json:"filename"`
	Format      string         `json:"format"`
	Markers     []unpackMarker `json:"markers"`
	UpxTrailer  bool           `json:"upxTrailer"`
	EntropyAvg  float64        `json:"entropyAvg"`
	ImportCount int            `json:"importCount"`
	Verdict     string         `json:"verdict"` // packed | likely_packed | no_marker
	Notes       []string       `json:"notes,omitempty"`
}

// UnpackHint membuat tool `unpack_hint`.
func UnpackHint() *registry.Tool {
	return &registry.Tool{
		Name:        "unpack_hint",
		Version:     "1.0.0",
		Category:    "binary",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Detect common packers (UPX, ASPack, Themida, MPRESS, Petite, NSPack, PECompact) from section names, UPX trailer and entropy/import heuristics; suggests unpacking approaches. Read-only; never unpacks or executes. Pass it as \"att:<attachment_id>\".",
		Params: []registry.Param{
			{Name: "sample", Type: registry.ParamFile, Required: true,
				Description: "Sample file reference, \"att:<attachment_id>\""},
		},
		Run: runUnpackHint,
	}
}

func runUnpackHint(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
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
	ev.Log("info", "packer detection: "+name)

	st, err := f.Stat()
	if err != nil {
		return registry.Output{}, err
	}
	head := make([]byte, 4<<20)
	n, _ := f.ReadAt(head, 0)
	head = head[:n]
	format, _, _, _ := sniffFormat(head, st.Size())

	rep := unpackReport{Filename: name, Format: format}

	// (1) Nama section per format.
	sectionNames := map[string]bool{} // set; output via markers slice terurut
	addMarkers := func(names []string) {
		for _, sn := range names {
			for _, h := range unpackHints {
				if strings.Contains(strings.ToLower(sn), strings.ToLower(h.marker)) ||
					strings.Contains(sn, h.marker) {
					sectionNames[h.marker] = true
				}
			}
		}
	}
	switch {
	case format == "PE/MZ":
		pf, perr := pe.NewFile(f)
		if perr == nil {
			for _, s := range pf.Sections {
				addMarkers([]string{s.Name})
			}
			if syms, serr := pf.ImportedSymbols(); serr == nil {
				rep.ImportCount = len(syms)
			}
		}
	case format == "ELF":
		ef, eerr := elf.NewFile(f)
		if eerr == nil {
			for _, s := range ef.Sections {
				addMarkers([]string{s.Name})
			}
		}
	case format == "Mach-O":
		mf, merr := macho.NewFile(f)
		if merr == nil {
			for _, s := range mf.Sections {
				addMarkers([]string{s.Name})
			}
		}
	}
	for marker := range sectionNames {
		for _, h := range unpackHints {
			if h.marker == marker {
				rep.Markers = append(rep.Markers, unpackMarker{Marker: marker, Packer: h.packer, Hint: h.hint})
			}
		}
	}
	sort.Slice(rep.Markers, func(i, j int) bool { return rep.Markers[i].Packer < rep.Markers[j].Packer })

	// (2) Trailer "UPX!" di 64KB terakhir.
	trailer := make([]byte, 64*1024)
	off := int64(0)
	if st.Size() > int64(len(trailer)) {
		off = st.Size() - int64(len(trailer))
	}
	tn, _ := f.ReadAt(trailer, off)
	trailer = trailer[:tn]
	rep.UpxTrailer = bytes.Contains(trailer, []byte("UPX!"))
	if rep.UpxTrailer && !hasMarker(rep.Markers, "UPX") {
		for _, h := range unpackHints {
			if h.marker == "UPX" {
				rep.Markers = append(rep.Markers, unpackMarker{Marker: "UPX! trailer", Packer: h.packer, Hint: h.hint})
			}
		}
	}

	// (3) Entropy kasar dari head.
	ent, _ := shannonEntropy(bytes.NewReader(head))
	rep.EntropyAvg = ent

	// (4) Heuristik: entropy tinggi + import sedikit (PE saja).
	heuristicPacked := ent > 7.0 && format == "PE/MZ" && rep.ImportCount > 0 && rep.ImportCount < 10

	if len(rep.Markers) > 0 {
		rep.Verdict = "packed"
	} else if heuristicPacked {
		rep.Verdict = "likely_packed"
	} else {
		rep.Verdict = "no_marker"
	}

	if b, err := json.MarshalIndent(rep, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "unpack_hint.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	ev.Counter("markers_found", int64(len(rep.Markers)))
	ev.Counter("entropy_avg_x100", int64(ent*100))

	ev.Row(registry.Row{Target: name, State: rep.Verdict,
		Detail: fmt.Sprintf("format=%s entropy=%.2f imports=%d markers=%d", format, ent, rep.ImportCount, len(rep.Markers))})
	for _, m := range rep.Markers {
		ev.Row(registry.Row{Target: name, State: "marker:" + m.Packer, Detail: m.Hint})
	}

	notes := []string{
		"read-only: sampel tidak dieksekusi dan tidak di-unpack otomatis",
		"petunjuk unpack ditujukan untuk sampel milik user di lingkungan lab",
	}
	if len(rep.Markers) > UpHintMaxMarkers {
		notes = append(notes, fmt.Sprintf("marker list dipotong pada %d", UpHintMaxMarkers))
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "unpack_hint", Status: "ok",
			Counters: map[string]int64{
				"markers_found":    int64(len(rep.Markers)),
				"entropy_avg_x100": int64(ent * 100),
			},
			Samples: []string{fmt.Sprintf("%s: verdict %s (%d marker, entropy %.2f)", name, rep.Verdict, len(rep.Markers), ent)},
			Notes:   notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "unpack_hint.json", Kind: "json"}},
	}, nil
}

func hasMarker(markers []unpackMarker, packer string) bool {
	for _, m := range markers {
		if m.Packer == packer {
			return true
		}
	}
	return false
}
