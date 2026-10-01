package main

import (
	"context"
	"embed"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"

	"agent1337/internal/audit"
	"agent1337/internal/gateway"
	"agent1337/internal/logging"
	"agent1337/internal/registry"
	"agent1337/internal/secrets"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
	"agent1337/internal/tools"
)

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
	registry.Register(tools.DiscoverHosts())

	tasks := taskmgr.New(db, workspace, logger)
	recovered := tasks.Recover()

	gw := gateway.New(db, aud, tasks, logger)

	app := NewApp(Deps{
		Logger:    logger,
		DB:        db,
		Audit:     aud,
		Keychain:  secrets.OpenStub(),
		Workspace: workspace,
		Tasks:     tasks,
		Gateway:   gw,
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
