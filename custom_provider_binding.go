package main

// Custom provider (BYO endpoint): user menambahkan provider
// OpenAI-compatible atau Anthropic Messages — base URL + key (opsional untuk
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
	res := providerapi.ResolveCustomRoute(settings)
	switch res.State {
	case providerapi.CustomRouteValid:
		return providerapi.ListModelsFor(a.ctx, res.Provider.BaseURL, res.Provider.APIKey, res.Provider.Protocol)
	case providerapi.CustomRouteNone:
		// managed route below
	default:
		return nil, &providerapi.FailureError{
			Kind:    providerapi.FailureConfiguration,
			Message: res.Error,
		}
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

// CustomProvidersView payload daftar provider custom + id aktif + revision.
// Issues isolates invalid persisted entries so recovery can preserve valid
// providers without silently deleting malformed legacy data.
type CustomProvidersView struct {
	List        []providerapi.CustomProvider      `json:"list"`
	Active      string                            `json:"active"`
	Revision    string                            `json:"revision"`
	Issues      []providerapi.CustomProviderIssue `json:"issues,omitempty"`
	ActiveError string                            `json:"activeError,omitempty"`
}

// CustomProvidersSaveRequest is the revision-aware full-catalog save contract.
// ExpectedRevision must match the revision returned by CustomProvidersList.
// DropInvalid is an explicit recovery action that discards invalid retained
// entries; normal saves preserve them.
type CustomProvidersSaveRequest struct {
	Providers        []providerapi.CustomProvider `json:"providers"`
	ExpectedRevision string                       `json:"expectedRevision"`
	DropInvalid      bool                         `json:"dropInvalid,omitempty"`
}

func customActiveIDFromSettings(settings map[string]string) string {
	return strings.TrimSpace(unquoteSetting(settings[providerapi.SettingCustomActive]))
}

func customProviderListOrEmpty(list []providerapi.CustomProvider) []providerapi.CustomProvider {
	if list == nil {
		return []providerapi.CustomProvider{}
	}
	return list
}

func customProviderViewFromSettings(a *App, settings map[string]string) CustomProvidersView {
	inspection := providerapi.InspectCustomProviders(settings[providerapi.SettingCustomProviders])
	activeID := customActiveIDFromSettings(settings)
	activeErr := ""
	res := providerapi.ResolveCustomRoute(settings)
	if res.State != providerapi.CustomRouteNone && res.State != providerapi.CustomRouteValid {
		activeErr = res.Error
	}
	return CustomProvidersView{
		List:        maskCustomProviders(customProviderListOrEmpty(inspection.Providers)),
		Active:      activeID,
		Revision:    a.customCatalogRevision(settings),
		Issues:      inspection.Issues,
		ActiveError: activeErr,
	}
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
		if exists && old.Protocol != p.Protocol {
			return nil, &providerapi.FailureError{Kind: providerapi.FailureSaveFailed, Message: "create a separate connection to change protocol"}
		}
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
	return customProviderViewFromSettings(a, settings), nil
}

// CustomProvidersSaveWithRevision menyimpan daftar provider custom dengan
// kontrak revision-aware: expectedRevision harus cocok dengan revision yang
// diterima UI, sehingga snapshot frontend yang basi tidak dapat menghapus
// atau menghidupkan kembali provider lain. Reads fail closed, endpoint-bound
// credential preservation is enforced, active custom models cannot be cleared,
// invalid legacy entries are retained unless DropInvalid is explicit, and
// removing the active provider clears provider.custom_active atomically.
func (a *App) CustomProvidersSaveWithRevision(req CustomProvidersSaveRequest) (CustomProvidersView, error) {
	settings, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return CustomProvidersView{}, fmt.Errorf("provider settings could not be read: %w", err)
	}
	currentRev := a.customCatalogRevision(settings)
	expectedRev := strings.TrimSpace(req.ExpectedRevision)
	if expectedRev == "" {
		return CustomProvidersView{}, &providerapi.FailureError{
			Kind:    providerapi.FailureSaveFailed,
			Message: "provider catalog revision is required — reload provider settings and retry",
		}
	}
	if expectedRev != currentRev {
		return CustomProvidersView{}, &providerapi.FailureError{
			Kind:    providerapi.FailureSaveFailed,
			Message: "provider catalog changed since it was loaded — reload and retry; nothing was saved",
		}
	}

	storedInspection := providerapi.InspectCustomProviders(settings[providerapi.SettingCustomProviders])
	clearFlags := make([]bool, len(req.Providers))
	for i := range req.Providers {
		clearFlags[i] = req.Providers[i].ClearAPIKey
	}
	validated, err := providerapi.ParseCustomProviders(mustJSON(req.Providers))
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
	merged, err := preserveCustomKeys(validated, storedInspection.Providers, clearFlags)
	if err != nil {
		return CustomProvidersView{}, err
	}

	activeID := customActiveIDFromSettings(settings)
	if activeID != "" {
		for _, p := range merged {
			if p.ID != activeID {
				continue
			}
			if strings.TrimSpace(p.Model) == "" {
				return CustomProvidersView{}, &providerapi.FailureError{
					Kind:    providerapi.FailureSaveFailed,
					Message: fmt.Sprintf("active custom provider %q requires a model — enter a model name before saving, or deactivate/remove it", p.Name),
				}
			}
		}
	}

	rawCatalog, err := providerapi.MergeCustomCatalog(
		merged, settings[providerapi.SettingCustomProviders], req.DropInvalid)
	if err != nil {
		return CustomProvidersView{}, err
	}
	set := map[string]string{
		providerapi.SettingCustomProviders: marshalSetting(rawCatalog),
	}
	var del []string
	if activeID != "" {
		activeStillValid := false
		for _, p := range merged {
			if p.ID == activeID {
				activeStillValid = true
				break
			}
		}
		if !activeStillValid {
			storedActiveValid := false
			for _, p := range storedInspection.Providers {
				if p.ID == activeID {
					storedActiveValid = true
					break
				}
			}
			// Clear the active setting only for an intentional removal of a
			// previously valid active provider or an explicit repair that
			// drops invalid entries. A pre-existing missing/invalid active ID
			// is preserved so the route remains truthfully in error until the
			// user repairs or deactivates it explicitly.
			if storedActiveValid || req.DropInvalid {
				del = append(del, providerapi.SettingCustomActive)
			}
		}
	}
	expected := settingsWatched(settings,
		providerapi.SettingCustomProviders, providerapi.SettingCustomActive)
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
		names = append(names, redactSecretText(p.Name, p.APIKey))
	}
	a.audit.Record(audit.EventSettingsChange, "", "", audit.Detail{
		"custom_providers": names,
	}, audit.OutcomeOk)
	newSettings := cloneSettingsWith(settings, set, del)
	return customProviderViewFromSettings(a, newSettings), nil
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

