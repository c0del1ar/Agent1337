package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// sseServer mem-broadcast respons SSE dari handler yang diberikan.
func sseServer(t *testing.T, handler http.HandlerFunc) (*httptest.Server, *int) {
	t.Helper()
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func writeSSE(w http.ResponseWriter, chunks ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	fl := w.(http.Flusher)
	for _, c := range chunks {
		fmt.Fprintf(w, "data: %s\n\n", c)
		fl.Flush()
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
	fl.Flush()
}

func chunk(content string) string {
	b, _ := json.Marshal(map[string]any{
		"choices": []map[string]any{{"delta": map[string]any{"content": content}}},
	})
	return string(b)
}

func toolCallChunk(id, name, args string) string {
	b, _ := json.Marshal(map[string]any{
		"choices": []map[string]any{{
			"delta": map[string]any{
				"tool_calls": []map[string]any{{
					"index": 0, "id": id, "type": "function",
					"function": map[string]any{"name": name, "arguments": args},
				}},
			},
			"finish_reason": "tool_calls",
		}},
	})
	return string(b)
}

func TestStreamChatAssemblesContentAndToolCalls(t *testing.T) {
	srv, _ := sseServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeSSE(w,
			chunk("Halo "),
			chunk("dunia"),
			toolCallChunk("call_1", "discover_hosts", `{"targets":"10.0.0.0/30"}`),
		)
	})

	c := New(Config{BaseURL: srv.URL, Model: "test", APIKey: "k", Timeout: 5 * time.Second})
	var got strings.Builder
	res, err := c.StreamChat(context.Background(), Request{Messages: []Message{
		{Role: RoleUser, Content: "hi"},
	}}, func(e StreamEvent) error {
		got.WriteString(e.Content)
		return nil
	})
	if err != nil {
		t.Fatalf("StreamChat: %v", err)
	}
	if res.Content != "Halo dunia" {
		t.Fatalf("content = %q", res.Content)
	}
	if res.FinishReason != "tool_calls" {
		t.Fatalf("finish = %q", res.FinishReason)
	}
	if len(res.ToolCalls) != 1 || res.ToolCalls[0].Function.Name != "discover_hosts" {
		t.Fatalf("toolcalls = %+v", res.ToolCalls)
	}
	args, _ := res.ToolCalls[0].Function.Args()
	if args["targets"] != "10.0.0.0/30" {
		t.Fatalf("args = %v", args)
	}
	if got.String() != "Halo dunia" {
		t.Fatalf("delta callback = %q", got.String())
	}
}

func TestStreamChatRetriesOn5xx(t *testing.T) {
	attempt := 0
	srv, calls := sseServer(t, func(w http.ResponseWriter, r *http.Request) {
		attempt++
		if attempt == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			fmt.Fprintln(w, "boom")
			return
		}
		writeSSE(w, chunk("ok"))
	})

	c := New(Config{BaseURL: srv.URL, Model: "test", Timeout: 5 * time.Second})
	res, err := c.StreamChat(context.Background(), Request{Messages: []Message{{Role: RoleUser}}}, func(StreamEvent) error { return nil })
	if err != nil {
		t.Fatalf("StreamChat: %v", err)
	}
	if res.Content != "ok" || *calls != 2 {
		t.Fatalf("res=%+v calls=%d", res, *calls)
	}
}

func TestStreamChatNoRetryOn401(t *testing.T) {
	srv, calls := sseServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprintln(w, `{"error":"bad key"}`)
	})

	c := New(Config{BaseURL: srv.URL, Model: "test", Timeout: 5 * time.Second})
	_, err := c.StreamChat(context.Background(), Request{Messages: []Message{{Role: RoleUser}}}, func(StreamEvent) error { return nil })
	if err == nil {
		t.Fatal("harus error")
	}
	var authErr *ErrAuth
	if !errors.As(err, &authErr) {
		t.Fatalf("error bukan ErrAuth: %v", err)
	}
	if *calls != 1 {
		t.Fatalf("401 tidak boleh di-retry, calls=%d", *calls)
	}
}

func TestStreamChatSurfaces400Body(t *testing.T) {
	srv, _ := sseServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprintln(w, `{"error":{"message":"model does not support tools","type":"invalid_request_error"}}`)
	})

	c := New(Config{BaseURL: srv.URL, Model: "test", Timeout: 5 * time.Second})
	_, err := c.StreamChat(context.Background(), Request{Messages: []Message{{Role: RoleUser}}}, func(StreamEvent) error { return nil })
	if err == nil {
		t.Fatal("harus error")
	}
	var statusErr *ErrStatus
	if !errors.As(err, &statusErr) {
		t.Fatalf("error bukan ErrStatus: %v", err)
	}
	if !strings.Contains(err.Error(), "model does not support tools") {
		t.Fatalf("body provider tidak muncul di pesan error: %v", err)
	}
}
