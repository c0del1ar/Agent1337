package main

// Custom provider (BYO endpoint): user menambahkan provider
// OpenAI-compatible miliknya sendiri — base URL + key (opsional untuk
// server lokal) + model. Endpoint Developer API tetap default; custom
// hanya aktif bila dipilih user. Key disimpan di settings lokal dengan
// enkripsi AES-256-GCM yang sama seperti provider.api_key dan TIDAK
// pernah masuk audit/error/UI mentah.

import (
	"encoding/json"
	"fmt"
	"strings"

	"agent1337/internal/audit"
	"agent1337/internal/providerapi"
)

// listActiveModels mengambil daftar model dari provider AKTIF memakai
// snapshot settings yang sudah dibaca pemanggil. Error dari providerapi
// sudah diredaksi dengan credential endpoint yang benar dan membawa
// klasifikasi kegagalan.
func (a *App) listActiveModels(settings map[string]string) ([]providerapi.ModelInfo, error) {
	if cp, ok := providerapi.ActiveCustom(settings); ok {
		return providerapi.ListModelsAt(a.ctx, cp.BaseURL, cp.APIKey)
	}
	key, _ := managedProviderKeyFromSettings(settings)
	if key == "" {
		return nil, &providerapi.FailureError{
			Kind:    providerapi.FailureNotConfigured,
			Message: "no Developer API key configured — activate it in Settings",
		}
	}
	return providerapi.ListModels(a.ctx, key)
}

func customProvidersSettingValue(list []providerapi.CustomProvider) (string, error) {
	b, err := json.Marshal(list)
	if err != nil {
		return "", err
	}
	return marshalSetting(string(b)), nil
}

// CustomProvidersView payload daftar provider custom + id aktif.
type CustomProvidersView struct {
	List   []providerapi.CustomProvider `json:"list"`
	Active string                       `json:"active"`
}

// maskCustomProviders menyalin daftar dengan API key tersamar dan base URL
// yang sudah dibersihkan untuk UI.
func maskCustomProviders(list []providerapi.CustomProvider) []providerapi.CustomProvider {
	out := make([]providerapi.CustomProvider, len(list))
	for i, p := range list {
		p.APIKey = maskKey(p.APIKey)
		p.BaseURL = providerapi.SanitizedURL(p.BaseURL)
		p.ClearAPIKey = false
		out[i] = p
	}
	return out
}

func isMaskedKeyPlaceholder(key string) bool {
	key = strings.TrimSpace(key)
	if key == "" {
		return false
	}
	return key == "••••" || strings.Contains(key, "…")
}

