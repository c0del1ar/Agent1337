package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"agent1337/internal/llm"
)

// TestLoopCompactsInTurnAndContinues: ketika request berikutnya akan
// melewati budget konteks model, loop meringkas pertukaran tool lama dari
// giliran berjalan lalu melanjutkan — bukan berhenti sebagai parsial.
func TestLoopCompactsInTurnAndContinues(t *testing.T) {
	const rounds = 3
	var mu sync.Mutex
	var requests [][]llm.Message
	turn := 0
	hugeArgs := "{broken:" + strings.Repeat("x", 12_000)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req llm.Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		mu.Lock()
		requests = append(requests, append([]llm.Message(nil), req.Messages...))
		turn++
		n := turn
		mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		if n <= rounds {
			chunk, _ := json.Marshal(map[string]any{
				"choices": []map[string]any{{
					"delta": map[string]any{
						"tool_calls": []map[string]any{{
							"index": 0, "id": fmt.Sprintf("call_%d", n), "type": "function",
							"function": map[string]any{"name": "workspace_info", "arguments": hugeArgs},
						}},
					},
					"finish_reason": "tool_calls",
				}},
			})
			fmt.Fprintf(w, "data: %s\n\n", chunk)
		} else {
			c, _ := json.Marshal(map[string]any{
				"choices": []map[string]any{{
					"delta":         map[string]any{"content": "Finished after compaction."},
					"finish_reason": "stop",
				}},
			})
			fmt.Fprintf(w, "data: %s\n\n", c)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		f.Flush()
	}))
	t.Cleanup(srv.Close)

	rt, _, _ := newTestRuntimeWithLLM(t, srv.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	base := []llm.Message{
		{Role: llm.RoleSystem, Content: "You are a test agent."},
		{Role: llm.RoleUser, Content: "Run the task."},
	}
	tools := ToolDefinitions(rt.turnToolsFiltered(ctx))
	budget := estimateContextTokens(base, tools) + 2500
	rt.client = func(context.Context) (*llm.Client, error) {
		return llm.New(llm.Config{
			BaseURL: srv.URL, Model: "mock", Timeout: 5 * time.Second,
			MaxInputTokens: budget,
		}), nil
	}
	var summarized []string
	rt.summarize = func(_ context.Context, _ *llm.Client, transcript string) (string, error) {
		mu.Lock()
		summarized = append(summarized, transcript)
		mu.Unlock()
		return "Earlier tool calls were rejected and can be retried.", nil
	}

	out := rt.runAgentLoop(ctx, loopSpec{
		msgs:       base,
		convID:     "c1",
		msgID:      "m1",
		taskConvID: "c1",
		emit:       false,
	})
	if out.err != nil {
		t.Fatalf("runAgentLoop err = %v", out.err)
	}
	if out.partialReason != "" {
		t.Fatal("turn became partial instead of continuing after compaction")
	}
	if out.content != "Finished after compaction." {
		t.Fatalf("content = %q", out.content)
	}
	if len(out.toolCalls) != rounds {
		t.Fatalf("tool calls = %d, want %d", len(out.toolCalls), rounds)
	}
	if len(summarized) == 0 {
		t.Fatal("summarizer was never called for mid-turn compaction")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(requests) != rounds+1 {
		t.Fatalf("provider requests = %d, want %d", len(requests), rounds+1)
	}
	last := requests[len(requests)-1]
	if len(last) < 2 || last[0].Role != llm.RoleSystem || last[1].Role != llm.RoleUser {
		t.Fatalf("initial context was modified: %+v", last)
	}
	foundSummary := false
	for _, m := range last {
		if strings.HasPrefix(m.Content, loopCompactionPrefix) &&
			strings.Contains(m.Content, "Earlier tool calls were rejected") {
			foundSummary = true
		}
		if len(m.Content) > 2000 {
			t.Fatalf("uncompacted tool payload remains in final request")
		}
		for _, tc := range m.ToolCalls {
			if len(tc.Function.Arguments) > 2000 {
				t.Fatalf("uncompacted tool call remains in final request")
			}
		}
	}
	if !foundSummary {
		t.Fatalf("in-turn compaction summary missing from final request: %+v", last)
	}
	for i, msgs := range requests {
		for j := 0; j < len(msgs); j++ {
			if msgs[j].Role != llm.RoleAssistant || len(msgs[j].ToolCalls) == 0 {
				continue
			}
			calls := msgs[j].ToolCalls
			for k, call := range calls {
				idx := j + 1 + k
				if idx >= len(msgs) || msgs[idx].Role != llm.RoleTool || msgs[idx].ToolCallID != call.ID {
					t.Fatalf("request %d has orphaned tool call %q at %d", i, call.ID, j)
				}
			}
			j += len(calls)
		}
	}
}

// TestLoopCompactionFallsBackWhenSummarizerFails: kegagalan penjumlah
// tidak menghentikan giliran; transkrip ringkas deterministik dipakai.
func TestLoopCompactionFallsBackWhenSummarizerFails(t *testing.T) {
	hugeArgs := "{broken:" + strings.Repeat("y", 12_000)
	turn := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		turn++
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		if turn == 1 {
			chunk, _ := json.Marshal(map[string]any{
				"choices": []map[string]any{{
					"delta": map[string]any{
						"tool_calls": []map[string]any{{
							"index": 0, "id": "call_1", "type": "function",
							"function": map[string]any{"name": "workspace_info", "arguments": hugeArgs},
						}},
					},
					"finish_reason": "tool_calls",
				}},
			})
			fmt.Fprintf(w, "data: %s\n\n", chunk)
		} else {
			c, _ := json.Marshal(map[string]any{
				"choices": []map[string]any{{
					"delta":         map[string]any{"content": "Finished with fallback."},
					"finish_reason": "stop",
				}},
			})
			fmt.Fprintf(w, "data: %s\n\n", c)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		f.Flush()
	}))
	t.Cleanup(srv.Close)

	rt, _, _ := newTestRuntimeWithLLM(t, srv.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	base := []llm.Message{
		{Role: llm.RoleSystem, Content: "You are a test agent."},
		{Role: llm.RoleUser, Content: "Run the task."},
	}
	tools := ToolDefinitions(rt.turnToolsFiltered(ctx))
	budget := estimateContextTokens(base, tools) + 2500
	rt.client = func(context.Context) (*llm.Client, error) {
		return llm.New(llm.Config{
			BaseURL: srv.URL, Model: "mock", Timeout: 5 * time.Second,
			MaxInputTokens: budget,
		}), nil
	}
	rt.summarize = func(context.Context, *llm.Client, string) (string, error) {
		return "", errors.New("summarizer unavailable")
	}

	out := rt.runAgentLoop(ctx, loopSpec{
		msgs:       base,
		convID:     "c2",
		msgID:      "m2",
		taskConvID: "c2",
		emit:       false,
	})
	if out.err != nil || out.partialReason != "" {
		t.Fatalf("out err=%v partial=%v, want continued turn", out.err, out.partialReason)
	}
	if out.content != "Finished with fallback." {
		t.Fatalf("content = %q", out.content)
	}
}
