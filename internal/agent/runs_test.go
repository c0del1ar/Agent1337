package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"agent1337/internal/registry"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
)

func runTestFinalServer(t *testing.T, text string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		f, _ := w.(http.Flusher)
		streamFinal(w, f, text)
		fmt.Fprint(w, "data: [DONE]\n\n")
		if f != nil {
			f.Flush()
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func runTestToolCallChunk(w http.ResponseWriter, calls []map[string]any) {
	chunk, _ := json.Marshal(map[string]any{
		"choices": []map[string]any{{
			"delta":         map[string]any{"tool_calls": calls},
			"finish_reason": "tool_calls",
		}},
	})
	fmt.Fprintf(w, "data: %s\n\n", chunk)
}

func runTestWaitRun(t *testing.T, db *store.DB, id string, pred func(store.Run) bool, msg string) store.Run {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		r, err := db.GetRun(context.Background(), id)
		if err == nil && pred(r) {
			return r
		}
		time.Sleep(15 * time.Millisecond)
	}
	r, _ := db.GetRun(context.Background(), id)
	t.Fatalf("%s (last run: %+v)", msg, r)
	return store.Run{}
}

func runTestPendingTasks(t *testing.T, db *store.DB, convID string, want int) []store.Task {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		rows, err := db.ListTasksByConversation(context.Background(), convID, 20)
		if err == nil {
			var pending []store.Task
			for _, r := range rows {
				if r.Status == "pending_confirmation" {
					pending = append(pending, r)
				}
			}
			if len(pending) >= want {
				return pending
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("did not observe %d pending tasks", want)
	return nil
}

func runTestWaitTaskStatus(t *testing.T, db *store.DB, taskID, want string) store.Task {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		row, err := db.GetTask(context.Background(), taskID)
		if err == nil && row.Status == want {
			return row
		}
		time.Sleep(15 * time.Millisecond)
	}
	row, _ := db.GetTask(context.Background(), taskID)
	t.Fatalf("task %s status = %s, want %s", taskID, row.Status, want)
	return store.Task{}
}

func TestSendCreatesRunAssociations(t *testing.T) {
	srv := runTestFinalServer(t, "Run association complete.")
	rt, _, db, emit := newGateResumeRuntime(t, srv.URL)
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "run assoc", "ws_project")
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Send(ctx, conv.ID, "hello run", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}
	done := waitForDone(t, emit, 1, "no chat:done")
	if done.Reason != "complete" {
		t.Fatalf("done reason = %q, want complete", done.Reason)
	}
	runs, err := db.ListRunsByConversation(ctx, conv.ID, 10)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs = %+v/%v", runs, err)
	}
	run := runs[0]
	if run.Trigger != store.RunTriggerUserMessage || run.Status != store.RunStatusCompleted ||
		run.ProjectID != "ws_project" || run.InitiatingMessageID == "" ||
		run.StartedAt == nil || run.FinishedAt == nil {
		t.Fatalf("run = %+v", run)
	}
	msgs, err := db.ListMessagesByRun(ctx, run.ID, 50)
	if err != nil || len(msgs) < 2 {
		t.Fatalf("run messages = %+v/%v", msgs, err)
	}
	roles := map[string]bool{}
	for _, m := range msgs {
		roles[m.Role] = true
	}
	if !roles["user"] || !roles["assistant"] {
		t.Fatalf("run messages missing roles: %+v", msgs)
	}
	agents, err := db.ListAgentsByRun(ctx, run.ID)
	if err != nil || len(agents) != 1 || agents[0].Role != store.AgentRoleOrchestrator {
		t.Fatalf("run agents = %+v/%v", agents, err)
	}
	events, _ := db.ListRunEvents(ctx, run.ID, 100)
	if len(events) < 3 {
		t.Fatalf("run timeline too short: %+v", events)
	}
}

