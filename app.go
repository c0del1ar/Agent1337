// Package main — bridge layer Wails: satu-satunya permukaan yang dipanggil
// frontend. Lihat PLAN/01-ARCHITECTURE.md §4.1.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/oklog/ulid/v2"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"agent1337/internal/agent"
	"agent1337/internal/audit"
	"agent1337/internal/browser"
	"agent1337/internal/desktop"
	"agent1337/internal/gateway"
	"agent1337/internal/housekeeping"
	"agent1337/internal/mcp"
	"agent1337/internal/programs"
	"agent1337/internal/providerapi"
	"agent1337/internal/proxy"
	"agent1337/internal/registry"
	"agent1337/internal/report"
	"agent1337/internal/runstate"
	"agent1337/internal/skills"
	"agent1337/internal/stix"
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
	workspace string
	tasks     *taskmgr.Manager
	gateway   *gateway.Gateway
	agent     *agent.Runtime
	runs      *runstate.Service
	recovered []string
	mcp       *mcp.Manager
	// browser mengelola sesi Chromium profil persisten (ADR 0002):
	// jendela login platform + sesi tool browser_*. Nil pada build/test
	// tanpa wiring — binding menolak dengan pesan jelas.
	browser *browser.Manager
	// proxy mengelola listener traffic capture per proyek (P0 core-gaps).
	// Nil pada test tanpa wiring.
	proxy *proxy.Manager
	// workspaceMu serializes managed project creation/removal and startup
	// reconciliation so registry updates cannot race each other.
	workspaceMu sync.Mutex
	// playbookWG menunggu goroutine run playbook (run produksi async
	// di bawah a.ctx; test menunggu lewat ini).
	playbookWG     sync.WaitGroup
	desktopMu      sync.RWMutex
	desktopFocused bool
	desktopVisible bool
	forcedQuit     bool
	trayStarted    bool
	// modelsMu melindungi modelsCache: daftar model yang ditawarkan
	// gateway, diisi saat aktivasi dan di-refresh lewat ProviderModels.
	// Dipakai UI untuk menampilkan picker pilihan model (bukan lagi
	// dipilih otomatis gateway saja).
	modelsMu    sync.RWMutex
	modelsCache []string
}

// Deps menyimpan layanan yang disiapkan main.go sebelum Wails berjalan,
// sehingga kegagalan inisialisasi DB/logging mematikan aplikasi lebih
// awal daripada menampilkan UI yang mati setengah jalan.
type Deps struct {
	Logger    *slog.Logger
	DB        *store.DB
	Audit     *audit.Recorder
	Workspace string
	Tasks     *taskmgr.Manager
	Gateway   *gateway.Gateway
	Agent     *agent.Runtime
	Recovered []string
	MCP       *mcp.Manager
	Browser   *browser.Manager
	Proxy     *proxy.Manager
}

// NewApp membuat bridge dengan dependensi yang sudah siap.
func NewApp(d Deps) *App {
	logger := d.Logger
	if logger == nil {
		logger = slog.Default()
	}
	app := &App{
		logger:    logger,
		db:        d.DB,
		audit:     d.Audit,
		workspace: d.Workspace,
		tasks:     d.Tasks,
		gateway:   d.Gateway,
		agent:     d.Agent,
		recovered: d.Recovered,
		mcp:       d.MCP,
		browser:   d.Browser,
		proxy:     d.Proxy,
	}
	if d.DB != nil {
		app.runs = runstate.New(d.DB, logger)
		app.runs.SetEmitter(func(event string, payload any) {
			if app.ctx != nil && app.ctx.Value("events") != nil {
				wailsruntime.EventsEmit(app.ctx, event, payload)
			}
		})
	}
	return app
}

// wailsSink mengirim event hasil batching task manager ke frontend.
// Defensif: tanpa Wails context (unit test) emit dilewati — runtime
// Wails panik bila ctx tidak membawa "events".
type wailsSink struct {
	ctx context.Context
	app *App
}

