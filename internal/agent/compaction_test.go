package agent

// Kompaksi konteks (PLAN/13 §5 #3): ambang 30%, ringkasan inkremental,
// pemotongan pada batas baris tersimpan, dan injeksi ringkasan di
// BuildContext. Pengujian memakai ringkasan palsu atau provider loopback.

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/llm"
	"agent1337/internal/store"
)

// ulidish membuat ID pesan yang monoton leksikografis — mensimulasikan
// ULID tanpa bergantung pada waktu.
func ulidish(n int) string {
	return fmt.Sprintf("m_%08d", n)
}

// bigHistory mengisi riwayat: n pasangan (user besar, assistant kecil).
func bigHistory(t *testing.T, db *store.DB, convID string, n, size int) []store.Message {
	t.Helper()
	ctx := context.Background()
	var out []store.Message
	for i := 0; i < n; i++ {
		u := store.Message{ID: ulidish(2*i + 1), ConversationID: convID, Role: "user",
			Content: strings.Repeat("u", size) + fmt.Sprint(i)}
		a := store.Message{ID: ulidish(2*i + 2), ConversationID: convID, Role: "assistant", Content: "ok"}
		for _, m := range []store.Message{u, a} {
			if err := db.InsertMessage(ctx, m); err != nil {
				t.Fatalf("InsertMessage: %v", err)
			}
			out = append(out, m)
		}
	}
	return out
}

// TestHistoryTrimNeverOrphansToolResults: baris assistant yang membawa
// tool call + result dibuang UTUH. Pemotongan lama memotong per pesan
// proto dan bisa meninggalkan pesan tool tanpa pasangan.
func TestHistoryTrimNeverOrphansToolResults(t *testing.T) {
	rows := []store.Message{
		{ID: ulidish(1), Role: "user", Content: "start"},
		// Satu baris assistant: 1 panggilan + 1 hasil besar. Biayanya
		// melebihi budget giliran berikutnya.
		{ID: ulidish(2), Role: "assistant", Content: "calling",
			ToolCalls:   []store.ToolCallRecord{{ID: "call_1", Name: "http_probe", Args: map[string]any{"targets": "x"}}},
			ToolResults: []store.ToolResultRecord{{ID: "call_1", Status: "ok", TaskID: "t_1", Summary: []byte(`{"big":"` + strings.Repeat("r", 900) + `"}`)}},
		},
		{ID: ulidish(3), Role: "user", Content: "next one"},
		{ID: ulidish(4), Role: "assistant", Content: "done"},
	}
	kept, dropped, total := historyTrim(rows, 30)
	if total <= 900 {
		t.Fatalf("total = %d, biaya hasil tool harus terhitung", total)
	}
	if len(kept) != 2 || kept[0].ID != ulidish(3) || kept[1].ID != ulidish(4) {
		t.Fatalf("kept = %v, ingin dua baris terbaru utuh", ids(kept))
	}
	if dropped != total-keptCost(kept) {
		t.Errorf("dropped = %d, tidak konsisten dengan total-kept", dropped)
	}

	// Baris terbaru tidak pernah dibuang walau ia sendiri melebihi budget.
	kept2, _, _ := historyTrim(rows, 5)
	if len(kept2) != 1 || kept2[0].ID != ulidish(4) {
		t.Fatalf("kept dengan budget kecil = %v, ingin baris terbaru saja", ids(kept2))
	}
}

func ids(rows []store.Message) []string {
	out := make([]string, 0, len(rows))
	for _, m := range rows {
		out = append(out, m.ID)
	}
	return out
}

func keptCost(rows []store.Message) int {
	c := 0
	for _, m := range rows {
		c += storeRowCost(m)
	}
	return c
}

// compactConv memuat riwayat lalu menjalankan kompaksi — bentuk yang sama
// dengan jalur giliran (contextForTurn), dipakai test yang hanya peduli
// pada hasil kompaksi.
func compactConv(t *testing.T, rt *Runtime, db *store.DB, convID string) error {
	t.Helper()
	history, err := db.ListMessages(context.Background(), convID)
	if err != nil {
		return err
	}
	// Tests that drive compaction directly supply a stand-in client; the
	// summarizer seam is replaced by a fake, so it is never dialed.
	return rt.compactHistory(context.Background(), rt.testSummaryClient(), convID, history)
}

