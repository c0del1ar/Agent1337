package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"agent1337/internal/gateway"
	"agent1337/internal/llm"
	"agent1337/internal/providerapi"
	"agent1337/internal/store"
)

// loopbackProvider adalah satu provider sintetis yang mencatat setiap
// permintaan yang diterima, sehingga test bisa membuktikan permintaan
// TIDAK pernah sampai ke provider yang salah.
type loopbackProvider struct {
	name  string
	mu    sync.Mutex
	hits  []capturedRequest
	reply func(w http.ResponseWriter, n int)
	srv   *httptest.Server
}

type capturedRequest struct {
	auth      string
	apiKey    string
	body      string
	model     string
	isSummary bool
}

// newLoopbackProvider: jawaban default adalah teks final. reply opsional
// menggantikannya (mis. memainkan pertukaran tool).
func newLoopbackProvider(t *testing.T, name string, reply func(w http.ResponseWriter, n int)) *loopbackProvider {
	t.Helper()
	p := &loopbackProvider{name: name, reply: reply}
	p.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body := string(raw)
		var req struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal([]byte(body), &req)
		isSummary := false
		for _, m := range req.Messages {
			if strings.Contains(m.Content, "summarize the earlier history") {
				isSummary = true
			}
		}
		p.mu.Lock()
		p.hits = append(p.hits, capturedRequest{
			auth: r.Header.Get("Authorization"), apiKey: r.Header.Get("x-api-key"),
			body: body, model: req.Model, isSummary: isSummary,
		})
		k := len(p.hits)
		p.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		if isSummary {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"A digest of the earlier exchanges.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		} else if p.reply != nil {
			p.reply(w, k)
		} else {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Reply.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		}
		flusher.Flush()
	}))
	t.Cleanup(p.srv.Close)
	return p
}

func (p *loopbackProvider) url() string { return p.srv.URL }

func (p *loopbackProvider) summaryHits() []capturedRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []capturedRequest
	for _, h := range p.hits {
		if h.isSummary {
			out = append(out, h)
		}
	}
	return out
}

func (p *loopbackProvider) totalHits() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.hits)
}

func (p *loopbackProvider) chatHits() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, h := range p.hits {
		if !h.isSummary {
			n++
		}
	}
	return n
}

// hookResult is sent from an HTTP handler goroutine to the test goroutine.
// A buffered channel (not atomic.Value) is used because a successful callback
// carries a nil error, and atomic.Value.Store(nil) panics.
func hookResult(t *testing.T, results <-chan error, what string) {
	t.Helper()
	select {
	case err := <-results:
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("%s never ran", what)
	}
}

// activeCustomProvider returns the persisted active custom provider id.
func activeCustomProvider(t *testing.T, db *store.DB) string {
	t.Helper()
	v, _, err := db.GetSetting(context.Background(), "provider.custom_active")
	if err != nil {
		t.Fatal(err)
	}
	return strings.Trim(v, `"`)
}

// summaryBodyExcerpt mengembalikan cuplikan body permintaan ringkasan
// pertama, untuk pesan kegagalan saja.
func (p *loopbackProvider) summaryBodyExcerpt() string {
	hits := p.summaryHits()
	if len(hits) == 0 {
		return ""
	}
	return hits[0].body
}

// activateCustomProvider menulis route custom aktif ke settings, dengan
// bentuk yang sama (camelCase) dengan yang ditulis UI. Protokol kosong
// berarti OpenAI-compatible; "anthropic" memilih Messages API.
func activateCustomProvider(t *testing.T, db *store.DB, id, name, baseURL, model, key, protocol string) {
	t.Helper()
	if err := activateCustomProviderErr(db, id, name, baseURL, model, key, protocol); err != nil {
		t.Fatal(err)
	}
}

// routeResolver menyelesaikan route dari settings dengan primitif providerapi
// yang SAMA dengan ClientFunc produksi (properti yang diuji: endpoint mana
// yang dipilih). Jendela konteks dijepit supaya giliran terpaksa mengompaksi
// di tengah jalan, seperti model kecil.
func routeResolver(db *store.DB, maxInput int) ClientFunc {
	return func(ctx context.Context) (*llm.Client, error) {
		settings, err := db.AllSettings(ctx)
		if err != nil {
			return nil, err
		}
		base, key, _, err := providerapi.EffectiveChatEndpointInfo(settings)
		if err != nil {
			return nil, err
		}
		cp, _ := providerapi.ActiveCustom(settings)
		return llm.New(llm.Config{BaseURL: base, APIKey: key, Model: cp.Model, MaxInputTokens: maxInput, Timeout: 5 * time.Second}), nil
	}
}

