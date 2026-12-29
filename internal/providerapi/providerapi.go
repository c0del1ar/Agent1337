// Package providerapi — klien Developer API Agent1337 (PLAN/09,
// model produksi). Endpoint dasar ADALAH KONSTANTA yang dibangun ke
// dalam binari: user tidak pernah mengisi base URL maupun memilih
// model — keduanya ditentukan developer API di sisi server. Yang
// dimasukkan user hanya developer API key, dikirim sebagai
// `Authorization: Bearer <key>` pada setiap request.
//
// Override env AGENT1337_API_BASE_URL hanya untuk dev/test lokal —
// tidak pernah dipakai di build rilis tanpa disengaja (nilainya harus
// diset eksplisit).
package providerapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// BaseURL adalah endpoint tetap Developer API (PLAN/09 §3: "constant,
// built into the binary").
const BaseURL = "https://agent1337.domaineer.id/v1"

// TimeoutHTTP untuk panggilan models/me (bukan chat streaming).
const TimeoutHTTP = 15 * time.Second

// EffectiveBaseURL mengembalikan BaseURL konstanta, atau override env
// AGENT1337_API_BASE_URL bila diset (jalur dev/test).
func EffectiveBaseURL() string {
	if v := os.Getenv("AGENT1337_API_BASE_URL"); v != "" {
		return v
	}
	return BaseURL
}

// ErrAuth = key tidak valid / dicabut (401/403) — tidak di-retry.
type ErrAuth struct{ Status int }

func (e *ErrAuth) Error() string {
	return fmt.Sprintf("authentication failed — API key is invalid or revoked (HTTP %d)", e.Status)
}

// ErrPayment = kredit habis (402).
type ErrPayment struct{ Body string }

func (e *ErrPayment) Error() string {
	return "payment required — Developer API credits are exhausted; top up in the developer panel"
}

// ErrRateLimited = throttle (429).
type ErrRateLimited struct{ Body string }

func (e *ErrRateLimited) Error() string { return "rate limit exceeded — wait a moment and try again" }

// ModelInfo satu entri /v1/models (subset OpenAI-compatible).
type ModelInfo struct {
	ID             string          `json:"id"`
	OwnedBy        string          `json:"owned_by,omitempty"`
	Architecture   json.RawMessage `json:"architecture,omitempty"`
	Capabilities   json.RawMessage `json:"capabilities,omitempty"`
	ContextLength  json.RawMessage `json:"context_length,omitempty"`
	TopProvider    json.RawMessage `json:"top_provider,omitempty"`
	MaxInputTokens json.RawMessage `json:"max_input_tokens,omitempty"`
}

// ModelCapabilities describes the selected model on the resolved route.
type ModelCapabilities struct {
	ImageInput ImageSupport
	// A nil list means the effort levels are unknown. An empty, non-nil
	// list means the route does not support an effort override.
	ReasoningEfforts []string
	ContextLimits    ModelContextLimits
}

// Account identitas + kredit dari GET /api/me (kontrak PLAN/09 §2b).
type Account struct {
	// ID akun/license yang terkait key (boleh kosong).
	ID string `json:"id"`
	// CreditBalance = sisa kredit (satuan sesuai metering server).
	CreditBalance *float64 `json:"credit_balance"`
	// Usage sejak awal periode — opsional, server yang menentukan.
	Usage *UsageInfo `json:"usage,omitempty"`
}

// UsageInfo pemakaian kumulatif yang dilaporkan gateway.
type UsageInfo struct {
	Requests    int64    `json:"requests,omitempty"`
	CreditsUsed *float64 `json:"credits_used,omitempty"`
	TokensIn    int64    `json:"tokens_in,omitempty"`
	TokensOut   int64    `json:"tokens_out,omitempty"`
}

type modelsResponse struct {
	Data []ModelInfo `json:"data"`
}

func newRequest(ctx context.Context, method, url, key string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	return req, nil
}

