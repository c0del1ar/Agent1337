package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"agent1337/internal/llm"
)

// recorder LLM最低 minimal: mencatat pesan user terakhir tiap request
// dan membalas konten pendek tanpa tool call. FIFO antrean dibuktikan
// dari urutan pesan yang sampai ke model, bukan dari urutan struct
// internal yang bisa berubah sendiri.
type recorder struct {
	mu   sync.Mutex
	seen []string
}

func (r *recorder) last() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.seen...)
}

func mockQueueLLM(t *testing.T) (*httptest.Server, *recorder) {
	rec := &recorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, rq *http.Request) {
		var req llm.Request
		_ = json.NewDecoder(rq.Body).Decode(&req)
		for i := len(req.Messages) - 1; i >= 0; i-- {
			if req.Messages[i].Role == llm.RoleUser {
				rec.mu.Lock()
				rec.seen = append(rec.seen, req.Messages[i].Content)
				rec.mu.Unlock()
				break
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		c, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{"delta": map[string]any{"content": "ok"}}},
		})
		fmt.Fprintf(w, "data: %s\n\n", c)
		fmt.Fprint(w, "data: [DONE]\n\n")
		w.(http.Flusher).Flush()
	}))
	t.Cleanup(srv.Close)
	return srv, rec
}

// TestSendQueuesWhileTurnBusy: pesan saat giliran lain berjalan tidak
// boleh hilang — dulu ini ErrTurnInProgress yang membuangnya.
func TestSendQueuesWhileTurnBusy(t *testing.T) {
	rt, db, _ := newTestRuntimeWithLLM(t, mockCapLLM(t, 0).URL)
	conv, _ := db.CreateConversation(context.Background(), "", "")

	rt.conversationLimit = 0
	err := rt.Send(context.Background(), conv.ID, "queued while busy", nil)
	if err != nil {
		t.Fatalf("Send saat giliran berjalan harus mengantre, bukan error: %v", err)
	}
	q := rt.Queue()
	if len(q) != 1 || q[0].Text != "queued while busy" || q[0].Position != 1 {
		t.Fatalf("antrean = %+v", q)
	}
}

// TestQueuedMessagePersistedImmediately: pesan antrean harus langsung
// ada di riwayat. Kalau tidak, reload pesan saat chat:done menghapus
// dari layar tepat bubble yang baru diketik user.
func TestQueuedMessagePersistedImmediately(t *testing.T) {
	rt, db, _ := newTestRuntimeWithLLM(t, mockCapLLM(t, 0).URL)
	ctx := context.Background()
	conv, _ := db.CreateConversation(ctx, "", "")

	rt.conversationLimit = 0
	if err := rt.Send(ctx, conv.ID, "typed but not yet run", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}

	msgs, err := db.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if len(msgs) != 1 || msgs[0].Role != "user" || msgs[0].Content != "typed but not yet run" {
		t.Fatalf("pesan antrean belum tersimpan: %+v", msgs)
	}
}

// TestQueueDrainsInOrder: antrean dijalankan berurutan dan setiap item
// hanya satu kali.
func TestQueueDrainsInOrder(t *testing.T) {
	srv, rec := mockQueueLLM(t)
	rt, db, emit := newTestRuntimeWithLLM(t, srv.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conv, _ := db.CreateConversation(ctx, "", "")

	rt.conversationLimit = 0
	for _, text := range []string{"first", "second", "third"} {
		if err := rt.Send(ctx, conv.ID, text, nil); err != nil {
			t.Fatalf("Send %q: %v", text, err)
		}
	}

	if got := len(rt.Queue()); got != 3 {
		t.Fatalf("antrean = %d, want 3", got)
	}
	rt.queueMu.Lock()
	rt.conversationLimit = 2
	rt.queueMu.Unlock()
	t.Cleanup(rt.Shutdown)
	rt.dispatchQueued()
	waitForDone(t, emit, 3, "queue did not drain")

	if got := len(rt.Queue()); got != 0 {
		t.Fatalf("antrean tidak kosong setelah drain: %d", got)
	}
	seen := rec.last()
	want := []string{"first", "second", "third"}
	if len(seen) != len(want) {
		t.Fatalf("giliran dijalankan %d kali, want %d: %v", len(seen), len(want), seen)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("urutan antrean salah: %v, want %v", seen, want)
		}
	}

	// Tiap giliran harus menambah satu jawaban assistant.
	msgs, _ := db.ListMessages(ctx, conv.ID)
	assistants := 0
	for _, m := range msgs {
		if m.Role == "assistant" {
			assistants++
		}
	}
	if assistants != 3 {
		t.Fatalf("assistant messages = %d, want 3 (%d pesan total)", assistants, len(msgs))
	}
}

