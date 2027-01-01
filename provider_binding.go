package main

// provider_binding.go — binding provider LLM: aktivasi Developer API,
// daftar/pilihan model, saldo, dan test koneksi. Provider custom (BYO)
// tetap di custom_provider_binding.go; keduanya berbagi helper settings.

import (
	"fmt"
	"os"
	"strings"
	"time"

	"agent1337/internal/audit"
	"agent1337/internal/providerapi"
)

// ============ provider (LLM) ============

const (
	settingProviderBaseURL = "provider.base_url" // legacy: tidak ditulis/dibaca lagi (PLAN/09)
	settingProviderModel   = "provider.model"
	settingProviderAPIKey  = "provider.api_key"
)

// ProviderInfo status provider aktif (key tidak pernah keluar utuh).
type ProviderInfo struct {
	Protocol string `json:"protocol,omitempty"`
	BaseURL  string `json:"baseUrl"`
	Model    string `json:"model"`
	HasKey   bool   `json:"hasKey"`
	KeyMask  string `json:"keyMask,omitempty"`
	FromEnv  bool   `json:"fromEnv,omitempty"` // key berasal dari env, bukan settings
	// Models adalah daftar model untuk route aktif yang di-cache pada sesi
	// ini. Kosong bila belum pernah discovery. Cache terikat ke fingerprint
	// route sehingga daftar custom tidak pernah bocor ke managed (dan sebaliknya).
	Models           []string                 `json:"models,omitempty"`
	ImageInput       providerapi.ImageSupport `json:"imageInput,omitempty"`
	ReasoningEfforts []string                 `json:"reasoningEfforts"`
	// Custom aktif (BYO endpoint): BaseURL/Key/Model di atas milik provider
	// custom ini, bukan Developer API.
	Custom     bool   `json:"custom,omitempty"`
	CustomName string `json:"customName,omitempty"`
	// Verification is session-only evidence for the active route:
	// endpoint_verified | active_unverified | not_checked |
	// auth_failed | connection_failed | model_unavailable | not_configured |
	// redirect_blocked | timeout | verification_unavailable.
	Verification string `json:"verification"`
}

// managedProviderKeyFromSettings mengembalikan HANYA credential
// Agent1337 Developer API: setting provider.api_key, lalu fallback env
// AGENT1337_API_KEY. fromEnv true hanya bila stored key kosong dan env
// benar-benar berisi nilai. Key provider custom tidak pernah dibaca di
// sini — request ke endpoint lain wajib memakai credential milik endpoint
// tersebut.
func managedProviderKeyFromSettings(settings map[string]string) (key string, fromEnv bool) {
	if k := unquoteSetting(settings[settingProviderAPIKey]); k != "" {
		return k, false
	}
	if k := os.Getenv("AGENT1337_API_KEY"); k != "" {
		return k, true
	}
	return "", false
}

func maskKey(k string) string { return providerapi.MaskSecret(k) }

// ProviderGet mengembalikan status provider aktif: endpoint yang
// menangani giliran berikutnya, model aktif, mask key, dan bukti
// verifikasi sesi. Gagal membaca settings = error fail-closed (UI tidak
// boleh menampilkan status provider palsu).
func (a *App) ProviderGet() (ProviderInfo, error) {
	settings, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return ProviderInfo{}, fmt.Errorf("provider settings could not be read: %w", err)
	}
	cfg, err := providerRouteFromSettings(settings)
	if err != nil {
		return ProviderInfo{}, err
	}
	models, capabilities := a.cachedModels(cfg)
	if base, _, custom, err := providerapi.EffectiveChatEndpointInfo(settings); err != nil || base != cfg.BaseURL || custom != cfg.Custom {
		capabilities = providerapi.ModelCapabilities{}
	}
	info := ProviderInfo{
		Protocol:         cfg.Protocol,
		BaseURL:          providerapi.SanitizedURL(cfg.BaseURL),
		Model:            cfg.Model,
		HasKey:           cfg.APIKey != "",
		KeyMask:          maskKey(cfg.APIKey),
		FromEnv:          cfg.FromEnv,
		Models:           models,
		ImageInput:       capabilities.ImageInput,
		ReasoningEfforts: capabilities.ReasoningEfforts,
		Custom:           cfg.Custom,
		CustomName:       cfg.CustomName,
		Verification:     a.providerVerification(cfg),
	}
	if cfg.Custom {
		// Active custom provider owns its model; never fall back to the
		// managed provider.model preference.
		info.FromEnv = false
	}
	return info, nil
}

