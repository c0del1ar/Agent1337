package runstate

import (
	"context"
	"path/filepath"
	"testing"

	"agent1337/internal/store"
)

func newTestService(t *testing.T) (*Service, *store.DB) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return New(db, nil), db
}

func TestCreateStartTransitionsAndPlaybookProjectRules(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "chat", "ws_1")
	if err != nil {
		t.Fatal(err)
	}
	run, err := svc.Create(ctx, store.Run{
		ConversationID: conv.ID, Trigger: store.RunTriggerUserMessage,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if run.ProjectID != "ws_1" || run.Status != store.RunStatusPlanning || run.OutcomeJSON != "{}" {
		t.Fatalf("created run = %+v", run)
	}
	started, err := svc.Start(ctx, run.ID)
	if err != nil || started.Status != store.RunStatusExecuting || started.StartedAt == nil {
		t.Fatalf("started = %+v/%v", started, err)
	}
	if _, err := svc.Transition(ctx, run.ID, store.RunStatusWaitingApproval, "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Transition(ctx, run.ID, store.RunStatusExecuting, "", nil); err != nil {
		t.Fatal(err)
	}
	if err := svc.Finish(ctx, run.ID, store.RunStatusCompleted, "", map[string]any{"reason": "complete"}); err != nil {
		t.Fatal(err)
	}
	// Finish is idempotent and never resurrects a terminal Run.
	if err := svc.Finish(ctx, run.ID, store.RunStatusExecuting, "", nil); err != nil {
		t.Fatalf("Finish after terminal should be no-op: %v", err)
	}
	done, _ := db.GetRun(ctx, run.ID)
	if done.Status != store.RunStatusCompleted || done.FinishedAt == nil {
		t.Fatalf("terminal run mutated = %+v", done)
	}
	events, _ := db.ListRunEvents(ctx, run.ID, 100)
	if len(events) == 0 || events[0].Kind != "created" {
		t.Fatalf("timeline = %+v", events)
	}

	// Playbook requires project; conversation optional and not fabricated.
	if _, err := svc.Create(ctx, store.Run{Trigger: store.RunTriggerPlaybook}); err == nil {
		t.Fatal("playbook Run accepted without project")
	}
	pbRun, err := svc.Create(ctx, store.Run{
		ProjectID: "ws_1", Trigger: store.RunTriggerPlaybook, PlaybookID: "pb_1",
	})
	if err != nil {
		t.Fatalf("playbook project-only Run: %v", err)
	}
	if pbRun.ConversationID != "" || pbRun.ProjectID != "ws_1" {
		t.Fatalf("playbook run = %+v", pbRun)
	}
	if _, err := svc.Create(ctx, store.Run{
		ConversationID: conv.ID, ProjectID: "ws_other", Trigger: store.RunTriggerPlaybook,
	}); err == nil {
		t.Fatal("playbook Run accepted conversation from another project")
	}
}

func TestPendingGateAccountingAndPauseResumeKeepRunID(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	run, err := svc.Create(ctx, store.Run{ProjectID: "ws_1", Trigger: store.RunTriggerPlaybook, PlaybookID: "pb"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Start(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	svc.PendingGateAdded(ctx, run.ID, "t1", "shell_run")
	svc.PendingGateAdded(ctx, run.ID, "t2", "write_file")
	got, _ := db.GetRun(ctx, run.ID)
	if got.PendingGateCount != 2 {
		t.Fatalf("pending gates = %d, want 2", got.PendingGateCount)
	}
	svc.PendingGateResolved(ctx, run.ID, "t1", "shell_run", "approved", "")
	got, _ = db.GetRun(ctx, run.ID)
	if got.PendingGateCount != 1 {
		t.Fatalf("pending gates after one decision = %d, want 1", got.PendingGateCount)
	}
	svc.PendingGateResolved(ctx, run.ID, "t2", "write_file", "denied", "denied_by_user")
	got, _ = db.GetRun(ctx, run.ID)
	if got.PendingGateCount != 0 {
		t.Fatalf("pending gates after both decisions = %d, want 0", got.PendingGateCount)
	}

	svc.PauseForRun(ctx, run.ID)
	got, _ = db.GetRun(ctx, run.ID)
	if got.ID != run.ID || got.Status != store.RunStatusPaused {
		t.Fatalf("paused run = %+v, want same ID paused", got)
	}
	svc.ResumeForRun(ctx, run.ID)
	got, _ = db.GetRun(ctx, run.ID)
	if got.ID != run.ID || got.Status != store.RunStatusExecuting {
		t.Fatalf("resumed run = %+v, want same ID executing", got)
	}
}

func TestRecoverClosesNonTerminalRuns(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	active, err := db.InsertRun(ctx, store.Run{ProjectID: "ws_1", Trigger: store.RunTriggerUserMessage, Status: store.RunStatusWaitingApproval, PendingGateCount: 2})
	if err != nil {
		t.Fatal(err)
	}
	done, err := db.InsertRun(ctx, store.Run{ProjectID: "ws_1", Trigger: store.RunTriggerPlaybook, Status: store.RunStatusCompleted})
	if err != nil {
		t.Fatal(err)
	}
	ids, err := svc.Recover(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != active.ID {
		t.Fatalf("recovered = %v, want [%s]", ids, active.ID)
	}
	got, _ := db.GetRun(ctx, active.ID)
	if got.Status != store.RunStatusFailed || got.ErrorKind != "interrupted" || got.PendingGateCount != 0 || got.FinishedAt == nil {
		t.Fatalf("recovered active run = %+v", got)
	}
	untouched, _ := db.GetRun(ctx, done.ID)
	if untouched.Status != store.RunStatusCompleted {
		t.Fatalf("completed run changed: %+v", untouched)
	}
	events, _ := db.ListRunEvents(ctx, active.ID, 100)
	foundRecovered := false
	for _, e := range events {
		if e.Kind == "recovered" {
			foundRecovered = true
		}
	}
	if !foundRecovered {
		t.Fatalf("missing recovered event: %+v", events)
	}
}