func TestQueuedMessageCreatesRunOnlyWhenExecuting(t *testing.T) {
	var mu sync.Mutex
	requests := 0
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	var once sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		n := requests
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		f, _ := w.(http.Flusher)
		if n == 1 {
			once.Do(func() { close(firstStarted) })
			<-releaseFirst
			streamFinal(w, f, "First turn done.")
		} else {
			streamFinal(w, f, "Second turn done.")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		if f != nil {
			f.Flush()
		}
	}))
	t.Cleanup(srv.Close)

	rt, _, db, emit := newGateResumeRuntime(t, srv.URL)
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "queued run", "ws_q")
	if err != nil {
		t.Fatal(err)
	}
	firstErr := make(chan error, 1)
	go func() { firstErr <- rt.Send(ctx, conv.ID, "first", nil) }()
	<-firstStarted

	if err := rt.Send(ctx, conv.ID, "second", nil); err != nil {
		t.Fatalf("enqueue second: %v", err)
	}
	runs, err := db.ListRunsByConversation(ctx, conv.ID, 10)
	if err != nil || len(runs) != 1 {
		t.Fatalf("queued message created a Run early: %+v/%v", runs, err)
	}
	msgs, _ := db.ListMessages(ctx, conv.ID)
	var secondMsg store.Message
	for _, m := range msgs {
		if m.Content == "second" {
			secondMsg = m
		}
	}
	if secondMsg.ID == "" {
		t.Fatal("queued user message not persisted")
	}
	if secondMsg.RunID != "" {
		t.Fatalf("queued message already linked to a Run: %q", secondMsg.RunID)
	}

	close(releaseFirst)
	if err := <-firstErr; err != nil {
		t.Fatalf("first Send: %v", err)
	}
	waitForDone(t, emit, 2, "queued turn did not finish")
	runs, err = db.ListRunsByConversation(ctx, conv.ID, 10)
	if err != nil || len(runs) != 2 {
		t.Fatalf("runs after queued execution = %+v/%v", runs, err)
	}
	msgs, _ = db.ListMessages(ctx, conv.ID)
	for _, m := range msgs {
		if m.ID == secondMsg.ID {
			if m.RunID == "" || m.RunID == runs[1].ID && runs[1].InitiatingMessageID == "" {
				t.Fatalf("second message run link = %+v; runs=%+v", m, runs)
			}
			found := false
			for _, r := range runs {
				if r.ID == m.RunID && r.InitiatingMessageID == secondMsg.ID {
					found = true
				}
			}
			if !found {
				t.Fatalf("second message Run=%q not linked to initiating message; runs=%+v", m.RunID, runs)
			}
		}
	}
}

func TestContinueAndRetryCreateChildRuns(t *testing.T) {
	srv := runTestFinalServer(t, "Child run complete.")
	rt, _, db, emit := newGateResumeRuntime(t, srv.URL)
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "ancestry", "ws_c")
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Send(ctx, conv.ID, "start", nil); err != nil {
		t.Fatal(err)
	}
	waitForDone(t, emit, 1, "first turn")
	if err := rt.Continue(ctx, conv.ID); err != nil {
		t.Fatalf("Continue: %v", err)
	}
	waitForDone(t, emit, 2, "continuation turn")
	if err := rt.Retry(ctx, conv.ID, "retry text", nil); err != nil {
		t.Fatalf("Retry: %v", err)
	}
	waitForDone(t, emit, 3, "retry turn")

	runs, err := db.ListRunsByConversation(ctx, conv.ID, 10)
	if err != nil || len(runs) != 3 {
		t.Fatalf("runs = %+v/%v", runs, err)
	}
	byTrigger := map[string]store.Run{}
	for _, r := range runs {
		byTrigger[r.Trigger] = r
	}
	userRun, cont := byTrigger[store.RunTriggerUserMessage], byTrigger[store.RunTriggerContinuation]
	retry := byTrigger[store.RunTriggerRetry]
	if userRun.ID == "" || cont.ID == "" || retry.ID == "" {
		t.Fatalf("missing triggers: %+v", runs)
	}
	if cont.ParentRunID != userRun.ID {
		t.Errorf("continuation parent = %q, want %q", cont.ParentRunID, userRun.ID)
	}
	if retry.ParentRunID != cont.ID {
		t.Errorf("retry parent = %q, want %q", retry.ParentRunID, cont.ID)
	}
	msgs, _ := db.ListMessagesByRun(ctx, retry.ID, 20)
	foundUser := false
	for _, m := range msgs {
		if m.Role == "user" && m.Content == "retry text" {
			foundUser = true
		}
	}
	if !foundUser {
		t.Fatalf("retry Run not linked to retried user message: %+v", msgs)
	}
}

