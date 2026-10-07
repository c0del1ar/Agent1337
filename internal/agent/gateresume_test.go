package agent

// Resolusi confirmation gate harus SAMPAI KE MODEL. Dua bug yang dulu
// membuat approval "tidak berguna":
//  1. giliran berakhir dengan status pending_confirmation yang tidak
//     pernah didefinisikan di system prompt — model membacanya sebagai
//     rejection dan menutup giliran sebagai selesai/gagal;
//  2. tidak ada yang melanjutkan percakapan setelah user memutuskan —
//     task selesai dijalankan taskmgr tapi hasilnya tidak pernah
//     disuntikkan ke model.
//
// Test ini menjalankan siklus penuh dengan mock LLM: Send → diparkir
// (done reason waiting_approval) → Approve/Deny → giliran lanjutan
// otomatis membawa GATE RESOLUTION + hasil task.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"agent1337/internal/audit"
	"agent1337/internal/gateway"
	"agent1337/internal/llm"
	"agent1337/internal/registry"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
)

// gateResumeTool: tool utility ber-risiko high — dipanggil agent, gateway
// memarkirnya sebagai pending_confirmation. Nama unik per pemanggilan:
// Register panic untuk duplicate dan test binary bisa jalan >1 kali.
func gateResumeTool() *registry.Tool {
	tool := &registry.Tool{
		Name:      fmt.Sprintf("gate_resume_probe_%d", time.Now().UnixNano()),
		Version:   "1.0.0",
		Category:  "test",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskHigh,
		Params:    []registry.Param{},
		Run: func(_ context.Context, _ registry.Input, _ registry.Emitter) (registry.Output, error) {
			return registry.Output{Summary: registry.SummarySpec{
				Status: "ok", Samples: []string{"probe ran"},
			}}, nil
		},
	}
	registry.Register(tool)
	return tool
}

// gateResumeLLM: server mock dengan skrip tiga giliran — tool call,
// jawaban setelah payload pending, lalu jawaban setelah GATE RESOLUTION.
// Setiap request dicatat untuk assersi.
func gateResumeLLM(t *testing.T, toolName string) (*httptest.Server, func() [][]llm.Message) {
	var mu sync.Mutex
	var turns [][]llm.Message
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req llm.Request
		_ = json.NewDecoder(r.Body).Decode(&req)
		mu.Lock()
		turns = append(turns, req.Messages)
		n := len(turns)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		switch n {
		case 1:
			args, _ := json.Marshal(map[string]any{})
			chunk, _ := json.Marshal(map[string]any{
				"choices": []map[string]any{{
					"delta": map[string]any{
						"tool_calls": []map[string]any{{
							"index": 0, "id": "call_1", "type": "function",
							"function": map[string]any{"name": toolName, "arguments": string(args)},
						}},
					},
					"finish_reason": "tool_calls",
				}},
			})
			fmt.Fprintf(w, "data: %s\n\n", chunk)
		case 2:
			// Giliran setelah payload pending: pastikan model MELIHAT
			// protokol parkir, bukan rejection.
			seen := ""
			for _, m := range req.Messages {
				if m.Role == llm.RoleTool {
					seen += m.Content + "\n"
				}
			}
			if !strings.Contains(seen, "pending_confirmation") || !strings.Contains(seen, "PARKED pending user approval") {
				t.Errorf("mock: payload pending tidak sampai ke model: %s", seen)
			}
			streamFinal(w, f, "Waiting for your approval.")
		default:
			// Giliran resume: instruksi GATE RESOLUTION wajib ada.
			seen := ""
			for _, m := range req.Messages {
				if m.Role == llm.RoleUser {
					seen += m.Content + "\n"
				}
			}
			if !strings.Contains(seen, "GATE RESOLUTION") {
				t.Errorf("mock: giliran resume tanpa GATE RESOLUTION: %s", seen)
			}
			streamFinal(w, f, "Continuing after the gate decision.")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		f.Flush()
	}))
	t.Cleanup(srv.Close)
	return srv, func() [][]llm.Message {
		mu.Lock()
		defer mu.Unlock()
		return append([][]llm.Message(nil), turns...)
	}
}

