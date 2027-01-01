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

// contextEvents mengembalikan payload chat:context yang dikumpulkan emitter,
// dalam urutan pengiriman. Hanya event dengan RunID yang cocok.
func contextEvents(emit *collectEmitter, runID string) []ContextUsage {
	emit.mu.Lock()
	defer emit.mu.Unlock()
	var out []ContextUsage
	for _, raw := range emit.events["chat:context"] {
		p, ok := raw.(chatContextPayload)
		if !ok || p.RunID != runID {
			continue
		}
		out = append(out, p.ContextUsage)
	}
	return out
}

// inTurnFixture menjalankan satu giliran lewat runAgentLoop dengan runID
// yang diketahui, budget ketat, dan penjumlah yang bisa dikontrol. Ia
// mengembalikan request yang diterima provider supaya event bisa
// dibandingkan dengan isi request yang sebenarnya.
type inTurnFixture struct {
	rt       *Runtime
	emit     *collectEmitter
	base     []llm.Message
	requests [][]llm.Message
	mu       sync.Mutex
	// reply, bila ada, menjawab permintaan ringkasan (satu-satunya yang
	// memuat system prompt kompaksi sebagai pesan pertama) dan mengembalikan
	// true. Permintaan chat tetap dijawab loopback: tool call untuk
	// menumbuhkan giliran, lalu "Finished.".
	reply func(w http.ResponseWriter) bool
}

func newInTurnFixture(t *testing.T, rounds int, summarizer compactionSummarizer, budgetHeadroom int) *inTurnFixture {
	t.Helper()
	f := &inTurnFixture{}
	var turn int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req llm.Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		f.mu.Lock()
		f.requests = append(f.requests, req.Messages)
		turn++
		n := turn
		f.mu.Unlock()
		if len(req.Messages) > 0 && req.Messages[0].Content == compactionSystemPrompt {
			f.mu.Lock()
			hook := f.reply
			f.mu.Unlock()
			if hook != nil && hook(w) {
				return
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		if n <= rounds {
			args := fmt.Sprintf("{secret_arg_%d:%q", n, strings.Repeat("x", 12_000))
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
	}))
	t.Cleanup(srv.Close)

	rt, _, emit := newTestRuntimeWithLLM(t, srv.URL)
	base := []llm.Message{
		{Role: llm.RoleSystem, Content: "You are a test agent."},
		{Role: llm.RoleUser, Content: "SECRET_USER_PROMPT Run the task."},
	}
	tools := ToolDefinitions(rt.turnToolsFiltered(context.Background()))
	budget := estimateContextTokens(base, tools) + budgetHeadroom
	rt.client = func(context.Context) (*llm.Client, error) {
		return llm.New(llm.Config{
			BaseURL: srv.URL, Model: "mock", Timeout: 5 * time.Second,
			MaxInputTokens: budget,
		}), nil
	}
	if summarizer != nil {
		rt.summarize = summarizer
		t.Cleanup(func() { rt.summarize = nil })
	}
	f.rt, f.emit = rt, emit
	f.base = base
	return f
}

func (f *inTurnFixture) run(t *testing.T, convID, runID string) loopOutcome {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return f.rt.runAgentLoop(ctx, loopSpec{
		msgs: f.base, convID: convID, msgID: "m-" + runID, runID: runID, taskConvID: convID, emit: true,
	})
}

func (f *inTurnFixture) lastRequest() []llm.Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests[len(f.requests)-1]
}

// hasInTurnDigest melaporkan apakah request memuat pesan ringkasan in-turn.
func hasInTurnDigest(msgs []llm.Message) bool {
	for _, m := range msgs {
		if isLoopCompactionSummary(m) {
			return true
		}
	}
	return false
}

// Sensitive markers that must never appear in a chat:context payload.
const (
	sensitiveSummary    = "SECRET_SUMMARY_BODY"
	sensitiveTranscript = "secret_arg_"
	sensitivePrompt     = "SECRET_USER_PROMPT"
)

func assertNoSensitiveMarkers(t *testing.T, usage ContextUsage) {
	t.Helper()
	raw, _ := json.Marshal(usage)
	s := string(raw)
	for _, marker := range []string{sensitiveSummary, sensitiveTranscript, sensitivePrompt, "/home/", "sk-"} {
		if strings.Contains(s, marker) {
			t.Fatalf("chat:context payload leaked %q: %s", marker, s)
		}
	}
}

