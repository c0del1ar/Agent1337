package agent

// Confirmation gate — desain approval yang mulus: orchestrator
// MENUNGGU keputusan user DI DALAM giliran (awaitGateDecision), jadi
// baris tool di timeline adalah "tanya"-nya (Allow/Deny inline) dan
// model melanjutkan dengan hasil nyata tanpa pernah menulis kalimat
// "menunggu persetujuan" yang pasti basi begitu user memutuskan.
//
// Yang diuji di sini:
//  1. approve mid-turn → tool result BERISI HASIL NYATA, giliran
//     lanjut di iterasi yang sama, dan ResumeAfterGate TIDAK menyala
//     (keputusan sudah dikonsumsi giliran hidup);
//  2. deny mid-turn → result rejected + pesan larangan retry, giliran
//     tetap lanjut;
//  3. ResumeAfterGate tetap ada sebagai JARING PENGELOM: keputusan
//     yang datang SETELAH giliran berakhir (mis. turn di-Stop lalu
//     user menyetujui dari inbox) tetap menyuntikkan giliran lanjutan.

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

// gateResumeTool: tool utility ber-risiko high — dipanggil agent,
// gateway memarkirnya sebagai pending_confirmation. Nama unik per
// pemanggilan: Register panic untuk duplicate dan test binary bisa
// jalan >1 kali.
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

// plainTool: utility tanpa risiko — tidak pernah ber-gate; dipakai
// test yang tidak menyentuh jalur persetujuan.
func plainTool() *registry.Tool {
	tool := &registry.Tool{
		Name:     fmt.Sprintf("plain_probe_%d", time.Now().UnixNano()),
		Version:  "1.0.0",
		Category: "test",
		Kind:     registry.KindUtility,
		Params:   []registry.Param{},
		Run: func(_ context.Context, _ registry.Input, _ registry.Emitter) (registry.Output, error) {
			return registry.Output{Summary: registry.SummarySpec{Status: "ok"}}, nil
		},
	}
	registry.Register(tool)
	return tool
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

// waitForPendingTask memblokir sampai satu task ber-gate milik convID
// muncul dengan status pending_confirmation (diparkir gateway).
func waitForPendingTask(t *testing.T, db *store.DB, convID string) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		rows, err := db.ListTasksByConversation(context.Background(), convID, 10)
		if err == nil {
			for _, r := range rows {
				if r.Status == "pending_confirmation" {
					return r.ID
				}
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("tidak ada task pending_confirmation muncul")
	return ""
}

// waitForDone menunggu event chat:done ke-n dan mengembalikannya.
func waitForDone(t *testing.T, emit *collectEmitter, n int, msg string) donePayload {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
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

// gateInTurnLLM: mock dua giliran — tool call, lalu jawaban final
// setelah tool result. onFinal menerima request giliran kedua untuk
// assersi; panggilan ketiga (resume yang tidak seharusnya menyala)
// gagalkan test.
func gateInTurnLLM(t *testing.T, toolName string, onFinal func(req llm.Request)) (*httptest.Server, func() int) {
	var mu sync.Mutex
	turn := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req llm.Request
		_ = json.NewDecoder(r.Body).Decode(&req)
		mu.Lock()
		turn++
		n := turn
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		switch {
		case n == 1:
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
		default:
			if n > 2 {
				t.Errorf("provider dipanggil %d kali — keputusan harus dikonsumsi giliran hidup, bukan lewat resume", n)
			}
			if onFinal != nil {
				onFinal(req)
			}
			streamFinal(w, f, "Continuing with the result.")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		f.Flush()
	}))
	t.Cleanup(srv.Close)
	return srv, func() int {
		mu.Lock()
		defer mu.Unlock()
		return turn
	}
}

// streamFinal menulis jawaban final dua-chunk (SSE).
func streamFinal(w http.ResponseWriter, f http.Flusher, text string) {
	for _, part := range []string{text[:len(text)/2], text[len(text)/2:]} {
		c, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{"delta": map[string]any{"content": part}}},
		})
		fmt.Fprintf(w, "data: %s\n\n", c)
		f.Flush()
	}
}

// toolMessages menggabungkan seluruh isi pesan tool dari request.
func toolMessages(req llm.Request) string {
	var b strings.Builder
	for _, m := range req.Messages {
		if m.Role == llm.RoleTool {
			b.WriteString(m.Content)
			b.WriteString("\n")
		}
	}
	return b.String()
}

