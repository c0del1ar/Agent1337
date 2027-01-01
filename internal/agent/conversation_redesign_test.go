package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"agent1337/internal/gateway"
	"agent1337/internal/llm"
	"agent1337/internal/store"
)

func TestChatReceiptIsDurableAndQueuedInputStaysOutOfActiveContext(t *testing.T) {
	rt, db, _ := newTestRuntimeWithLLM(t, runTestFinalServer(t, "done").URL)
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "Notes", "")
	if err != nil {
		t.Fatal(err)
	}
	activeID, err := rt.persistUserMessage(ctx, conv.ID, "Summarize notes", nil)
	if err != nil {
		t.Fatal(err)
	}
	rt.conversationLimit = 0

	submission := Submission{ID: "stable", ConversationID: conv.ID, Text: "Future request",
		Inputs: []store.MessageInput{{ID: "paste", Name: "Pasted text", Kind: "paste", Text: "FUTURE BODY"}}}
	first, err := rt.Submit(ctx, submission)
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := rt.Submit(ctx, submission)
	if err != nil || duplicate != first {
		t.Fatalf("duplicate receipt = %+v, %v; first %+v", duplicate, err, first)
	}
	rows, err := db.ListMessages(ctx, conv.ID)
	if err != nil || len(rows) != 2 || rows[1].ID != first.MessageID || rows[1].SubmissionState != "queued" {
		t.Fatalf("accepted submission not persisted: %+v, %v", rows, err)
	}
	msgs, _, err := rt.prepareChatContext(ctx, rt.testSummaryClient(), conv.ID, "Summarize notes", nil, activeID, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, message := range msgs {
		if strings.Contains(message.Content, "FUTURE BODY") || strings.Contains(message.Content, "Future request") {
			t.Fatal("future submission was included in the active request")
		}
	}
}

func TestChatResponseWriteFailureIsRecoverableWithoutAnotherTurn(t *testing.T) {
	rt, db, emit := newTestRuntimeWithLLM(t, runTestFinalServer(t, "Saved after retry.").URL)
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "Notes", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER reject_assistant BEFORE INSERT ON messages
		WHEN NEW.role = 'assistant' BEGIN SELECT RAISE(ABORT, 'test write failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := rt.Send(ctx, conv.ID, "Summarize notes", nil); err != nil {
		t.Fatal(err)
	}
	reasons := doneReasons(emit)
	if len(reasons) != 1 || reasons[0] != "save_failed" {
		t.Fatalf("unexpected completion events: %v", reasons)
	}
	pending := rt.UnsavedChatResponses(conv.ID)
	if len(pending) != 1 || pending[0].Content != "Saved after retry." || pending[0].ResponseState != "unsaved" {
		t.Fatalf("missing recoverable response: %+v", pending)
	}
	run, err := db.GetRun(ctx, pending[0].RunID)
	if err != nil || store.RunTerminal(run.Status) {
		t.Fatalf("run became terminal ahead of the save: %+v, %v", run, err)
	}
	if _, err := db.ExecContext(ctx, `DROP TRIGGER reject_assistant`); err != nil {
		t.Fatal(err)
	}
	if err := rt.RetryChatResponseSave(ctx, conv.ID, pending[0].ID); err != nil {
		t.Fatal(err)
	}
	run, err = db.GetRun(ctx, pending[0].RunID)
	if err != nil || run.Status != store.RunStatusCompleted {
		t.Fatalf("original run not completed: %+v, %v", run, err)
	}
	rows, err := db.ListMessages(ctx, conv.ID)
	if err != nil || len(rows) != 2 || rows[1].ID != pending[0].ID {
		t.Fatalf("unexpected saved history: %+v, %v", rows, err)
	}
}

func TestChatStopCancelsProviderPreparation(t *testing.T) {
	rt, db, _ := newTestRuntimeWithLLM(t, runTestFinalServer(t, "must not reach provider").URL)
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "Notes", "")
	if err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	rt.client = func(ctx context.Context) (*llm.Client, error) {
		close(entered)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-release:
			return nil, errors.New("test canceled")
		}
	}
	finished := make(chan error, 1)
	go func() { finished <- rt.Send(ctx, conv.ID, "Summarize notes", nil) }()
	<-entered
	runs, err := db.ListRunsByConversation(ctx, conv.ID, 1)
	if err != nil || len(runs) != 1 {
		t.Fatalf("missing active run: %+v, %v", runs, err)
	}
	if err := rt.StopRun(ctx, conv.ID, runs[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	run, err := db.GetRun(ctx, runs[0].ID)
	if err != nil || run.Status != store.RunStatusCanceled {
		t.Fatalf("provider preparation continued after Stop: %+v, %v", run, err)
	}
}

func TestIncompletePlanResponseUsesOneToolFreeRecovery(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		var input llm.Request
		if err := json.NewDecoder(request.Body).Decode(&input); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		text, finish := "An incomplete draft", "length"
		if calls.Add(1) == 2 {
			if len(input.Tools) != 0 {
				t.Error("the recovery request advertised tools")
			}
			text, finish = "The finished draft.", "stop"
		}
		chunk, _ := json.Marshal(map[string]any{"choices": []map[string]any{{
			"delta": map[string]string{"content": text}, "finish_reason": finish,
		}}})
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", chunk)
	}))
	defer server.Close()
	rt, db, _ := newTestRuntimeWithLLM(t, server.URL)
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "Draft notes", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetSetting(ctx, gateway.SettingModeGlobal, `"plan"`); err != nil {
		t.Fatal(err)
	}
	if err := rt.Send(ctx, conv.ID, "Draft a short workshop invitation", nil); err != nil {
		t.Fatal(err)
	}
	rows, err := db.ListMessages(ctx, conv.ID)
	if err != nil || len(rows) != 2 || rows[1].Content != "The finished draft." || calls.Load() != 2 {
		t.Fatalf("unexpected recovery: %d requests, %+v, %v", calls.Load(), rows, err)
	}
}

