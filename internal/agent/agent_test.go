package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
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
	"agent1337/internal/tools"
)

type collectEmitter struct {
	mu     sync.Mutex
	events map[string][]any
}

func newCollector() *collectEmitter { return &collectEmitter{events: map[string][]any{}} }

func (c *collectEmitter) Emit(event string, payload any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events[event] = append(c.events[event], payload)
}

func (c *collectEmitter) count(event string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.events[event])
}

// mockLLM mensimulasikan provider: respons pertama tool call
// discover_hosts, respons kedua jawaban final.
func mockLLM(t *testing.T, port int) *httptest.Server {
	turn := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		turn++
		var req llm.Request
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		switch turn {
		case 1:
			// Validasi bahwa manifest tool dikirim.
			if len(req.Tools) == 0 {
				t.Error("mock: request tanpa tools manifest")
			}
			args, _ := json.Marshal(map[string]any{
				"targets":    "127.0.0.1",
				"method":     "tcp",
				"probe_port": port,
				"timeout_ms": 500,
			})
			chunk, _ := json.Marshal(map[string]any{
				"choices": []map[string]any{{
					"delta": map[string]any{
						"tool_calls": []map[string]any{{
							"index": 0, "id": "call_1", "type": "function",
							"function": map[string]any{"name": "discover_hosts", "arguments": string(args)},
						}},
					},
					"finish_reason": "tool_calls",
				}},
			})
			fmt.Fprintf(w, "data: %s\n\n", chunk)
		default:
			// Respons final harus mengandung pesan tool hasil.
			hasToolMsg := false
			for _, m := range req.Messages {
				if m.Role == llm.RoleTool {
					hasToolMsg = true
					if !strings.Contains(m.Content, `"live"`) {
						t.Errorf("mock: summary tool tidak memuat counter live: %s", m.Content)
					}
				}
			}
			if !hasToolMsg {
				t.Error("mock: konteks giliran kedua tidak berisi hasil tool")
			}
			for _, part := range []string{"Found ", "1 live host", " on target."} {
				c, _ := json.Marshal(map[string]any{
					"choices": []map[string]any{{"delta": map[string]any{"content": part}}},
				})
				fmt.Fprintf(w, "data: %s\n\n", c)
				f.Flush()
			}
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		f.Flush()
	}))
	t.Cleanup(srv.Close)
	return srv
}

// registerTools sekali saja — Register panic untuk duplicate.
var registerOnce sync.Once

func registerTools() {
	registerOnce.Do(func() {
		registry.Register(tools.DiscoverHosts())
		registry.Register(tools.ReadInput())
		registry.Register(tools.ListResults())
		registry.Register(tools.WorkspaceInfo())
		registry.Register(tools.ShellRun())
	})
}

func newTestRuntime(t *testing.T, port int) (*Runtime, *store.DB, *collectEmitter) {
	t.Helper()
	return newTestRuntimeWithLLM(t, mockLLM(t, port).URL)
}

func newTestRuntimeWithLLM(t *testing.T, baseURL string) (*Runtime, *store.DB, *collectEmitter) {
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
	return rt, db, emit
}

func TestSendFullFlow(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port

	rt, db, emit := newTestRuntime(t, port)

	conv, err := db.CreateConversation(context.Background(), "", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		done <- rt.Send(context.Background(), conv.ID, "scan this host please", nil)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Send: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Send timeout")
	}

	// Event streaming: delta + done.
	if emit.count("chat:delta") < 3 {
		t.Fatalf("delta events = %d", emit.count("chat:delta"))
	}
	if emit.count("chat:done") != 1 {
		t.Fatalf("done events = %d", emit.count("chat:done"))
	}

	// Persist: user + assistant (dengan tool call & result).
	msgs, err := db.ListMessages(context.Background(), conv.ID)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("messages = %d, want 2 (user + assistant)", len(msgs))
	}
	assistant := msgs[1]
	if assistant.Role != "assistant" || len(assistant.ToolCalls) != 1 || len(assistant.ToolResults) != 1 {
		t.Fatalf("assistant message = %+v", assistant)
	}
	if assistant.ToolResults[0].Status != "ok" || assistant.ToolResults[0].TaskID == "" {
		t.Fatalf("tool result = %+v", assistant.ToolResults[0])
	}

	// Task tereksekusi dan complete.
	task, err := db.GetTask(context.Background(), assistant.ToolResults[0].TaskID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if task.Status != "completed" {
		t.Fatalf("task status = %s", task.Status)
	}
	if task.ConversationID == nil || *task.ConversationID != conv.ID {
		t.Fatal("task tidak terhubung ke percakapan")
	}
}

