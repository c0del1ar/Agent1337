package store

import (
	"context"
	"database/sql"
	"fmt"
)

// Task adalah baris tabel tasks. Field pointer = nullable.
type Task struct {
	ID             string  `json:"id"`
	ConversationID *string `json:"conversationId,omitempty"`
	RunID          string  `json:"runId,omitempty"`
	Tool           string  `json:"tool"`
	ToolVersion    string  `json:"toolVersion"`
	Status         string  `json:"status"`
	FailReason     *string `json:"failReason,omitempty"`
	Detection      string  `json:"detection"` // ""|detected|not_detected|unknown
	DetectionNote  string  `json:"detectionNote"`
	DetectionRule  string  `json:"detectionRule"`
	Params         string  `json:"params"` // JSON snapshot pasca-validasi
	Workdir        string  `json:"workdir"`
	CreatedAt      int64   `json:"createdAt"`
	StartedAt      *int64  `json:"startedAt,omitempty"`
	FinishedAt     *int64  `json:"finishedAt,omitempty"`
	// Gate = confirmation gate (PLAN/11 §2.2). Terisi hanya untuk tool
	// yang memanggil registry.Tool.Gate dan mengembalikan level "high".
	GateLevel     string `json:"gateLevel"`
	GateReason    string `json:"gateReason"`
	GateSubject   string `json:"gateSubject"`
	GateDecision  string `json:"gateDecision"` // ""|approved|denied
	GateDecidedAt *int64 `json:"gateDecidedAt,omitempty"`
}

// CreateTask menyimpan task baru (status queued).
func (d *DB) CreateTask(ctx context.Context, t Task) error {
	_, err := d.ExecContext(ctx, `
		INSERT INTO tasks (id, conversation_id, tool, tool_version, status, fail_reason,
		                   params, workdir, created_at, started_at, finished_at,
		                   gate_level, gate_reason, gate_subject, run_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.ConversationID, t.Tool, t.ToolVersion, t.Status, t.FailReason,
		t.Params, t.Workdir, t.CreatedAt, t.StartedAt, t.FinishedAt,
		t.GateLevel, t.GateReason, t.GateSubject, NullString(t.RunID))
	if err != nil {
		return fmt.Errorf("store: create task: %w", err)
	}
	return nil
}

// SetGateDecision mencatat keputusan user atas task yang ber-gate
// (approved|denied) beserta waktunya.
func (d *DB) SetGateDecision(ctx context.Context, id, decision string, decidedAt int64) error {
	_, err := d.ExecContext(ctx, `
		UPDATE tasks SET gate_decision = ?, gate_decided_at = ? WHERE id = ?`,
		decision, decidedAt, id)
	if err != nil {
		return fmt.Errorf("store: set gate decision: %w", err)
	}
	return nil
}

// SetTaskDetection menyimpan hasil penilaian deteksi blue team.
func (d *DB) SetTaskDetection(ctx context.Context, id, detection, note, rule string) error {
	_, err := d.ExecContext(ctx, `
		UPDATE tasks SET detection = ?, detection_note = ?, detection_rule = ?
		WHERE id = ?`, detection, note, rule, id)
	if err != nil {
		return fmt.Errorf("store: set detection: %w", err)
	}
	return nil
}

// UpdateTaskStatus mengubah status; argumen opsional (nil = tidak diubah,
// kecuali failReason yang ikut dinilai NULL bila status terminal sukses? —
// di sini COALESCE: failReason nil mempertahankan nilai lama).
func (d *DB) UpdateTaskStatus(ctx context.Context, id, status string, failReason *string, startedAt, finishedAt *int64) error {
	_, err := d.ExecContext(ctx, `
		UPDATE tasks SET status = ?,
			fail_reason = COALESCE(?, fail_reason),
			started_at  = COALESCE(?, started_at),
			finished_at = COALESCE(?, finished_at)
		WHERE id = ?`, status, failReason, startedAt, finishedAt, id)
	if err != nil {
		return fmt.Errorf("store: update task status: %w", err)
	}
	return nil
}

// UpdateTaskStatusIfNonTerminal is UpdateTaskStatus guarded so an already
// terminal row can never be moved back to a nonterminal (or different)
// status by a stale lifecycle write. It reports whether the row changed.
func (d *DB) UpdateTaskStatusIfNonTerminal(ctx context.Context, id, status string, failReason *string, startedAt, finishedAt *int64) (bool, error) {
	res, err := d.ExecContext(ctx, `
		UPDATE tasks SET status = ?,
			fail_reason = COALESCE(?, fail_reason),
			started_at  = COALESCE(?, started_at),
			finished_at = COALESCE(?, finished_at)
		WHERE id = ? AND status NOT IN ('completed','completed_with_errors','failed','canceled')`,
		status, failReason, startedAt, finishedAt, id)
	if err != nil {
		return false, fmt.Errorf("store: update task status: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: update task status: %w", err)
	}
	return n > 0, nil
}

// ResolveTaskGate records the decision and its status together. A failed
// write leaves the pending gate available to retry.
func (d *DB) ResolveTaskGate(ctx context.Context, id, decision, status string, reason *string, at int64, finishedAt *int64) (bool, error) {
	res, err := d.ExecContext(ctx, `
		UPDATE tasks SET gate_decision = ?, gate_decided_at = ?, status = ?,
			fail_reason = COALESCE(?, fail_reason),
			finished_at = COALESCE(?, finished_at)
		WHERE id = ? AND status = 'pending_confirmation' AND COALESCE(gate_decision, '') = ''`,
		decision, at, status, reason, finishedAt, id)
	if err != nil {
		return false, fmt.Errorf("store: resolve task gate: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// GetTask mengembalikan satu task.
func (d *DB) GetTask(ctx context.Context, id string) (Task, error) {
	t, err := scanTask(d.QueryRowContext(ctx, taskSelect()+` WHERE id = ?`, id))
	if err == sql.ErrNoRows {
		return Task{}, fmt.Errorf("store: task %s not found", id)
	}
	return t, err
}

// ListTasks mengembalikan task terbaru dulu.
func (d *DB) ListTasks(ctx context.Context, limit int) ([]Task, error) {
	rows, err := d.QueryContext(ctx, taskSelect()+` ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list tasks: %w", err)
	}
	defer rows.Close()
	return scanTasks(rows)
}

