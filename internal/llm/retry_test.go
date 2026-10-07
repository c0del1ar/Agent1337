package llm

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// onRetry wajib terpanggil sebelum percobaan ulang setelah stream
// mengalirkan konten — agent loop memakainya untuk memicu chat:reset
// supaya UI tidak menggandakan teks antar attempt.
func TestStreamChatWithRetryNotifiesOnRetry(t *testing.T) {
	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		if attempts == 1 {
			fmt.Fprintf(w, "data: %s\n\n", chunk("potongan yang putus"))
			f.Flush()
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					conn.Close()
				}
			}
			return
		}
		writeSSE(w, chunk("jawaban utuh dari attempt kedua"))
	}))
	t.Cleanup(srv.Close)
	c := New(Config{BaseURL: srv.URL, Model: "test", Timeout: 5 * time.Second})

	retries := 0
	res, err := c.StreamChatWithRetry(
		context.Background(),
		Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}},
		func(StreamEvent) error { return nil },
		func(attempt int, rerr error) {
			retries++
			if attempt < 1 || rerr == nil {
				t.Errorf("onRetry(%d, %v) — ingin attempt>=1 dengan error", attempt, rerr)
			}
		},
	)
	if err != nil {
		t.Fatalf("attempt kedua harus sukses: %v", err)
	}
	if retries != 1 {
		t.Fatalf("onRetry dipanggil %d kali, ingin 1", retries)
	}
	if attempts != 2 {
		t.Fatalf("HTTP attempts = %d, ingin 2", attempts)
	}
	if res.Content != "jawaban utuh dari attempt kedua" {
		t.Fatalf("content = %q, ingin hasil attempt kedua", res.Content)
	}
}
