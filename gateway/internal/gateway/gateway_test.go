package gateway

// Test suite gateway: kontrak klien (shapes + status codes), relay SSE
// byte-per-byte, metering math, estimasi fallback, rate limit, admin.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const testAdminToken = "admin-token-test"

// fixture gateway + upstream palsu. Mengembalikan server gateway yang
// siap dipakai, raw key, dan handler upstream untuk assert.
func newFixture(t *testing.T, upstreamHandler http.HandlerFunc) (*httptest.Server, string, *syncValues) {
	t.Helper()
	upstream := httptest.NewServer(upstreamHandler)
	t.Cleanup(upstream.Close)

	modelsFile := filepath.Join(t.TempDir(), "models.json")
	modelsJSON := `[
		{"id":"m-default","upstream_id":"up-default","credits_per_1k_in":0.01,"credits_per_1k_out":0.03,"max_tokens":100000},
		{"id":"m-cheap","upstream_id":"up-cheap","credits_per_1k_in":0.001,"credits_per_1k_out":0.001}
	]`
	if err := writeFile(modelsFile, modelsJSON); err != nil {
		t.Fatalf("models file: %v", err)
	}

	dbPath := filepath.Join(t.TempDir(), "gw.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	cfg := Config{
		UpstreamBaseURL: upstream.URL,
		UpstreamAPIKey:  "upstream-secret-key",
		AdminToken:      testAdminToken,
		ModelsFile:      modelsFile,
		RPMDefault:      60,
		Logger:          discardLogger(),
	}
	catalog, err := LoadModels(modelsFile)
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}

	row, raw, err := st.IssueKey(context.Background(), "test-key", 10.0, nil)
	if err != nil {
		t.Fatalf("issue key: %v", err)
	}
	_ = row

	srv := New(cfg, st, catalog)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, raw, &syncValues{}
}

// syncValues penyimpan nilai lintas-goroutine untuk assert.
type syncValues struct {
	mu        sync.Mutex
	authSeen  string
	bodyModel string
}

func (v *syncValues) setAuth(a string)  { v.mu.Lock(); v.authSeen = a; v.mu.Unlock() }
func (v *syncValues) getAuth() string   { v.mu.Lock(); defer v.mu.Unlock(); return v.authSeen }
func (v *syncValues) setModel(m string) { v.mu.Lock(); v.bodyModel = m; v.mu.Unlock() }
func (v *syncValues) getModel() string  { v.mu.Lock(); defer v.mu.Unlock(); return v.bodyModel }

// ---- Kontrak /v1/models ----

func TestModelsContract(t *testing.T) {
	ts, raw, _ := newFixture(t, func(w http.ResponseWriter, r *http.Request) {})

	res, err := http.Get(ts.URL + "/v1/models")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("tanpa key = %d, ingin 401", res.StatusCode)
	}

	req, _ := http.NewRequest("GET", ts.URL+"/v1/models", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	res2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("get2: %v", err)
	}
	defer res2.Body.Close()
	if res2.StatusCode != http.StatusOK {
		t.Fatalf("dengan key = %d, ingin 200", res2.StatusCode)
	}
	var body struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(res2.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Data) != 2 || body.Data[0].ID != "m-default" {
		t.Fatalf("data = %+v — entri PERTAMA harus default (kontrak klien)", body.Data)
	}
}

// ---- Kontrak /api/me ----

func TestMeContract(t *testing.T) {
	ts, raw, _ := newFixture(t, func(w http.ResponseWriter, r *http.Request) {})

	req, _ := http.NewRequest("GET", ts.URL+"/api/me", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer res.Body.Close()
	var body struct {
		ID            string   `json:"id"`
		CreditBalance *float64 `json:"credit_balance"`
		Usage         struct {
			Requests int64 `json:"requests"`
		} `json:"usage"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.ID != "test-key" || body.CreditBalance == nil || *body.CreditBalance != 10.0 {
		t.Fatalf("me = %+v", body)
	}
	if body.Usage.Requests != 0 {
		t.Errorf("requests awal = %d, ingin 0", body.Usage.Requests)
	}
}

// ---- Chat proxy non-stream + metering ----

func TestChatNonStreamMetersFromUsage(t *testing.T) {
	seen := &syncValues{}
	ts, raw, _ := newFixture(t, func(w http.ResponseWriter, r *http.Request) {
		seen.setAuth(r.Header.Get("Authorization"))
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if m, ok := body["model"].(string); ok {
			seen.setModel(m)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"halo"}}],"usage":{"prompt_tokens":1000,"completion_tokens":500}}`))
	})

	payload := `{"model":"m-default","messages":[{"role":"user","content":"hai"}]}`
	res := postJSON(t, ts.URL+"/v1/chat/completions", raw, payload)
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", res.StatusCode)
	}
	if got := seen.getAuth(); got != "Bearer upstream-secret-key" {
		t.Errorf("upstream auth = %q — key KLIEN tidak boleh diteruskan", got)
	}
	if got := seen.getModel(); got != "up-default" {
		t.Errorf("model diteruskan = %q, ingin upstream_id up-default", got)
	}

	// Metering: 0.01*1000/1000 + 0.03*500/1000 = 0.01 + 0.015 = 0.025.
	// Saldo: 10 - 0.025 = 9.975.
	req, _ := http.NewRequest("GET", ts.URL+"/api/me", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	res2, _ := http.DefaultClient.Do(req)
	var me struct {
		CreditBalance *float64 `json:"credit_balance"`
		Usage         struct {
			Requests int64   `json:"requests"`
			Credits  float64 `json:"credits_used"`
			TokensIn int64   `json:"tokens_in"`
		} `json:"usage"`
	}
	_ = json.NewDecoder(res2.Body).Decode(&me)
	res2.Body.Close()
	if me.CreditBalance == nil || *me.CreditBalance < 9.974 || *me.CreditBalance > 9.976 {
		t.Errorf("balance = %v, ingin 9.975", me.CreditBalance)
	}
	if me.Usage.Requests != 1 || me.Usage.TokensIn != 1000 {
		t.Errorf("usage = %+v", me.Usage)
	}
}