// ProviderActivate mengaktifkan aplikasi dengan Developer API key:
// key divalidasi ke GET /v1/models gateway, model dipilih gateway,
// key+model disimpan atomik, dan provider custom aktif dibersihkan dalam
// transaksi yang sama. Kegagalan persistensi tidak pernah dilaporkan
// sebagai sukses dan tidak mengubah state sebelumnya.
func (a *App) ProviderActivate(key string) (ProviderInfo, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return ProviderInfo{}, &providerapi.FailureError{
			Kind:    providerapi.FailureNotConfigured,
			Message: "API key is required to activate the Agent1337 Developer API",
		}
	}
	settings, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return ProviderInfo{}, fmt.Errorf("provider settings could not be read: %w", err)
	}
	expected := settingsWatched(settings,
		settingProviderAPIKey, settingProviderModel,
		providerapi.SettingCustomProviders, providerapi.SettingCustomActive)

	models, err := providerapi.ListModels(a.ctx, key)
	if err != nil {
		return ProviderInfo{}, fmt.Errorf("%s", providerErrorGuidance(err, key))
	}
	model, err := providerapi.PickModel(models)
	if err != nil {
		return ProviderInfo{}, &providerapi.FailureError{
			Kind:    providerapi.FailureModelUnavailable,
			Message: "the Developer API returned no models",
		}
	}
	set := map[string]string{
		settingProviderAPIKey: marshalSetting(key),
		settingProviderModel:  marshalSetting(model),
	}
	if err := a.db.ApplySettingsIfUnchanged(a.ctx, expected, set, []string{providerapi.SettingCustomActive}); err != nil {
		if isSettingsConflict(err) {
			return ProviderInfo{}, &providerapi.FailureError{
				Kind:    providerapi.FailureSaveFailed,
				Message: "provider settings changed while activation was in progress; nothing was saved — review and retry",
			}
		}
		return ProviderInfo{}, err
	}

	newSettings := cloneSettingsWith(settings, set, []string{providerapi.SettingCustomActive})
	newCfg, cfgErr := providerRouteFromSettings(newSettings)
	if cfgErr != nil {
		return ProviderInfo{}, cfgErr
	}
	a.clearProviderVerification()
	a.clearProviderConfirmations()
	a.recordProviderVerification(newCfg, providerapi.VerificationEndpointVerified)
	a.setModelsCache(newCfg, models)
	a.audit.Record(audit.EventSettingsChange, "", "", audit.Detail{
		"keys":  []string{settingProviderAPIKey, settingProviderModel},
		"model": redactSecretText(model, key),
	}, audit.OutcomeOk)
	info, err := a.ProviderGet()
	if err != nil {
		return ProviderInfo{}, err
	}
	return info, nil
}

// ProviderModels mengembalikan daftar model yang ditawarkan provider untuk
// route aktif (GET /models). Ini hanya discovery: tidak pernah menimpa
// model pilihan user secara diam-diam. Status verifikasi sesi diperbarui
// jujur (endpoint_verified / model_unavailable).
func (a *App) ProviderModels() ([]string, error) {
	settings, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return nil, fmt.Errorf("provider settings could not be read: %w", err)
	}
	cfg, err := providerRouteFromSettings(settings)
	if err != nil {
		return nil, fmt.Errorf("%s", providerErrorGuidance(err))
	}
	if !cfg.Configured {
		return nil, &providerapi.FailureError{
			Kind:    providerapi.FailureNotConfigured,
			Message: "no Developer API key configured — activate it in Settings",
		}
	}
	verifySeq := a.beginProviderVerification()
	models, err := a.listActiveModels(settings)
	if err != nil {
		kind, _ := providerapi.ClassifyFailure(err)
		a.recordProviderVerificationAt(verifySeq, cfg, verificationForFailure(kind))
		return nil, fmt.Errorf("%s", providerErrorGuidance(err, cfg.APIKey))
	}
	ids := providerapi.ModelIDs(models)
	a.setModelsCacheAt(verifySeq, cfg, models)
	switch {
	case strings.TrimSpace(cfg.Model) == "":
		a.recordProviderVerificationAt(verifySeq, cfg, providerapi.VerificationModelUnavailable)
	case !providerapi.ContainsModel(models, cfg.Model):
		a.recordProviderVerificationAt(verifySeq, cfg, providerapi.VerificationModelUnavailable)
	default:
		a.recordProviderVerificationAt(verifySeq, cfg, providerapi.VerificationEndpointVerified)
	}
	return ids, nil
}

