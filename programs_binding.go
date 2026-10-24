package main

// Binding scope program bug bounty per proyek (issue #21). Konfigurasi
// disimpan sebagai settings JSON per proyek (pola workspaces.list);
// token platform hidup di key global dan TIDAK pernah masuk audit.

import (
	"encoding/json"
	"net/http"

	"agent1337/internal/audit"
	"agent1337/internal/programs"
)

// ScopeGet mengembalikan scope proyek (zero-value bila belum ada).
func (a *App) ScopeGet(projectID string) (programs.ScopeConfig, error) {
	if _, err := a.workspaceEntry(projectID); err != nil {
		return programs.ScopeConfig{}, err
	}
	cfg, _ := programs.Load(a.ctx, a.db, projectID)
	return cfg, nil
}

// ScopeSave menyimpan scope proyek. Nilai Guard adalah keputusan user —
// binding hanya memvalidasi bentuk. Audit scope.change mencatat ringkasan
// (guard, jumlah entri, platform), bukan isi lengkap.
func (a *App) ScopeSave(projectID string, cfg programs.ScopeConfig) (programs.ScopeConfig, error) {
	if _, err := a.workspaceEntry(projectID); err != nil {
		return programs.ScopeConfig{}, err
	}
	if err := programs.Validate(cfg); err != nil {
		return programs.ScopeConfig{}, err
	}
	if err := programs.Save(a.ctx, a.db, projectID, cfg); err != nil {
		return programs.ScopeConfig{}, err
	}
	a.audit.Record(audit.EventScopeChange, "", "", audit.Detail{
		"project": projectID, "guard": cfg.Guard,
		"platform": cfg.Platform, "entries": len(cfg.Entries),
	}, audit.OutcomeOk)
	return cfg, nil
}

// ScopeSyncHackerOne menarik structured scopes program dari Hacker One
// dan menggabungkannya: entri synced lama DIGANTI hasil baru, entri
// manual dibiarkan, Guard tidak disentuh. Token dibaca dari settings
// (ditulis user lewat SettingsSave) — token tidak pernah dikembalikan
// ke frontend lewat binding ini dan tidak masuk audit.
func (a *App) ScopeSyncHackerOne(projectID, handle string) (programs.ScopeConfig, error) {
	if _, err := a.workspaceEntry(projectID); err != nil {
		return programs.ScopeConfig{}, err
	}
	token := a.hackerOneToken()
	synced, err := programs.SyncHackerOne(a.ctx, &http.Client{}, token, handle)
	if err != nil {
		return programs.ScopeConfig{}, err
	}
	cfg, _ := programs.Load(a.ctx, a.db, projectID)
	merged := programs.ScopeConfig{
		Guard:     cfg.Guard, // keputusan user, bukan sinkron
		Platform:  synced.Platform,
		Handle:    synced.Handle,
		Name:      synced.Name,
		PolicyURL: synced.PolicyURL,
		SyncedAt:  synced.SyncedAt,
	}
	for _, e := range cfg.Entries {
		if e.Source != "synced" {
			merged.Entries = append(merged.Entries, e)
		}
	}
	merged.Entries = append(merged.Entries, synced.Entries...)
	if err := programs.Validate(merged); err != nil {
		return programs.ScopeConfig{}, err
	}
	if err := programs.Save(a.ctx, a.db, projectID, merged); err != nil {
		return programs.ScopeConfig{}, err
	}
	a.audit.Record(audit.EventScopeChange, "", "", audit.Detail{
		"project": projectID, "sync": "hackerone", "handle": synced.Handle,
		"synced_entries": len(synced.Entries), "entries": len(merged.Entries),
	}, audit.OutcomeOk)
	return merged, nil
}

// hackerOneToken membaca token dari settings. Nilai settings selalu
// JSON (SettingsSave), jadi bungkus kutipnya dulu. Token kosong = sync
// akan menolak dengan pesan yang menunjuk ke scope panel.
func (a *App) hackerOneToken() string {
	raw, ok, err := a.db.GetSetting(a.ctx, programs.SettingHackerOneToken)
	if err != nil || !ok {
		return ""
	}
	var s string
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return raw
	}
	return s
}