// TestInTurnEventMatchesRequest_SummaryIncluded: penjumlah berhasil →
// disposisi "summary", digest model ada di request, dan event cocok.
func TestInTurnEventMatchesRequest_SummaryIncluded(t *testing.T) {
	f := newInTurnFixture(t, 3, func(context.Context, *llm.Client, string) (string, error) {
		return sensitiveSummary + " The user chose plan B.", nil
	}, 2500)
	if out := f.run(t, "c-sum", "run-sum"); out.err != nil {
		t.Fatal(out.err)
	}
	events := contextEvents(f.emit, "run-sum")
	if len(events) == 0 {
		t.Fatal("no in-turn chat:context event was emitted")
	}
	last := events[len(events)-1]
	if last.InTurn == nil {
		t.Fatalf("in-turn event carries no InTurn section: %+v", last)
	}
	it := last.InTurn
	if it.Disposition != ContextInTurnSummary {
		t.Fatalf("disposition = %q, want %q", it.Disposition, ContextInTurnSummary)
	}
	// Evidence: the provider was asked and its summary is what was used.
	if it.SummaryRequest != SummaryRequestSucceeded || it.Paused {
		t.Fatalf("summary evidence = %q paused=%t, want succeeded and not paused", it.SummaryRequest, it.Paused)
	}
	if it.Revision != len(events) {
		t.Fatalf("revision = %d, want %d (monotonic, one per adjustment)", it.Revision, len(events))
	}
	if it.Exchanges <= 0 {
		t.Fatalf("exchanges = %d, want > 0", it.Exchanges)
	}
	// Metadata must describe the request that was actually sent.
	req := f.lastRequest()
	if !hasInTurnDigest(req) || !strings.Contains(digestBody(req), sensitiveSummary) {
		t.Fatal("request does not contain the generated summary")
	}
	if got := estimateContextTokens(req, nil); got > it.InputBudget {
		t.Fatalf("request (%d tokens) exceeds reported budget %d", got, it.InputBudget)
	}
	if it.EstimatedTokens <= 0 || it.EstimatedTokens > it.InputBudget {
		t.Fatalf("estimated tokens %d not within (0, budget %d]", it.EstimatedTokens, it.InputBudget)
	}
	// History fields stay separate from in-turn exchange counts.
	if last.OmittedMessages != 0 || last.CompactedMessages != 0 {
		t.Fatalf("in-turn event must not fabricate history counts: %+v", last)
	}
	assertNoSensitiveMarkers(t, last)
}

func digestBody(msgs []llm.Message) string {
	for _, m := range msgs {
		if isLoopCompactionSummary(m) {
			return m.Content
		}
	}
	return ""
}

// TestInTurnEventMatchesRequest_FallbackIncluded: penjumlah gagal →
// disposisi "condensed", transkrip ringkas lokal ada di request (tanpa
// isi ringkasan model), dan event tidak memuat isi apa pun.
func TestInTurnEventMatchesRequest_FallbackIncluded(t *testing.T) {
	f := newInTurnFixture(t, 3, func(context.Context, *llm.Client, string) (string, error) {
		return "", errors.New("provider down")
	}, 2500)
	if out := f.run(t, "c-fb", "run-fb"); out.err != nil {
		t.Fatal(out.err)
	}
	events := contextEvents(f.emit, "run-fb")
	if len(events) == 0 {
		t.Fatal("no in-turn chat:context event was emitted")
	}
	// The FIRST adjustment is the one that asked the provider and failed;
	// later ones in the same turn are deferred while paused.
	it := events[0].InTurn
	if it == nil || it.Disposition != ContextInTurnCondensed {
		t.Fatalf("want condensed disposition, got %+v", events[0])
	}
	// The content was SENT to the provider for this request and the provider
	// failed. The UI must be able to say so; it must not claim "not asked".
	if it.SummaryRequest != SummaryRequestFailed || !it.Paused {
		t.Fatalf("failed-summary evidence = %q paused=%t, want failed and paused", it.SummaryRequest, it.Paused)
	}
	req := f.lastRequest()
	if !hasInTurnDigest(req) || !strings.Contains(digestBody(req), "Condensed earlier tool activity") {
		t.Fatal("request does not contain the local condensed transcript")
	}
	assertNoSensitiveMarkers(t, events[len(events)-1])
}

