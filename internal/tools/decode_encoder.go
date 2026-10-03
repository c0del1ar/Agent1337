package tools

// decode_encoder — deteksi + decode encoding umum, multi-layer (M-E,
// PLAN/10 §2.4). READ-ONLY. Untuk payload phishing/malware-script yang
// di-obfuscate bertingkat (base64(hex(rot13(x))) dkk.).
//
// Auto-detect per layer: base64 → hex → rot13 → URL-encoding, maks
// maxLayers; hasil tiap layer dicatat (scheme + preview). Content biner
// tidak ditampilkan penuh — preview hex.

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"agent1337/internal/registry"
)

const decodeMaxLayers = 8

// DecodeEncoder membuat tool `decode_encoder`.
func DecodeEncoder() *registry.Tool {
	return &registry.Tool{
		Name:        "decode_encoder",
		Version:     "1.0.0",
		Category:    "analysis",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Detect and decode common encodings layer by layer (base64, hex, rot13, URL-encoding — up to 8 layers) from text or a sample file, showing each layer's scheme. Read-only; the decoded output is never executed.",
		Params: []registry.Param{
			{Name: "text", Type: registry.ParamString, Default: "",
				Description: "Text to decode (e.g. a suspicious string); overrides sample"},
			{Name: "sample", Type: registry.ParamFile, Default: "",
				Description: "Optional sample file, \"att:<attachment_id>\" — first 64KB used"},
		},
		Run: runDecodeEncoder,
	}
}

type decodeLayer struct {
	Layer   int    `json:"layer"`
	Scheme  string `json:"scheme"`
	Preview string `json:"preview"`
}

func runDecodeEncoder(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	text := strings.TrimSpace(strParam(in.Params, "text", ""))
	if text == "" {
		if sample := strings.TrimSpace(strParam(in.Params, "sample", "")); sample != "" {
			b, err := os.ReadFile(sample)
			if err != nil {
				return registry.Output{}, fmt.Errorf("baca sampel: %w", err)
			}
			if len(b) > 64*1024 {
				b = b[:64*1024]
			}
			text = strings.TrimSpace(string(b))
		}
	}
	if text == "" {
		return registry.Output{}, fmt.Errorf("isi param text atau sample")
	}
	if len(text) > 1<<20 {
		text = text[:1<<20]
	}
	ev.Log("info", fmt.Sprintf("decode: %d chars input", len(text)))

	current := text
	layers := []decodeLayer{}
	for i := 0; i < decodeMaxLayers; i++ {
		if err := ctx.Err(); err != nil {
			return registry.Output{}, fmt.Errorf("dibatalkan")
		}
		scheme, decoded, ok := decodeOneLayer(current)
		if !ok || decoded == current {
			break
		}
		current = decoded
		layers = append(layers, decodeLayer{Layer: i + 1, Scheme: scheme, Preview: preview(current)})
	}
	final := current
	isBinary := strings.ContainsRune(final, 0)

	if b, err := json.MarshalIndent(map[string]any{
		"inputLen": len(text), "layers": layers,
		"finalPreview": preview(final), "binary": isBinary,
	}, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "decode.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	ev.Counter("layers", int64(len(layers)))

	samples := make([]string, 0, len(layers))
	for _, l := range layers {
		samples = append(samples, fmt.Sprintf("layer %d: %s", l.Layer, l.Scheme))
	}
	notes := []string{"read-only: hasil decode TIDAK dieksekusi"}
	if len(layers) == 0 {
		notes = append(notes, "tidak ada encoding dikenali — input sudah plaintext atau format tidak didukung")
	}
	if isBinary {
		notes = append(notes, "hasil akhir mengandung byte biner — preview hex di artifact")
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "decode_encoder", Status: "ok",
			Counters: map[string]int64{"layers": int64(len(layers))},
			Samples:  samples,
			Notes:    append(notes, "final: "+preview(final)),
		},
		Artifacts: []registry.ArtifactRef{{Name: "decode.json", Kind: "json"}},
	}, nil
}

// decodeOneLayer mendeteksi & mendekode SATU layer; ok=false bila bukan
// encoding yang dikenali.
func decodeOneLayer(s string) (scheme string, out string, ok bool) {
	trimmed := strings.TrimSpace(s)
	// Hex: char hex semua, panjang genap >= 16, DAN memuat huruf hex —
	// supaya angka biasa ("12345678") tidak false-positive.
	if len(trimmed) >= 16 && len(trimmed)%2 == 0 && containsHexLetter(trimmed) && isAllHex(trimmed) {
		if b, err := hex.DecodeString(trimmed); err == nil {
			out = string(b)
			if printableEnough(out) {
				return "hex", out, true
			}
		}
	}
	// Base64: charset cocok, panjang valid, hasil printable.
	if len(trimmed) >= 8 && isAllBase64(trimmed) {
		if b, err := base64.StdEncoding.DecodeString(trimmed); err == nil && len(b) > 0 && printableEnough(string(b)) {
			return "base64", string(b), true
		}
		if b, err := base64.URLEncoding.DecodeString(trimmed); err == nil && len(b) > 0 && printableEnough(string(b)) {
			return "base64url", string(b), true
		}
	}
	// URL-encoding: ada %XX.
	if strings.Contains(trimmed, "%") {
		if out, err := url.QueryUnescape(trimmed); err == nil && out != trimmed {
			return "url", out, true
		}
	}
	// Rot13: HEURISTIK rasio vokal — input rot13 klasik punya vokal sedikit
	// ("uryyb") dan hasil decode lebih vokal. Tanpa ini rot13 bolak-balik
	// tidak pernah berhenti (rot13 = involusi).
	if vowelRatio(trimmed) < 0.15 {
		decoded := rot13(trimmed)
		if vowelRatio(decoded) > vowelRatio(trimmed)+0.10 {
			return "rot13", decoded, true
		}
	}
	return "", s, false
}

func containsHexLetter(s string) bool {
	for _, c := range s {
		if strings.ContainsRune("abcdefABCDEF", c) {
			return true
		}
	}
	return false
}

// vowelRatio = vokal / huruf (0 bila tanpa huruf).
func vowelRatio(s string) float64 {
	letters, vowels := 0, 0
	for _, c := range s {
		switch {
		case strings.ContainsRune("aeiouAEIOU", c):
			vowels++
			letters++
		case (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z'):
			letters++
		}
	}
	if letters == 0 {
		return 0
	}
	return float64(vowels) / float64(letters)
}

func isAllHex(s string) bool {
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return false
		}
	}
	return true
}

func isAllBase64(s string) bool {
	for _, c := range strings.TrimRight(s, "=") {
		if !strings.ContainsRune("0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ+/", c) &&
			!strings.ContainsRune("0123456789abcdefghijklmnopqrstuv-", c) {
			return false
		}
	}
	return true
}

func printableEnough(s string) bool {
	if len(s) == 0 {
		return false
	}
	printable := 0
	for _, b := range []byte(s) {
		if b == '\n' || b == '\r' || b == '\t' || (b >= 0x20 && b < 0x7f) || b >= 0xa0 {
			printable++
		}
	}
	return printable*100/len(s) > 80
}

func preview(s string) string {
	if strings.ContainsRune(s, 0) {
		// biner: hex preview
		b := []byte(s)
		if len(b) > 64 {
			b = b[:64]
		}
		return hex.EncodeToString(b) + "…"
	}
	if len(s) > 256 {
		return s[:256] + "…"
	}
	return s
}
