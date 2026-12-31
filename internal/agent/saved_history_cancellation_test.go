package agent

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"agent1337/internal/llm"
	"agent1337/internal/store"
)

// TestSavedHistoryStopDoesNotStartCooldown_F3: reproduksi F-03. Stop saat
// ringkasan riwayat tersimpan sedang berjalan. Pada HEAD yang ditinjau:
// refresh="failed", lalu giliran berikutnya refresh="deferred".
func TestSavedHistoryStopDoesNotStartCooldown_F3(t *testing.T) {
	// The provider answers the chat immediately; the summarizer blocks until
	// the turn is canceled, as a Stop mid-summary would.
	chatReplies := atomic.Int32{}
	chat := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		chatReplies.Add(1)
		writeTextReplyFixture(w, "Reply.", "stop")
	}))
	t.Cleanup(chat.Close)
	rt, db, emit := newTestRuntimeWithLLM(t, chat.URL)
	useFakeClock(t, rt)

	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "Workshop notes", "")
	if err != nil {
		t.Fatal(err)
	}
	// A saved history large enough that the next turn must summarize.
	bigHistory(t, db, conv.ID, 20, 4000)

	entered := make(chan struct{})
	rt.summarize = func(sctx context.Context, _ *llm.Client, _ string) (string, error) {
		close(entered)
		<-sctx.Done()
		return "", sctx.Err()
	}
	t.Cleanup(func() { rt.summarize = nil })

	done := make(chan error, 1)
	go func() { done <- rt.Send(ctx, conv.ID, "Continue the work", nil) }()
	<-entered
	runs, err := db.ListRunsByConversation(ctx, conv.ID, 1)
	if err != nil || len(runs) != 1 {
		t.Fatalf("missing active run: %+v, %v", runs, err)
	}
	if err := rt.StopRun(ctx, conv.ID, runs[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if rt.summaryPaused(conv.ID) {
		t.Fatal("F-03 reproduced: Stop during saved-history summarization started the cooldown")
	}

	// A subsequent eligible request summarises normally: the provider is
	// asked once and the refresh succeeds, with no stale deferred state.
	var summaries atomic.Int32
	rt.summarize = func(context.Context, *llm.Client, string) (string, error) {
		summaries.Add(1)
		return "A digest of the earlier workshop notes.", nil
	}
	client, err := rt.client(ctx)
	if err != nil {
		t.Fatal(err)
	}
	msgID, err := rt.persistUserMessage(ctx, conv.ID, "And then?", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, usage, err := rt.prepareChatContext(ctx, client, conv.ID, "And then?", nil, msgID, client.InputBudget(), false)
	if err != nil {
		t.Fatal(err)
	}
	if usage.SummaryRefresh == "deferred" || usage.SummaryRefresh == "failed" {
		t.Fatalf("stale state after Stop: refresh=%q", usage.SummaryRefresh)
	}
	if summaries.Load() != 1 {
		t.Fatalf("summarizer called %d times after Stop, want 1", summaries.Load())
	}
	_ = emit
}

// TestSavedHistoryBudgetRejectionDoesNotStartCooldown: ringkasan yang
// ditolak karena tidak muat di budget BUKAN kegagalan provider — provider
// tidak pernah dihubungi. Tidak ada jeda, dan jalur giliran melaporkannya
// sebagai summary yang dilewati untuk ruang (budget_skipped).
func TestSavedHistoryBudgetRejectionDoesNotStartCooldown(t *testing.T) {
	rt, db, _ := newCompactionRuntime(t, "unused")
	useFakeClock(t, rt)
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "Workshop", "")
	if err != nil {
		t.Fatal(err)
	}
	history := bigHistory(t, db, conv.ID, 20, 4000)
	// A budget so small the summary request itself cannot fit. The
	// summarizer must never be reached.
	called := false
	rt.summarize = func(context.Context, *llm.Client, string) (string, error) {
		called = true
		return "digest", nil
	}
	t.Cleanup(func() { rt.summarize = nil })
	err = rt.summarizeDroppedHistory(ctx, rt.testSummaryClient(), conv.ID, history, 1)
	if !errors.Is(err, errSummaryTooLarge) {
		t.Fatalf("budget rejection = %v, want errSummaryTooLarge", err)
	}
	if called {
		t.Fatal("summarizer was reached although the summary request cannot fit the budget")
	}
	if rt.summaryPaused(conv.ID) {
		t.Fatal("F-03 reproduced: local budget rejection started the cooldown")
	}

}

// TestSavedHistoryEmptyAndIncompleteResponsesStartCooldown: jawaban kosong
// dan tidak lengkap ADALAH kegagalan provider: jeda satu menit dimulai,
// ringkasan tersimpan sebelumnya tetap utuh.
func TestSavedHistoryEmptyAndIncompleteResponsesStartCooldown(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
		finish  string
	}{
		{name: "empty", content: "", finish: "stop"},
		{name: "incomplete output limit", content: "partial digest", finish: "length"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				writeTextReplyFixture(w, tc.content, tc.finish)
			}))
			defer provider.Close()
			rt, db, _ := newTestRuntimeWithLLM(t, provider.URL)
			useFakeClock(t, rt)
			ctx := context.Background()
			conv, err := db.CreateConversation(ctx, "Workshop", "")
			if err != nil {
				t.Fatal(err)
			}
			rows := bigHistory(t, db, conv.ID, 20, 4000)
			saved := store.CompactionRow{ConversationID: conv.ID, Summary: "The previous summary is retained.",
				CoveredUntil: rows[0].ID, MessageCount: 1, UpdatedAt: 1, FormatVersion: store.CurrentCompactionFormat}
			if err := db.SaveCompaction(ctx, saved); err != nil {
				t.Fatal(err)
			}
			client, err := rt.client(ctx)
			if err != nil {
				t.Fatal(err)
			}
			current := store.Message{ID: ulidish(901), ConversationID: conv.ID, Role: "user", Content: "Summarize"}
			if err := db.InsertMessage(ctx, current); err != nil {
				t.Fatal(err)
			}
			_, usage, err := rt.prepareChatContext(ctx, client, conv.ID, "Summarize", nil, current.ID, client.InputBudget(), false)
			if err != nil {
				t.Fatal(err)
			}
			if usage.SummaryRefresh != "failed" || !rt.summaryPaused(conv.ID) {
				t.Fatalf("genuine provider failure: refresh=%q paused=%t, want failed and paused", usage.SummaryRefresh, rt.summaryPaused(conv.ID))
			}
			stored, ok, err := db.GetCompaction(ctx, conv.ID)
			if err != nil || !ok || stored.Summary != saved.Summary || stored.CoveredUntil != saved.CoveredUntil ||
				stored.FormatVersion != saved.FormatVersion {
				t.Fatalf("failed refresh overwrote the saved summary: %+v, %v", stored, err)
			}
		})
	}
}