func TestGateDecisionApprovedContinuesInTurn(t *testing.T) {
	tool := gateResumeTool()
	srv, calls := gateInTurnLLM(t, tool.Name, func(req llm.Request) {
		seen := toolMessages(req)
		if !strings.Contains(seen, "probe ran") {
			t.Errorf("model tidak melihat HASIL NYATA setelah approve: %s", seen)
		}
		if strings.Contains(seen, "pending_confirmation") {
			t.Errorf("orchestrator tidak boleh lagi melihat status pending: %s", seen)
		}
	})
	rt, tasks, db, emit := newGateResumeRuntime(t, srv.URL)
	// Notifier terpasang seperti produksi: harus TIDAK memicu resume
	// karena giliran hidup yang mengonsumsi keputusannya.
	tasks.SetGateNotifier(func(gr taskmgr.GateResolution) {
		rt.ResumeAfterGate(gr.TaskID, gr.ConvID, gr.Tool, gr.Approved, gr.Reason)
	})

	conv, err := db.CreateConversation(context.Background(), "", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}

	sendErr := make(chan error, 1)
	go func() { sendErr <- rt.Send(context.Background(), conv.ID, "run the probe", nil) }()
	taskID := waitForPendingTask(t, db, conv.ID)
	if err := tasks.Approve(taskID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	select {
	case err := <-sendErr:
		if err != nil {
			t.Fatalf("Send: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Send tidak selesai setelah approve — gate wait macet")
	}

	if done := waitForDone(t, emit, 1, "giliran tidak selesai"); done.Reason != "complete" {
		t.Fatalf("done reason = %q, ingin complete (bukan waiting_approval)", done.Reason)
	}
	if got := calls(); got != 2 {
		t.Fatalf("provider calls = %d, ingin 2 (tool call + lanjutan in-turn)", got)
	}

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
	if assistant == nil || len(assistant.ToolResults) != 1 {
		t.Fatalf("assistant message salah: %+v", assistant)
	}
	if got := assistant.ToolResults[0].Status; got != "ok" {
		t.Fatalf("ToolResults[0].Status = %q, ingin ok", got)
	}
	if !strings.Contains(string(assistant.ToolResults[0].Summary), "probe ran") {
		t.Fatalf("hasil tersimpan tidak membawa output task: %s", string(assistant.ToolResults[0].Summary))
	}
}

func TestGateDecisionDeniedContinuesInTurn(t *testing.T) {
	tool := gateResumeTool()
	srv, calls := gateInTurnLLM(t, tool.Name, func(req llm.Request) {
		seen := toolMessages(req)
		if !strings.Contains(seen, "did not approve") {
			t.Errorf("model tidak diberi tahu bahwa call ditolak: %s", seen)
		}
		if !strings.Contains(seen, `"status":"rejected"`) {
			t.Errorf("status rejected tidak sampai ke model: %s", seen)
		}
	})
	rt, tasks, db, emit := newGateResumeRuntime(t, srv.URL)
	tasks.SetGateNotifier(func(gr taskmgr.GateResolution) {
		rt.ResumeAfterGate(gr.TaskID, gr.ConvID, gr.Tool, gr.Approved, gr.Reason)
	})

	conv, err := db.CreateConversation(context.Background(), "", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}

	sendErr := make(chan error, 1)
	go func() { sendErr <- rt.Send(context.Background(), conv.ID, "run the probe", nil) }()
	taskID := waitForPendingTask(t, db, conv.ID)
	if err := tasks.Deny(taskID, "not authorized"); err != nil {
		t.Fatalf("Deny: %v", err)
	}
	select {
	case err := <-sendErr:
		if err != nil {
			t.Fatalf("Send: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Send tidak selesai setelah deny")
	}

	if done := waitForDone(t, emit, 1, "giliran tidak selesai"); done.Reason != "complete" {
		t.Fatalf("done reason = %q, ingin complete", done.Reason)
	}
	if got := calls(); got != 2 {
		t.Fatalf("provider calls = %d, ingin 2", got)
	}
}

// JARING PENGELOM: keputusan yang datang SETELAH giliran berakhir
// (turn di-Stop, app restart sebelum auto-deny, dsb.) tetap harus
// menyuntikkan giliran lanjutan lewat ResumeAfterGate.
func TestGateResumeAfterTurnEnded(t *testing.T) {
	cases := []struct {
		name     string
		approved bool
		reason   string
		wantMsg  string
	}{
		{"approved", true, "", "APPROVED"},
		{"denied", false, "not authorized", "DENIED by the user (reason: not authorized)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tool := gateResumeTool()
			var mu sync.Mutex
			turn := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req llm.Request
				_ = json.NewDecoder(r.Body).Decode(&req)
				mu.Lock()
				turn++
				mu.Unlock()
				w.Header().Set("Content-Type", "text/event-stream")
				f := w.(http.Flusher)
				seen := ""
				for _, m := range req.Messages {
					if m.Role == llm.RoleUser {
						seen += m.Content + "\n"
					}
				}
				if !strings.Contains(seen, "GATE RESOLUTION") || !strings.Contains(seen, tc.wantMsg) {
					t.Errorf("instruksi resume salah: %s", seen)
				}
				if tc.approved && !strings.Contains(seen, "completed") {
					t.Errorf("instruksi resume approved tidak membawa status task: %s", seen)
				}
				streamFinal(w, f, "Continuing.")
				fmt.Fprint(w, "data: [DONE]\n\n")
				f.Flush()
			}))
			t.Cleanup(srv.Close)

			rt, _, db, emit := newGateResumeRuntime(t, srv.URL)
			conv, err := db.CreateConversation(context.Background(), "", "")
			if err != nil {
				t.Fatalf("CreateConversation: %v", err)
			}
			// Task sudah terminal di DB (dijalankan sebelum giliran
			// berakhir / ditolak) — ResumeAfterGate membacanya lewat
			// TaskSummary.
			now := time.Now().Unix()
			row := store.Task{
				ID: "t_seed_" + tc.name, Tool: tool.Name, Status: "completed",
				Params: "{}", Workdir: t.TempDir(), CreatedAt: now,
			}
			convID := conv.ID
			row.ConversationID = &convID
			if err := db.CreateTask(context.Background(), row); err != nil {
				t.Fatalf("CreateTask: %v", err)
			}

			rt.ResumeAfterGate(row.ID, conv.ID, tool.Name, tc.approved, tc.reason)
			if done := waitForDone(t, emit, 1, "giliran resume tidak berjalan"); done.Reason != "complete" {
				t.Fatalf("done reason = %q, ingin complete", done.Reason)
			}
			mu.Lock()
			calls := turn
			mu.Unlock()
			if calls != 1 {
				t.Fatalf("provider calls = %d, ingin 1", calls)
			}
		})
	}
}

