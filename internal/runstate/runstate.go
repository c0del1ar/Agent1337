// Package runstate owns the persisted Run lifecycle shared by the agent
// runtime, task manager, and Playbook runner. It is intentionally a thin
// layer over internal/store: no execution/tool/scheduling logic lives here,
// and every timeline event is metadata-only (never tool params, traffic
// bodies, or evidence content).
package runstate

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"agent1337/internal/store"
)

// EventPayload is emitted as "run:event" for live timeline updates.
type EventPayload struct {
	RunID string         `json:"runId"`
	Event store.RunEvent `json:"event"`
}

// Service coordinates Run persistence and Run lifecycle events.
type Service struct {
	db   *store.DB
	log  *slog.Logger
	emit func(string, any)
}

// New creates a Run lifecycle service over db.
func New(db *store.DB, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{db: db, log: logger}
}

// SetEmitter installs the frontend event sink. The callback is optional
// (unit tests and startup recovery run without Wails).
func (s *Service) SetEmitter(fn func(string, any)) { s.emit = fn }

func (s *Service) emitEvent(name string, payload any) {
	if s.emit != nil {
		s.emit(name, payload)
	}
}

func (s *Service) emitRun(r store.Run) { s.emitEvent("run:update", r) }

// Touch re-emits the persisted Run after metadata changes.
func (s *Service) Touch(ctx context.Context, runID string) {
	if runID == "" {
		return
	}
	r, err := s.db.GetRun(ctx, runID)
	if err != nil {
		return
	}
	s.emitRun(r)
}

// Create inserts a planning Run with effective project association.
// Conversation-backed Runs derive the project from the conversation; a
// Playbook Run requires an explicit registered project and optional
// conversation belongs to that project.
func (s *Service) Create(ctx context.Context, r store.Run) (store.Run, error) {
	if !store.ValidRunTrigger(r.Trigger) {
		return store.Run{}, fmt.Errorf("runstate: invalid trigger %q", r.Trigger)
	}
	if r.ConversationID != "" {
		conv, err := s.db.GetConversation(ctx, r.ConversationID)
		if err != nil {
			return store.Run{}, fmt.Errorf("runstate: conversation not found: %w", err)
		}
		if r.ProjectID != "" && r.ProjectID != conv.WorkspaceID {
			return store.Run{}, fmt.Errorf("runstate: conversation %s does not belong to project %s", r.ConversationID, r.ProjectID)
		}
		r.ProjectID = conv.WorkspaceID
	}
	if r.Trigger == store.RunTriggerPlaybook && r.ProjectID == "" {
		return store.Run{}, fmt.Errorf("runstate: playbook run requires a project")
	}
	r.Status = store.RunStatusPlanning
	r.PendingGateCount = 0
	r.ErrorKind = ""
	r.OutcomeJSON = "{}"
	r.StartedAt = nil
	r.FinishedAt = nil
	r.CreatedAt = 0
	run, err := s.db.InsertRun(ctx, r)
	if err != nil {
		return store.Run{}, err
	}
	s.emitRun(run)
	_, _ = s.AddEvent(ctx, run.ID, "created", "Run created", "", "", nil)
	return run, nil
}

// Start transitions a planning Run to executing and records started_at.
func (s *Service) Start(ctx context.Context, runID string) (store.Run, error) {
	if runID == "" {
		return store.Run{}, nil
	}
	cur, err := s.db.GetRun(ctx, runID)
	if err != nil {
		return store.Run{}, err
	}
	if cur.Status == store.RunStatusExecuting {
		return cur, nil
	}
	if cur.Status != store.RunStatusPlanning {
		return cur, fmt.Errorf("runstate: run %s status %s cannot start", runID, cur.Status)
	}
	now := time.Now().Unix()
	if err := s.db.UpdateRunStatus(ctx, runID, store.RunStatusExecuting, "", "{}", &now, nil); err != nil {
		return store.Run{}, err
	}
	_, _ = s.AddEvent(ctx, runID, "status", "Execution started", "", "", map[string]any{"status": store.RunStatusExecuting})
	updated, err := s.db.GetRun(ctx, runID)
	if err == nil {
		s.emitRun(updated)
	}
	return updated, err
}