func TestParallelGatesHaveIndependentDecisionsAndAccuratePendingCount(t *testing.T) {
	tool := gateResumeTool()
	var mu sync.Mutex
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		n := requests
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		f, _ := w.(http.Flusher)
		if n == 1 {
			runTestToolCallChunk(w, []map[string]any{
				{"index": 0, "id": "call_1", "type": "function", "function": map[string]any{"name": tool.Name, "arguments": "{}"}},
				{"index": 1, "id": "call_2", "type": "function", "function": map[string]any{"name": tool.Name, "arguments": "{}"}},
			})
		} else {
			streamFinal(w, f, "Handled both gates.")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		if f != nil {
			f.Flush()
		}
	}))
	t.Cleanup(srv.Close)

	rt, tasks, db, emit := newGateResumeRuntime(t, srv.URL)
	tasks.SetGateNotifier(func(gr taskmgr.GateResolution) {
		rt.ResumeAfterGate(gr.TaskID, gr.ConvID, gr.Tool, gr.Approved, gr.Reason)
	})
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "multi gate", "ws_multi")
	if err != nil {
		t.Fatal(err)
	}
	sendDone := make(chan error, 1)
	go func() { sendDone <- rt.Send(ctx, conv.ID, "run two gates", nil) }()

	pending := runTestPendingTasks(t, db, conv.ID, 2)
	if len(pending) != 2 {
		t.Fatalf("pending tasks = %d, want 2", len(pending))
	}
	runs, _ := db.ListRunsByConversation(ctx, conv.ID, 10)
	if len(runs) != 1 {
		t.Fatalf("expected one live Run, got %+v", runs)
	}
	runID := runs[0].ID
	runTestWaitRun(t, db, runID, func(r store.Run) bool {
		return r.PendingGateCount == 2 && r.Status == store.RunStatusWaitingApproval
	}, "run did not wait with two pending gates")

	// Decide the first gate independently; the second remains pending.
	first, second := pending[0], pending[1]
	if err := tasks.Deny(first.ID, "denied_by_user"); err != nil {
		t.Fatalf("Deny first gate: %v", err)
	}
	if err := tasks.Deny(first.ID, "again"); err == nil {
		t.Fatal("duplicate deny was accepted")
	}
	if err := tasks.Approve(first.ID); err == nil {
		t.Fatal("approve after deny was accepted")
	}
	runTestWaitRun(t, db, runID, func(r store.Run) bool {
		return r.PendingGateCount == 1 && !store.RunTerminal(r.Status)
	}, "pending count did not drop to 1 after first decision")
	runTestWaitTaskStatus(t, db, first.ID, "canceled")
	row, _ := db.GetTask(ctx, second.ID)
	if row.Status != "pending_confirmation" {
		t.Fatalf("second gate changed status independently: %s", row.Status)
	}

	// Approve the second gate; the same Run continues to completion.
	if err := tasks.Approve(second.ID); err != nil {
		t.Fatalf("Approve second gate: %v", err)
	}
	select {
	case err := <-sendDone:
		if err != nil {
			t.Fatalf("Send: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Send did not complete after both gates resolved")
	}
	waitForDone(t, emit, 1, "multi-gate turn did not finish")
	runTestWaitRun(t, db, runID, func(r store.Run) bool {
		return r.Status == store.RunStatusCompleted && r.PendingGateCount == 0
	}, "run did not complete after both gates resolved")
	runs, _ = db.ListRunsByConversation(ctx, conv.ID, 10)
	if len(runs) != 1 || runs[0].ID != runID {
		t.Fatalf("live gate decisions created a new Run: %+v", runs)
	}
	events, _ := db.ListRunEvents(ctx, runID, 200)
	deniedEvent, approvedEvent := false, false
	for _, e := range events {
		if e.Kind == "gate.denied" {
			deniedEvent = true
		}
		if e.Kind == "gate.approved" {
			approvedEvent = true
		}
	}
	if !deniedEvent || !approvedEvent {
		t.Fatalf("timeline missing gate decisions: %+v", events)
	}
}