// interpretStatus maps gateway HTTP codes to typed errors. Error bodies are
// redacted BEFORE truncation so a credential crossing the cut boundary never
// leaks even partially.
func interpretStatus(status int, body []byte, secrets ...string) error {
	switch status {
	case 200, 201, 204:
		return nil
	case 401, 403:
		return &ErrAuth{Status: status}
	case 402:
		return &ErrPayment{Body: RedactAndTruncate(string(body), 300, secrets...)}
	case 429:
		return &ErrRateLimited{Body: RedactAndTruncate(string(body), 300, secrets...)}
	case 404, 405, 501:
		return &FailureError{
			Kind:    FailureVerificationUnavailable,
			Status:  status,
			Message: fmt.Sprintf("endpoint /models discovery is unavailable (HTTP %d)", status),
		}
	default:
		detail := RedactAndTruncate(string(body), 300, secrets...)
		msg := fmt.Sprintf("provider HTTP %d", status)
		if detail != "" {
			msg += ": " + detail
		}
		return &FailureError{Kind: FailureConnection, Status: status, Message: msg}
	}
}

// ListModels memanggil GET /v1/models dengan key — sekaligus berfungsi
// sebagai validasi aktivasi: 401 di sini berarti key salah/dicabut.
// Target selalu endpoint managed Developer API; pemanggil hanya boleh
// mengirim managed credential. Request ke endpoint custom memakai
// ListModelsAt dengan BaseURL+key milik provider custom itu.
func ListModels(ctx context.Context, key string) ([]ModelInfo, error) {
	if key == "" {
		return nil, errors.New("API key is empty")
	}
	ctx, cancel := context.WithTimeout(ctx, TimeoutHTTP)
	defer cancel()
	req, err := newRequest(ctx, http.MethodGet, EffectiveBaseURL()+"/models", key)
	if err != nil {
		return nil, err
	}
	resp, err := HTTPClient().Do(req)
	if err != nil {
		return nil, safeTransportError("provider gateway unreachable", err, key)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err := interpretStatus(resp.StatusCode, body, key); err != nil {
		return nil, err
	}
	var parsed modelsResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, &FailureError{
			Kind:    FailureVerificationUnavailable,
			Message: "invalid /models response from provider gateway",
			Cause:   err,
		}
	}
	return parsed.Data, nil
}

// GetAccount memanggil GET /api/me — saldo kredit + usage bila disediakan.
// Target selalu endpoint managed Developer API; pemanggil hanya boleh
// mengirim managed credential.
func GetAccount(ctx context.Context, key string) (*Account, error) {
	if key == "" {
		return nil, errors.New("API key is empty")
	}
	ctx, cancel := context.WithTimeout(ctx, TimeoutHTTP)
	defer cancel()
	req, err := newRequest(ctx, http.MethodGet, strings.TrimSuffix(EffectiveBaseURL(), "/v1")+"/api/me", key)
	if err != nil {
		return nil, err
	}
	resp, err := HTTPClient().Do(req)
	if err != nil {
		return nil, safeTransportError("provider gateway unreachable", err, key)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err := interpretStatus(resp.StatusCode, body, key); err != nil {
		return nil, err
	}
	var acct Account
	if err := json.Unmarshal(body, &acct); err != nil {
		return nil, &FailureError{
			Kind:    FailureVerificationUnavailable,
			Message: "invalid /api/me response from provider gateway",
			Cause:   err,
		}
	}
	return &acct, nil
}

// usableModelID normalizes a model identifier and rejects empty or
// whitespace-only IDs returned by misbehaving endpoints.
func usableModelID(raw string) (string, bool) {
	id := strings.TrimSpace(raw)
	return id, id != ""
}

// PickModel selects the first usable model deterministically, skipping
// empty/whitespace-only identifiers. An endpoint that returns no usable
// models yields an error.
func PickModel(models []ModelInfo) (string, error) {
	for _, m := range models {
		if id, ok := usableModelID(m.ID); ok {
			return id, nil
		}
	}
	return "", errors.New("the gateway offers no usable models")
}

// ModelIDs mengembalikan semua ID model yang usable dari daftar gateway,
// urut sesuai respons server. Dipakai UI untuk menampilkan pilihan model.
func ModelIDs(models []ModelInfo) []string {
	ids := make([]string, 0, len(models))
	for _, m := range models {
		if id, ok := usableModelID(m.ID); ok {
			ids = append(ids, id)
		}
	}
	return ids
}

// ContainsModel memeriksa apakah id usable ada dalam daftar gateway.
func ContainsModel(models []ModelInfo, id string) bool {
	target, ok := usableModelID(id)
	if !ok {
		return false
	}
	for _, m := range models {
		if candidate, ok := usableModelID(m.ID); ok && candidate == target {
			return true
		}
	}
	return false
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
