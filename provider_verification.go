package main

// Session-only provider verification and short-lived manual-model
// confirmation records. Nothing here is persisted to SQLite; a restart
// starts at "not checked" until real evidence is collected. Tokens and
// fingerprints never contain raw credentials.

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"agent1337/internal/llm"
	"agent1337/internal/providerapi"
	"agent1337/internal/store"
)

type providerVerificationRecord struct {
	Fingerprint string
	State       string
	CheckedAt   time.Time
	Seq         uint64
}

type providerConfirmationRecord struct {
	ProviderID  string
	Fingerprint string
	ExpiresAt   time.Time
}

type providerRouteConfig struct {
	Custom      bool
	CustomID    string
	CustomName  string
	Protocol    string
	BaseURL     string
	Model       string
	APIKey      string
	FromEnv     bool
	Configured  bool
	Fingerprint string
}

const (
	providerConfirmationTTL   = 2 * time.Minute
	providerConfirmationLimit = 128
)

// providerRouteFromSettings derives the active provider route and a
// non-reversible fingerprint from a settings snapshot. Explicit active custom
// routes that are malformed, invalid, or missing fail closed instead of
// silently falling back to the managed provider.
func providerRouteFromSettings(settings map[string]string) (providerRouteConfig, error) {
	cfg := providerRouteConfig{}
	res := providerapi.ResolveCustomRoute(settings)
	switch res.State {
	case providerapi.CustomRouteValid:
		cp := res.Provider
		cfg.Custom = true
		cfg.CustomID = cp.ID
		cfg.CustomName = cp.Name
		cfg.Protocol = cp.Protocol
		cfg.BaseURL = cp.BaseURL
		cfg.Model = cp.Model
		cfg.APIKey = cp.APIKey
		cfg.Configured = true
		cfg.Fingerprint = providerRouteFingerprint(cfg)
		return cfg, nil
	case providerapi.CustomRouteNone:
		// fall through to managed route
	default:
		return providerRouteConfig{}, &providerapi.FailureError{
			Kind:    providerapi.FailureConfiguration,
			Message: res.Error,
		}
	}
	key, fromEnv := managedProviderKeyFromSettings(settings)
	cfg.BaseURL = providerapi.EffectiveBaseURL()
	cfg.Model = strings.TrimSpace(unquoteSetting(settings[settingProviderModel]))
	cfg.APIKey = key
	cfg.FromEnv = fromEnv
	cfg.Configured = key != ""
	cfg.Fingerprint = providerRouteFingerprint(cfg)
	return cfg, nil
}