// testSummaryClient is a non-nil stand-in so the direct compaction helper
// does not skip for want of a turn client. Fakes replace rt.summarize, so
// the stand-in is never used for a request.
func (rt *Runtime) testSummaryClient() *llm.Client {
	return llm.New(llm.Config{BaseURL: "http://127.0.0.1:1", Model: "test"})
}

// newCompactionRuntime: runtime dengan summarizer palsu yang merekam
// transkrip dan mengembalikan teks tetap.
func newCompactionRuntime(t *testing.T, reply string) (*Runtime, *store.DB, *[]string) {
	t.Helper()
	rt, db, _ := newTestRuntimeWithLLM(t, mockCapLLM(t, 0).URL)
	var seen []string
	rt.summarize = func(_ context.Context, _ *llm.Client, transcript string) (string, error) {
		seen = append(seen, transcript)
		return reply, nil
	}
	t.Cleanup(func() { rt.summarize = nil })
	return rt, db, &seen
}

// TestCompactIfNeededBelowThreshold: riwayat kecil tidak memicu apa pun.
func TestCompactIfNeededBelowThreshold(t *testing.T) {
	rt, db, seen := newCompactionRuntime(t, "SHOULD NOT BE USED")
	ctx := context.Background()
	conv, _ := db.CreateConversation(ctx, "small", "")
	bigHistory(t, db, conv.ID, 2, 200)

	if err := compactConv(t, rt, db, conv.ID); err != nil {
		t.Fatalf("compactConv: %v", err)
	}
	if len(*seen) != 0 {
		t.Errorf("summarizer dipanggil %d kali untuk riwayat kecil", len(*seen))
	}
	if _, ok, _ := db.GetCompaction(ctx, conv.ID); ok {
		t.Error("baris kompaksi tidak seharusnya ada")
	}
}

// TestCompactTriggersAndInjects: riwayat yang terpotong >30% diringkas,
// ringkasannya tersimpan, dan BuildContext menyuntikkannya.
func TestCompactTriggersAndInjects(t *testing.T) {
	rt, db, seen := newCompactionRuntime(t, "USER ASKED TO SCAN; found 3 hosts.")
	ctx := context.Background()
	conv, _ := db.CreateConversation(ctx, "big", "")
	// 20 pasangan ≈80 ribu chars. Ambang 30% hanya kena bila total riwayat
	// > budget/0.7 ≈68,5 ribu — 12 pasang hanya memotong ~8%.
	rows := bigHistory(t, db, conv.ID, 20, 4000)

	if err := compactConv(t, rt, db, conv.ID); err != nil {
		t.Fatalf("compactConv: %v", err)
	}
	if len(*seen) != 1 {
		t.Fatalf("summarizer dipanggil %d kali, ingin sekali", len(*seen))
	}
	comp, ok, err := db.GetCompaction(ctx, conv.ID)
	if err != nil || !ok {
		t.Fatalf("GetCompaction = %v/%v, ingin tersimpan", ok, err)
	}
	// Ringkasan HANYA mencakup bagian yang dibuang — bukan seluruh riwayat.
	kept, _, _ := historyTrim(rows, HistoryBudgetChars)
	droppedRows := rows[:len(rows)-len(kept)]
	wantCovered := droppedRows[len(droppedRows)-1].ID
	if comp.CoveredUntil != wantCovered {
		t.Errorf("covered_until = %s, ingin %s (baris dibuang terakhir)", comp.CoveredUntil, wantCovered)
	}
	if comp.MessageCount != len(droppedRows) {
		t.Errorf("message_count = %d, ingin %d", comp.MessageCount, len(droppedRows))
	}
	// Transkrip membawa bagian yang dibuang, bukan yang masih dalam budget.
	transcript := (*seen)[0]
	if !strings.Contains(transcript, "TRANSCRIPT") {
		t.Error("prompt tidak memuat transkrip")
	}
	if !strings.Contains(transcript, droppedRows[0].Content) {
		t.Error("transkrip tidak memuat pesan dibuang terlama")
	}
	newestUser := rows[len(rows)-2].Content
	if strings.Contains(transcript, newestUser) {
		t.Error("transkrip membawa pesan yang masih di dalam budget")
	}

	// BuildContext menyuntik ringkasan di depan riwayat tersisa.
	msgs, err := BuildContext(context.Background(), db, conv.ID, "hello", nil, nil)
	if err != nil {
		t.Fatalf("BuildContext: %v", err)
	}
	var found bool
	for _, m := range msgs {
		if strings.Contains(m.Content, "COMPACTED HISTORY") && strings.Contains(m.Content, "found 3 hosts") {
			found = true
		}
	}
	if !found {
		t.Error("ringkasan kompaksi tidak muncul di konteks")
	}
}

