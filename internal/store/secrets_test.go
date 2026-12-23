package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSecretsRoundTripEncryptedAtRest(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()

	const key = "provider.api_key"
	const plain = "sk-super-secret-value-123456"
	if err := d.SetSetting(ctx, key, `"`+plain+`"`); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}

	// Nilai tersimpan mentah di SQLite HARUS terenkripsi.
	raw, err := d.readSettingRaw(ctx, key)
	if err != nil {
		t.Fatalf("readSettingRaw: %v", err)
	}
	if !strings.HasPrefix(raw, encPrefix) {
		t.Fatalf("nilai rahasia tidak terenkripsi: %q", raw)
	}
	if strings.Contains(raw, plain) {
		t.Fatalf("plaintext bocor di DB: %q", raw)
	}

	// GetSetting mendekripsi transparan.
	got, ok, err := d.GetSetting(ctx, key)
	if err != nil || !ok {
		t.Fatalf("GetSetting ok=%v err=%v", ok, err)
	}
	if got != `"`+plain+`"` {
		t.Fatalf("GetSetting = %q, want %q", got, `"`+plain+`"`)
	}

	// AllSettings juga mendekripsi.
	all, err := d.AllSettings(ctx)
	if err != nil {
		t.Fatalf("AllSettings: %v", err)
	}
	if all[key] != `"`+plain+`"` {
		t.Fatalf("AllSettings[%s] = %q", key, all[key])
	}

	// RedactSecrets menutup nilai rahasia, membiarkan yang biasa.
	all["ui.theme"] = `"dark"`
	red := RedactSecrets(all)
	if red[key] != `""` {
		t.Fatalf("RedactSecrets rahasia = %q, want \"\"", red[key])
	}
	if red["ui.theme"] != `"dark"` {
		t.Fatalf("RedactSecrets non-rahasia berubah: %q", red["ui.theme"])
	}
	if all[key] != `"`+plain+`"` {
		t.Fatalf("RedactSecrets memutasi map input")
	}
}

func TestSecretsOpenSealsLegacyPlaintext(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.db")
	d, err := Open(path, nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	ctx := context.Background()
	// Tulis plaintext langsung ke tabel settings, meniru DB versi lama.
	if _, err := d.Exec(`INSERT OR REPLACE INTO settings(key, value) VALUES (?, ?)`,
		"mcp.servers", `"legacy-plain-secret"`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT OR REPLACE INTO settings(key, value) VALUES (?, ?)`,
		"ui.theme", `"dark"`); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	d2, err := Open(path, nil)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer d2.Close()

	raw, err := d2.readSettingRaw(ctx, "mcp.servers")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(raw, encPrefix) {
		t.Fatalf("legacy plaintext tidak di-seal saat Open: %q", raw)
	}
	got, ok, err := d2.GetSetting(ctx, "mcp.servers")
	if err != nil || !ok || got != `"legacy-plain-secret"` {
		t.Fatalf("GetSetting setelah seal = %q ok=%v err=%v", got, ok, err)
	}
	// Key non-rahasia tidak boleh ikut dienkripsi.
	themeRaw, err := d2.readSettingRaw(ctx, "ui.theme")
	if err != nil {
		t.Fatal(err)
	}
	if themeRaw != `"dark"` {
		t.Fatalf("nilai non-rahasia berubah: %q", themeRaw)
	}
}

func TestSecretsWrongKeyDecryptFails(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	if err := d.SetSetting(ctx, "provider.api_key", `"secret"`); err != nil {
		t.Fatal(err)
	}
	raw, err := d.readSettingRaw(ctx, "provider.api_key")
	if err != nil {
		t.Fatal(err)
	}
	// Ganti kunci di cache → dekripsi harus gagal dengan pesan jelas.
	d.secretsMu.Lock()
	orig := d.secretKeyCache
	d.secretKeyCache = make([]byte, secretKeySize)
	d.secretsMu.Unlock()
	t.Cleanup(func() {
		d.secretsMu.Lock()
		d.secretKeyCache = orig
		d.secretsMu.Unlock()
	})

	// Timpa nilai dengan ciphertext yang dienkripsi kunci lama, lalu
	// coba dekripsi dengan kunci baru.
	if _, err := d.Exec(`UPDATE settings SET value = ? WHERE key = ?`, raw, "provider.api_key"); err != nil {
		t.Fatal(err)
	}
	_, _, err = d.GetSetting(ctx, "provider.api_key")
	if err == nil {
		t.Fatal("dekripsi dengan kunci salah harus error")
	}
	if !strings.Contains(err.Error(), "mendekripsi") {
		t.Fatalf("pesan error tak jelas: %v", err)
	}
}

func TestSecretsCorruptCiphertextFails(t *testing.T) {
	d := openTestDB(t)
	if _, err := d.decryptSecret(encPrefix + "!!!not-base64!!!"); err == nil {
		t.Fatal("ciphertext rusak harus error")
	}
	if _, err := d.decryptSecret(encPrefix + "AAAA"); err == nil {
		t.Fatal("ciphertext terlalu pendek harus error")
	}
	// Nilai tanpa prefix = plaintext (kompatibilitas).
	if got, err := d.decryptSecret(`"plain"`); err != nil || got != `"plain"` {
		t.Fatalf("plaintext passthrough = %q err=%v", got, err)
	}
}

func TestSecretsKeyFilePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows ACLs are not represented by os.FileMode permission bits")
	}
	d := openTestDB(t)
	if _, err := d.secretKey(); err != nil {
		t.Fatalf("secretKey: %v", err)
	}
	path := filepath.Join(filepath.Dir(d.path), keyFileBase)
	st, err := os.Stat(path)
	if err != nil {
		t.Fatalf("file kunci tidak dibuat: %v", err)
	}
	if perm := st.Mode().Perm(); perm != 0o600 {
		t.Fatalf("perm file kunci = %o, want 600", perm)
	}
}

func TestIsSecretSetting(t *testing.T) {
	secret := []string{
		"provider.api_key",
		"provider.custom",
		"mcp.servers",
		"programs.hackerone.token",
		"mcp.oauth.github",
		"programs.auth.ws_1",
	}
	for _, k := range secret {
		if !IsSecretSetting(k) {
			t.Errorf("IsSecretSetting(%q) = false, want true", k)
		}
	}
	for _, k := range []string{"ui.theme", "provider.model", "mcp.oauth", "programs.auth"} {
		if IsSecretSetting(k) {
			t.Errorf("IsSecretSetting(%q) = true, want false", k)
		}
	}
}

func TestDeleteSecretSetting(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	if err := d.SetSetting(ctx, "mcp.oauth.x", `"tok"`); err != nil {
		t.Fatal(err)
	}
	if err := d.DeleteSetting(ctx, "mcp.oauth.x"); err != nil {
		t.Fatal(err)
	}
	_, ok, err := d.GetSetting(ctx, "mcp.oauth.x")
	if err != nil || ok {
		t.Fatalf("setting terhapus masih ada: ok=%v err=%v", ok, err)
	}
}

var _ = errors.Is
