package providerapi

// Custom provider (BYO endpoint, issue: user freedom): daftar provider
// OpenAI-compatible atau Anthropic Messages (Ollama, LM Studio, vLLM,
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

// ProtocolAnthropic selects the Messages API. Omitted protocol preserves
// the OpenAI-compatible contract of all existing connections and presets.
const ProtocolAnthropic = "anthropic"

func (p CustomProvider) endpoint() (string, error) {
	if p.Protocol != "" && p.Protocol != ProtocolAnthropic {
		return "", errors.New("unsupported custom provider protocol")
	}
	base, err := ValidateCustomProviderEndpoint(p.BaseURL)
	if err == nil && p.Protocol == ProtocolAnthropic {
		u, _ := url.Parse(base)
		switch path.Base(strings.ToLower(u.Path)) {
		case "messages", "models", "completions":
			return "", errors.New("use the API base URL without a method path")
		}
	}
	return base, err
}

// CustomProvider describes a user-defined endpoint.
type CustomProvider struct {
	Protocol string `json:"protocol,omitempty"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	BaseURL  string `json:"baseUrl"` // http(s)://host[:port]/v1 — tanpa /chat/completions
	APIKey   string `json:"apiKey"`  // boleh kosong (mis. Ollama lokal)
	Model    string `json:"model"`   // model terpilih; kosong = entri pertama /models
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

// ParseCustomProviders membaca + memvalidasi daftar request/impor.
// Config rusak/kosong = daftar kosong / error (provider hilang ≠ app rusak).
// Persisted catalogs are inspected tolerantly by InspectCustomProviders so
// one invalid legacy entry does not destroy recovery of the valid entries.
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
		canonical, err := p.endpoint()
		if err != nil {
			return nil, fmt.Errorf("custom provider %q: %s", p.Name, err.Error())
		}
		p.BaseURL = canonical
		p.ClearAPIKey = false
		p.ID = strings.TrimSpace(p.ID)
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

// LoadCustomProviders parses settings strictly. Used by legacy/import
// validation paths; persisted catalog recovery uses InspectCustomProviders.
func LoadCustomProviders(settings map[string]string) ([]CustomProvider, error) {
	return ParseCustomProviders(settings[SettingCustomProviders])
}

// CustomProviderIssue describes one persisted entry that cannot be used.
// Metadata is sanitized (no raw credentials or URL userinfo/query/fragment)
// so it can be shown safely in the recovery UI.
type CustomProviderIssue struct {
	Index   int    `json:"index"`
	ID      string `json:"id,omitempty"`
	Name    string `json:"name,omitempty"`
	BaseURL string `json:"baseUrl,omitempty"`
	Model   string `json:"model,omitempty"`
	Error   string `json:"error"`
}

// CustomCatalogInspection is a tolerant view of persisted custom providers.
type CustomCatalogInspection struct {
	Providers []CustomProvider
	Issues    []CustomProviderIssue
	Malformed bool
}

// DecodeCustomProviderEntries decodes the persisted settings wrapper and
// returns the raw JSON array entries without validating individual entries.
func DecodeCustomProviderEntries(raw string) (entries []json.RawMessage, malformed bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, false
	}
	var s string
	if err := json.Unmarshal([]byte(raw), &s); err == nil {
		raw = strings.TrimSpace(s)
		if raw == "" {
			return nil, false
		}
	}
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		return nil, true
	}
	return entries, false
}

// Count IDs independently of other fields so a malformed sibling cannot
// silently share a provider's credential identity.
func customEntryID(entry json.RawMessage) string {
	var identity struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(entry, &identity)
	return strings.TrimSpace(identity.ID)
}

// InspectCustomProviders parses persisted entries tolerantly: valid entries
// are returned canonicalized, while invalid entries are isolated as issues
// with their original positions preserved. A malformed JSON document is
// reported as Malformed rather than silently treated as an empty catalog.
func InspectCustomProviders(raw string) CustomCatalogInspection {
	entries, malformed := DecodeCustomProviderEntries(raw)
	if malformed {
		return CustomCatalogInspection{
			Malformed: true,
			Issues: []CustomProviderIssue{{
				Index: -1,
				Error: "saved custom provider configuration is malformed JSON",
			}},
		}
	}
	out := CustomCatalogInspection{Providers: []CustomProvider{}}
	counts := make(map[string]int, len(entries))
	for _, entry := range entries {
		counts[customEntryID(entry)]++
	}
	for i, entry := range entries {
		var p CustomProvider
		if err := json.Unmarshal(entry, &p); err != nil {
			out.Issues = append(out.Issues, CustomProviderIssue{
				Index: i,
				Error: "custom provider entry is not a valid object",
			})
			continue
		}
		id := strings.TrimSpace(p.ID)
		name := strings.TrimSpace(p.Name)
		model := strings.TrimSpace(p.Model)
		issue := CustomProviderIssue{
			Index:   i,
			ID:      id,
			Name:    name,
			BaseURL: SanitizedURL(p.BaseURL),
			Model:   model,
		}
		if id == "" {
			issue.Error = "custom provider is missing an id"
			out.Issues = append(out.Issues, issue)
			continue
		}
		if counts[id] > 1 {
			issue.Error = fmt.Sprintf("custom provider id %q is duplicated", id)
			out.Issues = append(out.Issues, issue)
			continue
		}
		p.ID = id
		p.Name = name
		p.Model = model
		p.ClearAPIKey = false
		if name == "" {
			issue.Error = "custom provider: name is required"
			out.Issues = append(out.Issues, issue)
			continue
		}
		canonical, err := p.endpoint()
		if err != nil {
			issue.Error = err.Error()
			out.Issues = append(out.Issues, issue)
			continue
		}
		p.BaseURL = canonical
		out.Providers = append(out.Providers, p)
	}
	return out
}

// UpdateCustomProviderRaw updates one provider entry in persisted raw JSON
// while preserving every other entry byte-for-byte as far as encoding/json
// preserves RawMessage. Used for model writes so invalid inactive entries
// are not accidentally dropped.
func UpdateCustomProviderRaw(raw, id string, mutate func(*CustomProvider) error) (string, error) {
	entries, malformed := DecodeCustomProviderEntries(raw)
	if malformed {
		return "", errors.New("saved custom provider configuration is malformed")
	}
	id = strings.TrimSpace(id)
	matches := 0
	for _, entry := range entries {
		if customEntryID(entry) == id {
			matches++
		}
	}
	if matches > 1 {
		return "", fmt.Errorf("custom provider id %q is duplicated", id)
	}
	for i, entry := range entries {
		var p CustomProvider
		if err := json.Unmarshal(entry, &p); err != nil {
			continue
		}
		if strings.TrimSpace(p.ID) != id {
			continue
		}
		if err := mutate(&p); err != nil {
			return "", err
		}
		p.ID = id
		p.Name = strings.TrimSpace(p.Name)
		p.Model = strings.TrimSpace(p.Model)
		p.ClearAPIKey = false
		encoded, err := json.Marshal(p)
		if err != nil {
			return "", err
		}
		entries[i] = encoded
		out, err := json.Marshal(entries)
		if err != nil {
			return "", err
		}
		return string(out), nil
	}
	return "", fmt.Errorf("custom provider %q not found", id)
}

// MergeCustomCatalog merges valid updated providers with retained invalid
// persisted entries. Unless dropInvalid is explicitly requested, invalid raw
// entries are preserved and their IDs remain reserved so edits
// to unaffected providers never delete malformed/legacy data.
func MergeCustomCatalog(providers []CustomProvider, storedRaw string, dropInvalid bool) (string, error) {
	entryOut := make([]json.RawMessage, 0, len(providers))
	newIDs := make(map[string]bool, len(providers))
	for _, p := range providers {
		encoded, err := json.Marshal(p)
		if err != nil {
			return "", err
		}
		entryOut = append(entryOut, encoded)
		newIDs[p.ID] = true
	}
	if dropInvalid {
		out, err := json.Marshal(entryOut)
		return string(out), err
	}
	inspection := InspectCustomProviders(storedRaw)
	if inspection.Malformed {
		return "", errors.New("saved custom provider configuration is malformed — explicitly repair it before saving")
	}
	if len(inspection.Issues) == 0 {
		out, err := json.Marshal(entryOut)
		return string(out), err
	}
	entries, malformed := DecodeCustomProviderEntries(storedRaw)
	if malformed {
		return "", errors.New("saved custom provider configuration is malformed")
	}
	invalid := map[int]bool{}
	for _, issue := range inspection.Issues {
		if issue.Index >= 0 {
			invalid[issue.Index] = true
		}
	}
	for i, entry := range entries {
		if !invalid[i] {
			continue
		}
		if id := customEntryID(entry); id != "" && newIDs[id] {
			return "", fmt.Errorf("custom provider id %q conflicts with an invalid entry — repair the catalog first", id)
		}
		entryOut = append(entryOut, entry)
	}
	out, err := json.Marshal(entryOut)
	return string(out), err
}

// CustomRouteState distinguishes absence of an explicit custom route from
// malformed/missing/invalid explicitly selected routes.
type CustomRouteState string

const (
	CustomRouteNone           CustomRouteState = "none"
	CustomRouteValid          CustomRouteState = "valid"
	CustomRouteInvalidCatalog CustomRouteState = "invalid_catalog"
	CustomRouteActiveMissing  CustomRouteState = "active_missing"
	CustomRouteActiveInvalid  CustomRouteState = "active_invalid"
)

// CustomRouteResolution is the fail-closed result of resolving the explicit
// custom-active setting against persisted catalog state.
type CustomRouteResolution struct {
	State    CustomRouteState
	Provider CustomProvider
	Error    string
}

func activeDisplayName(name, id string) string {
	if strings.TrimSpace(name) != "" {
		return strings.TrimSpace(name)
	}
	return id
}

// ResolveCustomRoute resolves the explicit provider.custom_active setting.
// It never falls back to the managed route when an explicit active ID is
// present but malformed, invalid, or missing.
func ResolveCustomRoute(settings map[string]string) CustomRouteResolution {
	activeID := unquoteRaw(settings[SettingCustomActive])
	if activeID == "" {
		return CustomRouteResolution{State: CustomRouteNone}
	}
	inspection := InspectCustomProviders(settings[SettingCustomProviders])
	if inspection.Malformed {
		return CustomRouteResolution{
			State: CustomRouteInvalidCatalog,
			Error: "saved custom provider configuration is malformed — repair or deactivate the active provider in Settings",
		}
	}
	for _, p := range inspection.Providers {
		if p.ID == activeID {
			return CustomRouteResolution{State: CustomRouteValid, Provider: p}
		}
	}
	for _, issue := range inspection.Issues {
		if issue.ID == activeID {
			return CustomRouteResolution{
				State: CustomRouteActiveInvalid,
				Error: fmt.Sprintf("active custom provider %q is invalid: %s — repair or deactivate it in Settings",
					activeDisplayName(issue.Name, activeID), issue.Error),
			}
		}
	}
	return CustomRouteResolution{
		State: CustomRouteActiveMissing,
		Error: fmt.Sprintf("active custom provider %q is missing from the saved catalog — repair or deactivate it in Settings", activeID),
	}
}

// ActiveCustom returns the valid explicitly active custom provider, if any.
// Callers that need to distinguish no-custom-route from an invalid/missing
// active route must use ResolveCustomRoute.
func ActiveCustom(settings map[string]string) (CustomProvider, bool) {
	res := ResolveCustomRoute(settings)
	if res.State != CustomRouteValid {
		return CustomProvider{}, false
	}
	return res.Provider, true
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
	return ListModelsFor(ctx, baseURL, key, "")
}

// SetProviderHeaders keeps authentication identical for discovery and inference.
func SetProviderHeaders(req *http.Request, protocol, key string) error {
	switch protocol {
	case ProtocolAnthropic:
		req.Header.Set("anthropic-version", "2023-06-01")
		if key != "" {
			req.Header.Set("x-api-key", key)
		}
	case "":
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
	default:
		return &FailureError{Kind: FailureConfiguration, Message: "unsupported custom provider protocol"}
	}
	return nil
}

// ListModelsFor discovers models only on the configured origin and protocol.
func ListModelsFor(ctx context.Context, baseURL, key, protocol string) ([]ModelInfo, error) {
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
	var models []ModelInfo
	// Never follow an endpoint-supplied pagination URL or treat partial lists as complete.
	for page := 0; page < 20; page++ {
		result, err := getModelsPage(ctx, target, key, protocol)
		if page > 0 && IsDiscoveryUnsupported(err) {
			// The first page already proved discovery is supported. A bad
			// cursor must not authorize a manual-model confirmation.
			break
		}
		if err != nil {
			return nil, err
		}
		models = append(models, result.Data...)
		if protocol != ProtocolAnthropic || !result.HasMore {
			return models, nil
		}
		if result.LastID == "" || len(result.Data) == 0 {
			break
		}
		next := canonical + "/models?after_id=" + url.QueryEscape(result.LastID)
		if next == target {
			break
		}
		target = next
	}
	return nil, &FailureError{Kind: FailureVerificationUnavailable, Message: "incomplete provider model list"}
}

type modelsPage struct {
	modelsResponse
	HasMore bool   `json:"has_more"`
	LastID  string `json:"last_id"`
}

func getModelsPage(ctx context.Context, target, key, protocol string) (*modelsPage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, &FailureError{Kind: FailureConnection, Message: "invalid provider request URL"}
	}
	req.Header.Set("Accept", "application/json")
	if err := SetProviderHeaders(req, protocol, key); err != nil {
		return nil, err
	}
	resp, err := HTTPClient().Do(req)
	if err != nil {
		return nil, safeTransportError("provider unreachable", err, key)
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err := interpretStatus(resp.StatusCode, body, key); err != nil {
		return nil, err
	}
	if readErr != nil || len(body) > 1<<20 {
		return nil, &FailureError{Kind: FailureVerificationUnavailable, Message: "incomplete provider model list"}
	}
	var parsed modelsPage
	var dst any = &parsed.modelsResponse
	if protocol == ProtocolAnthropic {
		dst = &parsed
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return nil, &FailureError{
			Kind:    FailureVerificationUnavailable,
			Message: "invalid /models response from provider",
			Cause:   err,
		}
	}
	return &parsed, nil
}

// EffectiveChatEndpoint returns the resolved endpoint and credential for
// the active route, returning a safe configuration error for invalid or
// missing explicitly active custom routes.
func EffectiveChatEndpoint(settings map[string]string) (baseURL, apiKey string, err error) {
	base, key, _, err := EffectiveChatEndpointInfo(settings)
	return base, key, err
}

// EffectiveChatEndpointInfo resolves the runtime chat route:
//   - explicit dev/test AGENT1337_API_BASE_URL override wins;
//   - no explicit custom active setting -> managed Developer API;
//   - valid active custom -> its canonical endpoint + own credential;
//   - invalid/missing/malformed explicit active custom -> error (never a
//     silent managed fallback and never an unintended outbound request).
func EffectiveChatEndpointInfo(settings map[string]string) (baseURL, apiKey string, custom bool, err error) {
	if v := os.Getenv("AGENT1337_API_BASE_URL"); v != "" {
		return v, "", false, nil
	}
	res := ResolveCustomRoute(settings)
	switch res.State {
	case CustomRouteNone:
		return EffectiveBaseURL(), "", false, nil
	case CustomRouteValid:
		if IsManagedEndpoint(res.Provider.BaseURL) {
			return "", "", true, &FailureError{
				Kind:    FailureConfiguration,
				Message: "custom provider endpoint collides with the managed Agent1337 Developer API endpoint — repair or deactivate it in Settings",
			}
		}
		return res.Provider.BaseURL, res.Provider.APIKey, true, nil
	default:
		return "", "", true, &FailureError{
			Kind:    FailureConfiguration,
			Message: res.Error,
		}
	}
}
