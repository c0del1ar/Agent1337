package main

// Custom provider (BYO endpoint): user menambahkan provider
// OpenAI-compatible miliknya sendiri — base URL + key (opsional untuk
// server lokal) + model. Endpoint Developer API tetap default; custom
// hanya aktif bila dipilih user. Key disimpan di settings lokal (S11,
// perlakuan yang sama dengan provider.api_key) dan TIDAK pernah masuk
// audit.

import (
	"encoding/json"
	"fmt"

	"agent1337/internal/audit"
	"agent1337/internal/providerapi"
)

// listActiveModels mengambil daftar model dari provider AKTIF memakai
// snapshot settings yang sudah dibaca pemanggil: custom (BYO endpoint)
// bila dipilih — dengan BaseURL/APIKey miliknya sendiri — atau Developer
// API dengan managed credential. Error diredaksi memakai credential yang
// benar-benar dikirim ke endpoint tersebut.
func (a *App) listActiveModels(settings map[string]string) ([]providerapi.ModelInfo, error) {
	if cp, ok := providerapi.ActiveCustom(settings); ok {
		models, err := providerapi.ListModelsAt(a.ctx, cp.BaseURL, cp.APIKey)
		if err != nil {
			return nil, fmt.Errorf("%s", redactSecretText(err.Error(), cp.APIKey))
		}
		return models, nil
	}
	key, _ := managedProviderKeyFromSettings(settings)
	if key == "" {
		return nil, fmt.Errorf("belum ada API key — aktifkan dulu di Settings")
	}
	models, err := providerapi.ListModels(a.ctx, key)
	if err != nil {
		return nil, fmt.Errorf("%s", redactSecretText(err.Error(), key))
	}
	return models, nil
}

// saveCustomModelChoice menyimpan pilihan model ke entry custom aktif
// (model custom tidak hidup di setting provider.model global).
func (a *App) saveCustomModelChoice(model string) error {
	settings, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return err
	}
	cp, ok := providerapi.ActiveCustom(settings)
	if !ok {
		return nil
	}
	list, err := providerapi.LoadCustomProviders(settings)
	if err != nil {
		return err
	}
	for i := range list {
		if list[i].ID == cp.ID {
			list[i].Model = model
			break
		}
	}
	return a.saveCustomProviders(list)
}

func (a *App) saveCustomProviders(list []providerapi.CustomProvider) error {
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}
	_, err = a.SettingsSave(map[string]string{
		providerapi.SettingCustomProviders: marshalSetting(string(b)),
	})
	return err
}

// CustomProvidersView payload daftar provider custom + id aktif.
// Satu struct, bukan multi-return: bentuk (T1, T2, error) tidak tentu
// nasibnya di marshalling binding Wails — konvensi rumah (T, error).
type CustomProvidersView struct {
	List   []providerapi.CustomProvider `json:"list"`
	Active string                       `json:"active"`
}

// maskCustomProviders menyalin daftar dengan API key tersamar untuk UI.
func maskCustomProviders(list []providerapi.CustomProvider) []providerapi.CustomProvider {
	out := make([]providerapi.CustomProvider, len(list))
	for i, p := range list {
		p.APIKey = maskKey(p.APIKey)
		p.BaseURL = providerapi.SanitizedURL(p.BaseURL)
		out[i] = p
	}
	return out
}

// preserveCustomKeys memulihkan key tersimpan bila UI mengirim balik
// bentuk tersamar yang tidak berubah (UI tidak pernah melihat key utuh).
func preserveCustomKeys(incoming, stored []providerapi.CustomProvider) []providerapi.CustomProvider {
	byID := make(map[string]string, len(stored))
	for _, p := range stored {
		byID[p.ID] = p.APIKey
	}
	out := make([]providerapi.CustomProvider, len(incoming))
	for i, p := range incoming {
		if old, ok := byID[p.ID]; ok && old != "" && (p.APIKey == "" || p.APIKey == maskKey(old)) {
			// Omitted/empty credential field or the masked round-trip means
			// "keep the stored key". Providing a different value replaces it.
			p.APIKey = old
		}
		out[i] = p
	}
	return out
}

