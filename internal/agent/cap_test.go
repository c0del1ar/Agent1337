package agent

// Pengujian loop tanpa batas iterasi: agen boleh terus memanggil tool
// melewati batas lama (8 untuk chat, 12 untuk worker) sampai model
// menjawab final, dan Continue tetap bisa melanjutkan giliran berikutnya.
// Sekalian memverifikasi detak provider:status (PLAN/01 §5).

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"agent1337/internal/llm"
	"agent1337/internal/store"
)

// mockCapLLM: `toolCallResponses` respons pertama selalu tool call dengan
// argumen JSON tidak valid (ditolak gateway tanpa mengeksekusi apa pun —
// murah dan deterministik), sisanya jawaban final.
func mockCapLLM(t *testing.T, toolCallResponses int) *httptest.Server {
	turn := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		turn++
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		if turn <= toolCallResponses {
			chunk, _ := json.Marshal(map[string]any{
				"choices": []map[string]any{{
					"delta": map[string]any{
						"tool_calls": []map[string]any{{
							"index": 0, "id": fmt.Sprintf("call_%d", turn), "type": "function",
							"function": map[string]any{"name": "workspace_info", "arguments": "{not-json"},
						}},
					},
					"finish_reason": "tool_calls",
				}},
			})
			fmt.Fprintf(w, "data: %s\n\n", chunk)
		} else {
			c, _ := json.Marshal(map[string]any{
				"choices": []map[string]any{{"delta": map[string]any{"content": "Continued and finished."}}},
			})
			fmt.Fprintf(w, "data: %s\n\n", c)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		f.Flush()
	}))
	t.Cleanup(srv.Close)
	return srv
}

func doneReasons(emit *collectEmitter) []string {
	emit.mu.Lock()
	defer emit.mu.Unlock()
	var out []string
	for _, p := range emit.events["chat:done"] {
		if d, ok := p.(donePayload); ok {
			out = append(out, d.Reason)
		}
	}
	return out
}

func TestLoopHasNoIterationCap(t *testing.T) {
	// Lebih dari batas lama (MaxIterations=8, WorkerMaxIterations=12):
	// model tetap boleh memanggil tool sampai akhirnya menjawab final.
	const toolRounds = 15
	rt, db, emit := newTestRuntimeWithLLM(t, mockCapLLM(t, toolRounds).URL)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conv, err := db.CreateConversation(ctx, "no cap test", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	if err := rt.Send(ctx, conv.ID, "scan everything", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}

	reasons := doneReasons(emit)
	if len(reasons) != 1 || reasons[0] != "complete" {
		t.Fatalf("chat:done reasons = %v, want [complete]", reasons)
	}

	msgs, err := db.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	var assistant *store.Message
	for i := range msgs {
		if msgs[i].Role == "assistant" {
			assistant = &msgs[i]
		}
	}
	if assistant == nil || len(assistant.ToolCalls) != toolRounds {
		t.Fatalf("assistant tool calls = %d, want %d", assistantToolCalls(assistant), toolRounds)
	}
	if !strings.Contains(assistant.Content, "Continued and finished.") {
		t.Errorf("jawaban final tidak tersimpan: %q", assistant.Content)
	}

	// Detak provider:status mengalir dari panggilan nyata.
	if n := emit.count("provider:status"); n < toolRounds+1 {
		t.Fatalf("provider:status = %d events, want >= %d", n, toolRounds+1)
	}

	// Continue tetap berfungsi setelah giliran selesai, tanpa pesan user baru.
	userCount := 0
	for _, m := range msgs {
		if m.Role == "user" {
			userCount++
		}
	}
	if err := rt.Continue(ctx, conv.ID); err != nil {
		t.Fatalf("Continue: %v", err)
	}
	reasons = doneReasons(emit)
	if len(reasons) != 2 || reasons[1] != "complete" {
		t.Fatalf("chat:done reasons setelah Continue = %v, want [complete, complete]", reasons)
	}
	msgs, _ = db.ListMessages(ctx, conv.ID)
	userAfter := 0
	for _, m := range msgs {
		if m.Role == "user" {
			userAfter++
		}
	}
	if userAfter != userCount {
		t.Errorf("Continue menambah pesan user (%d → %d) — instruksi lanjutan tidak boleh dipersist", userCount, userAfter)
	}
}

func assistantToolCalls(m *store.Message) int {
	if m == nil {
		return 0
	}
	return len(m.ToolCalls)
}

// TestContinueWithoutHistory: Continue di conversation kosong tetap
// berjalan — model menerima instruksi lanjutan sebagai konteks.
func TestContinueWithoutHistory(t *testing.T) {
	rt, db, emit := newTestRuntimeWithLLM(t, mockCapLLM(t, 0).URL) // langsung final
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	conv, err := db.CreateConversation(ctx, "fresh", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	if err := rt.Continue(ctx, conv.ID); err != nil {
		t.Fatalf("Continue: %v", err)
	}
	reasons := doneReasons(emit)
	if len(reasons) != 1 || reasons[0] != "complete" {
		t.Fatalf("reasons = %v, want [complete]", reasons)
	}
}

// Mode otonomi (PLAN/13): BuildContext menyuntikkan instruksi mode ke
// system prompt — plan/cautious/full terlihat model, standard tanpa
// injeksi.
func TestBuildContextInjectsModeInstruction(t *testing.T) {
	_, db, _ := newModeGateway(t)
	ctx := context.Background()
	conv, _ := db.CreateConversation(ctx, "mode test", "")
	if err := db.SetSetting(ctx, "agent.mode."+conv.ID, `"plan"`); err != nil {
		t.Fatalf("set mode: %v", err)
	}
	msgs, err := BuildContext(context.Background(), db, conv.ID, "scan subnet", nil, turnTools())
	if err != nil {
		t.Fatalf("BuildContext: %v", err)
	}
	if len(msgs) == 0 || msgs[0].Role != llm.RoleSystem {
		t.Fatal("pesan system hilang")
	}
	if !strings.Contains(msgs[0].Content, "CURRENT MODE: plan") {
		t.Error("instruksi plan mode tidak ada di system prompt")
	}

	// Standard: tanpa injeksi.
	if err := db.SetSetting(ctx, "agent.mode."+conv.ID, `"standard"`); err != nil {
		t.Fatalf("reset mode: %v", err)
	}
	msgs2, _ := BuildContext(context.Background(), db, conv.ID, "scan subnet", nil, turnTools())
	if strings.Contains(msgs2[0].Content, "CURRENT MODE") {
		t.Error("standard tidak boleh menyuntik instruksi mode")
	}
}

// newModeGateway: runtime + gateway + store untuk BuildContext mode test.
func newModeGateway(t *testing.T) (*Runtime, *store.DB, *collectEmitter) {
	t.Helper()
	return newTestRuntimeWithLLM(t, mockCapLLM(t, 0).URL)
}
