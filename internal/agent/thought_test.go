package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// reasoningMockLLM memutar satu respons tanpa tool call: semua fragmen
// reasoning dulu, lalu semua fragmen konten, lalu finish. Fragmen dipisah
// supaya test bisa memeriksa berapa event yang benar-benar melintasi
// bridge.
func reasoningMockLLM(t *testing.T, reasoning, content []string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		for _, frag := range reasoning {
			chunk, _ := json.Marshal(map[string]any{
				"choices": []map[string]any{{"delta": map[string]any{"reasoning_content": frag}}},
			})
			fmt.Fprintf(w, "data: %s\n\n", chunk)
			f.Flush()
		}
		for _, frag := range content {
			chunk, _ := json.Marshal(map[string]any{
				"choices": []map[string]any{{"delta": map[string]any{"content": frag}}},
			})
			fmt.Fprintf(w, "data: %s\n\n", chunk)
			f.Flush()
		}
		final, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{
				"delta":         map[string]any{},
				"finish_reason": "stop",
			}},
		})
		fmt.Fprintf(w, "data: %s\n\n", final)
		fmt.Fprint(w, "data: [DONE]\n\n")
		f.Flush()
	}))
	t.Cleanup(srv.Close)
	return srv
}

func sendAndWait(t *testing.T, rt *Runtime, convID string) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- rt.Send(context.Background(), convID, "think about this", nil) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Send: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Send timeout")
	}
}

// TestThoughtEventsCoalesced: provider mengalirkan reasoning per fragmen,
// tapi UI hanya boleh menerima beberapa event — bukan satu per fragmen.
// Ini yang membuat chat pane tidak membeku saat model berpikir panjang.
func TestThoughtEventsCoalesced(t *testing.T) {
	const n = 200
	fragments := make([]string, n)
	for i := range fragments {
		fragments[i] = "t"
	}

	rt, db, emit := newTestRuntimeWithLLM(t, reasoningMockLLM(t, fragments, []string{"final answer"}).URL)
	conv, err := db.CreateConversation(context.Background(), "", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}

	sendAndWait(t, rt, conv.ID)

	thoughts := emit.count("chat:thought")
	if thoughts == 0 {
		t.Fatal("tidak ada event chat:thought")
	}
	if thoughts >= n/4 {
		t.Fatalf("chat:thought = %d event untuk %d fragmen — coalescing tidak jalan", thoughts, n)
	}

	// Isi tidak boleh hilang atau berubah urutan saat digabung.
	var got strings.Builder
	emit.mu.Lock()
	for _, raw := range emit.events["chat:thought"] {
		p, ok := raw.(thoughtPayload)
		if !ok {
			emit.mu.Unlock()
			t.Fatalf("payload chat:thought bertipe %T", raw)
		}
		got.WriteString(p.Delta)
	}
	emit.mu.Unlock()
	if want := strings.Repeat("t", n); got.String() != want {
		t.Fatalf("thought gabungan = %q, want %q", got.String(), want)
	}
}

// TestThoughtEventsSuppressedBySetting: ui.show_thinking=false menghentikan
// aliran event, tapi reasoning tetap dipersist untuk riwayat.
func TestThoughtEventsSuppressedBySetting(t *testing.T) {
	rt, db, emit := newTestRuntimeWithLLM(t, reasoningMockLLM(t, []string{"pikir ", "keras"}, []string{"jawaban"}).URL)
	conv, err := db.CreateConversation(context.Background(), "", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	if err := db.SetSetting(context.Background(), SettingShowThinking, `"false"`); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}

	sendAndWait(t, rt, conv.ID)

	if got := emit.count("chat:thought"); got != 0 {
		t.Fatalf("chat:thought = %d event saat setting mati", got)
	}

	msgs, err := db.ListMessages(context.Background(), conv.ID)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("messages = %d, want 2", len(msgs))
	}
	if msgs[1].Reasoning != "pikir keras" {
		t.Fatalf("reasoning tersimpan = %q, want %q", msgs[1].Reasoning, "pikir keras")
	}
}

// TestDeltaEventsCoalesced: fragmen jawaban juga digabung. Satu event
// bridge per token adalah biaya IPC + render yang sama besarnya dengan
// reasoning, jadi keduanya memakai coalescer yang sama.
func TestDeltaEventsCoalesced(t *testing.T) {
	const n = 200
	fragments := make([]string, n)
	for i := range fragments {
		fragments[i] = "x"
	}

	rt, db, emit := newTestRuntimeWithLLM(t, reasoningMockLLM(t, nil, fragments).URL)
	conv, err := db.CreateConversation(context.Background(), "", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}

	sendAndWait(t, rt, conv.ID)

	events := emit.count("chat:delta")
	if events == 0 {
		t.Fatal("tidak ada event chat:delta")
	}
	if events >= n/4 {
		t.Fatalf("chat:delta = %d event untuk %d fragmen — coalescing tidak jalan", events, n)
	}
	if got, want := emit.deltaText(), strings.Repeat("x", n); got != want {
		t.Fatalf("delta gabungan = %q, want %q", got, want)
	}
}

// TestShowThinkingEnabledDefault: key tidak ada / nilai tak dikenal = ON
// (fail-open), "false"/"off"/"0" = OFF.
func TestShowThinkingEnabledDefault(t *testing.T) {
	_, db, _ := newTestRuntimeWithLLM(t, "http://127.0.0.1:1")
	ctx := context.Background()

	if !showThinkingEnabled(ctx, db) {
		t.Fatal("default harus ON saat key belum ada")
	}
	for _, raw := range []string{`"false"`, `"0"`, `"off"`, `"no"`, "false"} {
		if err := db.SetSetting(ctx, SettingShowThinking, raw); err != nil {
			t.Fatalf("SetSetting(%q): %v", raw, err)
		}
		if showThinkingEnabled(ctx, db) {
			t.Fatalf("%s harus OFF", raw)
		}
	}
	for _, raw := range []string{`"true"`, `"on"`, `"1"`, "true"} {
		if err := db.SetSetting(ctx, SettingShowThinking, raw); err != nil {
			t.Fatalf("SetSetting(%q): %v", raw, err)
		}
		if !showThinkingEnabled(ctx, db) {
			t.Fatalf("%s harus ON", raw)
		}
	}
}