func activeDisplayNameForBinding(name, id string) string {
	if strings.TrimSpace(name) != "" {
		return strings.TrimSpace(name)
	}
	return id
}

func (a *App) auditCustomActivation(cp providerapi.CustomProvider, model string, modelCount int, verified bool, verification, failureKind, errMsg, outcome string) {
	detail := audit.Detail{
		"name":         redactSecretText(cp.Name, cp.APIKey),
		"model":        redactSecretText(model, cp.APIKey),
		"base_url":     redactSecretText(providerapi.SanitizedURL(cp.BaseURL), cp.APIKey),
		"models":       modelCount,
		"verified":     verified,
		"verification": verification,
	}
	if failureKind != "" {
		detail["failure_kind"] = failureKind
	}
	if errMsg != "" {
		detail["err"] = redactSecretText(errMsg, cp.APIKey)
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
func (a *App) recordCustomTargetFailureIfActive(settings map[string]string, cp providerapi.CustomProvider, state string, seq uint64) {
	cfg, err := providerRouteFromSettings(settings)
	if err != nil || !cfg.Custom {
		return
	}
	if cfg.CustomID == cp.ID && providerapi.EquivalentEndpoint(cfg.BaseURL, cp.BaseURL) &&
		cfg.Protocol == cp.Protocol && cfg.Model == cp.Model && cfg.APIKey == cp.APIKey {
		a.recordProviderVerificationAt(seq, cfg, state)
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
	inspection := providerapi.InspectCustomProviders(settings[providerapi.SettingCustomProviders])
	if inspection.Malformed {
		msg := "saved custom provider configuration is malformed — repair or deactivate the active provider in Settings"
		return ProviderActivationResult{
			Outcome:      "blocked",
			FailureKind:  string(providerapi.FailureConfiguration),
			Error:        msg,
			Verification: providerapi.VerificationConfigurationError,
		}, nil
	}
	var cp providerapi.CustomProvider
	found := false
	for _, p := range inspection.Providers {
		if p.ID == id {
			cp, found = p, true
			break
		}
	}
	if !found {
		for _, issue := range inspection.Issues {
			if issue.ID == id {
				msg := fmt.Sprintf("custom provider %q is invalid: %s — repair or remove it in Settings", activeDisplayNameForBinding(issue.Name, id), issue.Error)
				return ProviderActivationResult{
					Outcome:      "blocked",
					FailureKind:  string(providerapi.FailureConfiguration),
					Error:        msg,
					Verification: providerapi.VerificationConfigurationError,
				}, nil
			}
		}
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
		ID: cp.ID, Protocol: cp.Protocol, BaseURL: cp.BaseURL, Model: cp.Model, APIKey: cp.APIKey,
	})
	verifySeq := a.beginProviderVerification()

	models, probeErr := providerapi.ListModelsFor(a.ctx, cp.BaseURL, cp.APIKey, cp.Protocol)
	model := cp.Model
	verified := false
	state := providerapi.VerificationActiveUnverified
	var activationErr string
	var failureKind providerapi.FailureKind
	var confirmationToken string
	updatedModelInList := false

	block := func(kind providerapi.FailureKind, verifyState, msg string) (ProviderActivationResult, error) {
		a.recordCustomTargetFailureIfActive(settings, cp, verifyState, verifySeq)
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
			a.recordCustomTargetFailureIfActive(settings, cp, verifyState, verifySeq)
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
		// Update only the target entry in the raw catalog, preserving invalid
		// inactive entries byte-for-byte instead of dropping them.
		rawUpdated, verr := providerapi.UpdateCustomProviderRaw(
			settings[providerapi.SettingCustomProviders], cp.ID,
			func(p *providerapi.CustomProvider) error {
				p.Model = strings.TrimSpace(model)
				return nil
			})
		if verr != nil {
			return ProviderActivationResult{}, verr
		}
		set[providerapi.SettingCustomProviders] = marshalSetting(rawUpdated)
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
	a.setModelsCache(newCfg, models)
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
	inspection := providerapi.InspectCustomProviders(settings[providerapi.SettingCustomProviders])
	if inspection.Malformed {
		return nil, &providerapi.FailureError{
			Kind:    providerapi.FailureConfiguration,
			Message: "saved custom provider configuration is malformed — repair it in Settings",
		}
	}
	for _, issue := range inspection.Issues {
		if issue.ID == id {
			return nil, &providerapi.FailureError{
				Kind: providerapi.FailureConfiguration,
				Message: fmt.Sprintf("custom provider %q is invalid: %s — repair or remove it in Settings",
					activeDisplayNameForBinding(issue.Name, id), issue.Error),
			}
		}
	}
	for _, p := range inspection.Providers {
		if p.ID != id {
			continue
		}
		verifySeq := a.beginProviderVerification()
		models, err := providerapi.ListModelsFor(a.ctx, p.BaseURL, p.APIKey, p.Protocol)
		cfg, cfgErr := providerRouteFromSettings(settings)
		isActive := cfgErr == nil && cfg.Custom && cfg.CustomID == p.ID &&
			providerapi.EquivalentEndpoint(cfg.BaseURL, p.BaseURL) &&
			cfg.Protocol == p.Protocol && cfg.Model == p.Model && cfg.APIKey == p.APIKey
		if err != nil {
			if isActive {
				kind, _ := providerapi.ClassifyFailure(err)
				a.recordProviderVerificationAt(verifySeq, cfg, verificationForFailure(kind))
			}
			return nil, fmt.Errorf("%s", providerErrorGuidance(err, p.APIKey))
		}
		ids := providerapi.ModelIDs(models)
		if isActive {
			a.setModelsCacheAt(verifySeq, cfg, models)
			if cfg.Model == "" || !providerapi.ContainsModel(models, cfg.Model) {
				a.recordProviderVerificationAt(verifySeq, cfg, providerapi.VerificationModelUnavailable)
			} else {
				a.recordProviderVerificationAt(verifySeq, cfg, providerapi.VerificationEndpointVerified)
			}
		}
		return ids, nil
	}
	return nil, fmt.Errorf("custom provider %q not found", id)
}
