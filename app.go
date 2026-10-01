// Package main — bridge layer Wails: satu-satunya permukaan yang dipanggil
// frontend. Lihat PLAN/01-ARCHITECTURE.md §4.1.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"agent1337/internal/audit"
	"agent1337/internal/gateway"
	"agent1337/internal/registry"
	"agent1337/internal/secrets"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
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
	tasks     *taskmgr.Manager
	gateway   *gateway.Gateway
	recovered []string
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
	Tasks     *taskmgr.Manager
	Gateway   *gateway.Gateway
	Recovered []string
}

// NewApp membuat bridge dengan dependensi yang sudah siap.
func NewApp(d Deps) *App {
	logger := d.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &App{
		logger:    logger,
		db:        d.DB,
		audit:     d.Audit,
		keychain:  d.Keychain,
		workspace: d.Workspace,
		tasks:     d.Tasks,
		gateway:   d.Gateway,
		recovered: d.Recovered,
	}
}

// wailsSink mengirim event hasil batching task manager ke frontend.
// Defensif: tanpa Wails context (unit test) emit dilewati — runtime
// Wails panik bila ctx tidak membawa "events".
type wailsSink struct{ ctx context.Context }

func (s wailsSink) Emit(event string, payload any) {
	if s.ctx == nil || s.ctx.Value("events") == nil {
		return
	}
	wailsruntime.EventsEmit(s.ctx, event, payload)
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.tasks.SetSink(wailsSink{ctx: ctx})
	a.logger.Info("app: startup", "workspace", a.workspace)
	if len(a.recovered) > 0 {
		wailsruntime.EventsEmit(ctx, "workspace:recovered", map[string]any{"taskIds": a.recovered})
	}
}

func (a *App) shutdown(ctx context.Context) {
	a.logger.Info("app: shutdown")
	a.tasks.Stop()
	if err := a.db.Close(); err != nil {
		a.logger.Error("app: close db", "err", err)
	}
}

// ============ settings ============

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

// ============ tools (manifest untuk UI) ============

// ToolList mengembalikan manifest publik seluruh tool (form UI).
func (a *App) ToolList() []ToolInfo {
	var out []ToolInfo
	for _, t := range registry.All() {
		out = append(out, ToolInfo{
			Name: t.Name, Version: t.Version, Category: t.Category,
			Kind: string(t.Kind), Description: t.Description,
			Params: t.Params, MaxTargets: t.MaxTargets,
		})
	}
	return out
}

// ToolInfo payload ToolList.
type ToolInfo struct {
	Name        string           `json:"name"`
	Version     string           `json:"version"`
	Category    string           `json:"category"`
	Kind        string           `json:"kind"`
	Description string           `json:"description"`
	Params      []registry.Param `json:"params"`
	MaxTargets  int              `json:"maxTargets"`
}

// DevRunTool adalah "direct mode" dev (PLAN/08 Phase 1): menjalankan tool
// tanpa chat, memakai jalur gateway→taskmgr yang sama dengan produksi.
// UI hanya menampilkan ini pada build dev (import.meta.env.DEV).
func (a *App) DevRunTool(toolName string, args map[string]any) gateway.Result {
	a.logger.Info("dev: run tool", "tool", toolName)
	return a.gateway.Execute(a.ctx, toolName, args, "")
}

// ============ tasks ============

// TaskList mengembalikan task terbaru (dari DB) dengan counter.
func (a *App) TaskList() ([]taskmgr.DTO, error) {
	rows, err := a.db.ListTasks(a.ctx, 100)
	if err != nil {
		return nil, err
	}
	out := make([]taskmgr.DTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, a.taskDTO(row))
	}
	return out, nil
}

// TaskGet mengembalikan satu task by ID.
func (a *App) TaskGet(id string) (taskmgr.DTO, error) {
	// Task aktif di memori: DTO punya progres live.
	if t, ok := a.tasks.Get(id); ok {
		return t.SnapshotDTO(), nil
	}
	row, err := a.db.GetTask(a.ctx, id)
	if err != nil {
		return taskmgr.DTO{}, err
	}
	return a.taskDTO(row), nil
}

