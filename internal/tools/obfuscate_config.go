package tools

// obfuscate_config — bungkus config milik user menjadi blob terenkripsi
// AES-256-GCM + loader Go siap-tempel (M-D lanjutan, PLAN/10 §2.3:
// "Package an encrypted config (AES-GCM) + loader helper").
// Untuk kode milik user sendiri: rahasia konfigurasi tidak berdiri
// sebagai plaintext literal di source. READ-ONLY terhadap input; output
// ditulis ke workdir task (artifact), tidak pernah dieksekusi.

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"agent1337/internal/registry"
)

// ObfConfigMagic penanda blob: "A13CFG1\0".
var obfConfigMagic = []byte{0x41, 0x31, 0x33, 0x43, 0x46, 0x47, 0x31, 0x00}

const (
	obfConfigKDFIter  = 200_000
	obfConfigSaltLen  = 16
	obfConfigNonceLen = 12
)

// ObfuscateConfig membuat tool `obfuscate_config`.
func ObfuscateConfig() *registry.Tool {
	return &registry.Tool{
		Name:        "obfuscate_config",
		Version:     "1.0.0",
		Category:    "hardening",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskLow,
		InputKind:   registry.InputFile,
		Description: "Package your own config file into an AES-256-GCM encrypted blob (PBKDF2-SHA256 key derivation) plus a paste-ready Go loader source. For your own code — the config no longer sits as plaintext next to the binary. Read-only; the blob is never executed. Pass the config as \"att:<attachment_id>\".",
		Params: []registry.Param{
			{Name: "config", Type: registry.ParamFile, Required: true,
				Description: "Config file reference, \"att:<attachment_id>\""},
			{Name: "password", Type: registry.ParamString, Required: true,
				Description: "Passphrase for the config — kept out of logs and the audit trail"},
		},
		Run: runObfuscateConfig,
	}
}

type obfConfigReport struct {
	Filename       string   `json:"filename"`
	PlainSize      int      `json:"plainSize"`
	PlainSHA256    string   `json:"plainSha256"`
	BlobSize       int      `json:"blobSize"`
	BlobSHA256     string   `json:"blobSha256"`
	KDF            string   `json:"kdf"`
	Iterations     int      `json:"iterations"`
	LoaderArtifact string   `json:"loaderArtifact"`
	Notes          []string `json:"notes,omitempty"`
}

