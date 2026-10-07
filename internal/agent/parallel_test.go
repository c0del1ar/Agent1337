package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"agent1337/internal/llm"
	"agent1337/internal/registry"
)

// parProbe adalah tool utility khusus test yang mengukur konkurensi NYATA
// di dalam Run. Tool utility dieksekusi gateway secara sinkron, jadi
// puncak yang terukur di sini adalah konkurensi tool call yang sebenarnya,
// bukan angka yang disimulasikan.
type parProbe struct {
	mu   sync.Mutex
	cur  int
	peak int
	ran  []string
}

func (p *parProbe) enter() {
	p.mu.Lock()
	p.cur++
	if p.cur > p.peak {
		p.peak = p.cur
	}
	p.mu.Unlock()
}

func (p *parProbe) exit() {
	p.mu.Lock()
	p.cur--
	p.mu.Unlock()
}

func (p *parProbe) reset() {
	p.mu.Lock()
	p.cur, p.peak, p.ran = 0, 0, nil
	p.mu.Unlock()
}

func (p *parProbe) stats() (int, []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.peak, append([]string(nil), p.ran...)
}

func (p *parProbe) run(_ context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	p.enter()
	defer p.exit()
	marker, _ := in.Params["marker"].(string)
	time.Sleep(30 * time.Millisecond)
	p.mu.Lock()
	p.ran = append(p.ran, marker)
	p.mu.Unlock()
	return registry.Output{Summary: registry.SummarySpec{
		Tool:   "par_probe",
		Status: "ok",
		Fields: map[string]any{"marker": marker},
	}}, nil
}

var (
	parOnce = sync.Once{}
	parInst = &parProbe{}
)

// registerParProbe mendaftarkan tool sekali — Register panic untuk
// duplicate, dan registry bersifat global untuk seluruh package test.
func registerParProbe() {
	parOnce.Do(func() {
		registry.Register(&registry.Tool{
			Name:        "par_probe",
			Category:    "utility",
			Kind:        registry.KindUtility,
			Description: "test-only concurrency probe",
			RiskLevel:   registry.RiskInfo,
			Params: []registry.Param{
				{Name: "marker", Type: registry.ParamString, Required: true, Description: "dikembalikan apa adanya"},
			},
			Run: parInst.run,
		})
	})
}

// parRequests menyimpan setiap request provider supaya test bisa
// membuktikan jumlah panggilan (satu iterasi = satu panggilan) dan
// urutan tool message yang dikirim balik ke model.
type parRequests struct {
	mu   sync.Mutex
	reqs []llm.Request
}

func (p *parRequests) add(r llm.Request) {
	p.mu.Lock()
	p.reqs = append(p.reqs, r)
	p.mu.Unlock()
}

func (p *parRequests) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.reqs)
}

func (p *parRequests) at(i int) llm.Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.reqs[i]
}

// mockParLLM menjawab dengan n tool call sekaligus dalam satu pesan
// assistant, lalu jawaban final pada panggilan berikutnya.
func mockParLLM(t *testing.T, n int) (*httptest.Server, *parRequests) {
	t.Helper()
	rec := &parRequests{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req llm.Request
		_ = json.NewDecoder(r.Body).Decode(&req)
		rec.add(req)

		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		var chunk []byte
		if rec.count() == 1 {
			calls := make([]map[string]any, 0, n)
			for i := 0; i < n; i++ {
				args, _ := json.Marshal(map[string]any{"marker": fmt.Sprintf("m%d", i)})
				calls = append(calls, map[string]any{
					"index": i,
					"id":    fmt.Sprintf("call_%d", i),
					"type":  "function",
					"function": map[string]any{
						"name":      "par_probe",
						"arguments": string(args),
					},
				})
			}
			chunk, _ = json.Marshal(map[string]any{
				"choices": []map[string]any{{
					"delta":         map[string]any{"tool_calls": calls},
					"finish_reason": "tool_calls",
				}},
			})
		} else {
			chunk, _ = json.Marshal(map[string]any{
				"choices": []map[string]any{{"delta": map[string]any{"content": "selesai"}}},
			})
		}
		fmt.Fprintf(w, "data: %s\n\n", chunk)
		fmt.Fprint(w, "data: [DONE]\n\n")
		f.Flush()
	}))
	t.Cleanup(srv.Close)
	return srv, rec
}

// toolTail memisahkan pesan assistant yang membawa tool call dari
// pesan-pesan tool yang mengikutinya di ekor request.
func toolTail(req llm.Request) (llm.Message, []llm.Message) {
	start := -1
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == llm.RoleTool {
			start = i
			continue
		}
		break
	}
	if start <= 0 {
		return llm.Message{}, nil
	}
	end := start
	for end < len(req.Messages) && req.Messages[end].Role == llm.RoleTool {
		end++
	}
	return req.Messages[start-1], req.Messages[start:end]
}