// preserveCustomKeys binds credential preservation to provider identity AND
// equivalent canonical endpoint:
//   - same ID + equivalent endpoint: empty/masked round-trip preserves the
//     stored key; a different value replaces it;
//   - endpoint changed: an existing credential is never silently reused or
//     cleared. The caller must provide a replacement key or explicitly set
//     clearApiKey to continue keyless;
//   - masked placeholders are rejected everywhere except a same-endpoint
//     masked round-trip;
//   - request-only clearApiKey is stripped before persistence.
func preserveCustomKeys(incoming, stored []providerapi.CustomProvider, clearFlags []bool) ([]providerapi.CustomProvider, error) {
	byID := make(map[string]providerapi.CustomProvider, len(stored))
	for _, p := range stored {
		byID[p.ID] = p
	}
	out := make([]providerapi.CustomProvider, len(incoming))
	for i, p := range incoming {
		clear := i < len(clearFlags) && clearFlags[i]
		old, exists := byID[p.ID]
		if clear {
			if strings.TrimSpace(p.APIKey) != "" {
				return nil, &providerapi.FailureError{
					Kind:    providerapi.FailureSaveFailed,
					Message: fmt.Sprintf("custom provider %q: cannot both clear and replace the API key", p.Name),
				}
			}
			p.APIKey = ""
			p.ClearAPIKey = false
			out[i] = p
			continue
		}
		key := strings.TrimSpace(p.APIKey)
		sameEndpoint := exists && providerapi.EquivalentEndpoint(p.BaseURL, old.BaseURL)
		if isMaskedKeyPlaceholder(key) {
			if exists && sameEndpoint && old.APIKey != "" && key == maskKey(old.APIKey) {
				key = old.APIKey
			} else {
				return nil, &providerapi.FailureError{
					Kind:    providerapi.FailureSaveFailed,
					Message: "masked API key placeholder cannot be saved — enter a replacement key or leave the field empty",
				}
			}
		}
		if exists {
			if sameEndpoint {
				if key == "" {
					// Empty means keep the stored credential for the same endpoint.
					key = old.APIKey
				} else if old.APIKey != "" && key == maskKey(old.APIKey) {
					key = old.APIKey
				}
			} else if old.APIKey != "" && key == "" {
				return nil, &providerapi.FailureError{
					Kind:    providerapi.FailureSaveFailed,
					Message: fmt.Sprintf("endpoint changed for %q: the saved API key belongs to the previous endpoint — enter a new API key or explicitly choose to continue without a key", p.Name),
				}
			}
		}
		p.APIKey = key
		p.ClearAPIKey = false
		out[i] = p
	}
	return out, nil
}

// CustomProvidersList mengembalikan daftar provider custom user dengan
// API key tersamar — key utuh tidak pernah keluar ke UI.
func (a *App) CustomProvidersList() (CustomProvidersView, error) {
	settings, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return CustomProvidersView{}, fmt.Errorf("provider settings could not be read: %w", err)
	}
	list, err := providerapi.LoadCustomProviders(settings)
	if err != nil {
		return CustomProvidersView{}, err
	}
	if list == nil {
		list = []providerapi.CustomProvider{}
	}
	active := ""
	if cp, ok := providerapi.ActiveCustom(settings); ok {
		active = cp.ID
	}
	return CustomProvidersView{List: maskCustomProviders(list), Active: active}, nil
}

// CustomProvidersSave menyimpan daftar provider custom. Reads fail closed,
// endpoint-bound credential preservation is enforced, managed-endpoint
// collisions are rejected, and removing the active provider clears
// provider.custom_active atomically in the same transaction. Audit only
// records provider names — never keys or tokens.
func (a *App) CustomProvidersSave(list []providerapi.CustomProvider) (CustomProvidersView, error) {
	settings, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return CustomProvidersView{}, fmt.Errorf("provider settings could not be read: %w", err)
	}
	stored, err := providerapi.LoadCustomProviders(settings)
	if err != nil {
		return CustomProvidersView{}, err
	}
	clearFlags := make([]bool, len(list))
	for i := range list {
		clearFlags[i] = list[i].ClearAPIKey
	}
	validated, err := providerapi.ParseCustomProviders(mustJSON(list))
	if err != nil {
		return CustomProvidersView{}, &providerapi.FailureError{
			Kind:    providerapi.FailureSaveFailed,
			Message: err.Error(),
		}
	}
	for i := range validated {
		canonical, err := providerapi.ValidateCustomProviderEndpoint(validated[i].BaseURL)
		if err != nil {
			return CustomProvidersView{}, &providerapi.FailureError{
				Kind:    providerapi.FailureSaveFailed,
				Message: fmt.Sprintf("custom provider %q: %s", validated[i].Name, err.Error()),
			}
		}
		validated[i].BaseURL = canonical
	}
	merged, err := preserveCustomKeys(validated, stored, clearFlags)
	if err != nil {
		return CustomProvidersView{}, err
	}
	value, err := customProvidersSettingValue(merged)
	if err != nil {
		return CustomProvidersView{}, err
	}
	expected := settingsWatched(settings,
		providerapi.SettingCustomProviders, providerapi.SettingCustomActive)
	activeID := ""
	if cp, ok := providerapi.ActiveCustom(settings); ok {
		activeID = cp.ID
	}
	set := map[string]string{providerapi.SettingCustomProviders: value}
	var del []string
	if activeID != "" {
		stillExists := false
		for _, p := range merged {
			if p.ID == activeID {
				stillExists = true
				break
			}
		}
		if !stillExists {
			del = append(del, providerapi.SettingCustomActive)
			activeID = ""
		}
	}
	if err := a.db.ApplySettingsIfUnchanged(a.ctx, expected, set, del); err != nil {
		if isSettingsConflict(err) {
			return CustomProvidersView{}, &providerapi.FailureError{
				Kind:    providerapi.FailureSaveFailed,
				Message: "provider settings changed while saving; nothing was saved — reload and retry",
			}
		}
		return CustomProvidersView{}, err
	}
	a.clearProviderVerification()
	a.clearProviderConfirmations()
	a.clearModelsCache()
	names := make([]string, 0, len(merged))
	for _, p := range merged {
		names = append(names, p.Name)
	}
	a.audit.Record(audit.EventSettingsChange, "", "", audit.Detail{
		"custom_providers": names,
	}, audit.OutcomeOk)
	return CustomProvidersView{List: maskCustomProviders(merged), Active: activeID}, nil
}

