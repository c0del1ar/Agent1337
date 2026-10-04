package tools

// decompile_hint — pemetaan pola compiler/runtime → hint struktural
// (M-E, PLAN/10 §2.2: "Compiler-pattern mapping (e.g. Go/Rust) →
// structural hints"). READ-ONLY: byte sampel discan statis, tidak ada
// eksekusi, tidak ada dekompilasi.
//
// Yang dilakukan: deteksi keluarga compiler/runtime dari marker string
// (versi "go1.", section .gopclntab, mangled name Rust/C++, runtime .NET,
// dst), lalu keluarkan hint struktural — alat eksternal mana yang relevan
// untuk langkah berikutnya (objdump/redress, rustfilt, c++filt,
// ILSpy/dnSpy). Analisis dicap 8MB; pemotongan dilaporkan jujur.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"agent1337/internal/registry"
)

// HintMaxBytes cap analisis: byte sampel yang discan dibatasi 8MB. Sisa
// file tetap tercatat (fileBytes) tapi tidak ikut discan.
const HintMaxBytes = 8 << 20

// HintMaxEvidence cap daftar marker bukti yang tampil per keluarga pada
// baris hasil (artifact tetap memuat bukti penuh).
const HintMaxEvidence = 5

// hintDensity marker berbasis frekuensi (density): token dihitung
// occurrence-nya dan dianggap cocok bila >= minCount. Dipakai untuk
// mangled name C++ yang menentukan dari JUMLAHnya, bukan keberadaan
// tunggal (satu "_ZN" nyaris bisa kebetulan).
type hintDensity struct {
	token    string
	minCount int
}

// hintFamily satu keluarga compiler/runtime: marker + hint struktural.
type hintFamily struct {
	Name    string
	Markers []string      // substring literal (dicocokkan case-insensitive)
	Density []hintDensity // marker frekuensi
	Hint    string        // hint struktural (Inggris, untuk user)
}

// embeddedHintFamilies daftar tetap (embedded). Urutan deklarasi dipakai
// saat SCAN; OUTPUT diurutkan by Name lewat sortHintFamilies — jangan
// andalkan urutan deklarasi untuk tampilan.
var embeddedHintFamilies = []hintFamily{
	{
		Name:    ".NET",
		Markers: []string{"BSJB", "mscoree", "MSVBVM"},
		Hint:    "use ILSpy/dnSpy for CIL (managed assembly; metadata tables recoverable)",
	},
	{
		Name:    "C++",
		Markers: []string{"std::"},
		Density: []hintDensity{{token: "_ZN", minCount: 3}},
		Hint:    "demangle with c++filt / __cxa demangle (Itanium ABI mangling)",
	},
	{
		Name:    "Delphi",
		Markers: []string{"TObject", "System.pas"},
		Hint:    "Delphi RTTI (TObject hierarchy) visible; try a decompiler with Delphi support (e.g. IDR)",
	},
	{
		Name:    "Go",
		Markers: []string{".gopclntab", "go.buildid", "go1.", "runtime."},
		Hint:    "symbols recoverable via .gopclntab; try objdump --syms or redress tools",
	},
	{
		Name:    "MSVC",
		Markers: []string{"??_", "__CxxFrameHandler"},
		Hint:    "MS ABI mangling; demangle with undname / llvm-undname",
	},
	{
		Name:    "Nim",
		Markers: []string{"NimMain", "nimFrame"},
		Hint:    "Nim runtime markers; expect C-like code around the NimMain entry",
	},
	{
		Name:    "Objective-C",
		Markers: []string{"OBJC_CLASS_$_", "objc_msgSend"},
		Hint:    "class/method metadata present; class-dump style tools apply",
	},
	{
		Name:    "Rust",
		Markers: []string{".rustc", "cargo/registry", "rust_begin_unwind"},
		Hint:    "mangled names follow legacy mangling; demangle via rustfilt",
	},
	{
		Name:    "Zig",
		Markers: []string{"zig_"},
		Hint:    "Zig runtime markers; check comptime-generated symbols",
	},
}

// hintHit hasil deteksi satu keluarga.
type hintHit struct {
	Family   string   `json:"family"`
	Evidence []string `json:"evidence"` // marker yang cocok, terurut
	Hint     string   `json:"hint"`
}

// hintReport isi artifact decompile_hint.json.
type hintReport struct {
	Filename        string    `json:"filename"`
	FileBytes       int64     `json:"fileBytes"`
	AnalyzedBytes   int64     `json:"analyzedBytes"`
	Truncated       bool      `json:"truncated,omitempty"`
	Families        []hintHit `json:"families,omitempty"`
	UnknownCompiler bool      `json:"unknownCompiler,omitempty"`
	Notes           []string  `json:"notes,omitempty"`
}

// DecompileHint membuat tool `decompile_hint`.
func DecompileHint() *registry.Tool {
	return &registry.Tool{
		Name:        "decompile_hint",
		Version:     "1.0.0",
		Category:    "binary",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Map compiler/runtime fingerprints in a binary sample (Go, Rust, C++, MSVC, .NET, Nim, Zig, Delphi, Objective-C) and emit structural hints for the next step (symbol recovery via .gopclntab, demangling, decompiler choice). Read-only static byte scan capped at 8MB; the sample is never executed. Pass it as \"att:<attachment_id>\".",
		Params: []registry.Param{
			{Name: "sample", Type: registry.ParamFile, Required: true,
				Description: "Binary sample, \"att:<attachment_id>\""},
		},
		Run: runDecompileHint,
	}
}

