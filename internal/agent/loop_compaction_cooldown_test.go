package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"agent1337/internal/llm"
	"agent1337/internal/store"
)

// exchangeScript memainkan rangkaian `rounds` pertukaran tool dengan
// argumen besar lalu jawaban final. Setiap pertukaran menambah konteks cukup
// besar sehingga loop terpaksa mengompaksi di tengah giliran lebih dari
// sekali. reset memulai ulang rangkaian untuk giliran berikutnya di runtime
// yang sama, karena jeda penjumlah disimpan per runtime.
type exchangeScript struct {
	turn   atomic.Int32
	rounds int
}

func (s *exchangeScript) serve(w http.ResponseWriter) {
	n := int(s.turn.Add(1))
	w.Header().Set("Content-Type", "text/event-stream")
	flusher := w.(http.Flusher)
	if n <= s.rounds {
		args := fmt.Sprintf("{broken:%q", strings.Repeat("x", 12_000)+fmt.Sprint(n))
		chunk, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{
				"delta": map[string]any{
					"tool_calls": []map[string]any{{
						"index": 0, "id": fmt.Sprintf("call_%d", n), "type": "function",
						"function": map[string]any{"name": "workspace_info", "arguments": args},
					}},
				},
				"finish_reason": "tool_calls",
			}},
		})
		fmt.Fprintf(w, "data: %s\n\n", chunk)
	} else {
		c, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{
				"delta":         map[string]any{"content": "Finished."},
				"finish_reason": "stop",
			}},
		})
		fmt.Fprintf(w, "data: %s\n\n", c)
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
	flusher.Flush()
}

func (s *exchangeScript) reset() { s.turn.Store(0) }

// inTurnRuntime membuat runtime dengan budget ketat sehingga kompaksi
// in-turn terjadi berulang kali dalam satu giliran.
func inTurnRuntime(t *testing.T, script *exchangeScript) (*Runtime, []llm.Message) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		script.serve(w)
	}))
	t.Cleanup(srv.Close)
	rt, _, _ := newTestRuntimeWithLLM(t, srv.URL)
	base := []llm.Message{
		{Role: llm.RoleSystem, Content: "You are a test agent."},
		{Role: llm.RoleUser, Content: "Run the task."},
	}
	tools := ToolDefinitions(rt.turnToolsFiltered(context.Background()))
	budget := estimateContextTokens(base, tools) + 2500
	rt.client = func(context.Context) (*llm.Client, error) {
		return llm.New(llm.Config{
			BaseURL: srv.URL, Model: "mock", Timeout: 5 * time.Second,
			MaxInputTokens: budget,
		}), nil
	}
	return rt, base
}

// fakeClock menjalankan jam yang hanya bergerak saat test memintanya.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func useFakeClock(t *testing.T, rt *Runtime) *fakeClock {
	t.Helper()
	c := &fakeClock{now: time.Unix(1_700_000_000, 0)}
	rt.compactionNow = c.Now
	t.Cleanup(func() { rt.compactionNow = nil })
	return c
}

// countingSummarizer menghitung panggilan penjumlah dan mengembalikan hasil
// yang ditentukan; aman dipanggil dari banyak goroutine.
type countingSummarizer struct {
	mu    sync.Mutex
	calls []struct{}
	reply func(call int) (string, error)
}

func (s *countingSummarizer) summarize(context.Context, *llm.Client, string) (string, error) {
	s.mu.Lock()
	s.calls = append(s.calls, struct{}{})
	n := len(s.calls)
	reply := s.reply
	s.mu.Unlock()
	return reply(n)
}

func (s *countingSummarizer) setReply(reply func(call int) (string, error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reply = reply
}

func (s *countingSummarizer) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.calls)
}

func (s *countingSummarizer) install(t *testing.T, rt *Runtime) {
	t.Helper()
	rt.summarize = s.summarize
	t.Cleanup(func() { rt.summarize = nil })
}

func runInTurnLoop(rt *Runtime, base []llm.Message, convID string) loopOutcome {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return rt.runAgentLoop(ctx, loopSpec{
		msgs: base, convID: convID, msgID: "m-" + convID, taskConvID: convID, emit: false,
	})
}