func (a *App) taskDTO(row store.Task) taskmgr.DTO {
	counters, _ := a.db.GetCounters(a.ctx, row.ID)
	var params map[string]any
	_ = json.Unmarshal([]byte(row.Params), &params)
	dto := taskmgr.DTO{
		ID: row.ID, Tool: row.Tool, ToolVersion: row.ToolVersion,
		Status: row.Status, Params: params, Workdir: row.Workdir,
		CreatedAt: row.CreatedAt, Counters: counters,
	}
	if row.ConversationID != nil {
		dto.ConvID = *row.ConversationID
	}
	if row.FailReason != nil {
		dto.FailReason = *row.FailReason
	}
	if row.StartedAt != nil {
		dto.StartedAt = *row.StartedAt
	}
	if row.FinishedAt != nil {
		dto.FinishedAt = *row.FinishedAt
	}
	return dto
}

// TaskResultsPage mengembalikan satu halaman hasil + total (filter state).
func (a *App) TaskResultsPage(taskID string, offset, limit int, state string) (ResultPage, error) {
	rows, err := a.db.QueryResults(a.ctx, taskID, state, offset, limit)
	if err != nil {
		return ResultPage{}, err
	}
	total, err := a.db.CountResults(a.ctx, taskID, state)
	if err != nil {
		return ResultPage{}, err
	}
	return ResultPage{Rows: rows, Total: total}, nil
}

// ResultPage payload TaskResultsPage.
type ResultPage struct {
	Rows  []store.ResultRow `json:"rows"`
	Total int               `json:"total"`
}

// TaskLogs mengembalikan baris log setelah seq tertentu. Untuk task
// aktif memakai ring buffer (re-attach cepat), sisanya DB.
func (a *App) TaskLogs(taskID string, afterSeq int64, limit int) ([]store.LogRow, error) {
	if t, ok := a.tasks.Get(taskID); ok {
		return t.Ring().After(afterSeq, limit), nil
	}
	return a.db.QueryLogsAfter(a.ctx, taskID, afterSeq, limit)
}

// TaskLogTail mengembalikan N baris log terakhir (buka detail task panjang).
func (a *App) TaskLogTail(taskID string, limit int) ([]store.LogRow, error) {
	if t, ok := a.tasks.Get(taskID); ok {
		all := t.Ring().Snapshot()
		if len(all) > limit {
			all = all[len(all)-limit:]
		}
		return all, nil
	}
	return a.db.QueryLogsTail(a.ctx, taskID, limit)
}

// TaskArtifacts mengembalikan daftar artifact task + path absolut.
func (a *App) TaskArtifacts(taskID string) ([]store.Artifact, error) {
	return a.db.ListArtifacts(a.ctx, taskID)
}

// TaskCancel meminta pembatalan task (latensi rendah, bukan via LLM — M5).
func (a *App) TaskCancel(taskID string) error {
	return a.tasks.Cancel(taskID)
}

// ============ workspace ============

// WorkspaceInfo mengembalikan info workspace untuk ditampilkan UI.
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

// WorkspaceOpen membuka path hasil artifact di file manager OS. Hanya
// path di dalam workspace yang diizinkan (path dari backend, bukan teks
// model — PLAN/07 §1).
func (a *App) WorkspaceOpen(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	wsAbs, _ := filepath.Abs(a.workspace)
	if !strings.HasPrefix(abs, wsAbs+string(os.PathSeparator)) && abs != wsAbs {
		return fmt.Errorf("path di luar workspace: %s", abs)
	}
	if _, err := os.Stat(abs); err != nil {
		return fmt.Errorf("path tidak ada: %s", abs)
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer", abs)
	case "darwin":
		cmd = exec.Command("open", abs)
	default:
		cmd = exec.Command("xdg-open", abs)
	}
	return cmd.Start()
}

func keysOf(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