// CustomProvidersList mengembalikan daftar provider custom user dengan
// API key tersamar — key utuh tidak pernah keluar ke UI.
func (a *App) CustomProvidersList() (CustomProvidersView, error) {
	settings, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return CustomProvidersView{}, err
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

// CustomProvidersSave menyimpan daftar provider custom (validasi bentuk
// di ParseCustomProviders). Audit hanya nama — key tidak pernah masuk.
func (a *App) CustomProvidersSave(list []providerapi.CustomProvider) (CustomProvidersView, error) {
	// UI tidak pernah menerima key utuh: bila field key dikirim balik
	// dalam bentuk tersamar untuk id yang sama, pakai key tersimpan.
	if settings, err := a.db.AllSettings(a.ctx); err == nil {
		if stored, err := providerapi.LoadCustomProviders(settings); err == nil {
			list = preserveCustomKeys(list, stored)
		}
	}
	// Simpan hasil VALIDASI, bukan input: ParseCustomProviders mengisi
	// id yang kosong — input mentah punya id kosong dan tiap pembacaan
	// akan menghasilkan ulang id berbeda.
	validated, err := providerapi.ParseCustomProviders(mustJSON(list))
	if err != nil {
		return CustomProvidersView{}, err
	}
	if err := a.saveCustomProviders(validated); err != nil {
		return CustomProvidersView{}, err
	}
	names := make([]string, 0, len(validated))
	for _, p := range validated {
		names = append(names, p.Name)
	}
	a.audit.Record(audit.EventSettingsChange, "", "", audit.Detail{
		"custom_providers": names,
	}, audit.OutcomeOk)
	return a.CustomProvidersList()
}

// CustomProviderActivate mengaktifkan satu provider custom: endpoint
// DIUJI dulu dengan GET /models (key kosong dibolehkan untuk server
// lokal); model = pilihan tersimpan atau entri pertama. Setelah aktif,
// seluruh percakapan baru memakai endpoint ini.
func (a *App) CustomProviderActivate(id string) (providerapi.CustomProvider, error) {
	settings, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return providerapi.CustomProvider{}, err
	}
	list, err := providerapi.LoadCustomProviders(settings)
	if err != nil {
		return providerapi.CustomProvider{}, err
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
		return providerapi.CustomProvider{}, fmt.Errorf("custom provider %q tidak ditemukan", id)
	}
	models, err := providerapi.ListModelsAt(a.ctx, cp.BaseURL, cp.APIKey)
	model := cp.Model
	redactedErr := ""
	if err != nil {
		redactedErr = redactSecretText(err.Error(), cp.APIKey)
	}
	if err != nil {
		// Fallback: endpoint tanpa /models yang berfungsi (mis. lapisan
		// kompatibilitas Anthropic) TETAP boleh diaktifkan bila user
		// sudah memasukkan nama model — model tak terverifikasi, dan
		// itu tercatat jujur di audit. Tanpa model = tolak (tanpa itu
		// runtime tidak punya apa-apa untuk dipanggil).
		if model == "" {
			a.audit.Record(audit.EventProviderTest, "custom_provider", "", audit.Detail{
				"name": cp.Name, "err": redactedErr,
			}, audit.OutcomeError)
			return providerapi.CustomProvider{}, fmt.Errorf("%s", redactedErr)
		}
		models = nil
	} else if model == "" {
		if model, err = providerapi.PickModel(models); err != nil {
			return providerapi.CustomProvider{}, fmt.Errorf("%s", redactSecretText(err.Error(), cp.APIKey))
		}
		cp.Model = model
		// Simpan pilihan awal ke entry supaya runtime pakai model ini.
		updated := list
		for i := range updated {
			if updated[i].ID == cp.ID {
				updated[i].Model = model
			}
		}
		if err := a.saveCustomProviders(updated); err != nil {
			return providerapi.CustomProvider{}, err
		}
	}
	if _, err := a.SettingsSave(map[string]string{
		providerapi.SettingCustomActive: marshalSetting(cp.ID),
	}); err != nil {
		return providerapi.CustomProvider{}, err
	}
	a.modelsMu.Lock()
	a.modelsCache = providerapi.ModelIDs(models)
	a.modelsMu.Unlock()
	a.audit.Record(audit.EventProviderTest, "custom_provider", "", audit.Detail{
		"name": cp.Name, "model": model, "models": len(models),
		"verified": err == nil,
	}, audit.OutcomeOk)
	cp.APIKey = maskKey(cp.APIKey)
	cp.BaseURL = providerapi.SanitizedURL(cp.BaseURL)
	return cp, nil
}

// CustomProviderDeactivate kembali ke Developer API (endpoint bawaan).
func (a *App) CustomProviderDeactivate() error {
	if err := a.db.DeleteSetting(a.ctx, providerapi.SettingCustomActive); err != nil {
		return err
	}
	a.modelsMu.Lock()
	a.modelsCache = nil
	a.modelsMu.Unlock()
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
// picker chat. Endpoint tanpa /models → error (flyout menampilkan
// catatan; provider tetap bisa diaktifkan dengan model manual).
func (a *App) CustomProviderModels(id string) ([]string, error) {
	settings, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return nil, err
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
		if err != nil {
			return nil, fmt.Errorf("%s", redactSecretText(err.Error(), p.APIKey))
		}
		return providerapi.ModelIDs(models), nil
	}
	return nil, fmt.Errorf("custom provider %q tidak ditemukan", id)
}