// switchingResolver menyelesaikan route seperti produksi, lalu — SETELAH
// client ditangkap dan SEBELUM penjumlah bisa menyelesaikan apa pun —
// mengganti route aktif ke provider B. Ini jendela yang tepat dieksploitasi
// mutasi "resolve ulang sebelum ringkasan": bila penjumlah menyelesaikan
// ulang client-nya sendiri, ia akan mendapat B, bukan A yang ditangkap.
// Perubahan dilakukan DI SINI, di goroutine tes, bukan di handler HTTP —
// jadi tidak ada t.Fatal dari goroutine server dan tidak ada state bersama
// yang tidak disinkronkan.
func switchingResolver(db *store.DB, maxInput int, b *loopbackProvider, switched *atomic.Int32) ClientFunc {
	inner := routeResolver(db, maxInput)
	return func(ctx context.Context) (*llm.Client, error) {
		c, err := inner(ctx) // resolves the ACTIVE route: A on the first turn
		if err != nil {
			return nil, err
		}
		if switched.Add(1) == 1 {
			// The turn now holds A. Flip the active route underneath it.
			if err := activateCustomProviderErr(db, "pb", "Provider B", b.url(), "model-b", "key-B-SECRET", ""); err != nil {
				return nil, err
			}
		}
		return c, nil
	}
}

// activateCustomProviderErr is activateCustomProvider without t.Fatal, for
// callers that do not run on the test goroutine.
func activateCustomProviderErr(db *store.DB, id, name, baseURL, model, key, protocol string) error {
	ctx := context.Background()
	customs, err := json.Marshal([]map[string]any{{
		"id": id, "name": name, "baseUrl": baseURL, "model": model, "apiKey": key, "protocol": protocol,
	}})
	if err != nil {
		return err
	}
	if err := db.SetSetting(ctx, "provider.custom", string(customs)); err != nil {
		return err
	}
	return db.SetSetting(ctx, "provider.custom_active", id)
}

// toolExchangeReply memainkan `rounds` pertukaran tool dengan argumen besar
// lalu jawaban final, sehingga loop terpaksa mengompaksi di tengah giliran.
func toolExchangeReply(rounds int) func(http.ResponseWriter, int) {
	return func(w http.ResponseWriter, n int) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		if n <= rounds {
			args := "{confidential_arg:" + strings.Repeat("x", 12_000) + "}"
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_%d","type":"function","function":{"name":"workspace_info","arguments":%q}}]},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n", n, args)
		} else {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Finished.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		}
		flusher.Flush()
	}
}

