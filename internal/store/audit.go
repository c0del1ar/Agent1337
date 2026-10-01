package store

import (
	"context"
	"fmt"
)

// InsertAudit menulis satu baris audit ke tabel audit. Cermin JSONL-nya
// ditulis oleh internal/audit agar tabel DB dan file tetap konsisten.
func (d *DB) InsertAudit(ctx context.Context, ts int64, event, tool, taskID, detail, outcome string) error {
	_, err := d.ExecContext(ctx, `
		INSERT INTO audit (ts, event, tool, task_id, detail, outcome)
		VALUES (?, ?, ?, ?, ?, ?)`, ts, event, tool, taskID, detail, outcome)
	if err != nil {
		return fmt.Errorf("store: insert audit: %w", err)
	}
	return nil
}