func TestLateGateApprovalCreatesGateResumeRunAndPreservesTaskRun(t *testing.T) {
	tool := gateResumeTool()
	var mu sync.Mutex
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		n := requests
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		f, _ := w.(http.Flusher)
		if n == 1 {
			runTestToolCallChunk(w, []map[string]any{
				{"index": 0, "id": "call_1", "type": "function", "function": map[string]any{"name": tool.Name, "arguments": "{}"}},
			})
		} else {
			streamFinal(w, f, "Resumed after late approval.")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		if f != nil {
			f.Flush()
		}
	}))
	t.Cleanup(srv.Close)

	rt, tasks, db, emit := newGateResumeRuntime(t, srv.URL)
	tasks.SetGateNotifier(func(gr taskmgr.GateResolution) {
		rt.ResumeAfterGate(gr.TaskID, gr.ConvID, gr.Tool, gr.Approved, gr.Reason)
	})
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "late gate", "ws_late")
	if err != nil {
		t.Fatal(err)
	}
	sendDone := make(chan error, 1)
	go func() { sendDone <- rt.Send(ctx, conv.ID, "needs approval", nil) }()
	pending := runTestPendingTasks(t, db, conv.ID, 1)
	taskID := pending[0].ID

	if err := rt.StopTurn(ctx, conv.ID); err != nil {
		t.Fatalf("StopTurn: %v", err)
	}
	if err := <-sendDone; err != nil {
		t.Fatalf("Send: %v", err)
	}
	waitForDone(t, emit, 1, "stopped turn did not finish")
	runs, _ := db.ListRunsByConversation(ctx, conv.ID, 10)
	if len(runs) != 1 {
		t.Fatalf("runs after stop = %+v", runs)
	}
	parent := runs[0]
	if parent.Status != store.RunStatusCanceled || parent.PendingGateCount != 1 {
		t.Fatalf("parent after stop = %+v", parent)
	}
	row, _ := db.GetTask(ctx, taskID)
	if row.Status != "pending_confirmation" {
		t.Fatalf("pending task was silently canceled: %s", row.Status)
	}

	// Late approval: two concurrent approval requests for the same parked
	// gate must yield exactly one decision and one gate_resume continuation.
	startApproval := make(chan struct{})
	var approveWG sync.WaitGroup
	approveErrs := make(chan error, 2)
	approveWG.Add(2)
	for i := 0; i < 2; i++ {
		go func() {
			defer approveWG.Done()
			<-startApproval
			approveErrs <- tasks.Approve(taskID)
		}()
	}
	close(startApproval)
	approveWG.Wait()
	close(approveErrs)
	successes := 0
	for err := range approveErrs {
		if err == nil {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("concurrent late approvals succeeded %d times, want 1", successes)
	}
	waitForDone(t, emit, 2, "late gate resume turn did not finish")
	runs, _ = db.ListRunsByConversation(ctx, conv.ID, 10)
	if len(runs) != 2 {
		t.Fatalf("runs after late approval = %+v", runs)
	}
	var child store.Run
	for _, r := range runs {
		if r.Trigger == store.RunTriggerGateResume {
			child = r
		}
	}
	if child.ID == "" {
		t.Fatalf("no gate_resume Run: %+v", runs)
	}
	if child.ParentRunID != parent.ID || child.ResumedTaskID != taskID ||
		child.ConversationID != conv.ID || child.Status != store.RunStatusCompleted {
		t.Fatalf("gate_resume Run = %+v", child)
	}
	parentAfter, _ := db.GetRun(ctx, parent.ID)
	if parentAfter.Status != store.RunStatusCanceled || parentAfter.PendingGateCount != 0 {
		t.Fatalf("parent mutated incorrectly = %+v", parentAfter)
	}
	taskAfter, _ := db.GetTask(ctx, taskID)
	if taskAfter.RunID != parent.ID || taskAfter.ConversationID == nil || *taskAfter.ConversationID != conv.ID {
		t.Fatalf("task run/conversation link changed = %+v", taskAfter)
	}
	childMsgs, _ := db.ListMessagesByRun(ctx, child.ID, 20)
	foundAssistant := false
	for _, m := range childMsgs {
		if m.Role == "assistant" && strings.Contains(m.Content, "Resumed after late approval") {
			foundAssistant = true
		}
	}
	if !foundAssistant {
		t.Fatalf("child Run missing assistant message: %+v", childMsgs)
	}
	// Repeated late-approval notification must not duplicate the continuation.
	rt.ResumeAfterGate(taskID, conv.ID, tool.Name, true, "")
	time.Sleep(350 * time.Millisecond)
	runs, _ = db.ListRunsByConversation(ctx, conv.ID, 20)
	if len(runs) != 2 {
		t.Fatalf("duplicate late approval created extra Runs: %+v", runs)
	}
	parentEvents, _ := db.ListRunEvents(ctx, parent.ID, 200)
	foundResolved := false
	for _, e := range parentEvents {
		if e.Kind == "gate.resolved" && e.TaskID == taskID {
			foundResolved = true
		}
	}
	if !foundResolved {
		t.Fatalf("parent Run missing gate.resolved timeline event: %+v", parentEvents)
	}
}

