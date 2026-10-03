package tools

// pe_entropy_pack — "light packer" untuk BINARI MILIK USER SENDIRI (M-D,
// PLAN/10 §2.3). LAB USE — butuh persetujuan user (RiskLevel=high, gate
// manifest M-A).
//
// Batas desain yang SENGAJA (dicatat di PLAN/10 §3e):
//   - Yang dihasilkan: payload TERKOMPRESI (gzip) + manifest + STUB
//     loader berupa sumber Go siap-compile milik user. Tool TIDAK
//     menulis PE section table baru, TIDAK membuat self-executing
//     binary, dan TIDAK meng-inject ke memori.
//   - Alasannya: runtime-packer penuh adalah primitif malware dengan
//     kontra-defensif tipis; scope M-D cukup terpenuhi oleh
//     pack+stub yang transparan dan bisa diaudit oleh user sendiri.

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"agent1337/internal/registry"
)

// PackPayload membuat tool `pe_entropy_pack`.
func PackPayload() *registry.Tool {
	return &registry.Tool{
		Name:        "pe_entropy_pack",
		Version:     "1.0.0",
		Category:    "hardening",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskHigh,
		InputKind:   registry.InputFile,
		MitreID:     "T1027",
		MitreName:   "Obfuscated Files or Information",
		Description: "LAB tool for YOUR OWN binaries: compress a sample into a .pack archive (gzip+manifest with sha256) and generate a paste-ready Go extraction stub the user compiles themselves. Requires user approval (manifest high). No runtime unpacker is produced.",
		Params: []registry.Param{
			{Name: "sample", Type: registry.ParamFile, Required: true,
				Description: "Binary to pack, \"att:<attachment_id>\""},
		},
		Run: runPackPayload,
	}
}

func runPackPayload(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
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
	ev.Log("info", "packing "+name+" (milik user, lab use)")

	// Kompres ke tar.gz: manifest + payload dalam satu arsip.
	raw, err := io.ReadAll(io.LimitReader(f, 256<<20))
	if err != nil {
		return registry.Output{}, err
	}
	if len(raw) == 0 {
		return registry.Output{}, fmt.Errorf("sampel kosong")
	}
	sum := sha256.Sum256(raw)
	manifest := map[string]any{
		"filename": name,
		"size":     len(raw),
		"sha256":   hex.EncodeToString(sum[:]),
		"packedAt": time.Now().UTC().Format(time.RFC3339),
		"packedBy": "Agent1337 pe_entropy_pack 1.0.0",
	}
	mb, _ := json.MarshalIndent(manifest, "", "  ")

	var gz bytes.Buffer
	gw := gzip.NewWriter(&gz)
	tw := tar.NewWriter(gw)
	_ = tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o644, Size: int64(len(mb))})
	tw.Write(mb)
	_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(raw))})
	tw.Write(raw)
	tw.Close()
	gw.Close()

	packedPath := filepath.Join(in.Workdir, "packed.tar.gz")
	if err := os.WriteFile(packedPath, gz.Bytes(), 0o644); err != nil {
		return registry.Output{}, err
	}

	// Stub loader: sumber Go siap-compile milik user (bukan binary jadi).
	stub := loaderStub(name, hex.EncodeToString(sum[:]))
	if err := os.WriteFile(filepath.Join(in.Workdir, "loader_stub.go"), []byte(stub), 0o644); err != nil {
		return registry.Output{}, err
	}

	ev.Progress(1, 1)
	ratio := float64(gz.Len()) * 100 / float64(len(raw))
	ev.Counter("original_bytes", int64(len(raw)))
	ev.Counter("packed_bytes", int64(gz.Len()))

	packDetail := fmt.Sprintf("%d → %d bytes (%.1f%%) sha256=%s", len(raw), gz.Len(), ratio, shortHash(hex.EncodeToString(sum[:])))
	ev.Row(registry.Row{Target: name, State: "packed", Detail: packDetail})

	notes := []string{
		"lab tool untuk binari MILIK USER: hasil pack + stub loader berupa source Go yang user compile sendiri",
		"tidak ada runtime unpacker/self-executing binary yang dihasilkan (batas desain, PLAN/10 §3e)",
		"verifikasi integritas: sha256 di manifest = hash payload asli",
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "pe_entropy_pack", Status: "ok",
			Counters: map[string]int64{
				"original_bytes": int64(len(raw)), "packed_bytes": int64(gz.Len()),
			},
			Samples: []string{packDetail},
			Notes:   notes,
		},
		Artifacts: []registry.ArtifactRef{
			{Name: "packed.tar.gz", Kind: "binary", SizeBytes: int64(gz.Len())},
			{Name: "loader_stub.go", Kind: "text"},
		},
	}, nil
}

// loaderStub menghasilkan sumber Go ekstraksi yang jujur & sederhana:
// baca .pack → verifikasi sha256 → tulis ke file → exec. Di-label lab use.
func loaderStub(payloadName, wantSHA string) string {
	return `// loader_stub.go — dihasilkan Agent1337 pe_entropy_pack (LAB USE).
// Untuk binari milik Anda sendiri: compile stub ini BERSAMA packed.tar.gz
// yang Anda verifikasi sendiri (sha256 di manifest).
//
// Catatan: stub ini mengekstrak payload ke disk lalu menjalankannya —
// TIDAK ada eksekusi in-memory. Verifikasi manifest sebelum digunakan.
package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
)

const wantSHA = "` + wantSHA + `"

func main() {
	f, err := os.Open("packed.tar.gz")
	if err != nil {
		fmt.Println("packed.tar.gz tidak ditemukan:", err)
		os.Exit(1)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		fmt.Println("bukan gzip:", err)
		os.Exit(1)
	}
	tr := tar.NewReader(gz)
	var payloadName, payloadPath string
	for {
		hdr, err := tr.Next()
		if err != nil {
			break
		}
		if hdr.Name == "` + payloadName + `" {
			tmp, err := os.CreateTemp("", "packed-")
			if err != nil {
				fmt.Println("tmp:", err)
				os.Exit(1)
			}
			h := sha256.New()
			if _, err := io.Copy(io.MultiWriter(tmp, h), tr); err != nil {
				tmp.Close()
				fmt.Println("extract:", err)
				os.Exit(1)
			}
			tmp.Close()
			if got := hex.EncodeToString(h.Sum(nil)); got != wantSHA {
				os.Remove(tmp.Name())
				fmt.Println("sha256 TIDAK cocok — payload dimodifikasi; berhenti")
				os.Exit(1)
			}
			payloadName, payloadPath = hdr.Name, tmp.Name()
			break
		}
	}
	if payloadPath == "" {
		fmt.Println("payload tidak ditemukan di arsip")
		os.Exit(1)
	}
	defer os.Remove(payloadPath)
	if runtime.GOOS != "windows" {
		os.Chmod(payloadPath, 0o700)
	}
	cmd := exec.Command(payloadPath)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	_ = cmd.Run()
	_ = payloadName
}
`
}
