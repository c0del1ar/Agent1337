package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

// Secret settings disimpan terenkripsi AES-256-GCM di tabel settings.
// Format nilai: "enc:v1:" + base64Raw(nonce || ciphertext).
//
// Kunci: OS keychain (go-keyring) bila tersedia; fallback ke file
// 0600 di samping database (<dir>/.agent1337.key). Nilai plaintext
// lama tetap terbaca dan disegel otomatis saat Open.
const (
	encPrefix     = "enc:v1:"
	keyringSvc    = "agent1337"
	keyringUser   = "settings-key"
	keyFileBase   = ".agent1337.key"
	secretKeySize = 32
	nonceSize     = 12
)

// IsSecretSetting melaporkan apakah key settings berisi kredensial
// sehingga wajib dienkripsi saat disimpan dan ditutup ke UI.
func IsSecretSetting(key string) bool {
	switch key {
	case "provider.api_key", "provider.custom", "mcp.servers", "programs.hackerone.token":
		return true
	}
	return strings.HasPrefix(key, "mcp.oauth.") ||
		strings.HasPrefix(key, "programs.auth.")
}

// RedactSecrets mengembalikan salinan map dengan nilai rahasia
// dikosongkan (JSON string kosong) — untuk payload UI.
func RedactSecrets(settings map[string]string) map[string]string {
	out := make(map[string]string, len(settings))
	for k, v := range settings {
		if IsSecretSetting(k) && v != "" {
			out[k] = `""`
			continue
		}
		out[k] = v
	}
	return out
}

// keyringGet/Set adalah seam test; produksi memakai go-keyring.
var (
	keyringGet = keyring.Get
	keyringSet = keyring.Set
)

func (d *DB) keyFilePath() string {
	return filepath.Join(filepath.Dir(d.path), keyFileBase)
}

// secretKey mengembalikan kunci enkripsi 32-byte, membuatnya bila
// belum ada. Urutan: cache proses → keychain (hanya non-test) →
// file 0600 di samping database.
func (d *DB) secretKey() ([]byte, error) {
	d.secretsMu.Lock()
	defer d.secretsMu.Unlock()
	if d.secretKeyCache != nil {
		return d.secretKeyCache, nil
	}
	if !testing.Testing() {
		if raw, err := keyringGet(keyringSvc, keyringUser); err == nil && raw != "" {
			key, decErr := base64.StdEncoding.DecodeString(raw)
			if decErr == nil && len(key) == secretKeySize {
				d.secretKeyCache = key
				return key, nil
			}
		}
	}
	path := d.keyFilePath()
	if raw, err := os.ReadFile(path); err == nil {
		key, decErr := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
		if decErr == nil && len(key) == secretKeySize {
			d.secretKeyCache = key
			return key, nil
		}
		return nil, fmt.Errorf("store: file kunci rahasia %s rusak", path)
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("store: baca kunci rahasia: %w", err)
	}

	key := make([]byte, secretKeySize)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("store: buat kunci rahasia: %w", err)
	}
	encoded := base64.StdEncoding.EncodeToString(key)

	if !testing.Testing() {
		if err := keyringSet(keyringSvc, keyringUser, encoded); err == nil {
			d.secretKeyCache = key
			return key, nil
		}
		// Keychain tidak tersedia → fallback ke file.
	}
	if err := writeKeyFile(path, encoded); err != nil {
		return nil, err
	}
	d.secretKeyCache = key
	return key, nil
}

func writeKeyFile(path, encoded string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if os.IsExist(err) {
			raw, rerr := os.ReadFile(path)
			if rerr == nil && strings.TrimSpace(string(raw)) == encoded {
				return nil
			}
			return fmt.Errorf("store: file kunci rahasia sudah ada tapi berbeda: %s", path)
		}
		return fmt.Errorf("store: tulis kunci rahasia: %w", err)
	}
	defer f.Close()
	if _, err := f.WriteString(encoded + "\n"); err != nil {
		return fmt.Errorf("store: tulis kunci rahasia: %w", err)
	}
	if err := f.Chmod(0o600); err != nil {
		return fmt.Errorf("store: atur izin kunci rahasia: %w", err)
	}
	return f.Sync()
}

func (d *DB) encryptSecret(plain string) (string, error) {
	key, err := d.secretKey()
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("store: cipher rahasia: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("store: gcm rahasia: %w", err)
	}
	nonce := make([]byte, nonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("store: nonce rahasia: %w", err)
	}
	sealed := gcm.Seal(nil, nonce, []byte(plain), nil)
	return encPrefix + base64.RawStdEncoding.EncodeToString(append(nonce, sealed...)), nil
}

func (d *DB) decryptSecret(stored string) (string, error) {
	if !strings.HasPrefix(stored, encPrefix) {
		return stored, nil
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(stored, encPrefix))
	if err != nil || len(raw) < nonceSize {
		return "", errors.New("store: nilai rahasia terenkripsi rusak")
	}
	key, err := d.secretKey()
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("store: cipher rahasia: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("store: gcm rahasia: %w", err)
	}
	plain, err := gcm.Open(nil, raw[:nonceSize], raw[nonceSize:], nil)
	if err != nil {
		return "", errors.New("store: gagal mendekripsi rahasia (kunci berbeda?)")
	}
	return string(plain), nil
}

// sealLegacySecrets mengenkripsi nilai rahasia plaintext yang tersisa
// dari versi lama. Aman dipanggil berulang (nilai enc:v1: dilewati).
func (d *DB) sealLegacySecrets() error {
	rows, err := d.Query(`SELECT key, value FROM settings`)
	if err != nil {
		return fmt.Errorf("store: baca settings untuk sealing: %w", err)
	}
	type kv struct{ k, v string }
	var pending []kv
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			rows.Close()
			return err
		}
		if IsSecretSetting(k) && v != "" && !strings.HasPrefix(v, encPrefix) {
			pending = append(pending, kv{k, v})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if len(pending) == 0 {
		return nil
	}
	for _, item := range pending {
		enc, err := d.encryptSecret(item.v)
		if err != nil {
			return err
		}
		if _, err := d.Exec(`UPDATE settings SET value = ? WHERE key = ?`, enc, item.k); err != nil {
			return fmt.Errorf("store: seal setting %q: %w", item.k, err)
		}
	}
	return nil
}

// readSettingRaw membaca nilai tanpa dekripsi (dipakai test internal).
func (d *DB) readSettingRaw(ctx context.Context, key string) (string, error) {
	var v string
	err := d.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}
