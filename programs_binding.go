package main

// Binding scope program bug bounty per proyek (issue #21). Konfigurasi
// disimpan sebagai settings JSON per proyek (pola workspaces.list);
// token platform hidup di key global dan TIDAK pernah masuk audit.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"agent1337/internal/audit"
	"agent1337/internal/programs"
)

// BugHuntingStatus adalah posture efektif untuk UI (status bar, hero,
// TaskSidebar): mode Bug Hunting aktif atau tidak, scope program proyek
// dimuat atau tidak, dan apakah scope guard sedang menegakkan.
type BugHuntingStatus struct {
	Enabled     bool `json:"enabled"`
	ScopeLoaded bool `json:"scopeLoaded"`
	GuardActive bool `json:"guardActive"`
}

// BugHuntingStatus mengembalikan posture efektif untuk projectID (kosong =
// percakapan umum, mengikuti default global).
func (a *App) BugHuntingStatus(projectID string) (BugHuntingStatus, error) {
	enabled := programs.BugHuntingEnabled(a.ctx, a.db, projectID)
	loaded := projectID != "" && programs.ScopeLoaded(a.ctx, a.db, projectID)
	return BugHuntingStatus{
		Enabled:     enabled,
		ScopeLoaded: loaded,
		GuardActive: enabled && loaded,
	}, nil
}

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
		"project": projectID, "guard": cfg.Guard, "bugHunting": cfg.BugHunting,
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
		Guard:      cfg.Guard, // keputusan user, bukan sinkron
		BugHunting: cfg.BugHunting,
		Platform:   synced.Platform,
		Handle:     synced.Handle,
		Name:       synced.Name,
		PolicyURL:  synced.PolicyURL,
		SyncedAt:   synced.SyncedAt,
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

// maskAuthProfiles hides stored session credential values before they
// leave the backend; the UI only needs alias/kind/name metadata.
func maskAuthProfiles(profiles []programs.AuthProfile) []programs.AuthProfile {
	out := make([]programs.AuthProfile, len(profiles))
	for i, p := range profiles {
		p.Value = maskKey(p.Value)
		out[i] = p
	}
	return out
}

// preserveAuthProfileSecrets restores stored credential values when the
// UI round-trips a masked value (or omits an existing alias' value).
// Supplying a different value explicitly replaces the stored secret.
func preserveAuthProfileSecrets(incoming, stored []programs.AuthProfile) []programs.AuthProfile {
	byAlias := make(map[string]string, len(stored))
	for _, p := range stored {
		byAlias[p.Alias] = p.Value
	}
	out := make([]programs.AuthProfile, len(incoming))
	for i, p := range incoming {
		p.Alias = strings.TrimSpace(p.Alias)
		if old, ok := byAlias[p.Alias]; ok && old != "" {
			if p.Value == "" || p.Value == maskKey(old) {
				p.Value = old
			}
		}
		out[i] = p
	}
	return out
}

// AuthProfilesGet mengembalikan profil sesi proyek dengan value tersamar;
// nilai kredensial tidak pernah keluar utuh ke UI.
func (a *App) AuthProfilesGet(projectID string) ([]programs.AuthProfile, error) {
	if _, err := a.workspaceEntry(projectID); err != nil {
		return nil, err
	}
	return maskAuthProfiles(programs.LoadAuthProfiles(a.ctx, a.db, projectID)), nil
}

// AuthProfilesSave menyimpan profil sesi proyek. Masked/omitted existing
// values preserve stored credentials; explicit new values replace them.
// Audit hanya mencatat alias + kind — nilai sesi tidak pernah masuk audit.
func (a *App) AuthProfilesSave(projectID string, profiles []programs.AuthProfile) error {
	if _, err := a.workspaceEntry(projectID); err != nil {
		return err
	}
	profiles = preserveAuthProfileSecrets(profiles, programs.LoadAuthProfiles(a.ctx, a.db, projectID))
	if err := programs.SaveAuthProfiles(a.ctx, a.db, projectID, profiles); err != nil {
		return err
	}
	summary := make([]string, 0, len(profiles))
	for _, p := range profiles {
		summary = append(summary, p.Alias+":"+p.Kind)
	}
	a.audit.Record(audit.EventScopeChange, "", "", audit.Detail{
		"project": projectID, "auth_profiles": summary,
	}, audit.OutcomeOk)
	return nil
}

// AuthProfileVerify menguji satu profil dengan SATU GET ke URL verifikasi
// pilihan user. Laporan hanya: status HTTP + apakah nilai sesi ter-echo
// balik di body (ditopengi). Tidak ada crawl, tidak menyimpan body.
func (a *App) AuthProfileVerify(projectID, alias, verifyURL string) (map[string]any, error) {
	if _, err := a.workspaceEntry(projectID); err != nil {
		return nil, err
	}
	name, value, ok := programs.ResolveAuthProfile(a.ctx, a.db, projectID, alias)
	if !ok {
		return nil, fmt.Errorf("auth profile %q tidak dikenal", alias)
	}
	if !strings.HasPrefix(verifyURL, "http://") && !strings.HasPrefix(verifyURL, "https://") {
		return nil, fmt.Errorf("URL verifikasi harus http(s)://…")
	}
	req, err := http.NewRequestWithContext(a.ctx, http.MethodGet, verifyURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set(name, value)
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return map[string]any{
		"status": resp.StatusCode,
		// Kehadiran sesi dilaporkan TANPA nilainya.
		"echoed": strings.Contains(string(body), value),
	}, nil
}
