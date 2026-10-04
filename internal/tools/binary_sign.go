package tools

// binary_sign — tanda tangan berbasis hash + verifikasi manifest
// (M-D lanjutan, PLAN/10 §2.3: "Sign + verify (hash, manifest)").
// Bukan tanda tangan asimetris: manifest berisi hash + ukuran file,
// dipakai untuk mendeteksi perubahan binary milik user antar
// distribusi. Verifikasi = hitung ulang dan bandingkan.

import (
	"context"
	"crypto/sha1" //nolint:gosec // fingerprint manifest, bukan kripto keamanan
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agent1337/internal/registry"
)

// BinarySign membuat tool `binary_sign`.
func BinarySign() *registry.Tool {
	return &registry.Tool{
		Name:        "binary_sign",
		Version:     "1.0.0",
		Category:    "hardening",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Create or verify a hash manifest for your own binary: sign computes SHA-256/SHA-1 + size into a manifest JSON; verify recomputes and compares to detect any modification. Read-only hashing — no keys, no execution. Pass files as \"att:<attachment_id>\".",
		Params: []registry.Param{
			{Name: "sample", Type: registry.ParamFile, Required: true,
				Description: "Binary to sign or verify, \"att:<attachment_id>\""},
			{Name: "manifest", Type: registry.ParamFile, Required: false,
				Description: "Manifest JSON from a previous sign run (required for verify)"},
			{Name: "operation", Type: registry.ParamEnum,
				Enum:        []string{"sign", "verify"},
				Default:     "sign",
				Description: "sign = build manifest; verify = compare against manifest"},
		},
		Run: runBinarySign,
	}
}

type binaryManifest struct {
	Filename  string `json:"filename"`
	SizeBytes int64  `json:"sizeBytes"`
	SHA256    string `json:"sha256"`
	SHA1      string `json:"sha1"`
	SignedAt  string `json:"signedAt"`
	Tool      string `json:"tool"`
}

func runBinarySign(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	operation, _ := in.Params["operation"].(string)
	if operation == "" {
		operation = "sign"
	}
	path, _ := in.Params["sample"].(string)
	if path == "" {
		return registry.Output{}, fmt.Errorf("sample kosong — isi param sample dengan att:<id>")
	}
	name := filepath.Base(path)
	ev.Log("info", "binary_sign "+operation+": "+name)

	current, err := hashFileStreaming(path)
	if err != nil {
		return registry.Output{}, err
	}

	switch operation {
	case "sign":
		manifest := binaryManifest{
			Filename:  name,
			SizeBytes: current.Size,
			SHA256:    current.SHA256,
			SHA1:      current.SHA1,
			SignedAt:  time.Now().UTC().Format(time.RFC3339),
			Tool:      "binary_sign v1",
		}
		raw, err := json.MarshalIndent(manifest, "", "  ")
		if err != nil {
			return registry.Output{}, err
		}
		if err := os.WriteFile(filepath.Join(in.Workdir, "manifest.json"), append(raw, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}

		ev.Progress(1, 1)
		ev.Counter("size_bytes", current.Size)
		ev.Row(registry.Row{Target: name, State: "signed",
			Detail: fmt.Sprintf("sha256=%s size=%d", manifest.SHA256, manifest.SizeBytes)})

		return registry.Output{
			Summary: registry.SummarySpec{
				Tool: "binary_sign", Status: "ok",
				Counters: map[string]int64{"size_bytes": current.Size},
				Samples:  []string{fmt.Sprintf("%s: signed, sha256=%s…", name, manifest.SHA256[:16])},
				Notes:    []string{"manifest hash-based — bukan tanda tangan asimetris; distribusikan manifest bersama binary"},
			},
			Artifacts: []registry.ArtifactRef{{Name: "manifest.json", Kind: "json"}},
		}, nil

	case "verify":
		manifestPath, _ := in.Params["manifest"].(string)
		if manifestPath == "" {
			return registry.Output{}, fmt.Errorf("operasi verify membutuhkan param manifest (att:<id> dari run sign)")
		}
		raw, err := os.ReadFile(manifestPath)
		if err != nil {
			return registry.Output{}, fmt.Errorf("baca manifest: %w", err)
		}
		var expected binaryManifest
		if err := json.Unmarshal(raw, &expected); err != nil {
			return registry.Output{}, fmt.Errorf("manifest bukan JSON yang valid: %w", err)
		}

		var mismatches []string
		if expected.SHA256 != current.SHA256 {
			mismatches = append(mismatches, "sha256")
		}
		if expected.SHA1 != current.SHA1 {
			mismatches = append(mismatches, "sha1")
		}
		if expected.SizeBytes != current.Size {
			mismatches = append(mismatches, "size")
		}
		verdict := "verified"
		if len(mismatches) > 0 {
			verdict = "modified"
		}
		if b, err := json.MarshalIndent(map[string]any{
			"filename":   name,
			"verdict":    verdict,
			"mismatches": mismatches,
			"expected":   map[string]any{"sha256": expected.SHA256, "sizeBytes": expected.SizeBytes},
			"actual":     map[string]any{"sha256": current.SHA256, "sizeBytes": current.Size},
		}, "", "  "); err == nil {
			if err := os.WriteFile(filepath.Join(in.Workdir, "verify.json"), append(b, '\n'), 0o644); err != nil {
				return registry.Output{}, err
			}
		}

		ev.Progress(1, 1)
		ev.Counter("mismatches", int64(len(mismatches)))
		ev.Row(registry.Row{Target: name, State: verdict,
			Detail: "sha256=" + current.SHA256 + " vs manifest=" + expected.SHA256})
		for _, m := range mismatches {
			ev.Row(registry.Row{Target: name, State: "mismatch", Detail: m + " berbeda dari manifest"})
		}

		notes := []string{"verifikasi hash ulang — kecocokan berarti file identik dengan saat sign"}
		if verdict == "modified" {
			notes = append(notes, "FILE BERBEDA dari manifest — jangan distribusikan sebagai binary asli")
		}
		return registry.Output{
			Summary: registry.SummarySpec{
				Tool: "binary_sign", Status: "ok",
				Counters: map[string]int64{"mismatches": int64(len(mismatches))},
				Samples:  []string{fmt.Sprintf("%s: %s (sha256 cocok: %v)", name, verdict, !containsStr(mismatches, "sha256"))},
				Notes:    notes,
			},
			Artifacts: []registry.ArtifactRef{{Name: "verify.json", Kind: "json"}},
		}, nil

	default:
		return registry.Output{}, fmt.Errorf("operation %q tidak dikenal (sign|verify)", strings.TrimSpace(operation))
	}
}

type hashResult struct {
	SHA256 string
	SHA1   string
	Size   int64
}

func hashFileStreaming(path string) (hashResult, error) {
	f, err := os.Open(path)
	if err != nil {
		return hashResult{}, fmt.Errorf("buka file: %w", err)
	}
	defer f.Close()
	h256 := sha256.New()
	h1 := sha1.New()
	size, err := io.Copy(io.MultiWriter(h256, h1), f)
	if err != nil {
		return hashResult{}, fmt.Errorf("hash file: %w", err)
	}
	return hashResult{
		SHA256: fmt.Sprintf("%x", h256.Sum(nil)),
		SHA1:   fmt.Sprintf("%x", h1.Sum(nil)),
		Size:   size,
	}, nil
}