// TestCompactIncremental: kompaksi kedua hanya merangkum pesan SETELAH
// covered_until lama, prompt membawa ringkasan sebelumnya, dan pesan
// dibuang yang terlewat karena batas transkrip dikejar di giliran
// berikutnya sampai semuanya tercakup.
func TestCompactIncremental(t *testing.T) {
	rt, db, seen := newCompactionRuntime(t, "MERGED SUMMARY")
	ctx := context.Background()
	conv, _ := db.CreateConversation(ctx, "incr", "")
	rows := bigHistory(t, db, conv.ID, 20, 4000)

	if err := compactConv(t, rt, db, conv.ID); err != nil {
		t.Fatalf("kompaksi 1: %v", err)
	}
	if len(*seen) != 1 {
		t.Fatalf("summarizer dipanggil %d kali setelah kompaksi 1, ingin 1", len(*seen))
	}
	kept, _, _ := historyTrim(rows, HistoryBudgetChars)
	prevCovered := rows[len(rows)-len(kept)-1].ID

	// Tambah riwayat besar lagi; giliran berikutnya memotong lebih jauh,
	// termasuk pasangan yang dulu masih di dalam budget.
	rows = append(rows, bigHistoryAt(t, db, conv.ID, len(rows), 15, 4000)...)

	if err := compactConv(t, rt, db, conv.ID); err != nil {
		t.Fatalf("kompaksi 2: %v", err)
	}
	if len(*seen) != 2 {
		t.Fatalf("summarizer dipanggil %d kali setelah kompaksi 2, ingin 2", len(*seen))
	}
	second := (*seen)[1]
	if !strings.Contains(second, "Previous summary") || !strings.Contains(second, "MERGED SUMMARY") {
		t.Error("prompt kedua tidak membawa ringkasan sebelumnya")
	}
	// Pesan yang SUDAH tercakup kompaksi pertama tidak boleh masuk lagi;
	// pesan baru yang jatuh keluar budget (pengisi "v") harus masuk.
	if strings.Contains(second, strings.Repeat("u", 4000)+"0") {
		t.Error("transkrip kedua mengulang pesan yang sudah tercakup")
	}
	if !strings.Contains(second, strings.Repeat("v", 4000)+"40") {
		t.Error("transkrip kedua tidak memuat pesan baru yang dibuang")
	}

	// Batas transkrip bisa menyisakan pesan dibuang yang belum tercakup —
	// kompaksi berikutnya mengejar, lalu berhenti memanggil penjumlah
	// begitu tidak ada yang baru.
	for i := 0; i < 6; i++ {
		before := len(*seen)
		if err := compactConv(t, rt, db, conv.ID); err != nil {
			t.Fatalf("kompaksi pengejar #%d: %v", i+3, err)
		}
		if len(*seen) == before {
			break
		}
	}
	kept, _, _ = historyTrim(rows, HistoryBudgetChars)
	droppedRows := rows[:len(rows)-len(kept)]
	comp, _, _ := db.GetCompaction(ctx, conv.ID)
	if comp.CoveredUntil != droppedRows[len(droppedRows)-1].ID {
		t.Errorf("covered_until = %s, ingin maju sampai %s", comp.CoveredUntil, droppedRows[len(droppedRows)-1].ID)
	}
	if comp.MessageCount != len(droppedRows) {
		t.Errorf("message_count kumulatif = %d, ingin %d", comp.MessageCount, len(droppedRows))
	}
	if comp.CoveredUntil == prevCovered {
		t.Error("covered_until tidak maju setelah kompaksi kedua")
	}
}

// bigHistoryAt sama dengan bigHistory tapi ID mulai dari indeks tertentu.
func bigHistoryAt(t *testing.T, db *store.DB, convID string, start, n, size int) []store.Message {
	t.Helper()
	ctx := context.Background()
	var out []store.Message
	for i := 0; i < n; i++ {
		u := store.Message{ID: ulidish(start + 2*i + 1), ConversationID: convID, Role: "user",
			Content: strings.Repeat("v", size) + fmt.Sprint(start+i)}
		a := store.Message{ID: ulidish(start + 2*i + 2), ConversationID: convID, Role: "assistant", Content: "ok"}
		for _, m := range []store.Message{u, a} {
			if err := db.InsertMessage(ctx, m); err != nil {
				t.Fatalf("InsertMessage: %v", err)
			}
			out = append(out, m)
		}
	}
	return out
}

