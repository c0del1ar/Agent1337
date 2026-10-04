// Package gateway — Developer API Agent1337 (GATEWAY-PLAN.md).
// Auth + metering + proxy tipis di depan upstream OpenAI-compatible
// (9router atau lainnya). Tidak melayani model sendiri.
//
// Kontrak publik MENGUNCI persis bentuk yang sudah dipakai klien
// desktop (internal/providerapi): /v1/models, /v1/chat/completions,
// /api/me, status 401/402/429, entri model PERTAMA = default klien.
package gateway

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"time"
)

// Config gateway dari env (GATEWAY-PLAN §8).
type Config struct {
	ListenAddr      string        // LISTEN_ADDR (default 127.0.0.1:8080)
	DBPath          string        // GATEWAY_DB_PATH (default gateway.db)
	UpstreamBaseURL string        // UPSTREAM_BASE_URL (wajib untuk chat)
	UpstreamAPIKey  string        // UPSTREAM_API_KEY (wajib untuk chat)
	AdminToken      string        // ADMIN_TOKEN (admin mati bila kosong)
	ModelsFile      string        // MODELS_FILE (JSON daftar model + harga)
	HTTPTimeout     time.Duration // upstream timeout per chat (default 10 menit)
	RPMDefault      int           // default rate limit per key (60/min)
	Logger          *slog.Logger
}

// ConfigFromEnv membaca env; error hanya untuk nilai yang tidak valid.
func ConfigFromEnv() (Config, error) {
	c := Config{
		ListenAddr:      envOr("LISTEN_ADDR", "127.0.0.1:8080"),
		DBPath:          envOr("GATEWAY_DB_PATH", "gateway.db"),
		UpstreamBaseURL: os.Getenv("UPSTREAM_BASE_URL"),
		UpstreamAPIKey:  os.Getenv("UPSTREAM_API_KEY"),
		AdminToken:      os.Getenv("ADMIN_TOKEN"),
		ModelsFile:      envOr("MODELS_FILE", "models.json"),
		HTTPTimeout:     10 * time.Minute,
		RPMDefault:      60,
		Logger:          slog.Default(),
	}
	if v := os.Getenv("GATEWAY_RPM_DEFAULT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return c, fmt.Errorf("GATEWAY_RPM_DEFAULT tidak valid: %q", v)
		}
		c.RPMDefault = n
	}
	return c, nil
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// Server menggabungkan semua komponen dan memasang route.
type Server struct {
	cfg     Config
	store   *Store
	models  *ModelCatalog
	limiter *Limiter
	log     *slog.Logger
}

// New membangun Server; memastikan store siap.
func New(cfg Config, st *Store, catalog *ModelCatalog) *Server {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	return &Server{
		cfg:     cfg,
		store:   st,
		models:  catalog,
		limiter: NewLimiter(cfg.RPMDefault),
		log:     cfg.Logger,
	}
}

// Handler memasang seluruh route publik + admin.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/models", s.handleModels)
	mux.HandleFunc("POST /v1/chat/completions", s.handleChat)
	mux.HandleFunc("GET /api/me", s.handleMe)
	mux.HandleFunc("POST /admin/keys", s.adminGuard(s.handleKeyIssue))
	mux.HandleFunc("GET /admin/keys", s.adminGuard(s.handleKeyList))
	mux.HandleFunc("POST /admin/keys/{id}/revoke", s.adminGuard(s.handleKeyRevoke))
	mux.HandleFunc("POST /admin/keys/{id}/topup", s.adminGuard(s.handleKeyTopup))
	mux.HandleFunc("GET /admin/usage", s.adminGuard(s.handleUsage))
	return mux
}

var errNoUpstream = errors.New("upstream belum dikonfigurasi (UPSTREAM_BASE_URL/UPSTREAM_API_KEY)")