// ProviderActivationOptions carries explicit user confirmation for manual
// model activation after a discovery-unsupported response. The token is an
// opaque, short-lived, one-time reference issued by the backend.
type ProviderActivationOptions struct {
	ConfirmationToken string `json:"confirmationToken,omitempty"`
}

// ProviderActivationResult is the structured result of activating a custom
// provider. Outcome is activated | confirmation_required | blocked. A
// confirmation_required result never mutates the active provider.
type ProviderActivationResult struct {
	Outcome           string                     `json:"outcome"`
	Provider          providerapi.CustomProvider `json:"provider"`
	Model             string                     `json:"model"`
	Verified          bool                       `json:"verified"`
	Verification      string                     `json:"verification"`
	FailureKind       string                     `json:"failureKind,omitempty"`
	Error             string                     `json:"error,omitempty"`
	ConfirmationToken string                     `json:"confirmationToken,omitempty"`
	Models            []string                   `json:"models,omitempty"`
}

func (a *App) auditCustomActivation(cp providerapi.CustomProvider, model string, modelCount int, verified bool, verification, failureKind, errMsg, outcome string) {
	detail := audit.Detail{
		"name":         cp.Name,
		"model":        model,
		"base_url":     providerapi.SanitizedURL(cp.BaseURL),
		"models":       modelCount,
		"verified":     verified,
		"verification": verification,
	}
	if failureKind != "" {
		detail["failure_kind"] = failureKind
	}
	if errMsg != "" {
		detail["err"] = errMsg
	}
	if aerr := a.audit.Record(audit.EventProviderTest, "custom_provider", "", detail, outcome); aerr != nil {
		a.logger.Error("app: audit custom activation", "err", aerr)
	}
}

func maskedCustomResult(cp providerapi.CustomProvider) providerapi.CustomProvider {
	cp.APIKey = maskKey(cp.APIKey)
	cp.BaseURL = providerapi.SanitizedURL(cp.BaseURL)
	cp.ClearAPIKey = false
	return cp
}

// recordCustomTargetFailureIfActive updates session verification when a
// failed recheck targets the currently active custom route, keeping the
// active route's health honest without persisting anything.
func (a *App) recordCustomTargetFailureIfActive(settings map[string]string, cp providerapi.CustomProvider, state string) {
	cfg, err := providerRouteFromSettings(settings)
	if err != nil || !cfg.Custom {
		return
	}
	if cfg.CustomID == cp.ID && providerapi.EquivalentEndpoint(cfg.BaseURL, cp.BaseURL) &&
		cfg.Model == cp.Model && cfg.APIKey == cp.APIKey {
		a.recordProviderVerification(cfg, state)
	}
}

