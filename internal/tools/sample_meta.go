package tools

// sample_meta — metadata aman satu sampel (M-B lanjutan, PLAN/10 §2.2:
// "Safe sample metadata (no execution)"). Hash + ukuran + format magic +
// entropy kasar + rasio nol. READ-ONLY: file hanya dibaca.

import (
	"bytes"
	"context"
	"crypto/md5"  //nolint:gosec // md5 di sini adalah fingerprint sampel, bukan kripto keamanan
	"crypto/sha1" //nolint:gosec // idem
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"agent1337/internal/registry"
)

// SampleMetaReadCap batas byte yang dibaca untuk entropy/zero-ratio.
const SampleMetaReadCap = 4 << 20

// SampleMeta membuat tool `sample_meta`.
func SampleMeta() *registry.Tool {
	return &registry.Tool{
		Name:        "sample_meta",
		Version:     "1.0.0",
		Category:    "binary",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Safe metadata for one sample: size, MD5/SHA-1/SHA-256, format via magic sniffing, average entropy, zero-byte ratio. Read-only; the sample is never executed. Pass it as \"att:<attachment_id>\".",
		Params: []registry.Param{
			{Name: "sample", Type: registry.ParamFile, Required: true,
				Description: "Sample file reference, \"att:<attachment_id>\""},
		},
		Run: runSampleMeta,
	}
}

type sampleMetaReport struct {
	Filename  string   `json:"filename"`
	SizeBytes int64    `json:"sizeBytes"`
	SHA256    string   `json:"sha256"`
	SHA1      string   `json:"sha1"`
	MD5       string   `json:"md5"`
	Format    string   `json:"format"`
	Arch      string   `json:"arch,omitempty"`
	Details   []string `json:"details,omitempty"`
	Entropy   float64  `json:"entropy"`
	ZeroRatio float64  `json:"zeroRatio"`
	Notes     []string `json:"notes,omitempty"`
}

func runSampleMeta(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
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
	ev.Log("info", "sample metadata: "+name)

	// Hash streaming — file bisa besar.
	h256 := sha256.New()
	h1 := sha1.New()
	h5 := md5.New()
	written, err := io.Copy(io.MultiWriter(h256, h1, h5), f)
	if err != nil {
		return registry.Output{}, fmt.Errorf("hash sampel: %w", err)
	}

	// Baca ulang cap byte untuk entropy + zero ratio (bytes.Reader supaya
	// helper shannonEntropy yang sudah ada bisa dipakai ulang).
	head := make([]byte, SampleMetaReadCap)
	n, _ := f.ReadAt(head, 0)
	head = head[:n]
	ent, err := shannonEntropy(bytes.NewReader(head))
	if err != nil {
		return registry.Output{}, fmt.Errorf("entropy sampel: %w", err)
	}
	zero := 0
	for _, b := range head {
		if b == 0 {
			zero++
		}
	}
	zeroRatio := 0.0
	if len(head) > 0 {
		zeroRatio = float64(zero) / float64(len(head))
	}
	format, details, arch, _ := sniffFormat(head, written)
	if format == "" {
		format = "unknown"
	}

	rep := sampleMetaReport{
		Filename:  name,
		SizeBytes: written,
		SHA256:    hex.EncodeToString(h256.Sum(nil)),
		SHA1:      hex.EncodeToString(h1.Sum(nil)),
		MD5:       hex.EncodeToString(h5.Sum(nil)),
		Format:    format,
		Arch:      arch,
		Details:   details,
		Entropy:   ent,
		ZeroRatio: zeroRatio,
		Notes:     []string{"read-only: sampel tidak dieksekusi; hash dihitung lokal, tidak ada lookup eksternal"},
	}
	if written > SampleMetaReadCap {
		rep.Notes = append(rep.Notes, fmt.Sprintf("entropy/zero-ratio dihitung dari %d byte pertama", len(head)))
	}

	if b, err := json.MarshalIndent(rep, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "sample_meta.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	ev.Counter("size_bytes", written)

	ev.Row(registry.Row{Target: name, State: rep.Format,
		Detail: fmt.Sprintf("%d bytes sha256=%s…", written, rep.SHA256[:16])})
	ev.Row(registry.Row{Target: name, State: "hashes",
		Detail: fmt.Sprintf("sha256=%s sha1=%s md5=%s", rep.SHA256, rep.SHA1, rep.MD5)})

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "sample_meta", Status: "ok",
			Counters: map[string]int64{"size_bytes": written},
			Samples:  []string{fmt.Sprintf("%s: %s, %d bytes, entropy %.2f/8.00", name, rep.Format, written, ent)},
			Notes:    rep.Notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "sample_meta.json", Kind: "json"}},
	}, nil
}
