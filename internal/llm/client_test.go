package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

// Stream yang putus di tengah harus mengembalikan ISI PARSIAL bersama
// error-nya. Kalau parsial dibuang, teks yang sudah sampai ke user hilang dari
// riwayat dan giliran berikutnya tidak punya konteks apa pun untuk dilanjutkan.
func TestStreamChatReturnsPartialOnTruncatedStream(t *testing.T) {
	srv, _ := sseServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		fmt.Fprintf(w, "data: %s\n\n", chunk("Dua host hidup: 10.0.0.1 dan "))
		f.Flush()
		// Putus tanpa [DONE].
		if hj, ok := w.(http.Hijacker); ok {
			conn, _, err := hj.Hijack()
			if err == nil {
				conn.Close()
			}
		}
	})
	c := New(Config{BaseURL: srv.URL, Model: "test", Timeout: 5 * time.Second})

	res, err := c.StreamChat(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}}, func(StreamEvent) error { return nil })
	if err == nil {
		t.Fatal("stream terpotong harus menghasilkan error")
	}
	if res == nil {
		t.Fatal("hasil parsial dibuang padahal teks sudah terkirim")
	}
	if !strings.Contains(res.Content, "10.0.0.1") {
		t.Errorf("isi parsial hilang: %q", res.Content)
	}
}

// Retry mengirim ulang stream dari awal, jadi isi parsial dari percobaan
// sebelumnya TIDAK boleh ikut dijumlahkan — kalau tidak, teks yang sama muncul
// beberapa kali di laporan.
func TestStreamChatDoesNotDuplicateAcrossRetries(t *testing.T) {
	srv, calls := sseServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		fmt.Fprintf(w, "data: %s\n\n", chunk("temuan: 3 port terbuka"))
		f.Flush()
		if hj, ok := w.(http.Hijacker); ok {
			conn, _, err := hj.Hijack()
			if err == nil {
				conn.Close()
			}
		}
	})
	c := New(Config{BaseURL: srv.URL, Model: "test", Timeout: 5 * time.Second})

	res, err := c.StreamChat(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}}, func(StreamEvent) error { return nil })
	if err == nil {
		t.Fatal("stream terpotong harus menghasilkan error")
	}
	if *calls < 2 {
		t.Fatalf("percobaan hanya %d kali, test ini butuh retry", *calls)
	}
	if res == nil {
		t.Fatal("hasil parsial dibuang")
	}
	if n := strings.Count(res.Content, "3 port terbuka"); n != 1 {
		t.Errorf("isi terduplikasi %d kali lintas retry: %q", n, res.Content)
	}
}

// onEvent harus tetap dipanggil untuk delta yang diterima — pemanggil
// menampilkannya ke user secara langsung.
func TestStreamChatEmitsDeltasBeforeTruncation(t *testing.T) {
	srv, _ := sseServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		fmt.Fprintf(w, "data: %s\n\n", chunk("langkah pertama"))
		f.Flush()
		if hj, ok := w.(http.Hijacker); ok {
			conn, _, err := hj.Hijack()
			if err == nil {
				conn.Close()
			}
		}
	})
	c := New(Config{BaseURL: srv.URL, Model: "test", Timeout: 5 * time.Second})

	var seen strings.Builder
	calls := 0
	_, _ = c.StreamChat(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}},
		func(e StreamEvent) error {
			if e.Type == "delta" {
				calls++
				seen.WriteString(e.Content)
			}
			return nil
		})
	if calls == 0 {
		t.Error("tidak ada delta yang diteruskan ke pemanggil")
	}
	if !strings.Contains(seen.String(), "langkah pertama") {
		t.Errorf("delta tidak sampai ke pemanggil: %q", seen.String())
	}
}

func reasoningChunk(field, content string) string {
	b, _ := json.Marshal(map[string]any{
		"choices": []map[string]any{{"delta": map[string]any{field: content}}},
	})
	return string(b)
}