func streamFinal(w http.ResponseWriter, f http.Flusher, text string) {
	for _, part := range []string{text[:len(text)/2], text[len(text)/2:]} {
		c, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{"delta": map[string]any{"content": part}}},
		})
		fmt.Fprintf(w, "data: %s\n\n", c)
		f.Flush()
	}
}

func newGateResumeRuntime(t *testing.T, baseURL string) (*Runtime, *taskmgr.Manager, *store.DB, *collectEmitter) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	aud, err := audit.Open(dir, db, nil)
	if err != nil {
		t.Fatalf("audit.Open: %v", err)
	}

	registerTools()

	tasks := taskmgr.New(db, dir, nil)
	tasks.Recover()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	tasks.Start(ctx)

	gw := gateway.New(db, aud, tasks, nil)
	gw.SetContext(gateway.ContextProvider{WorkspacePath: dir})

	emit := newCollector()
	client := func(context.Context) (*llm.Client, error) {
		return llm.New(llm.Config{BaseURL: baseURL, Model: "mock", Timeout: 5 * time.Second}), nil
	}
	rt := New(gw, db, client, emit, nil)
	return rt, tasks, db, emit
}

func waitForDone(t *testing.T, emit *collectEmitter, n int, msg string) donePayload {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		emit.mu.Lock()
		events := append([]any(nil), emit.events["chat:done"]...)
		emit.mu.Unlock()
		if len(events) >= n {
			return events[n-1].(donePayload)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal(msg)
	return donePayload{}
}

// TestLeadTextPersistedPerIteration: teks yang model alirkan SEBELUM
// tiap tool call tersimpan pada call pertama iterasi itu — bahan
// timeline terjalin UI. Content pesan tetap jawaban final saja.
func TestLeadTextPersistedPerIteration(t *testing.T) {
	tool := gateResumeTool()
	lead := "Checking the target first."
	turn := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		turn++
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		switch turn {
		case 1:
			if c, err := json.Marshal(map[string]any{
				"choices": []map[string]any{{
					"delta":         map[string]any{"content": lead},
					"finish_reason": "tool_calls",
				}},
			}); err == nil {
				fmt.Fprintf(w, "data: %s\n\n", c)
			}
			args, _ := json.Marshal(map[string]any{})
			chunk, _ := json.Marshal(map[string]any{
				"choices": []map[string]any{{
					"delta": map[string]any{
						"tool_calls": []map[string]any{{
							"index": 0, "id": "call_1", "type": "function",
							"function": map[string]any{"name": tool.Name, "arguments": string(args)},
						}},
					},
				}},
			})
			fmt.Fprintf(w, "data: %s\n\n", chunk)
		default:
			streamFinal(w, f, "All done.")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		f.Flush()
	}))
	t.Cleanup(srv.Close)

	rt, tasks, db, emit := newGateResumeRuntime(t, srv.URL)
	_ = tasks
	conv, err := db.CreateConversation(context.Background(), "", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	if err := rt.Send(context.Background(), conv.ID, "probe it", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}
	waitForDone(t, emit, 1, "turn tidak selesai")

	msgs, err := db.ListMessages(context.Background(), conv.ID)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	var assistant *store.Message
	for i := range msgs {
		if msgs[i].Role == "assistant" {
			assistant = &msgs[i]
		}
	}
	if assistant == nil || len(assistant.ToolCalls) == 0 {
		t.Fatalf("assistant message tanpa tool call: %+v", assistant)
	}
	if got := assistant.ToolCalls[0].LeadText; got != lead {
		t.Fatalf("LeadText = %q, ingin %q", got, lead)
	}
	if len(assistant.ToolCalls) > 1 && assistant.ToolCalls[1].LeadText != "" {
		t.Fatal("LeadText hanya boleh pada call pertama iterasi")
	}
	if assistant.Content != "All done." {
		t.Fatalf("Content = %q, ingin jawaban final saja", assistant.Content)
	}
}