func TestContextBudgetStopKeepsRecordedWork(t *testing.T) {
	rt, db, events := newTestRuntimeWithLLM(t, "")
	rt.summarize = nil // Exercise local compaction without an extra provider call.
	var requests atomic.Int32
	conv, err := db.CreatePrivateConversation(t.Context(), "Workshop notes", "")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if requests.Add(1) > 1 {
			t.Error("a provider request was sent over the context budget")
			writeTextReplyFixture(w, "Unexpected second request", "stop")
			return
		}
		// A newly arrived note cannot be dropped with the tool exchange.
		// Even after compaction the next request would be over budget.
		agents, err := db.ListAgentsByConversation(t.Context(), conv.ID)
		if err != nil || len(agents) != 1 {
			t.Errorf("fixture orchestrator: got %d agents, error %v", len(agents), err)
			return
		}
		recipient := agents[0].ID
		if err := db.InsertAgentMessage(t.Context(), store.AgentMessage{
			ID: "note", FromAgent: recipient, ToAgent: recipient, Kind: store.AgentMsgMessage,
			Content: strings.Repeat("workshop notes ", 32<<10), CreatedAt: 1,
		}); err != nil {
			t.Error(err)
		}
		// Invalid JSON records a rejection without executing a tool.
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, `data: {"choices":[{"delta":{"content":"Checking workspace notes.","tool_calls":[{"index":0,"id":"oversized","type":"function","function":{"name":"workspace_info","arguments":%q}}]},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n", "{")
	}))
	defer server.Close()
	rt.client = func(context.Context) (*llm.Client, error) {
		return llm.New(llm.Config{BaseURL: server.URL, Model: "test", MaxInputTokens: 72_000}), nil
	}
	ctx := t.Context()
	// Keep the prompt independent of tools registered by other tests and
	// machine-local skills and project instructions.
	if err := db.SetSetting(ctx, gateway.SettingToolDeny, `".*"`); err != nil {
		t.Fatal(err)
	}

	if err := rt.Send(ctx, conv.ID, "Review the workshop notes", nil); err != nil {
		t.Fatal(err)
	}
	rows, err := db.ListMessages(ctx, conv.ID)
	if err != nil || len(rows) != 2 || rows[1].ResponseState != "context_limit" ||
		len(rows[1].ToolResults) != 1 || rows[1].ToolResults[0].Status != "rejected" {
		t.Fatalf("context stop did not preserve the recorded work: %+v, %v", rows, err)
	}
	if reasons := doneReasons(events); len(reasons) != 1 || reasons[0] != "context_limit" || requests.Load() != 1 {
		t.Fatalf("context stop: reasons=%v, requests=%d", reasons, requests.Load())
	}
	run, err := db.GetRun(ctx, rows[1].RunID)
	if err != nil || run.Status != store.RunStatusCapped {
		t.Fatalf("context stop was not committed to its Run: %+v, %v", run, err)
	}
}

// TestContextBudgetStopEmitsNoSuccessfulAdjustment: saat giliran berakhir
// dengan "Context budget reached", tidak ada event chat:context in-turn
// yang mengklaim ringkasan dikirim — request berikutnya tidak pernah
// terbentuk. Instruksi Stop/Cancel juga tidak dibiarkan melaporkan
// penyesuaian yang belum selesai.
func TestContextBudgetStopEmitsNoSuccessfulAdjustment(t *testing.T) {
	rt, db, events := newTestRuntimeWithLLM(t, "")
	rt.summarize = nil
	conv, err := db.CreatePrivateConversation(t.Context(), "Workshop notes", "")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		agents, err := db.ListAgentsByConversation(t.Context(), conv.ID)
		if err != nil || len(agents) != 1 {
			t.Errorf("fixture orchestrator: got %d agents, error %v", len(agents), err)
			return
		}
		recipient := agents[0].ID
		if err := db.InsertAgentMessage(t.Context(), store.AgentMessage{
			ID: "note", FromAgent: recipient, ToAgent: recipient, Kind: store.AgentMsgMessage,
			Content: strings.Repeat("workshop notes ", 32<<10), CreatedAt: 1,
		}); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, `data: {"choices":[{"delta":{"content":"Checking workspace notes.","tool_calls":[{"index":0,"id":"oversized","type":"function","function":{"name":"workspace_info","arguments":%q}}]},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n", "{")
	}))
	defer server.Close()
	rt.client = func(context.Context) (*llm.Client, error) {
		return llm.New(llm.Config{BaseURL: server.URL, Model: "test", MaxInputTokens: 72_000}), nil
	}
	ctx := t.Context()
	if err := db.SetSetting(ctx, gateway.SettingToolDeny, `".*"`); err != nil {
		t.Fatal(err)
	}

	if err := rt.Send(ctx, conv.ID, "Review the workshop notes", nil); err != nil {
		t.Fatal(err)
	}
	rows, err := db.ListMessages(ctx, conv.ID)
	if err != nil || len(rows) != 2 || rows[1].ResponseState != "context_limit" {
		t.Fatalf("fixture did not reach the context stop: %+v, %v", rows, err)
	}
	for i, raw := range contextEvents(events, rows[1].RunID) {
		if raw.InTurn != nil {
			t.Fatalf("context stop emitted in-turn adjustment %d claiming a digest was sent: %+v", i, raw)
		}
	}
}

// TestSendDisclosesInTurnAdjustmentWithRealRun: giliran nyata lewat Send
// yang mengompaksi di tengah jalan menerbitkan chat:context in-turn dengan
// RunID asli run itu, revision monoton, dan hanya metadata. Notice riwayat
// awal (bila ada) tetap event pertama.
func TestSendDisclosesInTurnAdjustmentWithRealRun(t *testing.T) {
	var turn atomic.Int32
	hugeArgs := "{broken:" + strings.Repeat("x", 12_000)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := int(turn.Add(1))
		w.Header().Set("Content-Type", "text/event-stream")
		if n <= 3 {
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_%d","type":"function","function":{"name":"workspace_info","arguments":%q}}]},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n", n, hugeArgs)
			return
		}
		writeTextReplyFixture(w, "Finished after in-turn compaction.", "stop")
	}))
	defer server.Close()
	rt, db, events := newTestRuntimeWithLLM(t, server.URL)
	rt.summarize = func(context.Context, *llm.Client, string) (string, error) {
		return "The earlier workspace checks were rejected.", nil
	}
	ctx := t.Context()
	// Keep the prompt independent of tools registered by other tests and
	// machine-local skills and project instructions — set the deny list
	// BEFORE measuring so the budget is deterministic.
	if err := db.SetSetting(ctx, gateway.SettingToolDeny, `".*"`); err != nil {
		t.Fatal(err)
	}
	conv, err := db.CreatePrivateConversation(ctx, "Workshop notes", "")
	if err != nil {
		t.Fatal(err)
	}
	// Measure the real initial request for this conversation, then leave
	// room for exactly a few oversized exchanges before compaction is needed.
	msgID, err := rt.persistUserMessage(ctx, conv.ID, "Review the workshop notes", nil)
	if err != nil {
		t.Fatal(err)
	}
	initial, _, err := rt.prepareChatContext(ctx, rt.testSummaryClient(), conv.ID, "Review the workshop notes", nil, msgID, 1<<30, false)
	if err != nil {
		t.Fatal(err)
	}
	budget := estimateContextTokens(initial, nil) + 9000
	rt.client = func(context.Context) (*llm.Client, error) {
		return llm.New(llm.Config{BaseURL: server.URL, Model: "test", MaxInputTokens: budget}), nil
	}
	if err := rt.Send(ctx, conv.ID, "Review the workshop notes", nil); err != nil {
		t.Fatal(err)
	}
	rows, err := db.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	var reply *store.Message
	for i := range rows {
		if rows[i].Role == "assistant" {
			reply = &rows[i]
		}
	}
	if reply == nil || reply.Content != "Finished after in-turn compaction." {
		t.Fatalf("turn did not finish through in-turn compaction: %+v", rows)
	}
	uses := contextEvents(events, reply.RunID)
	if len(uses) == 0 {
		t.Fatal("no in-turn chat:context event carried the real run id")
	}
	prev := 0
	for i, usage := range uses {
		it := usage.InTurn
		if it == nil {
			t.Fatalf("event %d is not an in-turn adjustment: %+v", i, usage)
		}
		if it.Revision <= prev {
			t.Fatalf("event %d revision %d not monotonic over %d", i, it.Revision, prev)
		}
		prev = it.Revision
		assertNoSensitiveMarkers(t, usage)
	}
	// No event was tagged with any other run id.
	events.mu.Lock()
	defer events.mu.Unlock()
	for _, raw := range events.events["chat:context"] {
		if p, ok := raw.(chatContextPayload); ok && p.RunID != reply.RunID {
			t.Fatalf("event tagged with foreign run %q", p.RunID)
		}
	}
}