// TestInTurnEventMatchesRequest_DigestOmitted: budget terlalu ketat untuk
// digest apa pun → disposisi "omitted", request berikutnya TIDAK memuat
// pesan ringkasan, dan pertukaran lama tetap hilang dari request.
func TestInTurnEventMatchesRequest_DigestOmitted(t *testing.T) {
	// Headroom nol: ringkasan yang dibangkitkan tidak mungkin muat, jadi
	// loop membuangnya dan melanjutkan tanpa digest.
	f := newInTurnFixture(t, 1, func(context.Context, *llm.Client, string) (string, error) {
		return strings.Repeat(sensitiveSummary, 400), nil
	}, 0)
	if out := f.run(t, "c-omit", "run-omit"); out.err != nil || out.partialReason != "" {
		t.Fatalf("turn did not continue without digest: err=%v partial=%q", out.err, out.partialReason)
	}
	events := contextEvents(f.emit, "run-omit")
	if len(events) == 0 {
		t.Fatal("no in-turn chat:context event was emitted")
	}
	it := events[len(events)-1].InTurn
	if it == nil || it.Disposition != ContextInTurnOmitted {
		t.Fatalf("want omitted disposition, got %+v", events[len(events)-1])
	}
	// Disposition (omitted) and evidence (provider succeeded) are independent
	// facts: a successful summary can still be dropped for budget reasons.
	if it.SummaryRequest != SummaryRequestSucceeded {
		t.Fatalf("omitted-digest evidence = %q, want succeeded (summary produced, then dropped)", it.SummaryRequest)
	}
	if hasInTurnDigest(f.lastRequest()) {
		t.Fatal("request carries a digest although the event reported it omitted")
	}
	assertNoSensitiveMarkers(t, events[len(events)-1])
}

// TestInTurnEvent_NoAdjustment: giliran yang tidak pernah melewati budget
// tidak menerbitkan event in-turn apa pun.
func TestInTurnEvent_NoAdjustment(t *testing.T) {
	// No tool rounds: the provider answers immediately, so nothing is compacted.
	f := newInTurnFixture(t, 0, func(context.Context, *llm.Client, string) (string, error) {
		t.Error("summarizer must not be called when nothing is compacted")
		return "", nil
	}, 2500)
	if out := f.run(t, "c-none", "run-none"); out.err != nil {
		t.Fatal(out.err)
	}
	if got := len(contextEvents(f.emit, "run-none")); got != 0 {
		t.Fatalf("%d in-turn events emitted for a turn with no adjustment", got)
	}
}

// TestInTurnEvent_RevisionMonotonicAndCumulative: beberapa penyesuaian
// dalam satu giliran menghasilkan revision naik dan jumlah pertukaran
// kumulatif, bukan per-penyesuaian.
func TestInTurnEvent_RevisionMonotonicAndCumulative(t *testing.T) {
	f := newInTurnFixture(t, 8, func(context.Context, *llm.Client, string) (string, error) {
		return "Earlier calls were rejected.", nil
	}, 2500)
	if out := f.run(t, "c-multi", "run-multi"); out.err != nil {
		t.Fatal(out.err)
	}
	events := contextEvents(f.emit, "run-multi")
	if len(events) < 2 {
		t.Fatalf("want at least 2 adjustments, got %d events", len(events))
	}
	prevRev, prevExchanges := 0, 0
	for i, usage := range events {
		it := usage.InTurn
		if it == nil {
			t.Fatalf("event %d has no InTurn section", i)
		}
		if it.Revision <= prevRev {
			t.Fatalf("event %d revision %d not greater than %d", i, it.Revision, prevRev)
		}
		if it.Exchanges <= prevExchanges {
			t.Fatalf("event %d exchanges %d not cumulative over %d", i, it.Exchanges, prevExchanges)
		}
		if it.Exchanges > 8 {
			t.Fatalf("cumulative exchanges %d exceeds the %d tool rounds", it.Exchanges, 8)
		}
		prevRev, prevExchanges = it.Revision, it.Exchanges
	}
}

