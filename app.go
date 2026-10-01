// Package main — bridge layer Wails: satu-satunya permukaan yang dipanggil
// frontend. Lihat PLAN/01-ARCHITECTURE.md §4.1.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"agent1337/internal/agent"
	"agent1337/internal/audit"
	"agent1337/internal/gateway"
	"agent1337/internal/llm"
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
	agent     *agent.Runtime
	recovered []string

	keyMu        sync.Mutex
	sessionKey   string // in-memory saja; tidak pernah di-persist
	keyIsSession bool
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
	Agent     *agent.Runtime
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
		agent:     d.Agent,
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
	sink := wailsSink{ctx: ctx}
	a.tasks.SetSink(sink)
	a.agent.SetEmitter(sink)
	appRuntimeEmit = sink.Emit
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
	out := make([]ToolInfo, 0, 8)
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

// ============ provider (LLM) ============

const (
	settingProviderBaseURL = "provider.base_url"
	settingProviderModel   = "provider.model"
	SettingKeychainBackend = "keychain.backend" // non-rahasia: nama backend
	keychainProviderKey    = "provider.api_key"
)

// ProviderInfo status provider aktif (key tidak pernah keluar utuh).
type ProviderInfo struct {
	BaseURL        string `json:"baseUrl"`
	Model          string `json:"model"`
	HasKey         bool   `json:"hasKey"`
	KeyMask        string `json:"keyMask,omitempty"`
	Keychain       bool   `json:"keychainAvailable"`
	KeySessionOnly bool   `json:"keySessionOnly,omitempty"` // key hanya di memori sesi ini
}

