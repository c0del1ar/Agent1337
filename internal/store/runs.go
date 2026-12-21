package store

// Agent Run contract (UX architecture Phase 0). Runs are additive
// projections: they identify an execution episode and link existing
// messages/tasks/agents, without changing the orchestration runtime.
// Existing rows created before migration 0017 keep an empty RunID.

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/oklog/ulid/v2"
)

// Run lifecycle states. There is intentionally no "queued" Run state:
// queued chat messages remain in the chat queue until execution begins.
const (
	RunStatusPlanning        = "planning"
	RunStatusExecuting       = "executing"
	RunStatusWaitingApproval = "waiting_approval"
	RunStatusPausing         = "pausing"
	RunStatusPaused          = "paused"
	RunStatusCanceling       = "canceling"
	RunStatusCompleted       = "completed"
	RunStatusCapped          = "capped"
	RunStatusFailed          = "failed"
	RunStatusCanceled        = "canceled"
)

// Run triggers.
const (
	RunTriggerUserMessage  = "user_message"
	RunTriggerPlaybook     = "playbook"
	RunTriggerGateResume   = "gate_resume"
	RunTriggerContinuation = "continuation"
	RunTriggerRetry        = "retry"
)

// ValidRunStatuses is the closed set accepted by the store.
var ValidRunStatuses = []string{
	RunStatusPlanning, RunStatusExecuting, RunStatusWaitingApproval,
	RunStatusPausing, RunStatusPaused, RunStatusCanceling,
	RunStatusCompleted, RunStatusCapped, RunStatusFailed, RunStatusCanceled,
}

// ValidRunStatus reports whether status is part of the Run contract.
func ValidRunStatus(status string) bool {
	for _, s := range ValidRunStatuses {
		if s == status {
			return true
		}
	}
	return false
}

// RunTerminal reports whether status is terminal.
func RunTerminal(status string) bool {
	switch status {
	case RunStatusCompleted, RunStatusCapped, RunStatusFailed, RunStatusCanceled:
		return true
	}
	return false
}

// Run is one additive execution episode projection.
type Run struct {
	ID                  string `json:"id"`
	ConversationID      string `json:"conversationId,omitempty"`
	ProjectID           string `json:"projectId,omitempty"`
	Trigger             string `json:"trigger"`
	ParentRunID         string `json:"parentRunId,omitempty"`
	InitiatingMessageID string `json:"initiatingMessageId,omitempty"`
	PlaybookID          string `json:"playbookId,omitempty"`
	ResumedTaskID       string `json:"resumedTaskId,omitempty"`
	Status              string `json:"status"`
	ErrorKind           string `json:"errorKind,omitempty"`
	OutcomeJSON         string `json:"outcomeJson,omitempty"`
	CreatedAt           int64  `json:"createdAt"`
	StartedAt           *int64 `json:"startedAt,omitempty"`
	FinishedAt          *int64 `json:"finishedAt,omitempty"`
}

const runColumns = `id, conversation_id, project_id, trigger, parent_run_id,
	initiating_message_id, playbook_id, resumed_task_id, status, error_kind,
	outcome_json, created_at, started_at, finished_at`

func scanRun(scan func(...any) error) (Run, error) {
	var r Run
	var conv, parent, initMsg, playbook, resumed, errKind sql.NullString
	var started, finished sql.NullInt64
	if err := scan(&r.ID, &conv, &r.ProjectID, &r.Trigger, &parent,
		&initMsg, &playbook, &resumed, &r.Status, &errKind,
		&r.OutcomeJSON, &r.CreatedAt, &started, &finished); err != nil {
		return Run{}, err
	}
	r.ConversationID = conv.String
	r.ParentRunID = parent.String
	r.InitiatingMessageID = initMsg.String
	r.PlaybookID = playbook.String
	r.ResumedTaskID = resumed.String
	r.ErrorKind = errKind.String
	if started.Valid {
		r.StartedAt = &started.Int64
	}
	if finished.Valid {
		r.FinishedAt = &finished.Int64
	}
	return r, nil
}