// ProviderSetModel menyimpan model yang dipilih user. Model harus ada
// dalam daftar yang ditawarkan provider aktif. Model custom disimpan hanya
// ke entry custom aktif; preferensi model managed di provider.model tidak
// disentuh oleh route custom (dan sebaliknya). Commit memakai compare-and-swap
// agar aktivasi/perubahan lain yang lebih baru tidak ditimpa.
func (a *App) ProviderSetModel(model string) (ProviderInfo, error) {
	model = strings.TrimSpace(model)
	settings, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return ProviderInfo{}, fmt.Errorf("provider settings could not be read: %w", err)
	}
	cfg, err := providerRouteFromSettings(settings)
	if err != nil {
		return ProviderInfo{}, fmt.Errorf("%s", providerErrorGuidance(err))
	}
	if !cfg.Configured {
		return ProviderInfo{}, &providerapi.FailureError{
			Kind:    providerapi.FailureNotConfigured,
			Message: "no Developer API key configured — activate it in Settings",
		}
	}
	if model == "" {
		return ProviderInfo{}, &providerapi.FailureError{
			Kind:    providerapi.FailureModelUnavailable,
			Message: "model cannot be empty — choose a model offered by the active provider",
		}
	}
	verifySeq := a.beginProviderVerification()
	models, err := a.listActiveModels(settings)
	if err != nil {
		kind, _ := providerapi.ClassifyFailure(err)
		a.recordProviderVerificationAt(verifySeq, cfg, verificationForFailure(kind))
		return ProviderInfo{}, fmt.Errorf("%s", providerErrorGuidance(err, cfg.APIKey))
	}
	if !providerapi.ContainsModel(models, model) {
		// A rejected alternate selection must never mark the currently active
		// valid model unavailable; preserve previous verification state.
		return ProviderInfo{}, &providerapi.FailureError{
			Kind:    providerapi.FailureModelUnavailable,
			Message: fmt.Sprintf("model %q is not offered by the active provider", model),
		}
	}

	expected := settingsWatched(settings,
		settingProviderAPIKey, settingProviderModel,
		providerapi.SettingCustomProviders, providerapi.SettingCustomActive)
	set := map[string]string{}
	auditKey := settingProviderModel
	if cfg.Custom {
		rawUpdated, uerr := providerapi.UpdateCustomProviderRaw(
			settings[providerapi.SettingCustomProviders], cfg.CustomID,
			func(p *providerapi.CustomProvider) error {
				p.Model = model
				return nil
			})
		if uerr != nil {
			if strings.Contains(strings.ToLower(uerr.Error()), "not found") {
				return ProviderInfo{}, &providerapi.FailureError{
					Kind:    providerapi.FailureNotConfigured,
					Message: "the active custom provider no longer exists",
				}
			}
			return ProviderInfo{}, fmt.Errorf("%s", providerErrorGuidance(&providerapi.FailureError{
				Kind: providerapi.FailureConfiguration, Message: uerr.Error(), Cause: uerr,
			}))
		}
		set[providerapi.SettingCustomProviders] = marshalSetting(rawUpdated)
		auditKey = providerapi.SettingCustomProviders
	} else {
		set[settingProviderModel] = marshalSetting(model)
	}
	if err := a.db.ApplySettingsIfUnchanged(a.ctx, expected, set, nil); err != nil {
		if isSettingsConflict(err) {
			return ProviderInfo{}, &providerapi.FailureError{
				Kind:    providerapi.FailureSaveFailed,
				Message: "provider settings changed while selecting a model; nothing was saved — review and retry",
			}
		}
		return ProviderInfo{}, err
	}

	newSettings := cloneSettingsWith(settings, set, nil)
	newCfg, cfgErr := providerRouteFromSettings(newSettings)
	if cfgErr != nil {
		return ProviderInfo{}, cfgErr
	}
	a.clearProviderVerification()
	a.clearProviderConfirmations()
	a.recordProviderVerification(newCfg, providerapi.VerificationEndpointVerified)
	a.setModelsCache(newCfg, models)
	a.audit.Record(audit.EventSettingsChange, "", "", audit.Detail{
		"keys":  []string{auditKey},
		"model": redactSecretText(model, newCfg.APIKey),
	}, audit.OutcomeOk)
	return a.ProviderGet()
}

