package store

import (
	"context"
	"fmt"
)

// LogRow adalah satu baris log task (tabel task_logs).
type LogRow struct {
	Seq   int64  `json:"seq"`
	TS    int64  `json:"ts"`
	Level string `json:"level"`
	Msg   string `json:"msg"`
}

// InsertLogs menulis batch baris log dalam satu transaksi.
func (d *DB) InsertLogs(ctx context.Context, taskID string, rows []LogRow) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, r := range rows {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO task_logs (task_id, seq, ts, level, msg) VALUES (?, ?, ?, ?, ?)`,
			taskID, r.Seq, r.TS, r.Level, r.Msg); err != nil {
			return fmt.Errorf("store: insert log: %w", err)
		}
	}
	return tx.Commit()
}

// QueryLogsAfter mengembalikan log setelah seq tertentu, terurut naik.
func (d *DB) QueryLogsAfter(ctx context.Context, taskID string, afterSeq int64, limit int) ([]LogRow, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT seq, ts, level, msg FROM task_logs
		WHERE task_id = ? AND seq > ? ORDER BY seq LIMIT ?`,
		taskID, afterSeq, limit)
	if err != nil {
		return nil, fmt.Errorf("store: query logs: %w", err)
	}
	defer rows.Close()
	out := make([]LogRow, 0, limit)
	for rows.Next() {
		var r LogRow
		if err := rows.Scan(&r.Seq, &r.TS, &r.Level, &r.Msg); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// QueryLogsTail mengembalikan N log terakhir terurut naik (untuk buka
// detail task yang sudah panjang).
func (d *DB) QueryLogsTail(ctx context.Context, taskID string, limit int) ([]LogRow, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT seq, ts, level, msg FROM (
			SELECT seq, ts, level, msg FROM task_logs
			WHERE task_id = ? ORDER BY seq DESC LIMIT ?
		) ORDER BY seq ASC`, taskID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: query logs tail: %w", err)
	}
	defer rows.Close()
	out := make([]LogRow, 0, limit)
	for rows.Next() {
		var r LogRow
		if err := rows.Scan(&r.Seq, &r.TS, &r.Level, &r.Msg); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// PruneLogsOlderThan menghapus baris task_logs lebih tua dari cutoff
// (unix detik). File task.log di workdir tidak disentuh — retensi file
// selamanya, hanya mirror DB yang dipangkas (PLAN/06 §5, D5).
func (d *DB) PruneLogsOlderThan(ctx context.Context, cutoffUnix int64) (int64, error) {
	res, err := d.ExecContext(ctx, `DELETE FROM task_logs WHERE ts < ?`, cutoffUnix)
	if err != nil {
		return 0, fmt.Errorf("store: prune task_logs: %w", err)
	}
	return res.RowsAffected()
}
