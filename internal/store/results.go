package store

import (
	"context"
	"fmt"
)

// ResultRow adalah satu baris hasil scanner (tabel task_results).
// Seq ditugaskan task manager (urut per task).
type ResultRow struct {
	Seq    int64  `json:"seq"`
	Target string `json:"target"`
	Port   int64  `json:"port,omitempty"`
	State  string `json:"state"`
	Detail string `json:"detail,omitempty"`
	Extra  string `json:"extra,omitempty"` // JSON tool-specific
	DurMS  int64  `json:"durMs,omitempty"`
}

// InsertResults menulis batch baris hasil dalam satu transaksi.
func (d *DB) InsertResults(ctx context.Context, taskID string, rows []ResultRow) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, r := range rows {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO task_results (task_id, seq, target, port, state, detail, extra, dur_ms)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			taskID, r.Seq, r.Target, r.Port, r.State, r.Detail, r.Extra, r.DurMS)
		if err != nil {
			return fmt.Errorf("store: insert result: %w", err)
		}
	}
	return tx.Commit()
}

// QueryResults mengembalikan satu halaman hasil terurut seq.
func (d *DB) QueryResults(ctx context.Context, taskID, state string, offset, limit int) ([]ResultRow, error) {
	q := `SELECT seq, target, port, state, detail, extra, dur_ms FROM task_results WHERE task_id = ?`
	args := []any{taskID}
	if state != "" {
		q += ` AND state = ?`
		args = append(args, state)
	}
	q += ` ORDER BY seq LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	rows, err := d.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: query results: %w", err)
	}
	defer rows.Close()
	out := make([]ResultRow, 0, limit)
	for rows.Next() {
		var r ResultRow
		if err := rows.Scan(&r.Seq, &r.Target, &r.Port, &r.State, &r.Detail, &r.Extra, &r.DurMS); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CountResults menghitung baris hasil, dengan filter state opsional.
func (d *DB) CountResults(ctx context.Context, taskID, state string) (int, error) {
	q := `SELECT COUNT(*) FROM task_results WHERE task_id = ?`
	args := []any{taskID}
	if state != "" {
		q += ` AND state = ?`
		args = append(args, state)
	}
	var n int
	if err := d.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: count results: %w", err)
	}
	return n, nil
}
