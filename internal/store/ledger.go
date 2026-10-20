package store

import (
	"context"
	"fmt"
	"strings"
)

// TaskLedgerRow adalah satu task percakapan beserta counter dan nama
// artifact-nya.
type TaskLedgerRow struct {
	Task
	Counters  map[string]int64
	Artifacts []string
}

// ListTaskLedger mengembalikan task percakapan terbaru (limit) dengan
// counter dan nama artifact masing-masing, diambil dalam TIGA query apa pun
// jumlah task-nya. Versi per-task (ListTasksByConversation lalu GetCounters +
// ListArtifacts per baris) memakan 1+2N round-trip; ledger disuntik tiap
// giliran, jadi N=50 berarti ~100 statement SQLite sebelum model dipanggil.
func (d *DB) ListTaskLedger(ctx context.Context, conversationID string, limit int) ([]TaskLedgerRow, error) {
	tasks, err := d.ListTasksByConversation(ctx, conversationID, limit)
	if err != nil || len(tasks) == 0 {
		return nil, err
	}
	out := make([]TaskLedgerRow, len(tasks))
	index := make(map[string]int, len(tasks))
	args := make([]any, len(tasks))
	for i, t := range tasks {
		out[i] = TaskLedgerRow{Task: t, Counters: map[string]int64{}}
		index[t.ID] = i
		args[i] = t.ID
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")

	if err := d.fillLedgerCounters(ctx, out, index, marks, args); err != nil {
		return nil, err
	}
	if err := d.fillLedgerArtifacts(ctx, out, index, marks, args); err != nil {
		return nil, err
	}
	return out, nil
}

func (d *DB) fillLedgerCounters(ctx context.Context, out []TaskLedgerRow, index map[string]int, marks string, args []any) error {
	rows, err := d.QueryContext(ctx,
		`SELECT task_id, key, value FROM task_counters WHERE task_id IN (`+marks+`)`, args...)
	if err != nil {
		return fmt.Errorf("store: ledger counters: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, key string
		var val int64
		if err := rows.Scan(&id, &key, &val); err != nil {
			return err
		}
		if i, ok := index[id]; ok {
			out[i].Counters[key] = val
		}
	}
	return rows.Err()
}

func (d *DB) fillLedgerArtifacts(ctx context.Context, out []TaskLedgerRow, index map[string]int, marks string, args []any) error {
	rows, err := d.QueryContext(ctx,
		`SELECT task_id, name FROM artifacts WHERE task_id IN (`+marks+`) ORDER BY created_at ASC`, args...)
	if err != nil {
		return fmt.Errorf("store: ledger artifacts: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return err
		}
		if i, ok := index[id]; ok {
			out[i].Artifacts = append(out[i].Artifacts, name)
		}
	}
	return rows.Err()
}
