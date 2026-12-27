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
	"net/http"
	"net/url"
	"os"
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
		return nil, fmt.Errorf("config custom provider rusak: %w", err)
	}
	seen := map[string]bool{}
	for i := range list {
		p := &list[i]
		p.Name = strings.TrimSpace(p.Name)
		p.BaseURL = strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
		p.Model = strings.TrimSpace(p.Model)
		if p.Name == "" {
			return nil, errors.New("custom provider: nama kosong")
		}
		u, err := url.Parse(p.BaseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("custom provider %q: base URL harus http(s)://host[:port]/…", p.Name)
		}
		if u.User != nil {
			return nil, fmt.Errorf("custom provider %q: base URL tidak boleh memuat kredensial userinfo — gunakan field API key", p.Name)
		}
		if p.ID == "" {
			p.ID = "cp_" + ulid.Make().String()
		}
		if seen[p.ID] {
			return nil, fmt.Errorf("custom provider: id %q dobel", p.ID)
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

// SanitizedURL removes URL userinfo for display/round-trip defense against
// legacy configs; new configs with userinfo are rejected by ParseCustomProviders.
func SanitizedURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if u.User != nil {
		u.User = nil
	}
	return u.String()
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
func ListModelsAt(ctx context.Context, baseURL, key string) ([]ModelInfo, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, errors.New("base URL kosong")
	}
	// Key kosong DIBOLEHKAN untuk server lokal tanpa auth (Ollama dsb).
	ctx, cancel := context.WithTimeout(ctx, TimeoutHTTP)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/models", nil)
	if err != nil {
		return nil, err
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("provider tidak terjangkau: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err := interpretStatus(resp.StatusCode, body); err != nil {
		return nil, err
	}
	var parsed modelsResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("jawaban /models tidak valid: %w", err)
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
