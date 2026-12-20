package store

// DAO riwayat retest temuan (migrasi 0014).

import (
	"context"
	"fmt"
	"time"

	"github.com/oklog/ulid/v2"
)

// Retest results dikenal.
const (
	RetestVerified      = "verified"
	RetestNotReproduced = "not_reproduced"
	RetestInconclusive  = "inconclusive"
)

// FindingRetest satu baris hasil verifikasi ulang temuan.
type FindingRetest struct {
	ID        string `json:"id"`
	FindingID string `json:"findingId"`
	ProjectID string `json:"projectId"`
	TaskID    string `json:"taskId,omitempty"`
	Tool      string `json:"tool,omitempty"`
	Result    string `json:"result"`
	Note      string `json:"note,omitempty"`
	At        int64  `json:"at"`
}

// InsertFindingRetest menyimpan satu hasil retest (id/at diisi bila kosong).
func (d *DB) InsertFindingRetest(ctx context.Context, r FindingRetest) (FindingRetest, error) {
	if r.ID == "" {
		r.ID = "rt_" + ulid.Make().String()
	}
	if r.At == 0 {
		r.At = time.Now().Unix()
	}
	_, err := d.ExecContext(ctx, `
		INSERT INTO finding_retests (id, finding_id, project_id, task_id, tool, result, note, at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.FindingID, r.ProjectID, nullStr(r.TaskID), nullStr(r.Tool),
		r.Result, nullStr(r.Note), r.At)
	if err != nil {
		return FindingRetest{}, fmt.Errorf("store: insert finding retest: %w", err)
	}
	return r, nil
}

// ListFindingRetests riwayat retest satu temuan, terbaru dulu.
func (d *DB) ListFindingRetests(ctx context.Context, projectID, findingID string) ([]FindingRetest, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT id, finding_id, project_id, task_id, tool, result, note, at
		FROM finding_retests WHERE finding_id = ? AND project_id = ?
		ORDER BY at DESC, id DESC`, findingID, projectID)
	if err != nil {
		return nil, fmt.Errorf("store: list finding retests: %w", err)
	}
	defer rows.Close()
	var out []FindingRetest
	for rows.Next() {
		var r FindingRetest
		var taskID, tool, note *string
		if err := rows.Scan(&r.ID, &r.FindingID, &r.ProjectID, &taskID, &tool,
			&r.Result, &note, &r.At); err != nil {
			return nil, err
		}
		r.TaskID, r.Tool, r.Note = derefStr(taskID), derefStr(tool), derefStr(note)
		out = append(out, r)
	}
	return out, rows.Err()
}
