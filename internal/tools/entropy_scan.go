package tools

// entropy_scan — peta entropy per-window + per-section dari sampel file
// (M-B, PLAN/10 §2.2). READ-ONLY: hanya membaca byte.
//
// Nilai praktisnya: region dengan entropy mendekati 8 bit/byte adalah
// kandidat terenkripsi/terkompresi (resource, payload, packer); region
// kode biasanya 5-6.5. Peta ini adalah indikator UTAMA untuk memilih
// bagian sampel yang layak dianalisis lebih dalam.

import (
	"bytes"
	"context"
	"debug/elf"
	"debug/pe"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"

	"agent1337/internal/registry"
)

// Batas runtime entropy_scan.
const (
	entropyWindowMin = 256
	entropyWindowMax = 1 << 16
	entropyWindowDef = 4096
	// entropyHigh = ambang "terenkripsi/terkompresi" (8.0 maksimum).
	entropyHigh   = 7.2
	entropyMaxWin = 1 << 18 // cap jumlah window: sampel 256MB/256B = 1M window
)

// EntropyScan membuat tool `entropy_scan`.
func EntropyScan() *registry.Tool {
	return &registry.Tool{
		Name:        "entropy_scan",
		Version:     "1.0.0",
		Category:    "binary",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Compute an entropy map of a file sample: per-window Shannon entropy (detects encrypted/compressed regions) and per-section entropy when the ELF/PE section table parses. Read-only. Pass the sample as \"att:<attachment_id>\".",
		Params: []registry.Param{
			{Name: "sample", Type: registry.ParamFile, Required: true,
				Description: "Sample file reference, \"att:<attachment_id>\""},
			{Name: "window_size", Type: registry.ParamInt, Default: int64(entropyWindowDef),
				Min: i64(entropyWindowMin), Max: i64(entropyWindowMax),
				Description: "Window size in bytes (default 4096)"},
		},
		Run: runEntropyScan,
	}
}

// entropyPoint satu titik peta entropy.
type entropyPoint struct {
	Offset  int64   `json:"offset"`
	Entropy float64 `json:"entropy"` // 0..8
	High    bool    `json:"high"`    // >= 7.2
}

// entropySection entropy satu section PE/ELF.
type entropySection struct {
	Name    string  `json:"name"`
	Offset  int64   `json:"offset"`
	Size    int64   `json:"size"`
	Entropy float64 `json:"entropy"`
	High    bool    `json:"high"`
}

// entropyReport isi artifact entropy.json.
type entropyReport struct {
	Filename     string           `json:"filename"`
	WindowSize   int              `json:"windowSize"`
	Windows      []entropyPoint   `json:"windows"`
	MaxEntropy   float64          `json:"maxEntropy"`
	MeanEntropy  float64          `json:"meanEntropy"`
	Sections     []entropySection `json:"sections,omitempty"`
	HighWindows  int              `json:"highWindows"`
	TotalWindows int              `json:"totalWindows"`
}