func TestStoppedRunLeavesRunningTaskActive(t *testing.T) {
	seq := time.Now().UnixNano()
	toolName := fmt.Sprintf("run_state_slow_%d", seq)
	tool := &registry.Tool{
		Name: toolName, Version: "1.0.0", Kind: registry.KindScanner, Params: []registry.Param{},
		Run: func(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
			ev.Log("info", "slow task started")
			<-ctx.Done()
			return registry.Output{}, ctx.Err()
		},
	}
	registry.Register(tool)

	var mu sync.Mutex
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		n := requests
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		f, _ := w.(http.Flusher)
		if n == 1 {
			runTestToolCallChunk(w, []map[string]any{
				{"index": 0, "id": "call_1", "type": "function", "function": map[string]any{"name": toolName, "arguments": "{}"}},
			})
		} else {
			streamFinal(w, f, "unexpected second LLM call")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		if f != nil {
			f.Flush()
		}
	}))
	t.Cleanup(srv.Close)

	rt, tasks, db, emit := newGateResumeRuntime(t, srv.URL)
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "running task", "ws_running")
	if err != nil {
		t.Fatal(err)
	}
	sendDone := make(chan error, 1)
	go func() { sendDone <- rt.Send(ctx, conv.ID, "start slow task", nil) }()

	deadline := time.Now().Add(10 * time.Second)
	var taskRow store.Task
	for time.Now().Before(deadline) {
		rows, _ := db.ListTasksByConversation(ctx, conv.ID, 10)
		if len(rows) == 1 && rows[0].Status == "running" {
			taskRow = rows[0]
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if taskRow.ID == "" {
		t.Fatal("slow task did not reach running")
	}
	if err := rt.StopTurn(ctx, conv.ID); err != nil {
		t.Fatalf("StopTurn: %v", err)
	}
	if err := <-sendDone; err != nil {
		t.Fatalf("Send: %v", err)
	}
	waitForDone(t, emit, 1, "stopped running-task turn did not finish")
	runs, _ := db.ListRunsByConversation(ctx, conv.ID, 10)
	if len(runs) != 1 || runs[0].Status != store.RunStatusCanceled {
		t.Fatalf("run after stop = %+v", runs)
	}
	row, _ := db.GetTask(ctx, taskRow.ID)
	if row.Status != "running" {
		t.Fatalf("running task was silently canceled/changed: %s", row.Status)
	}
	if err := tasks.Cancel(taskRow.ID); err != nil {
		t.Fatalf("cleanup Cancel: %v", err)
	}
	runTestWaitTaskStatus(t, db, taskRow.ID, "canceled")
}

func TestRunTrackerDoesNotWaitWhileIndependentCallActive(t *testing.T) {
	srv := runTestFinalServer(t, "unused")
	rt, _, db, _ := newGateResumeRuntime(t, srv.URL)
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "tracker", "ws_tracker")
	if err != nil {
		t.Fatal(err)
	}
	run, err := rt.runs.Create(ctx, store.Run{
		ConversationID: conv.ID, Trigger: store.RunTriggerUserMessage,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.runs.Start(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.AdjustRunPendingGates(ctx, run.ID, 1); err != nil {
		t.Fatal(err)
	}
	tr := newRunTracker(rt, run.ID)
	defer tr.close()

	tr.beginCall()
	tr.beginBlocked()
	if got, _ := db.GetRun(ctx, run.ID); got.Status != store.RunStatusWaitingApproval {
		t.Fatalf("single blocked call status = %s, want waiting_approval", got.Status)
	}
	// A second independent call starts while the first is blocked on a gate.
	tr.beginCall()
	if got, _ := db.GetRun(ctx, run.ID); got.Status != store.RunStatusExecuting {
		t.Fatalf("independent active call status = %s, want executing (premature waiting_approval)", got.Status)
	}
	// Independent call finishes; only the blocked gate remains.
	tr.endCall()
	if got, _ := db.GetRun(ctx, run.ID); got.Status != store.RunStatusWaitingApproval {
		t.Fatalf("after independent call finished status = %s, want waiting_approval", got.Status)
	}
	// Final gate resolution while another call is still executing.
	tr.beginCall()
	if _, err := db.AdjustRunPendingGates(ctx, run.ID, -1); err != nil {
		t.Fatal(err)
	}
	tr.endBlocked()
	if got, _ := db.GetRun(ctx, run.ID); got.Status != store.RunStatusExecuting {
		t.Fatalf("after gate resolution with active call status = %s, want executing", got.Status)
	}
	tr.endCall()
	tr.endCall()
	if got, _ := db.GetRun(ctx, run.ID); got.Status != store.RunStatusExecuting {
		t.Fatalf("after all calls finished status = %s, want executing until turn finish", got.Status)
	}
}

func TestIndependentTaskCompletionDuringApprovalResolution(t *testing.T) {
	gate := gateResumeTool()
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	slowName := fmt.Sprintf("run_state_independent_%d", time.Now().UnixNano())
	slow := &registry.Tool{
		Name: slowName, Version: "1.0.0", Kind: registry.KindScanner, Params: []registry.Param{},
		Run: func(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
			ev.Log("info", "independent task started")
			select {
			case <-release:
				return registry.Output{Summary: registry.SummarySpec{Status: "ok"}}, nil
			case <-ctx.Done():
				return registry.Output{}, ctx.Err()
			}
		},
	}
	registry.Register(slow)

	var mu sync.Mutex
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		n := requests
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		f, _ := w.(http.Flusher)
		if n == 1 {
			runTestToolCallChunk(w, []map[string]any{
				{"index": 0, "id": "call_gate", "type": "function", "function": map[string]any{"name": gate.Name, "arguments": "{}"}},
				{"index": 1, "id": "call_plain", "type": "function", "function": map[string]any{"name": slowName, "arguments": "{}"}},
			})
		} else {
			streamFinal(w, f, "Finished with independent work.")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		if f != nil {
			f.Flush()
		}
	}))
	t.Cleanup(srv.Close)

	rt, tasks, db, emit := newGateResumeRuntime(t, srv.URL)
	tasks.SetGateNotifier(func(gr taskmgr.GateResolution) {
		rt.ResumeAfterGate(gr.TaskID, gr.ConvID, gr.Tool, gr.Approved, gr.Reason)
	})
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "independent work", "ws_ind")
	if err != nil {
		t.Fatal(err)
	}
	sendDone := make(chan error, 1)
	go func() { sendDone <- rt.Send(ctx, conv.ID, "gate plus slow task", nil) }()

	var gateTask, slowTask store.Task
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		rows, _ := db.ListTasksByConversation(ctx, conv.ID, 10)
		for _, row := range rows {
			if row.Tool == gate.Name && row.Status == "pending_confirmation" {
				gateTask = row
			}
			if row.Tool == slowName && row.Status == "running" {
				slowTask = row
			}
		}
		if gateTask.ID != "" && slowTask.ID != "" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if gateTask.ID == "" || slowTask.ID == "" {
		t.Fatalf("expected pending gate + running independent task: %+v / %+v", gateTask, slowTask)
	}
	runs, _ := db.ListRunsByConversation(ctx, conv.ID, 10)
	if len(runs) != 1 {
		t.Fatalf("runs = %+v", runs)
	}
	runID := runs[0].ID
	// While independent work is running, the Run must not be waiting_approval.
	time.Sleep(250 * time.Millisecond)
	runRow, _ := db.GetRun(ctx, runID)
	if runRow.Status != store.RunStatusExecuting || runRow.PendingGateCount != 1 {
		t.Fatalf("run with independent active task = %+v, want executing with 1 pending gate", runRow)
	}

	unblock()
	runTestWaitTaskStatus(t, db, slowTask.ID, "completed")
	runTestWaitRun(t, db, runID, func(r store.Run) bool {
		return r.Status == store.RunStatusWaitingApproval && r.PendingGateCount == 1
	}, "run did not enter waiting_approval after independent task completed")

	if err := tasks.Deny(gateTask.ID, "denied_by_user"); err != nil {
		t.Fatalf("Deny gate: %v", err)
	}
	select {
	case err := <-sendDone:
		if err != nil {
			t.Fatalf("Send: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Send did not finish")
	}
	waitForDone(t, emit, 1, "turn did not finish")
	runTestWaitRun(t, db, runID, func(r store.Run) bool {
		return r.Status == store.RunStatusCompleted && r.PendingGateCount == 0
	}, "run did not complete after final gate resolution")
}

func TestConcurrentGateDecisionsMaintainPendingCount(t *testing.T) {
	tool := gateResumeTool()
	var mu sync.Mutex
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		n := requests
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		f, _ := w.(http.Flusher)
		if n == 1 {
			runTestToolCallChunk(w, []map[string]any{
				{"index": 0, "id": "call_a", "type": "function", "function": map[string]any{"name": tool.Name, "arguments": "{}"}},
				{"index": 1, "id": "call_b", "type": "function", "function": map[string]any{"name": tool.Name, "arguments": "{}"}},
			})
		} else {
			streamFinal(w, f, "Both gates resolved concurrently.")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		if f != nil {
			f.Flush()
		}
	}))
	t.Cleanup(srv.Close)

	rt, tasks, db, emit := newGateResumeRuntime(t, srv.URL)
	tasks.SetGateNotifier(func(gr taskmgr.GateResolution) {
		rt.ResumeAfterGate(gr.TaskID, gr.ConvID, gr.Tool, gr.Approved, gr.Reason)
	})
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "concurrent gates", "ws_cg")
	if err != nil {
		t.Fatal(err)
	}
	sendDone := make(chan error, 1)
	go func() { sendDone <- rt.Send(ctx, conv.ID, "two concurrent gates", nil) }()
	pending := runTestPendingTasks(t, db, conv.ID, 2)
	runs, _ := db.ListRunsByConversation(ctx, conv.ID, 10)
	if len(runs) != 1 {
		t.Fatalf("runs = %+v", runs)
	}
	runID := runs[0].ID
	runTestWaitRun(t, db, runID, func(r store.Run) bool {
		return r.PendingGateCount == 2 && r.Status == store.RunStatusWaitingApproval
	}, "run did not wait with two pending gates")

	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		errs <- tasks.Approve(pending[0].ID)
	}()
	go func() {
		defer wg.Done()
		<-start
		errs <- tasks.Deny(pending[1].ID, "denied_by_user")
	}()
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent decision: %v", err)
		}
	}
	select {
	case err := <-sendDone:
		if err != nil {
			t.Fatalf("Send: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Send did not finish after concurrent decisions")
	}
	waitForDone(t, emit, 1, "concurrent gate turn did not finish")
	runTestWaitRun(t, db, runID, func(r store.Run) bool {
		return r.Status == store.RunStatusCompleted && r.PendingGateCount == 0
	}, "pending gate count not accurate after concurrent decisions")
	runs, _ = db.ListRunsByConversation(ctx, conv.ID, 10)
	if len(runs) != 1 || runs[0].ID != runID {
		t.Fatalf("concurrent gate decisions created a new Run: %+v", runs)
	}
	row, _ := db.GetRun(ctx, runID)
	if row.PendingGateCount != 0 {
		t.Fatalf("final pending_gate_count = %d, want 0", row.PendingGateCount)
	}
}
