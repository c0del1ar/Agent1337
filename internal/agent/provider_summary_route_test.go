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
	// onRequest, bila diisi, dipanggil untuk SETIAP permintaan — termasuk
	// permintaan ringkasan, yang jika tidak akan mem-bypass reply. Dipakai
	// test untuk mengubah route tepat saat provider menerima permintaan.
	onRequest func(n int, isSummary bool)
	srv       *httptest.Server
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
		hook := p.onRequest
		p.mu.Unlock()
		if hook != nil {
			hook(k, isSummary)
		}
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
	ctx := context.Background()
	customs, _ := json.Marshal([]map[string]any{{
		"id": id, "name": name, "baseUrl": baseURL, "model": model, "apiKey": key, "protocol": protocol,
	}})
	if err := db.SetSetting(ctx, "provider.custom", string(customs)); err != nil {
		t.Fatal(err)
	}
	if err := db.SetSetting(ctx, "provider.custom_active", id); err != nil {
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
	a := newLoopbackProvider(t, "A", func(w http.ResponseWriter, n int) {
		// Setelah respons PERTAMA A, route aktif diganti ke B di bawah
		// giliran yang sedang berjalan — persis skenario reviewer.
		if n == 1 {
			activateCustomProvider(t, db, "pb", "Provider B", b.url(), "model-b", "key-B-SECRET", "")
		}
		toolExchangeReply(3)(w, n)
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
	switched := 0
	var switchedOnSummary bool

	rt, db, _ := newTestRuntimeWithLLM(t, a.url())
	rt.client = routeResolver(db, 10_000)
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

	// The hook fires for every request, so it also fires for the summary —
	// unlike reply, which the summary branch bypasses.
	a.onRequest = func(n int, isSummary bool) {
		if isSummary && switched == 0 {
			switched = n
			switchedOnSummary = isSummary
			activateCustomProvider(t, db, "pb", "Provider B", b.url(), "model-b", "key-B-SECRET", "")
		}
	}

	if err := rt.Send(ctx, conv.ID, "Continue the work", nil); err != nil {
		t.Fatal(err)
	}
	// The switch really happened, and it happened on the summary request.
	if switched == 0 || !switchedOnSummary {
		t.Fatalf("the route was never switched on the summary request (switched=%d, onSummary=%t); the test proves nothing", switched, switchedOnSummary)
	}
	if got := len(a.summaryHits()); got != 1 {
		t.Fatalf("A served %d summary requests, want 1", got)
	}
	// This turn stays on A: both its summary and its chat request.
	if got := b.totalHits(); got != 0 {
		t.Fatalf("Provider B received %d request(s) during a turn that started on A", got)
	}
	if a.totalHits() != 2 {
		t.Fatalf("A served %d requests, want the summary and the chat request", a.totalHits())
	}

	// The active route is now B. The NEXT turn resolves B — a change of
	// provider applies from the next turn, never mid-turn.
	if err := rt.Send(ctx, conv.ID, "And the next step?", nil); err != nil {
		t.Fatal(err)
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
	a := newLoopbackProvider(t, "A", func(w http.ResponseWriter, n int) {
		if n == 1 {
			// Break the active route underneath the running turn.
			if err := db.SetSetting(context.Background(), "provider.custom_active", "missing-provider"); err != nil {
				t.Error(err)
			}
		}
		toolExchangeReply(3)(w, n)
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
	a := newLoopbackProvider(t, "A", func(w http.ResponseWriter, n int) {
		if n == 1 {
			activateCustomProvider(t, db, "pb", "Provider B", b.url(), "model-b", "key-B-SECRET", "")
		}
		toolExchangeReply(3)(w, n)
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