// ListNonTerminalTasks mengembalikan task queued/running/canceling/paused —
// dipakai crash recovery: proses baru berarti semuanya pasti mati.
func (d *DB) ListNonTerminalTasks(ctx context.Context) ([]Task, error) {
	rows, err := d.QueryContext(ctx, taskSelect()+` WHERE status IN ('queued','running','canceling','paused','pending_confirmation') ORDER BY created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("store: list non-terminal tasks: %w", err)
	}
	defer rows.Close()
	return scanTasks(rows)
}

// ListTasksByConversation mengembalikan task milik percakapan terbaru
// dulu (dipakai task ledger agent, dibatasi 50 — PLAN/02 §4.2).
// Tiebreaker id: dua task bisa dibuat di detik yang sama, dan ULID
// monoton leksikografis — tanpa ini urutannya tidak stabil.
func (d *DB) ListTasksByConversation(ctx context.Context, conversationID string, limit int) ([]Task, error) {
	rows, err := d.QueryContext(ctx, taskSelect()+` WHERE conversation_id = ? ORDER BY created_at DESC, id DESC LIMIT ?`, conversationID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list conversation tasks: %w", err)
	}
	defer rows.Close()
	return scanTasks(rows)
}

func taskSelect() string {
	return `SELECT id, conversation_id, tool, tool_version, status, fail_reason,
		params, workdir, created_at, started_at, finished_at,
		detection, detection_note, detection_rule,
		gate_level, gate_reason, gate_subject, gate_decision,
		gate_decided_at, COALESCE(run_id, '') FROM tasks`
}

func scanTask(row *sql.Row) (Task, error) {
	var t Task
	err := row.Scan(&t.ID, &t.ConversationID, &t.Tool, &t.ToolVersion, &t.Status,
		&t.FailReason, &t.Params, &t.Workdir, &t.CreatedAt, &t.StartedAt, &t.FinishedAt,
		&t.Detection, &t.DetectionNote, &t.DetectionRule,
		&t.GateLevel, &t.GateReason, &t.GateSubject, &t.GateDecision,
		&t.GateDecidedAt, &t.RunID)
	return t, err
}

func scanTasks(rows *sql.Rows) ([]Task, error) {
	out := make([]Task, 0, 16)
	for rows.Next() {
		var t Task
		if err := rows.Scan(&t.ID, &t.ConversationID, &t.Tool, &t.ToolVersion, &t.Status,
			&t.FailReason, &t.Params, &t.Workdir, &t.CreatedAt, &t.StartedAt, &t.FinishedAt,
			&t.Detection, &t.DetectionNote, &t.DetectionRule,
			&t.GateLevel, &t.GateReason, &t.GateSubject, &t.GateDecision,
			&t.GateDecidedAt, &t.RunID); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// UpsertCounters menyimpan snapshot counter final.
func (d *DB) UpsertCounters(ctx context.Context, taskID string, counters map[string]int64) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for k, v := range counters {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO task_counters (task_id, key, value) VALUES (?, ?, ?)
			ON CONFLICT(task_id, key) DO UPDATE SET value = excluded.value`,
			taskID, k, v); err != nil {
			return fmt.Errorf("store: upsert counter %s: %w", k, err)
		}
	}
	return tx.Commit()
}

// GetCounters mengembalikan counter task (map kosong bila belum ada).
func (d *DB) GetCounters(ctx context.Context, taskID string) (map[string]int64, error) {
	rows, err := d.QueryContext(ctx,
		`SELECT key, value FROM task_counters WHERE task_id = ?`, taskID)
	if err != nil {
		return nil, fmt.Errorf("store: get counters: %w", err)
	}
	defer rows.Close()
	out := make(map[string]int64)
	for rows.Next() {
		var k string
		var v int64
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}