func TestSendRejectsConcurrentTurn(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	rt, db, _ := newTestRuntime(t, port)
	conv, _ := db.CreateConversation(context.Background(), "", "")

	// Giliran pertama berjalan (mock slow via busy loop is overkill —
	// pakai TryLock langsung).
	rt.turnMu.Lock()
	err = rt.Send(context.Background(), conv.ID, "second turn", nil)
	rt.turnMu.Unlock()
	if err != nil {
		t.Fatalf("Send saat giliran lain berjalan harus mengantre, bukan error: %v", err)
	}
	if got := len(rt.Queue()); got != 1 {
		t.Fatalf("antrean = %d, want 1", got)
	}
}

func TestBuildContextBudget(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()
	conv, _ := db.CreateConversation(context.Background(), "", "")
	// Isi riwayat besar: 40 pesan × 4.000 chars ≈ 160.000 chars.
	for i := 0; i < 40; i++ {
		_ = db.InsertMessage(context.Background(), store.Message{
			ConversationID: conv.ID,
			Role:           "user",
			Content:        strings.Repeat("x", 4000) + fmt.Sprint(i),
		})
		_ = db.InsertMessage(context.Background(), store.Message{
			ConversationID: conv.ID,
			Role:           "assistant",
			Content:        "ok",
		})
	}
	tools := []*registry.Tool{}
	msgs, err := BuildContext(db, conv.ID, "hello", nil, tools)
	if err != nil {
		t.Fatalf("BuildContext: %v", err)
	}
	total := 0
	for _, m := range msgs {
		total += len(m.Content)
	}
	// System prompt + budget + pesan user; harus jauh di bawah 160k.
	if total > 80_000 {
		t.Fatalf("konteks = %d chars, budget tidak bekerja", total)
	}
}

// mockGateLLM selalu meminta shell_run dengan perintah berisiko tinggi.
// Dipakai untuk membuktikan runtime tidak membekukan turn agent saat task
// menunggu persetujuan user.
func mockGateLLM(t *testing.T) *httptest.Server {
	t.Helper()
	turn := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		turn++
		var req llm.Request
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "text/event-stream")
		f, _ := w.(http.Flusher)
		switch turn {
		case 1:
			args, _ := json.Marshal(map[string]any{
				"command": "rm -rf " + t.TempDir(),
				"env":     "PATH=/tmp/attacker", // memaksa level high
			})
			chunk, _ := json.Marshal(map[string]any{
				"choices": []map[string]any{{
					"delta": map[string]any{
						"tool_calls": []map[string]any{{
							"index": 0, "id": "call_gate", "type": "function",
							"function": map[string]any{"name": "shell_run", "arguments": string(args)},
						}},
					},
					"finish_reason": "tool_calls",
				}},
			})
			fmt.Fprintf(w, "data: %s\n\n", chunk)
		default:
			// Giliran kedua harus melihat hasil tool di konteksnya.
			saw := false
			for _, m := range req.Messages {
				if m.Role == llm.RoleTool && strings.Contains(m.Content, "PARKED pending user approval") {
					saw = true
				}
			}
			if !saw {
				t.Error("mock: model tidak diberi tahu bahwa perintah menunggu persetujuan")
			}
			chunk, _ := json.Marshal(map[string]any{
				"choices": []map[string]any{{
					"delta":         map[string]any{"content": "Perintah itu menunggu persetujuanmu."},
					"finish_reason": "stop",
				}},
			})
			fmt.Fprintf(w, "data: %s\n\n", chunk)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		f.Flush()
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestHighRiskShellDoesNotBlockAgentTurn adalah regresi untuk M-1: runtime
// pernah memanggil TaskSummary yang menunggu task terminal. Untuk task
// ber-gate itu berarti turn agent membeku sampai user menyetujui ATAU
// timeout 5 menit. Sekarang harus langsung selesai.
func TestHighRiskShellDoesNotBlockAgentTurn(t *testing.T) {
	srv := mockGateLLM(t)
	rt, db, _ := newTestRuntimeWithLLM(t, srv.URL)

	conv, err := db.CreateConversation(context.Background(), "", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}

	done := make(chan error, 1)
	start := time.Now()
	go func() { done <- rt.Send(context.Background(), conv.ID, "hapus itu", nil) }()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Send: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Send membeku menunggu persetujuan user — agent loop menunggu task ber-gate")
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Errorf("turn terlalu lama: %v", elapsed)
	}

	// Hasil tool ke model harus menyatakan task menunggu persetujuan,
	// supaya model menjelaskannya ke user alih-alih mengulang perintah.
	msgs, err := db.ListMessages(context.Background(), conv.ID)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	found := false
	for _, m := range msgs {
		for _, tr := range m.ToolResults {
			if tr.Status == "pending_confirmation" {
				found = true
				if tr.TaskID == "" {
					t.Error("tool result pending harus membawa taskID agar UI bisa menautkannya")
				}
				if !strings.Contains(string(tr.Summary), "pending user approval") {
					t.Errorf("tool result harus menjelaskan persetujuan user: %s", string(tr.Summary))
				}
			}
		}
	}
	if !found {
		t.Errorf("tool result tidak menjelaskan bahwa perintah menunggu persetujuan user")
	}
}