// CommitChatResponse publishes the Run only after its final message is durable.
func (s *Service) CommitChatResponse(ctx context.Context, message store.Message, status string) error {
	if err := s.db.CommitChatResponse(ctx, message, status); err != nil {
		return err
	}
	if message.RunID != "" {
		_, _ = s.AddEvent(ctx, message.RunID, "status", "Run "+status, "", "", map[string]any{"status": status})
		if run, err := s.db.GetRun(ctx, message.RunID); err == nil {
			s.emitRun(run)
		}
	}
	return nil
}

// Transition updates a non-terminal Run to a new lifecycle state.
func (s *Service) Transition(ctx context.Context, runID, status, errorKind string, outcome map[string]any) (store.Run, error) {
	if runID == "" {
		return store.Run{}, nil
	}
	cur, err := s.db.GetRun(ctx, runID)
	if err != nil {
		return store.Run{}, err
	}
	if cur.Status == status {
		return cur, nil
	}
	if store.RunTerminal(cur.Status) {
		return cur, fmt.Errorf("runstate: run %s is terminal (%s)", runID, cur.Status)
	}
	out := "{}"
	if len(outcome) > 0 {
		if b, merr := json.Marshal(outcome); merr == nil {
			out = string(b)
		}
	}
	var finished *int64
	if store.RunTerminal(status) {
		now := time.Now().Unix()
		finished = &now
	}
	if err := s.db.UpdateRunStatus(ctx, runID, status, errorKind, out, nil, finished); err != nil {
		return store.Run{}, err
	}
	label := "Run " + status
	if status == store.RunStatusWaitingApproval {
		label = "Waiting for approval"
	}
	_, _ = s.AddEvent(ctx, runID, "status", label, "", "", map[string]any{"status": status, "errorKind": errorKind})
	updated, err := s.db.GetRun(ctx, runID)
	if err == nil {
		s.emitRun(updated)
	}
	return updated, err
}

// Finish idempotently ends a Run. It never resurrects or rewrites a
// terminal Run.
func (s *Service) Finish(ctx context.Context, runID, status, errorKind string, outcome map[string]any) error {
	if runID == "" {
		return nil
	}
	cur, err := s.db.GetRun(ctx, runID)
	if err != nil {
		return err
	}
	if store.RunTerminal(cur.Status) {
		if cur.Status != status {
			s.log.Warn("runstate: ignoring terminal run transition", "run", runID, "from", cur.Status, "to", status)
		}
		return nil
	}
	_, err = s.Transition(ctx, runID, status, errorKind, outcome)
	return err
}

// AddEvent appends a metadata-only timeline entry and emits run:event.
func (s *Service) AddEvent(ctx context.Context, runID, kind, label, taskID, agentID string, detail map[string]any) (store.RunEvent, error) {
	if runID == "" {
		return store.RunEvent{}, nil
	}
	raw := "{}"
	if len(detail) > 0 {
		if b, err := json.Marshal(detail); err == nil {
			raw = string(b)
		}
	}
	e, err := s.db.AppendRunEvent(ctx, store.RunEvent{
		RunID: runID, Kind: kind, Label: label, TaskID: taskID, AgentID: agentID,
		CreatedAt: time.Now().Unix(), DetailJSON: raw,
	})
	if err != nil {
		s.log.Warn("runstate: append event", "run", runID, "kind", kind, "err", err)
		return store.RunEvent{}, err
	}
	s.emitEvent("run:event", EventPayload{RunID: runID, Event: e})
	return e, nil
}

