package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"agent1337/internal/registry"
)

// TestTodoRoundTrip: daftar kerja bertahan di store dan terbaca lagi
// lewat instance baru (persist per percakapan, bukan memori runtime).
func TestTodoRoundTrip(t *testing.T) {
	rt, db, _ := newTestRuntimeWithLLM(t, "http://127.0.0.1:1")
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "todo", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}

	items := []registry.TodoItem{
		{Content: "scan", Status: registry.TodoCompleted, Priority: registry.TodoHigh},
		{Content: "probe", Status: registry.TodoInProgress, Priority: registry.TodoMedium},
	}
	if err := rt.TodoSave(conv.ID, items); err != nil {
		t.Fatalf("TodoSave: %v", err)
	}
	got, err := rt.TodoList(conv.ID)
	if err != nil {
		t.Fatalf("TodoList: %v", err)
	}
	if len(got) != 2 || got[1].Content != "probe" || got[1].Status != registry.TodoInProgress {
		t.Fatalf("list = %+v", got)
	}

	// Percakapan lain tidak melihat daftar ini.
	other, err := db.CreateConversation(ctx, "other", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	if list, _ := rt.TodoList(other.ID); len(list) != 0 {
		t.Fatalf("todo bocor antar percakapan: %+v", list)
	}

	// Daftar kosong menghapus key, bukan menyimpan "[]".
	if err := rt.TodoSave(conv.ID, nil); err != nil {
		t.Fatalf("TodoSave kosong: %v", err)
	}
	if list, _ := rt.TodoList(conv.ID); len(list) != 0 {
		t.Fatalf("list setelah dihapus = %+v", list)
	}
	if _, ok, _ := db.GetSetting(ctx, settingTodoPrefix+conv.ID); ok {
		t.Fatal("key todo masih ada setelah daftar dikosongkan")
	}
}

// TestTodoContextBlock: rencana ikut konteks tiap giliran, dan kosong
// bila belum ada.
func TestTodoContextBlock(t *testing.T) {
	rt, db, _ := newTestRuntimeWithLLM(t, "http://127.0.0.1:1")
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "todo-ctx", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	if block := todoContextBlock(context.Background(), db, conv.ID); block != "" {
		t.Fatalf("blok harus kosong, dapat %q", block)
	}
	if err := rt.TodoSave(conv.ID, []registry.TodoItem{
		{Content: "enumerate hosts", Status: registry.TodoInProgress, Priority: registry.TodoHigh},
	}); err != nil {
		t.Fatalf("TodoSave: %v", err)
	}
	block := todoContextBlock(context.Background(), db, conv.ID)
	if !strings.Contains(block, "TASK LIST") || !strings.Contains(block, "enumerate hosts") {
		t.Fatalf("blok = %q", block)
	}
}

// TestAskUserBlocksUntilAnswered: AskUser memancarkan chat:ask, menunggu
// jawaban, lalu mengembalikannya; kartu ditutup lewat chat:ask_closed.
func TestAskUserBlocksUntilAnswered(t *testing.T) {
	rt, db, emit := newTestRuntimeWithLLM(t, "http://127.0.0.1:1")
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "ask", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}

	// Pemanggil tanpa identitas agen = orchestrator (jalur dev/test).
	type result struct {
		res registry.AskResult
		err error
	}
	done := make(chan result, 1)
	go func() {
		res, err := rt.AskUser(ctx, registry.AskRequest{
			ConvID:   conv.ID,
			Question: "Which scope?",
			Header:   "Scope",
			Options: []registry.AskOption{
				{Label: "Internal", Description: "all hosts"},
				{Label: "DMZ", Description: "exposed only"},
			},
		})
		done <- result{res, err}
	}()

	// Tunggu event chat:ask muncul, lalu jawab.
	deadline := time.Now().Add(2 * time.Second)
	var id string
	for time.Now().Before(deadline) {
		emit.mu.Lock()
		evs := emit.events["chat:ask"]
		if len(evs) > 0 {
			p, _ := evs[0].(AskUserPayload)
			id = p.ID
			if p.Header != "Scope" || len(p.Options) != 2 || p.ConvID != conv.ID {
				emit.mu.Unlock()
				t.Fatalf("payload = %+v", p)
			}
		}
		emit.mu.Unlock()
		if id != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if id == "" {
		t.Fatal("event chat:ask tidak muncul")
	}
	if pending := rt.PendingAsks(); len(pending) != 1 || pending[0].ID != id || pending[0].ConvID != conv.ID {
		t.Fatalf("missing open question: %+v", pending)
	}
	if err := rt.AskRespond(id, []string{"DMZ"}, false); err != nil {
		t.Fatalf("AskRespond: %v", err)
	}

	select {
	case r := <-done:
		if r.err != nil {
			t.Fatalf("AskUser: %v", r.err)
		}
		if len(r.res.Answers) != 1 || r.res.Answers[0] != "DMZ" {
			t.Fatalf("answers = %v", r.res.Answers)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("AskUser tidak kembali setelah dijawab")
	}
	if len(rt.PendingAsks()) != 0 {
		t.Fatal("snapshot contains answered question")
	}
	if emit.count("chat:ask_closed") != 1 {
		t.Fatalf("chat:ask_closed = %d", emit.count("chat:ask_closed"))
	}

	// Jawaban kedua ditolak (pertanyaan sudah hilang dari peta).
	if err := rt.AskRespond(id, []string{"Internal"}, false); err == nil {
		t.Fatal("jawaban kedua seharusnya ditolak")
	}
}

// TestAskUserTimesOut: tanpa jawaban, pertanyaan ditutup dan hasilnya
// TimedOut — bukan menggantung selamanya.
func TestAskUserTimesOut(t *testing.T) {
	old := askUserTimeout
	askUserTimeout = 30 * time.Millisecond
	t.Cleanup(func() { askUserTimeout = old })

	rt, db, emit := newTestRuntimeWithLLM(t, "http://127.0.0.1:1")
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "ask-timeout", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	res, err := rt.AskUser(ctx, registry.AskRequest{
		ConvID:   conv.ID,
		Question: "Q?",
		Header:   "Hdr",
		Options:  []registry.AskOption{{Label: "A"}, {Label: "B"}},
	})
	if err != nil {
		t.Fatalf("AskUser: %v", err)
	}
	if !res.TimedOut {
		t.Fatalf("res = %+v, ingin TimedOut", res)
	}
	if emit.count("chat:ask_closed") != 1 {
		t.Fatalf("chat:ask_closed = %d", emit.count("chat:ask_closed"))
	}
}

// TestAskUserRejectedForWorker: sub-agent tidak boleh memblokir slot
// worker menunggu manusia.
func TestAskUserRejectedForWorker(t *testing.T) {
	rt, db, _ := newTestRuntimeWithLLM(t, "http://127.0.0.1:1")
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "ask-worker", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}

	workerCtx := withAgentCaller(ctx, agentCaller{AgentID: "ag_worker", ConvID: conv.ID})
	_, err = rt.AskUser(workerCtx, registry.AskRequest{
		ConvID:   conv.ID,
		Question: "Q?",
		Header:   "Hdr",
		Options:  []registry.AskOption{{Label: "A"}, {Label: "B"}},
	})
	if err == nil || !strings.Contains(err.Error(), "sub-agent") {
		t.Fatalf("err = %v, ingin penolakan sub-agent", err)
	}
}
