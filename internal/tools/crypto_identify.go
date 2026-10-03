package tools

// crypto_identify — deteksi algoritma kriptografi dari konstanta/tabel
// yang tertanam di sampel (M-B, PLAN/10 §2.2). READ-ONLY.
//
// Prinsip: implementasi kripto (terutama yang di-hardcode/obfuscated)
// hampir selalu membawa konstanta khas — S-box AES, init vector MD5/SHA,
// tabel CRC32, P-array Blowfish, OID RSA/EC di struktur DER. Mencari
// byte-sequence ini di file jauh lebih murah dan lebih andal daripada
// menebak dari entropy saja.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"agent1337/internal/registry"
)

// CryptoIdentify membuat tool `crypto_identify`.
func CryptoIdentify() *registry.Tool {
	return &registry.Tool{
		Name:        "crypto_identify",
		Version:     "1.0.0",
		Category:    "binary",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Detect cryptographic algorithms in a file sample from embedded constants and tables: AES S-box, MD5/SHA-1/SHA-256 init constants, SHA-256 K-table, CRC-32 table, Blowfish P-array, RSA/EC DER OIDs. Read-only. Pass the sample as \"att:<attachment_id>\".",
		Params: []registry.Param{
			{Name: "sample", Type: registry.ParamFile, Required: true,
				Description: "Sample file reference, \"att:<attachment_id>\""},
		},
		Run: runCryptoIdentify,
	}
}

// cryptoSignature satu signature yang dicari di byte sampel.
type cryptoSignature struct {
	Algorithm string
	What      string
	Pattern   []byte
	// Ambang kecocokan byte (pattern panjang; 32 byte pertama cukup unik).
}

// cryptoSignatures — potongan byte yang cukup unik untuk identifikasi.
// Dipilih jadi konstanta paket agar bisa diuji langsung.
var cryptoSignatures = []cryptoSignature{
	{
		// AES S-box (FIPS-197): 63 7c 77 7b f2 6b 6f c5 ...
		Algorithm: "AES", What: "S-box",
		Pattern: []byte{0x63, 0x7c, 0x77, 0x7b, 0xf2, 0x6b, 0x6f, 0xc5, 0x30, 0x01, 0x67, 0x2b, 0xfe, 0xd7, 0xab, 0x76},
	},
	{
		// AES inverse S-box: 52 09 6a d5 30 36 a5 38 ...
		Algorithm: "AES", What: "inverse S-box",
		Pattern: []byte{0x52, 0x09, 0x6a, 0xd5, 0x30, 0x36, 0xa5, 0x38, 0xbf, 0x40, 0xa3, 0x9e, 0x81, 0xf3, 0xd7, 0xfb},
	},
	{
		// MD5/SHA-1 init state (little-endian): 67452301 efcdab89 98badcfe 10325476.
		Algorithm: "MD5/SHA-1", What: "init state (le)",
		Pattern: []byte{0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef, 0xfe, 0xdc, 0xba, 0x98, 0x76, 0x54, 0x32, 0x10},
	},
	{
		// SHA-256 K-table awal (big-endian): 428a2f98 71374491 b5c0fbcf e9b5dba5.
		Algorithm: "SHA-256", What: "K constants (be)",
		Pattern: []byte{0x42, 0x8a, 0x2f, 0x98, 0x71, 0x37, 0x44, 0x91, 0xb5, 0xc0, 0xfb, 0xcf, 0xe9, 0xb5, 0xdb, 0xa5},
	},
	{
		// SHA-512 K-table awal (big-endian): 428a2f98d728ae22 ...
		Algorithm: "SHA-512", What: "K constants (be)",
		Pattern: []byte{0x42, 0x8a, 0x2f, 0x98, 0xd7, 0x28, 0xae, 0x22, 0x71, 0x37, 0x44, 0x91, 0x23, 0xef, 0x65, 0xcd},
	},
	{
		// Blowfish P-array awal: 243f6a88 85a308d3 13198a2e 03707344.
		Algorithm: "Blowfish", What: "P-array (be)",
		Pattern: []byte{0x24, 0x3f, 0x6a, 0x88, 0x85, 0xa3, 0x08, 0xd3, 0x13, 0x19, 0x8a, 0x2e, 0x03, 0x70, 0x73, 0x44},
	},
	{
		// CRC-32 IEEE tabel mulai: 00000000 77073096 ee0e612c 990951ba.
		Algorithm: "CRC-32", What: "IEEE table",
		Pattern: []byte{0x00, 0x00, 0x00, 0x00, 0x96, 0x30, 0x07, 0x77, 0x2c, 0x61, 0x0e, 0xee, 0xba, 0x51, 0x09, 0x99},
	},
	{
		// DER OID rsaEncryption 1.2.840.113549.1.1.1 → 2a 86 48 86 f7 0d 01 01 01.
		Algorithm: "RSA", What: "rsaEncryption OID (DER)",
		Pattern: []byte{0x2a, 0x86, 0x48, 0x86, 0xf7, 0x0d, 0x01, 0x01, 0x01},
	},
	{
		// DER OID prime256v1 1.2.840.10045.3.1.7 → 2a 86 48 ce 3d 03 01 07.
		Algorithm: "EC prime256v1", What: "OID (DER)",
		Pattern: []byte{0x2a, 0x86, 0x48, 0xce, 0x3d, 0x03, 0x01, 0x07},
	},
	{
		// Curve25519/Ed25519 base point mulai 09 (X25519) / ed25519 seed ctx.
		Algorithm: "Ed25519", What: "base point (compressed)",
		Pattern: []byte{0x58, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66},
	},
}

