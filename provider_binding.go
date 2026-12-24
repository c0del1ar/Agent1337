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

// providerKey mengambil API key: settings DB → env AGENT1337_API_KEY.
// Penyimpanan lokal plaintext adalah keputusan S11 (keyring dihapus);
// di produksi nanti key LLM tidak pernah disentuh user — lewat API
// developer dengan sistem kredit (login/token), bukan BYO key.
func (a *App) providerKey() (string, error) {
	settings, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return "", err
	}
	// Custom provider aktif: key miliknya (boleh kosong — server lokal).
	if cp, ok := providerapi.ActiveCustom(settings); ok {
		return cp.APIKey, nil
	}
	if k := unquoteSetting(settings[settingProviderAPIKey]); k != "" {
		return k, nil
	}
	return os.Getenv("AGENT1337_API_KEY"), nil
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

// ProviderGet mengembalikan status provider aktif: endpoint tetap
// Developer API (konstanta, PLAN/09), model yang dipilih gateway saat
// aktivasi, dan mask key (key tidak pernah keluar utuh).
func (a *App) ProviderGet() ProviderInfo {
	settings, _ := a.db.AllSettings(a.ctx)
	key, _ := a.providerKey()
	fromEnv := false
	if stored := unquoteSetting(settings[settingProviderAPIKey]); stored == "" &&
		os.Getenv("AGENT1337_API_KEY") != "" {
		fromEnv = true
	}
	a.modelsMu.RLock()
	cached := append([]string(nil), a.modelsCache...)
	a.modelsMu.RUnlock()
	base := providerapi.EffectiveBaseURL()
	model := unquoteSetting(settings[settingProviderModel])
	info := ProviderInfo{
		BaseURL: base, Model: model,
		HasKey: key != "", KeyMask: maskKey(key), FromEnv: fromEnv,
		Models: cached,
	}
	if cp, ok := providerapi.ActiveCustom(settings); ok {
		info.BaseURL = providerapi.SanitizedURL(cp.BaseURL)
		info.Custom = true
		info.CustomName = cp.Name
		if cp.Model != "" {
			info.Model = cp.Model
		}
		if cp.APIKey == "" {
			info.HasKey = false
			info.KeyMask = ""
		}
	}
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
	key, err := a.providerKey()
	if key == "" && !isCustom {
		return nil, fmt.Errorf("belum ada API key — aktifkan dulu di Settings")
	}
	if err != nil {
		return nil, err
	}
	models, err := a.listActiveModels(key)
	if err != nil {
		return nil, fmt.Errorf("%s", redactSecretText(err.Error(), key))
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
	key, err := a.providerKey()
	if key == "" && !isCustom {
		return ProviderInfo{}, fmt.Errorf("belum ada API key — aktifkan dulu di Settings")
	}
	if err != nil {
		return ProviderInfo{}, err
	}
	if model == "" {
		return ProviderInfo{}, fmt.Errorf("model kosong")
	}
	models, err := a.listActiveModels(key)
	if err != nil {
		return ProviderInfo{}, fmt.Errorf("%s", redactSecretText(err.Error(), key))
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

// ProviderBalance mengambil saldo kredit + usage dari GET /api/me —
// metering ada di sisi server; klien hanya menampilkan (PLAN/09 §1).
func (a *App) ProviderBalance() (*ProviderAccount, error) {
	key, _ := a.providerKey()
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

// ProviderTest menguji koneksi ke Developer API (GET /models dengan key
// tersimpan) — memvalidasi key + keterjangkauan gateway.
func (a *App) ProviderTest() ProviderTestResult {
	info := a.ProviderGet()
	key, _ := a.providerKey()
	if key == "" {
		return ProviderTestResult{Ok: false, Error: "belum ada API key — aktifkan dulu"}
	}
	started := time.Now()
	_, err := providerapi.ListModels(a.ctx, key)
	latency := time.Since(started)
	outcome, errMsg := audit.OutcomeOk, ""
	if err != nil {
		outcome, errMsg = audit.OutcomeError, redactSecretText(err.Error(), key)
	}
	if err := a.audit.Record(audit.EventProviderTest, "", "", audit.Detail{
		"base_url": info.BaseURL, "model": info.Model,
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