// TestCompactFailureTolerated: summarizer gagal → kompaksi
// melapor, tapi tidak ada yang rusak dan BuildContext tetap berjalan
// dengan pemotongan biasa.
func TestCompactFailureTolerated(t *testing.T) {
	rt, db, _ := newCompactionRuntime(t, "")
	rt.summarize = func(context.Context, *llm.Client, string) (string, error) { return "", errors.New("provider down") }
	ctx := context.Background()
	conv, _ := db.CreateConversation(ctx, "fail", "")
	bigHistory(t, db, conv.ID, 20, 4000)

	if err := compactConv(t, rt, db, conv.ID); err == nil {
		t.Fatal("kompaksi gagal harus terlihat oleh pemanggil")
	}
	if _, ok, _ := db.GetCompaction(ctx, conv.ID); ok {
		t.Error("tidak boleh ada baris kompaksi tersimpan")
	}
	if _, err := BuildContext(context.Background(), db, conv.ID, "hello", nil, nil); err != nil {
		t.Fatalf("BuildContext setelah kompaksi gagal: %v", err)
	}
}

// TestBuildContextNoDuplicateCurrentUserMessage: pesan user giliran ini
// sudah terekam saat BuildContext berjalan (sendLocked mem-persist dulu).
// Ia harus muncul SEKALI di konteks — bukan dua kali.
func TestBuildContextNoDuplicateCurrentUserMessage(t *testing.T) {
	rt, db, _ := newCompactionRuntime(t, "")
	ctx := context.Background()
	conv, _ := db.CreateConversation(ctx, "dup", "")
	text := "scan 10.0.0.0/24 please"
	id, err := rt.persistUserMessage(ctx, conv.ID, text, nil)
	if err != nil {
		t.Fatalf("persistUserMessage: %v", err)
	}
	msgs, _, err := rt.prepareChatContext(ctx, rt.testSummaryClient(), conv.ID, text, nil, id, 0, false)
	if err != nil {
		t.Fatalf("BuildContext: %v", err)
	}
	count := 0
	for _, m := range msgs {
		if m.Role == "user" && m.Content == text {
			count++
		}
	}
	if count != 1 {
		t.Errorf("pesan user giliran ini muncul %d kali, ingin 1", count)
	}
	// Pesan giliran ini selalu paling akhir.
	if msgs[len(msgs)-1].Content != text {
		t.Errorf("pesan terakhir = %q, ingin teks giliran ini", msgs[len(msgs)-1].Content)
	}
}

// TestCompactHistoryUsesProvidedSnapshot: jalur giliran memuat riwayat
// SEKALI lalu memakai snapshot itu untuk kompaksi dan perakitan konteks.
// Snapshot harus dihormati apa adanya — kompaksi tidak boleh membaca
// ulang DB dan memakai baris yang tidak dilihat BuildContext.
func TestCompactHistoryUsesProvidedSnapshot(t *testing.T) {
	rt, db, seen := newCompactionRuntime(t, "SNAPSHOT SUMMARY")
	ctx := context.Background()
	conv, _ := db.CreateConversation(ctx, "snap", "")
	snapshot := bigHistory(t, db, conv.ID, 20, 4000)

	// Baris baru masuk SETELAH snapshot dimuat. Pemanggil nyata memuat lalu
	// langsung memakai snapshot, jadi baris ini bukan bagian dari giliran.
	extra := store.Message{ID: ulidish(1000), ConversationID: conv.ID, Role: "user",
		Content: strings.Repeat("z", 8000)}
	if err := db.InsertMessage(ctx, extra); err != nil {
		t.Fatalf("InsertMessage: %v", err)
	}

	if err := rt.compactHistory(ctx, rt.testSummaryClient(), conv.ID, snapshot); err != nil {
		t.Fatalf("compactHistory: %v", err)
	}
	if len(*seen) != 1 {
		t.Fatalf("summarizer dipanggil %d kali, ingin sekali", len(*seen))
	}
	rows := compactableHistory(snapshot)
	kept, _, _ := historyTrim(rows, HistoryBudgetChars)
	want := rows[len(rows)-len(kept)-1].ID
	comp, ok, _ := db.GetCompaction(ctx, conv.ID)
	if !ok {
		t.Fatal("baris kompaksi tidak tersimpan")
	}
	if comp.CoveredUntil != want {
		t.Errorf("covered_until = %s, ingin %s dari snapshot", comp.CoveredUntil, want)
	}
	if comp.CoveredUntil == extra.ID {
		t.Error("kompaksi memakai baris di luar snapshot")
	}

	// Bukti diferensial: pemanggil yang MEMUAT ULANG riwayat
	// melihat baris baru dan maju lebih jauh. Kalau kedua jalur identik,
	// snapshot tidak benar-benar dipakai.
	if err := compactConv(t, rt, db, conv.ID); err != nil {
		t.Fatalf("compactConv: %v", err)
	}
	full, err := db.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	fullRows := compactableHistory(full)
	keptFull, _, _ := historyTrim(fullRows, HistoryBudgetChars)
	wantAfter := fullRows[len(fullRows)-len(keptFull)-1].ID
	comp2, _, _ := db.GetCompaction(ctx, conv.ID)
	if comp2.CoveredUntil != wantAfter {
		t.Errorf("covered_until setelah muat ulang = %s, ingin %s", comp2.CoveredUntil, wantAfter)
	}
	if comp2.CoveredUntil == comp.CoveredUntil {
		t.Error("muat ulang tidak memajukan cakupan; snapshot tidak dibedakan")
	}
}

