package main

// Session-only provider verification and short-lived manual-model
// confirmation records. Nothing here is persisted to SQLite; a restart
// starts at "not checked" until real evidence is collected. Tokens and
// fingerprints never contain raw credentials.

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"agent1337/internal/providerapi"
	"agent1337/internal/store"
)

type providerVerificationRecord struct {
	Fingerprint string
	State       string
	CheckedAt   time.Time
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
// non-reversible fingerprint from a settings snapshot. It fails closed on
// malformed custom provider config.
func providerRouteFromSettings(settings map[string]string) (providerRouteConfig, error) {
	cfg := providerRouteConfig{}
	if cp, ok := providerapi.ActiveCustom(settings); ok {
		cfg.Custom = true
		cfg.CustomID = cp.ID
		cfg.CustomName = cp.Name
		cfg.BaseURL = cp.BaseURL
		cfg.Model = cp.Model
		cfg.APIKey = cp.APIKey
		cfg.Configured = true
		cfg.Fingerprint = providerRouteFingerprint(cfg)
		return cfg, nil
	}
	key, fromEnv := managedProviderKeyFromSettings(settings)
	cfg.BaseURL = providerapi.EffectiveBaseURL()
	cfg.Model = unquoteSetting(settings[settingProviderModel])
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
	write("v1", kind, cfg.CustomID, cfg.BaseURL, cfg.Model, cfg.FromEnvString())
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

// providerVerification returns the truthful verification state for a route
// snapshot. Without matching session evidence the route is "not_checked"
// (or "not_configured" when there is no credential/active provider).
func (a *App) providerVerification(cfg providerRouteConfig) string {
	if !cfg.Configured {
		return providerapi.VerificationNotConfigured
	}
	if cfg.Custom && cfg.Model == "" {
		return providerapi.VerificationModelUnavailable
	}
	a.providerVerifyMu.Lock()
	defer a.providerVerifyMu.Unlock()
	if a.providerVerify.Fingerprint == cfg.Fingerprint && a.providerVerify.State != "" {
		return a.providerVerify.State
	}
	return providerapi.VerificationNotChecked
}

func (a *App) recordProviderVerification(cfg providerRouteConfig, state string) {
	a.providerVerifyMu.Lock()
	a.providerVerify = providerVerificationRecord{
		Fingerprint: cfg.Fingerprint,
		State:       state,
		CheckedAt:   time.Now(),
	}
	a.providerVerifyMu.Unlock()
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
		suffix = "configure it in Settings → API & Provider"
	case providerapi.FailureVerificationUnavailable:
		suffix = "review the endpoint; manual model activation requires explicit confirmation"
	case providerapi.FailureTimeout:
		suffix = "check endpoint connectivity and retry"
	case providerapi.FailureSaveFailed:
		suffix = "review the fields and retry; the previous configuration is unchanged"
	case providerapi.FailureRedirectBlocked:
		suffix = "use the final provider Base URL directly"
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
	a.providerVerify = providerVerificationRecord{}
	a.providerVerifyMu.Unlock()
}

// setModelsCache stores discovered model IDs only for the route fingerprint
// that fetched them, preventing a custom provider's list from leaking into
// the managed picker (and vice versa).
func (a *App) setModelsCache(cfg providerRouteConfig, ids []string) {
	a.modelsMu.Lock()
	a.modelsCache = append([]string(nil), ids...)
	a.modelsCacheKey = cfg.Fingerprint
	a.modelsMu.Unlock()
}

func (a *App) cachedModels(cfg providerRouteConfig) []string {
	a.modelsMu.RLock()
	defer a.modelsMu.RUnlock()
	if a.modelsCacheKey != cfg.Fingerprint {
		return nil
	}
	return append([]string(nil), a.modelsCache...)
}

func (a *App) clearModelsCache() {
	a.modelsMu.Lock()
	a.modelsCache = nil
	a.modelsCacheKey = ""
	a.modelsMu.Unlock()
}

// customProviderFingerprint binds a manual-model confirmation token to the
// exact saved custom provider configuration (ID, canonical endpoint, model,
// and a one-way credential digest). No credential is stored in the record.
func customProviderFingerprint(cp CustomProviderForFingerprint) string {
	h := sha256.New()
	for _, part := range []string{"v1", cp.ID, cp.BaseURL, cp.Model} {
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
	ID      string
	BaseURL string
	Model   string
	APIKey  string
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
