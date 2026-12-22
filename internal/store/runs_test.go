package store

import (
	"context"
	"sync"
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

func TestRunLifecycleTerminalGuardEventsAndPendingGates(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "Lifecycle", "ws_life")
	if err != nil {
		t.Fatal(err)
	}
	run, err := db.InsertRun(ctx, Run{
		ConversationID: conv.ID, Trigger: RunTriggerUserMessage, Status: RunStatusPlanning,
	})
	if err != nil {
		t.Fatal(err)
	}
	started := int64(10)
	if err := db.UpdateRunStatus(ctx, run.ID, RunStatusExecuting, "", "{}", &started, nil); err != nil {
		t.Fatalf("planning -> executing: %v", err)
	}
	if err := db.UpdateRunStatus(ctx, run.ID, RunStatusWaitingApproval, "", "{}", nil, nil); err != nil {
		t.Fatalf("executing -> waiting_approval: %v", err)
	}
	if err := db.UpdateRunStatus(ctx, run.ID, RunStatusExecuting, "", "{}", nil, nil); err != nil {
		t.Fatalf("waiting_approval -> executing: %v", err)
	}
	finished := int64(20)
	if err := db.UpdateRunStatus(ctx, run.ID, RunStatusCompleted, "", `{"reason":"complete"}`, nil, &finished); err != nil {
		t.Fatalf("executing -> completed: %v", err)
	}
	// Terminal states are absorbing: no resurrect or terminal rewrite.
	if err := db.UpdateRunStatus(ctx, run.ID, RunStatusExecuting, "", "{}", nil, nil); err == nil {
		t.Fatal("completed run resurrected to executing")
	}
	if err := db.UpdateRunStatus(ctx, run.ID, RunStatusFailed, "x", "{}", nil, nil); err == nil {
		t.Fatal("completed run rewritten to failed")
	}
	got, err := db.GetRun(ctx, run.ID)
	if err != nil || got.Status != RunStatusCompleted || got.FinishedAt == nil {
		t.Fatalf("terminal run = %+v/%v", got, err)
	}

	// Pending gate count is clamped at zero and survives read/write.
	for i := 0; i < 2; i++ {
		if n, err := db.AdjustRunPendingGates(ctx, run.ID, 1); err != nil || n != i+1 {
			t.Fatalf("increment %d = %d/%v", i, n, err)
		}
	}
	if n, err := db.AdjustRunPendingGates(ctx, run.ID, -1); err != nil || n != 1 {
		t.Fatalf("decrement = %d/%v", n, err)
	}
	for i := 0; i < 3; i++ {
		if n, err := db.AdjustRunPendingGates(ctx, run.ID, -1); err != nil || n != 0 {
			t.Fatalf("clamp decrement %d = %d/%v", i, n, err)
		}
	}
	got, _ = db.GetRun(ctx, run.ID)
	if got.PendingGateCount != 0 {
		t.Fatalf("pending_gate_count = %d, want 0", got.PendingGateCount)
	}

	if _, err := db.AppendRunEvent(ctx, RunEvent{RunID: run.ID, Kind: "created", Label: "Run created"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.AppendRunEvent(ctx, RunEvent{RunID: run.ID, Kind: "task.created", Label: "Task created: port_scan", TaskID: "t1"}); err != nil {
		t.Fatal(err)
	}
	events, err := db.ListRunEvents(ctx, run.ID, 10)
	if err != nil || len(events) != 2 || events[0].Kind != "created" || events[1].TaskID != "t1" {
		t.Fatalf("events = %+v/%v", events, err)
	}
}

func TestRunFilteredSearchAndParentChildren(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "Sensitive chat title", "ws_a")
	if err != nil {
		t.Fatal(err)
	}
	parent, err := db.InsertRun(ctx, Run{
		ConversationID: conv.ID, ProjectID: "ws_a", Trigger: RunTriggerUserMessage, Status: RunStatusCompleted,
	})
	if err != nil {
		t.Fatal(err)
	}
	child, err := db.InsertRun(ctx, Run{
		ConversationID: conv.ID, ProjectID: "ws_a", Trigger: RunTriggerGateResume, ParentRunID: parent.ID,
		ResumedTaskID: "t_gate", Status: RunStatusExecuting,
	})
	if err != nil {
		t.Fatal(err)
	}
	other, err := db.InsertRun(ctx, Run{ProjectID: "ws_b", Trigger: RunTriggerPlaybook, PlaybookID: "pb_x", Status: RunStatusFailed})
	if err != nil {
		t.Fatal(err)
	}
	list, err := db.ListRunsFiltered(ctx, RunFilter{ProjectID: "ws_a"})
	if err != nil || len(list) != 2 {
		t.Fatalf("project filter = %+v/%v", list, err)
	}
	byStatus, err := db.ListRunsFiltered(ctx, RunFilter{Status: RunStatusExecuting})
	if err != nil || len(byStatus) != 1 || byStatus[0].ID != child.ID {
		t.Fatalf("status filter = %+v/%v", byStatus, err)
	}
	byTrigger, err := db.ListRunsFiltered(ctx, RunFilter{Trigger: RunTriggerPlaybook})
	if err != nil || len(byTrigger) != 1 || byTrigger[0].ID != other.ID {
		t.Fatalf("trigger filter = %+v/%v", byTrigger, err)
	}
	byQuery, err := db.ListRunsFiltered(ctx, RunFilter{Query: "sensitive chat"})
	if err != nil || len(byQuery) != 2 {
		t.Fatalf("title search = %+v/%v", byQuery, err)
	}
	if _, err := db.ListRunsFiltered(ctx, RunFilter{Status: "queued"}); err == nil {
		t.Fatal("accepted queued Run status filter")
	}
	if _, err := db.ListRunsFiltered(ctx, RunFilter{Trigger: "bogus"}); err == nil {
		t.Fatal("accepted bogus Run trigger filter")
	}
	children, err := db.ListRunsByParent(ctx, parent.ID, 10)
	if err != nil || len(children) != 1 || children[0].ID != child.ID {
		t.Fatalf("children = %+v/%v", children, err)
	}
	nonTerminal, err := db.ListNonTerminalRuns(ctx)
	if err != nil || len(nonTerminal) != 1 || nonTerminal[0].ID != child.ID {
		t.Fatalf("nonterminal = %+v/%v", nonTerminal, err)
	}
}

func TestRunMessagesTasksAgentsLookupAndDeleteConversationDetaches(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "relations", "ws_rel")
	if err != nil {
		t.Fatal(err)
	}
	run, err := db.InsertRun(ctx, Run{ConversationID: conv.ID, Trigger: RunTriggerUserMessage, Status: RunStatusExecuting})
	if err != nil {
		t.Fatal(err)
	}
	convID := conv.ID
	if err := db.CreateTask(ctx, Task{
		ID: "t_run", ConversationID: &convID, RunID: run.ID, Tool: "discover_hosts",
		ToolVersion: "1.0.0", Status: "completed", CreatedAt: 10, Workdir: "/tmp/t_run",
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertAgent(ctx, Agent{
		ID: "ag_run", ConversationID: conv.ID, RunID: run.ID, Role: AgentRoleOrchestrator,
		Objective: "orchestrator", Status: AgentStatusDone, CreatedAt: 10,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertMessage(ctx, Message{
		ID: "m_run", ConversationID: conv.ID, RunID: run.ID, Role: "user", Content: "hi", CreatedAt: 10,
	}); err != nil {
		t.Fatal(err)
	}
	tasks, err := db.ListTasksByRun(ctx, run.ID, 10)
	if err != nil || len(tasks) != 1 || tasks[0].ID != "t_run" {
		t.Fatalf("run tasks = %+v/%v", tasks, err)
	}
	agents, err := db.ListAgentsByRun(ctx, run.ID)
	if err != nil || len(agents) != 1 || agents[0].ID != "ag_run" {
		t.Fatalf("run agents = %+v/%v", agents, err)
	}
	msgs, err := db.ListMessagesByRun(ctx, run.ID, 10)
	if err != nil || len(msgs) != 1 || msgs[0].ID != "m_run" {
		t.Fatalf("run messages = %+v/%v", msgs, err)
	}
	if _, err := db.AppendRunEvent(ctx, RunEvent{RunID: run.ID, Kind: "created", Label: "Run created"}); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteConversation(ctx, conv.ID); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetRun(ctx, run.ID)
	if err != nil || got.ConversationID != "" {
		t.Fatalf("run after conversation delete = %+v/%v", got, err)
	}
	// Events are not deleted when the conversation detaches from the Run.
	if events, err := db.ListRunEvents(ctx, run.ID, 10); err != nil || len(events) != 1 {
		t.Fatalf("events after conversation delete = %+v/%v", events, err)
	}
}

func TestPrivateSessionPurgeDeletesRunsAndTimeline(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	conv, err := db.CreatePrivateConversation(ctx, "private run", "ws_private")
	if err != nil {
		t.Fatal(err)
	}
	run, err := db.InsertRun(ctx, Run{ConversationID: conv.ID, ProjectID: "ws_private", Trigger: RunTriggerUserMessage, Status: RunStatusCompleted})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.AppendRunEvent(ctx, RunEvent{RunID: run.ID, Kind: "created", Label: "Run created"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.PurgeEphemeralConversation(ctx, conv.ID); err != nil {
		t.Fatalf("PurgeEphemeralConversation: %v", err)
	}
	if _, err := db.GetRun(ctx, run.ID); err == nil {
		t.Fatal("private-session Run survived purge")
	}
	var events int
	if err := db.QueryRow(`SELECT COUNT(*) FROM run_events WHERE run_id = ?`, run.ID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 0 {
		t.Fatalf("private-session run events survived purge: %d", events)
	}
}

func TestConcurrentPendingGateAdjustments(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	run, err := db.InsertRun(ctx, Run{ProjectID: "ws_conc", Trigger: RunTriggerPlaybook, Status: RunStatusExecuting})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 40)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := db.AdjustRunPendingGates(ctx, run.ID, 1); err != nil {
				errs <- err
				return
			}
			if _, err := db.AdjustRunPendingGates(ctx, run.ID, -1); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("adjust: %v", err)
	}
	got, err := db.GetRun(ctx, run.ID)
	if err != nil || got.PendingGateCount != 0 {
		t.Fatalf("pending gate count after concurrent adjustments = %d/%v, want 0", got.PendingGateCount, err)
	}
}
