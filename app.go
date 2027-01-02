// Package main — bridge layer Wails: satu-satunya permukaan yang dipanggil
// frontend. Lihat PLAN/01-ARCHITECTURE.md §4.1.
//
// Binding domain ada di file *_binding.go (settings, provider, tasks, agents,
// conversations, chat, attachments, tools, reports, artifacts, dll.).
package main

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"

	"agent1337/internal/agent"
	"agent1337/internal/audit"
	"agent1337/internal/browser"
	"agent1337/internal/gateway"
	"agent1337/internal/mcp"
	"agent1337/internal/proxy"
	"agent1337/internal/runstate"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
)

// App adalah struct yang dibinding Wails.
type App struct {
	ctx            context.Context
	cancel         context.CancelFunc
	desktop        desktopHost
	backgroundDone []<-chan struct{}
	stopParent     func() bool
	logger         *slog.Logger
	db             *store.DB
	audit          *audit.Recorder
	workspace      string
	tasks          *taskmgr.Manager
	gateway        *gateway.Gateway
	agent          *agent.Runtime
	runs           *runstate.Service
	recovered      []string
	mcp            *mcp.Manager
	// browser mengelola sesi Chromium profil persisten (ADR 0004):
	// jendela login platform + sesi tool browser_*. Nil pada build/test
	// tanpa wiring — binding menolak dengan pesan jelas.
	browser *browser.Manager
	// proxy mengelola listener traffic capture per proyek (P0 core-gaps).
	// Nil pada test tanpa wiring.
	proxy *proxy.Manager
	// workspaceMu serializes managed project creation/removal and startup
	// reconciliation so registry updates cannot race each other.
	workspaceMu          sync.Mutex
	configureDesktopOnce sync.Once
	dialogOpen           atomic.Bool
	activity             desktopActivity
	shutdownOnce         sync.Once
	shutdownDone         chan struct{}
	shutdownDeadline     context.Context
	// playbookWG menunggu goroutine run playbook (run produksi async
	// di bawah a.ctx; test menunggu lewat ini).
	playbookWG       sync.WaitGroup
	playbookMu       sync.Mutex
	closingPlaybooks bool
	desktopPrefsMu   sync.Mutex
	desktopMu        sync.RWMutex
	desktopFocused   bool
	desktopVisible   bool
	forcedQuit       atomic.Bool
	trayStarted      bool
	trayReady        atomic.Bool
	// modelsMu melindungi modelsCache: daftar model yang ditawarkan
	// gateway, diisi saat aktivasi dan di-refresh lewat ProviderModels.
	// Dipakai UI untuk menampilkan picker pilihan model (bukan lagi
	// dipilih otomatis gateway saja).
	modelsMu    sync.RWMutex
	modelsCache map[string]modelsCacheEntry
	modelsFloor uint64
	// providerVerifyMu guards the session-only verification evidence for the
	// active provider route. Evidence is never persisted and is bound to a
	// fingerprint of endpoint + credential + model + active role.
	providerVerifyMu    sync.Mutex
	providerVerify      map[string]providerVerificationRecord
	providerVerifySeq   uint64
	providerVerifyFloor uint64
	// providerRevMu guards the per-process random key used to derive opaque
	// provider catalog revisions (never persisted, never exposes raw settings).
	providerRevMu  sync.Mutex
	providerRevKey []byte
	// providerConfirmMu guards short-lived one-time confirmation tokens for
	// manual model activation when /models discovery is unsupported. Records
	// contain only opaque token -> config fingerprint/expiry, never credentials.
	providerConfirmMu sync.Mutex
	providerConfirms  map[string]providerConfirmationRecord
	// modeMu melindungi peta serialisasi AgentModeSet per conversation.
	// modeSeq mencatat urutan kedatangan call; modeLatestSeq menyimpan
	// urutan terbaru yang pernah terdaftar per conversation. Call yang
	// lebih lama dari latest dilewati meski call terbaru gagal, sehingga
	// respons lama yang berjalan belakangan tidak menimpa pilihan user.
	modeMu        sync.Mutex
	modeSeq       uint64
	modeLocks     map[string]*sync.Mutex
	modeLatestSeq map[string]uint64
	// Only attachments selected in this session can be previewed before
	// submission. The value is the conversation the picker was opened for.
	draftPreviewOwners sync.Map
}

// Deps menyimpan layanan yang disiapkan main.go sebelum Wails berjalan,
// sehingga kegagalan inisialisasi DB/logging mematikan aplikasi lebih
// awal daripada menampilkan UI yang mati setengah jalan.
type Deps struct {
	desktop   desktopHost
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
	host := d.desktop
	if host == nil {
		host = headlessDesktop{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	app := &App{
		ctx:          ctx,
		shutdownDone: make(chan struct{}),
		cancel:       cancel,
		desktop:      host,
		logger:       logger,
		db:           d.DB,
		audit:        d.Audit,
		workspace:    d.Workspace,
		tasks:        d.Tasks,
		gateway:      d.Gateway,
		agent:        d.Agent,
		recovered:    d.Recovered,
		mcp:          d.MCP,
		browser:      d.Browser,
		proxy:        d.Proxy,
	}
	if d.DB != nil {
		app.runs = runstate.New(d.DB, logger)
		app.runs.SetEmitter(host.emit)
	}
	return app
}