// CustomProviderActivate mengaktifkan satu provider custom. /models is
// probed first:
//   - success validates the selected (or first) model and activates endpoint_verified;
//   - success with an unavailable selected model blocks with model_unavailable;
//   - 401/403 always blocks with auth_failed;
//   - transport/timeout/TLS/5xx/malformed/redirect blocks without mutating;
//   - only genuinely unsupported discovery (404/405/501) with a manual model
//     returns confirmation_required and a one-time token; a second call with
//     that valid token activates as active_unverified.
//
// Previous active state is preserved on cancel, invalid token, failure, or
// persistence conflict.
func (a *App) CustomProviderActivate(id string, options ProviderActivationOptions) (ProviderActivationResult, error) {
	settings, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return ProviderActivationResult{}, fmt.Errorf("provider settings could not be read: %w", err)
	}
	list, err := providerapi.LoadCustomProviders(settings)
	if err != nil {
		return ProviderActivationResult{}, err
	}
	var cp providerapi.CustomProvider
	found := false
	for _, p := range list {
		if p.ID == id {
			cp, found = p, true
			break
		}
	}
	if !found {
		return ProviderActivationResult{
			Outcome:      "blocked",
			FailureKind:  string(providerapi.FailureNotConfigured),
			Error:        fmt.Sprintf("custom provider %q not found", id),
			Verification: providerapi.VerificationNotConfigured,
		}, fmt.Errorf("custom provider %q not found", id)
	}
	if err := func() error {
		canonical, verr := providerapi.ValidateCustomProviderEndpoint(cp.BaseURL)
		if verr != nil {
			return verr
		}
		cp.BaseURL = canonical
		return nil
	}(); err != nil {
		return ProviderActivationResult{
			Outcome:      "blocked",
			Provider:     maskedCustomResult(cp),
			FailureKind:  string(providerapi.FailureConnection),
			Error:        err.Error(),
			Verification: providerapi.VerificationConnectionFailed,
		}, nil
	}
	targetFingerprint := customProviderFingerprint(CustomProviderForFingerprint{
		ID: cp.ID, BaseURL: cp.BaseURL, Model: cp.Model, APIKey: cp.APIKey,
	})

	models, probeErr := providerapi.ListModelsAt(a.ctx, cp.BaseURL, cp.APIKey)
	model := cp.Model
	verified := false
	state := providerapi.VerificationActiveUnverified
	var activationErr string
	var failureKind providerapi.FailureKind
	var confirmationToken string
	updatedModelInList := false

	block := func(kind providerapi.FailureKind, verifyState, msg string) (ProviderActivationResult, error) {
		a.recordCustomTargetFailureIfActive(settings, cp, verifyState)
		a.auditCustomActivation(cp, model, 0, false, verifyState, string(kind), msg, audit.OutcomeError)
		return ProviderActivationResult{
			Outcome:      "blocked",
			Provider:     maskedCustomResult(cp),
			Model:        model,
			Verified:     false,
			Verification: verifyState,
			FailureKind:  string(kind),
			Error:        msg,
		}, nil
	}

	if probeErr != nil {
		safeErr := redactSecretText(probeErr.Error(), cp.APIKey)
		kind, _ := providerapi.ClassifyFailure(probeErr)
		verifyState := verificationForFailure(kind)
		if providerapi.IsDiscoveryUnsupported(probeErr) {
			if model == "" {
				return block(providerapi.FailureModelUnavailable, providerapi.VerificationModelUnavailable,
					"this endpoint does not support /models discovery and no model name is set — enter a model name before confirming activation")
			}
			token := strings.TrimSpace(options.ConfirmationToken)
			if token == "" {
				issued, ierr := a.issueProviderConfirmation(cp.ID, targetFingerprint)
				if ierr != nil {
					return ProviderActivationResult{}, ierr
				}
				confirmationToken = issued
				msg := fmt.Sprintf("this endpoint does not support /models discovery; confirm activation using manual model %q without endpoint verification", model)
				a.auditCustomActivation(cp, model, 0, false, providerapi.VerificationNotChecked,
					string(providerapi.FailureVerificationUnavailable), msg, audit.OutcomeError)
				return ProviderActivationResult{
					Outcome:           "confirmation_required",
					Provider:          maskedCustomResult(cp),
					Model:             model,
					Verified:          false,
					Verification:      providerapi.VerificationNotChecked,
					FailureKind:       string(providerapi.FailureVerificationUnavailable),
					Error:             msg,
					ConfirmationToken: confirmationToken,
				}, nil
			}
			if !a.consumeProviderConfirmation(token, cp.ID, targetFingerprint) {
				msg := "confirmation token is invalid, expired, or does not match the saved provider configuration — review and confirm activation again"
				a.auditCustomActivation(cp, model, 0, false, providerapi.VerificationNotChecked,
					string(providerapi.FailureVerificationUnavailable), msg, audit.OutcomeError)
				return ProviderActivationResult{
					Outcome:      "blocked",
					Provider:     maskedCustomResult(cp),
					Model:        model,
					Verified:     false,
					Verification: providerapi.VerificationNotChecked,
					FailureKind:  string(providerapi.FailureVerificationUnavailable),
					Error:        msg,
				}, nil
			}
			// Explicitly confirmed manual model: endpoint was not verified.
			verified = false
			state = providerapi.VerificationActiveUnverified
		} else {
			// Auth failures always block; redirects/timeouts/transport/5xx/
			// malformed responses block without offering manual fallback.
			failureKind = kind
			activationErr = safeErr
			a.recordCustomTargetFailureIfActive(settings, cp, verifyState)
			a.auditCustomActivation(cp, model, 0, false, verifyState, string(kind), activationErr, audit.OutcomeError)
			return ProviderActivationResult{
				Outcome:      "blocked",
				Provider:     maskedCustomResult(cp),
				Model:        model,
				Verified:     false,
				Verification: verifyState,
				FailureKind:  string(failureKind),
				Error:        activationErr,
			}, nil
		}
	} else {
		if model == "" {
			if len(models) == 0 {
				return block(providerapi.FailureModelUnavailable, providerapi.VerificationModelUnavailable,
					"the endpoint returned no models — enter a model name in the provider settings")
			}
			picked, perr := providerapi.PickModel(models)
			if perr != nil {
				return block(providerapi.FailureModelUnavailable, providerapi.VerificationModelUnavailable,
					"the endpoint returned no usable models")
			}
			model = picked
			cp.Model = picked
			updatedModelInList = true
		} else if !providerapi.ContainsModel(models, model) {
			return block(providerapi.FailureModelUnavailable, providerapi.VerificationModelUnavailable,
				fmt.Sprintf("model %q is not available on this endpoint", model))
		}
		verified = true
		state = providerapi.VerificationEndpointVerified
	}

	// Persist activation atomically. If discovery chose the initial model,
	// the custom provider list and active id are updated in one transaction.
	set := map[string]string{
		providerapi.SettingCustomActive: marshalSetting(cp.ID),
	}
	if updatedModelInList {
		updated := append([]providerapi.CustomProvider(nil), list...)
		for i := range updated {
			if updated[i].ID == cp.ID {
				updated[i].Model = model
			}
		}
		value, verr := customProvidersSettingValue(updated)
		if verr != nil {
			return ProviderActivationResult{}, verr
		}
		set[providerapi.SettingCustomProviders] = value
	}
	expected := settingsWatched(settings,
		providerapi.SettingCustomProviders, providerapi.SettingCustomActive)
	if err := a.db.ApplySettingsIfUnchanged(a.ctx, expected, set, nil); err != nil {
		if isSettingsConflict(err) {
			msg := "provider configuration changed during activation; nothing was saved — review and retry"
			a.auditCustomActivation(cp, model, len(models), false, providerapi.VerificationNotChecked,
				string(providerapi.FailureSaveFailed), msg, audit.OutcomeError)
			return ProviderActivationResult{
				Outcome:      "blocked",
				Provider:     maskedCustomResult(cp),
				Model:        model,
				Verified:     false,
				Verification: providerapi.VerificationNotChecked,
				FailureKind:  string(providerapi.FailureSaveFailed),
				Error:        msg,
			}, nil
		}
		return ProviderActivationResult{}, err
	}

	newSettings := cloneSettingsWith(settings, set, nil)
	newCfg, cfgErr := providerRouteFromSettings(newSettings)
	if cfgErr != nil {
		return ProviderActivationResult{}, cfgErr
	}
	a.clearProviderVerification()
	a.clearProviderConfirmations()
	a.recordProviderVerification(newCfg, state)
	a.setModelsCache(newCfg, providerapi.ModelIDs(models))
	a.auditCustomActivation(cp, model, len(models), verified, state, "", "", audit.OutcomeOk)
	return ProviderActivationResult{
		Outcome:      "activated",
		Provider:     maskedCustomResult(cp),
		Model:        model,
		Verified:     verified,
		Verification: state,
		Models:       providerapi.ModelIDs(models),
	}, nil
}

