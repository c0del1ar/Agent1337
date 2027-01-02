package main

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"

	"agent1337/internal/agent"
	"agent1337/internal/audit"
	"agent1337/internal/browser"
	"agent1337/internal/desktop"
	"agent1337/internal/gateway"
	"agent1337/internal/llm"
	"agent1337/internal/logging"
	"agent1337/internal/mcp"
	"agent1337/internal/memlimit"
	"agent1337/internal/providerapi"
	"agent1337/internal/proxy"
	"agent1337/internal/runstate"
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
	for _, dir := range []string{"", "audit", "Attachments", "Results", "logs", "Projects"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			return fmt.Errorf("workspace: create %s: %w", dir, err)
		}
	}
	return nil
}

func main() {
	if err := runDesktop(); err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
}

func runDesktop() error {
	workspace, err := defaultWorkspaceRoot()
	if err != nil {
		return fmt.Errorf("resolve workspace: %w", err)
	}
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		return fmt.Errorf("create workspace: %w", err)
	}
	launch, err := desktop.LockLaunch(workspace)
	if errors.Is(err, desktop.ErrWorkspaceBusy) {
		// The owner may still be registering the native instance ID.
		return showWorkspaceBusy(false)
	}
	if err != nil {
		return err
	}
	releaseLaunch := sync.OnceFunc(func() { _ = launch.Close() })
	defer releaseLaunch()

	lock, err := desktop.LockWorkspace(workspace)
	if errors.Is(err, desktop.ErrWorkspaceBusy) {
		return showWorkspaceBusy(true)
	}
	if err != nil {
		return err
	}
	defer lock.Close()

	host := &wailsDesktop{}
	app, closeLog, err := bootstrapApp(workspace, host)
	if err != nil {
		return err
	}
	defer closeLog()
	return runWailsDesktop(app, host, releaseLaunch)
}