func (s wailsSink) Emit(event string, payload any) {
	if s.ctx == nil || s.ctx.Value("events") == nil {
		return
	}
	wailsruntime.EventsEmit(s.ctx, event, payload)
	if s.app != nil {
		s.app.desktopEvent(event, payload)
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	sink := wailsSink{ctx: ctx, app: a}
	a.tasks.SetSink(sink)
	a.agent.SetEmitter(sink)
	// Multi-workspace (PLAN/08 post-MVP): task percakapan terikat proyek
	// menulis Results di folder proyeknya.
	a.tasks.SetWorkspaceResolver(a.workspaceForConversation)
	a.tasks.SetProjectWorkspaceResolver(a.projectWorkspaceFor)
	// OAuth MCP (server remote): buka URL otorisasi di browser sistem —
	// package mcp tidak bisa import wails, jadi dibungkus di sini.
	if a.mcp != nil {
		a.mcp.SetURLOpener(func(u string) {
			wailsruntime.BrowserOpenURL(ctx, u)
		})
		a.mcp.SetEmitter(sink)
	}
	a.logger.Info("app: startup", "workspace", a.workspace)
	// Sesi Private tidak boleh bertahan melewati restart — sisa crash
	// dibersihkan sebelum UI membaca daftar percakapan.
	a.purgeStaleEphemeralSessions(ctx)
	// Reconcile interrupted managed-project creation before the UI reads
	// the registry or housekeeping starts.
	if err := a.reconcileManagedProjects(); err != nil {
		a.logger.Warn("app: reconcile managed projects", "err", err)
	}
	// Retensi & kebersihan workspace (PLAN/06 §5): prune task_logs > 7
	// hari + sapu folder Results yatim, sekarang lalu tiap 24 jam.
	housekeeping.Start(ctx, a.db, a.workspace, a.logger)
	// Skill bawaan (bug hunting): seed copy-once ke workspace .skills —
	// editan user tidak pernah ditimpa.
	if err := skills.Seed(a.workspace); err != nil {
		a.logger.Warn("app: seed bundled skills", "err", err)
	}
	// Watcher scope program (issue #30): sinkron berkala per proyek
	// opt-in; delta tercatat di audit (tanpa isi scope penuh).
	programs.StartWatcher(ctx, a.db, a.logger, func(wsID string, d programs.DeltaScope) {
		a.audit.Record(audit.EventProgramsDelta, "", "", audit.Detail{
			"project": wsID, "added": len(d.Added),
			"removed": len(d.Removed), "changed": len(d.Changed),
		}, audit.OutcomeOk)
		// UI (issue #30): toast + badge proyek di sidebar. Payload hanya
		// id proyek + hitungan — isi scope tidak ikut event.
		wailsruntime.EventsEmit(ctx, "programs:delta", map[string]any{
			"projectId": wsID,
			"added":     len(d.Added),
			"removed":   len(d.Removed),
			"changed":   len(d.Changed),
		})
	})
	if len(a.recovered) > 0 {
		wailsruntime.EventsEmit(ctx, "workspace:recovered", map[string]any{"taskIds": a.recovered})
		if desktop.PlatformAvailable() {
			if settings, err := a.db.AllSettings(ctx); err == nil && unquoteSetting(settings[settingDesktopNotifications]) == "true" {
				title, body := desktop.NotificationText(desktop.Event{Kind: "interrupted"})
				_ = desktop.Notify(title, body, "")
			}
		}
	}
	if desktop.PlatformAvailable() {
		// Klik toast Windows membawa taskID; teruskan ke frontend sebagai
		// aksi desktop:action "open-task" agar jendela fokus + drawer terbuka.
		desktop.SetActivationHandler(func(taskID string) {
			a.DesktopAction("open-task", taskID)
			wailsruntime.WindowShow(a.ctx)
		})
		if settings, err := a.db.AllSettings(ctx); err == nil &&
			(unquoteSetting(settings[settingDesktopCloseToTray]) == "true" ||
				unquoteSetting(settings[settingDesktopStartAtLogin]) == "true") {
			a.startDesktopTray()
		}
	}
}

func (a *App) beforeClose(ctx context.Context) bool {
	rows, err := a.db.ListNonTerminalTasks(ctx)
	if err != nil || len(rows) == 0 {
		return false
	}
	view, err := a.DesktopGet()
	if err == nil && view.Preferences.CloseToTray && desktop.PlatformAvailable() {
		wailsruntime.WindowHide(ctx)
		return true
	}
	choice, err := wailsruntime.MessageDialog(ctx, wailsruntime.MessageDialogOptions{
		Type: wailsruntime.QuestionDialog, Title: "Work is still active",
		Message:       "Quit and stop active work, or keep Agent1337 running in the tray?",
		Buttons:       []string{"Keep running in tray", "Quit anyway", "Cancel"},
		DefaultButton: "Cancel", CancelButton: "Cancel",
	})
	if err != nil || choice == "Cancel" || choice == "" {
		return true
	}
	if choice == "Keep running in tray" && desktop.PlatformAvailable() {
		wailsruntime.WindowHide(ctx)
		return true
	}
	a.forcedQuit = true
	return false
}

func (a *App) shutdown(ctx context.Context) {
	a.logger.Info("app: shutdown")
	// Server MCP adalah proses milik aplikasi: harus ditutup saat
	// shutdown, kalau tidak ia ikut mati bersama parent — atau lebih
	// buruk, selamat sebagai proses yatim yang masih memegang stdio.
	if a.mcp != nil {
		a.mcp.Close()
	}
	// Chromium milik app (profil persisten) ikut ditutup — cookie login
	// TIDAK hilang (di disk), hanya proses & sesi memory-only.
	if a.browser != nil {
		a.browser.Shutdown()
	}
	if a.proxy != nil {
		a.proxy.StopAll()
	}
	if a.forcedQuit {
		a.tasks.StopInterrupted()
	} else {
		a.tasks.Stop()
	}
	// Sesi Private tidak boleh bertahan melewati shutdown.
	a.purgeStaleEphemeralSessions(context.Background())
	if err := a.db.Close(); err != nil {
		a.logger.Error("app: close db", "err", err)
	}
}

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
		if err := a.db.SetSetting(a.ctx, k, v); err != nil {
			return nil, err
		}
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

// ============ tools (manifest untuk UI) ============

// ToolList mengembalikan manifest publik seluruh tool (form UI).
func (a *App) ToolList() []ToolInfo {
	out := make([]ToolInfo, 0, 8)
	for _, t := range registry.All() {
		out = append(out, ToolInfo{
			Name: t.Name, Version: t.Version, Category: t.Category,
			Kind: string(t.Kind), Description: t.Description,
			Params: t.Params, MaxTargets: t.MaxTargets,
			MitreID: t.MitreID, MitreName: t.MitreName,
			Tactic: string(registry.TacticFor(t.MitreID)), TacticRank: registry.TacticRankOf(t.MitreID),
			Offensive: t.Offensive, Binaries: t.Binaries, RequiresPrivilege: t.RequiresPrivilege,
			RiskLevel: string(t.RiskLevel), InputKind: string(t.InputKind),
			ChainStates: append([]string(nil), t.ChainStates...), ScopeOmit: t.ScopeOmit,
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
	MitreID     string           `json:"mitreId,omitempty"`
	MitreName   string           `json:"mitreName,omitempty"`
	// Tactic dan TacticRank berasal dari registry, bukan dari manifest tool:
	// taktik diturunkan dari MitreID sehingga tidak ada 65 salinan yang
	// bisa salah ketik. TacticRank adalah urutan kolom ATT&CK (-1 bila
	// tekniknya tidak dikenal), supaya UI tidak menyimpan daftar urutan
	// sendiri lalu menyimpang dari backend.
	Tactic     string `json:"tactic,omitempty"`
	TacticRank int    `json:"tacticRank"`
	// Offensive menandai kelas offensive (ADR 0001): UI menampilkan
	// butuh-scope sebelum submit — panggilannya ditolak gateway sampai
	// proyek memuat program scope.
	Offensive bool `json:"offensive"`
	// Binaries adalah persyaratan binary eksternal dari registry; entri
	// boleh berisi alternatif "a|b" (cukup satu terpasang).
	Binaries []string `json:"binaries,omitempty"`
	// RequiresPrivilege menandai tool yang butuh hak akses lebih tinggi
	// pada platform target (metadata manifest, bukan gate eksekusi).
	RequiresPrivilege bool `json:"requiresPrivilege"`
	// RiskLevel is the registry manifest risk classification (info|low|medium|high).
	RiskLevel string `json:"riskLevel,omitempty"`
	// InputKind is the registry primary input class (network|file|none).
	InputKind string `json:"inputKind,omitempty"`
	// ChainStates lists result states that may be referenced by task:<id> chaining.
	ChainStates []string `json:"chainStates,omitempty"`
	// ScopeOmit is registry metadata: out-of-scope targets are omitted per-target.
	ScopeOmit bool `json:"scopeOmit,omitempty"`
}

// DevRunTool adalah "direct mode" dev (PLAN/08 Phase 1): menjalankan tool
// tanpa chat, memakai jalur gateway→taskmgr yang sama dengan produksi.
// UI hanya menampilkan ini pada build dev (import.meta.env.DEV).
func (a *App) DevRunTool(toolName string, args map[string]any) gateway.Result {
	a.logger.Info("dev: run tool", "tool", toolName)
	return a.gateway.Execute(a.ctx, toolName, args, "", nil)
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
		if t, ok := a.tasks.Get(row.ID); ok {
			out = append(out, t.SnapshotDTO())
		} else {
			out = append(out, a.taskDTO(row))
		}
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
	projectID := ""
	if row.RunID != "" {
		if run, rerr := a.db.GetRun(a.ctx, row.RunID); rerr == nil {
			projectID = run.ProjectID
		}
	}
	if projectID == "" && row.ConversationID != nil && *row.ConversationID != "" {
		if conv, cerr := a.db.GetConversation(a.ctx, *row.ConversationID); cerr == nil {
			projectID = conv.WorkspaceID
		}
	}
	dto := taskmgr.DTO{
		ID: row.ID, Tool: row.Tool, ToolVersion: row.ToolVersion,
		Status: row.Status, RunID: row.RunID, ProjectID: projectID,
		Params: params, Workdir: row.Workdir,
		CreatedAt: row.CreatedAt, Counters: counters,
		Detection: row.Detection, DetectionNote: row.DetectionNote,
		DetectionRule: row.DetectionRule,
		GateLevel:     row.GateLevel,
		GateReason:    row.GateReason,
		GateSubject:   row.GateSubject,
		GateDecision:  row.GateDecision,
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

// TaskResultsPage mengembalikan satu halaman hasil + total dengan
// filter state/search dan sort kolom (PLAN/05 §4.2).
func (a *App) TaskResultsPage(taskID, state, search, sortBy, sortDir string, offset, limit int) (ResultPage, error) {
	rows, total, err := a.db.QueryResultsFiltered(a.ctx, taskID, store.ResultQuery{
		State: state, Search: search, SortBy: sortBy, SortDir: sortDir,
		Offset: offset, Limit: limit,
	})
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

// EngagementSummary mengembalikan agregat hasil seluruh task milik satu
// percakapan: target, port terbuka, dan temuan per severity. Read-only.
func (a *App) EngagementSummary(conversationID string) (store.EngagementSummary, error) {
	return a.db.EngagementSummary(a.ctx, conversationID)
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

// AgentModeGet mengembalikan mode otonomi aktif untuk satu conversation
// (PLAN/13): override per-conversation → default global → standard.
func (a *App) AgentModeGet(convID string) (string, error) {
	return string(gateway.ModeFor(a.ctx, a.db, convID)), nil
}

// AgentModeSet mengganti mode otonomi conversation (plan | cautious |
// standard | full). Setiap perubahan masuk audit dengan mode sebelum/
// sesudah — "kapan full access dinyalakan" harus bisa direkonstruksi.
func (a *App) AgentModeSet(convID, mode string) (string, error) {
	parsed, err := gateway.ParseMode(mode)
	if err != nil {
		return "", err
	}
	prev := string(gateway.ModeFor(a.ctx, a.db, convID))
	if _, err := a.SettingsSave(map[string]string{
		"agent.mode." + convID: marshalSetting(string(parsed)),
	}); err != nil {
		return "", err
	}
	if err := a.audit.Record(audit.EventModeChange, "", "", audit.Detail{
		"conv": convID, "from": prev, "to": string(parsed),
	}, audit.OutcomeOk); err != nil {
		a.logger.Error("app: audit mode change", "err", err)
	}
	return string(parsed), nil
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

// TaskPause menjeda task yang sedang berjalan (PLAN/04 §7). Operasi UI
// langsung latensi rendah — pola sama dengan TaskCancel, bukan tool LLM.
func (a *App) TaskPause(taskID string) error {
	return a.tasks.Pause(taskID)
}

// TaskResume melanjutkan task yang paused persis dari titik jeda.
func (a *App) TaskResume(taskID string) error {
	return a.tasks.Resume(taskID)
}

// ============ multi-agent (M-3) ============

// AgentList mengembalikan seluruh baris agen satu percakapan (pohon
// orchestrator → worker) untuk AgentTree UI. Urutan: waktu dibuat.
func (a *App) AgentList(convID string) ([]store.Agent, error) {
	return a.db.ListAgentsByConversation(a.ctx, convID)
}

// AgentCancel membatalkan satu worker beserta seluruh sub-pohonnya.
func (a *App) AgentCancel(agentID string) error {
	return a.agent.CancelAgent(a.ctx, agentID)
}

// ChatStop membatalkan giliran aktif percakapan ini beserta SELURUH worker
// yang masih hidup — tombol Stop di composer. Gagal karena memang tidak
// ada giliran berjalan bukan error aplikasi.
func (a *App) ChatStop(convID string) error {
	return a.agent.StopTurn(a.ctx, convID)
}

// AskUserRespond menjawab pertanyaan `ask_user` yang sedang menggantung.
// Jawaban menjadi tool result giliran yang menunggu, jadi giliran lanjut
// dengan keputusan user — bukan tebakan model. Hanya jawaban pertama yang
// berlaku; kartu yang sudah basi (giliran berhenti/timeout) ditolak.
func (a *App) AskUserRespond(id string, answers []string, declined bool) error {
	return a.agent.AskRespond(id, answers, declined)
}

// TaskApprove melepas satu task ber-gate ke antrean eksekusi. Ini
// satu-satunya jalan masuk perintah berisiko tinggi, jadi audit-nya
// tidak boleh dilewati: nama approver dan level risiko ikut terekam
// (PLAN/11 §2.4).
func (a *App) TaskApprove(taskID string) error {
	t, ok := a.tasks.Get(taskID)
	if !ok {
		return fmt.Errorf("task %s tidak ditemukan", taskID)
	}
	level, reason, subject, _ := t.GateSnapshot()
	if err := a.tasks.Approve(taskID); err != nil {
		return err
	}
	if err := a.audit.Record(audit.EventShellApproved, t.Tool, taskID, audit.Detail{
		"approver": ApproverLocalUser, "riskLevel": level, "reason": reason, "subject": subject,
	}, audit.OutcomeOk); err != nil {
		a.logger.Error("app: audit shell approval", "err", err)
	}
	return nil
}

// TaskDeny menolak task ber-gate. Tidak ada yang dieksekusi; alasannya
// dicatat supaya agent bisa menjelaskan ke user kenapa langkahnya batal.
func (a *App) TaskDeny(taskID, reason string) error {
	t, ok := a.tasks.Get(taskID)
	if !ok {
		return fmt.Errorf("task %s tidak ditemukan", taskID)
	}
	level, why, subject, _ := t.GateSnapshot()
	if reason == "" {
		reason = "denied_by_user"
	}
	if err := a.tasks.Deny(taskID, reason); err != nil {
		return err
	}
	if err := a.audit.Record(audit.EventShellDenied, t.Tool, taskID, audit.Detail{
		"approver": ApproverLocalUser, "riskLevel": level, "reason": why,
		"subject": subject, "denyReason": reason,
	}, audit.OutcomeRejected); err != nil {
		a.logger.Error("app: audit shell denial", "err", err)
	}
	return nil
}

// ApproverLocalUser adalah identitas approver yang tercatat di audit.
// Aplikasi ini desktop-scope dan tidak punya login, jadi persetujuan
// selalu datang dari orang yang memegang mesin — bukan dari model.
const ApproverLocalUser = "local-user"

// TaskSetDetection menyimpan penilaian deteksi blue team untuk satu task
// (purple workflow): detected | not_detected | unknown + catatan + rule ID.
// Hanya user yang menilai — model tidak bisa menyentuh ini.
func (a *App) TaskSetDetection(taskID, detection, note, rule string) error {
	switch detection {
	case "detected", "not_detected", "unknown", "":
		// ok
	default:
		return fmt.Errorf("nilai detection tidak valid: %q", detection)
	}
	if err := a.db.SetTaskDetection(a.ctx, taskID, detection, note, rule); err != nil {
		return err
	}
	if err := a.audit.Record(audit.EventDetectionChange, "", taskID, audit.Detail{
		"detection": detection, "rule": rule,
	}, audit.OutcomeOk); err != nil {
		a.logger.Error("app: audit detection change", "err", err)
	}
	return nil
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
// path di dalam workspace utama yang boleh — file manager menerima
// argumen apa pun, jadi gerbangnya di sini. Untuk folder ROOT proyek
// (di luar workspace utama) pakai WorkspaceOpenRoot, yang memvalidasi
// lewat registri proyek, bukan lewat path bebas.
func (a *App) WorkspaceOpen(path string) error {
	rootReal, real, err := resolveCanonicalInsideRoot(a.workspace, path)
	if err != nil {
		return err
	}
	if samePath(real, rootReal) {
		return openInFileManager(real)
	}
	if real == "" {
		return fmt.Errorf("path tidak ada")
	}
	if _, err := os.Stat(real); err != nil {
		return fmt.Errorf("path tidak ada: %s", real)
	}
	return openInFileManager(real)
}

// WorkspaceOpenRoot membuka folder root proyek di file manager. ID-nya
// divalidasi terhadap registri — path tidak pernah diterima bebas dari
// frontend.
func (a *App) WorkspaceOpenRoot(id string) error {
	list, err := a.loadWorkspaces()
	if err != nil {
		return err
	}
	for _, w := range list {
		if w.ID == id {
			if _, err := os.Stat(w.Path); err != nil {
				return fmt.Errorf("folder proyek tidak ada: %s", w.Path)
			}
			return openInFileManager(w.Path)
		}
	}
	return fmt.Errorf("proyek %q tidak ditemukan", id)
}

// openInFileManager membuka folder di file manager OS.
func openInFileManager(abs string) error {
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

// ============ conversations & chat ============

// ConversationCreate membuat percakapan baru.
// ConversationCreate membuat percakapan baru. workspaceID mengikatnya
// ke proyek (Results/Attachments per proyek); kosong = percakapan umum.
func (a *App) ConversationCreate(workspaceID string) (store.Conversation, error) {
	if workspaceID != "" {
		list, err := a.loadWorkspaces()
		if err != nil {
			return store.Conversation{}, err
		}
		known := false
		for _, w := range list {
			if w.ID == workspaceID {
				known = true
				break
			}
		}
		if !known {
			return store.Conversation{}, fmt.Errorf("proyek %q tidak ditemukan", workspaceID)
		}
	}
	return a.db.CreateConversation(a.ctx, "", workspaceID)
}

// ConversationSearch mengembalikan id percakapan yang pesannya cocok
// dengan query (pencarian judul dilakukan di frontend; ini melengkapi isi).
func (a *App) ConversationSearch(query string) ([]string, error) {
	return a.db.SearchConversationIDsByContent(a.ctx, query, 200)
}

// ConversationList mengembalikan percakapan terbaru.
func (a *App) ConversationList() ([]store.Conversation, error) {
	return a.db.ListConversations(a.ctx, 100)
}

// ConversationGet mengembalikan pesan percakapan.
func (a *App) ConversationGet(id string) (ConversationDetail, error) {
	conv, err := a.db.GetConversation(a.ctx, id)
	if err != nil {
		return ConversationDetail{}, err
	}
	msgs, err := a.db.ListMessages(a.ctx, id)
	if err != nil {
		return ConversationDetail{}, err
	}
	return ConversationDetail{Conversation: conv, Messages: msgs}, nil
}

// ConversationDetail payload ConversationGet.
type ConversationDetail struct {
	store.Conversation
	Messages []store.Message `json:"messages"`
}

// ConversationDelete menghapus percakapan (artifact file tetap).
// Untuk percakapan Private/Ephemeral, seluruh state + artifact ikut
// dibersihkan.
func (a *App) ConversationDelete(id string) error {
	// Giliran antrean untuk percakapan ini dibuang lebih dulu: kalau
	// tidak, giliran tertunda bisa menyala untuk percakapan yang sudah
	// dihapus.
	if a.agent != nil {
		a.agent.QueueDropConversation(a.ctx, id)
	}
	if conv, err := a.db.GetConversation(a.ctx, id); err == nil && conv.Ephemeral {
		return a.purgeEphemeralConversation(a.ctx, id)
	}
	return a.db.DeleteConversation(a.ctx, id)
}

// ChatSend menjalankan satu giliran agent di goroutine terpisah; UI
// mengikuti lewat event chat:delta / chat:tool / chat:done. Return
// error hanya untuk kegagalan awal (mis. giliran lain berjalan).
func (a *App) ChatSend(convID, text string, attachmentIDs []string) error {
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("pesan kosong")
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		if err := a.agent.Send(ctx, convID, text, attachmentIDs); err != nil {
			a.logger.Warn("app: chat send failed", "err", err)
			if a.ctx != nil && a.ctx.Value("events") != nil {
				wailsruntime.EventsEmit(a.ctx, "chat:done", map[string]any{
					"convId": convID, "reason": "error", "error": err.Error(),
				})
			}
		}
	}()
	return nil
}

// ChatRetry re-executes a failed/stopped user turn as a retry Run linked
// to the conversation's latest Run.
func (a *App) ChatRetry(convID, text string, attachmentIDs []string) error {
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("pesan kosong")
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		if err := a.agent.Retry(ctx, convID, text, attachmentIDs); err != nil {
			a.logger.Warn("app: chat retry failed", "err", err)
			if a.ctx != nil && a.ctx.Value("events") != nil {
				wailsruntime.EventsEmit(a.ctx, "chat:done", map[string]any{
					"convId": convID, "reason": "error", "error": err.Error(),
				})
			}
		}
	}()
	return nil
}

// ChatContinue melanjutkan giliran yang berhenti karena iteration cap
// (tombol "Continue" di UI) tanpa menambah pesan user baru. UI mengikuti
// lewat event chat:delta / chat:tool / chat:done, sama seperti ChatSend.
func (a *App) ChatContinue(convID string) error {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		if err := a.agent.Continue(ctx, convID); err != nil {
			a.logger.Warn("app: chat continue failed", "err", err)
			if a.ctx != nil && a.ctx.Value("events") != nil {
				wailsruntime.EventsEmit(a.ctx, "chat:done", map[string]any{
					"convId": convID, "reason": "error", "error": err.Error(),
				})
			}
		}
	}()
	return nil
}

// ChatQueueList mengembalikan giliran yang menunggu di antrean runtime.
// UI memakainya untuk menyusun ulang tampilan setelah reload: event
// chat:queue yang sudah terjadi tidak akan diulang.
func (a *App) ChatQueueList() []agent.QueueInfo {
	return a.agent.Queue()
}

// ChatQueueRemove membatalkan satu giliran antrean, termasuk pesan user
// yang sudah tercatat di riwayat.
func (a *App) ChatQueueRemove(id string) bool {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.agent.QueueRemove(ctx, id)
}

// ============ attachments ============

// AttachmentInfo payload AttachmentPick.
type AttachmentInfo struct {
	ID        string `json:"id"`
	Filename  string `json:"filename"`
	Path      string `json:"path"`
	SizeBytes int64  `json:"sizeBytes"`
	LineCount int64  `json:"lineCount"`
	Kind      string `json:"kind,omitempty"` // targets | sample (M-A)
}

// maxImageAttachmentBytes membatasi ukuran lampiran gambar: gambar
// di-encode base64 DAN dikirim utuh ke provider setiap giliran —
// file 10 MB sudah berarti request ~13 MB sebelum ada teks apa pun.
const maxImageAttachmentBytes = 10 << 20

// imageMIMEByExt: ekstensi yang diterima untuk lampiran gambar (vision).
// Pemeriksaan identik dengan agent.imageDataURL — file yang lolos dialog
// pasti bisa di-encode jadi data URI.
var imageMIMEByExt = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".gif": true,
}

// AttachmentPick membuka file dialog, menyalin file ke workspace
// (immutable, reproducible — D3), dan merekamnya. kind: "auto" (deteksi
// dari isi file — tombol attach global) atau targets|sample|image secara
// eksplisit. convID mengarahkan penyimpanan ke folder proyek percakapan
// tersebut (multi-workspace); kosong = workspace utama.
func (a *App) AttachmentPick(kind, convID string) (*AttachmentInfo, error) {
	auto := kind == "auto"
	if kind != "targets" && kind != "sample" && kind != "image" && !auto {
		kind = "targets"
	}
	var filters []wailsruntime.FileFilter
	title := "Attach target file"
	switch kind {
	case "auto":
		// Tombol attach global: user melampirkan apa pun, jenisnya
		// dideteksi dari file setelah dipilih.
		title = "Attach file"
		filters = []wailsruntime.FileFilter{
			{DisplayName: "All files", Pattern: "*"},
		}
	case "targets":
		filters = []wailsruntime.FileFilter{
			{DisplayName: "Target list (*.txt, *.csv, *.lst)", Pattern: "*.txt;*.csv;*.lst;*"},
		}
	case "image":
		// Vision (PLAN/13 §5 #4): screenshot/foto yang dikirim ke model
		// sebagai image part — bukan sekadar file untuk tool.
		title = "Attach image (vision)"
		filters = []wailsruntime.FileFilter{
			{DisplayName: "Images (*.png, *.jpg, *.webp, *.gif)", Pattern: "*.png;*.jpg;*.jpeg;*.webp;*.gif"},
		}
	default:
		// Sampel (M-A): biner/dokumen apa pun — EXE, ELF, log, dump.
		title = "Attach sample file"
		filters = []wailsruntime.FileFilter{
			{DisplayName: "All files", Pattern: "*"},
		}
	}
	path, err := wailsruntime.OpenFileDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title:   title,
		Filters: filters,
	})
	if err != nil {
		return nil, err
	}
	if path == "" {
		return nil, nil // user cancel
	}
	if auto {
		kind, err = classifyAttachment(path)
		if err != nil {
			return nil, err
		}
	}
	return a.registerAttachment(path, kind)
}

// AttachmentPickFolder membuka dialog folder dan mendaftarkannya sebagai
// attachment kind "folder" — root kerja agentic (CTF challenge, proyek
// kode): file di bawahnya dibaca/diedit tool harness lewat referensi
// "folder/rel-path", tanpa menyalin apa pun.
func (a *App) AttachmentPickFolder(convID string) (*AttachmentInfo, error) {
	path, err := wailsruntime.OpenDirectoryDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title: "Attach working folder",
	})
	if err != nil {
		return nil, err
	}
	if path == "" {
		return nil, nil // user cancel
	}
	_ = convID // folder didaftarkan apa adanya; convID disimpan untuk simetri binding
	return a.registerAttachment(path, "folder")
}

// classifyAttachment menentukan kind lampiran dari file yang user pilih —
// inti tombol attach global: folder → folder, gambar → vision, teks →
// daftar target, sisanya → sampel biner. Keputusan ini hanya memilih CARA
// lampiran disajikan ke model (image part / konteks teks / referensi tool
// file); semua kind tetap bisa dirujuk file tool lewat nama filenya.
func classifyAttachment(path string) (string, error) {
	if st, err := os.Stat(path); err == nil && st.IsDir() {
		return "folder", nil
	}
	if imageMIMEByExt[strings.ToLower(filepath.Ext(path))] {
		return "image", nil
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	head := make([]byte, 64*1024)
	n, err := io.ReadFull(f, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return "", err
	}
	if looksLikeText(head[:n]) {
		return "targets", nil
	}
	return "sample", nil
}

// looksLikeText: valid UTF-8 tanpa NUL byte — cukup untuk membedakan
// daftar target / dump teks dari biner (UTF-16, EXE, arsip semua punya
// NUL atau tidak valid UTF-8).
func looksLikeText(b []byte) bool {
	if !utf8.Valid(b) {
		return false
	}
	for _, c := range b {
		if c == 0 {
			return false
		}
	}
	return true
}

// importAttachment MENDAFTARKAN file/folder sebagai attachment TANPA
// menyalin (alur kerja agentic — file tetap di path aslinya dan dibaca
// langsung dari sana): hitung metadata + SHA-256 snapshot saat attach
// (drift antara snapshot dan isi live terdeteksi lewat sample_meta),
// lalu rekam ke DB. Folder (kind "folder") tidak di-hash.
//
// Batas keamanan model TIDAK berubah dari hilangnya salinan: model hanya
// bisa menyebut attachment lewat nama/att:<id> (himpunan tertutup yang
// di-resolve gateway) — path asli tidak pernah masuk konteks model.
func (a *App) registerAttachment(src, kind string) (*AttachmentInfo, error) {
	abs, err := filepath.Abs(src)
	if err != nil {
		return nil, err
	}
	src = abs
	st, err := os.Stat(src)
	if err != nil {
		return nil, err
	}

	var size int64
	var lines int64
	shaHex := ""
	switch {
	case st.IsDir():
		if kind != "folder" {
			return nil, fmt.Errorf("%s adalah folder — lampirkan sebagai folder", filepath.Base(src))
		}
		size = 0
	case kind == "folder":
		return nil, fmt.Errorf("%s adalah file — lampirkan sebagai file", filepath.Base(src))
	default:
		f, err := os.Open(src)
		if err != nil {
			return nil, err
		}
		h := sha256.New()
		size, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return nil, err
		}
		shaHex = hex.EncodeToString(h.Sum(nil))

		if kind == "targets" {
			f, err := os.Open(src)
			if err != nil {
				return nil, err
			}
			sc := bufio.NewScanner(f)
			sc.Buffer(make([]byte, 64*1024), 1024*1024)
			for sc.Scan() {
				line := bytes.TrimSpace(sc.Bytes())
				if len(line) > 0 && line[0] != '#' {
					lines++
				}
			}
			if err := sc.Err(); err != nil {
				f.Close()
				return nil, err
			}
			f.Close()
		}
		if kind == "image" {
			if size > maxImageAttachmentBytes {
				return nil, fmt.Errorf("gambar terlalu besar (%d MB, maksimal %d MB) — request vision akan melampaui batas provider",
					size>>20, maxImageAttachmentBytes>>20)
			}
			if !imageMIMEByExt[strings.ToLower(filepath.Ext(src))] {
				return nil, fmt.Errorf("format gambar tidak didukung (png/jpeg/webp/gif)")
			}
		}
	}

	id := "a_" + ulid.Make().String()
	att := store.Attachment{
		ID: id, Filename: filepath.Base(src), Path: src,
		SHA256: shaHex, SizeBytes: size,
		LineCount: lines, Kind: kind, CreatedAt: time.Now().Unix(),
	}
	if err := a.db.InsertAttachment(a.ctx, att); err != nil {
		return nil, err
	}
	return &AttachmentInfo{ID: att.ID, Filename: att.Filename, Path: att.Path, SizeBytes: att.SizeBytes, LineCount: att.LineCount, Kind: att.Kind}, nil
}

// ============ audit export ============

// AuditExport menulis salinan audit JSONL ke path pilihan user
// (Settings → Privacy; audit tidak pernah dikirim keluar — PLAN/07 §5).
func (a *App) AuditExport() (string, error) {
	path, err := wailsruntime.SaveFileDialog(a.ctx, wailsruntime.SaveDialogOptions{
		Title:           "Export audit log",
		DefaultFilename: "agent1337-audit.jsonl",
	})
	if err != nil || path == "" {
		return "", err
	}
	srcDir := filepath.Join(a.workspace, "audit")
	out, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer out.Close()
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(srcDir, e.Name()))
		if err != nil {
			return "", err
		}
		if _, err := out.Write(b); err != nil {
			return "", err
		}
	}
	return path, nil
}

// ============ report export ============

// TaskExportReport merender laporan HTML satu task (dengan screenshot
// ter-embed) ke path pilihan user, lalu mengembalikan path-nya.
func (a *App) TaskExportReport(taskID string) (string, error) {
	t, err := a.db.GetTask(a.ctx, taskID)
	if err != nil {
		return "", err
	}
	dst := filepath.Join(os.TempDir(), "agent1337-"+t.Tool+"-"+taskID+".html")
	if a.ctx != nil && a.ctx.Value("events") != nil {
		// Mode GUI: minta path dari user.
		asked, err := wailsruntime.SaveFileDialog(a.ctx, wailsruntime.SaveDialogOptions{
			Title:           "Export task report",
			DefaultFilename: filepath.Base(dst),
			Filters:         []wailsruntime.FileFilter{{DisplayName: "HTML report", Pattern: "*.html"}},
		})
		if err != nil {
			return "", err
		}
		if asked == "" {
			return "", nil // user cancel
		}
		dst = asked
	}
	counters, err := a.db.GetCounters(a.ctx, taskID)
	if err != nil {
		return "", err
	}
	// Baris dipotong ke batas yang sama dengan laporan percakapan dan
	// proyek; jumlah sebenarnya tetap dibawa ke laporan lewat RowsTotal.
	rows, rowsTotal, err := a.db.QueryResultsFiltered(a.ctx, taskID, store.ResultQuery{
		Limit: report.MaxRowsPerTask,
	})
	if err != nil {
		return "", err
	}
	arts, err := a.db.ListArtifacts(a.ctx, taskID)
	if err != nil {
		return "", err
	}
	severity, err := a.db.ResultSeverityCounts(a.ctx, taskID)
	if err != nil {
		return "", err
	}
	tr := report.TaskReport{Task: t, Counters: counters, Rows: rows, Arts: arts,
		RowsTotal: rowsTotal, Severity: severity}
	if err := report.RenderTaskReport(dst, tr); err != nil {
		return "", err
	}
	a.recordReportExport("task", "", taskID, t.Tool, 1)
	a.logger.Info("app: report exported", "task", taskID, "path", dst)
	return dst, nil
}

// ConversationExportReport merender laporan HTML seluruh task dalam
// satu percakapan (deliverable per-engagement) ke path pilihan user.
func (a *App) ConversationExportReport(convID string) (string, error) {
	conv, err := a.db.GetConversation(a.ctx, convID)
	if err != nil {
		return "", err
	}
	dst := filepath.Join(os.TempDir(), "agent1337-report-"+convID+".html")
	if a.ctx != nil && a.ctx.Value("events") != nil {
		asked, err := wailsruntime.SaveFileDialog(a.ctx, wailsruntime.SaveDialogOptions{
			Title:           "Export conversation report",
			DefaultFilename: filepath.Base(dst),
			Filters:         []wailsruntime.FileFilter{{DisplayName: "HTML report", Pattern: "*.html"}},
		})
		if err != nil {
			return "", err
		}
		if asked == "" {
			return "", nil // user cancel
		}
		dst = asked
	}

	summaries, err := report.RenderConversationFrom(dst, conv, &reportExporter{app: a})
	if err != nil {
		return "", err
	}
	a.recordReportExport("conversation", "", convID, "", len(summaries))
	a.logger.Info("app: conversation report exported", "conv", convID, "path", dst)
	return dst, nil
}

// reportExporter memasok data laporan satu task pada satu waktu.
//
// Versi lama mengumpulkan baris hasil SEMUA task lebih dulu, lalu baru
// merender. Dengan batas 200 percakapan × 200 task, proyek besar berarti
// ratusan juta baris di memori dan ratusan ribu query sebelum satu byte
// HTML ditulis. Provider ini membalik urutannya: ringkasan dulu (tanpa
// baris), lalu baris dimuat saat section task itu ditulis dan dilepas
// lagi — memori puncaknya satu task.
type reportExporter struct {
	app *App
}

// summaryRowsFor mengembalikan baris yang memang dibutuhkan ringkasan.
// Hanya task hardening: checklist pass/fail dirender di level percakapan
// dan proyek, jadi barisnya harus tersedia sebelum section task ditulis.
func (e *reportExporter) summaryRowsFor(category string, taskID string) ([]store.ResultRow, int, error) {
	if category != "hardening" {
		return nil, 0, nil
	}
	return e.app.db.QueryResultsFiltered(e.app.ctx, taskID, store.ResultQuery{Limit: report.MaxRowsPerTask})
}

// Summary mengembalikan task satu percakapan tanpa baris hasil (kecuali
// hardening), sudah dilengkapi counters, artifacts, mapping ATT&CK, dan
// jumlah baris per state.
func (e *reportExporter) Summary(convID string) ([]report.TaskReport, error) {
	tasks, err := e.app.db.ListTasksByConversation(e.app.ctx, convID, 200)
	if err != nil {
		return nil, err
	}
	return e.summariesForTasks(tasks)
}

// RunSummary is the conversationless Run counterpart to Summary, used for
// project report groups backed by project-linked Runs.
func (e *reportExporter) RunSummary(runID string) ([]report.TaskReport, error) {
	tasks, err := e.app.db.ListTasksByRun(e.app.ctx, runID, 200)
	if err != nil {
		return nil, err
	}
	return e.summariesForTasks(tasks)
}

func (e *reportExporter) summariesForTasks(tasks []store.Task) ([]report.TaskReport, error) {
	out := make([]report.TaskReport, 0, len(tasks))
	for _, t := range tasks {
		counters, _ := e.app.db.GetCounters(e.app.ctx, t.ID)
		arts, err := e.app.db.ListArtifacts(e.app.ctx, t.ID)
		if err != nil {
			return nil, err
		}
		tr := report.TaskReport{Task: t, Counters: counters, Arts: arts}
		if tool, ok := registry.Get(t.Tool); ok {
			tr.MitreID = tool.MitreID
			tr.MitreName = tool.MitreName
			tr.Category = tool.Category
		}
		// Jumlah per state dihitung di SQL: snapshot tetap benar walau
		// baris yang dirender nanti dipotong.
		states, err := e.app.db.ResultStateCounts(e.app.ctx, t.ID)
		if err != nil {
			return nil, err
		}
		if len(states) > 0 {
			tr.RowStates = states
			for _, n := range states {
				tr.RowsTotal += n
			}
		}
		// Temuan per severity juga dihitung di SQL, dengan alasan yang
		// sama: rollup di laporan harus utuh walau tabel task dipotong.
		severity, err := e.app.db.ResultSeverityCounts(e.app.ctx, t.ID)
		if err != nil {
			return nil, err
		}
		if len(severity) > 0 {
			tr.Severity = severity
		}
		rows, total, err := e.summaryRowsFor(tr.Category, t.ID)
		if err != nil {
			return nil, err
		}
		if len(rows) > 0 {
			tr.Rows = rows
			tr.RowsTotal = total
		}
		out = append(out, tr)
	}
	return out, nil
}

// Detail melengkapi satu task dengan baris hasilnya, dipotong ke
// MaxRowsPerTask. RowsTotal tetap jumlah sebenarnya supaya laporan bisa
// menyebut berapa yang tidak ikut.
func (e *reportExporter) Detail(tr report.TaskReport) (report.TaskReport, error) {
	if len(tr.Rows) > 0 {
		return tr, nil // sudah dimuat untuk checklist hardening
	}
	rows, total, err := e.app.db.QueryResultsFiltered(e.app.ctx, tr.Task.ID,
		store.ResultQuery{Limit: report.MaxRowsPerTask})
	if err != nil {
		return tr, err
	}
	tr.Rows = rows
	if total > 0 {
		tr.RowsTotal = total
	}
	return tr, nil
}

// ProjectExportReport merender laporan HTML seluruh proyek (PLAN/08
// post-MVP): agregat task dari SEMUA percakapan proyek, disimpan di
// <folder proyek>/Reports/ — deliverable tinggal bersama data proyek.
// Hasilnya langsung dibuka di aplikasi default (browser).
func (a *App) ProjectExportReport(projectID string) (string, error) {
	list, err := a.loadWorkspaces()
	if err != nil {
		return "", err
	}
	var entry *WorkspaceEntry
	for i, w := range list {
		if w.ID == projectID {
			entry = &list[i]
			break
		}
	}
	if entry == nil {
		return "", fmt.Errorf("proyek %q tidak ditemukan", projectID)
	}

	convs, err := a.db.ListConversationsByWorkspace(a.ctx, projectID, 200)
	if err != nil {
		return "", err
	}
	groups := make([]report.ConvGroup, 0, len(convs))
	for _, c := range convs {
		groups = append(groups, report.ConvGroup{Conv: c})
	}
	// Conversationless project Runs (Playbook runs without a chat) are part
	// of the project deliverable too. Group them as Runs rather than
	// fabricating conversations.
	runs, err := a.db.ListRuns(a.ctx, projectID, 500)
	if err != nil {
		return "", err
	}
	for _, run := range runs {
		if run.ConversationID != "" {
			continue
		}
		taskCount, _, _, _, _ := a.db.CountRunRelations(a.ctx, run.ID)
		if taskCount == 0 {
			continue
		}
		title := fmt.Sprintf("%s run %s", run.Trigger, run.ID)
		groups = append(groups, report.ConvGroup{
			Conv: store.Conversation{
				ID: "run:" + run.ID, Title: title, CreatedAt: run.CreatedAt,
				WorkspaceID: projectID,
			},
			RunID: run.ID,
		})
	}

	name := sanitizeReportName(entry.Name)
	dst := uniqueReportPath(filepath.Join(entry.Path, "Reports"),
		fmt.Sprintf("%s-%s", name, time.Now().Format("20060102-150405")), ".html")
	findings, err := a.db.ListFindingsByProject(a.ctx, projectID, 500)
	if err != nil {
		return "", err
	}
	traffic := make(map[string][]store.TrafficFlow, len(findings))
	for _, f := range findings {
		flows, err := a.db.FindingTrafficFlows(a.ctx, projectID, f.ID)
		if err != nil {
			a.logger.Warn("app: report finding traffic", "finding", f.ID, "err", err)
			continue
		}
		if len(flows) > 0 {
			traffic[f.ID] = flows
		}
	}
	filled, err := report.RenderProjectFromTraffic(dst, entry.Name, groups, &reportExporter{app: a}, findings, traffic)
	if err != nil {
		return "", err
	}
	taskCount := 0
	for _, g := range filled {
		taskCount += len(g.Tasks)
	}
	// Riwayat report (NEXT-MILESTONE §2): snapshot terstruktur dihitung
	// dari data yang barusan dirender, bukan hasil parse ulang HTML.
	// Snapshot memakai RowStates (GROUP BY) yang dibawa summary, jadi
	// tetap utuh walau tabel di laporan dipotong. Kegagalan mencatat
	// riwayat tidak boleh membatalkan deliverable yang sudah tertulis —
	// file tetap valid, hanya tidak muncul di list.
	snap := report.BuildSnapshot(filled)
	raw, snapErr := snap.JSON()
	reportID := ""
	if snapErr == nil {
		rec, err := a.db.InsertReport(a.ctx, store.ReportRecord{
			ProjectID:    entry.ID,
			Path:         dst,
			Kind:         "project",
			TaskCount:    taskCount,
			CoverageJSON: raw,
		})
		if err != nil {
			a.logger.Warn("app: record report history", "project", entry.Name, "err", err)
		} else {
			reportID = rec.ID
		}
	} else {
		a.logger.Warn("app: snapshot report", "project", entry.Name, "err", snapErr)
	}
	a.recordReportExport("project", entry.ID, reportID, "", taskCount)
	a.logger.Info("app: project report exported", "project", entry.Name, "path", dst)
	// Mode GUI: report langsung tampil di aplikasi default (browser).
	// Mode test/dev (ctx tanpa "events") tidak membuka apa pun.
	if a.ctx != nil && a.ctx.Value("events") != nil {
		_ = openInFileManager(dst)
	}
	return dst, nil
}

// recordReportExport menulis satu event audit untuk deliverable yang
// sudah berhasil ditulis. Detail sengaja tanpa path absolut: audit
// sentral cukup menunjuk jenis + proyek/percakapan/task + jumlah isi
// (task untuk HTML, indikator untuk STIX); path folder proyek bisa
// memuat nama klien dan file-nya sendiri sudah berada di folder proyek.
// Kegagalan audit tidak membatalkan export — file sudah tertulis dan
// tetap milik user.
func (a *App) recordReportExport(kind, projectID, refID, tool string, count int) {
	if a.audit == nil {
		return
	}
	detail := audit.Detail{
		"kind": kind, "count": count,
	}
	// Kolom task_id audit hanya diisi untuk export per-task; ID proyek/
	// percakapan hidup di detail supaya kolomnya tidak berisi ID asing.
	taskID := ""
	switch kind {
	case "project":
		detail["project"] = projectID
		detail["report"] = refID
	case "conversation":
		detail["conversation"] = refID
	case "task":
		detail["task"] = refID
		detail["tool"] = tool
		taskID = refID
	case "stix":
		detail["project"] = projectID
	}
	if err := a.audit.Record(audit.EventReportExport, tool, taskID, detail, audit.OutcomeOk); err != nil {
		a.logger.Warn("app: audit report export", "kind", kind, "err", err)
	}
}

// sanitizeReportName membuat nama proyek aman sebagai nama file.
func sanitizeReportName(name string) string {
	out := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		default:
			return '-'
		}
	}, name)
	if out == "" {
		return "project"
	}
	return out
}