func providerRouteFingerprint(cfg providerRouteConfig) string {
	h := sha256.New()
	write := func(parts ...string) {
		for _, p := range parts {
			h.Write([]byte(p))
			h.Write([]byte{0})
		}
	}
	kind := "managed"
	if cfg.Custom {
		kind = "custom"
	}
	write("v1", kind, cfg.Protocol, cfg.CustomID, cfg.BaseURL, cfg.Model, cfg.FromEnvString())
	if cfg.APIKey != "" {
		write("key", providerapi.SecretFingerprint(cfg.APIKey))
	} else {
		write("keyless")
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (c providerRouteConfig) FromEnvString() string {
	if c.FromEnv {
		return "env"
	}
	return "stored"
}

// beginProviderVerification allocates a monotonic generation for a
// verification operation. Results from older generations cannot overwrite
// newer route evidence or resurrect evidence after invalidation.
func (a *App) beginProviderVerification() uint64 {
	a.providerVerifyMu.Lock()
	defer a.providerVerifyMu.Unlock()
	a.providerVerifySeq++
	return a.providerVerifySeq
}

// providerVerification returns the truthful verification state for a route
// snapshot. Matching session evidence wins; without it a missing selected
// model is model_unavailable and a configured route is not_checked.
func (a *App) providerVerification(cfg providerRouteConfig) string {
	if !cfg.Configured {
		return providerapi.VerificationNotConfigured
	}
	a.providerVerifyMu.Lock()
	state := ""
	if rec, ok := a.providerVerify[cfg.Fingerprint]; ok && rec.State != "" {
		state = rec.State
	}
	a.providerVerifyMu.Unlock()
	if state != "" {
		return state
	}
	if cfg.Model == "" {
		return providerapi.VerificationModelUnavailable
	}
	return providerapi.VerificationNotChecked
}

func (a *App) recordProviderVerificationAt(seq uint64, cfg providerRouteConfig, state string) {
	a.providerVerifyMu.Lock()
	defer a.providerVerifyMu.Unlock()
	if seq < a.providerVerifyFloor {
		return
	}
	if a.providerVerify == nil {
		a.providerVerify = make(map[string]providerVerificationRecord)
	}
	if existing, ok := a.providerVerify[cfg.Fingerprint]; ok && existing.Seq > seq {
		return
	}
	a.providerVerify[cfg.Fingerprint] = providerVerificationRecord{
		Fingerprint: cfg.Fingerprint,
		State:       state,
		CheckedAt:   time.Now(),
		Seq:         seq,
	}
	// Bound session-only evidence; drop oldest generations first.
	for len(a.providerVerify) > 64 {
		var oldestKey string
		var oldestSeq uint64
		for key, rec := range a.providerVerify {
			if oldestKey == "" || rec.Seq < oldestSeq {
				oldestKey, oldestSeq = key, rec.Seq
			}
		}
		if oldestKey == "" {
			break
		}
		delete(a.providerVerify, oldestKey)
	}
}

// recordProviderVerification records state for an operation that completed
// synchronously (mutation/activation), using a fresh generation.
func (a *App) recordProviderVerification(cfg providerRouteConfig, state string) {
	a.recordProviderVerificationAt(a.beginProviderVerification(), cfg, state)
}

// providerErrorGuidance appends consistent English recovery guidance to a
// classified provider error while redacting credentials. Callers surface the
// result in UI/audit; the underlying error classification is preserved where
// callers still need it.
func providerErrorGuidance(err error, secrets ...string) string {
	if err == nil {
		return ""
	}
	msg := redactSecretText(err.Error(), secrets...)
	kind, _ := providerapi.ClassifyFailure(err)
	suffix := ""
	switch kind {
	case providerapi.FailureAuth:
		suffix = "check the API key and try again"
	case providerapi.FailureConnection:
		suffix = "check the Base URL and endpoint connectivity, then try again"
	case providerapi.FailureModelUnavailable:
		suffix = "choose a model offered by the active provider"
	case providerapi.FailureNotConfigured:
		suffix = "configure it in Settings → AI Runtime"
	case providerapi.FailureVerificationUnavailable:
		suffix = "review the endpoint; manual model activation requires explicit confirmation"
	case providerapi.FailureTimeout:
		suffix = "check endpoint connectivity and retry"
	case providerapi.FailureSaveFailed:
		suffix = "review the fields and retry; the previous configuration is unchanged"
	case providerapi.FailureRedirectBlocked:
		suffix = "use the final provider Base URL directly"
	case providerapi.FailureConfiguration:
		suffix = "review or repair the saved provider configuration in Settings → AI Runtime"
	case providerapi.FailureProvider:
		suffix = "review the provider account, quota/rate limits, and endpoint configuration, then retry"
	}
	if suffix == "" || strings.Contains(msg, suffix) {
		return msg
	}
	return msg + " — " + suffix
}

func (a *App) clearProviderVerification() {
	a.providerVerifyMu.Lock()
	a.providerVerify = nil
	a.providerVerifySeq++
	a.providerVerifyFloor = a.providerVerifySeq
	a.providerVerifyMu.Unlock()
}

type modelsCacheEntry struct {
	seq          uint64
	ids          []string
	capabilities providerapi.ModelCapabilities
}

// setModelsCache stores discovered model IDs by route fingerprint so a late
// response for an older route cannot overwrite or leak into the active route.
func (a *App) setModelsCache(cfg providerRouteConfig, models []providerapi.ModelInfo) {
	a.setModelsCacheAt(a.beginProviderVerification(), cfg, models)
}

func (a *App) setModelsCacheAt(seq uint64, cfg providerRouteConfig, models []providerapi.ModelInfo) {
	a.modelsMu.Lock()
	defer a.modelsMu.Unlock()
	if seq <= a.modelsFloor || seq <= a.modelsCache[cfg.Fingerprint].seq {
		return
	}
	if a.modelsCache == nil {
		a.modelsCache = make(map[string]modelsCacheEntry)
	}
	a.modelsCache[cfg.Fingerprint] = modelsCacheEntry{
		seq: seq,
		ids: providerapi.ModelIDs(models),
		capabilities: providerapi.ModelCapabilities{
			ImageInput:       providerapi.ModelImageSupport(models, cfg.Model),
			ReasoningEfforts: providerapi.ModelReasoningEfforts(models, cfg.Model, cfg.Protocol),
			ContextLimits:    providerapi.ContextLimitsForModel(models, cfg.Model),
		},
	}
	for len(a.modelsCache) > 64 {
		for key := range a.modelsCache {
			if key != cfg.Fingerprint {
				delete(a.modelsCache, key)
				break
			}
		}
	}
}

func (a *App) cachedModels(cfg providerRouteConfig) ([]string, providerapi.ModelCapabilities) {
	a.modelsMu.RLock()
	defer a.modelsMu.RUnlock()
	entry := a.modelsCache[cfg.Fingerprint]
	capabilities := entry.capabilities
	capabilities.ReasoningEfforts = slices.Clone(capabilities.ReasoningEfforts)
	return slices.Clone(entry.ids), capabilities
}

func (a *App) chatModelCapabilities(settings map[string]string, client llm.Config) providerapi.ModelCapabilities {
	route, err := providerRouteFromSettings(settings)
	if err != nil || a == nil || route.BaseURL != client.BaseURL || route.Protocol != client.Protocol ||
		route.Model != client.Model || route.APIKey != client.APIKey {
		return providerapi.ModelCapabilities{}
	}
	_, capabilities := a.cachedModels(route)
	return capabilities
}

func (a *App) clearModelsCache() {
	a.modelsMu.Lock()
	a.modelsFloor = a.beginProviderVerification()
	a.modelsCache = nil
	a.modelsMu.Unlock()
}

// customCatalogRevision derives an opaque per-process HMAC revision from the
// raw persisted custom catalog + active setting. It changes on any stored
// catalog mutation (including legacy invalid entries) and is safe to expose.
func (a *App) customCatalogRevision(settings map[string]string) string {
	a.providerRevMu.Lock()
	if len(a.providerRevKey) != 32 {
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			sum := sha256.Sum256([]byte(fmt.Sprintf("fallback-%d", time.Now().UnixNano())))
			key = sum[:]
		}
		a.providerRevKey = key
	}
	key := append([]byte(nil), a.providerRevKey...)
	a.providerRevMu.Unlock()
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(settings[providerapi.SettingCustomProviders]))
	mac.Write([]byte{0})
	mac.Write([]byte(settings[providerapi.SettingCustomActive]))
	return hex.EncodeToString(mac.Sum(nil))
}

