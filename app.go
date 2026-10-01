// Package main — bridge layer Wails: satu-satunya permukaan yang dipanggil
// frontend. Lihat PLAN/01-ARCHITECTURE.md §4.1.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"agent1337/internal/audit"
	"agent1337/internal/secrets"
	"agent1337/internal/store"
)

// Setting keys yang dikenal Phase 0. Nilai disimpan sebagai string JSON.
const (
	SettingTheme = "theme" // "dark" | "light"
)

// App adalah struct yang dibinding Wails.
type App struct {
	ctx       context.Context
	logger    *slog.Logger
	db        *store.DB
	audit     *audit.Recorder
	keychain  secrets.Keychain
	workspace string
}

// Deps menyimpan layanan yang disiapkan main.go sebelum Wails berjalan,
// sehingga kegagalan inisialisasi DB/logging mematikan aplikasi lebih
// awal daripada menampilkan UI yang mati setengah jalan.
type Deps struct {
	Logger    *slog.Logger
	DB        *store.DB
	Audit     *audit.Recorder
	Keychain  secrets.Keychain
	Workspace string
}

// NewApp membuat bridge dengan dependensi yang sudah siap.
func NewApp(d Deps) *App {
	return &App{
		logger:    d.Logger,
		db:        d.DB,
		audit:     d.Audit,
		keychain:  d.Keychain,
		workspace: d.Workspace,
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.logger.Info("app: startup", "workspace", a.workspace)
}

func (a *App) shutdown(ctx context.Context) {
	a.logger.Info("app: shutdown")
	if err := a.db.Close(); err != nil {
		a.logger.Error("app: close db", "err", err)
	}
}

// SettingsGet mengembalikan seluruh settings (non-rahasia) aplikasi.
func (a *App) SettingsGet() (map[string]string, error) {
	return a.db.AllSettings(a.ctx)
}

// SettingsSave menerapkan patch pada settings, mem-persist, merekam
// audit settings.change, lalu mengembalikan settings hasil merge.
// API key provider tidak pernah lewat sini — milik keychain.
func (a *App) SettingsSave(patch map[string]string) (map[string]string, error) {
	if len(patch) == 0 {
		return a.db.AllSettings(a.ctx)
	}
	for k, v := range patch {
		if !json.Valid([]byte(v)) {
			return nil, fmt.Errorf("settings: value for %q must be a JSON string", k)
		}
		if err := a.db.SetSetting(a.ctx, k, v); err != nil {
			return nil, err
		}
	}
	if err := a.audit.Record(audit.EventSettingsChange, "", "", audit.Detail{
		"keys": keysOf(patch),
	}, audit.OutcomeOk); err != nil {
		a.logger.Error("app: audit settings change", "err", err)
	}
	return a.db.AllSettings(a.ctx)
}

// WorkspaceInfo mengembalikan info workspace untuk ditampilkan UI
// (versi awal dari apa yang nantinya jadi tool utility workspace_info).
func (a *App) WorkspaceInfo() WorkspaceInfo {
	info := WorkspaceInfo{Path: a.workspace}
	if st, err := os.Stat(filepath.Join(a.workspace, "app.db")); err == nil {
		info.DbSizeBytes = st.Size()
	}
	return info
}

// WorkspaceInfo payload untuk WorkspaceInfo().
type WorkspaceInfo struct {
	Path        string `json:"path"`
	DbSizeBytes int64  `json:"dbSizeBytes"`
}

func keysOf(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