// InsertRun stores a Run. Empty ID/CreatedAt are generated; default
// status is planning and default outcome_json is "{}".
func (d *DB) InsertRun(ctx context.Context, r Run) (Run, error) {
	if r.ID == "" {
		r.ID = "run_" + ulid.Make().String()
	}
	if r.Status == "" {
		r.Status = RunStatusPlanning
	}
	if !ValidRunStatus(r.Status) {
		return Run{}, fmt.Errorf("store: invalid run status %q", r.Status)
	}
	if r.CreatedAt == 0 {
		r.CreatedAt = time.Now().Unix()
	}
	if r.OutcomeJSON == "" {
		r.OutcomeJSON = "{}"
	}
	_, err := d.ExecContext(ctx, `
		INSERT INTO runs (id, conversation_id, project_id, trigger, parent_run_id,
			initiating_message_id, playbook_id, resumed_task_id, status, error_kind,
			outcome_json, created_at, started_at, finished_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, NullString(r.ConversationID), r.ProjectID, r.Trigger, NullString(r.ParentRunID),
		NullString(r.InitiatingMessageID), NullString(r.PlaybookID), NullString(r.ResumedTaskID),
		r.Status, r.ErrorKind, r.OutcomeJSON, r.CreatedAt, r.StartedAt, r.FinishedAt)
	if err != nil {
		return Run{}, fmt.Errorf("store: insert run: %w", err)
	}
	return r, nil
}

// GetRun returns one Run by id.
func (d *DB) GetRun(ctx context.Context, id string) (Run, error) {
	r, err := scanRun(d.QueryRowContext(ctx,
		`SELECT `+runColumns+` FROM runs WHERE id = ?`, id).Scan)
	if err == sql.ErrNoRows {
		return Run{}, fmt.Errorf("store: run %s not found", id)
	}
	if err != nil {
		return Run{}, fmt.Errorf("store: get run: %w", err)
	}
	return r, nil
}

// ListRuns returns recent runs, optionally filtered by projectID.
func (d *DB) ListRuns(ctx context.Context, projectID string, limit int) ([]Run, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	var rows *sql.Rows
	var err error
	if projectID != "" {
		rows, err = d.QueryContext(ctx,
			`SELECT `+runColumns+` FROM runs WHERE project_id = ?
			 ORDER BY created_at DESC, id DESC LIMIT ?`, projectID, limit)
	} else {
		rows, err = d.QueryContext(ctx,
			`SELECT `+runColumns+` FROM runs
			 ORDER BY created_at DESC, id DESC LIMIT ?`, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("store: list runs: %w", err)
	}
	return scanRuns(rows)
}

// ListRunsByConversation returns recent runs for one conversation.
func (d *DB) ListRunsByConversation(ctx context.Context, conversationID string, limit int) ([]Run, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	rows, err := d.QueryContext(ctx,
		`SELECT `+runColumns+` FROM runs WHERE conversation_id = ?
		 ORDER BY created_at DESC, id DESC LIMIT ?`, conversationID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list conversation runs: %w", err)
	}
	return scanRuns(rows)
}

func scanRuns(rows *sql.Rows) ([]Run, error) {
	defer rows.Close()
	out := make([]Run, 0, 16)
	for rows.Next() {
		r, err := scanRun(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// UpdateRunStatus transitions a Run and records optional error/outcome
// metadata. Empty errorKind/outcomeJSON preserve existing values; status
// is validated before touching the row.
func (d *DB) UpdateRunStatus(ctx context.Context, id, status, errorKind, outcomeJSON string, startedAt, finishedAt *int64) error {
	if !ValidRunStatus(status) {
		return fmt.Errorf("store: invalid run status %q", status)
	}
	if outcomeJSON == "" {
		outcomeJSON = "{}"
	}
	res, err := d.ExecContext(ctx, `
		UPDATE runs SET
			status = ?,
			error_kind = CASE WHEN ? <> '' THEN ? ELSE error_kind END,
			outcome_json = CASE WHEN ? <> '{}' THEN ? ELSE outcome_json END,
			started_at = COALESCE(started_at, ?),
			finished_at = COALESCE(finished_at, ?)
		WHERE id = ?`,
		status, errorKind, errorKind, outcomeJSON, outcomeJSON,
		startedAt, finishedAt, id)
	if err != nil {
		return fmt.Errorf("store: update run status: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: run %s not found", id)
	}
	return nil
}

// SetTaskRunID links a task to a Run without rewriting historical links
// on unrelated rows.
func (d *DB) SetTaskRunID(ctx context.Context, taskID, runID string) error {
	if _, err := d.ExecContext(ctx, `UPDATE tasks SET run_id = ? WHERE id = ?`, NullString(runID), taskID); err != nil {
		return fmt.Errorf("store: link task run: %w", err)
	}
	return nil
}

// SetAgentRunID links an agent row to a Run.
func (d *DB) SetAgentRunID(ctx context.Context, agentID, runID string) error {
	if _, err := d.ExecContext(ctx, `UPDATE agents SET run_id = ? WHERE id = ?`, NullString(runID), agentID); err != nil {
		return fmt.Errorf("store: link agent run: %w", err)
	}
	return nil
}

// SetMessageRunID links a message row to a Run.
func (d *DB) SetMessageRunID(ctx context.Context, messageID, runID string) error {
	if _, err := d.ExecContext(ctx, `UPDATE messages SET run_id = ? WHERE id = ?`, NullString(runID), messageID); err != nil {
		return fmt.Errorf("store: link message run: %w", err)
	}
	return nil
}