// ---- Chat stream: relay byte + usage dari chunk terakhir ----

func TestChatStreamRelayAndMetering(t *testing.T) {
	ts, raw, _ := newFixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		for _, line := range []string{
			`data: {"choices":[{"delta":{"content":"he"}}]}`,
			`data: {"choices":[{"delta":{"content":"llo"}}]}`,
			`data: {"choices":[],"usage":{"prompt_tokens":200,"completion_tokens":100}}`,
			`data: [DONE]`,
		} {
			fmt.Fprintf(w, "%s\n\n", line)
			f.Flush()
		}
	})

	payload := `{"model":"m-cheap","stream":true,"messages":[]}`
	res := postJSON(t, ts.URL+"/v1/chat/completions", raw, payload)
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", res.StatusCode)
	}
	if ct := res.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("content-type = %s", ct)
	}
	raw2 := readAll(t, res)
	if !strings.Contains(raw2, `{"choices":[{"delta":{"content":"he"}}]}`) {
		t.Error("chunk relay tidak identik")
	}
	if !strings.Contains(raw2, "data: [DONE]") {
		t.Error("[DONE] tidak direlay")
	}
	// Metering: harga m-cheap 0.001/1k → 200 in + 100 out = 0.0002+0.0001.
	req, _ := http.NewRequest("GET", ts.URL+"/api/me", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	res2, _ := http.DefaultClient.Do(req)
	var me struct {
		CreditBalance *float64 `json:"credit_balance"`
		Usage         struct {
			TokensIn  int64 `json:"tokens_in"`
			TokensOut int64 `json:"tokens_out"`
		} `json:"usage"`
	}
	_ = json.NewDecoder(res2.Body).Decode(&me)
	res2.Body.Close()
	if me.Usage.TokensIn != 200 || me.Usage.TokensOut != 100 {
		t.Errorf("usage = %+v, ingin 200/100 dari chunk usage", me.Usage)
	}
	if me.CreditBalance == nil || *me.CreditBalance >= 10.0 {
		t.Errorf("balance = %v, ingin terdecrement", me.CreditBalance)
	}
}

// ---- Status semantics ----

func TestChatUpstreamErrorRelayNoMeter(t *testing.T) {
	ts, raw, _ := newFixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":{"message":"upstream down"}}`))
	})

	payload := `{"model":"m-default","messages":[]}`
	res := postJSON(t, ts.URL+"/v1/chat/completions", raw, payload)
	defer res.Body.Close()
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, ingin 503 diteruskan", res.StatusCode)
	}

	// Metered = 0 — usage tetap 0 requests.
	req, _ := http.NewRequest("GET", ts.URL+"/api/me", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	res2, _ := http.DefaultClient.Do(req)
	var me struct {
		Usage struct {
			Requests int64 `json:"requests"`
		} `json:"usage"`
	}
	_ = json.NewDecoder(res2.Body).Decode(&me)
	res2.Body.Close()
	if me.Usage.Requests != 0 {
		t.Errorf("requests = %d, ingin 0 (error upstream tidak dimetering)", me.Usage.Requests)
	}
}

func TestUnknownModelRejected(t *testing.T) {
	ts, raw, _ := newFixture(t, func(w http.ResponseWriter, r *http.Request) {})
	res := postJSON(t, ts.URL+"/v1/chat/completions", raw, `{"model":"tidak-ada","messages":[]}`)
	defer res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, ingin 400", res.StatusCode)
	}
}