// TestInTurnSummaryFailureStartsCooldown: setelah penjumlah in-turn gagal,
// kompaksi in-turn berikutnya di giliran yang sama TIDAK boleh memanggil
// penjumlah lagi selama jeda satu menit — transkrip ringkas deterministik
// dipakai. Ini menutup celah yang sama dengan jalur riwayat tersimpan
// (TestContextNoticeTracksHistoryAndApprovedInputsWhenRefreshFails).
func TestInTurnSummaryFailureStartsCooldown(t *testing.T) {
	script := &exchangeScript{rounds: 6}
	rt, base := inTurnRuntime(t, script)
	useFakeClock(t, rt)
	sum := &countingSummarizer{reply: func(int) (string, error) {
		return "", errors.New("summarizer unavailable")
	}}
	sum.install(t, rt)

	out := runInTurnLoop(rt, base, "c-cooldown")
	if out.err != nil || out.partialReason != "" {
		t.Fatalf("turn did not continue: err=%v partial=%q", out.err, out.partialReason)
	}
	if got := sum.count(); got != 1 {
		t.Fatalf("in-turn summarizer was called %d times after a failure, want exactly 1 while paused", got)
	}
	if !rt.summaryPaused("c-cooldown") {
		t.Fatal("failure did not start the cooldown")
	}
	// Giliran kedua di percakapan yang sama, masih dalam jeda: tidak ada
	// permintaan baru ke provider yang sedang tumbang.
	script.reset()
	out = runInTurnLoop(rt, base, "c-cooldown")
	if out.err != nil || out.partialReason != "" {
		t.Fatalf("second turn did not continue: err=%v partial=%q", out.err, out.partialReason)
	}
	if got := sum.count(); got != 1 {
		t.Fatalf("paused conversation made %d summary calls across turns, want 1", got)
	}
}

// TestInTurnCooldownIsPerConversation: kegagalan di satu percakapan tidak
// memengaruhi percakapan lain — percakapan lain tetap boleh mencoba.
func TestInTurnCooldownIsPerConversation(t *testing.T) {
	script := &exchangeScript{rounds: 3}
	rt, base := inTurnRuntime(t, script)
	useFakeClock(t, rt)
	sum := &countingSummarizer{reply: func(int) (string, error) {
		return "", errors.New("down")
	}}
	sum.install(t, rt)

	if out := runInTurnLoop(rt, base, "c-a"); out.err != nil {
		t.Fatal(out.err)
	}
	if !rt.summaryPaused("c-a") {
		t.Fatal("conversation A was not paused after its failure")
	}
	if rt.summaryPaused("c-b") {
		t.Fatal("conversation B was paused by conversation A's failure")
	}
	if got := sum.count(); got != 1 {
		t.Fatalf("conversation A made %d summary requests, want 1", got)
	}
	if got := rt.pauseEntries(); got != 1 {
		t.Fatalf("conversation A left %d pause entries, want 1", got)
	}
	// Percakapan B tidak terdampak: penjumlahnya berhasil, jadi TIDAK ada
	// jeda dan setiap kompaksi di giliran B boleh memanggil penjumlah
	// (perilaku normal provider sehat) — paling sedikit satu panggilan
	// berhasil, bukan nol.
	before := sum.count()
	sum.setReply(func(int) (string, error) { return "Conversation B recovered.", nil })
	script.reset()
	if out := runInTurnLoop(rt, base, "c-b"); out.err != nil {
		t.Fatal(out.err)
	}
	if got := sum.count(); got <= before {
		t.Fatalf("conversation B made %d summary calls, want more than %d (not paused by A)", got, before)
	}
	if rt.summaryPaused("c-b") {
		t.Fatal("conversation B was paused despite a successful summary")
	}
	if !rt.summaryPaused("c-a") {
		t.Fatal("conversation B's success cleared conversation A's pause")
	}
}

func (r *Runtime) pauseEntries() int {
	r.compactionMu.Lock()
	defer r.compactionMu.Unlock()
	return len(r.compactionRetryAfter)
}

