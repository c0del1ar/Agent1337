package store

import (
	"context"
	"testing"
)

func TestRunsContractAndLegacyNullLinks(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "run test", "")
	if err != nil {
		t.Fatal(err)
	}

	// Legacy-style rows without run_id remain readable and default to "".
	convID := conv.ID
	if err := db.CreateTask(ctx, Task{
		ID: "t_legacy", ConversationID: &convID, Tool: "discover_hosts",
		ToolVersion: "1.0.0", Status: "completed", CreatedAt: 1, Workdir: "/tmp/t",
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertAgent(ctx, Agent{
		ID: "ag_legacy", ConversationID: conv.ID, Role: AgentRoleOrchestrator,
		Objective: "test", Status: AgentStatusDone, CreatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertMessage(ctx, Message{
		ID: "m_legacy", ConversationID: conv.ID, Role: "user", Content: "hi", CreatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if task, err := db.GetTask(ctx, "t_legacy"); err != nil || task.RunID != "" {
		t.Fatalf("legacy task = %+v/%v", task, err)
	}
	if agent, err := db.GetAgent(ctx, "ag_legacy"); err != nil || agent.RunID != "" {
		t.Fatalf("legacy agent = %+v/%v", agent, err)
	}
	if msgs, err := db.ListMessages(ctx, conv.ID); err != nil || len(msgs) != 1 || msgs[0].RunID != "" {
		t.Fatalf("legacy messages = %+v/%v", msgs, err)
	}

	// Status validation: queued is not a Run status.
	if _, err := db.InsertRun(ctx, Run{ProjectID: "ws_1", Status: "queued"}); err == nil {
		t.Fatal("InsertRun accepted queued status")
	}
	for _, s := range []string{"completed", "capped", "failed", "canceled"} {
		if !RunTerminal(s) {
			t.Errorf("RunTerminal(%q) = false", s)
		}
	}
	if RunTerminal(RunStatusWaitingApproval) {
		t.Error("waiting_approval must not be terminal")
	}

	run, err := db.InsertRun(ctx, Run{
		ConversationID: conv.ID, ProjectID: "ws_1", Trigger: RunTriggerUserMessage,
		InitiatingMessageID: "m_legacy", Status: RunStatusExecuting,
	})
	if err != nil {
		t.Fatalf("InsertRun: %v", err)
	}
	if run.ID == "" || run.CreatedAt == 0 || run.OutcomeJSON != "{}" {
		t.Fatalf("generated run fields = %+v", run)
	}
	if err := db.SetTaskRunID(ctx, "t_legacy", run.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAgentRunID(ctx, "ag_legacy", run.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.SetMessageRunID(ctx, "m_legacy", run.ID); err != nil {
		t.Fatal(err)
	}
	if task, _ := db.GetTask(ctx, "t_legacy"); task.RunID != run.ID {
		t.Errorf("task runId = %q, want %q", task.RunID, run.ID)
	}
	if agent, _ := db.GetAgent(ctx, "ag_legacy"); agent.RunID != run.ID {
		t.Errorf("agent runId = %q, want %q", agent.RunID, run.ID)
	}
	if msgs, _ := db.ListMessages(ctx, conv.ID); len(msgs) != 1 || msgs[0].RunID != run.ID {
		t.Errorf("message runId not linked: %+v", msgs)
	}

	list, err := db.ListRuns(ctx, "ws_1", 10)
	if err != nil || len(list) != 1 || list[0].ID != run.ID {
		t.Fatalf("ListRuns = %+v/%v", list, err)
	}
	if other, _ := db.ListRuns(ctx, "ws_2", 10); len(other) != 0 {
		t.Errorf("ListRuns project filter leaked: %+v", other)
	}
	if byConv, _ := db.ListRunsByConversation(ctx, conv.ID, 10); len(byConv) != 1 {
		t.Errorf("ListRunsByConversation = %+v", byConv)
	}

	if err := db.UpdateRunStatus(ctx, run.ID, "bogus", "", "", nil, nil); err == nil {
		t.Error("UpdateRunStatus accepted invalid status")
	}
	started := int64(50)
	finished := int64(60)
	if err := db.UpdateRunStatus(ctx, run.ID, RunStatusCompleted, "", `{"ok":true}`, &started, &finished); err != nil {
		t.Fatalf("UpdateRunStatus: %v", err)
	}
	got, err := db.GetRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != RunStatusCompleted || got.StartedAt == nil || *got.StartedAt != 50 ||
		got.FinishedAt == nil || *got.FinishedAt != 60 || got.OutcomeJSON != `{"ok":true}` {
		t.Fatalf("updated run = %+v", got)
	}

	// Deleting the conversation detaches the run rather than deleting it.
	if err := db.DeleteConversation(ctx, conv.ID); err != nil {
		t.Fatal(err)
	}
	got, err = db.GetRun(ctx, run.ID)
	if err != nil || got.ConversationID != "" {
		t.Fatalf("run after conversation delete = %+v/%v", got, err)
	}
}
