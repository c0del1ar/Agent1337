package tools

// obfuscate_go — orkestrasi garble untuk binari Go milik user (M-D,
// PLAN/10 §2.3: "Orchestrate garble (artifact + seed + hash)").
//
// Ini pengecualian yang DI-SANKSIONALKAN katalog terhadap Q9 ("external
// tools only via shell_run, no adapters"): entri katalog eksplisit
// menyebut garble, jadi tool ini adalah adapter TUNGGAL yang diizinkan —
// dengan aturan ketat:
//   - RiskLevel=high → persetujuan user via manifest gate (O-2).
//   - garble HARUS sudah terinstal di PATH; tool tidak pernah mengunduh
//     atau memasang apa pun (error jujur + petunjuk instalasi).
//   - source_dir WAJIB di dalam workspace (confineToWorkspace).
//   - Komando dibangun deterministik: `garble -seed=<seed> build -o …`.
//   - Hasil: binary ter-obfuscate (artifact kind binary) + manifest
//     (seed, sha256 asli & hasil).

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"agent1337/internal/registry"
)

// garbleBinary adalah nama binary garble yang dicari di PATH.
const garbleBinary = "garble"

// buildGarbleCmd merakit argv garble — fungsi murni supaya bisa diuji
// tanpa garble terinstal.
func buildGarbleCmd(seed, out string) []string {
	return []string{garbleBinary, "-seed=" + seed, "build", "-o", out, "./..."}
}

// ObfuscateGo membuat tool `obfuscate_go`.
func ObfuscateGo() *registry.Tool {
	return &registry.Tool{
		Name:        "obfuscate_go",
		Version:     "1.0.0",
		Category:    "hardening",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskHigh,
		InputKind:   registry.InputFile,
		MitreID:     "T1027.002",
		MitreName:   "Obfuscated Files or Information: Software Packing",
		Description: "LAB tool for YOUR OWN Go projects: build the module with garble (obfuscation + reproducible seed) and record the original/obfuscated hashes. garble must already be installed in PATH (never downloaded). Requires user approval. Pass an attached Go module folder by filename.",
		Params: []registry.Param{
			{Name: "source_dir", Type: registry.ParamFile, Required: true,
				Description: "Attached Go module folder reference by filename (e.g. \"myproject\")"},
			{Name: "seed", Type: registry.ParamString, Default: "random",
				Description: "garble -seed value (default: random; fix a seed for reproducible builds)"},
		},
		Run: runObfuscateGo,
	}
}

func runObfuscateGo(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	sourceDir := strings.TrimSpace(strParam(in.Params, "source_dir", ""))
	seed := strings.TrimSpace(strParam(in.Params, "seed", "random"))
	if sourceDir == "" {
		return registry.Output{}, fmt.Errorf("source_dir kosong — lampirkan folder modul Go lalu sebut namanya")
	}
	// Path sudah di-resolve gateway dari himpunan tertutup attachment.
	if st, err := os.Stat(sourceDir); err != nil {
		return registry.Output{}, fmt.Errorf("source_dir tidak bisa dibaca: %w", err)
	} else if !st.IsDir() {
		return registry.Output{}, fmt.Errorf("source_dir %s bukan folder", filepath.Base(sourceDir))
	}
	if seed != "random" && !validGarbleSeed(seed) {
		return registry.Output{}, fmt.Errorf("seed %q tidak valid (pakai 'random' atau hex 8/16/32 digit)", seed)
	}

	// garble harus sudah ada: TIDAK pernah diunduh/dipasang oleh tool.
	garblePath, err := exec.LookPath(garbleBinary)
	if err != nil {
		return registry.Output{}, fmt.Errorf(
			"garble tidak ditemukan di PATH — instal manual: go install mvdan.cc/garble@latest (tool ini tidak pernah mengunduh apa pun)")
	}
	ev.Log("info", "garble: "+garblePath)

	outPath := filepath.Join(in.Workdir, "obfuscated.bin")
	argv := buildGarbleCmd(seed, outPath)

	// Hitung hash "original": build tanpa garble dulu (go build) untuk
	// perbandingan — bila go build gagal, lanjut tanpa baseline.
	origHash := ""
	origPath := filepath.Join(in.Workdir, "original.bin")
	origCmd := exec.CommandContext(ctx, "go", "build", "-o", origPath, "./...")
	origCmd.Dir = sourceDir
	if ob, err := origCmd.CombinedOutput(); err == nil {
		if h := fileSHA256(origPath); h != "" {
			origHash = h
		}
	} else {
		ev.Log("warn", "baseline go build gagal: "+strings.TrimSpace(string(ob))[:min(200, len(strings.TrimSpace(string(ob))))])
	}

	ev.Log("info", "menjalankan: "+strings.Join(argv, " "))
	started := time.Now()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = sourceDir
	outBytes, runErr := cmd.CombinedOutput()
	duration := time.Since(started)
	for _, line := range strings.Split(strings.TrimSpace(string(outBytes)), "\n") {
		if line != "" {
			ev.Log("info", line)
		}
	}
	if runErr != nil {
		return registry.Output{}, fmt.Errorf("garble build gagal (exit): %w", runErr)
	}
	fi, err := os.Stat(outPath)
	if err != nil {
		return registry.Output{}, fmt.Errorf("garble tidak menghasilkan output: %w", err)
	}
	obfHash := fileSHA256(outPath)

	manifest := map[string]any{
		"sourceDir":      sourceDir,
		"seed":           seed,
		"garbleVersion":  garbleVersion(garblePath),
		"obfuscated":     map[string]any{"path": outPath, "size": fi.Size(), "sha256": obfHash},
		"originalSha256": origHash, // kosong bila baseline build gagal
		"durationMs":     duration.Milliseconds(),
		"builtAt":        time.Now().UTC().Format(time.RFC3339),
	}
	if b, err := json.MarshalIndent(manifest, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "garble_manifest.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	ev.Counter("output_bytes", fi.Size())

	ev.Row(registry.Row{Target: "obfuscated", State: "built",
		Detail: fmt.Sprintf("%d bytes sha256=%s seed=%s", fi.Size(), shortHash(obfHash), seed)})
	if origHash != "" && origHash != obfHash {
		ev.Row(registry.Row{Target: "hash_change", State: "pass",
			Detail: fmt.Sprintf("original=%s → obfuscated=%s", shortHash(origHash), shortHash(obfHash))})
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "obfuscate_go", Status: "ok",
			Counters: map[string]int64{"output_bytes": fi.Size(), "duration_ms": duration.Milliseconds()},
			Samples:  []string{fmt.Sprintf("garble build selesai (%d bytes) seed=%s", fi.Size(), seed)},
			Notes: []string{
				"hasil: obfuscated.bin (artifact binary) + garble_manifest.json (seed + hash asli & hasil)",
				"lab tool: hanya untuk proyek Go milik user",
			},
		},
		Artifacts: []registry.ArtifactRef{
			{Name: "obfuscated.bin", Kind: "binary", SizeBytes: fi.Size()},
			{Name: "garble_manifest.json", Kind: "json"},
		},
	}, nil
}

func validGarbleSeed(seed string) bool {
	for _, n := range []int{8, 16, 32, 64} {
		if len(seed) == n {
			for _, c := range seed {
				ok := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
				if !ok {
					return false
				}
			}
			return true
		}
	}
	return false
}

func fileSHA256(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func garbleVersion(path string) string {
	out, err := exec.Command(path, "--version").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
