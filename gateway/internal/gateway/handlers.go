package gateway

// Handler publik: /v1/models, /v1/chat/completions, /api/me.
// Semua auth: Authorization: Bearer <key>. Urutan cek (GATEWAY-PLAN §5):
// auth → kredit → rate limit. 401/403/402/429 bermakna tetap untuk
// klien; 400 untuk model yang tidak ditawarkan.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// writeErr mengirim error JSON dengan status tepat (kontrak klien).
func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{"message": msg, "type": "gateway_error", "code": status},
	})
}

// authKey mengeluarkan KeyRow dari header; sudah mengembalikan response
// bila gagal (401/403). false = stop.
func (s *Server) authKey(w http.ResponseWriter, r *http.Request) (KeyRow, bool) {
	raw := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if raw == "" || raw == r.Header.Get("Authorization") {
		writeErr(w, http.StatusUnauthorized, "missing bearer key")
		return KeyRow{}, false
	}
	row, err := s.store.LookupByRaw(r.Context(), raw)
	switch {
	case errors.Is(err, ErrKeyNotFound):
		writeErr(w, http.StatusUnauthorized, "invalid key")
		return KeyRow{}, false
	case errors.Is(err, ErrKeyRevoked):
		writeErr(w, http.StatusForbidden, "key revoked")
		return KeyRow{}, false
	case err != nil:
		writeErr(w, http.StatusInternalServerError, "store error")
		return KeyRow{}, false
	}
	return row, true
}

// preCheck kredit + rate limit (dipanggil setelah auth sukses).
func (s *Server) preCheck(w http.ResponseWriter, key KeyRow) bool {
	if key.Credits <= 0 {
		writeErr(w, http.StatusPaymentRequired, "insufficient credits")
		return false
	}
	if !s.limiter.Allow(key.ID, key.RPMLimit) {
		writeErr(w, http.StatusTooManyRequests, "rate limit exceeded")
		return false
	}
	return true
}

// handleModels GET /v1/models — urutan = urutan file konfigurasi;
// entri pertama adalah default yang dipilih klien.
func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	key, ok := s.authKey(w, r)
	if !ok {
		return
	}
	if !s.preCheck(w, key) {
		return
	}
	type entry struct {
		ID      string `json:"id"`
		OwnedBy string `json:"owned_by"`
	}
	entries := make([]entry, 0, 8)
	for _, m := range s.models.List() {
		entries = append(entries, entry{ID: m.ID, OwnedBy: "agent1337"})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": entries})
}

// handleMe GET /api/me — identitas label + saldo + agregat usage.
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	key, ok := s.authKey(w, r)
	if !ok {
		return
	}
	usage, err := s.store.UsageFor(r.Context(), key.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "usage aggregate failed")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id":             key.Label,
		"credit_balance": key.Credits,
		"usage": map[string]any{
			"requests":     usage.Requests,
			"credits_used": usage.Credits,
			"tokens_in":    usage.TokensIn,
			"tokens_out":   usage.TokensOut,
		},
	})
}

// chatRequest adalah subset body OpenAI-compatible yang perlu gateway
// baca/ubah. Sisanya diteruskan apa adanya.
type chatRequest struct {
	Model  string `json:"model"`
	Stream bool   `json:"stream,omitempty"`
}

// handleChat POST /v1/chat/completions — proxy + metering.
func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	if s.cfg.UpstreamBaseURL == "" || s.cfg.UpstreamAPIKey == "" {
		writeErr(w, http.StatusBadGateway, errNoUpstream.Error())
		return
	}
	key, ok := s.authKey(w, r)
	if !ok {
		return
	}
	if !s.preCheck(w, key) {
		return
	}

	// Baca + parse body (cap 1 MB — GATEWAY-PLAN §7).
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, "request body terlalu besar (cap 1MB)")
		return
	}
	var req chatRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "body bukan JSON yang valid")
		return
	}
	def, known := s.models.Lookup(req.Model)
	if !known {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("model %q tidak ditawarkan gateway", req.Model))
		return
	}

	// Rewrite: model → upstream_id; pastikan usage dilaporkan saat stream.
	rewritten, err := rewriteChatBody(body, def, req.Stream)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "rewrite body gagal: "+err.Error())
		return
	}

	upstreamReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost,
		strings.TrimRight(s.cfg.UpstreamBaseURL, "/")+"/chat/completions", bytes.NewReader(rewritten))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "upstream request build failed")
		return
	}
	upstreamReq.Header.Set("Authorization", "Bearer "+s.cfg.UpstreamAPIKey)
	upstreamReq.Header.Set("Content-Type", "application/json")
	upstreamReq.Header.Set("Accept", r.Header.Get("Accept"))

	client := &http.Client{Timeout: s.cfg.HTTPTimeout}
	resp, err := client.Do(upstreamReq)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "upstream unreachable")
		return
	}
	defer resp.Body.Close()

	// Status upstream diteruskan; error relay utuh dan TIDAK dimetering
	// sama sekali (GATEWAY-PLAN §5: "meter nothing").
	if resp.StatusCode != http.StatusOK {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(errBody)
		return
	}

	// max_tokens cap per model (GATEWAY-PLAN §7).
	if def.MaxTokens > 0 && bodyMaxTokens(body) > def.MaxTokens {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("max_tokens melebihi cap model (%d)", def.MaxTokens))
		return
	}

	if req.Stream {
		s.relayStream(w, r, key, def, resp)
		return
	}
	s.relayJSON(w, r, key, def, resp, rewritten)
}