func TestZeroCreditsGets402(t *testing.T) {
	ts, _, _ := newFixture(t, func(w http.ResponseWriter, r *http.Request) {})
	// Drain saldo: topup negatif tidak boleh — pakai revoke-free path:
	// buat key baru 0 kredit lewat admin.
	admin := postJSON(t, ts.URL+"/admin/keys", testAdminToken, `{"label":"zero","credits":0}`)
	defer admin.Body.Close()
	if admin.StatusCode != http.StatusCreated {
		t.Fatalf("issue = %d", admin.StatusCode)
	}
	var issued struct {
		Raw string `json:"raw"`
	}
	_ = json.NewDecoder(admin.Body).Decode(&issued)

	res := postJSON(t, ts.URL+"/v1/chat/completions", issued.Raw, `{"model":"m-default","messages":[]}`)
	defer res.Body.Close()
	if res.StatusCode != http.StatusPaymentRequired {
		t.Fatalf("status = %d, ingin 402", res.StatusCode)
	}
	// /v1/models juga 402 untuk key tanpa saldo.
	res2 := getJSON(t, ts.URL+"/v1/models", issued.Raw)
	defer res2.Body.Close()
	if res2.StatusCode != http.StatusPaymentRequired {
		t.Errorf("models status = %d, ingin 402", res2.StatusCode)
	}
}

func TestRevokedKeyGets403(t *testing.T) {
	ts, raw, _ := newFixture(t, func(w http.ResponseWriter, r *http.Request) {})
	// Cari id key via admin list.
	res := getJSON(t, ts.URL+"/admin/keys", testAdminToken)
	var list struct {
		Keys []struct {
			ID string `json:"id"`
		} `json:"keys"`
	}
	_ = json.NewDecoder(res.Body).Decode(&list)
	res.Body.Close()
	if len(list.Keys) == 0 {
		t.Fatal("list kosong")
	}
	req, _ := http.NewRequest("POST", ts.URL+"/admin/keys/"+list.Keys[0].ID+"/revoke", nil)
	req.Header.Set("Authorization", "Bearer "+testAdminToken)
	res2, _ := http.DefaultClient.Do(req)
	res2.Body.Close()

	res3 := postJSON(t, ts.URL+"/v1/chat/completions", raw, `{"model":"m-default","messages":[]}`)
	defer res3.Body.Close()
	if res3.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, ingin 403", res3.StatusCode)
	}
}

func TestRateLimit429(t *testing.T) {
	ts, _, _ := newFixture(t, func(w http.ResponseWriter, r *http.Request) {})
	// Key dengan rpm_limit=1.
	admin := postJSON(t, ts.URL+"/admin/keys", testAdminToken, `{"label":"slow","credits":10,"rpm_limit":1}`)
	var issued struct {
		Raw string `json:"raw"`
	}
	_ = json.NewDecoder(admin.Body).Decode(&issued)
	admin.Body.Close()

	res1 := getJSON(t, ts.URL+"/v1/models", issued.Raw)
	defer res1.Body.Close()
	if res1.StatusCode != http.StatusOK {
		t.Fatalf("request pertama = %d, ingin 200", res1.StatusCode)
	}
	res2 := getJSON(t, ts.URL+"/v1/models", issued.Raw)
	defer res2.Body.Close()
	if res2.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("request kedua = %d, ingin 429", res2.StatusCode)
	}
}

// ---- Admin guard ----

func TestAdminDisabledWithoutToken(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer upstream.Close()
	st, err := Open(filepath.Join(t.TempDir(), "gw.db"))
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer st.Close()
	srv := New(Config{UpstreamBaseURL: upstream.URL, Logger: discardLogger()}, st, mustCatalog(t))
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	res := postJSON(t, ts.URL+"/admin/keys", testAdminToken, `{"label":"x","credits":1}`)
	defer res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("admin tanpa token env = %d, ingin 404 (disabled)", res.StatusCode)
	}
}

func TestAdminIssueRoundTrip(t *testing.T) {
	ts, _, _ := newFixture(t, func(w http.ResponseWriter, r *http.Request) {})
	res := postJSON(t, ts.URL+"/admin/keys", testAdminToken, `{"label":"beta-9","credits":5}`)
	defer res.Body.Close()
	var issued struct {
		Raw string `json:"raw"`
		Key struct {
			Prefix string `json:"prefix"`
		} `json:"key"`
	}
	if err := json.NewDecoder(res.Body).Decode(&issued); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !strings.HasPrefix(issued.Raw, "agk_") {
		t.Fatalf("raw key = %q, ingin prefix agk_", issued.Raw)
	}
	if strings.Contains(issued.Key.Prefix, "agk_") == false && len(issued.Key.Prefix) != 9 {
		t.Errorf("prefix = %q", issued.Key.Prefix)
	}
	// Key hasil issue langsung dipakai.
	res2 := getJSON(t, ts.URL+"/api/me", issued.Raw)
	var me struct {
		CreditBalance *float64 `json:"credit_balance"`
	}
	_ = json.NewDecoder(res2.Body).Decode(&me)
	res2.Body.Close()
	if me.CreditBalance == nil || *me.CreditBalance != 5 {
		t.Errorf("balance = %v, ingin 5", me.CreditBalance)
	}
}