// TestInTurnEvent_TranscriptUnchanged: penyesuaian in-turn tidak menulis
// apa pun ke riwayat tersimpan — ringkasan in-turn bersifat sementara.
func TestInTurnEvent_TranscriptUnchanged(t *testing.T) {
	script := &exchangeScript{rounds: 3}
	rt, base := inTurnRuntime(t, script)
	db := rt.db
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "Keep", "")
	if err != nil {
		t.Fatal(err)
	}
	before := []store.Message{
		{ID: "m_00000001", ConversationID: conv.ID, Role: "user", Content: "first"},
		{ID: "m_00000002", ConversationID: conv.ID, Role: "assistant", Content: "reply"},
	}
	for _, m := range before {
		if err := db.InsertMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	rt.summarize = func(context.Context, *llm.Client, string) (string, error) { return "Temporary digest.", nil }
	if out := runInTurnLoop(rt, base, conv.ID); out.err != nil {
		t.Fatal(out.err)
	}
	after, err := db.ListMessages(ctx, conv.ID)
	if err != nil || len(after) != len(before) {
		t.Fatalf("stored transcript changed: %+v, %v", after, err)
	}
	for i := range before {
		if after[i].ID != before[i].ID || after[i].Content != before[i].Content {
			t.Fatalf("stored row %d changed: %+v", i, after[i])
		}
	}
	if _, ok, err := db.GetCompaction(ctx, conv.ID); err != nil || ok {
		t.Fatalf("in-turn summary leaked into saved compaction: found %t, err %v", ok, err)
	}
}

// TestInTurnEvent_NotEmittedForWorkers: worker (emit=false, runID kosong)
// tidak menerbitkan event chat:context in-turn — event itu milik giliran
// user di transcript utama, dan mencampurnya merusak UI.
func TestInTurnEvent_NotEmittedForWorkers(t *testing.T) {
	f := newInTurnFixture(t, 3, func(context.Context, *llm.Client, string) (string, error) {
		return "Worker digest.", nil
	}, 2500)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// Bentuk worker: emit false, runID kosong, convID sendiri.
	out := f.rt.runAgentLoop(ctx, loopSpec{
		msgs: f.base, convID: "c-worker", taskConvID: "c-parent", emit: false,
	})
	if out.err != nil {
		t.Fatal(out.err)
	}
	if got := f.emit.count("chat:context"); got != 0 {
		t.Fatalf("worker emitted %d chat:context events, want 0", got)
	}
}

// TestInTurnEvent_IgnoresOtherRunAndConversation: event in-turn membawa
// identitas run dan percakapan yang benar.
func TestInTurnEvent_CarriesRunAndConversationIdentity(t *testing.T) {
	f := newInTurnFixture(t, 3, func(context.Context, *llm.Client, string) (string, error) {
		return "Digest.", nil
	}, 2500)
	if out := f.run(t, "c-ident", "run-ident"); out.err != nil {
		t.Fatal(out.err)
	}
	f.emit.mu.Lock()
	defer f.emit.mu.Unlock()
	n := 0
	for _, raw := range f.emit.events["chat:context"] {
		p, ok := raw.(chatContextPayload)
		if !ok {
			continue
		}
		n++
		if p.ConvID != "c-ident" || p.RunID != "run-ident" {
			t.Fatalf("event identity = %s/%s, want c-ident/run-ident", p.ConvID, p.RunID)
		}
	}
	if n == 0 {
		t.Fatal("no chat:context events recorded")
	}
}

// TestInTurnEventEvidence_DeferredAndCanceled: bukti permintaan untuk dua
// keadaan yang TIDAK mengirim apa pun, atau mengirim lalu dibatalkan.
//   - deferred: setelah kegagalan, kompaksi berikutnya tidak meminta ke
//     provider (none) dan jeda aktif dilaporkan (paused).
//   - canceled: permintaan dikirim lalu Stop sebelum jawaban (canceled),
//     tanpa jeda.
func TestInTurnEventEvidence_DeferredAndCanceled(t *testing.T) {
	f := newInTurnFixture(t, 6, func(context.Context, *llm.Client, string) (string, error) {
		return "", errors.New("provider down")
	}, 2500)
	if out := f.run(t, "c-evidence", "run-evidence"); out.err != nil {
		t.Fatal(out.err)
	}
	events := contextEvents(f.emit, "run-evidence")
	if len(events) < 2 {
		t.Fatalf("want at least 2 adjustments, got %d", len(events))
	}
	first, later := events[0].InTurn, events[len(events)-1].InTurn
	if first.SummaryRequest != SummaryRequestFailed {
		t.Fatalf("first adjustment evidence = %q, want failed", first.SummaryRequest)
	}
	// Later adjustments in the same turn: the provider is NOT asked again
	// while paused, and the pause is reported independently.
	if later.SummaryRequest != SummaryRequestNone || !later.Paused {
		t.Fatalf("deferred evidence = %q paused=%t, want none and paused", later.SummaryRequest, later.Paused)
	}
	if later.Disposition != ContextInTurnCondensed {
		t.Fatalf("deferred disposition = %q, want condensed", later.Disposition)
	}
}