// providerKey mengambil API key: keychain OS → key sesi (memori) → env.
// Hanya sumber pertama yang punya nilai yang dipakai.
func (a *App) providerKey() (string, error) {
	if a.keychain != nil && a.keychain.Available() {
		v, err := a.keychain.Get(keychainProviderKey)
		if err == nil && v != "" {
			return v, nil
		}
		// ErrNotFound / keychain ternyata gagal → sumber berikutnya.
	}
	a.keyMu.Lock()
	defer a.keyMu.Unlock()
	if a.sessionKey != "" {
		return a.sessionKey, nil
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

// ProviderGet mengembalikan konfigurasi provider aktif.
func (a *App) ProviderGet() ProviderInfo {
	settings, _ := a.db.AllSettings(a.ctx)
	key, _ := a.providerKey()
	a.keyMu.Lock()
	sessionOnly := a.keyIsSession
	a.keyMu.Unlock()
	return ProviderInfo{
		BaseURL:        unquoteSetting(settings[settingProviderBaseURL]),
		Model:          unquoteSetting(settings[settingProviderModel]),
		HasKey:         key != "",
		KeyMask:        maskKey(key),
		Keychain:       a.keychain != nil && a.keychain.Available(),
		KeySessionOnly: sessionOnly,
	}
}

// ProviderSave menyimpan endpoint + model (settings) dan API key
// (keychain). Key kosong berarti tidak mengubah key tersimpan.
func (a *App) ProviderSave(baseURL, model, apiKey string) (ProviderInfo, error) {
	patch := map[string]string{}
	if baseURL != "" {
		patch[settingProviderBaseURL] = marshalSetting(baseURL)
	}
	if model != "" {
		patch[settingProviderModel] = marshalSetting(model)
	}
	if len(patch) > 0 {
		if _, err := a.SettingsSave(patch); err != nil {
			return ProviderInfo{}, err
		}
	}
	if apiKey != "" {
		if err := a.keychain.Set(keychainProviderKey, apiKey); err != nil {
			// Keychain tidak berfungsi → pegang key di memori untuk
			// sesi ini. Tidak pernah di-persist ke disk (PLAN/07 §4) —
			// hilang saat aplikasi ditutup, tapi chat langsung bisa
			// dipakai tanpa prompt OS.
			a.keyMu.Lock()
			a.sessionKey = apiKey
			a.keyIsSession = true
			a.keyMu.Unlock()
			a.audit.Record(audit.EventSettingsChange, "", "", audit.Detail{
				"key":    "provider.api_key",
				"mode":   "session-only",
				"reason": keychainReason(a.keychain),
			}, audit.OutcomeOk)
			return a.ProviderGet(), nil
		}
		a.keyMu.Lock()
		a.sessionKey = ""
		a.keyIsSession = false
		a.keyMu.Unlock()
		// Ingat backend keychain yang bekerja agar start berikutnya
		// tidak probing ulang (dan tidak memunculkan prompt lagi).
		if b, ok := a.keychain.(interface{ Backend() string }); ok && b.Backend() != "" {
			if err := a.db.SetSetting(a.ctx, SettingKeychainBackend, marshalSetting(b.Backend())); err != nil {
				a.logger.Error("app: persist keychain backend", "err", err)
			}
		}
	}
	return a.ProviderGet(), nil
}

// keychainReason mengambil alasan unavailable bila implementasi menyediakan.
func keychainReason(kc secrets.Keychain) string {
	if r, ok := kc.(interface{ Reason() string }); ok {
		return r.Reason()
	}
	return "tidak tersedia"
}

// ProviderTest menguji koneksi provider (GET /models).
func (a *App) ProviderTest() ProviderTestResult {
	info := a.ProviderGet()
	if info.BaseURL == "" {
		return ProviderTestResult{Ok: false, Error: "base URL kosong"}
	}
	key, _ := a.providerKey()
	client := llm.New(llm.Config{BaseURL: info.BaseURL, APIKey: key, Model: info.Model, Timeout: 15 * time.Second})
	latency, err := client.Ping(a.ctx)
	outcome, errMsg := audit.OutcomeOk, ""
	if err != nil {
		outcome, errMsg = audit.OutcomeError, err.Error()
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
func (a *App) ConversationCreate() (store.Conversation, error) {
	return a.db.CreateConversation(a.ctx, "")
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
func (a *App) ConversationDelete(id string) error {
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

// ============ attachments ============

// AttachmentInfo payload AttachmentPick.
type AttachmentInfo struct {
	ID        string `json:"id"`
	Filename  string `json:"filename"`
	Path      string `json:"path"`
	SizeBytes int64  `json:"sizeBytes"`
	LineCount int64  `json:"lineCount"`
}

// AttachmentPick membuka file dialog, menyalin file ke workspace
// (immutable, reproducible — D3), dan merekamnya. kind: targets|any.
func (a *App) AttachmentPick(kind string) (*AttachmentInfo, error) {
	filters := []wailsruntime.FileFilter{
		{DisplayName: "Target list (*.txt, *.csv, *.lst)", Pattern: "*.txt;*.csv;*.lst;*"},
	}
	path, err := wailsruntime.OpenFileDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title:   "Attach target file",
		Filters: filters,
	})
	if err != nil {
		return nil, err
	}
	if path == "" {
		return nil, nil // user cancel
	}
	return a.importAttachment(path)
}

// importAttachment menyalin file ke workspace + hitung metadata.
func (a *App) importAttachment(src string) (*AttachmentInfo, error) {
	f, err := os.Open(src)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	h := sha256.New()
	var lines int64
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		h.Write(sc.Bytes())
		h.Write([]byte("\n"))
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) > 0 && line[0] != '#' {
			lines++
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	st, err := os.Stat(src)
	if err != nil {
		return nil, err
	}

	id := "a_" + ulid.Make().String()
	dir := filepath.Join(a.workspace, "Attachments", time.Now().Format("2006-01"), id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	dst := filepath.Join(dir, filepath.Base(src))
	if err := copyFile(src, dst); err != nil {
		return nil, err
	}

	att := store.Attachment{
		ID: id, Filename: filepath.Base(src), Path: dst,
		SHA256: hex.EncodeToString(h.Sum(nil)), SizeBytes: st.Size(),
		LineCount: lines, CreatedAt: time.Now().Unix(),
	}
	if err := a.db.InsertAttachment(a.ctx, att); err != nil {
		return nil, err
	}
	return &AttachmentInfo{ID: att.ID, Filename: att.Filename, Path: att.Path, SizeBytes: att.SizeBytes, LineCount: att.LineCount}, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

// ============ scope ============

// ScopeGet mengembalikan daftar CIDR yang diizinkan.
func (a *App) ScopeGet() ([]store.ScopeEntry, error) {
	return a.db.ListScope(a.ctx)
}

// ScopeSave mengganti scope dengan daftar CIDR baru (merge overlap).
// Hanya user yang boleh mengubah scope — model tidak punya jalur ini (S5).
func (a *App) ScopeSave(cidrs []string) ([]store.ScopeEntry, error) {
	before, _ := a.db.ListScope(a.ctx)
	if _, err := a.db.ReplaceScope(a.ctx, cidrs); err != nil {
		return nil, err
	}
	after, err := a.db.ListScope(a.ctx)
	if err != nil {
		return nil, err
	}
	if err := a.audit.Record(audit.EventScopeChange, "", "", audit.Detail{
		"before": cidrList(before),
		"after":  cidrList(after),
		"actor":  "user",
	}, audit.OutcomeOk); err != nil {
		a.logger.Error("app: audit scope change", "err", err)
	}
	if a.ctx != nil && a.ctx.Value("events") != nil {
		wailsruntime.EventsEmit(a.ctx, "workspace:scope-changed", map[string]any{"scope": cidrList(after)})
	}
	return after, nil
}

func cidrList(entries []store.ScopeEntry) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.CIDR)
	}
	return out
}

// ScopeTest menguji apakah satu IP/host berada dalam scope (UX wizard).
func (a *App) ScopeTest(target string) ScopeTestResult {
	entries, err := a.db.ListScope(a.ctx)
	if err != nil {
		return ScopeTestResult{InScope: false, Error: err.Error()}
	}
	_, ipnet, err := net.ParseCIDR(target)
	if err == nil {
		for _, e := range entries {
			_, n, perr := net.ParseCIDR(e.CIDR)
			if perr == nil && (n.Contains(firstIP(ipnet)) || ipnet.Contains(firstIP(n))) {
				return ScopeTestResult{InScope: true, Match: e.CIDR}
			}
		}
		return ScopeTestResult{InScope: false}
	}
	ip := net.ParseIP(target)
	if ip == nil {
		return ScopeTestResult{InScope: false, Error: "target bukan IP/CIDR"}
	}
	for _, e := range entries {
		_, n, perr := net.ParseCIDR(e.CIDR)
		if perr == nil && n.Contains(ip) {
			return ScopeTestResult{InScope: true, Match: e.CIDR}
		}
	}
	return ScopeTestResult{InScope: false}
}

// ScopeTestResult payload ScopeTest.
type ScopeTestResult struct {
	InScope bool   `json:"inScope"`
	Match   string `json:"match,omitempty"`
	Error   string `json:"error,omitempty"`
}

func firstIP(n *net.IPNet) net.IP {
	if v4 := n.IP.To4(); v4 != nil {
		return v4
	}
	return n.IP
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

// ============ onboarding / legal (PLAN/07 §9) ============

// OnboardingGet melaporkan apakah acknowledgment legal sudah diterima.
func (a *App) OnboardingGet() OnboardingState {
	settings, _ := a.db.AllSettings(a.ctx)
	v := unquoteSetting(settings["legal.acknowledged"])
	return OnboardingState{
		Acknowledged: v != "" && v != "false",
		Version:      legalVersion,
	}
}

// OnboardingAccept mencatat acknowledgment (dengan timestamp) + audit.
func (a *App) OnboardingAccept() (OnboardingState, error) {
	if err := a.db.SetSetting(a.ctx, "legal.acknowledged",
		marshalSetting(time.Now().UTC().Format(time.RFC3339))); err != nil {
		return OnboardingState{}, err
	}
	if err := a.audit.Record(audit.EventSettingsChange, "", "", audit.Detail{
		"key": "legal.acknowledged", "version": legalVersion,
	}, audit.OutcomeOk); err != nil {
		a.logger.Error("app: audit onboarding", "err", err)
	}
	return a.OnboardingGet(), nil
}

// legalVersion memaksa re-acknowledgment bila teks legal berubah.
const legalVersion = "1"

// OnboardingState payload.
type OnboardingState struct {
	Acknowledged bool   `json:"acknowledged"`
	Version      string `json:"version"`
}
