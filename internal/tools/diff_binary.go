package tools

// diff_binary — bandingkan dua sampel biner (M-B, PLAN/10 §2.2).
// READ-ONLY. Gunanya: "apa yang berubah antara build lama dan baru?",
// "apakah dua sampel itu keluarga?" — tanpa perlu IDA/binary diffing suite.
//
// Yang dibandingkan: format/arsitektur, ukuran, hash (sama/beda), section
// table ELF/PE (nama + ukuran), import library ELF (DT_NEEDED), dan
// jumlah import PE. Perbedaan byte-level pertama dilaporkan sebagai hint.

import (
	"context"
	"crypto/sha256"
	"debug/elf"
	"debug/pe"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"agent1337/internal/registry"
)

// DiffBinary membuat tool `diff_binary`.
func DiffBinary() *registry.Tool {
	return &registry.Tool{
		Name:        "diff_binary",
		Version:     "1.0.0",
		Category:    "binary",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Compare two binary samples: format, architecture, size, hash equality, ELF/PE section tables, dynamic dependencies (ELF) and import libraries (PE), plus the first differing byte offset. Read-only. Pass both samples as \"att:<attachment_id>\".",
		Params: []registry.Param{
			{Name: "sample", Type: registry.ParamFile, Required: true,
				Description: "First sample, \"att:<attachment_id>\""},
			{Name: "sample2", Type: registry.ParamFile, Required: true,
				Description: "Second sample, \"att:<attachment_id>\""},
		},
		Run: runDiffBinary,
	}
}

type binaryShape struct {
	Filename  string   `json:"filename"`
	Format    string   `json:"format"`
	Machine   string   `json:"machine,omitempty"`
	Size      int64    `json:"size"`
	SHA256    string   `json:"sha256"`
	Sections  []string `json:"sections,omitempty"` // name:size
	Deps      []string `json:"deps,omitempty"`     // ELF DT_NEEDED / PE libs
	ImportCnt int      `json:"importCount,omitempty"`
}

type binaryDiff struct {
	Same        bool     `json:"same"`
	Differences []string `json:"differences"`
	FirstDiff   *int64   `json:"firstDiffOffset,omitempty"`
}

func runDiffBinary(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	p1, _ := in.Params["sample"].(string)
	p2, _ := in.Params["sample2"].(string)
	if p1 == "" || p2 == "" {
		return registry.Output{}, fmt.Errorf("sample dan sample2 wajib diisi (att:<id>)")
	}
	s1, err := binaryShapeOf(p1, ev)
	if err != nil {
		return registry.Output{}, err
	}
	s2, err := binaryShapeOf(p2, ev)
	if err != nil {
		return registry.Output{}, err
	}
	ev.Log("info", fmt.Sprintf("diff %s vs %s", s1.Filename, s2.Filename))

	d := diffShapes(*s1, *s2)

	// First differing byte (bila ukuran & hash beda) — hint cepat apakah
	// perubahan kecil (patch) atau total.
	if s1.SHA256 != s2.SHA256 && s1.Size == s2.Size {
		if off, ok, ferr := firstByteDiff(p1, p2); ferr == nil && ok {
			d.FirstDiff = &off
			d.Differences = append(d.Differences, fmt.Sprintf("byte pertama berbeda di offset %d (0x%x)", off, off))
		}
	}
	d.Same = len(d.Differences) == 0

	if b, err := json.MarshalIndent(map[string]any{
		"a": s1, "b": s2, "diff": d,
	}, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "diff.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	ev.Counter("differences", int64(len(d.Differences)))

	rows := make([]registry.Row, 0, len(d.Differences))
	for _, diff := range d.Differences {
		rows = append(rows, registry.Row{Target: s1.Filename + " ↔ " + s2.Filename, State: "diff", Detail: diff})
	}
	notes := []string{"read-only: kedua sampel tidak dieksekusi"}
	if d.Same {
		notes = append(notes, "kedua sampel identik pada semua aspek yang dibandingkan")
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "diff_binary", Status: "ok",
			Counters: map[string]int64{"differences": int64(len(d.Differences))},
			Samples: []string{
				fmt.Sprintf("A: %s %s %d bytes", s1.Filename, s1.Format, s1.Size),
				fmt.Sprintf("B: %s %s %d bytes", s2.Filename, s2.Format, s2.Size),
			},
			Notes: notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "diff.json", Kind: "json"}},
	}, nil
}