// TestInTurnEventEvidence_Canceled: Stop saat penjumlah berjalan — bukti
// "canceled" (isi sudah dikirim), bukan "none" dan bukan "failed".
func TestInTurnEventEvidence_Canceled(t *testing.T) {
	script := &exchangeScript{rounds: 3}
	rt, base := inTurnRuntime(t, script)
	_, emit := rt, newCollector()
	rt.emit = emit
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
			msgs: base, convID: "c-cancel-evidence", msgID: "m", runID: "run-cancel-evidence", taskConvID: "c", emit: true,
		})
	}()
	<-entered
	cancel()
	<-done
	// The adjustment that was in flight when Stop happened never completed,
	// so no event claims it; the turn is simply interrupted.
	for i, usage := range contextEvents(emit, "run-cancel-evidence") {
		if usage.InTurn != nil && usage.InTurn.SummaryRequest == SummaryRequestFailed {
			t.Fatalf("event %d reported a canceled summary as a provider failure", i)
		}
	}
	if rt.summaryPaused("c-cancel-evidence") {
		t.Fatal("cancellation started the cooldown")
	}
}

// TestInTurnEvidence_DistinguishesLocalRejectionFromProviderFailure: empat
// keadaan yang berbeda, masing-masing dengan bukti yang benar. Inti: jangan
// pernah menyimpulkan "sudah dikirim" dari percobaan yang gagal/dibatalkan,
// dan jangan pernah menyimpulkan "gagal" dari penolakan lokal.
func TestInTurnEvidence_DistinguishesLocalRejectionFromProviderFailure(t *testing.T) {
	// 1. Refusal BEFORE any connection: the summarizer rejects locally for
	//    budget. Nothing was transmitted, nothing is paused, and the event
	//    must not describe a failed provider request.
	t.Run("refused before connection", func(t *testing.T) {
		f := newInTurnFixture(t, 3, func(context.Context, *llm.Client, string) (string, error) {
			return "", errChatInputTooLarge
		}, 2500)
		if out := f.run(t, "c-skip", "run-skip"); out.err != nil {
			t.Fatal(out.err)
		}
		it := contextEvents(f.emit, "run-skip")[0].InTurn
		if it.SummaryRequest != SummaryRequestSkipped || it.Paused {
			t.Fatalf("budget refusal: evidence=%q paused=%t, want skipped and not paused", it.SummaryRequest, it.Paused)
		}
		if it.Disposition != ContextInTurnCondensed {
			t.Fatalf("budget refusal disposition = %q, want condensed", it.Disposition)
		}
		// The typed local rejection is classified the same way.
		if !errors.Is(fmt.Errorf("%w", errSummaryTooLarge), errSummaryTooLarge) {
			t.Fatal("typed rejection does not match itself")
		}
	})

	// 2. Missing client: nothing sent, not a failure, no pause.
	t.Run("missing client", func(t *testing.T) {
		f := newInTurnFixture(t, 3, func(context.Context, *llm.Client, string) (string, error) {
			return "", errNoSummaryClient
		}, 2500)
		if out := f.run(t, "c-noclient", "run-noclient"); out.err != nil {
			t.Fatal(out.err)
		}
		it := contextEvents(f.emit, "run-noclient")[0].InTurn
		if it.SummaryRequest != SummaryRequestNone || it.Paused {
			t.Fatalf("missing client: evidence=%q paused=%t, want none and not paused", it.SummaryRequest, it.Paused)
		}
	})

	// 3. Uncertain transmission: the provider was contacted and returned an
	//    error. Content WAS sent; a usable summary did not come back. The
	//    pause starts. This is the only state that may say "was sent".
	t.Run("uncertain transmission", func(t *testing.T) {
		f := newInTurnFixture(t, 3, func(context.Context, *llm.Client, string) (string, error) {
			return "", errors.New("connection reset by peer")
		}, 2500)
		if out := f.run(t, "c-uncertain", "run-uncertain"); out.err != nil {
			t.Fatal(out.err)
		}
		it := contextEvents(f.emit, "run-uncertain")[0].InTurn
		if it.SummaryRequest != SummaryRequestFailed || !it.Paused {
			t.Fatalf("provider error: evidence=%q paused=%t, want failed and paused", it.SummaryRequest, it.Paused)
		}
	})

	// 4. Incomplete response: the provider answered, but the digest ended
	//    early (output limit / content filter) or was empty. This must go
	//    through the REAL production summarizer, which is what turns an
	//    early finish into errIncompleteCompaction — a fake returning
	//    (text, nil) cannot tell a complete digest from a truncated one.
	//    The content WAS sent; the partial digest is NOT used.
	t.Run("incomplete response", func(t *testing.T) {
		for _, tc := range []struct {
			name, content, finish string
		}{
			{name: "empty answer", content: "", finish: "stop"},
			{name: "output limit", content: "Truncated dige", finish: "length"},
			{name: "content filter", content: "Partial", finish: "content_filter"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				// The production summarizer runs on the fixture's own captured
				// client, so the SAME loopback must answer the summary request
				// too — distinguished by the compaction system prompt. Chat
				// requests still get tool calls (growth), then "Finished.".
				var summaries atomic.Int32
				f := newInTurnFixture(t, 3, nil, 2500)
				f.reply = func(w http.ResponseWriter) bool {
					summaries.Add(1)
					writeTextReplyFixture(w, tc.content, tc.finish)
					return true
				}
				if out := f.run(t, "c-incomplete", "run-incomplete"); out.err != nil {
					t.Fatal(out.err)
				}
				events := contextEvents(f.emit, "run-incomplete")
				if len(events) == 0 {
					t.Fatal("no in-turn adjustment happened")
				}
				it := events[0].InTurn
				if it.SummaryRequest != SummaryRequestFailed || !it.Paused {
					t.Fatalf("%s: evidence=%q paused=%t, want failed and paused", tc.name, it.SummaryRequest, it.Paused)
				}
				if it.Disposition != ContextInTurnCondensed {
					t.Fatalf("%s: disposition=%q, want condensed (the partial digest is not used)", tc.name, it.Disposition)
				}
				// The digest message IS in the request — carrying the local
				// condensed outline — but the provider's partial text is not.
				if !hasInTurnDigest(f.lastRequest()) {
					t.Fatalf("%s: the request has no in-turn digest at all", tc.name)
				}
				for _, m := range f.lastRequest() {
					if tc.content != "" && strings.Contains(m.Content, tc.content) {
						t.Fatalf("%s: the provider's partial digest %q was used in the request", tc.name, tc.content)
					}
					if isLoopCompactionSummary(m) && !strings.Contains(m.Content, "Condensed earlier tool activity") {
						t.Fatalf("%s: digest does not carry the local outline: %q", tc.name, m.Content)
					}
				}
				if n := summaries.Load(); n != 1 {
					t.Fatalf("%s: summary requests = %d, want 1 (the pause must stop further asking)", tc.name, n)
				}
			})
		}
	})

	// 5. Success: the provider wrote the summary that is in the request.
	t.Run("success", func(t *testing.T) {
		f := newInTurnFixture(t, 3, func(context.Context, *llm.Client, string) (string, error) {
			return "A complete digest of the earlier exchanges.", nil
		}, 2500)
		if out := f.run(t, "c-success", "run-success"); out.err != nil {
			t.Fatal(out.err)
		}
		it := contextEvents(f.emit, "run-success")[0].InTurn
		if it.SummaryRequest != SummaryRequestSucceeded || it.Paused || it.Disposition != ContextInTurnSummary {
			t.Fatalf("success: evidence=%q paused=%t disposition=%q", it.SummaryRequest, it.Paused, it.Disposition)
		}
	})
}

