package agent

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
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

// TestSavedHistoryStopDuringPersistence: Stop yang jatuh SAAT ringkasan yang
// sudah berhasil sedang DISIMPAN (SaveCompaction). Provider sudah menjawab
// dengan baik — hanya penulisan lokal yang terputus. Itu bukan kegagalan
// provider: tidak ada jeda, notice tidak menyebut "failed", dan ringkasan
// tersimpan yang lama tetap utuh.
//
// Fixture: penyimpanan memakai satu koneksi terpool. Penjumlah (yang berjalan
// SETELAH GetCompaction dan SEBELUM SaveCompaction) mengambil koneksi itu dan
// menahannya, jadi SaveCompaction benar-benar memblokir di pool. Setelah Stop,
// koneksi dilepas dan database/sql mengembalikan error context yang asli —
// error yang sama seperti Stop dari user.
func TestSavedHistoryStopDuringPersistence(t *testing.T) {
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
	current := store.Message{ID: ulidish(905), ConversationID: conv.ID, Role: "user", Content: "Summarize"}
	if err := db.InsertMessage(ctx, current); err != nil {
		t.Fatal(err)
	}

	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// held is taken inside the summarizer and closed by the test once the
	// save is observed waiting for a connection.
	var held *sql.Conn
	providerAnswered := make(chan struct{})
	rt.summarize = func(context.Context, *llm.Client, string) (string, error) {
		var err error
		// Detach from the turn ctx: the connection must outlive the Stop.
		held, err = db.Conn(context.Background())
		if err != nil {
			return "", err
		}
		close(providerAnswered)
		return "Fresh summary from the provider.", nil
	}
	t.Cleanup(func() { rt.summarize = nil })

	client := rt.testSummaryClient()
	done := make(chan struct{})
	var usage ContextUsage
	go func() {
		defer close(done)
		_, usage, _ = rt.prepareChatContext(sctx, client, conv.ID, "Summarize", nil, current.ID, client.InputBudget(), false)
	}()

	select {
	case <-providerAnswered:
	case <-time.After(10 * time.Second):
		t.Fatal("the summarizer was never reached")
	}
	// Wait until the save is actually blocked on the pool.
	deadline := time.Now().Add(10 * time.Second)
	for db.Stats().WaitCount == 0 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if db.Stats().WaitCount == 0 {
		t.Fatal("the save never waited for a connection; fixture did not reach persistence")
	}

	cancel() // the user presses Stop while the save is pending
	select {
	case <-done:
		// The save returned on cancellation without needing the connection.
	case <-time.After(10 * time.Second):
		t.Fatal("the blocked save did not observe the cancellation")
	}
	if held != nil {
		_ = held.Close()
	}

	if usage.SummaryRefresh == "failed" {
		t.Fatalf("Stop during persistence reported as a provider failure (refresh=%q)", usage.SummaryRefresh)
	}
	if rt.summaryPaused(conv.ID) {
		t.Fatal("Stop during persistence started the provider cooldown")
	}
	stored, _, _ := db.GetCompaction(ctx, conv.ID)
	if stored.Summary != "Kept." || stored.CoveredUntil != saved.CoveredUntil || stored.FormatVersion != saved.FormatVersion {
		t.Fatalf("an interrupted save changed the saved summary: %+v", stored)
	}
}

