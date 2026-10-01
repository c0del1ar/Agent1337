package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"

	"agent1337/internal/agent"
	"agent1337/internal/audit"
	"agent1337/internal/gateway"
	"agent1337/internal/logging"
	"agent1337/internal/registry"
	"agent1337/internal/secrets"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
	"agent1337/internal/tools"
)

// unquoteJSON membaca string JSON dari settings value.
func unquoteJSON(s string) string {
	var out string
	if err := json.Unmarshal([]byte(s), &out); err == nil {
		return out
	}
	return s
}

// appRuntimeEmit diset oleh App saat startup agar hook gateway bisa
// mengirim event (lihat emitScopeRequired).
var appRuntimeEmit func(event string, payload any)

func emitScopeRequired(reason string) {
	if appRuntimeEmit != nil {
		appRuntimeEmit("workspace:scope-required", map[string]any{"reason": reason})
	}
}

// eventSink bridge awal sebelum wails context siap; diganti saat startup.
// Agent dipanggil hanya lewat App.ChatSend yang memakai sink dari
// startup, jadi implementasi ini hanya fallback aman.
type eventSink struct{}

func (eventSink) Emit(event string, payload any) {
	_ = event
	_ = payload
}

//go:embed all:frontend/dist
var assets embed.FS

// defaultWorkspaceRoot mengembalikan root workspace: override lewat
// env AGENT1337_WORKSPACE (dev/CI), default ~/Agent1337.
func defaultWorkspaceRoot() (string, error) {
	if p := os.Getenv("AGENT1337_WORKSPACE"); p != "" {
		return filepath.Abs(p)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Agent1337"), nil
}

// ensureWorkspaceLayout membuat struktur direktori workspace sesuai
// PLAN/06-DATA-MODEL.md §2.
func ensureWorkspaceLayout(root string) error {
	for _, dir := range []string{"", "audit", "Attachments", "Results", "logs"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			return fmt.Errorf("workspace: create %s: %w", dir, err)
		}
	}
	return nil
}

func main() {
	workspace, err := defaultWorkspaceRoot()
	if err != nil {
		fmt.Fprintln(os.Stderr, "fatal: resolve workspace:", err)
		os.Exit(1)
	}
	if err := ensureWorkspaceLayout(workspace); err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}

	logger, closeLog, err := logging.Setup(workspace, os.Getenv("AGENT1337_DEBUG") != "")
	if err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
	defer closeLog()
	slog.SetDefault(logger)

	db, err := store.Open(filepath.Join(workspace, "app.db"), logger)
	if err != nil {
		logger.Error("fatal: open store", "err", err)
		os.Exit(1)
	}

	aud, err := audit.Open(workspace, db, logger)
	if err != nil {
		logger.Error("fatal: open audit", "err", err)
		os.Exit(1)
	}

	// Fixed registry (compiled-in): daftar tool dipasang di sini.
	// Scanner: S1. Utility: U1-U3.
	registry.Register(tools.DiscoverHosts())
	registry.Register(tools.PortScan())
	registry.Register(tools.HTTPProbe())
	registry.Register(tools.TLSInspect())
	registry.Register(tools.ServiceBanner())
	registry.Register(tools.DNSEnum())
	registry.Register(tools.ReadInput())
	registry.Register(tools.ListResults())
	registry.Register(tools.WorkspaceInfo())

	tasks := taskmgr.New(db, workspace, logger)
	recovered := tasks.Recover()

	gw := gateway.New(db, aud, tasks, logger)
	gw.SetContext(gateway.ContextProvider{
		WorkspacePath: workspace,
		DBSizeBytes: func() int64 {
			if st, err := os.Stat(filepath.Join(workspace, "app.db")); err == nil {
				return st.Size()
			}
			return 0
		},
		ScopeList: func() []string {
			entries, err := db.ListScope(context.Background())
			if err != nil {
				return nil
			}
			out := make([]string, 0, len(entries))
			for _, e := range entries {
				out = append(out, e.CIDR)
			}
			return out
		},
	})

	gw.SetRejectHook(func(reason string) {
		if strings.Contains(reason, "scope") {
			// UI menampilkan wizard scope saat model/user memicu scan
			// tanpa scope — PLAN/05 §4.8.
			emitScopeRequired(reason)
		}
	})

	keychain := secrets.OpenKeychain("agent1337")
	if kc, ok := keychain.(*secrets.LazyKeychain); ok {
		if v, _, err := db.GetSetting(context.Background(), "keychain.backend"); err == nil {
			kc.SetPreferredBackend(unquoteJSON(v))
		}
	}
	clientFn := agent.ProviderFromSettings(db, func() (string, error) {
		if keychain.Available() {
			return keychain.Get("provider.api_key")
		}
		return os.Getenv("AGENT1337_API_KEY"), nil
	}, "")
	agentRT := agent.New(gw, db, clientFn, eventSink{}, logger)

	app := NewApp(Deps{
		Logger:    logger,
		DB:        db,
		Audit:     aud,
		Keychain:  keychain,
		Workspace: workspace,
		Tasks:     tasks,
		Gateway:   gw,
		Agent:     agentRT,
		Recovered: recovered,
	})

	err = wails.Run(&options.App{
		Title:     "Agent1337",
		Width:     1280,
		Height:    800,
		MinWidth:  940,
		MinHeight: 600,
		AssetServer: &assetserver.Options{
			Assets: assets,
			// CSP ketat: UI tidak memuat konten remote, tidak ada inline
			// script (PLAN/07 §10). img-src data: untuk ikon inline.
			Middleware: func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Security-Policy",
						"default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; "+
							"img-src 'self' data:; connect-src 'self'; font-src 'self'; "+
							"object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
					w.Header().Set("X-Content-Type-Options", "nosniff")
					next.ServeHTTP(w, r)
				})
			},
		},
		BackgroundColour: &options.RGBA{R: 17, G: 19, B: 21, A: 1}, // --bg-app #111315
		OnStartup: func(ctx context.Context) {
			tasks.Start(ctx)
			app.startup(ctx)
		},
		OnShutdown: app.shutdown,
		Bind: []interface{}{
			app,
		},
	})
	if err != nil {
		logger.Error("fatal: wails run", "err", err)
		os.Exit(1)
	}
}