// TestLeadTextPersistedPerIteration: teks yang model alirkan SEBELUM
// tiap tool call tersimpan pada call pertama iterasi itu — bahan
// timeline terjalin UI. Content pesan tetap jawaban final saja.
func TestLeadTextPersistedPerIteration(t *testing.T) {
	tool := plainTool()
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

	rt, _, db, emit := newGateResumeRuntime(t, srv.URL)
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

// Lapisan retry luar: provider yang menjawab 5xx lebih lama dari
// retry internal client tidak boleh mematikan giliran di tengah
// pekerjaan. Loop mencoba ulang dengan backoff sendiri, memberi tahu
// UI lewat chat:retry, dan attempt baru membersihkan teks in-flight
// lewat chat:reset.
func TestStreamOuterRetryRecoversFromProviderOutage(t *testing.T) {
	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		// 3 request pertama = seluruh retry internal client untuk
		// outer attempt pertama; request ke-4 = outer retry yang sukses.
		if attempts <= 3 {
			w.WriteHeader(http.StatusInternalServerError)
			fmt.Fprintln(w, "boom")
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		streamFinal(w, f, "recovered answer")
		fmt.Fprint(w, "data: [DONE]\n\n")
		f.Flush()
	}))
	t.Cleanup(srv.Close)

	origBackoff := streamOuterBackoff
	streamOuterBackoff = []time.Duration{10 * time.Millisecond, 10 * time.Millisecond, 10 * time.Millisecond}
	t.Cleanup(func() { streamOuterBackoff = origBackoff })

	rt, _, db, emit := newGateResumeRuntime(t, srv.URL)
	conv, err := db.CreateConversation(context.Background(), "", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	if err := rt.Send(context.Background(), conv.ID, "talk to the provider", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if done := waitForDone(t, emit, 1, "giliran tidak selesai"); done.Reason != "complete" {
		t.Fatalf("done reason = %q, ingin complete (outage harus pulih)", done.Reason)
	}
	if attempts != 4 {
		t.Fatalf("HTTP attempts = %d, ingin 4 (3x inner + 1x outer)", attempts)
	}
	if emit.count("chat:retry") != 1 {
		t.Fatalf("chat:retry = %d, ingin 1", emit.count("chat:retry"))
	}
	if emit.count("chat:reset") < 2 {
		t.Fatalf("chat:reset = %d, ingin >=2 (inner retry menandai reset)", emit.count("chat:reset"))
	}
	msgs, err := db.ListMessages(context.Background(), conv.ID)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	found := false
	for _, m := range msgs {
		if m.Role == "assistant" && strings.Contains(m.Content, "recovered answer") {
			found = true
		}
	}
	if !found {
		t.Fatal("jawaban setelah pulih tidak tersimpan")
	}
}