func runDecompileHint(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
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
	ev.Log("info", "compiler-pattern mapping: "+name)

	data, fileBytes, truncated, err := readCapped(f, HintMaxBytes)
	if err != nil {
		return registry.Output{}, fmt.Errorf("baca sampel: %w", err)
	}

	// Pencocokan case-insensitive: satu salinan lowercase dipakai scan,
	// bukti tetap ditampilkan dalam bentuk kanonik (deklarasi marker).
	families := scanHintFamilies(strings.ToLower(string(data)))

	markersTotal := 0
	for _, h := range families {
		markersTotal += len(h.Evidence)
	}

	rep := hintReport{
		Filename:        name,
		FileBytes:       fileBytes,
		AnalyzedBytes:   int64(len(data)),
		Truncated:       truncated,
		Families:        families,
		UnknownCompiler: len(families) == 0,
	}
	if truncated {
		rep.Notes = append(rep.Notes,
			fmt.Sprintf("analisis dipotong pada %d byte (file %d byte)", HintMaxBytes, fileBytes))
	}
	if rep.UnknownCompiler {
		rep.Notes = append(rep.Notes, "tidak ada marker compiler/runtime yang dikenali — hasil dinyatakan jujur sebagai unknown")
	}

	if b, err := json.MarshalIndent(rep, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "decompile_hint.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	ev.Counter("families_detected", int64(len(families)))
	ev.Counter("markers_total", int64(markersTotal))

	// Baris per keluarga, terurut by Name (families sudah terurut).
	for _, h := range families {
		shown, over := capEvidence(h.Evidence, HintMaxEvidence)
		detail := "markers: " + strings.Join(shown, ", ")
		if over > 0 {
			detail += fmt.Sprintf(" (+%d more)", over)
		}
		detail += " | hint: " + h.Hint
		ev.Row(registry.Row{Target: name, State: h.Family, Detail: detail})
	}
	if len(families) == 0 {
		ev.Row(registry.Row{Target: name, State: "unknown_compiler",
			Detail: "tidak ada marker compiler/runtime yang dikenali — analisis manual (strings/entropy) diperlukan"})
	}

	notes := []string{"read-only: sampel discan statis; tool ini memberi hint struktural, bukan dekompilasi"}
	if truncated {
		notes = append(notes, fmt.Sprintf("analisis dipotong pada %d byte dari %d byte file", HintMaxBytes, fileBytes))
	}
	if rep.UnknownCompiler {
		notes = append(notes, "tidak ada keluarga compiler/runtime terdeteksi — keputusan dekompilasi tidak bisa diberikan, dinyatakan jujur")
	}
	var samples []string
	for _, h := range families {
		if len(samples) >= 5 {
			break
		}
		shown, _ := capEvidence(h.Evidence, 3)
		samples = append(samples, h.Family+" ("+strings.Join(shown, ", ")+")")
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "decompile_hint", Status: "ok",
			Counters: map[string]int64{
				"families_detected": int64(len(families)),
				"markers_total":     int64(markersTotal),
			},
			Samples: samples,
			Notes:   notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "decompile_hint.json", Kind: "json"}},
	}, nil
}

// scanHintFamilies memindai data (sudah lowercase) terhadap seluruh
// keluarga marker pada urutan deklarasi tetap. Keluarga tanpa bukti
// dilewati; hasil diurutkan by Family (nama unik → total order).
func scanHintFamilies(lower string) []hintHit {
	var out []hintHit
	for _, fam := range embeddedHintFamilies {
		var evidence []string
		for _, m := range fam.Markers {
			if strings.Count(lower, strings.ToLower(m)) > 0 {
				evidence = append(evidence, m)
			}
		}
		for _, d := range fam.Density {
			if n := strings.Count(lower, strings.ToLower(d.token)); n >= d.minCount {
				evidence = append(evidence, fmt.Sprintf("%s x%d", d.token, n))
			}
		}
		if len(evidence) == 0 {
			continue
		}
		// Marker unik per keluarga → sort.Strings adalah total order.
		sort.Strings(evidence)
		out = append(out, hintHit{Family: fam.Name, Evidence: evidence, Hint: fam.Hint})
	}
	sortHintFamilies(out)
	return out
}

// sortHintFamilies urutkan keluarga by Name — nama unik dalam daftar
// embedded, jadi pengurutan total (deterministik).
func sortHintFamilies(hits []hintHit) {
	sort.Slice(hits, func(i, j int) bool { return hits[i].Family < hits[j].Family })
}

// capEvidence memotong daftar bukti (sudah terurut) ke n entri pertama;
// mengembalikan jumlah yang terpotong untuk catatan overflow.
func capEvidence(evidence []string, n int) ([]string, int) {
	if len(evidence) <= n {
		return evidence, 0
	}
	return evidence[:n], len(evidence) - n
}

// readCapped membaca maksimal capBytes byte pertama file. Return isi
// terbaca, ukuran file penuh (dari stat; dikoreksi bila EOF lebih awal),
// dan flag terpotong. Murni baca — tidak mengubah file.
func readCapped(f *os.File, capBytes int64) ([]byte, int64, bool, error) {
	st, err := f.Stat()
	if err != nil {
		return nil, 0, false, err
	}
	full := st.Size()
	buf := make([]byte, 256*1024)
	var data []byte
	var read int64
	for read < capBytes {
		want := int64(len(buf))
		if remain := capBytes - read; remain < want {
			want = remain
		}
		n, err := f.Read(buf[:want])
		data = append(data, buf[:n]...)
		read += int64(n)
		if err != nil {
			if err == io.EOF {
				return data, read, false, nil // file lebih kecil dari stat
			}
			return nil, 0, false, err
		}
		if n == 0 {
			return data, read, false, nil
		}
	}
	return data, full, full > capBytes, nil
}
