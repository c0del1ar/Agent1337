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
	settingProviderAPIKey  = "provider.api_key" // lokal, milik user (lihat S11)
)

// ProviderInfo status provider aktif (key tidak pernah keluar utuh).
type ProviderInfo struct {
	BaseURL string `json:"baseUrl"`
	Model   string `json:"model"`
	HasKey  bool   `json:"hasKey"`
	KeyMask string `json:"keyMask,omitempty"`
	FromEnv bool   `json:"fromEnv,omitempty"` // key berasal dari env, bukan settings
	// Models adalah daftar model yang ditawarkan gateway saat aktivasi
	// (dan bisa di-refresh lewat ProviderModels). Kosong bila belum
	// pernah aktivasi atau key tidak valid — UI menyembunyikan picker.
	Models []string `json:"models,omitempty"`
	// Custom aktif (BYO endpoint): BaseURL/Key di atas milik provider
	// custom ini, bukan Developer API.
	Custom     bool   `json:"custom,omitempty"`
	CustomName string `json:"customName,omitempty"`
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

func maskKey(k string) string {
	if k == "" {
		return ""
	}
	if len(k) <= 8 {
		return "••••"
	}
	return k[:4] + "…" + k[len(k)-4:]
}

// ProviderGet mengembalikan status provider aktif: endpoint yang
// menangani giliran berikutnya, model aktif, dan mask key (key tidak
// pernah keluar utuh). Metadata key/env selalu berasal dari provider
// aktif yang sama — key managed tidak boleh bocor ke metadata custom
// (dan sebaliknya).
func (a *App) ProviderGet() ProviderInfo {
	settings, _ := a.db.AllSettings(a.ctx)
	a.modelsMu.RLock()
	cached := append([]string(nil), a.modelsCache...)
	a.modelsMu.RUnlock()
	base := providerapi.EffectiveBaseURL()
	model := unquoteSetting(settings[settingProviderModel])
	info := ProviderInfo{BaseURL: base, Model: model, Models: cached}
	if cp, ok := providerapi.ActiveCustom(settings); ok {
		info.BaseURL = providerapi.SanitizedURL(cp.BaseURL)
		info.Custom = true
		info.CustomName = cp.Name
		if cp.Model != "" {
			info.Model = cp.Model
		}
		info.HasKey = cp.APIKey != ""
		info.KeyMask = maskKey(cp.APIKey)
		info.FromEnv = false
		return info
	}
	key, fromEnv := managedProviderKeyFromSettings(settings)
	info.HasKey = key != ""
	info.KeyMask = maskKey(key)
	info.FromEnv = fromEnv
	return info
}

// ProviderActivate mengaktifkan aplikasi dengan Developer API key
// (PLAN/09 §3, produksi): key divalidasi ke GET /v1/models gateway,
// model DIPILIH GATEWAY (entri pertama) dan disimpan, key disimpan
// lokal (S11 — plaintext settings, milik user). User tidak pernah
// mengisi base URL maupun model.
func (a *App) ProviderActivate(key string) (ProviderInfo, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return ProviderInfo{}, fmt.Errorf("api key kosong")
	}
	models, err := providerapi.ListModels(a.ctx, key)
	if err != nil {
		return ProviderInfo{}, fmt.Errorf("%s", redactSecretText(err.Error(), key))
	}
	model, err := providerapi.PickModel(models)
	if err != nil {
		return ProviderInfo{}, err
	}
	if _, err := a.SettingsSave(map[string]string{
		settingProviderAPIKey: marshalSetting(key),
		settingProviderModel:  marshalSetting(model),
	}); err != nil {
		return ProviderInfo{}, err
	}
	// Aktivasi Developer API = meninggalkan custom provider (bila aktif).
	if err := a.db.DeleteSetting(a.ctx, providerapi.SettingCustomActive); err != nil {
		a.logger.Warn("app: clear custom provider active", "err", err)
	}
	// Cache daftar model agar UI bisa menampilkan picker pilihan model
	// (bukan lagi dipilih gateway diam-diam).
	a.modelsMu.Lock()
	a.modelsCache = providerapi.ModelIDs(models)
	a.modelsMu.Unlock()
	info := a.ProviderGet()
	a.audit.Record(audit.EventSettingsChange, "", "", audit.Detail{
		"keys":  []string{settingProviderAPIKey, settingProviderModel},
		"model": model,
	}, audit.OutcomeOk)
	return info, nil
}

// ProviderModels mengembalikan daftar model yang ditawarkan gateway untuk
// key aktif (GET /v1/models). Dipakai UI untuk membangun picker pilihan
// model; user memilih lewat ProviderSetModel, bukan lagi dipilih
// otomatis. Bila key belum ada, error ramah.
func (a *App) ProviderModels() ([]string, error) {
	settings, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return nil, err
	}
	_, isCustom := providerapi.ActiveCustom(settings)
	key, _ := managedProviderKeyFromSettings(settings)
	if key == "" && !isCustom {
		return nil, fmt.Errorf("belum ada API key — aktifkan dulu di Settings")
	}
	models, err := a.listActiveModels(settings)
	if err != nil {
		return nil, err
	}
	ids := providerapi.ModelIDs(models)
	a.modelsMu.Lock()
	a.modelsCache = ids
	a.modelsMu.Unlock()
	// Sinkronkan model terpilih: bila settings belum punya (aktivasi
	// lama) atau tidak lagi ada di daftar gateway, pilih default gateway.
	current := unquoteSetting(a.currentModelSetting())
	if current == "" || !providerapi.ContainsModel(models, current) {
		def, derr := providerapi.PickModel(models)
		if derr != nil {
			return nil, derr
		}
		if _, serr := a.SettingsSave(map[string]string{
			settingProviderModel: marshalSetting(def),
		}); serr != nil {
			return nil, serr
		}
	}
	return ids, nil
}