func TestParallelToolCallsShareOneIteration(t *testing.T) {
	const n = 3
	registerParProbe()
	parInst.reset()

	srv, rec := mockParLLM(t, n)
	rt, db, emit := newTestRuntimeWithLLM(t, srv.URL)

	conv, err := db.CreateConversation(context.Background(), "", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	if err := rt.Send(context.Background(), conv.ID, "scan semua", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}

	// Tiga tool call = SATU iterasi = dua panggilan provider (satu
	// tool_calls, satu final). Loop satu call per langkah akan menaikkan
	// angka ini.
	if got := rec.count(); got != 2 {
		t.Fatalf("provider calls = %d, want 2 (1 batch tool + 1 final)", got)
	}

	assistant, tools := toolTail(rec.at(1))
	if len(assistant.ToolCalls) != n {
		t.Fatalf("assistant tool calls = %d, want %d", len(assistant.ToolCalls), n)
	}
	if len(tools) != n {
		t.Fatalf("tool messages = %d, want %d", len(tools), n)
	}
	for i, m := range tools {
		wantID := fmt.Sprintf("call_%d", i)
		if m.ToolCallID != wantID {
			t.Errorf("tool[%d].ToolCallID = %q, want %q", i, m.ToolCallID, wantID)
		}
		if want := fmt.Sprintf("%q", fmt.Sprintf("m%d", i)); !strings.Contains(m.Content, want) {
			t.Errorf("tool[%d] content = %s, want marker m%d", i, m.Content, i)
		}
	}

	// 2n event: n pengumuman (sebelum eksekusi) + n penutup ber-status —
	// penutup yang menutup baris "Running…" di timeline live.
	if emit.count("chat:tool") != 2*n {
		t.Errorf("chat:tool events = %d, want %d (announce + completion per call)", emit.count("chat:tool"), 2*n)
	}

	msgs, err := db.ListMessages(context.Background(), conv.ID)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("messages = %d, want 2", len(msgs))
	}
	if len(msgs[1].ToolCalls) != n || len(msgs[1].ToolResults) != n {
		t.Fatalf("assistant persisted calls=%d results=%d, want %d/%d",
			len(msgs[1].ToolCalls), len(msgs[1].ToolResults), n, n)
	}
	for i, tr := range msgs[1].ToolResults {
		wantID := fmt.Sprintf("call_%d", i)
		if tr.ID != wantID {
			t.Errorf("ToolResults[%d].ID = %q, want %q — hasil harus ikut urutan call", i, tr.ID, wantID)
		}
		if tr.Status != "ok" {
			t.Errorf("ToolResults[%d].Status = %q, want ok", i, tr.Status)
		}
	}
}

func TestParallelCallsRespectWaveBound(t *testing.T) {
	n := MaxParallelToolCalls*2 + 1 // 9 call: tiga gelombang
	registerParProbe()
	parInst.reset()

	srv, rec := mockParLLM(t, n)
	rt, db, _ := newTestRuntimeWithLLM(t, srv.URL)

	conv, err := db.CreateConversation(context.Background(), "", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	if err := rt.Send(context.Background(), conv.ID, "banyak sekaligus", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}

	peak, ran := parInst.stats()
	if len(ran) != n {
		t.Errorf("tool jalan %d kali, want %d — call melebihi batas tidak boleh dibuang", len(ran), n)
	}
	if peak > MaxParallelToolCalls {
		t.Errorf("peak concurrency = %d, want <= %d", peak, MaxParallelToolCalls)
	}
	if peak < 2 {
		t.Errorf("peak concurrency = %d, want >= 2 — call harus jalan benteng, bukan serial", peak)
	}

	// Gelombang berikutnya hanya mulai setelah wave sebelumnya selesai,
	// tapi semuanya tetap satu iterasi.
	if got := rec.count(); got != 2 {
		t.Fatalf("provider calls = %d, want 2 (gelombang tetap satu iterasi)", got)
	}

	_, tools := toolTail(rec.at(1))
	if len(tools) != n {
		t.Fatalf("tool messages = %d, want %d", len(tools), n)
	}
	for i, m := range tools {
		want := fmt.Sprintf("%q", fmt.Sprintf("m%d", i))
		if !strings.Contains(m.Content, want) {
			t.Errorf("tool[%d] content = %s, want marker m%d — urutan antar gelombang harus tetap", i, m.Content, i)
		}
	}
}