// uniqueReportPath mengembalikan path yang belum ada. Dua export dalam
// detik yang sama (klik ganda) tidak boleh saling menimpa — riwayat
// report menyimpan path, dan dua baris yang menunjuk file yang sama
// membuat perbandingan menyesatkan.
func uniqueReportPath(dir, base, ext string) string {
	dst := filepath.Join(dir, base+ext)
	for i := 1; ; i++ {
		if _, err := os.Stat(dst); os.IsNotExist(err) {
			return dst
		}
		dst = filepath.Join(dir, fmt.Sprintf("%s-%d%s", base, i, ext))
	}
}

// ProjectExportStix men-serialisasi IOC sebuah proyek menjadi bundle
// STIX 2.1 (PLAN/14 / NEXT-MILESTONE §1), supaya temuan bisa di-push ke
// MISP/OpenCTI atau dikirim ke CERT. Export-only: import feed adalah
// keputusan terpisah yang lebih besar.
//
// Sumber IOC (bukan tebakan — hanya yang sudah diproduksi):
//   - artifact iocs.json dari tool ioc_extract (hash, IP, domain, URL, email)
//   - baris temuan blocklist_check (state "listed")
//   - baris kandidat subdomain_takeover (state "candidate"/"dangling")
//
// File ditulis ke <folder proyek>/Reports/<name>-<ts>.stix.json, sama
// dengan konvensi report proyek.
func (a *App) ProjectExportStix(projectID string) (string, error) {
	list, err := a.loadWorkspaces()
	if err != nil {
		return "", err
	}
	var entry *WorkspaceEntry
	for i, w := range list {
		if w.ID == projectID {
			entry = &list[i]
			break
		}
	}
	if entry == nil {
		return "", fmt.Errorf("proyek %q tidak ditemukan", projectID)
	}

	convs, err := a.db.ListConversationsByWorkspace(a.ctx, projectID, 200)
	if err != nil {
		return "", err
	}
	indicators, stats, err := a.collectStixIndicators(projectID, convs)
	if err != nil {
		return "", err
	}
	if len(indicators) == 0 {
		return "", fmt.Errorf("tidak ada IOC untuk di-export: jalankan ioc_extract (atau blocklist_check / subdomain_takeover) di proyek ini dulu")
	}

	bundle, err := stix.Bundle(indicators, time.Now())
	if err != nil {
		return "", err
	}
	name := sanitizeReportName(entry.Name)
	dst := filepath.Join(entry.Path, "Reports",
		fmt.Sprintf("%s-%s.stix.json", name, time.Now().Format("20060102-150405")))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(dst, bundle.JSON, 0o644); err != nil {
		return "", err
	}
	a.recordReportExport("stix", entry.ID, "", "", len(indicators))
	a.logger.Info("app: project stix exported", "project", entry.Name,
		"path", dst, "indicators", len(indicators))
	// Ringkasan terakhir supaya UI bisa menampilkan jumlah per kind.
	_ = stats
	return dst, nil
}