// CustomProviderDeactivate kembali ke Developer API (endpoint bawaan).
func (a *App) CustomProviderDeactivate() error {
	if err := a.db.ApplySettings(a.ctx, nil, []string{providerapi.SettingCustomActive}); err != nil {
		return err
	}
	a.clearModelsCache()
	a.clearProviderVerification()
	a.clearProviderConfirmations()
	a.audit.Record(audit.EventSettingsChange, "", "", audit.Detail{
		"keys": []string{providerapi.SettingCustomActive},
	}, audit.OutcomeOk)
	return nil
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// ProviderPresets katalog endpoint populer untuk form tambah cepat.
func (a *App) ProviderPresets() []providerapi.ProviderPreset {
	return providerapi.ProviderPresets()
}

// CustomProviderModels mengambil daftar model dari endpoint SATU provider
// custom (memakai key tersimpan) — untuk flyout model per provider di
// picker chat. Discovery result is classified/redacted and updates session
// verification only when this provider is the active route.
func (a *App) CustomProviderModels(id string) ([]string, error) {
	settings, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return nil, fmt.Errorf("provider settings could not be read: %w", err)
	}
	list, err := providerapi.LoadCustomProviders(settings)
	if err != nil {
		return nil, err
	}
	for _, p := range list {
		if p.ID != id {
			continue
		}
		models, err := providerapi.ListModelsAt(a.ctx, p.BaseURL, p.APIKey)
		cfg, cfgErr := providerRouteFromSettings(settings)
		isActive := cfgErr == nil && cfg.Custom && cfg.CustomID == p.ID &&
			providerapi.EquivalentEndpoint(cfg.BaseURL, p.BaseURL) &&
			cfg.Model == p.Model && cfg.APIKey == p.APIKey
		if err != nil {
			if isActive {
				kind, _ := providerapi.ClassifyFailure(err)
				a.recordProviderVerification(cfg, verificationForFailure(kind))
			}
			return nil, fmt.Errorf("%s", providerErrorGuidance(err, p.APIKey))
		}
		ids := providerapi.ModelIDs(models)
		if isActive {
			if cfg.Model == "" || !providerapi.ContainsModel(models, cfg.Model) {
				a.recordProviderVerification(cfg, providerapi.VerificationModelUnavailable)
			} else {
				a.recordProviderVerification(cfg, providerapi.VerificationEndpointVerified)
			}
		}
		return ids, nil
	}
	return nil, fmt.Errorf("custom provider %q not found", id)
}