// cryptoHit satu kecocokan.
type cryptoHit struct {
	Algorithm string `json:"algorithm"`
	What      string `json:"what"`
	Offset    int64  `json:"offset"`
}

func runCryptoIdentify(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	path, _ := in.Params["sample"].(string)
	if path == "" {
		return registry.Output{}, fmt.Errorf("sample kosong — isi param sample dengan att:<id>")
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
	ev.Log("info", "mencari konstanta kriptografi di "+name)

	// Baca sampel ke memori dengan cap — signature scan butuh random access
	// konteks; 64MB aman untuk desktop.
	const maxScan = sampleMaxRead
	data := make([]byte, 0, min64(st.Size(), maxScan))
	buf := make([]byte, 256*1024)
	for int64(len(data)) < maxScan {
		n, err := f.Read(buf)
		data = append(data, buf[:n]...)
		if err == io.EOF || n == 0 {
			break
		}
		if err != nil {
			return registry.Output{}, err
		}
	}

	hits := []cryptoHit{}
	for _, sig := range cryptoSignatures {
		from := 0
		for {
			i := bytes.Index(data[from:], sig.Pattern)
			if i < 0 {
				break
			}
			off := int64(from + i)
			hits = append(hits, cryptoHit{Algorithm: sig.Algorithm, What: sig.What, Offset: off})
			from += i + 1
			if len(hits) >= 256 {
				break
			}
			select {
			case <-ctx.Done():
				return registry.Output{}, fmt.Errorf("dibatalkan")
			default:
			}
		}
	}

	// Dedup per (algo, what): keberadaan lebih penting daripada jumlah.
	algos := []string{}
	seen := map[string]bool{}
	for _, h := range hits {
		key := h.Algorithm + "|" + h.What
		if !seen[key] {
			seen[key] = true
			algos = append(algos, h.Algorithm+" ("+h.What+")")
		}
	}

	if b, err := json.MarshalIndent(map[string]any{
		"filename": name, "hits": hits, "algorithms": algos,
	}, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "crypto.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	ev.Counter("algorithms", int64(len(algos)))
	ev.Counter("hits", int64(len(hits)))

	rows := []registry.Row{}
	for _, a := range algos {
		rows = append(rows, registry.Row{Target: name, State: "crypto_constant", Detail: a})
	}
	notes := []string{"read-only: sampel tidak dieksekusi; deteksi dari konstanta, bukan dari perilaku"}
	if len(algos) == 0 {
		notes = append(notes, "tidak ada konstanta dikenali — bukan bukti tidak ada kripto (bisa di-obfuscate atau pakai library yang tabelnya dipecah)")
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "crypto_identify", Status: "ok",
			Counters: map[string]int64{"algorithms": int64(len(algos)), "hits": int64(len(hits))},
			Samples:  firstStrings(algos, 5),
			Notes:    notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "crypto.json", Kind: "json"}},
	}, nil
}

// firstStrings mengambil n elemen pertama sebagai salinan.
func firstStrings(list []string, n int) []string {
	if len(list) > n {
		list = list[:n]
	}
	out := make([]string, len(list))
	copy(out, list)
	return out
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}