// binaryShapeOf meringkas satu sampel jadi shape yang bisa dibandingkan.
func binaryShapeOf(path string, ev registry.Emitter) (*binaryShape, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("buka sampel: %w", err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	shape := &binaryShape{Filename: filepath.Base(path), Size: st.Size(), Format: "unknown"}

	// Hash streaming.
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil || n != st.Size() {
		return nil, fmt.Errorf("hash %s: %w", shape.Filename, err)
	}
	shape.SHA256 = hex.EncodeToString(h.Sum(nil))

	if _, err := f.Seek(0, 0); err != nil {
		return nil, err
	}
	if ef, err := elf.NewFile(f); err == nil {
		defer ef.Close()
		shape.Format = "ELF"
		shape.Machine = ef.Machine.String()
		for _, s := range ef.Sections {
			if s.Type == elf.SHT_NOBITS {
				continue
			}
			shape.Sections = append(shape.Sections, fmt.Sprintf("%s:%d", s.Name, s.Size))
		}
		if libs, err := ef.ImportedLibraries(); err == nil {
			shape.Deps = libs
		}
		return shape, nil
	}
	if _, err := f.Seek(0, 0); err != nil {
		return nil, err
	}
	if pf, err := pe.NewFile(f); err == nil {
		defer pf.Close()
		shape.Format = "PE"
		if m, ok := peMachineNames[pf.FileHeader.Machine]; ok {
			shape.Machine = m
		}
		for _, s := range pf.Sections {
			shape.Sections = append(shape.Sections, fmt.Sprintf("%s:%d", s.Name, s.Size))
		}
		if syms, err := pf.ImportedSymbols(); err == nil {
			shape.ImportCnt = len(syms)
			for _, sym := range syms {
				if lib, _, found := strings.Cut(sym, "!"); found {
					shape.Deps = appendUnique(shape.Deps, strings.ToLower(lib)+".dll")
				}
			}
		}
		return shape, nil
	}
	return shape, nil
}

// diffShapes membandingkan dua shape → daftar perbedaan.
func diffShapes(a, b binaryShape) binaryDiff {
	var d binaryDiff
	if a.Format != b.Format {
		d.Differences = append(d.Differences, fmt.Sprintf("format: %s vs %s", a.Format, b.Format))
	}
	if a.Machine != b.Machine {
		d.Differences = append(d.Differences, fmt.Sprintf("machine: %q vs %q", a.Machine, b.Machine))
	}
	if a.Size != b.Size {
		d.Differences = append(d.Differences, fmt.Sprintf("size: %d vs %d (delta %+d)", a.Size, b.Size, b.Size-a.Size))
	}
	if a.SHA256 != b.SHA256 {
		d.Differences = append(d.Differences, "hash: sha256 berbeda")
	}

	// Section diff berdasarkan nama.
	mA, mB := map[string]int64{}, map[string]int64{}
	for _, s := range a.Sections {
		name, size := splitSection(s)
		mA[name] = size
	}
	for _, s := range b.Sections {
		name, size := splitSection(s)
		mB[name] = size
	}
	var names []string
	for n := range mA {
		names = append(names, n)
	}
	for n := range mB {
		if _, ok := mA[n]; !ok {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		sa, inA := mA[n]
		sb, inB := mB[n]
		switch {
		case !inA:
			d.Differences = append(d.Differences, fmt.Sprintf("section hanya di B: %s (%d bytes)", n, sb))
		case !inB:
			d.Differences = append(d.Differences, fmt.Sprintf("section hanya di A: %s (%d bytes)", n, sa))
		case sa != sb:
			d.Differences = append(d.Differences, fmt.Sprintf("section %s: %d vs %d bytes", n, sa, sb))
		}
	}

	// Deps diff.
	dA, dB := map[string]bool{}, map[string]bool{}
	for _, x := range a.Deps {
		dA[x] = true
	}
	for _, x := range b.Deps {
		dB[x] = true
	}
	for _, x := range a.Deps {
		if !dB[x] {
			d.Differences = append(d.Differences, fmt.Sprintf("dependency hanya di A: %s", x))
		}
	}
	for _, x := range b.Deps {
		if !dA[x] {
			d.Differences = append(d.Differences, fmt.Sprintf("dependency hanya di B: %s", x))
		}
	}
	if a.ImportCnt != b.ImportCnt {
		d.Differences = append(d.Differences, fmt.Sprintf("import count: %d vs %d", a.ImportCnt, b.ImportCnt))
	}
	return d
}

// firstByteDiff mencari offset byte pertama yang berbeda (ukuran sama).
func firstByteDiff(p1, p2 string) (int64, bool, error) {
	f1, err := os.Open(p1)
	if err != nil {
		return 0, false, err
	}
	defer f1.Close()
	f2, err := os.Open(p2)
	if err != nil {
		return 0, false, err
	}
	defer f2.Close()

	const chunk = 64 * 1024
	b1, b2 := make([]byte, chunk), make([]byte, chunk)
	var off int64
	for {
		n1, e1 := f1.Read(b1)
		n2, e2 := f2.Read(b2)
		n := min(n1, n2)
		if i := firstUnequal(b1[:n], b2[:n]); i >= 0 {
			return off + int64(i), true, nil
		}
		off += int64(n)
		if (e1 != nil) || (e2 != nil) {
			return 0, false, nil
		}
	}
}

// firstUnequal mencari indeks pertama yang tidak sama antara dua slice.
func firstUnequal(a, b []byte) int {
	for i := range a {
		if a[i] != b[i] {
			return i
		}
	}
	return -1
}

func splitSection(s string) (string, int64) {
	i := strings.LastIndex(s, ":")
	if i < 0 {
		return s, 0
	}
	name := s[:i]
	var size int64
	fmt.Sscanf(s[i+1:], "%d", &size)
	return name, size
}