// ProviderUsage adalah pemakaian yang ditampilkan di Settings.
type ProviderUsage struct {
	Requests    int64    `json:"requests,omitempty"`
	CreditsUsed *float64 `json:"creditsUsed,omitempty"`
	TokensIn    int64    `json:"tokensIn,omitempty"`
	TokensOut   int64    `json:"tokensOut,omitempty"`
}

// ProviderAccount payload ProviderBalance — saldo + usage dari gateway.
type ProviderAccount struct {
	ID            string         `json:"id,omitempty"`
	CreditBalance *float64       `json:"creditBalance,omitempty"`
	Usage         *ProviderUsage `json:"usage,omitempty"`
}

// ProviderBalance mengambil saldo kredit + usage managed Developer API
// dari GET /api/me — hanya berlaku saat route managed aktif. Saat custom
// provider aktif, saldo bukan milik provider tersebut sehingga request
// ditolak tanpa HTTP apa pun (credential custom tidak boleh menyentuh
// gateway managed).
func (a *App) ProviderBalance() (*ProviderAccount, error) {
	settings, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return nil, fmt.Errorf("provider settings could not be read: %w", err)
	}
	res := providerapi.ResolveCustomRoute(settings)
	switch res.State {
	case providerapi.CustomRouteValid:
		return nil, fmt.Errorf("custom provider is active — Developer API balance is unavailable")
	case providerapi.CustomRouteNone:
		// managed route below
	default:
		return nil, fmt.Errorf("%s", providerErrorGuidance(&providerapi.FailureError{
			Kind: providerapi.FailureConfiguration, Message: res.Error,
		}))
	}
	key, _ := managedProviderKeyFromSettings(settings)
	if key == "" {
		return nil, &providerapi.FailureError{
			Kind:    providerapi.FailureNotConfigured,
			Message: "no Developer API key configured — activate it in Settings",
		}
	}
	acct, err := providerapi.GetAccount(a.ctx, key)
	if err != nil {
		return nil, fmt.Errorf("%s", providerErrorGuidance(err, key))
	}
	out := &ProviderAccount{ID: acct.ID, CreditBalance: acct.CreditBalance}
	if acct.Usage != nil {
		out.Usage = &ProviderUsage{
			Requests:    acct.Usage.Requests,
			CreditsUsed: acct.Usage.CreditsUsed,
			TokensIn:    acct.Usage.TokensIn,
			TokensOut:   acct.Usage.TokensOut,
		}
	}
	return out, nil
}

// ProviderTestResult payload ProviderTest with structured failure info.
type ProviderTestResult struct {
	Ok           bool   `json:"ok"`
	LatencyMs    int64  `json:"latencyMs"`
	Error        string `json:"error,omitempty"`
	FailureKind  string `json:"failureKind,omitempty"`
	HTTPStatus   int    `json:"httpStatus,omitempty"`
	Verification string `json:"verification,omitempty"`
}

