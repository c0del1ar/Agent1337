package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"agent1337/internal/llm"
	"agent1337/internal/store"
)

func TestTextReplyProviderFailureIsNotIterationCap(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		var req llm.Request
		if err := json.NewDecoder(request.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if !req.Stream || len(req.Tools) != 0 || len(req.Messages) != 2 ||
			req.Messages[1].Content != "Summarize my notes" {
			t.Errorf("unexpected text request: %+v", req)
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	rt, db, events := newTestRuntimeWithLLM(t, server.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conversation, err := db.CreateConversation(ctx, "Notes", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Send(ctx, conversation.ID, "/reply Summarize my notes", nil); err != nil {
		t.Fatal(err)
	}
	reasons := doneReasons(events)
	if len(reasons) != 1 || reasons[0] != "error" {
		t.Fatalf("terminal reasons = %v", reasons)
	}
	rows, err := db.ListMessages(ctx, conversation.ID)
	if err != nil || len(rows) < 2 || rows[len(rows)-1].ErrorKind != "provider" ||
		!strings.Contains(rows[len(rows)-1].Content, "HTTP 500") {
		t.Fatalf("provider failure was not persisted: %+v, %v", rows, err)
	}
}

func TestTextReplyRejectsProviderToolCalls(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"unexpected\",\"type\":\"function\",\"function\":{\"name\":\"read_file\",\"arguments\":\"{}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n"))
	}))
	defer server.Close()
	rt, db, events := newTestRuntimeWithLLM(t, server.URL)
	conversation, err := db.CreateConversation(t.Context(), "Notes", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Send(t.Context(), conversation.ID, "/reply Summarize my notes", nil); err != nil {
		t.Fatal(err)
	}
	if reasons := doneReasons(events); len(reasons) != 1 || reasons[0] != "error" {
		t.Fatalf("terminal reasons = %v", reasons)
	}
	rows, err := db.ListMessages(t.Context(), conversation.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[1].ErrorKind != "provider" || !strings.Contains(rows[1].Content, "text-only") {
		t.Fatalf("unexpected response to a provider tool call: %+v", rows)
	}
}

func writeTextReplyFixture(w http.ResponseWriter, text, finish string) {
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q},\"finish_reason\":%q}]}\n\ndata: [DONE]\n\n", text, finish)
}

