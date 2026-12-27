package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// GetSetting mengembalikan nilai settings untuk key (value disimpan
// sebagai JSON string). ok=false bila key belum ada. Nilai rahasia
// dienkripsi di disk dan didekripsi transparan di sini.
func (d *DB) GetSetting(ctx context.Context, key string) (value string, ok bool, err error) {
	err = d.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("store: get setting %q: %w", key, err)
	}
	if IsSecretSetting(key) && value != "" {
		value, err = d.decryptSecret(value)
		if err != nil {
			return "", false, fmt.Errorf("store: get setting %q: %w", key, err)
		}
	}
	return value, true, nil
}

// SetSetting melakukan upsert satu setting. Key rahasia dienkripsi
// AES-256-GCM sebelum ditulis.
func (d *DB) SetSetting(ctx context.Context, key, value string) error {
	stored := value
	if IsSecretSetting(key) && value != "" {
		enc, err := d.encryptSecret(value)
		if err != nil {
			return fmt.Errorf("store: set setting %q: %w", key, err)
		}
		stored = enc
	}
	_, err := d.ExecContext(ctx, `
		INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, stored)
	if err != nil {
		return fmt.Errorf("store: set setting %q: %w", key, err)
	}
	return nil
}

// DeleteSetting menghapus satu setting. Menghapus key yang tidak ada
// bukan error — pemanggil tidak perlu tahu apakah nilainya pernah ditulis.
func (d *DB) DeleteSetting(ctx context.Context, key string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, key)
	if err != nil {
		return fmt.Errorf("store: delete setting %q: %w", key, err)
	}
	return nil
}

// ErrSettingsConflict is returned when a conditional settings commit finds
// that one of its watched keys changed while an external operation (for
// example provider endpoint validation) was in flight.
var ErrSettingsConflict = errors.New("store: settings changed concurrently")

// ApplySettings atomically writes set (upsert) and removes del keys in a
// single transaction. Secret values keep the existing AES-256-GCM storage
// path and are never written in plaintext.
func (d *DB) ApplySettings(ctx context.Context, set map[string]string, del []string) error {
	return d.ApplySettingsIfUnchanged(ctx, nil, set, del)
}

// ApplySettingsIfUnchanged is ApplySettings with a compare-and-swap guard.
// expected maps setting keys to the decrypted value observed by the caller
// ("" matches either absent or empty). Inside the transaction every expected
// key must still match before any write occurs; otherwise ErrSettingsConflict
// is returned and the previous state is preserved.
func (d *DB) ApplySettingsIfUnchanged(ctx context.Context, expected, set map[string]string, del []string) error {
	if len(set) == 0 && len(del) == 0 {
		return nil
	}
	encrypted := make(map[string]string, len(set))
	for k, v := range set {
		stored := v
		if IsSecretSetting(k) && v != "" {
			enc, err := d.encryptSecret(v)
			if err != nil {
				return fmt.Errorf("store: set setting %q: %w", k, err)
			}
			stored = enc
		}
		encrypted[k] = stored
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin settings transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for k, want := range expected {
		var raw string
		err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, k).Scan(&raw)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("store: read setting %q: %w", k, err)
		}
		got := ""
		if err == nil {
			got = raw
			if IsSecretSetting(k) && raw != "" {
				got, err = d.decryptSecret(raw)
				if err != nil {
					return fmt.Errorf("store: read setting %q: %w", k, err)
				}
			}
		}
		if got != want {
			return ErrSettingsConflict
		}
	}
	for k, stored := range encrypted {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, stored); err != nil {
			return fmt.Errorf("store: set setting %q: %w", k, err)
		}
	}
	for _, k := range del {
		if _, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, k); err != nil {
			return fmt.Errorf("store: delete setting %q: %w", k, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit settings: %w", err)
	}
	return nil
}

// AllSettings mengembalikan seluruh settings sebagai map (rahasia
// didekripsi transparan). Untuk payload UI pakai RedactSecrets.
func (d *DB) AllSettings(ctx context.Context) (map[string]string, error) {
	rows, err := d.QueryContext(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return nil, fmt.Errorf("store: list settings: %w", err)
	}
	defer rows.Close()
	out := make(map[string]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		if IsSecretSetting(k) && v != "" {
			v, err = d.decryptSecret(v)
			if err != nil {
				return nil, fmt.Errorf("store: list settings %q: %w", k, err)
			}
		}
		out[k] = v
	}
	return out, rows.Err()
}