// TestSavedHistoryGenuineTimeoutStartsCooldown: timeout provider (deadline
// terlampaui, bukan pembatalan) ADALAH kegagalan provider — jeda dimulai dan
// ringkasan tersimpan tetap utuh. Klasifikasi membedakan deadline dari cancel.
func TestSavedHistoryGenuineTimeoutStartsCooldown(t *testing.T) {
	rt, db, _ := newCompactionRuntime(t, "unused")
	useFakeClock(t, rt)
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "Workshop", "")
	if err != nil {
		t.Fatal(err)
	}
	rows := bigHistory(t, db, conv.ID, 20, 4000)
	saved := store.CompactionRow{ConversationID: conv.ID, Summary: "Kept.", CoveredUntil: rows[0].ID, MessageCount: 1, UpdatedAt: 1, FormatVersion: store.CurrentCompactionFormat}
	if err := db.SaveCompaction(ctx, saved); err != nil {
		t.Fatal(err)
	}
	current := store.Message{ID: ulidish(902), ConversationID: conv.ID, Role: "user", Content: "Summarize"}
	if err := db.InsertMessage(ctx, current); err != nil {
		t.Fatal(err)
	}
	// A provider timeout surfaces from the HTTP client as a wrapped deadline
	// error on a ctx that is NOT itself canceled — unlike Stop.
	rt.summarize = func(context.Context, *llm.Client, string) (string, error) {
		return "", fmt.Errorf("llm: request failed: %w", context.DeadlineExceeded)
	}
	t.Cleanup(func() { rt.summarize = nil })
	client := rt.testSummaryClient()
	_, usage, err := rt.prepareChatContext(ctx, client, conv.ID, "Summarize", nil, current.ID, client.InputBudget(), false)
	if err != nil {
		t.Fatal(err)
	}
	if usage.SummaryRefresh != "failed" || !rt.summaryPaused(conv.ID) {
		t.Fatalf("provider timeout: refresh=%q paused=%t, want failed and paused", usage.SummaryRefresh, rt.summaryPaused(conv.ID))
	}
	stored, _, _ := db.GetCompaction(ctx, conv.ID)
	if stored.Summary != "Kept." || stored.CoveredUntil != saved.CoveredUntil {
		t.Fatalf("timeout overwrote the saved summary: %+v", stored)
	}
}

