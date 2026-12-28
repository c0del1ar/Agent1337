package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAnthropicMessageBlocks(t *testing.T) {
	calls := []ToolCall{{ID: "a", Function: Function{Name: "lookup", Arguments: `{"n":1}`}}, {ID: "b", Function: Function{Name: "list"}}}
	payload, err := marshalAnthropic(Request{Model: "native", ReasoningEffort: "high", Tools: []ToolDefinition{{Function: ToolFunctionSpec{Name: "lookup", Parameters: map[string]any{"type": "object"}}}},
		Messages: []Message{
			{Role: RoleSystem, Content: "instructions"},
			{Role: RoleUser, Content: "question", Images: []string{"data:image/png;base64,AAAA"}},
			{Role: RoleAssistant, Content: "checking", ToolCalls: calls},
			{Role: RoleTool, ToolCallID: "a", Content: "one"},
			{Role: RoleTool, ToolCallID: "b", Content: "two"},
		}})
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		System   string
		Messages []anthropicMessage
		Tools    []map[string]any
	}
	if json.Unmarshal(payload, &body) != nil || body.System != "instructions" || len(body.Messages) != 3 || len(body.Tools) != 1 || body.Tools[0]["input_schema"] == nil || strings.Contains(string(payload), "reasoning_effort") {
		t.Fatalf("bad wire shape %s", payload)
	}
	user, assistant, results := body.Messages[0], body.Messages[1], body.Messages[2]
	if user.Role != "user" || len(user.Content) != 2 || user.Content[1]["source"].(map[string]any)["data"] != "AAAA" {
		t.Fatal(user)
	}
	if assistant.Role != "assistant" || len(assistant.Content) != 3 || assistant.Content[1]["type"] != "tool_use" || assistant.Content[1]["input"].(map[string]any)["n"] != float64(1) {
		t.Fatal(assistant)
	}
	if results.Role != "user" || len(results.Content) != 2 || results.Content[0]["tool_use_id"] != "a" || results.Content[1]["tool_use_id"] != "b" {
		t.Fatal(results)
	}
}

func TestAnthropicStreamToolBlocks(t *testing.T) {
	const prefix = `data: {"type":"message_start"}
data: {"type":"ping"}
data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking"}}
data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"progress"}}
data: {"type":"content_block_stop","index":0}
data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":"checking"}}
data: {"type":"content_block_stop","index":1}
data: {"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"a","name":"lookup","input":{}}}
data: {"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"n\":"}}
data: {"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"1}"}}
data: {"type":"content_block_stop","index":2}
data: {"type":"content_block_start","index":3,"content_block":{"type":"tool_use","id":"b","name":"list","input":{}}}
data: {"type":"content_block_stop","index":3}
data: {"type":"message_delta","delta":{"stop_reason":"tool_use"}}
`
	const stop = `data: {"type":"message_stop"}`
	var events []string
	emit := func(e StreamEvent) error { events = append(events, e.Type); return nil }
	res, err := readAnthropicSSE(strings.NewReader(prefix+stop), emit)
	if err != nil || res.Content != "checking" || res.Reasoning != "progress" || res.FinishReason != "tool_calls" || strings.Join(events, ",") != "reasoning,delta,finish" || len(res.ToolCalls) != 2 || res.ToolCalls[0].Function.Arguments != `{"n":1}` || res.ToolCalls[1].ID != "b" {
		t.Fatal(res, err, events)
	}
	for _, broken := range []string{prefix, prefix + `data: {"type":"error","error":{"message":"synthetic-secret"}}`, strings.Replace(prefix, "1}", "1", 1) + stop, strings.Replace(prefix, `"index":3`, `"index":5`, 1) + stop} {
		res, err = readAnthropicSSE(strings.NewReader(broken), emit)
		if err == nil || strings.Contains(err.Error(), "synthetic-secret") || len(res.ToolCalls) != 0 {
			t.Fatal("released incomplete calls or raw error", err)
		}
	}
}

func TestAnthropicNoCredentialRedirect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/messages" || r.Header.Get("x-api-key") != "synthetic" {
			t.Error("unexpected request")
			return
		}
		http.Redirect(w, r, "/redirected", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	_, err := New(Config{BaseURL: srv.URL, Protocol: "anthropic", APIKey: "synthetic"}).StreamChat(context.Background(), Request{}, func(StreamEvent) error { return nil })
	var redirect *ErrRedirect
	if !errors.As(err, &redirect) {
		t.Fatal(err)
	}
}
