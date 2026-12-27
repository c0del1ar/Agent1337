package providerapi

// Custom provider (BYO endpoint, issue: user freedom): daftar provider
// OpenAI-compatible milik user (Ollama, LM Studio, OpenRouter, vLLM,
// dll) yang disimpan di settings. Endpoint Developer API tetap default;
// custom aktif hanya bila user memilihnya.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"

	"github.com/oklog/ulid/v2"
)

// Settings keys (nilai settings selalu JSON string — pola marshalSetting).
const (
	SettingCustomProviders = "provider.custom"
	SettingCustomActive    = "provider.custom_active"
)

// CustomProvider satu endpoint OpenAI-compatible milik user.
type CustomProvider struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	BaseURL string `json:"baseUrl"` // http(s)://host[:port]/v1 — tanpa /chat/completions
	APIKey  string `json:"apiKey"`  // boleh kosong (mis. Ollama lokal)
	Model   string `json:"model"`   // model terpilih; kosong = entri pertama /models
	// ClearAPIKey is request-only: set true to explicitly remove the stored
	// credential for this provider (for example after changing BaseURL to a
	// different endpoint that must stay keyless). It is never persisted.
	ClearAPIKey bool `json:"clearApiKey,omitempty"`
}

// CanonicalEndpoint validates and canonicalizes a provider base URL.
// Credential ownership is bound to the canonical endpoint: scheme/host are
// case-insensitive, default ports are removed, dot segments and trailing
// slashes are normalized, while meaningful path case is preserved.
// Userinfo, query strings, and fragments are rejected because they carry
// unsupported sensitive components and are not part of endpoint identity.
func CanonicalEndpoint(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("base URL is required")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("base URL is not a valid URL")
	}
	if u.Opaque != "" || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Hostname() == "" {
		return "", errors.New("base URL must include http(s)://host[:port]/path")
	}
	if u.User != nil {
		return "", errors.New("base URL must not contain userinfo credentials; use the API key field")
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", errors.New("base URL must not contain a query string or fragment")
	}
	scheme := strings.ToLower(u.Scheme)
	hostname := strings.ToLower(u.Hostname())
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	host := hostname
	if strings.Contains(hostname, ":") {
		host = "[" + hostname + "]"
	}
	if port != "" {
		host = net.JoinHostPort(hostname, port)
		if strings.Contains(hostname, ":") {
			host = "[" + hostname + "]:" + port
		}
	}
	p := path.Clean("/" + strings.TrimPrefix(u.EscapedPath(), "/"))
	if p == "/" {
		p = ""
	}
	return scheme + "://" + host + p, nil
}

// EquivalentEndpoint reports whether two base URLs normalize to the same
// canonical endpoint.
func EquivalentEndpoint(a, b string) bool {
	ca, errA := CanonicalEndpoint(a)
	cb, errB := CanonicalEndpoint(b)
	return errA == nil && errB == nil && ca == cb
}

// IsManagedEndpoint reports whether raw targets the effective managed
// Developer API endpoint (including dev/test override). Custom providers
// may not claim the managed endpoint; the two credential domains must stay
// separate.
func IsManagedEndpoint(raw string) bool {
	candidate, err := CanonicalEndpoint(raw)
	if err != nil {
		return false
	}
	managed, err := CanonicalEndpoint(EffectiveBaseURL())
	if err != nil {
		return false
	}
	return candidate == managed
}

// ValidateCustomProviderEndpoint rejects endpoints owned by the managed
// provider and returns the canonical URL.
func ValidateCustomProviderEndpoint(raw string) (string, error) {
	canonical, err := CanonicalEndpoint(raw)
	if err != nil {
		return "", err
	}
	if IsManagedEndpoint(canonical) {
		return "", errors.New("custom provider cannot use the managed Agent1337 Developer API endpoint")
	}
	return canonical, nil
}

