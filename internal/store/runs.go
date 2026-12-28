package store

// Agent Run contract (UX architecture Phase 0, runtime lifecycle Phase 3).
// Runs are additive projections: they identify an execution episode and
// link existing messages/tasks/agents, without changing the orchestration
// runtime. Existing rows created before migration 0017 keep an empty RunID.
//
// A Run is created only when execution actually starts — queued chat
// messages remain in the runtime queue and do not create a Run.

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"
)

// Run lifecycle states. There is intentionally no "queued" Run state.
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

// ValidRunTriggers is the closed set of execution triggers.
var ValidRunTriggers = []string{
	RunTriggerUserMessage, RunTriggerPlaybook, RunTriggerGateResume,
	RunTriggerContinuation, RunTriggerRetry,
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

// ValidRunTrigger reports whether trigger is part of the Run contract.
func ValidRunTrigger(trigger string) bool {
	for _, t := range ValidRunTriggers {
		if t == trigger {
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

// ValidRunTransition reports whether a lifecycle transition is allowed.
// Terminal states are absorbing: a Run can never resurrect or rewrite its
// terminal outcome into another terminal state.
func ValidRunTransition(from, to string) bool {
	if !ValidRunStatus(from) || !ValidRunStatus(to) {
		return false
	}
	if from == to {
		return true
	}
	if RunTerminal(from) {
		return false
	}
	terminal := RunTerminal(to)
	switch from {
	case RunStatusPlanning:
		return to == RunStatusExecuting || terminal
	case RunStatusExecuting:
		return to == RunStatusWaitingApproval || to == RunStatusPausing ||
			to == RunStatusPaused || to == RunStatusCanceling ||
			to == RunStatusCompleted || to == RunStatusCapped ||
			to == RunStatusFailed || to == RunStatusCanceled
	case RunStatusWaitingApproval:
		return to == RunStatusExecuting || to == RunStatusPausing ||
			to == RunStatusPaused || to == RunStatusCanceling ||
			to == RunStatusCompleted || to == RunStatusCapped ||
			to == RunStatusFailed || to == RunStatusCanceled
	case RunStatusPausing:
		return to == RunStatusPaused || to == RunStatusExecuting ||
			to == RunStatusCanceling || terminal
	case RunStatusPaused:
		return to == RunStatusExecuting || to == RunStatusWaitingApproval || to == RunStatusCanceling || terminal
	case RunStatusCanceling:
		return to == RunStatusCanceled || to == RunStatusCompleted || to == RunStatusFailed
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
	PendingGateCount    int    `json:"pendingGateCount"`
	ErrorKind           string `json:"errorKind,omitempty"`
	OutcomeJSON         string `json:"outcomeJson,omitempty"`
	CreatedAt           int64  `json:"createdAt"`
	StartedAt           *int64 `json:"startedAt,omitempty"`
	FinishedAt          *int64 `json:"finishedAt,omitempty"`
}

// RunEvent is one safe, metadata-only timeline entry for a Run.
type RunEvent struct {
	ID         int64  `json:"id"`
	RunID      string `json:"runId"`
	Kind       string `json:"kind"`
	Label      string `json:"label"`
	TaskID     string `json:"taskId,omitempty"`
	AgentID    string `json:"agentId,omitempty"`
	CreatedAt  int64  `json:"createdAt"`
	DetailJSON string `json:"detailJson,omitempty"`
}

// RunFilter filters the bounded Run inventory query.
type RunFilter struct {
	ProjectID string
	Status    string
	Trigger   string
	Query     string
	Limit     int
}

const runColumns = `id, conversation_id, project_id, trigger, parent_run_id,
	initiating_message_id, playbook_id, resumed_task_id, status,
	pending_gate_count, error_kind, outcome_json, created_at, started_at, finished_at`

const runColumnsR = `r.id, r.conversation_id, r.project_id, r.trigger, r.parent_run_id,
	r.initiating_message_id, r.playbook_id, r.resumed_task_id, r.status,
	r.pending_gate_count, r.error_kind, r.outcome_json, r.created_at,
	r.started_at, r.finished_at`

func scanRun(scan func(...any) error) (Run, error) {
	var r Run
	var conv, parent, initMsg, playbook, resumed, errKind sql.NullString
	var started, finished sql.NullInt64
	if err := scan(&r.ID, &conv, &r.ProjectID, &r.Trigger, &parent,
		&initMsg, &playbook, &resumed, &r.Status, &r.PendingGateCount,
		&errKind, &r.OutcomeJSON, &r.CreatedAt, &started, &finished); err != nil {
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
	if r.Trigger != "" && !ValidRunTrigger(r.Trigger) {
		return Run{}, fmt.Errorf("store: invalid run trigger %q", r.Trigger)
	}
	if r.CreatedAt == 0 {
		r.CreatedAt = time.Now().Unix()
	}
	if r.OutcomeJSON == "" {
		r.OutcomeJSON = "{}"
	}
	_, err := d.ExecContext(ctx, `
		INSERT INTO runs (id, conversation_id, project_id, trigger, parent_run_id,
			initiating_message_id, playbook_id, resumed_task_id, status,
			pending_gate_count, error_kind, outcome_json, created_at, started_at, finished_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, NullString(r.ConversationID), r.ProjectID, r.Trigger, NullString(r.ParentRunID),
		NullString(r.InitiatingMessageID), NullString(r.PlaybookID), NullString(r.ResumedTaskID),
		r.Status, r.PendingGateCount, r.ErrorKind, r.OutcomeJSON, r.CreatedAt, r.StartedAt, r.FinishedAt)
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

// ListRunsFiltered lists Runs with optional project/status/trigger filters
// and metadata-only search (ids, project/conversation/playbook, title,
// trigger, status). It never searches message content, tool params, or
// evidence.
func (d *DB) ListRunsFiltered(ctx context.Context, f RunFilter) ([]Run, error) {
	if f.Status != "" && !ValidRunStatus(f.Status) {
		return nil, fmt.Errorf("store: invalid run status %q", f.Status)
	}
	if f.Trigger != "" && !ValidRunTrigger(f.Trigger) {
		return nil, fmt.Errorf("store: invalid run trigger %q", f.Trigger)
	}
	if f.Limit <= 0 {
		f.Limit = 50
	}
	if f.Limit > 500 {
		f.Limit = 500
	}
	var where []string
	var args []any
	if f.ProjectID != "" {
		where = append(where, "r.project_id = ?")
		args = append(args, f.ProjectID)
	}
	if f.Status != "" {
		where = append(where, "r.status = ?")
		args = append(args, f.Status)
	}
	if f.Trigger != "" {
		where = append(where, "r.trigger = ?")
		args = append(args, f.Trigger)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		if len(q) > 200 {
			q = q[:200]
		}
		q = "%" + strings.ToLower(q) + "%"
		cols := []string{
			"r.id", "r.project_id", "COALESCE(r.conversation_id, '')",
			"COALESCE(r.playbook_id, '')", "COALESCE(r.parent_run_id, '')",
			"COALESCE(r.resumed_task_id, '')", "COALESCE(r.initiating_message_id, '')",
			"r.trigger", "r.status", "COALESCE(c.title, '')",
		}
		parts := make([]string, 0, len(cols))
		for _, c := range cols {
			parts = append(parts, "LOWER("+c+") LIKE ?")
			args = append(args, q)
		}
		where = append(where, "("+strings.Join(parts, " OR ")+")")
	}
	query := `SELECT ` + runColumnsR + ` FROM runs r
		LEFT JOIN conversations c ON c.id = r.conversation_id`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY r.created_at DESC, r.id DESC LIMIT ?"
	args = append(args, f.Limit)
	rows, err := d.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list filtered runs: %w", err)
	}
	return scanRuns(rows)
}

// FindGateResumeRun returns the existing gate_resume continuation for a
// parked task, if any. Used to keep repeated late-approval notifications
// idempotent.
func (d *DB) FindGateResumeRun(ctx context.Context, resumedTaskID string) (Run, bool, error) {
	if resumedTaskID == "" {
		return Run{}, false, nil
	}
	r, err := scanRun(d.QueryRowContext(ctx,
		`SELECT `+runColumns+` FROM runs
		 WHERE trigger = ? AND resumed_task_id = ?
		 ORDER BY created_at DESC, id DESC LIMIT 1`,
		RunTriggerGateResume, resumedTaskID).Scan)
	if err == sql.ErrNoRows {
		return Run{}, false, nil
	}
	if err != nil {
		return Run{}, false, fmt.Errorf("store: find gate resume run: %w", err)
	}
	return r, true, nil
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

// ListRunsByParent returns direct child Runs (continuation/retry/resume).
func (d *DB) ListRunsByParent(ctx context.Context, parentRunID string, limit int) ([]Run, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	rows, err := d.QueryContext(ctx,
		`SELECT `+runColumns+` FROM runs WHERE parent_run_id = ?
		 ORDER BY created_at ASC, id ASC LIMIT ?`, parentRunID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list child runs: %w", err)
	}
	return scanRuns(rows)
}

// ListNonTerminalRuns returns Runs that were live when a process stopped.
func (d *DB) ListNonTerminalRuns(ctx context.Context) ([]Run, error) {
	rows, err := d.QueryContext(ctx,
		`SELECT `+runColumns+` FROM runs
		 WHERE status NOT IN (?, ?, ?, ?) ORDER BY created_at ASC`,
		RunStatusCompleted, RunStatusCapped, RunStatusFailed, RunStatusCanceled)
	if err != nil {
		return nil, fmt.Errorf("store: list non-terminal runs: %w", err)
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
// metadata. Empty errorKind/outcomeJSON preserve existing values.
// Terminal states cannot transition to another state (including another
// terminal state); idempotent same-state updates are allowed.
func (d *DB) UpdateRunStatus(ctx context.Context, id, status, errorKind, outcomeJSON string, startedAt, finishedAt *int64) error {
	if !ValidRunStatus(status) {
		return fmt.Errorf("store: invalid run status %q", status)
	}
	cur, err := d.GetRun(ctx, id)
	if err != nil {
		return err
	}
	if !ValidRunTransition(cur.Status, status) {
		if RunTerminal(cur.Status) {
			return fmt.Errorf("store: run %s is terminal (%s); cannot transition to %s", id, cur.Status, status)
		}
		return fmt.Errorf("store: invalid run transition %s -> %s", cur.Status, status)
	}
	if RunTerminal(status) && finishedAt == nil && cur.FinishedAt == nil {
		now := time.Now().Unix()
		finishedAt = &now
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

// AdjustRunPendingGates atomically adjusts pending_gate_count, clamped at
// zero, and returns the resulting count.
func (d *DB) AdjustRunPendingGates(ctx context.Context, id string, delta int) (int, error) {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("store: adjust pending gates: %w", err)
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `
		UPDATE runs SET pending_gate_count = MAX(0, pending_gate_count + ?)
		WHERE id = ?`, delta, id)
	if err != nil {
		return 0, fmt.Errorf("store: adjust pending gates: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, fmt.Errorf("store: run %s not found", id)
	}
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT pending_gate_count FROM runs WHERE id = ?`, id).Scan(&count); err != nil {
		return 0, fmt.Errorf("store: read pending gates: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("store: commit pending gates: %w", err)
	}
	return count, nil
}

// SetRunPendingGateCount overwrites the pending gate counter (used by
// restart recovery after pending tasks are closed).
func (d *DB) SetRunPendingGateCount(ctx context.Context, id string, count int) error {
	if count < 0 {
		count = 0
	}
	if _, err := d.ExecContext(ctx, `UPDATE runs SET pending_gate_count = ? WHERE id = ?`, count, id); err != nil {
		return fmt.Errorf("store: set pending gates: %w", err)
	}
	return nil
}

// AppendRunEvent adds one metadata-only timeline entry.
func (d *DB) AppendRunEvent(ctx context.Context, e RunEvent) (RunEvent, error) {
	if e.CreatedAt == 0 {
		e.CreatedAt = time.Now().Unix()
	}
	if e.DetailJSON == "" {
		e.DetailJSON = "{}"
	}
	res, err := d.ExecContext(ctx, `
		INSERT INTO run_events (run_id, kind, label, task_id, agent_id, created_at, detail_json)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		e.RunID, e.Kind, e.Label, e.TaskID, e.AgentID, e.CreatedAt, e.DetailJSON)
	if err != nil {
		return RunEvent{}, fmt.Errorf("store: append run event: %w", err)
	}
	id, _ := res.LastInsertId()
	e.ID = id
	return e, nil
}

// ListRunEvents returns timeline entries oldest first.
func (d *DB) ListRunEvents(ctx context.Context, runID string, limit int) ([]RunEvent, error) {
	if limit <= 0 {
		limit = 500
	}
	if limit > 2000 {
		limit = 2000
	}
	rows, err := d.QueryContext(ctx, `
		SELECT id, run_id, kind, label, task_id, agent_id, created_at, detail_json
		FROM run_events WHERE run_id = ? ORDER BY id ASC LIMIT ?`, runID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list run events: %w", err)
	}
	defer rows.Close()
	out := make([]RunEvent, 0, 32)
	for rows.Next() {
		var e RunEvent
		if err := rows.Scan(&e.ID, &e.RunID, &e.Kind, &e.Label,
			&e.TaskID, &e.AgentID, &e.CreatedAt, &e.DetailJSON); err != nil {
			return nil, fmt.Errorf("store: scan run event: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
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

// ListTasksByRun returns tasks associated with a Run, oldest first.
func (d *DB) ListTasksByRun(ctx context.Context, runID string, limit int) ([]Task, error) {
	if limit <= 0 {
		limit = 200
	}
	if limit > 1000 {
		limit = 1000
	}
	rows, err := d.QueryContext(ctx,
		taskSelect()+` WHERE run_id = ? ORDER BY created_at ASC, id ASC LIMIT ?`, runID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list run tasks: %w", err)
	}
	defer rows.Close()
	return scanTasks(rows)
}

// ListAgentsByRun returns agents associated with a Run, oldest first.
func (d *DB) ListAgentsByRun(ctx context.Context, runID string) ([]Agent, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT id, conversation_id, parent_id, role, objective, status,
		       created_at, finished_at, COALESCE(run_id, '')
		FROM agents WHERE run_id = ? ORDER BY created_at ASC, id ASC`, runID)
	if err != nil {
		return nil, fmt.Errorf("store: list run agents: %w", err)
	}
	return scanAgents(rows)
}

// ListAgentsRecent returns the most recent persisted agents across all
// conversations for the global Operations inventory.
func (d *DB) ListAgentsRecent(ctx context.Context, limit int) ([]Agent, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	rows, err := d.QueryContext(ctx, `
		SELECT id, conversation_id, parent_id, role, objective, status,
		       created_at, finished_at, COALESCE(run_id, '')
		FROM agents ORDER BY created_at DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list recent agents: %w", err)
	}
	return scanAgents(rows)
}

// ListMessagesByRun returns messages associated with a Run, oldest first.
func (d *DB) ListMessagesByRun(ctx context.Context, runID string, limit int) ([]Message, error) {
	if limit <= 0 {
		limit = 200
	}
	if limit > 1000 {
		limit = 1000
	}
	rows, err := d.QueryContext(ctx, `
		SELECT id, conversation_id, role, content,
		       COALESCE(reasoning, ''),
		       COALESCE(tool_calls, '[]'),
		       COALESCE(tool_results, '[]'),
		       COALESCE(attachments, '[]'),
		       COALESCE(error_kind, ''),
		       COALESCE(run_id, ''),
		       created_at
		FROM messages WHERE run_id = ? ORDER BY created_at ASC, id ASC LIMIT ?`, runID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list run messages: %w", err)
	}
	defer rows.Close()
	out := make([]Message, 0, 16)
	for rows.Next() {
		var m Message
		var tc, tr, att string
		if err := rows.Scan(&m.ID, &m.ConversationID, &m.Role, &m.Content,
			&m.Reasoning, &tc, &tr, &att, &m.ErrorKind, &m.RunID, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// CountRunRelations returns task/agent counts (total and active) for a Run.
func (d *DB) CountRunRelations(ctx context.Context, runID string) (tasks, activeTasks, agents, activeAgents int, err error) {
	if err = d.QueryRowContext(ctx, `
		SELECT COUNT(*),
		       COALESCE(SUM(CASE WHEN status IN ('queued','running','canceling','paused','pending_confirmation') THEN 1 ELSE 0 END), 0)
		FROM tasks WHERE run_id = ?`, runID).Scan(&tasks, &activeTasks); err != nil {
		return 0, 0, 0, 0, fmt.Errorf("store: count run tasks: %w", err)
	}
	if err = d.QueryRowContext(ctx, `
		SELECT COUNT(*),
		       COALESCE(SUM(CASE WHEN status IN ('idle','running','waiting') THEN 1 ELSE 0 END), 0)
		FROM agents WHERE run_id = ?`, runID).Scan(&agents, &activeAgents); err != nil {
		return 0, 0, 0, 0, fmt.Errorf("store: count run agents: %w", err)
	}
	return tasks, activeTasks, agents, activeAgents, nil
}