// PendingGateAdded increments pending_gate_count for a newly parked task.
func (s *Service) PendingGateAdded(ctx context.Context, runID, taskID, tool string) {
	if runID == "" {
		return
	}
	if _, err := s.db.AdjustRunPendingGates(ctx, runID, 1); err != nil {
		s.log.Warn("runstate: pending gate increment", "run", runID, "task", taskID, "err", err)
		return
	}
	_, _ = s.AddEvent(ctx, runID, "gate.pending", "Approval required: "+tool, taskID, "", map[string]any{"tool": tool})
	s.Touch(ctx, runID)
}

// PendingGateResolved decrements pending_gate_count once per gate task.
func (s *Service) PendingGateResolved(ctx context.Context, runID, taskID, tool, decision, reason string) {
	if runID == "" {
		return
	}
	if _, err := s.db.AdjustRunPendingGates(ctx, runID, -1); err != nil {
		s.log.Warn("runstate: pending gate decrement", "run", runID, "task", taskID, "err", err)
		return
	}
	label := "Gate resolved: " + tool
	switch decision {
	case "approved":
		label = "Gate approved: " + tool
	case "denied":
		label = "Gate denied: " + tool
	case "canceled":
		label = "Gate canceled: " + tool
	}
	_, _ = s.AddEvent(ctx, runID, "gate."+decision, label, taskID, "", map[string]any{"tool": tool, "decision": decision, "reason": reason})
	s.Touch(ctx, runID)
}

// TaskCreated records a deterministic task invocation associated with a Run.
func (s *Service) TaskCreated(ctx context.Context, runID, taskID, tool string) {
	_, _ = s.AddEvent(ctx, runID, "task.created", "Task created: "+tool, taskID, "", map[string]any{"tool": tool})
}

// TaskStarted records task execution start.
func (s *Service) TaskStarted(ctx context.Context, runID, taskID, tool string) {
	_, _ = s.AddEvent(ctx, runID, "task.started", "Task started: "+tool, taskID, "", map[string]any{"tool": tool})
}

// TaskFinished records a terminal task status without exposing output or
// sensitive parameters.
func (s *Service) TaskFinished(ctx context.Context, runID, taskID, tool, status, failReason string) {
	_, _ = s.AddEvent(ctx, runID, "task.finished", "Task "+status+": "+tool, taskID, "", map[string]any{"tool": tool, "status": status, "failReason": failReason})
}

// PauseForRun transitions a non-terminal Run to paused (same Run ID).
func (s *Service) PauseForRun(ctx context.Context, runID string) {
	if runID == "" {
		return
	}
	cur, err := s.db.GetRun(ctx, runID)
	if err != nil || store.RunTerminal(cur.Status) {
		return
	}
	if cur.Status == store.RunStatusPaused || cur.Status == store.RunStatusPausing {
		return
	}
	if _, err := s.Transition(ctx, runID, store.RunStatusPausing, "", nil); err != nil {
		return
	}
	_, _ = s.Transition(ctx, runID, store.RunStatusPaused, "", nil)
}

// ResumeForRun returns a paused Run to executing (same Run ID).
func (s *Service) ResumeForRun(ctx context.Context, runID string) {
	if runID == "" {
		return
	}
	cur, err := s.db.GetRun(ctx, runID)
	if err != nil || store.RunTerminal(cur.Status) {
		return
	}
	if cur.Status == store.RunStatusPaused || cur.Status == store.RunStatusPausing {
		_, _ = s.Transition(ctx, runID, store.RunStatusExecuting, "", nil)
	}
}

// Recover closes Runs that were non-terminal when the app stopped. Task
// recovery closes pending gates separately, so the pending counter is reset.
func (s *Service) Recover(ctx context.Context) ([]string, error) {
	runs, err := s.db.ListNonTerminalRuns(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(runs))
	for _, r := range runs {
		_ = s.db.SetRunPendingGateCount(ctx, r.ID, 0)
		if err := s.Finish(ctx, r.ID, store.RunStatusFailed, "interrupted", map[string]any{"reason": "interrupted"}); err != nil {
			return out, err
		}
		_, _ = s.AddEvent(ctx, r.ID, "recovered", "Run interrupted by app restart", "", "", nil)
		out = append(out, r.ID)
	}
	return out, nil
}