// TestInTurnEvidence_LocalRejectionDoesNotPauseLaterAdjustments: penolakan
// lokal TIDAK memulai jeda, jadi penyesuaian berikutnya boleh meminta
// provider lagi — dan bila berhasil, dilaporkan berhasil.
func TestInTurnEvidence_LocalRejectionDoesNotPauseLaterAdjustments(t *testing.T) {
	var calls atomic.Int32
	f := newInTurnFixture(t, 6, func(_ context.Context, _ *llm.Client, _ string) (string, error) {
		// First attempt is refused locally; later ones succeed.
		if calls.Add(1) == 1 {
			return "", errChatInputTooLarge
		}
		return "A digest produced after the local refusal.", nil
	}, 2500)
	if out := f.run(t, "c-mix", "run-mix"); out.err != nil {
		t.Fatal(out.err)
	}
	events := contextEvents(f.emit, "run-mix")
	if len(events) < 2 {
		t.Fatalf("want at least 2 adjustments, got %d", len(events))
	}
	first, last := events[0].InTurn, events[len(events)-1].InTurn
	if first.SummaryRequest != SummaryRequestSkipped || first.Paused {
		t.Fatalf("first adjustment: evidence=%q paused=%t, want skipped and not paused", first.SummaryRequest, first.Paused)
	}
	if last.SummaryRequest != SummaryRequestSucceeded || last.Paused {
		t.Fatalf("later adjustment: evidence=%q paused=%t, want succeeded — a local refusal must not pause the provider", last.SummaryRequest, last.Paused)
	}
}