// Reasoning model (GLM z.ai, DeepSeek, OpenRouter): fragmen thinking harus
// terkumpul di StreamResult.Reasoning DAN diteruskan sebagai event
// "reasoning" — bukan tercampur ke content jawaban.
func TestStreamChatCapturesReasoningBothStyles(t *testing.T) {
	// Gaya reasoning_content (DeepSeek / GLM z.ai).
	srv, _ := sseServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeSSE(w,
			reasoningChunk("reasoning_content", "pikir "),
			reasoningChunk("reasoning_content", "keras"),
			chunk("jawaban"),
		)
	})
	c := New(Config{BaseURL: srv.URL, Model: "test", APIKey: "k", Timeout: 5 * time.Second})
	var thoughts strings.Builder
	res, err := c.StreamChat(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}},
		func(e StreamEvent) error {
			if e.Type == "reasoning" {
				thoughts.WriteString(e.Content)
			}
			return nil
		})
	if err != nil {
		t.Fatalf("StreamChat: %v", err)
	}
	if res.Reasoning != "pikir keras" {
		t.Errorf("reasoning terakumulasi = %q, mau %q", res.Reasoning, "pikir keras")
	}
	if thoughts.String() != "pikir keras" {
		t.Errorf("event reasoning = %q, mau %q", thoughts.String(), "pikir keras")
	}
	if res.Content != "jawaban" {
		t.Errorf("content tercemar reasoning: %q", res.Content)
	}

	// Gaya reasoning (OpenRouter).
	srv2, _ := sseServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeSSE(w, reasoningChunk("reasoning", "pikir B"), chunk("jawaban B"))
	})
	c2 := New(Config{BaseURL: srv2.URL, Model: "test", APIKey: "k", Timeout: 5 * time.Second})
	res2, err := c2.StreamChat(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}},
		func(e StreamEvent) error { return nil })
	if err != nil {
		t.Fatalf("StreamChat (reasoning style): %v", err)
	}
	if res2.Reasoning != "pikir B" {
		t.Errorf("reasoning (openrouter style) = %q", res2.Reasoning)
	}
}

func TestModelInputBudgetHonorsAdvertisedLimits(t *testing.T) {
	for _, test := range []struct {
		name   string
		config Config
		budget int
	}{
		{"unknown", Config{}, 126976},
		{"window includes output", Config{ContextWindowTokens: 8192}, 4096},
		{"input cap excludes output", Config{MaxInputTokens: 4096}, 4096},
		{"smaller input-only cap", Config{ContextWindowTokens: 8192, MaxInputTokens: 3000}, 3000},
		{"smaller total window", Config{ContextWindowTokens: 8192, MaxInputTokens: 8000}, 4096},
		{"published window cannot raise app ceiling", Config{ContextWindowTokens: 1000000}, 126976},
		{"very small window remains bounded", Config{ContextWindowTokens: 1}, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := New(test.config).InputBudget(); got != test.budget {
				t.Fatalf("input budget = %d, want %d", got, test.budget)
			}
		})
	}
}

// TestReasoningEffortSentOnlyWhenSet: field reasoning_effort hanya ikut
// request bila diisi (Auto = kosong) — endpoint ketat menolak param tak
// dikenal, jadi ketidakhadirannya harus terjamin.
func TestReasoningEffortSentOnlyWhenSet(t *testing.T) {
	var lastBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		lastBody = string(b)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{}}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	run := func(effort string) {
		c := New(Config{BaseURL: srv.URL, APIKey: "k", Model: "m", ReasoningEffort: effort})
		_, err := c.StreamChat(context.Background(), Request{Messages: []Message{{Role: "user", Content: "hi"}}},
			func(StreamEvent) error { return nil })
		if err != nil {
			t.Fatalf("stream (effort=%q): %v", effort, err)
		}
	}
	run("high")
	if !strings.Contains(lastBody, `"reasoning_effort":"high"`) {
		t.Errorf("effort high tidak terkirim: %s", lastBody)
	}
	run("")
	if strings.Contains(lastBody, "reasoning_effort") {
		t.Errorf("auto (kosong) tidak boleh mengirim field: %s", lastBody)
	}
	// Per-request menimpa config.
	c := New(Config{BaseURL: srv.URL, APIKey: "k", Model: "m", ReasoningEffort: "low"})
	_, err := c.StreamChat(context.Background(), Request{ReasoningEffort: "medium",
		Messages: []Message{{Role: "user", Content: "hi"}}},
		func(StreamEvent) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(lastBody, `"reasoning_effort":"medium"`) {
		t.Errorf("per-request effort tidak menimpa config: %s", lastBody)
	}
}
