// Gateway Developer API Agent1337 — entrypoint (GATEWAY-PLAN.md §8).
// Semua config via env; lihat README.md di root modul ini.

package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"gateway/internal/gateway"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	cfg, err := gateway.ConfigFromEnv()
	if err != nil {
		logger.Error("config", "err", err)
		os.Exit(1)
	}
	cfg.Logger = logger

	if cfg.AdminToken == "" {
		logger.Warn("ADMIN_TOKEN kosong — endpoint admin MATI (tidak bisa issue key)")
	}

	store, err := gateway.Open(cfg.DBPath)
	if err != nil {
		logger.Error("store", "err", err)
		os.Exit(1)
	}
	defer store.Close()

	catalog, err := gateway.LoadModels(cfg.ModelsFile)
	if err != nil {
		logger.Error("models", "err", err)
		os.Exit(1)
	}
	models := catalog.List()
	logger.Info("models loaded", "count", len(models), "default", models[0].ID)

	if cfg.UpstreamBaseURL == "" || cfg.UpstreamAPIKey == "" {
		logger.Warn("UPSTREAM_* kosong — /v1/chat/completions akan menjawab 502; endpoints lain tetap jalan")
	} else {
		logger.Info("upstream configured", "base_url", cfg.UpstreamBaseURL)
	}

	srv := gateway.New(cfg, store, catalog)
	httpSrv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		logger.Info("shutdown signal")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
	}()

	logger.Info("gateway listening", "addr", cfg.ListenAddr)
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("listen", "err", err)
		os.Exit(1)
	}
}