// collectStixIndicators mengumpulkan IOC dari task-task proyek, termasuk
// task conversationless yang tertaut lewat Run. Return: indicator list +
// hitungan per kind (untuk log/UI).
func (a *App) collectStixIndicators(projectID string, convs []store.Conversation) ([]stix.Indicator, map[string]int, error) {
	var out []stix.Indicator
	stats := map[string]int{}
	seen := map[string]bool{}

	add := func(kind, value, source string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		key := kind + "|" + strings.ToLower(value)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, stix.Indicator{Kind: kind, Value: value, Source: source})
		stats[kind]++
	}
	collectTask := func(t store.Task) error {
		source := t.Tool + "/" + t.ID
		// ioc_extract: baca artifact penuh (rows cuma sample).
		if t.Tool == "ioc_extract" {
			arts, err := a.db.ListArtifacts(a.ctx, t.ID)
			if err != nil {
				return err
			}
			for _, art := range arts {
				if art.Name != "iocs.json" {
					continue
				}
				if err := a.stixFromIOCArtifact(art.Path, source, add); err != nil {
					a.logger.Warn("app: stix read iocs.json", "task", t.ID, "err", err)
				}
			}
			return nil
		}
		// Task findings yang berbentuk IOC: hanya state yang memang
		// temuan (listed / candidate / dangling), bukan seluruh baris.
		if t.Tool != "blocklist_check" && t.Tool != "subdomain_takeover" {
			return nil
		}
		rows, _, err := a.db.QueryResultsFiltered(a.ctx, t.ID, store.ResultQuery{Limit: 100000})
		if err != nil {
			return err
		}
		for _, r := range rows {
			switch {
			case t.Tool == "blocklist_check" && r.State == "listed":
				add(ipKind(r.Target), r.Target, source)
			case t.Tool == "subdomain_takeover" && (r.State == "candidate" || r.State == "dangling"):
				add("domain-name", r.Target, source)
			}
		}
		return nil
	}

	for _, conv := range convs {
		tasks, err := a.db.ListTasksByConversation(a.ctx, conv.ID, 200)
		if err != nil {
			return nil, nil, err
		}
		for _, t := range tasks {
			if err := collectTask(t); err != nil {
				return nil, nil, err
			}
		}
	}
	runs, err := a.db.ListRuns(a.ctx, projectID, 500)
	if err != nil {
		return nil, nil, err
	}
	for _, run := range runs {
		if run.ConversationID != "" {
			continue
		}
		tasks, err := a.db.ListTasksByRun(a.ctx, run.ID, 500)
		if err != nil {
			return nil, nil, err
		}
		for _, t := range tasks {
			if err := collectTask(t); err != nil {
				return nil, nil, err
			}
		}
	}
	return out, stats, nil
}

