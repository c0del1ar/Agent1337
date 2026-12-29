package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"agent1337/internal/llm"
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