// ProviderTest menguji provider AKTIF lewat GET /models:
//   - custom aktif: endpoint custom + credential custom (key kosong tetap
//     tanpa header Authorization; tidak pernah fallback ke key managed);
//   - managed aktif: gateway Developer API + credential managed saja.
//
// Error selalu diredaksi dengan credential yang benar-benar dikirim ke
// request tersebut dan diklasifikasikan; hasil disimpan sebagai bukti
// verifikasi sesi, bukan status persisten.
func (a *App) ProviderTest() ProviderTestResult {
	settings, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return ProviderTestResult{
			Ok:           false,
			Error:        "provider settings could not be read",
			FailureKind:  string(providerapi.FailureVerificationUnavailable),
			Verification: providerapi.VerificationVerificationUnavailable,
		}
	}
	cfg, cfgErr := providerRouteFromSettings(settings)
	if cfgErr != nil {
		kind, _ := providerapi.ClassifyFailure(cfgErr)
		state := verificationForFailure(kind)
		return ProviderTestResult{
			Ok:           false,
			Error:        providerErrorGuidance(cfgErr),
			FailureKind:  string(kind),
			Verification: state,
		}
	}
	if !cfg.Configured {
		return ProviderTestResult{
			Ok:           false,
			Error:        "no Developer API key configured — activate it in Settings",
			FailureKind:  string(providerapi.FailureNotConfigured),
			Verification: providerapi.VerificationNotConfigured,
		}
	}

	baseLabel := providerapi.SanitizedURL(cfg.BaseURL)
	auditTarget := ""
	if cfg.Custom {
		auditTarget = "custom_provider"
	}
	verifySeq := a.beginProviderVerification()
	started := time.Now()
	var models []providerapi.ModelInfo
	if cfg.Custom {
		models, err = providerapi.ListModelsFor(a.ctx, cfg.BaseURL, cfg.APIKey, cfg.Protocol)
	} else {
		models, err = providerapi.ListModels(a.ctx, cfg.APIKey)
	}
	latency := time.Since(started)

	finish := func(out ProviderTestResult, outcome string, detail audit.Detail) ProviderTestResult {
		if detail == nil {
			detail = audit.Detail{}
		}
		detail["base_url"] = redactSecretText(baseLabel, cfg.APIKey)
		detail["model"] = redactSecretText(cfg.Model, cfg.APIKey)
		if cfg.Custom {
			detail["name"] = redactSecretText(cfg.CustomName, cfg.APIKey)
		}
		if out.FailureKind != "" {
			detail["failure_kind"] = out.FailureKind
		}
		if out.Verification != "" {
			detail["verification"] = out.Verification
		}
		if out.Error != "" {
			detail["err"] = redactSecretText(out.Error, cfg.APIKey)
		}
		if aerr := a.audit.Record(audit.EventProviderTest, auditTarget, "", detail, outcome); aerr != nil {
			a.logger.Error("app: audit provider test", "err", aerr)
		}
		return out
	}

	if err != nil {
		msg := redactSecretText(err.Error(), cfg.APIKey)
		kind, status := providerapi.ClassifyFailure(err)
		state := verificationForFailure(kind)
		a.recordProviderVerificationAt(verifySeq, cfg, state)
		return finish(ProviderTestResult{
			Ok:           false,
			LatencyMs:    latency.Milliseconds(),
			Error:        msg,
			FailureKind:  string(kind),
			HTTPStatus:   status,
			Verification: state,
		}, audit.OutcomeError, audit.Detail{})
	}
	a.setModelsCacheAt(verifySeq, cfg, models)
	if strings.TrimSpace(cfg.Model) == "" {
		msg := "no model selected for the active provider — choose a model in Settings"
		a.recordProviderVerificationAt(verifySeq, cfg, providerapi.VerificationModelUnavailable)
		return finish(ProviderTestResult{
			Ok:           false,
			LatencyMs:    latency.Milliseconds(),
			Error:        msg,
			FailureKind:  string(providerapi.FailureModelUnavailable),
			Verification: providerapi.VerificationModelUnavailable,
		}, audit.OutcomeError, audit.Detail{})
	}
	if !providerapi.ContainsModel(models, cfg.Model) {
		msg := fmt.Sprintf("model %q is not offered by the active provider", cfg.Model)
		a.recordProviderVerificationAt(verifySeq, cfg, providerapi.VerificationModelUnavailable)
		return finish(ProviderTestResult{
			Ok:           false,
			LatencyMs:    latency.Milliseconds(),
			Error:        msg,
			FailureKind:  string(providerapi.FailureModelUnavailable),
			Verification: providerapi.VerificationModelUnavailable,
		}, audit.OutcomeError, audit.Detail{})
	}
	a.recordProviderVerificationAt(verifySeq, cfg, providerapi.VerificationEndpointVerified)
	return finish(ProviderTestResult{
		Ok:           true,
		LatencyMs:    latency.Milliseconds(),
		Verification: providerapi.VerificationEndpointVerified,
	}, audit.OutcomeOk, audit.Detail{})
}