// TestSavedHistoryStorageErrorDoesNotStartCooldown: kegagalan penyimpanan
// LOKAL (bukan pembatalan, bukan provider). Penyimpanan rusak tidak berarti
// provider bermasalah, jadi jeda tidak boleh dimulai — kalau tidak, satu
// disk penuh akan mematikan penjumlahan selama satu menit padahal provider
// sehat.
func TestSavedHistoryStorageErrorDoesNotStartCooldown(t *testing.T) {
	rt, db, _ := newCompactionRuntime(t, "Fresh summary.")
	useFakeClock(t, rt)
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "Workshop", "")
	if err != nil {
		t.Fatal(err)
	}
	rows := bigHistory(t, db, conv.ID, 20, 4000)
	kept := store.CompactionRow{ConversationID: conv.ID, Summary: "Kept.", CoveredUntil: rows[0].ID, MessageCount: 1, UpdatedAt: 1, FormatVersion: store.CurrentCompactionFormat}
	if err := db.SaveCompaction(ctx, kept); err != nil {
		t.Fatal(err)
	}
	current := store.Message{ID: ulidish(906), ConversationID: conv.ID, Role: "user", Content: "Summarize"}
	if err := db.InsertMessage(ctx, current); err != nil {
		t.Fatal(err)
	}
	// Force the write to fail locally: a trigger rejects the insert.
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER reject_compaction BEFORE INSERT ON compaction BEGIN SELECT RAISE(ABORT, 'disk full'); END;`); err != nil {
		t.Fatal(err)
	}
	client := rt.testSummaryClient()
	_, usage, err := rt.prepareChatContext(ctx, client, conv.ID, "Summarize", nil, current.ID, client.InputBudget(), false)
	if err != nil {
		t.Fatal(err)
	}
	if rt.summaryPaused(conv.ID) {
		t.Fatalf("a LOCAL storage failure started the provider cooldown (refresh=%q); the provider answered fine", usage.SummaryRefresh)
	}
	// The notice is honest: the provider wrote a summary that was not saved.
	// It is neither "failed" (which promises a pause) nor silent.
	if usage.SummaryRefresh != summaryUnsaved {
		t.Fatalf("storage failure refresh=%q, want %q", usage.SummaryRefresh, summaryUnsaved)
	}
	// And the previous saved summary is still what the turn uses.
	stored, _, _ := db.GetCompaction(ctx, conv.ID)
	if stored.Summary != "Kept." {
		t.Fatalf("a failed save changed the stored summary to %q", stored.Summary)
	}
	// The classifier in isolation: a canceled store error is a Stop, a plain
	// store error is local, and a deadline is NOT mistaken for a Stop.
	if got := classifyPersistenceError(context.Background(), context.Canceled); !errors.Is(got, errSummaryCanceled) {
		t.Fatalf("classifyPersistenceError(canceled) = %v, want errSummaryCanceled", got)
	}
	if got := classifyPersistenceError(context.Background(), errors.New("disk full")); !errors.Is(got, errSummaryStore) || errors.Is(got, errSummaryCanceled) {
		t.Fatalf("classifyPersistenceError(disk full) = %v, want errSummaryStore and not a cancellation", got)
	}
	expired, cancelExpired := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancelExpired()
	if got := classifyPersistenceError(expired, fmt.Errorf("store: %w", context.DeadlineExceeded)); !errors.Is(got, errSummaryStore) || errors.Is(got, errSummaryCanceled) {
		t.Fatalf("classifyPersistenceError(deadline) = %v, want errSummaryStore and not a Stop", got)
	}
}

// TestSavedHistoryDeadlineBeforeProviderAttempt: batas waktu giliran habis
// SEBELUM provider dihubungi (pembacaan lokal gagal karena deadline). Tidak
// ada permintaan ke provider, jadi: bukan "failed", tidak ada jeda. Ini
// juga bukan Stop — giliran memang gagal karena waktu habis.
func TestSavedHistoryDeadlineBeforeProviderAttempt(t *testing.T) {
	rt, db, _ := newCompactionRuntime(t, "unused")
	useFakeClock(t, rt)
	conv, err := db.CreateConversation(context.Background(), "Workshop", "")
	if err != nil {
		t.Fatal(err)
	}
	bigHistory(t, db, conv.ID, 20, 4000)
	current := store.Message{ID: ulidish(907), ConversationID: conv.ID, Role: "user", Content: "Summarize"}
	if err := db.InsertMessage(context.Background(), current); err != nil {
		t.Fatal(err)
	}
	providerCalls := 0
	rt.summarize = func(context.Context, *llm.Client, string) (string, error) {
		providerCalls++
		return "never used", nil
	}
	t.Cleanup(func() { rt.summarize = nil })

	// The turn's deadline has already passed before preparation began.
	expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	client := rt.testSummaryClient()
	_, usage, err := rt.prepareChatContext(expired, client, conv.ID, "Summarize", nil, current.ID, client.InputBudget(), false)
	if err == nil {
		t.Fatal("an expired turn ctx produced no error from preparation")
	}
	if providerCalls != 0 {
		t.Fatalf("provider was contacted %d time(s) under an expired turn", providerCalls)
	}
	if usage.SummaryRefresh == "failed" {
		t.Fatalf("a deadline BEFORE any provider attempt reported refresh=%q; the provider was never contacted", usage.SummaryRefresh)
	}
	if rt.summaryPaused(conv.ID) {
		t.Fatal("a deadline before any provider attempt started the provider cooldown")
	}
}

// TestSavedHistoryStorageReadFailureIsNotAProviderFailure: kegagalan baca
// LOKAL (GetCompaction) SEBELUM provider dihubungi. Probe review: dengan
// tabel compaction tidak bisa dibaca, refresh="failed" dan paused=true
// padahal provider TIDAK PERNAH diminta. Itu bukan kegagalan provider:
//   - tidak ada jeda (kalau tidak, satu disk rusak mematikan penjumlahan
//     selama satu menit padahal provider sehat);
//   - refresh tidak menyebut "failed";
//   - riwayat yang TIDAK BISA DIAKSES tidak boleh dianggap "tidak ada
//     ringkasan" lalu dibuang diam-diam — itu "bukti keberhasilan" palsu.
//
// Lalu, saat penyimpanan kembali tersedia, giliran berikutnya pulih.
func TestSavedHistoryStorageReadFailureIsNotAProviderFailure(t *testing.T) {
	rt, db, _ := newCompactionRuntime(t, "Fresh summary.")
	useFakeClock(t, rt)
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "Workshop", "")
	if err != nil {
		t.Fatal(err)
	}
	rows := bigHistory(t, db, conv.ID, 20, 4000)
	saved := store.CompactionRow{ConversationID: conv.ID, Summary: "Kept summary.", CoveredUntil: rows[0].ID, MessageCount: 1, UpdatedAt: 1, FormatVersion: store.CurrentCompactionFormat}
	if err := db.SaveCompaction(ctx, saved); err != nil {
		t.Fatal(err)
	}
	current := store.Message{ID: ulidish(908), ConversationID: conv.ID, Role: "user", Content: "Summarize"}
	if err := db.InsertMessage(ctx, current); err != nil {
		t.Fatal(err)
	}

	// Make the summary storage UNREADABLE while every other table works.
	if _, err := db.ExecContext(ctx, `ALTER TABLE compaction RENAME TO unavailable_compaction`); err != nil {
		t.Fatal(err)
	}
	restore := func() {
		if _, err := db.ExecContext(context.Background(), `ALTER TABLE unavailable_compaction RENAME TO compaction`); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		// Best effort: if a test already restored it, the rename fails harmlessly.
		_, _ = db.ExecContext(context.Background(), `ALTER TABLE unavailable_compaction RENAME TO compaction`)
	})

	var calls atomic.Int32
	rt.summarize = func(context.Context, *llm.Client, string) (string, error) {
		calls.Add(1)
		return "Fresh summary.", nil
	}
	t.Cleanup(func() { rt.summarize = nil })
	client := rt.testSummaryClient()

	_, usage, err := rt.prepareChatContext(ctx, client, conv.ID, "Summarize", nil, current.ID, client.InputBudget(), false)
	if err != nil {
		t.Fatal(err)
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("provider was asked %d time(s) although the saved summary could not be read", got)
	}
	if rt.summaryPaused(conv.ID) {
		t.Fatalf("a LOCAL read failure started the provider cooldown (refresh=%q); the provider was never contacted", usage.SummaryRefresh)
	}
	if usage.SummaryRefresh == "failed" {
		t.Fatalf("a LOCAL read failure was reported as a failed provider request (refresh=%q)", usage.SummaryRefresh)
	}
	if usage.SummaryRefresh != summaryUnavailable {
		t.Fatalf("a LOCAL read failure reported refresh=%q, want %q", usage.SummaryRefresh, summaryUnavailable)
	}

	// Storage is available again: the next turn recovers — the saved summary
	// is intact, coverage is preserved, and nothing is paused.
	restore()
	if rt.summaryPaused(conv.ID) {
		t.Fatal("pause survived into recovery; it must never have started")
	}
	stored, ok, err := db.GetCompaction(ctx, conv.ID)
	if err != nil || !ok {
		t.Fatalf("saved summary lost after recovery: ok=%t err=%v", ok, err)
	}
	if stored.Summary != "Kept summary." || stored.CoveredUntil != saved.CoveredUntil || stored.MessageCount != saved.MessageCount {
		t.Fatalf("saved summary changed while storage was unreadable: %+v", stored)
	}
	next := store.Message{ID: ulidish(909), ConversationID: conv.ID, Role: "user", Content: "Again"}
	if err := db.InsertMessage(ctx, next); err != nil {
		t.Fatal(err)
	}
	_, usage2, err := rt.prepareChatContext(ctx, client, conv.ID, "Again", nil, next.ID, client.InputBudget(), false)
	if err != nil {
		t.Fatal(err)
	}
	if usage2.SummaryRefresh == "failed" || rt.summaryPaused(conv.ID) {
		t.Fatalf("recovery turn: refresh=%q paused=%t, want a healthy turn", usage2.SummaryRefresh, rt.summaryPaused(conv.ID))
	}
}

// TestSavedHistoryStorageReadFailureIsDisclosedByTheBuilder: pembangun
// konteks (buildContextWithHistory) membaca ringkasan tersimpan SEBELUM
// penjumlahan. Di HEAD yang ditinjau, error baca itu DIABAIKAN
// (context.go: `err == nil && ok`): tabel yang tidak bisa dibaca diperlakukan
// seperti "belum ada ringkasan", riwayat dibuang tanpa digest, dan notice
// diam — itu bukti keberhasilan palsu. Harusnya: dilaporkan "unavailable",
// dan bukan "failed" (provider tidak diminta apa pun di sini).
func TestSavedHistoryStorageReadFailureIsDisclosedByTheBuilder(t *testing.T) {
	_, db, _ := newCompactionRuntime(t, "unused")
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "Workshop", "")
	if err != nil {
		t.Fatal(err)
	}
	bigHistory(t, db, conv.ID, 20, 4000)
	current := store.Message{ID: ulidish(910), ConversationID: conv.ID, Role: "user", Content: "Summarize"}
	if err := db.InsertMessage(ctx, current); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `ALTER TABLE compaction RENAME TO unavailable_compaction`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), `ALTER TABLE unavailable_compaction RENAME TO compaction`)
	})

	history, err := db.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	// The budget must admit the system prompt and the current message but
	// NOT the 20 large history pairs, so some rows are genuinely left out.
	// Size it from the real prompt rather than a guessed constant.
	base, err := buildContextWithHistory(ctx, db, conv.ID, "Summarize", nil, nil, ContextOptions{}, history[:0], current.ID)
	if err != nil {
		t.Fatal(err)
	}
	budget := estimateContextTokens(base, nil) + 600
	var usage ContextUsage
	_, err = buildContextWithHistory(ctx, db, conv.ID, "Summarize", nil, nil, ContextOptions{Usage: &usage, InputBudget: budget}, history, current.ID)
	if err != nil {
		t.Fatal(err)
	}
	if usage.OmittedMessages == 0 {
		t.Fatal("fixture: nothing was left out, so a silent omission could not be observed")
	}
	if usage.SummaryRefresh != summaryUnavailable {
		t.Fatalf("unreadable saved summary reported refresh=%q, want %q — an inaccessible summary must not pass for 'no summary'", usage.SummaryRefresh, summaryUnavailable)
	}
	if usage.CompactedMessages != 0 {
		t.Fatalf("compactedMessages=%d although the summary could not be read", usage.CompactedMessages)
	}
}

// TestSavedHistoryStopAtBuilderRead: Stop yang jatuh TEPAT saat pembangun
// konteks membaca ringkasan tersimpan tetap Stop — bukan kegagalan, tanpa
// jeda — setelah jalur baca yang dulu diabaikan itu mulai dilaporkan.
func TestSavedHistoryStopAtBuilderRead(t *testing.T) {
	rt, db, _ := newCompactionRuntime(t, "Fresh summary.")
	useFakeClock(t, rt)
	conv, err := db.CreateConversation(context.Background(), "Workshop", "")
	if err != nil {
		t.Fatal(err)
	}
	bigHistory(t, db, conv.ID, 20, 4000)
	current := store.Message{ID: ulidish(911), ConversationID: conv.ID, Role: "user", Content: "Summarize"}
	if err := db.InsertMessage(context.Background(), current); err != nil {
		t.Fatal(err)
	}
	// The summarizer is never reached: the turn is already stopped.
	var calls atomic.Int32
	rt.summarize = func(context.Context, *llm.Client, string) (string, error) {
		calls.Add(1)
		return "never", nil
	}
	t.Cleanup(func() { rt.summarize = nil })
	sctx, cancel := context.WithCancel(context.Background())
	client := rt.testSummaryClient()
	// Cancel BEFORE preparation so the builder's read observes the Stop.
	cancel()
	_, _, err = rt.prepareChatContext(sctx, client, conv.ID, "Summarize", nil, current.ID, client.InputBudget(), false)
	if err == nil {
		t.Fatal("a stopped turn produced no error from preparation")
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("provider was asked %d time(s) on a stopped turn", got)
	}
	if rt.summaryPaused(conv.ID) {
		t.Fatal("a Stop at the builder read started the provider cooldown")
	}
	if !errors.Is(err, errSummaryCanceled) && !errors.Is(err, context.Canceled) {
		t.Fatalf("stopped turn reported %v, want a cancellation", err)
	}
}

// TestSavedHistoryReadFailureClassification: klasifikasi kegagalan baca di
// summarizeDroppedHistoryLive — jalur yang dicapai bila ringkasan dibaca
// LANGSUNG (compactHistory), tanpa melewati pembangun konteks. Stop tetap
// Stop; error store lain jadi errSummaryUnavailable, bukan provider gagal.
func TestSavedHistoryReadFailureClassification(t *testing.T) {
	rt, db, _ := newCompactionRuntime(t, "Fresh summary.")
	useFakeClock(t, rt)
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "Workshop", "")
	if err != nil {
		t.Fatal(err)
	}
	rows := bigHistory(t, db, conv.ID, 20, 4000)
	if _, err := db.ExecContext(ctx, `ALTER TABLE compaction RENAME TO unavailable_compaction`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), `ALTER TABLE unavailable_compaction RENAME TO compaction`)
	})
	client := rt.testSummaryClient()

	// Direct read path: the typed error says "unavailable", not a bare store
	// error that a caller would have to classify by string.
	err = rt.summarizeDroppedHistory(ctx, client, conv.ID, rows, 0)
	if !errors.Is(err, errSummaryUnavailable) {
		t.Fatalf("read failure produced %v, want errSummaryUnavailable", err)
	}
	for _, forbidden := range []error{errSummaryCanceled, errSummaryStore, errSummaryTooLarge} {
		if errors.Is(err, forbidden) {
			t.Fatalf("read failure also matched %v; the states must stay distinct", forbidden)
		}
	}
	// A caller that treats "not one of the known benign kinds" as a provider
	// failure would pause here. The typed error is what lets it not.
	if rt.summaryPaused(conv.ID) {
		t.Fatal("summarizeDroppedHistory itself started a cooldown; classification is the caller's job")
	}
	// In isolation: Stop is Stop, a deadline is NOT Stop, a store error is unavailable.
	if got := classifyReadError(context.Background(), context.Canceled); !errors.Is(got, errSummaryCanceled) || errors.Is(got, errSummaryUnavailable) {
		t.Fatalf("classifyReadError(canceled) = %v, want only errSummaryCanceled", got)
	}
	expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	if got := classifyReadError(expired, fmt.Errorf("store: %w", context.DeadlineExceeded)); !errors.Is(got, errSummaryUnavailable) || errors.Is(got, errSummaryCanceled) {
		t.Fatalf("classifyReadError(deadline) = %v, want errSummaryUnavailable and not a Stop", got)
	}
	if got := classifyReadError(context.Background(), errors.New("no such table")); !errors.Is(got, errSummaryUnavailable) || errors.Is(got, errSummaryCanceled) {
		t.Fatalf("classifyReadError(no such table) = %v, want errSummaryUnavailable", got)
	}
}

// TestSavedHistoryRefreshBudgetRejectionIsDistinctFromSkippingPriorDigest:
// dua keadaan budget yang berbeda tidak boleh berbagi nilai yang sama.
//   - ringkasan TERSIMPAN tidak muat di sisa budget → digest lama DILEWATI
//     untuk ruang (builder: summaryBudgetSkipped, compactedMessages=0);
//   - permintaan REFRESH baru ditolak untuk budget → ringkasan lama (bila
//     ada) tetap DISERTAKAN; hanya refresh-nya yang dilewati
//     (summaryRefreshBudgetSkipped).
func TestSavedHistoryRefreshBudgetRejectionIsDistinctFromSkippingPriorDigest(t *testing.T) {
	ctx := context.Background()
	client := (&Runtime{}).testSummaryClient()

	// 1. Budget rejection of a NEW refresh with an older summary still included.
	rt, db, _ := newCompactionRuntime(t, "unused")
	conv, err := db.CreateConversation(ctx, "Workshop", "")
	if err != nil {
		t.Fatal(err)
	}
	rows := bigHistory(t, db, conv.ID, 20, 4000)
	saved := store.CompactionRow{ConversationID: conv.ID, Summary: "Prior digest.", CoveredUntil: rows[0].ID, MessageCount: 1, UpdatedAt: 1, FormatVersion: store.CurrentCompactionFormat}
	if err := db.SaveCompaction(ctx, saved); err != nil {
		t.Fatal(err)
	}
	cur := store.Message{ID: ulidish(920), ConversationID: conv.ID, Role: "user", Content: "Summarize"}
	if err := db.InsertMessage(ctx, cur); err != nil {
		t.Fatal(err)
	}
	rt.summarize = func(context.Context, *llm.Client, string) (string, error) {
		return "", errSummaryTooLarge
	}
	t.Cleanup(func() { rt.summarize = nil })
	_, usage, err := rt.prepareChatContext(ctx, client, conv.ID, "Summarize", nil, cur.ID, client.InputBudget(), false)
	if err != nil {
		t.Fatal(err)
	}
	if usage.CompactedMessages != 1 {
		t.Fatalf("fixture: prior summary was not included (compacted=%d); the test cannot tell the states apart", usage.CompactedMessages)
	}
	if usage.SummaryRefresh != summaryRefreshBudgetSkipped {
		t.Fatalf("refresh budget rejection with prior summary included reported %q, want %q", usage.SummaryRefresh, summaryRefreshBudgetSkipped)
	}
	if usage.SummaryRefresh == summaryBudgetSkipped {
		t.Fatal("a new refresh rejected for budget was reported as the previous digest being skipped for space")
	}
	if rt.summaryPaused(conv.ID) {
		t.Fatal("local refresh budget rejection started the provider cooldown")
	}

	// 2. Budget rejection of a NEW refresh with no prior summary to include.
	rt2, db2, _ := newCompactionRuntime(t, "unused")
	conv2, err := db2.CreateConversation(ctx, "Workshop", "")
	if err != nil {
		t.Fatal(err)
	}
	bigHistory(t, db2, conv2.ID, 20, 4000)
	cur2 := store.Message{ID: ulidish(921), ConversationID: conv2.ID, Role: "user", Content: "Summarize"}
	if err := db2.InsertMessage(ctx, cur2); err != nil {
		t.Fatal(err)
	}
	rt2.summarize = func(context.Context, *llm.Client, string) (string, error) {
		return "", errSummaryTooLarge
	}
	t.Cleanup(func() { rt2.summarize = nil })
	_, usage2, err := rt2.prepareChatContext(ctx, client, conv2.ID, "Summarize", nil, cur2.ID, client.InputBudget(), false)
	if err != nil {
		t.Fatal(err)
	}
	if usage2.CompactedMessages != 0 || usage2.SummaryRefresh != summaryRefreshBudgetSkipped {
		t.Fatalf("no prior summary: compacted=%d refresh=%q, want 0 and %q", usage2.CompactedMessages, usage2.SummaryRefresh, summaryRefreshBudgetSkipped)
	}
}

// TestSavedHistoryUnavailableTimings: kegagalan baca ringkasan tersimpan
// pada TIGA saat berbeda lewat seam pembacaan:
//   - read 1 (pembangun pertama): belum ada digest yang disertakan.
//   - read 2 (sebelum refresh): digest lama SUDAH disertakan di request dan
//     tetap ada; provider tidak dipanggil untuk refresh.
//   - read 3 (rebuild setelah refresh sukses): provider SUDAH dipanggil
//     sekali; rebuild tidak menyertakan digest apa pun.
//
// Semuanya berstatus unavailable, tanpa jeda dan tanpa transmisi tambahan.
func TestSavedHistoryUnavailableTimings(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name       string
		failAt     int
		wantCalls  int32
		wantIncl   int
		wantOldDgt bool
	}{
		{name: "first read", failAt: 1, wantCalls: 0, wantIncl: 0, wantOldDgt: false},
		{name: "second read before refresh", failAt: 2, wantCalls: 0, wantIncl: 1, wantOldDgt: true},
		{name: "rebuild after refresh", failAt: 3, wantCalls: 1, wantIncl: 0, wantOldDgt: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, _ := newCompactionRuntime(t, "unused")
			useFakeClock(t, rt)
			conv, err := db.CreateConversation(ctx, "Workshop", "")
			if err != nil {
				t.Fatal(err)
			}
			rows := bigHistory(t, db, conv.ID, 20, 4000)
			kept := store.CompactionRow{ConversationID: conv.ID, Summary: "Earlier summary.", CoveredUntil: rows[0].ID, MessageCount: 1, UpdatedAt: 1, FormatVersion: store.CurrentCompactionFormat}
			if err := db.SaveCompaction(ctx, kept); err != nil {
				t.Fatal(err)
			}
			cur := store.Message{ID: ulidish(930 + tc.failAt), ConversationID: conv.ID, Role: "user", Content: "Summarize"}
			if err := db.InsertMessage(ctx, cur); err != nil {
				t.Fatal(err)
			}
			var calls, reads atomic.Int32
			rt.summarize = func(context.Context, *llm.Client, string) (string, error) {
				calls.Add(1)
				return "Fresh summary", nil
			}
			t.Cleanup(func() { rt.summarize = nil })
			rt.compactionRead = func(c context.Context, convID string) (store.CompactionRow, bool, error) {
				if int(reads.Add(1)) == tc.failAt {
					return store.CompactionRow{}, false, errors.New("storage read failed")
				}
				return db.GetCompaction(c, convID)
			}
			t.Cleanup(func() { rt.compactionRead = nil })
			client := rt.testSummaryClient()
			msgs, usage, err := rt.prepareChatContext(ctx, client, conv.ID, "Summarize", nil, cur.ID, client.InputBudget(), false)
			if err != nil {
				t.Fatal(err)
			}
			if usage.SummaryRefresh != summaryUnavailable {
				t.Fatalf("refresh=%q, want %q", usage.SummaryRefresh, summaryUnavailable)
			}
			if got := calls.Load(); got != tc.wantCalls {
				t.Fatalf("summary calls=%d, want %d (no extra transmission)", got, tc.wantCalls)
			}
			if usage.CompactedMessages != tc.wantIncl {
				t.Fatalf("compactedMessages=%d, want %d", usage.CompactedMessages, tc.wantIncl)
			}
			oldInRequest := false
			for _, m := range msgs {
				if strings.Contains(m.Content, "Earlier summary.") {
					oldInRequest = true
				}
			}
			if oldInRequest != tc.wantOldDgt {
				t.Fatalf("old digest in request=%t, want %t", oldInRequest, tc.wantOldDgt)
			}
			if rt.summaryPaused(conv.ID) {
				t.Fatal("unreadable summary started the provider cooldown")
			}
		})
	}
}

// TestSavedHistoryStopAtGetCompaction: Stop terjadi tepat pada pembacaan
// GetCompaction (setelah ListMessages sukses), bukan sebelum persiapan.
// Pembacaan mengembalikan context.Canceled → Stop, bukan kegagalan; tanpa
// jeda dan tanpa panggilan provider.
func TestSavedHistoryStopAtGetCompaction(t *testing.T) {
	rt, db, _ := newCompactionRuntime(t, "unused")
	useFakeClock(t, rt)
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "Workshop", "")
	if err != nil {
		t.Fatal(err)
	}
	bigHistory(t, db, conv.ID, 20, 4000)
	cur := store.Message{ID: ulidish(940), ConversationID: conv.ID, Role: "user", Content: "Summarize"}
	if err := db.InsertMessage(ctx, cur); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	rt.summarize = func(context.Context, *llm.Client, string) (string, error) {
		calls.Add(1)
		return "never", nil
	}
	t.Cleanup(func() { rt.summarize = nil })
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var reads atomic.Int32
	rt.compactionRead = func(c context.Context, convID string) (store.CompactionRow, bool, error) {
		reads.Add(1)
		cancel() // Stop arrives exactly at GetCompaction, after ListMessages.
		return db.GetCompaction(c, convID)
	}
	t.Cleanup(func() { rt.compactionRead = nil })
	client := rt.testSummaryClient()
	_, _, err = rt.prepareChatContext(sctx, client, conv.ID, "Summarize", nil, cur.ID, client.InputBudget(), false)
	if got := reads.Load(); got != 1 {
		t.Fatalf("GetCompaction was reached %d time(s), want 1; ListMessages should have succeeded first", got)
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("provider was asked %d time(s) on a stopped turn", got)
	}
	if rt.summaryPaused(conv.ID) {
		t.Fatal("Stop at GetCompaction started the provider cooldown")
	}
	if !errors.Is(err, errSummaryCanceled) && !errors.Is(err, context.Canceled) {
		t.Fatalf("stopped turn at GetCompaction reported %v, want a cancellation", err)
	}
}