func TestTextReplyMakesAtMostOneRecoveryRequest(t *testing.T) {
	tests := []struct {
		name, first, reason, recovery, recoveryReason, expected, terminal string
		attempts                                                          int32
		httpFailure                                                       bool
		unsolicitedTool                                                   bool
	}{
		{name: "complete normally", first: "Agenda ready.", reason: "stop", expected: "Agenda ready.", terminal: "complete", attempts: 1},
		{name: "replace truncated draft", first: "The agenda has", reason: "length", recovery: "The agenda has two sections.", recoveryReason: "stop", expected: "The agenda has two sections.", terminal: "complete", attempts: 2},
		{name: "recover empty reply", reason: "stop", recovery: "The notes are ready.", recoveryReason: "stop", expected: "The notes are ready.", terminal: "complete", attempts: 2},
		{name: "recovery also truncated", first: "The agenda has", reason: "length", recovery: "A second incomplete draft", recoveryReason: "length", expected: "The agenda has", terminal: "output_limit", attempts: 2},
		{name: "recovery provider failure", first: "The agenda has", reason: "length", expected: "The agenda has", terminal: "output_limit", attempts: 2, httpFailure: true},
		{name: "recovery returned an unsolicited tool call", first: "The agenda has", reason: "length", expected: "The agenda has", terminal: "output_limit", attempts: 2, unsolicitedTool: true},
		{name: "still no answer", first: " \n", reason: "stop", recoveryReason: "stop", terminal: "no_progress", attempts: 2},
		{name: "recovery exceeded its size budget", first: "The agenda has", reason: "length", recovery: strings.Repeat("x", 64<<10+1), recoveryReason: "stop", expected: "The agenda has", terminal: "output_limit", attempts: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
				var req llm.Request
				if err := json.NewDecoder(request.Body).Decode(&req); err != nil {
					t.Errorf("decode request: %v", err)
				}
				if !req.Stream || len(req.Tools) != 0 || len(req.Messages) < 2 ||
					req.Messages[1].Content != "Summarize my workshop notes" {
					t.Errorf("request was not an isolated text reply: %+v", req)
				}
				switch requests.Add(1) {
				case 1:
					if len(req.Messages) != 2 {
						t.Errorf("first reply included unexpected context: %+v", req.Messages)
					}
					writeTextReplyFixture(w, tt.first, tt.reason)
				case 2:
					if len(req.Messages) < 3 || !strings.Contains(req.Messages[len(req.Messages)-1].Content, "self-contained answer") {
						t.Errorf("recovery was not requested: %+v", req.Messages)
					}
					if tt.httpFailure {
						w.WriteHeader(http.StatusInternalServerError)
						return
					}
					if tt.unsolicitedTool {
						w.Header().Set("Content-Type", "text/event-stream")
						_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"content":"Discard this","tool_calls":[{"index":0,"id":"unexpected","type":"function","function":{"name":"read_file","arguments":"{}"}}]},"finish_reason":"stop"}]}
data: [DONE]

`)
						return
					}
					writeTextReplyFixture(w, tt.recovery, tt.recoveryReason)
				default:
					t.Error("the text reply exceeded its recovery budget")
					writeTextReplyFixture(w, "Unexpected request", "stop")
				}
			}))
			defer server.Close()
			rt, db, events := newTestRuntimeWithLLM(t, server.URL)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			conversation, err := db.CreateConversation(ctx, "Notes", "")
			if err != nil {
				t.Fatal(err)
			}
			if err := db.InsertMessage(ctx, store.Message{
				ID: "older", ConversationID: conversation.ID, Role: "user", Content: "Prior conversation text", CreatedAt: 1,
			}); err != nil {
				t.Fatal(err)
			}
			if err := rt.Send(ctx, conversation.ID, "/reply Summarize my workshop notes", nil); err != nil {
				t.Fatal(err)
			}
			if got := requests.Load(); got != tt.attempts {
				t.Fatalf("provider requests = %d, want %d", got, tt.attempts)
			}
			rows, err := db.ListMessages(ctx, conversation.ID)
			if err != nil || len(rows) != 3 || rows[2].Content != tt.expected || rows[2].ResponseState != tt.terminal {
				t.Fatalf("unexpected stored response: %+v, %v", rows, err)
			}
			if reasons := doneReasons(events); len(reasons) != 1 || reasons[0] != tt.terminal {
				t.Fatalf("terminal reasons = %v, want %s", reasons, tt.terminal)
			}
			wantReset := 0
			if tt.terminal == "complete" && tt.attempts == 2 {
				wantReset = 1
			}
			if events.count("chat:reset") != wantReset || events.count("chat:tool") != 0 {
				t.Fatal("unexpected response reset or tool action")
			}
			agents, err := db.ListAgentsByConversation(ctx, conversation.ID)
			if err != nil || len(agents) != 0 {
				t.Fatalf("a text reply created an agent: %+v, %v", agents, err)
			}
		})
	}
}

func TestStopPreservesDraftDuringTextReplyRecovery(t *testing.T) {
	var requests atomic.Int32
	recovering := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if requests.Add(1) == 1 {
			writeTextReplyFixture(w, "Here is the workshop outline", "length")
			return
		}
		if _, err := io.Copy(io.Discard, req.Body); err != nil {
			t.Errorf("read recovery request: %v", err)
		}
		close(recovering)
		select {
		case <-req.Context().Done():
		case <-time.After(6 * time.Second):
			t.Error("the recovery request was not canceled")
		}
	}))
	defer server.Close()
	rt, db, events := newTestRuntimeWithLLM(t, server.URL)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conversation, err := db.CreateConversation(ctx, "Notes", "")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- rt.Send(ctx, conversation.ID, "/reply Write an outline", nil) }()
	select {
	case <-recovering:
	case <-ctx.Done():
		t.Fatal("the recovery request did not start")
	}
	if err := rt.StopTurn(ctx, conversation.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("Stop did not cancel the recovery request")
	}
	rows, err := db.ListMessages(ctx, conversation.ID)
	if err != nil || len(rows) != 3 || rows[1].Content != "Here is the workshop outline" || rows[1].ResponseState != "interrupted" {
		t.Fatalf("the interrupted draft was not preserved: %+v, %v", rows, err)
	}
	if events.count("chat:reset") != 0 {
		t.Fatal("Stop discarded the partial response")
	}
}