func runObfuscateConfig(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	path, _ := in.Params["config"].(string)
	if path == "" {
		return registry.Output{}, fmt.Errorf("config kosong — isi param config dengan att:<id>")
	}
	password, _ := in.Params["password"].(string)
	if password == "" {
		return registry.Output{}, fmt.Errorf("password kosong — passphrase wajib untuk enkripsi")
	}
	plain, err := os.ReadFile(path)
	if err != nil {
		return registry.Output{}, fmt.Errorf("baca config: %w", err)
	}
	name := filepath.Base(path)
	ev.Log("info", "obfuscate_config: "+name)

	// KDF: PBKDF2-HMAC-SHA256, salt acak per blob.
	salt := make([]byte, obfConfigSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return registry.Output{}, fmt.Errorf("salt: %w", err)
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, obfConfigKDFIter, 32)
	if err != nil {
		return registry.Output{}, fmt.Errorf("kdf: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return registry.Output{}, fmt.Errorf("aes: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return registry.Output{}, fmt.Errorf("gcm: %w", err)
	}
	nonce := make([]byte, obfConfigNonceLen)
	if _, err := rand.Read(nonce); err != nil {
		return registry.Output{}, fmt.Errorf("nonce: %w", err)
	}
	sealed := gcm.Seal(nil, nonce, plain, nil)

	// Layout blob: MAGIC(8) | salt(16) | nonce(12) | ciphertext.
	blob := make([]byte, 0, len(obfConfigMagic)+len(salt)+len(nonce)+len(sealed))
	blob = append(blob, obfConfigMagic...)
	blob = append(blob, salt...)
	blob = append(blob, nonce...)
	blob = append(blob, sealed...)

	blobPath := filepath.Join(in.Workdir, "config.enc")
	if err := os.WriteFile(blobPath, blob, 0o600); err != nil {
		return registry.Output{}, err
	}
	loaderSrc := obfConfigLoaderSource(name)
	loaderPath := filepath.Join(in.Workdir, "loader.go")
	if err := os.WriteFile(loaderPath, []byte(loaderSrc), 0o600); err != nil {
		return registry.Output{}, err
	}

	plainSum := sha256.Sum256(plain)
	blobSum := sha256.Sum256(blob)

	rep := obfConfigReport{
		Filename:       name,
		PlainSize:      len(plain),
		PlainSHA256:    fmt.Sprintf("%x", plainSum),
		BlobSize:       len(blob),
		BlobSHA256:     fmt.Sprintf("%x", blobSum),
		KDF:            "PBKDF2-HMAC-SHA256",
		Iterations:     obfConfigKDFIter,
		LoaderArtifact: "loader.go",
		Notes: []string{
			"password TIDAK direkam di log, artifact, maupun audit trail",
			"blob tidak bisa didekripsi tanpa passphrase — simpan terpisah dari binary",
		},
	}
	if b, err := json.MarshalIndent(rep, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "obfuscate_config.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	ev.Counter("plain_size", int64(len(plain)))
	ev.Counter("blob_size", int64(len(blob)))

	ev.Row(registry.Row{Target: name, State: "encrypted",
		Detail: fmt.Sprintf("%d → %d bytes (AES-256-GCM, PBKDF2 %d iter)", len(plain), len(blob), obfConfigKDFIter)})
	ev.Row(registry.Row{Target: name, State: "integrity",
		Detail: "plain sha256=" + rep.PlainSHA256})

	notes := []string{
		"read-only: config tidak pernah dieksekusi; loader hasilkan untuk kode milik user",
		"password tidak direkam di mana pun — simpan di tempat aman terpisah",
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "obfuscate_config", Status: "ok",
			Counters: map[string]int64{"plain_size": int64(len(plain)), "blob_size": int64(len(blob))},
			Samples:  []string{fmt.Sprintf("%s: %d → %d bytes terenkripsi (AES-256-GCM)", name, len(plain), len(blob))},
			Notes:    notes,
		},
		Artifacts: []registry.ArtifactRef{
			{Name: "config.enc", Kind: "binary"},
			{Name: "loader.go", Kind: "text"},
			{Name: "obfuscate_config.json", Kind: "json"},
		},
	}, nil
}

// obfConfigLoaderSource menghasilkan loader Go siap-tempel: embed blob
// via go:embed atau konstanta — pakai go:embed (blob terpisah, bukan
// literal raksasa di source).
func obfConfigLoaderSource(configName string) string {
	var b strings.Builder
	b.WriteString("// generated by Agent1337 obfuscate_config — decrypt your own config at runtime.\n")
	b.WriteString("// Requires: config.enc placed next to this file (go:embed).\n")
	b.WriteString("package main\n\n")
	b.WriteString("import (\n\t\"crypto/aes\"\n\t\"crypto/cipher\"\n\t\"crypto/pbkdf2\"\n\t\"crypto/sha256\"\n\t_ \"embed\"\n\t\"errors\"\n\t\"fmt\"\n)\n\n")
	b.WriteString("//go:embed config.enc\nvar blob []byte\n\n")
	b.WriteString("// loadConfig decrypts the embedded blob with the passphrase.\n")
	b.WriteString("// Supply the passphrase at runtime — NEVER hardcode it next to the blob.\n")
	b.WriteString("func loadConfig(passphrase string) ([]byte, error) {\n")
	b.WriteString("\tmagic := []byte{0x41, 0x31, 0x33, 0x43, 0x46, 0x47, 0x31, 0x00}\n")
	b.WriteString("\tif len(blob) < 8+16+12 || string(blob[:8]) != string(magic) {\n\t\treturn nil, errors.New(\"config.enc: magic tidak cocok\")\n\t}\n")
	b.WriteString("\tsalt, nonce, sealed := blob[8:24], blob[24:36], blob[36:]\n")
	b.WriteString("\tkey, err := pbkdf2.Key(sha256.New, passphrase, salt, " + fmt.Sprintf("%d", obfConfigKDFIter) + ", 32)\n")
	b.WriteString("\tif err != nil {\n\t\treturn nil, err\n\t}\n")
	b.WriteString("\tblock, err := aes.NewCipher(key)\n\tif err != nil {\n\t\treturn nil, err\n\t}\n")
	b.WriteString("\tgcm, err := cipher.NewGCM(block)\n\tif err != nil {\n\t\treturn nil, err\n\t}\n")
	b.WriteString("\tplain, err := gcm.Open(nil, nonce, sealed, nil)\n\tif err != nil {\n\t\treturn nil, fmt.Errorf(\"dekripsi gagal (passphrase salah?): %w\", err)\n\t}\n")
	b.WriteString("\treturn plain, nil\n}\n")
	b.WriteString("// config file asal: " + configName + "\n")
	return b.String()
}
