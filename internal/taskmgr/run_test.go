package taskmgr

import (
	"context"
	"testing"
	"time"

	"agent1337/internal/registry"
	"agent1337/internal/runstate"
	"agent1337/internal/store"
)

func TestPauseResumePreservesRunID(t *testing.T) {
	m, db := newTestManager(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	m.Start(ctx)

	runs := runstate.New(db, nil)
	run, err := runs.Create(ctx, store.Run{ProjectID: "ws_pause", Trigger: store.RunTriggerPlaybook, PlaybookID: "pb"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runs.Start(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	tool := fakeTool("run_state_pause", 80*time.Millisecond)
	registry.Register(tool)
	task, err := m.SubmitExtraWithRun(tool, map[string]any{}, "", run.ID, nil)
	if err != nil {
		t.Fatalf("SubmitExtraWithRun: %v", err)
	}
	row, err := db.GetTask(ctx, task.ID)
	if err != nil || row.RunID != run.ID {
		t.Fatalf("task run link = %+v/%v", row, err)
	}
	waitStatus(t, m, task.ID, StatusRunning)
	if err := m.Pause(task.ID); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	runRow, _ := db.GetRun(ctx, run.ID)
	if runRow.ID != run.ID || runRow.Status != store.RunStatusPaused {
		t.Fatalf("run after pause = %+v, want same ID paused", runRow)
	}
	if err := m.Resume(task.ID); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	runRow, _ = db.GetRun(ctx, run.ID)
	if runRow.ID != run.ID || runRow.Status != store.RunStatusExecuting {
		t.Fatalf("run after resume = %+v, want same ID executing", runRow)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		row, _ := db.GetTask(ctx, task.ID)
		if row.Status == "completed" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("task did not complete after resume")
}

func TestPendingGateCountAndCancelIdempotence(t *testing.T) {
	m, db := newTestManager(t)
	ctx := context.Background()
	runs := runstate.New(db, nil)
	run, err := runs.Create(ctx, store.Run{ProjectID: "ws_gate", Trigger: store.RunTriggerPlaybook, PlaybookID: "pb"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runs.Start(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	conv, err := db.CreateConversation(ctx, "gate run", "")
	if err != nil {
		t.Fatal(err)
	}
	task, err := m.SubmitPendingExtraWithRun(gateTool(), map[string]any{}, conv.ID, run.ID, gateVerdict(), nil)
	if err != nil {
		t.Fatalf("SubmitPendingExtraWithRun: %v", err)
	}
	row, _ := db.GetRun(ctx, run.ID)
	if row.PendingGateCount != 1 {
		t.Fatalf("pending gates after park = %d, want 1", row.PendingGateCount)
	}
	if err := m.Cancel(task.ID); err != nil {
		t.Fatalf("Cancel pending: %v", err)
	}
	row, _ = db.GetRun(ctx, run.ID)
	if row.PendingGateCount != 0 {
		t.Fatalf("pending gates after cancel = %d, want 0", row.PendingGateCount)
	}
	if err := m.Cancel(task.ID); err == nil {
		t.Fatal("duplicate cancel accepted")
	}
	if err := m.Approve(task.ID); err == nil {
		t.Fatal("approve after cancel-pending accepted")
	}
	if err := m.Deny(task.ID, "late"); err == nil {
		t.Fatal("deny after cancel-pending accepted")
	}
	row, _ = db.GetRun(ctx, run.ID)
	if row.PendingGateCount != 0 {
		t.Fatalf("duplicate decisions changed pending count: %d", row.PendingGateCount)
	}
}

func TestPauseResumeWithMultipleTasksKeepsRunStatusTruthful(t *testing.T) {
	m, db := newTestManager(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	m.Start(ctx)

	runs := runstate.New(db, nil)
	run, err := runs.Create(ctx, store.Run{ProjectID: "ws_multi_pause", Trigger: store.RunTriggerPlaybook, PlaybookID: "pb"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runs.Start(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	tool := fakeTool("run_state_multi_pause", 150*time.Millisecond)
	registry.Register(tool)
	t1, err := m.SubmitExtraWithRun(tool, map[string]any{}, "", run.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	t2, err := m.SubmitExtraWithRun(tool, map[string]any{}, "", run.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, m, t1.ID, StatusRunning)
	waitStatus(t, m, t2.ID, StatusRunning)

	// Pausing one task must not claim the whole Run is paused while a sibling
	// task is still running.
	if err := m.Pause(t1.ID); err != nil {
		t.Fatalf("Pause t1: %v", err)
	}
	row, _ := db.GetRun(ctx, run.ID)
	if row.Status != store.RunStatusExecuting {
		t.Fatalf("run status after pausing one of two running tasks = %s, want executing", row.Status)
	}
	if t1.GetStatus() != StatusPaused || t2.GetStatus() != StatusRunning {
		t.Fatalf("task statuses after pausing t1 = %s/%s, want paused/running", t1.GetStatus(), t2.GetStatus())
	}
	if err := m.Pause(t2.ID); err != nil {
		t.Fatalf("Pause t2: %v", err)
	}
	row, _ = db.GetRun(ctx, run.ID)
	if row.Status != store.RunStatusPaused {
		t.Fatalf("run status after pausing all tasks = %s, want paused", row.Status)
	}
	if t1.GetStatus() != StatusPaused || t2.GetStatus() != StatusPaused {
		t.Fatalf("task statuses after both pause = %s/%s", t1.GetStatus(), t2.GetStatus())
	}
	if err := m.Resume(t1.ID); err != nil {
		t.Fatalf("Resume t1: %v", err)
	}
	row, _ = db.GetRun(ctx, run.ID)
	if row.Status != store.RunStatusExecuting {
		t.Fatalf("run status after resuming one task = %s, want executing", row.Status)
	}
	if t1.GetStatus() != StatusRunning || t2.GetStatus() != StatusPaused {
		t.Fatalf("task statuses after resuming t1 = %s/%s, want running/paused", t1.GetStatus(), t2.GetStatus())
	}
	if err := m.Resume(t2.ID); err != nil {
		t.Fatalf("Resume t2: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		r1, _ := db.GetTask(ctx, t1.ID)
		r2, _ := db.GetTask(ctx, t2.ID)
		if r1.Status == "completed" && r2.Status == "completed" {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("multi-task Run did not complete after both resumes")
}