// TestSavedHistoryCancelBeforeTransmission: dibatalkan SEBELUM permintaan
// dikirim (ctx sudah batal saat penjumlah dipanggil). Tidak ada yang dikirim,
// tidak ada jeda.
func TestSavedHistoryCancelBeforeTransmission(t *testing.T) {
	rt, db, _ := newCompactionRuntime(t, "unused")
	useFakeClock(t, rt)
	ctx, cancel := context.WithCancel(context.Background())
	conv, err := db.CreateConversation(ctx, "Workshop", "")
	if err != nil {
		t.Fatal(err)
	}
	history := bigHistory(t, db, conv.ID, 20, 4000)
	sent := false
	rt.summarize = func(sctx context.Context, _ *llm.Client, _ string) (string, error) {
		// A well-behaved summarizer checks ctx before transmitting.
		if sctx.Err() != nil {
			return "", sctx.Err()
		}
		sent = true
		return "digest", nil
	}
	t.Cleanup(func() { rt.summarize = nil })
	cancel()
	err = rt.summarizeDroppedHistory(ctx, rt.testSummaryClient(), conv.ID, history, 0)
	if !errors.Is(err, errSummaryCanceled) {
		t.Fatalf("cancel before transmission = %v, want errSummaryCanceled", err)
	}
	if sent {
		t.Fatal("a summary request was transmitted after cancellation")
	}
	if rt.summaryPaused(conv.ID) {
		t.Fatal("F-03 reproduced: cancellation before transmission started the cooldown")
	}
}

// TestSavedHistoryCancelAfterTransmissionBegins: dibatalkan SETELAH permintaan
// dikirim (provider sudah menerima isi, lalu Stop). Tidak ada jeda; ringkasan
// tersimpan tetap utuh; notice tidak mengklaim kegagalan provider.
func TestSavedHistoryCancelAfterTransmissionBegins(t *testing.T) {
	rt, db, _ := newCompactionRuntime(t, "unused")
	useFakeClock(t, rt)
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "Workshop", "")
	if err != nil {
		t.Fatal(err)
	}
	rows := bigHistory(t, db, conv.ID, 20, 4000)
	saved := store.CompactionRow{ConversationID: conv.ID, Summary: "Kept.", CoveredUntil: rows[0].ID, MessageCount: 1, UpdatedAt: 1, FormatVersion: store.CurrentCompactionFormat}
	if err := db.SaveCompaction(ctx, saved); err != nil {
		t.Fatal(err)
	}
	current := store.Message{ID: ulidish(903), ConversationID: conv.ID, Role: "user", Content: "Summarize"}
	if err := db.InsertMessage(ctx, current); err != nil {
		t.Fatal(err)
	}
	// The summarizer "transmits" then observes the turn being canceled — the
	// user pressed Stop while the provider held the content.
	sctx, cancel := context.WithCancel(ctx)
	transmitted := false
	rt.summarize = func(c context.Context, _ *llm.Client, _ string) (string, error) {
		transmitted = true
		cancel()
		<-c.Done()
		return "", c.Err()
	}
	t.Cleanup(func() { rt.summarize = nil })
	client := rt.testSummaryClient()
	_, usage, err := rt.prepareChatContext(sctx, client, conv.ID, "Summarize", nil, current.ID, client.InputBudget(), false)
	if err != nil {
		t.Fatal(err)
	}
	if !transmitted {
		t.Fatal("fixture did not reach the provider")
	}
	if usage.SummaryRefresh == "failed" {
		t.Fatalf("F-03 reproduced: cancellation after transmission reported as provider failure (refresh=%q)", usage.SummaryRefresh)
	}
	if rt.summaryPaused(conv.ID) {
		t.Fatal("F-03 reproduced: cancellation after transmission started the cooldown")
	}
	stored, _, _ := db.GetCompaction(ctx, conv.ID)
	if stored.Summary != "Kept." || stored.CoveredUntil != saved.CoveredUntil || stored.FormatVersion != saved.FormatVersion {
		t.Fatalf("canceled refresh changed the saved summary: %+v", stored)
	}
}