// BenchmarkHistoryTrim mengukur pemotongan riwayat 200 baris dengan tool
// call + result. Biaya per baris dihitung sekali; sebelum perubahan ini
// storeRowCost (yang memarshal argumen dan payload) dipanggil tiga kali
// untuk baris yang sama.
func BenchmarkHistoryTrim(b *testing.B) {
	rows := make([]store.Message, 0, 200)
	for i := 0; i < 100; i++ {
		rows = append(rows,
			store.Message{ID: ulidish(2*i + 1), Role: "user", Content: strings.Repeat("u", 4000)},
			store.Message{ID: ulidish(2*i + 2), Role: "assistant", Content: "ok",
				ToolCalls: []store.ToolCallRecord{{ID: "c", Name: "port_scan",
					Args: map[string]any{"target": "10.0.0.1", "ports": "1-1000"}}},
				ToolResults: []store.ToolResultRecord{{ID: "c", Status: "ok", TaskID: "t_1",
					Summary: []byte(`{"found":42}`)}},
			})
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		historyTrim(rows, HistoryBudgetChars)
	}
}

func TestCompactionPreservesPreviousSummaryWhenProviderStopsEarly(t *testing.T) {
	cases := []struct {
		name, finish string
		wantError    bool
	}{
		{name: "output limit", finish: "length", wantError: true},
		{name: "content filter", finish: "content_filter", wantError: true},
		{name: "complete", finish: "stop"},
		{name: "legacy response without a finish reason"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				writeTextReplyFixture(w, "The revised workshop agenda covers three topics.", tc.finish)
			}))
			defer provider.Close()
			rt, db, _ := newTestRuntimeWithLLM(t, provider.URL)
			ctx := t.Context()
			conv, err := db.CreateConversation(ctx, "Workshop", "")
			if err != nil {
				t.Fatal(err)
			}
			// The production summarizer rides the caller's turn client.
			turnClient, err := rt.client(ctx)
			if err != nil {
				t.Fatal(err)
			}
			history := bigHistory(t, db, conv.ID, 1, 1200)
			previous := store.CompactionRow{ConversationID: conv.ID, Summary: "Previously verified workshop plan.",
				CoveredUntil: history[0].ID, MessageCount: 1, FormatVersion: store.CurrentCompactionFormat, UpdatedAt: 1}
			if err := db.SaveCompaction(ctx, previous); err != nil {
				t.Fatal(err)
			}

			refreshErr := rt.summarizeDroppedHistory(ctx, turnClient, conv.ID, history, 8192)
			if (tc.wantError && !errors.Is(refreshErr, errIncompleteCompaction)) || (!tc.wantError && refreshErr != nil) {
				t.Fatalf("summary refresh error = %v, want error %t", refreshErr, tc.wantError)
			}
			saved, ok, err := db.GetCompaction(ctx, conv.ID)
			if err != nil || !ok {
				t.Fatalf("missing saved summary: %+v, %v", saved, err)
			}
			if tc.wantError && saved != previous {
				t.Fatalf("incomplete refresh overwrote previous summary: %+v", saved)
			}
			if !tc.wantError && (saved.CoveredUntil != history[1].ID || saved.MessageCount != 2 || saved.Summary == previous.Summary) {
				t.Fatalf("successful refresh did not advance coverage: %+v", saved)
			}
		})
	}
}

