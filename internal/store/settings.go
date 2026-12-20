package store

import (
	"context"
	"database/sql"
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