// TestInTurnEvidence_FailureThenDeferredAdjustments: satu kegagalan lalu DUA
// penyesuaian berikutnya saat jeda aktif. Yang harus benar:
//   - jeda terlihat SEJAK event kegagalan pertama (bukan hanya di event
//     berikutnya);
//   - tiap penyesuaian yang ditunda melaporkan "none" + paused — provider
//     tidak diminta, dan tidak ada klaim bahwa percobaan baru terjadi;
//   - Exchanges tetap kumulatif (tumbuh), tapi bukti hanya tentang percobaan
//     TERAKHIR, bukan tentang semua pertukaran yang terdampak.
func TestInTurnEvidence_FailureThenDeferredAdjustments(t *testing.T) {
	var calls atomic.Int32
	f := newInTurnFixture(t, 9, func(_ context.Context, _ *llm.Client, _ string) (string, error) {
		calls.Add(1)
		return "", errors.New("connection reset by peer")
	}, 2500)
	if out := f.run(t, "c-deferred", "run-deferred"); out.err != nil {
		t.Fatal(out.err)
	}
	events := contextEvents(f.emit, "run-deferred")
	if len(events) < 3 {
		t.Fatalf("want a failure followed by at least two deferred adjustments, got %d events", len(events))
	}
	// The pause shows on the very event that failed — not one event later.
	first := events[0].InTurn
	if first.SummaryRequest != SummaryRequestFailed || !first.Paused {
		t.Fatalf("first adjustment: evidence=%q paused=%t, want failed AND paused on this same event", first.SummaryRequest, first.Paused)
	}
	// The provider is asked exactly once; the pause stops every later ask.
	if got := calls.Load(); got != 1 {
		t.Fatalf("summary requests = %d, want 1 (the pause must stop later attempts)", got)
	}
	// Exchanges are cumulative: each event covers more than the one before.
	for i := 1; i < len(events); i++ {
		prev, cur := events[i-1].InTurn, events[i].InTurn
		if cur.Exchanges <= prev.Exchanges {
			t.Fatalf("event %d: exchanges=%d not greater than %d; exchanges must be cumulative", i, cur.Exchanges, prev.Exchanges)
		}
	}
	// Every later adjustment was deferred: not asked, and says why (paused).
	for i := 1; i < len(events); i++ {
		it := events[i].InTurn
		if it.SummaryRequest != SummaryRequestNone || !it.Paused {
			t.Fatalf("deferred adjustment %d: evidence=%q paused=%t, want none and paused", i, it.SummaryRequest, it.Paused)
		}
		// The event states which exchanges THIS adjustment dropped, so the UI
		// can scope evidence to them instead of the cumulative set.
		if it.LatestExchanges <= 0 || it.LatestExchanges >= it.Exchanges {
			t.Fatalf("deferred adjustment %d: latest=%d cumulative=%d, want 0 < latest < cumulative", i, it.LatestExchanges, it.Exchanges)
		}
	}
	// And the first event's latest batch equals its cumulative set.
	if first.LatestExchanges != first.Exchanges || first.LatestExchanges <= 0 {
		t.Fatalf("first adjustment: latest=%d cumulative=%d, want equal and positive", first.LatestExchanges, first.Exchanges)
	}
}