// TestSummaryRequestStaysOnCapturedRoute_F1: reproduksi F-01. Provider A
// melayani giliran (client ditangkap di awal giliran). Setelah respons
// pertama A, route aktif diganti ke Provider B. Ringkasan in-turn — yang
// memuat isi percakapan dari A — TIDAK boleh dikirim ke B.
func TestSummaryRequestStaysOnCapturedRoute_F1(t *testing.T) {
	var db *store.DB
	var b *loopbackProvider
	// The switch runs on the HTTP handler goroutine, where t.Fatal is not
	// allowed (it would Goexit the wrong goroutine). A buffered channel
	// carries the outcome; a nil error is a valid success value here unlike
	// in atomic.Value.
	hook := make(chan error, 1)
	var replies, firstReplies atomic.Int32
	a := newLoopbackProvider(t, "A", func(w http.ResponseWriter, n int) {
		// Setelah respons PERTAMA A, route aktif diganti ke B di bawah
		// giliran yang sedang berjalan — persis skenario reviewer.
		if n == 1 {
			hook <- activateCustomProviderErr(db, "pb", "Provider B", b.url(), "model-b", "key-B-SECRET", "")
		}
		toolExchangeReply(3)(w, n)
		replies.Add(1)
		if n == 1 {
			firstReplies.Add(1)
		}
	})
	b = newLoopbackProvider(t, "B", toolExchangeReply(3))

	rt, db_, _ := newTestRuntimeWithLLM(t, a.url())
	db = db_
	rt.client = routeResolver(db, 10_000)
	ctx := context.Background()
	if err := db.SetSetting(ctx, gateway.SettingToolDeny, `".*"`); err != nil {
		t.Fatal(err)
	}
	activateCustomProvider(t, db, "pa", "Provider A", a.url(), "model-a", "key-A-SECRET", "")
	conv, err := db.CreateConversation(ctx, "Private notes", "")
	if err != nil {
		t.Fatal(err)
	}
	const secret = "CONFIDENTIAL-DECISION-7"
	if err := rt.Send(ctx, conv.ID, "Work on "+secret, nil); err != nil {
		t.Fatal(err)
	}

	// The route really changed under the running turn (asserted here, on the
	// test goroutine, not from the handler).
	hookResult(t, hook, "switching the route mid-turn")
	// The switch really happened: active route is B even though the running
	// turn stays on captured A. A no-op callback fails here.
	if got := activeCustomProvider(t, db); got != "pb" {
		t.Fatalf("active provider after the hook = %q, want pb (the callback did not switch)", got)
	}
	// The first response completed without an unintended transport retry:
	// the n==1 reply finished once, every chat hit produced exactly one
	// completed reply, and the number of chat requests is the expected loop
	// count. A handler panic would abort the reply (and make the client
	// retry), which shows up as replies < chatHits or a higher chat count.
	if got := firstReplies.Load(); got != 1 {
		t.Fatalf("first response completed %d times, want 1", got)
	}
	if got, chat := replies.Load(), a.chatHits(); got != int32(chat) {
		t.Fatalf("handler completed %d replies for %d chat requests; a panic or failed response makes replies < chat", got, chat)
	}
	if got := a.chatHits(); got != 3 {
		t.Fatalf("A received %d chat requests, want 3 (two tool rounds + final); an unintended transport retry adds one", got)
	}
	if got := a.totalHits(); got != a.chatHits()+len(a.summaryHits()) {
		t.Fatalf("A received %d total requests but only %d chat + %d summary", got, a.chatHits(), len(a.summaryHits()))
	}
	// The summary was produced (so the scenario really summarised) and it
	// went to A — the route the conversation is on — never to B.
	if got := len(a.summaryHits()); got == 0 {
		t.Fatalf("fixture did not summarise: A total=%d B total=%d", a.totalHits(), b.totalHits())
	}
	if got := b.summaryHits(); len(got) > 0 {
		t.Fatalf("F-01 reproduced: %d summary request(s) reached Provider B after the route change; model=%q auth=%q excerpt=%.160s",
			len(got), got[0].model, got[0].auth, b.summaryBodyExcerpt())
	}
	if b.totalHits() != 0 {
		t.Fatalf("Provider B received %d request(s) during a turn it never served", b.totalHits())
	}
	// Every A request carried A's own credential — never B's.
	a.mu.Lock()
	defer a.mu.Unlock()
	for i, h := range a.hits {
		if h.auth != "Bearer key-A-SECRET" {
			t.Fatalf("request %d to A used credential %q", i, h.auth)
		}
	}
}