// TestInTurnCooldownExpiresAndRecovers: setelah jeda berakhir, satu upaya
// baru diizinkan dan berhasil, lalu tidak ada jeda yang tersisa.
func TestInTurnCooldownExpiresAndRecovers(t *testing.T) {
	script := &exchangeScript{rounds: 3}
	rt, base := inTurnRuntime(t, script)
	clock := useFakeClock(t, rt)
	sum := &countingSummarizer{reply: func(n int) (string, error) {
		if n == 1 {
			return "", errors.New("transient outage")
		}
		return "The earlier tool calls failed and were retried.", nil
	}}
	sum.install(t, rt)

	if out := runInTurnLoop(rt, base, "c-recover"); out.err != nil {
		t.Fatal(out.err)
	}
	if got := sum.count(); got != 1 || !rt.summaryPaused("c-recover") {
		t.Fatalf("first failure: calls=%d paused=%t, want 1 and paused", got, rt.summaryPaused("c-recover"))
	}
	clock.Advance(compactionPause - time.Second)
	script.reset()
	if out := runInTurnLoop(rt, base, "c-recover"); out.err != nil {
		t.Fatal(out.err)
	}
	if got := sum.count(); got != 1 {
		t.Fatalf("still-paused turn made %d calls, want 1", got)
	}
	clock.Advance(time.Second)
	if rt.summaryPaused("c-recover") {
		t.Fatal("cooldown did not expire after one minute")
	}
	script.reset()
	if out := runInTurnLoop(rt, base, "c-recover"); out.err != nil {
		t.Fatal(out.err)
	}
	// Setelah jeda habis, provider yang sehat dipanggil sekali per kompaksi
	// (tidak ada jeda lagi) — paling sedikit satu panggilan baru, dan
	// keberhasilan itu tidak menyisakan jeda.
	if got := sum.count(); got <= 1 {
		t.Fatalf("eligible attempt after expiry made %d total calls, want more than 1", got)
	}
	if rt.summaryPaused("c-recover") {
		t.Fatal("successful recovery left stale deferred state")
	}
}

// TestInTurnEmptySummaryStartsCooldown: jawaban kosong adalah kegagalan
// penyuntingan, bukan ringkasan — tidak boleh dipanggil lagi segera.
func TestInTurnEmptySummaryStartsCooldown(t *testing.T) {
	script := &exchangeScript{rounds: 6}
	rt, base := inTurnRuntime(t, script)
	useFakeClock(t, rt)
	sum := &countingSummarizer{reply: func(int) (string, error) { return "   ", nil }}
	sum.install(t, rt)

	if out := runInTurnLoop(rt, base, "c-empty"); out.err != nil {
		t.Fatal(out.err)
	}
	if got := sum.count(); got != 1 {
		t.Fatalf("empty summary led to %d calls, want 1", got)
	}
	if !rt.summaryPaused("c-empty") {
		t.Fatal("empty summary did not start the cooldown")
	}
}

// TestInTurnCanceledSummaryDoesNotStartCooldown: Stop saat penjumlah
// berjalan bukan kegagalan provider — tidak boleh memulai jeda, supaya
// pesan user berikutnya tidak tertunda oleh pembatalan.
func TestInTurnCanceledSummaryDoesNotStartCooldown(t *testing.T) {
	script := &exchangeScript{rounds: 3}
	rt, base := inTurnRuntime(t, script)
	entered := make(chan struct{})
	rt.summarize = func(ctx context.Context, _ *llm.Client, _ string) (string, error) {
		close(entered)
		<-ctx.Done()
		return "", ctx.Err()
	}
	t.Cleanup(func() { rt.summarize = nil })

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan loopOutcome, 1)
	go func() {
		done <- rt.runAgentLoop(ctx, loopSpec{
			msgs: base, convID: "c-stop", msgID: "m-stop", taskConvID: "c-stop", emit: false,
		})
	}()
	<-entered
	cancel()
	out := <-done
	if !out.interrupted {
		t.Fatalf("canceled turn was not reported as interrupted: %+v", out)
	}
	if rt.summaryPaused("c-stop") {
		t.Fatal("user cancellation started the summary cooldown")
	}
}