// TestSavedHistoryTurnDeadlineIsNotCancellation: batas waktu GILIRAN
// (context.DeadlineExceeded) BUKAN Stop dan tidak boleh diklasifikasikan
// sebagai pembatalan user. Ada dua kasus:
//   - deadline pada ctx giliran sebelum provider dihubungi: error lokal
//     (bukan cancel), dan TIDAK ada jeda karena tidak ada kegagalan
//     provider — pesan berikutnya adalah giliran baru;
//   - provider menjawab dengan deadline (timeout): itu kegagalan provider
//     sungguhan dan jeda dimulai, seperti kegagalan lain.
func TestSavedHistoryTurnDeadlineIsNotCancellation(t *testing.T) {
	rt, db, _ := newCompactionRuntime(t, "unused")
	useFakeClock(t, rt)
	conv, err := db.CreateConversation(context.Background(), "Workshop", "")
	if err != nil {
		t.Fatal(err)
	}
	history := bigHistory(t, db, conv.ID, 20, 4000)

	// 1. The turn's own ctx is already past its deadline.
	expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	err = rt.summarizeDroppedHistory(expired, rt.testSummaryClient(), conv.ID, history, 0)
	if err == nil || errors.Is(err, errSummaryCanceled) {
		t.Fatalf("an expired turn ctx produced %v, want a non-cancellation error", err)
	}
	if rt.summaryPaused(conv.ID) {
		t.Fatal("a local read that failed because the turn ran out of time started the cooldown; no provider was contacted")
	}

	// 2. The provider itself answers with a deadline (timeout).
	rt.summarize = func(context.Context, *llm.Client, string) (string, error) {
		return "", fmt.Errorf("llm: request failed: %w", context.DeadlineExceeded)
	}
	t.Cleanup(func() { rt.summarize = nil })
	current := store.Message{ID: ulidish(904), ConversationID: conv.ID, Role: "user", Content: "Summarize"}
	if err := db.InsertMessage(context.Background(), current); err != nil {
		t.Fatal(err)
	}
	client := rt.testSummaryClient()
	_, usage, err := rt.prepareChatContext(context.Background(), client, conv.ID, "Summarize", nil, current.ID, client.InputBudget(), false)
	if err != nil {
		t.Fatal(err)
	}
	if usage.SummaryRefresh != "failed" || !rt.summaryPaused(conv.ID) {
		t.Fatalf("provider deadline: refresh=%q paused=%t, want failed and paused", usage.SummaryRefresh, rt.summaryPaused(conv.ID))
	}
	// The classifier agrees in isolation: a deadline error is not a cancel.
	if got := classifySummaryError(context.Background(), fmt.Errorf("llm: %w", context.DeadlineExceeded)); got == nil || errors.Is(got, errSummaryCanceled) {
		t.Fatalf("classifySummaryError(deadline) = %v, want a provider failure not a cancellation", got)
	}
	if got := classifySummaryError(context.Background(), context.Canceled); !errors.Is(got, errSummaryCanceled) {
		t.Fatalf("classifySummaryError(canceled) = %v, want errSummaryCanceled", got)
	}
}