// TestSavedHistorySummaryStaysOnCapturedRoute: jalur riwayat tersimpan.
// Route aktif diganti TEPAT saat provider A menerima permintaan ringkasan —
// setelah client giliran ditangkap, sebelum penjumlah akan menyelesaikan
// route-nya. Permintaan ringkasan dan permintaan chat giliran ini tetap ke
// A; giliran BERIKUTNYA memakai B.
func TestSavedHistorySummaryStaysOnCapturedRoute(t *testing.T) {
	a := newLoopbackProvider(t, "A", nil)
	b := newLoopbackProvider(t, "B", nil)

	rt, db, _ := newTestRuntimeWithLLM(t, a.url())
	var switched atomic.Int32
	// The switch happens between capture and summary: the resolver returns A
	// to the turn and ONLY THEN moves the active route to B.
	rt.client = switchingResolver(db, 10_000, b, &switched)
	ctx := context.Background()
	// Keep the prompt independent of tools registered by other tests so the
	// budget is deterministic in the full suite.
	if err := db.SetSetting(ctx, gateway.SettingToolDeny, `".*"`); err != nil {
		t.Fatal(err)
	}
	activateCustomProvider(t, db, "pa", "Provider A", a.url(), "model-a", "key-A-SECRET", "")
	conv, err := db.CreateConversation(ctx, "Private notes", "")
	if err != nil {
		t.Fatal(err)
	}
	// A large saved history forces a saved-history summary on the next turn.
	const secret = "CONFIDENTIAL-DECISION-9"
	rows := bigHistory(t, db, conv.ID, 20, 4000)
	if _, err := db.ExecContext(ctx, `UPDATE messages SET content = content || ? WHERE id = ?`, " DECISION:"+secret, rows[0].ID); err != nil {
		t.Fatal(err)
	}

	if err := rt.Send(ctx, conv.ID, "Continue the work", nil); err != nil {
		t.Fatal(err)
	}
	// The active route was ALREADY B when the summary was produced. If the
	// summarizer had re-resolved the client, the summary would be on B.
	if got := switched.Load(); got != 1 {
		t.Fatalf("resolver ran %d time(s) in the first turn, want exactly 1 (one capture)", got)
	}
	// Prove the scenario really summarised — on A, the captured route.
	if got := len(a.summaryHits()); got != 1 {
		t.Fatalf("A served %d summary requests, want 1 (A total=%d B total=%d)", got, a.totalHits(), b.totalHits())
	}
	if a.summaryHits()[0].auth != "Bearer key-A-SECRET" || a.summaryHits()[0].model != "model-a" {
		t.Fatalf("summary on A used auth=%q model=%q, want A's own route", a.summaryHits()[0].auth, a.summaryHits()[0].model)
	}
	// The summary request reached A AFTER the route said B. That is the whole
	// property: captured beats active for the rest of the turn.
	if b.totalHits() != 0 {
		t.Fatalf("F-01 reproduced on the saved-history path: Provider B received %d request(s) while the turn was on A; excerpt=%.160s",
			b.totalHits(), b.summaryBodyExcerpt())
	}
	if a.totalHits() != 2 {
		t.Fatalf("A served %d requests, want the summary and the chat request", a.totalHits())
	}

	// The active route is B. The NEXT turn resolves B — a change of provider
	// applies from the next turn, never mid-turn.
	if err := rt.Send(ctx, conv.ID, "And the next step?", nil); err != nil {
		t.Fatal(err)
	}
	if got := switched.Load(); got != 2 {
		t.Fatalf("resolver ran %d time(s) across two turns, want 2", got)
	}
	if b.totalHits() == 0 {
		t.Fatal("the turn after a route change did not use Provider B")
	}
	if a.totalHits() != 2 {
		t.Fatalf("a later turn kept using Provider A after the route changed (%d requests)", a.totalHits())
	}
	// The later turn belongs to B, so a summary it needs goes to B — that is
	// the documented contract: once a turn runs on B, B serves the whole
	// turn. What must hold is the boundary: the turn that STARTED on A never
	// touched B (asserted above), and A is never contacted again afterwards.
	for i, h := range b.summaryHits() {
		if h.auth != "Bearer key-B-SECRET" {
			t.Fatalf("summary %d on B used credential %q", i, h.auth)
		}
	}
}

// TestSummarySkippedWithoutTurnClient: tanpa client giliran (worker), tidak
// ada permintaan ringkasan ke provider mana pun dan tidak dianggap gagal.
func TestSummarySkippedWithoutTurnClient(t *testing.T) {
	a := newLoopbackProvider(t, "A", toolExchangeReply(3))
	rt, db, _ := newTestRuntimeWithLLM(t, a.url())
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "Private notes", "")
	if err != nil {
		t.Fatal(err)
	}
	bigHistory(t, db, conv.ID, 20, 4000)
	history, _ := db.ListMessages(ctx, conv.ID)
	// No turn client: the summary is skipped, not sent anywhere.
	err = rt.compactHistory(ctx, nil, conv.ID, history)
	if !errors.Is(err, errNoSummaryClient) {
		t.Fatalf("compactHistory without a client = %v, want errNoSummaryClient", err)
	}
	if a.totalHits() != 0 {
		t.Fatalf("provider received %d request(s) without a turn client", a.totalHits())
	}
	if rt.summaryPaused(conv.ID) {
		t.Fatal("missing client started the summary cooldown")
	}
}