// bootstrapApp prepares the data and services before the UI starts. The
// caller owns app.shutdown on success and holds the workspace lock until it
// returns. On failure this function closes any resources it already opened.
func bootstrapApp(workspace string, host desktopHost) (*App, func(), error) {
	if err := ensureWorkspaceLayout(workspace); err != nil {
		return nil, nil, err
	}
	logger, closeLog, err := logging.Setup(workspace, os.Getenv("AGENT1337_DEBUG") != "")
	if err != nil {
		return nil, nil, fmt.Errorf("initialize logging: %w", err)
	}

	// Batas memori lunak: heap yang tumbuh tanpa kendali menekan seluruh
	// mesin (swap, cache OS), dan itu tidak terlihat di profil CPU.
	if limit := memlimit.Apply(); limit > 0 {
		logger.Info("runtime: soft memory limit", "limit_mb", limit>>20)
	}

	db, err := store.Open(filepath.Join(workspace, "app.db"), logger)
	if err != nil {
		closeLog()
		return nil, nil, fmt.Errorf("open store: %w", err)
	}

	aud, err := audit.Open(workspace, db, logger)
	if err != nil {
		_ = db.Close()
		closeLog()
		return nil, nil, fmt.Errorf("open audit: %w", err)
	}

	slog.SetDefault(logger)

	// Fixed registry (compiled-in): satu sumber di tools.RegisterAll.
	tools.RegisterAll()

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
		// Instruksi proyek (AGENTS.md/CLAUDE.md) dan skill dicari di
		// folder proyek percakapan lebih dulu, lalu workspace utama.
		ProjectRoot: func(convID string) (string, bool) {
			return workspaceRootForConversation(context.Background(), db, convID)
		},
	})

	// API key LLM dibaca agent dari settings DB / env (S11) — sama
	// sumbernya dengan bridge ProviderGet/Save.
	var app *App
	clientFn := agent.ProviderFromSettingsWithCapabilities(db, func() (string, error) {
		settings, err := db.AllSettings(context.Background())
		if err != nil {
			return "", err
		}
		if k := unquoteJSON(settings["provider.api_key"]); k != "" {
			return k, nil
		}
		return os.Getenv("AGENT1337_API_KEY"), nil
	}, "", func(settings map[string]string, client llm.Config) providerapi.ModelCapabilities {
		return app.chatModelCapabilities(settings, client)
	})
	agentRT := agent.New(gw, db, clientFn, eventSink{}, logger)
	// Operasi multi-agent hidup di runtime (ia yang menjalankan loop LLM),
	// tapi DIEKSEKUSI gateway supaya tetap melewati validasi param yang
	// sama seperti tool lain.
	// *agent.Runtime sudah memenuhi gateway.AgentOp secara langsung; bridge
	// hanya menambah lapisan tanpa menambah nilai.
	gw.SetAgentOps(agentRT)
	// Harness interaktif (todo per percakapan + pertanyaan ke user) hidup
	// di runtime yang sama: hanya ia yang punya emitter UI dan siklus
	// hidup giliran. Gateway meneruskannya ke tool lewat Input.Extra.
	gw.SetInteraction(agentRT)

	// Resolusi confirmation gate (PLAN/11 §2.2) harus sampai ke model:
	// giliran yang berakhir "menunggu persetujuan" dilanjutkan otomatis
	// setelah user approve/deny, membawa hasil task-nya. Callback ini
	// cepat kembali — ResumeAfterGate menjalankan giliran di goroutine
	// sendiri, jadi worker taskmgr tidak pernah menunggu LLM.
	tasks.SetGateNotifier(func(gr taskmgr.GateResolution) {
		agentRT.ResumeAfterGate(gr.TaskID, gr.ConvID, gr.Tool, gr.Approved, gr.Reason)
	})

	// MCP (PLAN/12). Manager yang sama di-mount di dua tempat: gateway
	// mengeksekusinya (inline, bukan sebagai task), dan loop
	// mendaftarkannya sebagai tool giliran. Tidak ada proses server
	// yang dijalankan di sini — Tools() hanya membaca cache hasil
	// tools/list, proses hidup baru saat tool-nya benar-benar dipanggil.
	mcpMgr := mcp.New(db, logger)
	// Hasil MCP yang melampaui batas konteks (16 KB) ditampung sebagai
	// attachment workspace (Attachments/mcp/<server>/) — model menerima
	// referensi att:<id> di tool result dan bisa menggrep/membaca
	// isinya lewat file tools; output scan besar tidak hilang begitu
	// saja. Nilai di atas 64 MB tetap dipotong polos (mencegah disk
	// penuh oleh server jahat).
	mcpMgr.SetResultSpill(func(server, tool string, content []byte) (string, string, error) {
		dir := filepath.Join(workspace, "Attachments", "mcp", server)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", "", err
		}
		name := fmt.Sprintf("%s_%d.txt", tool, time.Now().Unix())
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, content, 0o644); err != nil {
			return "", "", err
		}
		sum := sha256.Sum256(content)
		att := store.Attachment{
			ID:        "a_" + ulid.Make().String(),
			Filename:  name,
			Path:      path,
			SHA256:    hex.EncodeToString(sum[:]),
			SizeBytes: int64(len(content)),
			Kind:      "resource",
			CreatedAt: time.Now().Unix(),
		}
		if err := db.InsertAttachment(context.Background(), att); err != nil {
			return "", "", err
		}
		return att.ID, path, nil
	})
	mcpMgr.SetEmitter(eventSink{})
	gw.SetMCPProvider(mcpMgr)
	// Tool MCP berisiko tinggi diparkir gateway sebagai pending_confirmation;
	// setelah user menyetujui, taskmgr melepasnya ke worker — dan worker
	// hanya mengenal fixed registry. Runner eksternal ini yang menjalankan
	// task MCP di jalur itu (tanpa wiring ini, approve selalu berakhir
	// "tool not found").
	tasks.SetExternalRunner(gw)
	agent.SetMCPTools(mcpMgr)
	// Muat config MCP tersimpan lalu probe awal supaya tool MCP langsung
	// terlihat di giliran pertama. Reload (bukan Refresh) wajib di sini:
	// Refresh hanya membaca config in-memory, jadi tanpa LoadConfig dulu
	// server yang tersimpan tidak pernah dikenal setelah restart.
	// Server yang gagal connect sengaja TIDAK mematikan startup: satu
	// server salah konfigurasi tidak boleh membuat aplikasi gagal dibuka.
	if err := mcpMgr.Reload(context.Background()); err != nil {
		logger.Warn("mcp: initial reload", "err", err)
	}
	// Worker yang masih aktif dari proses sebelumnya ditutup: kalau tidak,
	// cap "worker aktif" terkunci dan tidak ada yang bisa spawn lagi.
	if err := agentRT.Recovery(context.Background()); err != nil {
		logger.Warn("agent: recovery of stale workers failed", "err", err)
	}
	// Run recovery runs after task/agent recovery: any bounded execution that
	// was live in a previous process is terminal (failed/interrupted).
	if _, err := runstate.New(db, logger).Recover(context.Background()); err != nil {
		logger.Warn("runs: recovery failed", "err", err)
	}

	// Sesi browser multi-keluarga (ADR 0004/0005): SATU proses browser
	// untuk jendela login platform + sesi tool browser_*. Keluarga
	// chromium (CDP/go-rod) maupun firefox (WebDriver BiDi) dipilih dari
	// browser terpasang di mesin user — default OS dulu, lalu urutan
	// keluarga; profil per keluarga di workspace utama: cookie login
	// milik USER di mesin USER, bukan state proyek.
	browserMgr := browser.New(browser.Options{
		ProfileRoot: filepath.Join(workspace, "browser-profile"),
		Logger:      logger,
		SettingsFn: func(ctx context.Context, key string) (string, bool) {
			v, ok, err := db.GetSetting(ctx, key)
			if err != nil {
				logger.Warn("browser: baca setting", "key", key, "err", err)
				return "", false
			}
			return v, ok
		},
	})
	gw.SetBrowserProvider(browserMgr)

	// Traffic capture proxy (P0 core-gaps): CA per proyek disimpan di
	// folder data proyek (folder proyek terdaftar bila ada, jatuh ke
	// workspace utama untuk state non-proyek).
	proxyMgr := proxy.NewManager(func(projectID string) string {
		entries, err := loadWorkspaceEntries(context.Background(), db)
		if err == nil {
			for _, w := range entries {
				if w.ID == projectID && w.Path != "" {
					return filepath.Join(w.Path, ".agent1337", "proxy-ca")
				}
			}
		}
		return filepath.Join(workspace, "proxy-ca", projectID)
	})
	gw.SetProxyProvider(newProxyProvider(proxyMgr))

	app = NewApp(Deps{
		desktop:   host,
		Logger:    logger,
		DB:        db,
		Audit:     aud,
		Workspace: workspace,
		Tasks:     tasks,
		Gateway:   gw,
		Agent:     agentRT,
		MCP:       mcpMgr,
		Browser:   browserMgr,
		Proxy:     proxyMgr,
		Recovered: recovered,
	})

	app.configureDesktopEvents()
	return app, closeLog, nil
}
