package main

import (
	"context"
	"path/filepath"
	"testing"

	"agent1337/internal/agent"
	"agent1337/internal/gateway"
	"agent1337/internal/llm"
	"agent1337/internal/runstate"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
)

func TestRunAndTaskRestartRecovery(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.db")
	ctx := context.Background()
	db1, err := store.Open(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	conv, err := db1.CreateConversation(ctx, "recover", "ws_recover")
	if err != nil {
		t.Fatal(err)
	}
	active, err := db1.InsertRun(ctx, store.Run{
		ConversationID: conv.ID, ProjectID: "ws_recover",
		Trigger: store.RunTriggerUserMessage, Status: store.RunStatusWaitingApproval, PendingGateCount: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	completed, err := db1.InsertRun(ctx, store.Run{
		ConversationID: conv.ID, ProjectID: "ws_recover",
		Trigger: store.RunTriggerPlaybook, PlaybookID: "pb_done", Status: store.RunStatusCompleted,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db1.CreateTask(ctx, store.Task{
		ID: "t_recover_pending", ConversationID: &conv.ID, RunID: active.ID,
		Tool: "shell_run", ToolVersion: "1.0.0", Status: "pending_confirmation",
		Params: "{}", Workdir: filepath.Join(dir, "Results", "t_recover_pending.tmp"),
		CreatedAt: 10, GateLevel: "high", GateReason: "approval", GateSubject: "cmd",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db1.AppendRunEvent(ctx, store.RunEvent{RunID: active.ID, Kind: "created", Label: "Run created"}); err != nil {
		t.Fatal(err)
	}
	if err := db1.InsertAgent(ctx, store.Agent{
		ID: "ag_recover_stale", ConversationID: conv.ID, RunID: active.ID,
		Role: store.AgentRoleOrchestrator, Objective: "orchestrator",
		Status: store.AgentStatusRunning, CreatedAt: 10,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db1.Close(); err != nil {
		t.Fatal(err)
	}

	db2, err := store.Open(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	tasks := taskmgr.New(db2, dir, nil)
	recoveredTasks := tasks.Recover()
	if len(recoveredTasks) != 1 || recoveredTasks[0] != "t_recover_pending" {
		t.Fatalf("recovered tasks = %v", recoveredTasks)
	}
	if err := tasks.Approve("t_recover_pending"); err == nil {
		t.Fatal("recovered pending gate was reusable after restart")
	}
	taskRow, err := db2.GetTask(ctx, "t_recover_pending")
	if err != nil || taskRow.Status != "canceled" || taskRow.FailReason == nil || *taskRow.FailReason != "not_approved_app_closed" {
		t.Fatalf("recovered pending task = %+v/%v", taskRow, err)
	}
	if taskRow.RunID != active.ID {
		t.Fatalf("task run link changed on recovery: %q", taskRow.RunID)
	}
	gw := gateway.New(db2, nil, tasks, nil)
	agentRT := agent.New(gw, db2, func(context.Context) (*llm.Client, error) { return nil, nil }, nil, nil)
	if err := agentRT.Recovery(ctx); err != nil {
		t.Fatalf("agent recovery: %v", err)
	}
	staleAgent, err := db2.GetAgent(ctx, "ag_recover_stale")
	if err != nil || staleAgent.Status != store.AgentStatusCanceled || staleAgent.RunID != active.ID {
		t.Fatalf("recovered stale agent = %+v/%v", staleAgent, err)
	}
	if activeAgents, err := db2.CountActiveAgents(ctx, conv.ID); err != nil || activeAgents != 0 {
		t.Fatalf("active agents after recovery = %d/%v, want 0", activeAgents, err)
	}
	runs := runstate.New(db2, nil)
	recoveredRuns, err := runs.Recover(ctx)
	if err != nil || len(recoveredRuns) != 1 || recoveredRuns[0] != active.ID {
		t.Fatalf("recovered runs = %v/%v", recoveredRuns, err)
	}
	got, err := db2.GetRun(ctx, active.ID)
	if err != nil || got.Status != store.RunStatusFailed || got.ErrorKind != "interrupted" ||
		got.PendingGateCount != 0 || got.FinishedAt == nil {
		t.Fatalf("recovered active run = %+v/%v", got, err)
	}
	done, err := db2.GetRun(ctx, completed.ID)
	if err != nil || done.Status != store.RunStatusCompleted {
		t.Fatalf("terminal run changed on recovery = %+v/%v", done, err)
	}
	events, _ := db2.ListRunEvents(ctx, active.ID, 100)
	foundRecovered := false
	foundGateDenied := false
	for _, e := range events {
		if e.Kind == "recovered" {
			foundRecovered = true
		}
		if e.Kind == "gate.denied" && e.TaskID == "t_recover_pending" {
			foundGateDenied = true
		}
	}
	if !foundRecovered || !foundGateDenied {
		t.Fatalf("recovery timeline incomplete (recovered=%v gateDenied=%v): %+v", foundRecovered, foundGateDenied, events)
	}
	if err := db2.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopen again: recovered status is durable and recovery is idempotent.
	db3, err := store.Open(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db3.Close()
	got, err = db3.GetRun(ctx, active.ID)
	if err != nil || got.Status != store.RunStatusFailed || got.ErrorKind != "interrupted" {
		t.Fatalf("run after second restart = %+v/%v", got, err)
	}
	ids, err := runstate.New(db3, nil).Recover(ctx)
	if err != nil || len(ids) != 0 {
		t.Fatalf("second recovery = %v/%v", ids, err)
	}
	events, _ = db3.ListRunEvents(ctx, active.ID, 100)
	recoveredEvents := 0
	for _, e := range events {
		if e.Kind == "recovered" {
			recoveredEvents++
		}
	}
	if recoveredEvents != 1 {
		t.Fatalf("recovery event count = %d, want 1", recoveredEvents)
	}
}