func TestContextNoticeTracksHistoryAndApprovedInputsWhenRefreshFails(t *testing.T) {
	rt, db, seen := newCompactionRuntime(t, "")
	ctx := t.Context()
	conv, err := db.CreateConversation(ctx, "Workshop", "")
	if err != nil {
		t.Fatal(err)
	}
	history := bigHistory(t, db, conv.ID, 2, 56_000)
	if err := db.SaveCompaction(ctx, store.CompactionRow{
		ConversationID: conv.ID, Summary: "The previous summary is retained.", CoveredUntil: history[0].ID,
		MessageCount: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	current := store.Message{
		ID: ulidish(5), ConversationID: conv.ID, Role: "user", Content: "Summarize the decision",
		Inputs: []store.MessageInput{
			{ID: "notes", Name: "notes.md", Kind: "excerpt", Text: "Confirm the agenda.", Truncated: true},
			{ID: "paste", Name: "Pasted text", Kind: "paste", Text: "One planning item."},
			{ID: "reference", Name: "outline.pdf", Kind: "reference"},
		},
	}
	if err := db.InsertMessage(ctx, current); err != nil {
		t.Fatal(err)
	}
	messages, notice, err := rt.prepareChatContext(ctx, rt.testSummaryClient(), conv.ID, current.Content, nil, current.ID, 180_000, false)
	if err != nil {
		t.Fatal(err)
	}
	if notice.OmittedMessages != 3 || notice.OmittedRange == nil ||
		notice.OmittedRange.FirstMessageID != history[0].ID || notice.OmittedRange.LastMessageID != history[2].ID {
		t.Fatalf("wrong omitted range: %+v", notice)
	}
	if notice.CompactedMessages != 1 || notice.SummaryThrough != history[0].ID || notice.SummaryRefresh != "failed" {
		t.Fatalf("saved summary was not reported accurately: %+v", notice)
	}
	if !strings.Contains(messages[len(messages)-1].Content, current.Inputs[0].Text) {
		t.Fatal("approved excerpt was missing from the turn")
	}
	if len(notice.CurrentInputs) != 3 || notice.CurrentInputs[0] != (ContextInputReceipt{
		Name: "notes.md", Kind: "excerpt", Bytes: len(current.Inputs[0].Text), Truncated: true,
	}) || notice.CurrentInputs[1].Kind != "paste" || notice.CurrentInputs[2].Kind != "reference" {
		t.Fatalf("wrong input receipts: %+v", notice.CurrentInputs)
	}
	_, after, err := rt.prepareChatContext(ctx, rt.testSummaryClient(), conv.ID, current.Content, nil, current.ID, 180_000, false)
	if err != nil || after.SummaryRefresh != "deferred" || len(*seen) != 1 {
		t.Fatalf("summary refresh was not deferred: %+v, %v, attempts=%d", after, err, len(*seen))
	}
	stored, ok, err := db.GetCompaction(ctx, conv.ID)
	if err != nil || !ok || stored.CoveredUntil != history[0].ID {
		t.Fatalf("failed refresh overwrote the saved summary: %+v, %v", stored, err)
	}
}

func TestContextPreservesUnsupportedSummaryAndUsesBoundedHistory(t *testing.T) {
	rt, db, prompts := newCompactionRuntime(t, "A replacement summary")
	ctx := t.Context()
	conv, err := db.CreateConversation(ctx, "Workshop", "")
	if err != nil {
		t.Fatal(err)
	}
	history := bigHistory(t, db, conv.ID, 2, 56_000)
	futureVersion := store.CurrentCompactionFormat + 1
	if _, err := db.ExecContext(ctx, `
		INSERT INTO compaction (conversation_id, summary, covered_until, message_count, updated_at, format_version)
		VALUES (?, 'A summary from a newer app', ?, 1, 1, ?)`, conv.ID, history[0].ID, futureVersion); err != nil {
		t.Fatal(err)
	}

	messages, notice, err := rt.prepareChatContext(ctx, rt.testSummaryClient(), conv.ID, "Summarize the workshop decisions.", nil, "", 180_000, false)
	if err != nil {
		t.Fatal(err)
	}
	if notice.SummaryRefresh != summaryFormatIncompatible || notice.CompactedMessages != 0 || notice.SummaryThrough != "" || notice.OmittedMessages == 0 {
		t.Fatalf("unsupported summary was reported inaccurately: %+v", notice)
	}
	for _, message := range messages {
		if strings.Contains(message.Content, "A summary from a newer app") {
			t.Fatal("unsupported summary entered the request")
		}
	}
	if len(*prompts) != 0 {
		t.Fatalf("unsupported summary caused %d new summary requests", len(*prompts))
	}
	saved, ok, err := db.GetCompaction(ctx, conv.ID)
	if err != nil || !ok || saved.FormatVersion != futureVersion || saved.Summary != "A summary from a newer app" {
		t.Fatalf("unsupported summary changed: %+v, found %t, error %v", saved, ok, err)
	}
	rows, err := db.ListMessages(ctx, conv.ID)
	if err != nil || len(rows) != len(history) {
		t.Fatalf("history was truncated in storage: %d messages, error %v", len(rows), err)
	}
}

func TestCompactionFitsSmallBudgetWithoutBlockingTheTurn(t *testing.T) {
	rt, db, prompts := newCompactionRuntime(t, strings.Repeat("Workshop notes and decisions. ", 55))
	ctx := t.Context()
	conv, err := db.CreateConversation(ctx, "Workshop", "")
	if err != nil {
		t.Fatal(err)
	}
	history := bigHistory(t, db, conv.ID, 1, 56_000)
	prompt := "Check the meeting agenda using the supplied notes."
	var baseline ContextUsage
	options := rt.contextOptions(conv.ID)
	options.Usage = &baseline
	tools := rt.turnToolsFiltered(ctx)
	if _, err := buildContextWithHistory(ctx, db, conv.ID, prompt, nil, tools, options, nil, ""); err != nil {
		t.Fatal(err)
	}
	budget := baseline.EstimatedTokens + 64

	messages, usage, err := rt.prepareChatContext(ctx, rt.testSummaryClient(), conv.ID, prompt, nil, "", budget, false)
	if err != nil {
		t.Fatalf("optional summary blocked a prompt that fits: %v", err)
	}
	if len(*prompts) != 1 {
		t.Fatalf("compaction made %d summary requests, want 1", len(*prompts))
	}
	if estimated := estimateContextTokens(compactionRequestMessages((*prompts)[0]), nil); estimated > budget {
		t.Fatalf("summary request uses %d estimated tokens, budget %d", estimated, budget)
	}
	if usage.CompactedMessages != 0 || usage.SummaryThrough != "" || usage.OmittedMessages != 1 ||
		usage.SummaryRefresh != summaryBudgetSkipped || usage.EstimatedTokens > budget {
		t.Fatalf("unexpected context usage: %+v", usage)
	}
	if messages[len(messages)-1].Content != prompt || messages[len(messages)-2].Content != history[1].Content {
		t.Fatal("the request lost the current prompt or the most recent message")
	}
	_, next, err := rt.prepareChatContext(ctx, rt.testSummaryClient(), conv.ID, prompt, nil, "", budget, false)
	if err != nil || len(*prompts) != 1 || next.SummaryRefresh != summaryBudgetSkipped {
		t.Fatalf("the saved summary caused another refresh with the same budget: %+v, calls %d, error %v", next, len(*prompts), err)
	}
}

// TestAttachmentKindsAgreeAcrossRequestNoticeAndReceipt: satu pesan dengan
// tiga jenis lampiran (excerpt disertakan, referensi saja, gambar yang
// dipilih Send image). Tiga tampilan harus sepakat: isi request yang
// diterima provider, tanda terima di notice chat:context, dan input yang
// tersimpan pada pesan saat dibuka ulang.
func TestAttachmentKindsAgreeAcrossRequestNoticeAndReceipt(t *testing.T) {
	rt, db, _ := newCompactionRuntime(t, "")
	ctx := t.Context()
	conv, err := db.CreateConversation(ctx, "Attachments", "")
	if err != nil {
		t.Fatal(err)
	}
	excerptText := "CONFIRMED DECISION: ship on Friday."
	image := writeTestImage(t, "figure.png")
	image.ID = "figure"
	image.SHA256 = fmt.Sprintf("%x", sha256.Sum256(tinyPNG))
	// A reference-only file still travels as an attachment record so the
	// model can name it for file tools; its contents are never in the body.
	reference := store.Attachment{
		ID: "outline", Filename: "outline.pdf", Path: filepath.Join(t.TempDir(), "outline.pdf"),
		Kind: "sample", SizeBytes: 4096,
	}
	attachments := []store.Attachment{reference, image}
	// An approved image input records the fingerprint checked on retry.
	current := store.Message{
		ID: ulidish(1), ConversationID: conv.ID, Role: "user", Content: "Use the attached notes.",
		Inputs: []store.MessageInput{
			{ID: "notes", Name: "notes.md", Kind: "excerpt", Text: excerptText},
			{ID: "outline", Name: "outline.pdf", Kind: "reference"},
			{ID: "figure", Name: "figure.png", Kind: "image"},
		},
	}
	if err := db.InsertMessage(ctx, current); err != nil {
		t.Fatal(err)
	}

	msgs, notice, err := rt.prepareChatContext(ctx, rt.testSummaryClient(), conv.ID, current.Content, attachments, current.ID, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	last := msgs[len(msgs)-1]

	// 1. Isi request: excerpt sebagai teks, gambar sebagai part gambar,
	//    referensi hanya nama — isinya tidak pernah dikirim.
	if !strings.Contains(last.Content, excerptText) {
		t.Fatal("approved excerpt was missing from the request body")
	}
	if len(last.Images) != 1 || !strings.HasPrefix(last.Images[0], "data:image/png;base64,") {
		t.Fatalf("selected image was not sent as an image part: %d images", len(last.Images))
	}
	if !strings.Contains(last.Content, `attached file "outline.pdf"`) {
		t.Fatal("reference-only attachment was not introduced to the model by filename")
	}

	// 2. Tanda terima di notice cocok dengan request, satu baris per input.
	byKind := map[string]ContextInputReceipt{}
	for _, receipt := range notice.CurrentInputs {
		byKind[receipt.Name] = receipt
	}
	if got := byKind["notes.md"]; got.Kind != "excerpt" || got.Bytes != len(excerptText) || got.Truncated {
		t.Fatalf("excerpt receipt = %+v, want %d untruncated bytes", got, len(excerptText))
	}
	if got := byKind["outline.pdf"]; got.Kind != "reference" || got.Bytes != 0 {
		t.Fatalf("reference receipt = %+v, want a reference with no bytes", got)
	}
	if got := byKind["figure.png"]; got.Kind != "image" {
		t.Fatalf("image receipt = %+v, want the selected image to be reported as included", got)
	}
	if len(notice.CurrentInputs) != 3 {
		t.Fatalf("notice lists %d receipts, want 3", len(notice.CurrentInputs))
	}

	// 3. Saat pesan dibuka ulang, input tersimpan tetap sama dan tidak
	//    membawa isi gambar maupun isi file referensi.
	reopened, err := db.ListMessages(ctx, conv.ID)
	if err != nil || len(reopened) != 1 || len(reopened[0].Inputs) != 3 {
		t.Fatalf("reopened message lost its inputs: %+v, %v", reopened, err)
	}
	for _, input := range reopened[0].Inputs {
		switch input.Kind {
		case "excerpt":
			if input.Text != excerptText {
				t.Fatalf("saved excerpt changed: %q", input.Text)
			}
		case "reference", "image":
			if input.Text != "" {
				t.Fatalf("%s input stored unexpected text %q", input.Kind, input.Text)
			}
		}
	}

	// 4. Giliran berikutnya tidak mengirim ulang gambar: hanya referensi.
	next := store.Message{ID: ulidish(2), ConversationID: conv.ID, Role: "user", Content: "And now?"}
	if err := db.InsertMessage(ctx, next); err != nil {
		t.Fatal(err)
	}
	msgs2, notice2, err := rt.prepareChatContext(ctx, rt.testSummaryClient(), conv.ID, next.Content, attachments, next.ID, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs2[len(msgs2)-1].Images) != 0 {
		t.Fatal("a previously attached image was re-sent as image bytes in a later turn")
	}
	// A re-sent image renders as `attached image "figure.png" (N bytes)` with
	// the REAL numeric size. Match that rendered form exactly, so the check
	// can actually fail; a literal "%d" placeholder never matches anything.
	sentImage := fmt.Sprintf("attached image %q (%d bytes)", "figure.png", len(tinyPNG))
	byReference := fmt.Sprintf("previously attached image %q is available by reference", "figure.png")
	sawReference := false
	for _, m := range msgs2 {
		if strings.Contains(m.Content, sentImage) {
			t.Fatalf("image was re-introduced as a sent image in a later turn: %s", sentImage)
		}
		if strings.Contains(m.Content, byReference) {
			sawReference = true
		}
	}
	if !sawReference {
		t.Fatal("earlier image was not offered by reference in the later turn")
	}
	for _, receipt := range notice2.CurrentInputs {
		if receipt.Kind == "image" {
			t.Fatalf("later turn reported an image as included: %+v", receipt)
		}
	}
}
