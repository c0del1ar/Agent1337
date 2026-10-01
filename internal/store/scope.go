package store

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"
)

// ScopeEntry satu CIDR yang diizinkan jadi target scan.
type ScopeEntry struct {
	ID      int64  `json:"id"`
	CIDR    string `json:"cidr"`
	AddedAt int64  `json:"addedAt"`
}

// ListScope mengembalikan seluruh CIDR scope terurut.
func (d *DB) ListScope(ctx context.Context) ([]ScopeEntry, error) {
	rows, err := d.QueryContext(ctx, `SELECT id, cidr, added_at FROM scope ORDER BY cidr ASC`)
	if err != nil {
		return nil, fmt.Errorf("store: list scope: %w", err)
	}
	defer rows.Close()
	out := make([]ScopeEntry, 0, 8)
	for rows.Next() {
		var e ScopeEntry
		if err := rows.Scan(&e.ID, &e.CIDR, &e.AddedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// AddScope menambah CIDR dengan merge overlap: subnet yang berada di
// dalam CIDR baru dihapus (sudah tercakup); bila CIDR baru berada di
// dalam yang sudah ada → no-op. Mengembalikan daftar scope hasil akhir.
func (d *DB) AddScope(ctx context.Context, cidr string) ([]ScopeEntry, error) {
	_, newNet, err := net.ParseCIDR(cidr)
	if err != nil {
		return nil, fmt.Errorf("store: CIDR tidak valid %q: %w", cidr, err)
	}
	existing, err := d.ListScope(ctx)
	if err != nil {
		return nil, err
	}

	duplicate := false
	var contained []int64 // entry lama yang tercakup CIDR baru → dihapus
	for _, e := range existing {
		_, oldNet, err := net.ParseCIDR(e.CIDR)
		if err != nil {
			continue // jangan blokir karena data lama rusak
		}
		if e.CIDR == cidr {
			duplicate = true
			continue
		}
		switch {
		case newNet.Contains(firstAddr(oldNet)):
			// CIDR baru mencakup entry lama → lama dihapus (entry baru
			// ditambahkan di bawah).
			contained = append(contained, e.ID)
		case oldNet.Contains(firstAddr(newNet)):
			// CIDR baru sudah tercakup entry lama → tidak perlu ditambah,
			// dan entry lama TETAP (tidak dihapus).
			duplicate = true
		}
	}

	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for _, id := range contained {
		if _, err := tx.ExecContext(ctx, `DELETE FROM scope WHERE id = ?`, id); err != nil {
			return nil, fmt.Errorf("store: remove covered scope: %w", err)
		}
	}
	if !duplicate {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO scope (cidr, added_at) VALUES (?, ?)`,
			cidr, time.Now().Unix()); err != nil {
			return nil, fmt.Errorf("store: add scope: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return d.ListScope(ctx)
}

// RemoveScope menghapus satu CIDR by id.
func (d *DB) RemoveScope(ctx context.Context, id int64) error {
	res, err := d.ExecContext(ctx, `DELETE FROM scope WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: remove scope: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: scope %d not found", id)
	}
	return nil
}

// firstAddr mengembalikan alamat network pertama (untuk uji containment).
// Untuk IPv4 ini adalah NetworkNumber (4 byte), bukan bentuk 16-byte,
// agar Contains bekerja benar.
func firstAddr(ipnet *net.IPNet) net.IP {
	if v4 := ipnet.IP.To4(); v4 != nil {
		return v4.Mask(ipnet.Mask)
	}
	return ipnet.IP.Mask(ipnet.Mask)
}

// ReplaceScope mengganti seluruh scope dengan daftar CIDR baru (merge
// overlap di antara input), satu transaksi. Input di luar format CIDR
// ditolak — wizard hanya boleh menyimpan nilai valid.
func (d *DB) ReplaceScope(ctx context.Context, cidrs []string) ([]ScopeEntry, error) {
	normalized := make([]string, 0, len(cidrs))
	for _, c := range cidrs {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if _, _, err := net.ParseCIDR(c); err != nil {
			return nil, fmt.Errorf("store: CIDR tidak valid %q: %w", c, err)
		}
		normalized = append(normalized, c)
	}

	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM scope`); err != nil {
		return nil, fmt.Errorf("store: clear scope: %w", err)
	}
	now := time.Now().Unix()
	for _, c := range normalized {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO scope (cidr, added_at) VALUES (?, ?)`, c, now); err != nil {
			return nil, fmt.Errorf("store: insert scope: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return d.ListScope(ctx)
}
