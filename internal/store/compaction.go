package store

// Kompaksi konteks (PLAN/13 §5 #3): ringkasan riwayat lama per
// conversation. Lihat 0006_compaction.sql untuk alasan bentuknya —
// terutama covered_until, penanda yang membuat kompaksi inkremental.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// CompactionRow adalah satu ringkasan riwayat lama.
type CompactionRow struct {
	ConversationID string
	Summary        string
	// CoveredUntil adalah ID pesan tersimpan TERAKHIR yang diringkas.
	// ULID bersifat monoton, jadi perbandingan leksikografis terhadap ID
	// pesan lain di conversation yang sama sudah benar.
	CoveredUntil string
	// MessageCount adalah jumlah pesan tersimpan yang tercakup ringkasan,
	// kumulatif antar kompaksi — dipakai untuk teks "summary of N earlier
	// messages" dan diagnostik, bukan untuk logika.
	MessageCount int
	UpdatedAt    int64
}

// GetCompaction membaca ringkasan conversation. ok=false berarti belum
// pernah dikompaksi — pemanggil jatuh ke perilaku lama: potong tanpa
// ringkasan.
func (d *DB) GetCompaction(ctx context.Context, conversationID string) (CompactionRow, bool, error) {
	var row CompactionRow
	err := d.QueryRowContext(ctx,
		`SELECT conversation_id, summary, covered_until, message_count, updated_at
		 FROM compaction WHERE conversation_id = ?`, conversationID,
	).Scan(&row.ConversationID, &row.Summary, &row.CoveredUntil, &row.MessageCount, &row.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return CompactionRow{}, false, nil
	}
	if err != nil {
		return CompactionRow{}, false, fmt.Errorf("store: get compaction %q: %w", conversationID, err)
	}
	return row, true, nil
}

// SaveCompaction menimpa ringkasan conversation (upsert). Menimpa, bukan
// menambah: yang berlaku selalu ringkasan terbaru — ringkasan lama sudah
// tergabung di dalamnya.
func (d *DB) SaveCompaction(ctx context.Context, row CompactionRow) error {
	_, err := d.ExecContext(ctx,
		`INSERT INTO compaction (conversation_id, summary, covered_until, message_count, updated_at)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(conversation_id) DO UPDATE SET
		   summary = excluded.summary,
		   covered_until = excluded.covered_until,
		   message_count = excluded.message_count,
		   updated_at = excluded.updated_at`,
		row.ConversationID, row.Summary, row.CoveredUntil, row.MessageCount, row.UpdatedAt)
	if err != nil {
		return fmt.Errorf("store: save compaction %q: %w", row.ConversationID, err)
	}
	return nil
}