// stixFromIOCArtifact mem-parse satu iocs.json hasil ioc_extract dan
// memanggil add() per IOC. Bentuk file adalah kontrak internal tool
// (lihat internal/tools/ioc_extract.go) — parse toleran: field hilang
// berarti tidak ada, bukan error.
func (a *App) stixFromIOCArtifact(path, source string, add func(kind, value, source string)) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	raw = raw[:min(len(raw), 32<<20)]
	var doc struct {
		IOCs struct {
			SHA256  []string `json:"sha256"`
			SHA1    []string `json:"sha1"`
			MD5     []string `json:"md5"`
			URLs    []string `json:"urls"`
			IPs     []string `json:"ips"`
			Domains []string `json:"domains"`
			Emails  []string `json:"emails"`
		} `json:"iocs"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return err
	}
	for _, h := range doc.IOCs.SHA256 {
		add("file:hash:sha256", h, source)
	}
	for _, h := range doc.IOCs.SHA1 {
		add("file:hash:sha1", h, source)
	}
	for _, h := range doc.IOCs.MD5 {
		add("file:hash:md5", h, source)
	}
	for _, u := range doc.IOCs.URLs {
		add("url", u, source)
	}
	for _, ip := range doc.IOCs.IPs {
		add(ipKind(ip), ip, source)
	}
	for _, d := range doc.IOCs.Domains {
		add("domain-name", d, source)
	}
	for _, e := range doc.IOCs.Emails {
		add("email-addr", e, source)
	}
	return nil
}

// ipKind memilih ipv4-addr/ipv6-addr dari bentuk string (STIX punya dua
// tipe objek; salah pilih = pattern tidak valid di MISP).
func ipKind(ip string) string {
	if strings.Contains(ip, ":") {
		return "ipv6-addr"
	}
	return "ipv4-addr"
}

// ============ preview ============

// HexRow satu baris hexdump viewer (M-A, PLAN/10 §3 item 4).
type HexRow struct {
	Offset int64  `json:"offset"`
	Hex    string `json:"hex"`
	ASCII  string `json:"ascii"`
}

// HexDump metadata + jendela hex file artifact.
type HexDump struct {
	Path     string   `json:"path"`
	Filename string   `json:"filename"`
	Size     int64    `json:"size"`
	SHA256   string   `json:"sha256"`
	Offset   int64    `json:"offset"`
	Eof      bool     `json:"eof"`
	Rows     []HexRow `json:"rows"`
}

// hexChunkMax membatasi berapa byte yang dikirim ke UI per permintaan.
const hexChunkMax = 4096

// ArtifactHex membaca jendela file artifact sebagai hexdump — viewer
// ringan untuk artifact biner (M-A). Path wajib di dalam workspace.
// Konten TIDAK dieksekusi/di-parse: read-only metadata + bytes.
func (a *App) ArtifactHex(path string, offset, length int) (*HexDump, error) {
	if offset < 0 {
		offset = 0
	}
	if length <= 0 || length > hexChunkMax {
		length = hexChunkMax
	}
	f, abs, st, err := openCanonicalWorkspaceFile(a.workspace, path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// SHA-256 streaming atas file utuh: viewer yang menampilkan hash yang
	// salah lebih buruk daripada yang tidak menampilkan sama sekali.
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}

	if offset > int(st.Size()) {
		offset = int(st.Size())
	}
	if _, err := f.Seek(int64(offset), io.SeekStart); err != nil {
		return nil, err
	}
	buf := make([]byte, length)
	n, err := io.ReadFull(f, buf)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return nil, err
	}
	buf = buf[:n]

	dump := &HexDump{
		Path:     abs,
		Filename: filepath.Base(abs),
		Size:     st.Size(),
		SHA256:   hex.EncodeToString(h.Sum(nil)),
		Offset:   int64(offset),
		Eof:      offset+n >= int(st.Size()),
		Rows:     []HexRow{},
	}
	for i := 0; i < len(buf); i += 16 {
		end := i + 16
		if end > len(buf) {
			end = len(buf)
		}
		row := buf[i:end]
		hexPart := make([]string, 0, 16)
		var ascii strings.Builder
		for _, b := range row {
			hexPart = append(hexPart, fmt.Sprintf("%02x", b))
			if b >= 0x20 && b < 0x7f {
				ascii.WriteByte(b)
			} else {
				ascii.WriteByte('.')
			}
		}
		dump.Rows = append(dump.Rows, HexRow{
			Offset: int64(offset + i),
			Hex:    strings.Join(hexPart, " "),
			ASCII:  ascii.String(),
		})
	}
	return dump, nil
}

// ArtifactPreview membaca file PNG artifact (path wajib di workspace)
// dan mengembalikannya sebagai data URL untuk <img> di UI.
func (a *App) ArtifactPreview(path string) (string, error) {
	if !strings.HasSuffix(strings.ToLower(filepath.Clean(path)), ".png") {
		return "", fmt.Errorf("bukan file PNG")
	}
	f, _, st, err := openCanonicalWorkspaceFile(a.workspace, path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if st.Size() > 5<<20 {
		return "", fmt.Errorf("file terlalu besar untuk preview (maks 5 MB)")
	}
	data, err := io.ReadAll(io.LimitReader(f, (5<<20)+1))
	if err != nil {
		return "", err
	}
	if len(data) > 5<<20 {
		return "", fmt.Errorf("file terlalu besar untuk preview (maks 5 MB)")
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data), nil
}

// AttachmentPreview mengembalikan maks 200 baris pertama file attachment
// (PLAN/05 §4.3 flyout preview) sebagai array string.
func (a *App) AttachmentPreview(attachmentID string) ([]string, error) {
	att, err := a.db.GetAttachment(a.ctx, attachmentID)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(att.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := make([]string, 0, 200)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() && len(out) < 200 {
		line := sc.Text()
		if len(line) > 200 {
			line = line[:200]
		}
		out = append(out, line)
	}
	return out, sc.Err()
}
