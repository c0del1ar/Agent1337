package main

// settings_binding.go — settings aplikasi dan konfigurasi deny list
// (tools.deny / paths.deny). Nilai settings disimpan sebagai JSON string;
// helper marshal/unquote tinggal di sini karena dipakai lintas domain.

import (
	"encoding/json"
	"fmt"
	"strings"

	"agent1337/internal/audit"
	"agent1337/internal/gateway"
	"agent1337/internal/perf"
	"agent1337/internal/providerapi"
	"agent1337/internal/store"
)

// Setting keys yang dikenal Phase 0. Nilai disimpan sebagai string JSON.
const (
	SettingTheme = "theme" // "dark" | "light"
)

// ============ settings ============

// SettingsGet mengembalikan seluruh settings aplikasi dengan nilai
// rahasia ditutup — UI hanya perlu tahu keberadaannya, bukan isinya.
func (a *App) SettingsGet() (map[string]string, error) {
	all, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return nil, err
	}
	return store.RedactSecrets(all), nil
}

// SettingsSave menerapkan patch pada settings, mem-persist, merekam
// audit settings.change, lalu mengembalikan settings hasil merge.
func isManagedProviderSetting(key string) bool {
	switch key {
	case providerapi.SettingCustomProviders, providerapi.SettingCustomActive,
		settingProviderAPIKey, settingProviderModel, settingProviderBaseURL:
		return true
	}
	return false
}

func (a *App) SettingsSave(patch map[string]string) (map[string]string, error) {
	if len(patch) == 0 {
		all, err := a.db.AllSettings(a.ctx)
		if err != nil {
			return nil, err
		}
		return store.RedactSecrets(all), nil
	}
	for k, v := range patch {
		if !json.Valid([]byte(v)) {
			return nil, fmt.Errorf("settings: value for %q must be a JSON string", k)
		}
		if isManagedProviderSetting(k) {
			return nil, fmt.Errorf("settings: %q is managed by provider APIs; use the provider settings controls", k)
		}
	}
	if err := a.db.ApplySettings(a.ctx, patch, nil); err != nil {
		return nil, err
	}
	if _, changed := patch[perf.SettingSmartAgent]; changed && a.agent != nil {
		a.agent.RefreshConversationLimit(a.ctx)
	}
	if err := a.audit.Record(audit.EventSettingsChange, "", "", audit.Detail{
		"keys": keysOf(patch),
	}, audit.OutcomeOk); err != nil {
		a.logger.Error("app: audit settings change", "err", err)
	}
	all, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return nil, err
	}
	return store.RedactSecrets(all), nil
}

// ToolDenyGet mengembalikan pola deny list per-tool (PLAN/13 §5 #6)
// apa adanya — satu pola per elemen, tanpa kompilasi.
func (a *App) ToolDenyGet() ([]string, error) {
	all, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return nil, err
	}
	raw := gateway.UnquoteSettingValue(all[gateway.SettingToolDeny])
	var out []string
	for _, line := range strings.FieldsFunc(raw, func(r rune) bool { return r == '\n' || r == ',' || r == '\r' }) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out, nil
}

// ToolDenySet menyimpan deny list per-tool. Setiap pola divalidasi
// SEBELUM tersimpan — daftar berpola rusak jangan pernah menggantikan
// daftar lama yang sah. Perubahan tercatat di audit lewat
// SettingsSave (settings.change, kunci tools.deny).
func (a *App) ToolDenySet(patterns []string) ([]string, error) {
	clean := make([]string, 0, len(patterns))
	for _, p := range patterns {
		p = strings.TrimSpace(p)
		if p == "" || strings.HasPrefix(p, "#") {
			continue
		}
		clean = append(clean, p)
	}
	if _, err := gateway.ParseDenyPatterns(strings.Join(clean, "\n")); err != nil {
		return nil, err
	}
	if _, err := a.SettingsSave(map[string]string{
		gateway.SettingToolDeny: marshalSetting(strings.Join(clean, "\n")),
	}); err != nil {
		return nil, err
	}
	return clean, nil
}

// PathDenyGet mengembalikan prefix path yang dilarang (kebijakan
// paths.deny) apa adanya — satu pola per elemen.
func (a *App) PathDenyGet() ([]string, error) {
	all, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return nil, err
	}
	raw := gateway.UnquoteSettingValue(all[gateway.SettingPathDeny])
	var out []string
	for _, line := range strings.FieldsFunc(raw, func(r rune) bool { return r == '\n' || r == ',' || r == '\r' }) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out, nil
}

// PathDenySet menyimpan deny list path untuk tool file. Pola dinormalisasi
// (~/ekspansi, Clean) sebelum tersimpan; perubahan tercatat di audit
// lewat SettingsSave (settings.change, kunci paths.deny).
func (a *App) PathDenySet(patterns []string) ([]string, error) {
	clean := gateway.ParsePathDenyPatterns(strings.Join(patterns, "\n"))
	if _, err := a.SettingsSave(map[string]string{
		gateway.SettingPathDeny: marshalSetting(strings.Join(clean, "\n")),
	}); err != nil {
		return nil, err
	}
	return clean, nil
}

func marshalSetting(v string) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func unquoteSetting(s string) string {
	var out string
	if err := json.Unmarshal([]byte(s), &out); err == nil {
		return out
	}
	return s
}

func keysOf(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