func TestGateResumeAfterApproval(t *testing.T) {
	tool := gateResumeTool()
	srv, turns := gateResumeLLM(t, tool.Name)
	rt, tasks, db, emit := newGateResumeRuntime(t, srv.URL)
	tasks.SetGateNotifier(func(gr taskmgr.GateResolution) {
		rt.ResumeAfterGate(gr.TaskID, gr.ConvID, gr.Tool, gr.Approved, gr.Reason)
	})

	conv, err := db.CreateConversation(context.Background(), "", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	if err := rt.Send(context.Background(), conv.ID, "run the risky probe", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if done := waitForDone(t, emit, 1, "giliran pertama tidak selesai"); done.Reason != "waiting_approval" {
		t.Fatalf("done reason = %q, ingin waiting_approval", done.Reason)
	}

	// Task ID dari hasil tool yang tersimpan, lalu payload pending-nya.
	msgs, err := db.ListMessages(context.Background(), conv.ID)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	var taskID string
	pendingPayload := ""
	for _, m := range msgs {
		for _, tr := range m.ToolResults {
			if tr.TaskID != "" {
				taskID = tr.TaskID
				if tr.Summary != nil {
					pendingPayload = string(tr.Summary)
				}
			}
		}
	}
	if taskID == "" {
		t.Fatal("task ID parkir tidak ditemukan di riwayat")
	}
	if !strings.Contains(pendingPayload, "PARKED pending user approval") {
		t.Fatalf("payload pending = %s, ingin protokol parkir", pendingPayload)
	}

	// User approve → giliran lanjutan OTOMATIS, tanpa pesan user baru.
	if err := tasks.Approve(taskID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if done := waitForDone(t, emit, 2, "giliran lanjutan tidak berjalan setelah approve"); done.Reason != "complete" {
		t.Fatalf("done reason kedua = %q, ingin complete", done.Reason)
	}

	// Instruksi resume membawa keputusan DAN hasil task (samples
	// "probe ran" berasal dari Run tool yang benar-benar dieksekusi).
	all := turns()
	resumeMsgs := all[len(all)-1]
	resumeText := ""
	for _, m := range resumeMsgs {
		if m.Role == llm.RoleUser {
			resumeText += m.Content + "\n"
		}
	}
	if !strings.Contains(resumeText, "APPROVED") {
		t.Fatalf("instruksi resume tidak menyebut approval: %s", resumeText)
	}
	if !strings.Contains(resumeText, "probe ran") {
		t.Fatalf("instruksi resume tidak membawa hasil task: %s", resumeText)
	}
}

func TestGateResumeAfterDenial(t *testing.T) {
	tool := gateResumeTool()
	srv, turns := gateResumeLLM(t, tool.Name)
	rt, tasks, db, emit := newGateResumeRuntime(t, srv.URL)
	tasks.SetGateNotifier(func(gr taskmgr.GateResolution) {
		rt.ResumeAfterGate(gr.TaskID, gr.ConvID, gr.Tool, gr.Approved, gr.Reason)
	})

	conv, err := db.CreateConversation(context.Background(), "", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	if err := rt.Send(context.Background(), conv.ID, "run the risky probe", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}
	waitForDone(t, emit, 1, "giliran pertama tidak selesai")

	msgs, err := db.ListMessages(context.Background(), conv.ID)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	var taskID string
	for _, m := range msgs {
		for _, tr := range m.ToolResults {
			if tr.TaskID != "" {
				taskID = tr.TaskID
			}
		}
	}
	if err := tasks.Deny(taskID, "not authorized"); err != nil {
		t.Fatalf("Deny: %v", err)
	}
	if done := waitForDone(t, emit, 2, "giliran lanjutan tidak berjalan setelah deny"); done.Reason != "complete" {
		t.Fatalf("done reason kedua = %q, ingin complete", done.Reason)
	}

	all := turns()
	resumeMsgs := all[len(all)-1]
	resumeText := ""
	for _, m := range resumeMsgs {
		if m.Role == llm.RoleUser {
			resumeText += m.Content + "\n"
		}
	}
	if !strings.Contains(resumeText, "DENIED by the user (reason: not authorized)") {
		t.Fatalf("instruksi resume tidak menyebut penolakan + alasannya: %s", resumeText)
	}
}