// TestQueueRemoveDeletesMessage: membatalkan antrean juga menghapus
// pesannya dari riwayat — kalau tidak, percakapan menyimpan pesan yang
// sudah dibatalkan user dan tidak akan pernah dibalas.
func TestQueueRemoveDeletesMessage(t *testing.T) {
	rt, db, _ := newTestRuntimeWithLLM(t, mockCapLLM(t, 0).URL)
	ctx := context.Background()
	conv, _ := db.CreateConversation(ctx, "", "")

	rt.conversationLimit = 0
	if err := rt.Send(ctx, conv.ID, "cancel me", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}

	id := rt.Queue()[0].ID
	if !rt.QueueRemove(ctx, id) {
		t.Fatal("QueueRemove = false, want true")
	}
	if got := len(rt.Queue()); got != 0 {
		t.Fatalf("antrean = %d, want 0", got)
	}
	msgs, _ := db.ListMessages(ctx, conv.ID)
	for _, m := range msgs {
		if m.Content == "cancel me" {
			t.Fatalf("pesan yang dibatalkan masih ada di riwayat: %+v", msgs)
		}
	}
	if rt.QueueRemove(ctx, id) {
		t.Fatal("QueueRemove untuk id yang sudah dibatalkan harus false")
	}
}

// TestQueueDropConversation: menghapus percakapan membuang antreannya,
// supaya giliran tertunda tidak menyala untuk percakapan yang sudah
// tidak ada.
func TestQueueDropConversation(t *testing.T) {
	rt, db, _ := newTestRuntimeWithLLM(t, mockCapLLM(t, 0).URL)
	ctx := context.Background()
	keep, _ := db.CreateConversation(ctx, "keep", "")
	drop, _ := db.CreateConversation(ctx, "drop", "")

	rt.conversationLimit = 0
	_ = rt.Send(ctx, keep.ID, "keep me", nil)
	_ = rt.Send(ctx, drop.ID, "drop me", nil)
	_ = rt.Send(ctx, drop.ID, "drop me too", nil)

	if n := rt.QueueDropConversation(ctx, drop.ID); n != 2 {
		t.Fatalf("dropped = %d, want 2", n)
	}
	q := rt.Queue()
	if len(q) != 1 || q[0].ConvID != keep.ID || q[0].Position != 1 {
		t.Fatalf("antrean setelah drop = %+v", q)
	}
	msgs, _ := db.ListMessages(ctx, drop.ID)
	if len(msgs) != 0 {
		t.Fatalf("percakapan yang di-drop masih punya pesan: %+v", msgs)
	}
}

// TestQueueEventsEmitted: UI rebuild chip-nya dari chat:queue, jadi
// event masuk dan keluar antrean harus dikirim.
func TestQueueEventsEmitted(t *testing.T) {
	rt, db, emit := newTestRuntimeWithLLM(t, mockCapLLM(t, 0).URL)
	ctx := context.Background()
	conv, _ := db.CreateConversation(ctx, "", "")

	rt.conversationLimit = 0
	if err := rt.Send(ctx, conv.ID, "watch me", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}
	rt.QueueRemove(ctx, rt.Queue()[0].ID)

	emit.mu.Lock()
	defer emit.mu.Unlock()
	events := emit.events["chat:queue"]
	if len(events) != 2 {
		t.Fatalf("chat:queue events = %d, want 2", len(events))
	}
	add, ok := events[0].(QueueInfo)
	if !ok || add.Position != 1 || add.Text != "watch me" {
		t.Fatalf("event masuk = %+v", events[0])
	}
	rm, ok := events[1].(QueueInfo)
	if !ok || rm.Position != 0 || rm.ID != add.ID {
		t.Fatalf("event keluar = %+v", events[1])
	}
}

// TestQueuedTurnUsesOwnContext: giliran antrean tidak boleh memakai ctx
// pemanggil yang sudah selesai — kalau begitu dia mati seketika.
func TestQueuedTurnUsesOwnContext(t *testing.T) {
	srv, rec := mockQueueLLM(t)
	rt, db, emit := newTestRuntimeWithLLM(t, srv.URL)
	conv, _ := db.CreateConversation(context.Background(), "", "")

	// Konteks pemanggil yang dibatalkan segera setelah Send kembali.
	ctx, cancel := context.WithCancel(context.Background())

	rt.conversationLimit = 0
	if err := rt.Send(ctx, conv.ID, "survives the caller", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}
	cancel()

	rt.queueMu.Lock()
	rt.conversationLimit = 2
	rt.queueMu.Unlock()
	t.Cleanup(rt.Shutdown)
	rt.dispatchQueued()
	waitForDone(t, emit, 1, "queued request did not finish")
	if seen := rec.last(); len(seen) != 1 {
		t.Fatalf("giliran antrean tidak jalan setelah ctx pemanggil dibatalkan: %v", seen)
	}
}