// currentModelSetting membaca setting provider.model (JSON string).
func (a *App) currentModelSetting() string {
	settings, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return ""
	}
	return settings[settingProviderModel]
}

// ProviderSetModel menyimpan model yang dipilih user. Model harus ada
// dalam daftar yang ditawarkan gateway (divalidasi ke GET /v1/models)
// — key tidak pernah disentuh user sebagai input bebas. Setelah disimpan,
// seluruh percakapan baru dijalankan dengan model ini.
func (a *App) ProviderSetModel(model string) (ProviderInfo, error) {
	model = strings.TrimSpace(model)
	settings, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return ProviderInfo{}, err
	}
	_, isCustom := providerapi.ActiveCustom(settings)
	key, _ := managedProviderKeyFromSettings(settings)
	if key == "" && !isCustom {
		return ProviderInfo{}, fmt.Errorf("belum ada API key — aktifkan dulu di Settings")
	}
	if model == "" {
		return ProviderInfo{}, fmt.Errorf("model kosong")
	}
	models, err := a.listActiveModels(settings)
	if err != nil {
		return ProviderInfo{}, err
	}
	if !providerapi.ContainsModel(models, model) {
		return ProviderInfo{}, fmt.Errorf("model %q tidak ditawarkan provider aktif", model)
	}
	if _, err := a.SettingsSave(map[string]string{
		settingProviderModel: marshalSetting(model),
	}); err != nil {
		return ProviderInfo{}, err
	}
	_ = a.saveCustomModelChoice(model)
	a.modelsMu.Lock()
	a.modelsCache = providerapi.ModelIDs(models)
	a.modelsMu.Unlock()
	info := a.ProviderGet()
	a.audit.Record(audit.EventSettingsChange, "", "", audit.Detail{
		"keys":  []string{settingProviderModel},
		"model": model,
	}, audit.OutcomeOk)
	return info, nil
}

// ProviderUsage adalah pemakaian yang ditampilkan di Settings. Tipe
// bernama, bukan struct anonim: generator binding Wails tidak bisa
// memetakan struct anonim ("Not found: struct { Requests int64 ...}")
// dan frontend butuh tipe TS-nya. Tag camelCase — providerapi.UsageInfo
// memakai snake_case milik API-nya, binding UI memakai camelCase.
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
		return nil, err
	}
	if _, ok := providerapi.ActiveCustom(settings); ok {
		return nil, fmt.Errorf("custom provider aktif — saldo Developer API tidak tersedia")
	}
	key, _ := managedProviderKeyFromSettings(settings)
	if key == "" {
		return nil, fmt.Errorf("belum ada API key — aktifkan dulu di Settings")
	}
	acct, err := providerapi.GetAccount(a.ctx, key)
	if err != nil {
		return nil, fmt.Errorf("%s", redactSecretText(err.Error(), key))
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

// ProviderTest menguji provider AKTIF lewat GET /models:
//   - custom aktif: endpoint custom + credential custom (key kosong tetap
//     tanpa header Authorization; tidak pernah fallback ke key managed);
//   - managed aktif: gateway Developer API + credential managed saja.
//
// Error selalu diredaksi dengan credential yang benar-benar dikirim ke
// request tersebut.
func (a *App) ProviderTest() ProviderTestResult {
	settings, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return ProviderTestResult{Ok: false, Error: "provider settings tidak terbaca"}
	}

	if cp, ok := providerapi.ActiveCustom(settings); ok {
		started := time.Now()
		_, err := providerapi.ListModelsAt(a.ctx, cp.BaseURL, cp.APIKey)
		latency := time.Since(started)
		outcome, errMsg := audit.OutcomeOk, ""
		if err != nil {
			outcome, errMsg = audit.OutcomeError, redactSecretText(err.Error(), cp.APIKey)
		}
		if aerr := a.audit.Record(audit.EventProviderTest, "custom_provider", "", audit.Detail{
			"name":     cp.Name,
			"base_url": providerapi.SanitizedURL(cp.BaseURL),
			"model":    cp.Model,
		}, outcome); aerr != nil {
			a.logger.Error("app: audit provider test", "err", aerr)
		}
		return ProviderTestResult{Ok: err == nil, LatencyMs: latency.Milliseconds(), Error: errMsg}
	}

	key, _ := managedProviderKeyFromSettings(settings)
	if key == "" {
		return ProviderTestResult{Ok: false, Error: "belum ada API key — aktifkan dulu"}
	}
	started := time.Now()
	_, err = providerapi.ListModels(a.ctx, key)
	latency := time.Since(started)
	outcome, errMsg := audit.OutcomeOk, ""
	if err != nil {
		outcome, errMsg = audit.OutcomeError, redactSecretText(err.Error(), key)
	}
	baseURL := providerapi.EffectiveBaseURL()
	model := unquoteSetting(settings[settingProviderModel])
	if err := a.audit.Record(audit.EventProviderTest, "", "", audit.Detail{
		"base_url": baseURL, "model": model,
	}, outcome); err != nil {
		a.logger.Error("app: audit provider test", "err", err)
	}
	return ProviderTestResult{Ok: err == nil, LatencyMs: latency.Milliseconds(), Error: errMsg}
}

// ProviderTestResult payload ProviderTest.
type ProviderTestResult struct {
	Ok        bool   `json:"ok"`
	LatencyMs int64  `json:"latencyMs"`
	Error     string `json:"error,omitempty"`
}