// TestInTurnCooldownConcurrentCallsAreSafe: banyak goroutine (worker) yang
// membaca dan menulis jeda bersamaan tidak balapan. Dijalankan di bawah
// race detector.
func TestInTurnCooldownConcurrentCallsAreSafe(t *testing.T) {
	rt, _, _ := newTestRuntimeWithLLM(t, "http://127.0.0.1:1")
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			conv := fmt.Sprintf("c-%d", i%4)
			for j := 0; j < 50; j++ {
				rt.pauseSummaries(conv)
				_ = rt.summaryPaused(conv)
				_ = rt.summaryPaused("other")
			}
		}(i)
	}
	wg.Wait()
}

// TestCooldownMapIsBounded: entri kedaluwarsa dibersihkan saat penulisan
// berikutnya, jadi peta tidak tumbuh mengikuti jumlah percakapan yang
// pernah dibuka.
func TestCooldownMapIsBounded(t *testing.T) {
	rt, _, _ := newTestRuntimeWithLLM(t, "http://127.0.0.1:1")
	clock := useFakeClock(t, rt)
	for i := 0; i < 20; i++ {
		rt.pauseSummaries(fmt.Sprintf("c-old-%d", i))
	}
	clock.Advance(compactionPause + time.Second)
	rt.pauseSummaries("c-new")
	if got := rt.pauseEntries(); got != 1 {
		t.Fatalf("pause map holds %d entries after expiry, want 1", got)
	}
}

// TestCooldownClearedWithPrivateSession: menutup sesi Private membuang
// jeda milik percakapan itu; percakapan lain tidak terpengaruh. Jalur
// purge nyata (App.purgeEphemeralConversation) memanggil metode yang sama.
func TestCooldownClearedWithPrivateSession(t *testing.T) {
	rt, db, _ := newTestRuntimeWithLLM(t, "http://127.0.0.1:1")
	ctx := context.Background()
	private, err := db.CreatePrivateConversation(ctx, "Private", "")
	if err != nil {
		t.Fatal(err)
	}
	other, err := db.CreateConversation(ctx, "Other", "")
	if err != nil {
		t.Fatal(err)
	}
	rt.pauseSummaries(private.ID)
	rt.pauseSummaries(other.ID)
	if !rt.summaryPaused(private.ID) || !rt.summaryPaused(other.ID) {
		t.Fatal("pauses were not recorded")
	}
	rt.DropConversationContext(private.ID)
	if rt.summaryPaused(private.ID) {
		t.Fatal("private session cooldown survived the session close")
	}
	if !rt.summaryPaused(other.ID) {
		t.Fatal("closing the private session cleared another conversation's cooldown")
	}
}

// TestSavedSummarySurvivesInTurnFailure: kegagalan penjumlah in-turn tidak
// menyentuh ringkasan tersimpan, batas cakupan, atau versi formatnya.
func TestSavedSummarySurvivesInTurnFailure(t *testing.T) {
	script := &exchangeScript{rounds: 3}
	rt, base := inTurnRuntime(t, script)
	ctx := context.Background()
	conv, err := rt.db.CreateConversation(ctx, "Keep", "")
	if err != nil {
		t.Fatal(err)
	}
	saved := store.CompactionRow{
		ConversationID: conv.ID, Summary: "A decision that must survive.", CoveredUntil: "m_00000001",
		MessageCount: 3, UpdatedAt: 7, FormatVersion: store.CurrentCompactionFormat,
	}
	if err := rt.db.SaveCompaction(ctx, saved); err != nil {
		t.Fatal(err)
	}
	sum := &countingSummarizer{reply: func(int) (string, error) { return "", errors.New("down") }}
	sum.install(t, rt)

	if out := runInTurnLoop(rt, base, conv.ID); out.err != nil {
		t.Fatal(out.err)
	}
	got, ok, err := rt.db.GetCompaction(ctx, conv.ID)
	if err != nil || !ok || got != saved {
		t.Fatalf("in-turn failure changed the saved summary: %+v (found %t, err %v)", got, ok, err)
	}
}