// customProviderFingerprint binds a manual-model confirmation token to the
// exact saved custom provider configuration (ID, canonical endpoint, model,
// and a one-way credential digest). No credential is stored in the record.
func customProviderFingerprint(cp CustomProviderForFingerprint) string {
	h := sha256.New()
	for _, part := range []string{"v1", cp.Protocol, cp.ID, cp.BaseURL, cp.Model} {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	if cp.APIKey != "" {
		h.Write([]byte("key:" + providerapi.SecretFingerprint(cp.APIKey)))
	} else {
		h.Write([]byte("keyless"))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// CustomProviderForFingerprint is a narrow view used to avoid importing the
// providerapi type into every fingerprint call site.
type CustomProviderForFingerprint struct {
	Protocol string
	ID       string
	BaseURL  string
	Model    string
	APIKey   string
}

func cloneSettingsWith(settings map[string]string, set map[string]string, del []string) map[string]string {
	out := make(map[string]string, len(settings)+len(set))
	for k, v := range settings {
		out[k] = v
	}
	for _, k := range del {
		delete(out, k)
	}
	for k, v := range set {
		out[k] = v
	}
	return out
}

func settingsWatched(settings map[string]string, keys ...string) map[string]string {
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		out[k] = settings[k]
	}
	return out
}

func isSettingsConflict(err error) bool {
	return errors.Is(err, store.ErrSettingsConflict)
}

func verificationForFailure(kind providerapi.FailureKind) string {
	switch kind {
	case providerapi.FailureAuth:
		return providerapi.VerificationAuthFailed
	case providerapi.FailureModelUnavailable:
		return providerapi.VerificationModelUnavailable
	case providerapi.FailureNotConfigured:
		return providerapi.VerificationNotConfigured
	case providerapi.FailureRedirectBlocked:
		return providerapi.VerificationRedirectBlocked
	case providerapi.FailureTimeout:
		return providerapi.VerificationTimeout
	case providerapi.FailureVerificationUnavailable:
		return providerapi.VerificationVerificationUnavailable
	case providerapi.FailureConfiguration:
		return providerapi.VerificationConfigurationError
	default:
		return providerapi.VerificationConnectionFailed
	}
}

// issueProviderConfirmation creates a short-lived, one-time opaque token
// bound to the provider ID and exact route fingerprint. The record stores no
// credentials and is held only in memory.
func (a *App) issueProviderConfirmation(providerID, fingerprint string) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", errors.New("could not create confirmation token")
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	now := time.Now()
	a.providerConfirmMu.Lock()
	defer a.providerConfirmMu.Unlock()
	if a.providerConfirms == nil {
		a.providerConfirms = make(map[string]providerConfirmationRecord)
	}
	// Drop expired entries and enforce a bounded in-memory map.
	for key, rec := range a.providerConfirms {
		if now.After(rec.ExpiresAt) {
			delete(a.providerConfirms, key)
		}
	}
	if len(a.providerConfirms) >= providerConfirmationLimit {
		var oldestKey string
		var oldest time.Time
		for key, rec := range a.providerConfirms {
			if oldestKey == "" || rec.ExpiresAt.Before(oldest) {
				oldestKey, oldest = key, rec.ExpiresAt
			}
		}
		if oldestKey != "" {
			delete(a.providerConfirms, oldestKey)
		}
	}
	a.providerConfirms[token] = providerConfirmationRecord{
		ProviderID:  providerID,
		Fingerprint: fingerprint,
		ExpiresAt:   now.Add(providerConfirmationTTL),
	}
	return token, nil
}

// consumeProviderConfirmation validates and single-use consumes a token.
// Stale, expired, mismatched, replayed, or unknown tokens are rejected.
func (a *App) consumeProviderConfirmation(token, providerID, fingerprint string) bool {
	token = strings.TrimSpace(token)
	if token == "" {
		return false
	}
	now := time.Now()
	a.providerConfirmMu.Lock()
	defer a.providerConfirmMu.Unlock()
	rec, ok := a.providerConfirms[token]
	if !ok {
		return false
	}
	delete(a.providerConfirms, token)
	if now.After(rec.ExpiresAt) || rec.ProviderID != providerID || rec.Fingerprint != fingerprint {
		return false
	}
	return true
}

func (a *App) clearProviderConfirmations() {
	a.providerConfirmMu.Lock()
	a.providerConfirms = nil
	a.providerConfirmMu.Unlock()
}