// rewriteChatBody mengubah model → upstream_id dan menyuntik
// stream_options.include_usage untuk stream (SSE) — upstream kompatibel
// OpenAI melaporkan usage di chunk terakhir.
func rewriteChatBody(body []byte, def ModelDef, stream bool) ([]byte, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(body, &obj); err != nil {
		return nil, err
	}
	up, _ := json.Marshal(def.UpstreamID)
	obj["model"] = up
	if stream {
		obj["stream_options"] = json.RawMessage(`{"include_usage": true}`)
	}
	return json.Marshal(obj)
}

// bodyMaxTokens membaca max_tokens/max_completion_tokens dari body.
func bodyMaxTokens(body []byte) int {
	var probe struct {
		MaxTokens         *int `json:"max_tokens"`
		MaxCompletionToks *int `json:"max_completion_tokens"`
	}
	_ = json.Unmarshal(body, &probe)
	if probe.MaxTokens != nil {
		return *probe.MaxTokens
	}
	if probe.MaxCompletionToks != nil {
		return *probe.MaxCompletionToks
	}
	return 0
}

// relayJSON non-stream: baca utuh, relay, meter dari field usage;
// tanpa usage → estimasi bytes/4 (D6), diakui di flag estimated.
func (s *Server) relayJSON(w http.ResponseWriter, r *http.Request, key KeyRow, def ModelDef, resp *http.Response, reqBytes []byte) {
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		writeErr(w, http.StatusBadGateway, "upstream read failed")
		return
	}
	var parsed struct {
		Usage *struct {
			PromptTokens     int64 `json:"prompt_tokens"`
			CompletionTokens int64 `json:"completion_tokens"`
		} `json:"usage"`
	}
	estimated := true
	tIn, tOut := int64(len(reqBytes))/4, int64(len(body))/4
	if err := json.Unmarshal(body, &parsed); err == nil && parsed.Usage != nil {
		tIn, tOut = parsed.Usage.PromptTokens, parsed.Usage.CompletionTokens
		estimated = false
	}
	s.meter(r, key, def, tIn, tOut, estimated, resp.StatusCode)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(body)
}

// relayStream menyalin SSE baris-per-baris ke klien (flush tiap baris —
// latensi first-token tetap punya upstream) sambil menangkap chunk
// terakhir yang membawa usage.
func (s *Server) relayStream(w http.ResponseWriter, r *http.Request, key KeyRow, def ModelDef, resp *http.Response) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming tidak didukung")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)

	var (
		lastUsageJSON []byte
		relayBytes    int
	)
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		relayBytes += len(line) + 2
		if _, err := fmt.Fprintln(w, line); err != nil {
			break // klien memutus — tetap meter apa yang terlanjur mengalir
		}
		flusher.Flush()
		if trimmed, found := strings.CutPrefix(line, "data: "); found {
			if strings.Contains(trimmed, `"usage"`) && !strings.Contains(trimmed, `"usage":null`) {
				lastUsageJSON = []byte(trimmed)
			}
		}
	}

	tIn, tOut := int64(0), int64(0)
	estimated := true
	if lastUsageJSON != nil {
		var chunk struct {
			Usage *struct {
				PromptTokens     int64 `json:"prompt_tokens"`
				CompletionTokens int64 `json:"completion_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal(lastUsageJSON, &chunk); err == nil && chunk.Usage != nil {
			tIn, tOut = chunk.Usage.PromptTokens, chunk.Usage.CompletionTokens
			estimated = false
		}
	}
	if estimated {
		// Fallback D6: estimasi bytes/4 dari relay (kasar, diakui).
		tIn = int64(relayBytes) / 4
		tOut = tIn
	}
	s.meter(r, key, def, tIn, tOut, estimated, http.StatusOK)
}

// meter menulis usage (jangan pernah membuat request gagal karena
// metering — error dicatat).
func (s *Server) meter(r *http.Request, key KeyRow, def ModelDef, tIn, tOut int64, estimated bool, status int) {
	cost := def.CreditsPer1kIn*float64(tIn)/1000 + def.CreditsPer1kOut*float64(tOut)/1000
	if err := s.store.RecordUsage(r.Context(), key.ID, def.ID, tIn, tOut, cost, estimated, status); err != nil {
		s.log.Error("gateway: metering failed", "key", key.ID, "err", err)
	}
}