// TestSummaryIgnoresRouteBecomingInvalidMidTurn: route aktif menjadi tidak
// valid (custom provider rusak) setelah client giliran ditangkap. Ringkasan
// in-turn tetap memakai client yang ditangkap dan berhasil; konfigurasi yang
// rusak tidak mengganggu giliran berjalan dan tidak mengirim apa pun ke
// tempat lain. Perilaku fail-closed berlaku untuk giliran BERIKUTNYA.
func TestSummaryIgnoresRouteBecomingInvalidMidTurn(t *testing.T) {
	var db *store.DB
	// Handler goroutine: record the outcome, assert it on the test goroutine.
	hook := make(chan error, 1)
	var replies, firstReplies atomic.Int32
	a := newLoopbackProvider(t, "A", func(w http.ResponseWriter, n int) {
		if n == 1 {
			// Break the active route underneath the running turn.
			hook <- db.SetSetting(context.Background(), "provider.custom_active", "missing-provider")
		}
		toolExchangeReply(3)(w, n)
		replies.Add(1)
		if n == 1 {
			firstReplies.Add(1)
		}
	})
	rt, db_, _ := newTestRuntimeWithLLM(t, a.url())
	db = db_
	rt.client = routeResolver(db, 10_000)
	ctx := context.Background()
	if err := db.SetSetting(ctx, gateway.SettingToolDeny, `".*"`); err != nil {
		t.Fatal(err)
	}
	activateCustomProvider(t, db, "pa", "Provider A", a.url(), "model-a", "key-A-SECRET", "")
	conv, err := db.CreateConversation(ctx, "Private notes", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Send(ctx, conv.ID, "Work on this", nil); err != nil {
		t.Fatal(err)
	}
	hookResult(t, hook, "breaking the route mid-turn")
	if got := activeCustomProvider(t, db); got != "missing-provider" {
		t.Fatalf("active provider after the hook = %q, want missing-provider (the callback was a no-op)", got)
	}
	if got := firstReplies.Load(); got != 1 {
		t.Fatalf("first response completed %d times, want 1", got)
	}
	if got, chat := replies.Load(), a.chatHits(); got != int32(chat) {
		t.Fatalf("handler completed %d replies for %d chat requests; a panic or failed response makes replies < chat", got, chat)
	}
	if len(a.summaryHits()) == 0 {
		t.Fatalf("fixture did not summarise: A total=%d", a.totalHits())
	}
	rows, _ := db.ListMessages(ctx, conv.ID)
	for _, r := range rows {
		if r.Role == "system_error" {
			t.Fatalf("running turn was disturbed by the broken route: %q", r.Content)
		}
	}
	// The next turn resolves the route fail-closed: no outbound request.
	before := a.totalHits()
	if err := rt.Send(ctx, conv.ID, "Next turn", nil); err != nil {
		t.Fatal(err)
	}
	if a.totalHits() != before {
		t.Fatalf("a request was sent although the active route is invalid (%d new)", a.totalHits()-before)
	}
	rows, _ = db.ListMessages(ctx, conv.ID)
	last := rows[len(rows)-1]
	if last.Role != "system_error" {
		t.Fatalf("invalid route did not fail closed: %+v", last)
	}
}

// TestSummaryCanceledMidTurnDoesNotLeakOrPause: Stop saat ringkasan in-turn
// berjalan. Tidak ada permintaan ke provider lain, tidak ada jeda, dan
// giliran dilaporkan terhenti.
func TestSummaryCanceledMidTurnDoesNotLeakOrPause(t *testing.T) {
	a := newLoopbackProvider(t, "A", toolExchangeReply(3))
	b := newLoopbackProvider(t, "B", toolExchangeReply(3))
	rt, db, _ := newTestRuntimeWithLLM(t, a.url())
	rt.client = routeResolver(db, 10_000)
	ctx := context.Background()
	if err := db.SetSetting(ctx, gateway.SettingToolDeny, `".*"`); err != nil {
		t.Fatal(err)
	}
	activateCustomProvider(t, db, "pa", "Provider A", a.url(), "model-a", "key-A-SECRET", "")
	conv, err := db.CreateConversation(ctx, "Private notes", "")
	if err != nil {
		t.Fatal(err)
	}
	// Replace the production summarizer with one that blocks until the turn
	// is canceled, then switch the route so any re-resolution would be visible.
	entered := make(chan struct{})
	rt.summarize = func(sctx context.Context, c *llm.Client, _ string) (string, error) {
		close(entered)
		<-sctx.Done()
		return "", sctx.Err()
	}
	t.Cleanup(func() { rt.summarize = nil })
	done := make(chan error, 1)
	go func() { done <- rt.Send(ctx, conv.ID, "Work on this", nil) }()
	<-entered
	activateCustomProvider(t, db, "pb", "Provider B", b.url(), "model-b", "key-B-SECRET", "")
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
	if b.totalHits() != 0 {
		t.Fatalf("Provider B received %d request(s) after Stop during a summary", b.totalHits())
	}
	if rt.summaryPaused(conv.ID) {
		t.Fatal("cancellation started the summary cooldown")
	}
	run, err := db.GetRun(ctx, runs[0].ID)
	if err != nil || run.Status != store.RunStatusCanceled {
		t.Fatalf("stopped run status = %+v, %v", run, err)
	}
}

// TestSummaryProviderErrorDoesNotLeakOrRetry: ringkasan in-turn gagal di A
// (provider error). Tidak ada permintaan ulang ke provider mana pun di
// giliran yang sama, tidak ada yang ke B, dan giliran berlanjut dengan
// ringkasan lokal.
func TestSummaryProviderErrorDoesNotLeakOrRetry(t *testing.T) {
	var b *loopbackProvider
	var db *store.DB
	hook := make(chan error, 1) // handler goroutine: no t.Fatal here
	var replies, firstReplies atomic.Int32
	a := newLoopbackProvider(t, "A", func(w http.ResponseWriter, n int) {
		if n == 1 {
			hook <- activateCustomProviderErr(db, "pb", "Provider B", b.url(), "model-b", "key-B-SECRET", "")
		}
		toolExchangeReply(3)(w, n)
		replies.Add(1)
		if n == 1 {
			firstReplies.Add(1)
		}
	})
	b = newLoopbackProvider(t, "B", toolExchangeReply(3))
	rt, db_, _ := newTestRuntimeWithLLM(t, a.url())
	db = db_
	rt.client = routeResolver(db, 10_000)
	// The summarizer fails once on A's route, as a provider error would.
	calls := 0
	rt.summarize = func(context.Context, *llm.Client, string) (string, error) {
		calls++
		return "", errors.New("provider summarization failed")
	}
	t.Cleanup(func() { rt.summarize = nil })
	ctx := context.Background()
	if err := db.SetSetting(ctx, gateway.SettingToolDeny, `".*"`); err != nil {
		t.Fatal(err)
	}
	activateCustomProvider(t, db, "pa", "Provider A", a.url(), "model-a", "key-A-SECRET", "")
	conv, err := db.CreateConversation(ctx, "Private notes", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Send(ctx, conv.ID, "Work on this", nil); err != nil {
		t.Fatal(err)
	}
	hookResult(t, hook, "switching the route mid-turn")
	if got := activeCustomProvider(t, db); got != "pb" {
		t.Fatalf("active provider after the hook = %q, want pb (the callback did not switch)", got)
	}
	if got := firstReplies.Load(); got != 1 {
		t.Fatalf("first response completed %d times, want 1", got)
	}
	if got, chat := replies.Load(), a.chatHits(); got != int32(chat) {
		t.Fatalf("handler completed %d replies for %d chat requests; a panic or failed response makes replies < chat", got, chat)
	}
	if calls != 1 {
		t.Fatalf("summarizer called %d times, want exactly 1 (no automatic resubmission)", calls)
	}
	if b.totalHits() != 0 {
		t.Fatalf("Provider B received %d request(s)", b.totalHits())
	}
	if !rt.summaryPaused(conv.ID) {
		t.Fatal("genuine provider failure did not start the cooldown")
	}
}