func runEntropyScan(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	path, _ := in.Params["sample"].(string)
	if path == "" {
		return registry.Output{}, fmt.Errorf("sample kosong — isi param sample dengan att:<id>")
	}
	win := int(intParam(in.Params, "window_size", entropyWindowDef))
	if win < entropyWindowMin || win > entropyWindowMax {
		return registry.Output{}, fmt.Errorf("window_size %d di luar rentang %d-%d", win, entropyWindowMin, entropyWindowMax)
	}

	f, err := os.Open(path)
	if err != nil {
		return registry.Output{}, fmt.Errorf("buka sampel: %w", err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return registry.Output{}, err
	}
	name := filepath.Base(path)
	ev.Log("info", fmt.Sprintf("entropy map %s (window=%d)", name, win))

	rep := entropyReport{Filename: name, WindowSize: win, Windows: []entropyPoint{}}

	// Per-window scan (non-overlapping). Pakai Seek agar tetap cepat.
	buf := make([]byte, win)
	var sum float64
	for off := int64(0); off < st.Size(); off += int64(win) {
		if err := ctx.Err(); err != nil {
			return registry.Output{}, fmt.Errorf("dibatalkan")
		}
		if len(rep.Windows) >= entropyMaxWin {
			ev.Log("warn", fmt.Sprintf("window cap %d tercapai — sisa sampel tidak dipetakan", entropyMaxWin))
			break
		}
		if _, err := f.Seek(off, io.SeekStart); err != nil {
			return registry.Output{}, err
		}
		n, err := io.ReadFull(f, buf)
		if err == io.ErrUnexpectedEOF || err == io.EOF {
			if n == 0 {
				break
			}
		} else if err != nil {
			return registry.Output{}, err
		}
		e, err := shannonEntropy(bytes.NewReader(buf[:n])) // reuse: 0..8
		if err != nil {
			return registry.Output{}, err
		}
		e = round3(e)
		p := entropyPoint{Offset: off, Entropy: e, High: e >= entropyHigh}
		rep.Windows = append(rep.Windows, p)
		rep.TotalWindows++
		sum += e
		if p.High {
			rep.HighWindows++
			if e > rep.MaxEntropy {
				rep.MaxEntropy = e
			}
		}
		if (rep.TotalWindows-1)%4096 == 0 {
			ev.Progress(0, 0)
		}
	}
	if rep.TotalWindows > 0 {
		rep.MeanEntropy = round3(sum / float64(rep.TotalWindows))
	}

	// Per-section bila ELF/PE section table parse-able.
	rep.Sections = scanSectionEntropy(path, f)

	if b, err := json.MarshalIndent(rep, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "entropy.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	ev.Counter("windows_total", int64(rep.TotalWindows))
	ev.Counter("windows_high", int64(rep.HighWindows))
	ev.Counter("entropy_max_milli", int64(rep.MaxEntropy*1000))

	rows := []registry.Row{
		{Target: name, State: "entropy_map",
			Detail: fmt.Sprintf("windows=%d high=%d mean=%.3f", rep.TotalWindows, rep.HighWindows, rep.MeanEntropy)},
	}
	// Section entropy tinggi adalah temuan paling actionable.
	for _, s := range highestEntropySections(rep.Sections, 3) {
		if !s.High {
			continue
		}
		rows = append(rows, registry.Row{Target: s.Name, State: "high_entropy_section",
			Detail: fmt.Sprintf("%.3f @offset=%d size=%d — kandidat terenkripsi/terkompresi", s.Entropy, s.Offset, s.Size)})
	}

	notes := []string{"read-only: sampel tidak dieksekusi"}
	if rep.HighWindows > 0 {
		notes = append(notes, fmt.Sprintf("%d window entropy >= %.1f — cocok dengan crypto_identify untuk deteksi algoritma", rep.HighWindows, entropyHigh))
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "entropy_scan", Status: "ok",
			Counters: map[string]int64{
				"windows_total":     int64(rep.TotalWindows),
				"windows_high":      int64(rep.HighWindows),
				"entropy_max_milli": int64(rep.MaxEntropy * 1000),
			},
			Samples: []string{fmt.Sprintf("mean=%.3f max=%.3f high_windows=%d/%d",
				rep.MeanEntropy, rep.MaxEntropy, rep.HighWindows, rep.TotalWindows)},
			Notes: notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "entropy.json", Kind: "json"}},
	}, nil
}

// scanSectionEntropy mencoba membaca section table ELF lalu PE; bila file
// bukan keduanya, kembalikan nil.
func scanSectionEntropy(path string, f *os.File) []entropySection {
	if ef, err := elf.NewFile(f); err == nil {
		defer ef.Close()
		out := []entropySection{}
		for _, s := range ef.Sections {
			if s.Type == elf.SHT_NOBITS {
				continue // .bss: tidak ada byte di file
			}
			e, err := sectionEntropy(s.Open(), int64(s.Size))
			if err != nil {
				continue
			}
			out = append(out, entropySection{Name: s.Name, Offset: int64(s.Offset),
				Size: int64(s.Size), Entropy: e, High: e >= entropyHigh})
		}
		return out
	}
	if pf, err := pe.NewFile(f); err == nil {
		defer pf.Close()
		out := []entropySection{}
		for _, s := range pf.Sections {
			e, err := sectionEntropy(s.Open(), int64(s.Size))
			if err != nil {
				continue
			}
			out = append(out, entropySection{Name: s.Name, Offset: int64(s.Offset),
				Size: int64(s.Size), Entropy: e, High: e >= entropyHigh})
		}
		return out
	}
	return nil
}

func sectionEntropy(r io.Reader, size int64) (float64, error) {
	if size <= 0 {
		return 0, fmt.Errorf("section kosong")
	}
	e, err := shannonEntropy(io.LimitReader(r, sampleMaxRead))
	if err != nil {
		return 0, err
	}
	return round3(e), nil
}

// highestEntropySections mengurutkan section berdasarkan entropy desc.
func highestEntropySections(ss []entropySection, n int) []entropySection {
	out := append([]entropySection{}, ss...)
	sort.Slice(out, func(i, j int) bool { return out[i].Entropy > out[j].Entropy })
	if len(out) > n {
		out = out[:n]
	}
	return out
}

func round3(f float64) float64 {
	v, _ := strconv.ParseFloat(fmt.Sprintf("%.3f", f), 64)
	return v
}