// ParseCustomProviders membaca + memvalidasi daftar dari nilai settings.
// Config rusak/kosong = daftar kosong (provider hilang ≠ app rusak).
func ParseCustomProviders(raw string) ([]CustomProvider, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var s string
	if err := json.Unmarshal([]byte(raw), &s); err == nil {
		raw = s
	}
	var list []CustomProvider
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, fmt.Errorf("custom provider config is malformed")
	}
	seen := map[string]bool{}
	for i := range list {
		p := &list[i]
		p.Name = strings.TrimSpace(p.Name)
		p.Model = strings.TrimSpace(p.Model)
		if p.Name == "" {
			return nil, errors.New("custom provider: name is required")
		}
		if p.ClearAPIKey && strings.TrimSpace(p.APIKey) != "" {
			return nil, fmt.Errorf("custom provider %q: cannot both clear and replace the API key", p.Name)
		}
		canonical, err := CanonicalEndpoint(p.BaseURL)
		if err != nil {
			return nil, fmt.Errorf("custom provider %q: %s", p.Name, err.Error())
		}
		p.BaseURL = canonical
		p.ClearAPIKey = false
		if p.ID == "" {
			p.ID = "cp_" + ulid.Make().String()
		}
		if seen[p.ID] {
			return nil, fmt.Errorf("custom provider: duplicate id %q", p.ID)
		}
		seen[p.ID] = true
	}
	return list, nil
}

// LoadCustomProviders membaca daftar dari settings DB.
func LoadCustomProviders(settings map[string]string) ([]CustomProvider, error) {
	return ParseCustomProviders(settings[SettingCustomProviders])
}

// ActiveCustom mengembalikan provider custom yang aktif (bila ada).
func ActiveCustom(settings map[string]string) (CustomProvider, bool) {
	id := unquoteRaw(settings[SettingCustomActive])
	if id == "" {
		return CustomProvider{}, false
	}
	list, err := ParseCustomProviders(settings[SettingCustomProviders])
	if err != nil {
		return CustomProvider{}, false
	}
	for _, p := range list {
		if p.ID == id {
			return p, true
		}
	}
	return CustomProvider{}, false
}

func unquoteRaw(raw string) string {
	var s string
	if json.Unmarshal([]byte(raw), &s) == nil {
		return s
	}
	return strings.TrimSpace(raw)
}

// ListModelsAt memanggil GET <baseURL>/models — varian eksplisit untuk
// endpoint custom (ListModels tetap memakai endpoint Developer API).
// Redirects are blocked and all failures carry a classified, redacted error.
func ListModelsAt(ctx context.Context, baseURL, key string) ([]ModelInfo, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, &FailureError{Kind: FailureNotConfigured, Message: "base URL is empty"}
	}
	canonical, err := CanonicalEndpoint(baseURL)
	if err != nil {
		return nil, &FailureError{Kind: FailureConnection, Message: "invalid provider base URL"}
	}
	if IsManagedEndpoint(canonical) {
		return nil, &FailureError{
			Kind:    FailureConnection,
			Message: "custom provider endpoint collides with the managed Agent1337 Developer API endpoint",
		}
	}
	// Key kosong DIBOLEHKAN untuk server lokal tanpa auth (Ollama dsb).
	ctx, cancel := context.WithTimeout(ctx, TimeoutHTTP)
	defer cancel()
	target := canonical + "/models"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, &FailureError{Kind: FailureConnection, Message: "invalid provider request URL"}
	}
	req.Header.Set("Accept", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := HTTPClient().Do(req)
	if err != nil {
		return nil, safeTransportError("provider unreachable", err, key)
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
			Message: "invalid /models response from provider",
			Cause:   err,
		}
	}
	return parsed.Data, nil
}

// EffectiveChatEndpoint memutuskan endpoint chat: provider custom aktif
// menang atas Developer API (dan override env tetap tertinggi untuk
// dev/test — jalur AGENT1337_API_BASE_URL eksplisit menang semuanya).
func EffectiveChatEndpoint(settings map[string]string) (baseURL, apiKey string) {
	base, key, _ := EffectiveChatEndpointInfo(settings)
	return base, key
}

// EffectiveChatEndpointInfo seperti EffectiveChatEndpoint, ditambah
// penanda apakah endpoint milik custom provider aktif. Pemanggil wajib
// memakai penanda ini untuk memilih sumber credential: custom memakai
// APIKey-nya apa adanya (kosong = tanpa auth, jangan fallback ke managed),
// sedangkan override/managed memakai managed credential.
func EffectiveChatEndpointInfo(settings map[string]string) (baseURL, apiKey string, custom bool) {
	if v := os.Getenv("AGENT1337_API_BASE_URL"); v != "" {
		return v, "", false
	}
	if p, ok := ActiveCustom(settings); ok {
		return p.BaseURL, p.APIKey, true
	}
	return EffectiveBaseURL(), "", false
}
