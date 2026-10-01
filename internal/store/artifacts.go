package store

import (
	"context"
	"database/sql"
	"fmt"
)

// Artifact adalah referensi file output task (tabel artifacts).
type Artifact struct {
	ID        string `json:"id"`
	TaskID    string `json:"taskId"`
	Name      string `json:"name"`
	Path      string `json:"path"`
	Kind      string `json:"kind"`
	SizeBytes int64  `json:"sizeBytes"`
	Entries   int64  `json:"entries,omitempty"`
	CreatedAt int64  `json:"createdAt"`
}

// InsertArtifact merekam satu artifact.
func (d *DB) InsertArtifact(ctx context.Context, a Artifact) error {
	_, err := d.ExecContext(ctx, `
		INSERT INTO artifacts (id, task_id, name, path, kind, size_bytes, entries, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.TaskID, a.Name, a.Path, a.Kind, a.SizeBytes, a.Entries, a.CreatedAt)
	if err != nil {
		return fmt.Errorf("store: insert artifact: %w", err)
	}
	return nil
}

// ListArtifacts mengembalikan artifact milik satu task.
func (d *DB) ListArtifacts(ctx context.Context, taskID string) ([]Artifact, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT id, task_id, name, path, kind, size_bytes, entries, created_at
		FROM artifacts WHERE task_id = ? ORDER BY created_at ASC`, taskID)
	if err != nil {
		return nil, fmt.Errorf("store: list artifacts: %w", err)
	}
	defer rows.Close()
	out := make([]Artifact, 0, 8)
	for rows.Next() {
		var a Artifact
		if err := rows.Scan(&a.ID, &a.TaskID, &a.Name, &a.Path, &a.Kind, &a.SizeBytes, &a.Entries, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// NewNullString helper kecil untuk field nullable.
func NullString(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }
