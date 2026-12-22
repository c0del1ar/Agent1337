// Package mcp mengintegrasikan Model Context Protocol: user mendaftarkan
// server MCP miliknya sendiri, lalu tool dari server itu bisa dipanggil
// model lewat gateway yang sama seperti tool native.
//
// Batasnya tegas (PLAN/12 §1): TOOLS ONLY. MCP server adalah kode
// arbitrer milik user yang berjalan dengan hak akses user — karena itu
// tidak ada jalan samping: setiap pemanggilan tetap melewati validasi
// param, mode otonomi, confirmation gate, dan audit gateway.
package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"agent1337/internal/registry"
	"agent1337/internal/store"
)

const (
	// SettingMCP menyimpan seluruh config MCP sebagai SATU objek JSON,
	// bukan file lepas di workspace — backup/ekspor workspace tidak
	// boleh membocorkan token server secara tidak sengaja (PLAN/12 §5).
	SettingMCP = "mcp.servers"

	// DefaultTimeoutS batas default per-call. Pemanggilan MCP sinkron dan
	// tidak membuat task, jadi tanpa timeout satu server yang macet akan
	// menahan giliran selamanya.
	DefaultTimeoutS = 60
	// MaxTimeoutS batas atas. Timeout seumur hidup server bukan peningkatan
	// produktivitas.
	MaxTimeoutS = 600
)

// Transport yang didukung (PLAN/12 §6). Kolom kosong = stdio untuk
// kompatibilitas config lama.
const (
	TransportStdio = "stdio"
	// TransportHTTP: server remote via streamable-HTTP (slice 5).
	// Tidak ada subprocess — klien HTTP saja, URL dari config.
	TransportHTTP = "http"
	// TransportSSE: transport SSE legacy (spec 2024-11-05). Sebagian
	// server populer belum pindah ke streamable-HTTP — server MCP resmi
	// Burp Suite adalah contoh utamanya — dan mereka tidak akan bisa
	// dihubungi lewat TransportHTTP. Sama seperti http: klien murni,
	// URL dari config.
	TransportSSE = "sse"
)

// nameRe = snake_case, aturan yang sama dengan registry.ValidateName.
var nameRe = regexp.MustCompile("^[a-z0-9_]+$")

// ServerConfig adalah konfigurasi satu server MCP.
type ServerConfig struct {
	Name string `json:"name"`
	// Transport: "stdio" (default; kolom kosong = stdio), "http"
	// (streamable-HTTP), atau "sse" (legacy 2024-11-05).
	Transport string `json:"transport,omitempty"`
	// Command/Args/Env hanya untuk stdio.
	Command string            `json:"command"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	// URL hanya untuk http/sse (endpoint server, http/https).
	URL string `json:"url,omitempty"`
	// Headers hanya untuk http/sse: dikirim pada SETIAP request ke
	// server remote — jalur kredensial untuk server yang butuh auth
	// (mis. "Authorization": "Bearer ..."). Isinya rahasia: tidak
	// pernah masuk audit dan tidak pernah dikirim ke model, aturan
	// yang sama dengan Env.
	Headers map[string]string `json:"headers,omitempty"`
	Enabled bool              `json:"enabled"`
	// Preset menandai server berasal dari katalog bawaan (lihat
	// presets.go; kosong = config manual user). Dipakai UI untuk
	// menampilkan status kartu katalog dan mencegah instalasi ganda;
	// tidak berpengaruh pada eksekusi.
	Preset   string            `json:"preset,omitempty"`
	TimeoutS int               `json:"timeout_s,omitempty"`
	Risk     map[string]string `json:"risk,omitempty"`
	Allowed  []string          `json:"allowed_tools,omitempty"`
}

// TransportKind menormalkan kolom Transport: kosong = stdio.
func (c ServerConfig) TransportKind() string {
	if c.Transport == "" {
		return TransportStdio
	}
	return c.Transport
}

// Timeout mengembalikan timeout per-call dalam detik.
func (c ServerConfig) Timeout() int {
	if c.TimeoutS <= 0 {
		return DefaultTimeoutS
	}
	if c.TimeoutS > MaxTimeoutS {
		return MaxTimeoutS
	}
	return c.TimeoutS
}

// RiskLevel mengembalikan level risiko sebuah tool MCP. Default medium
// (PLAN/12 §4.3): server tanpa manifest milik kita sendiri diasumsikan
// network-active sampai terbukti sebaliknya. Override "high" langsung
// naik ke confirmation gate O-2 yang sudah ada.
func (c ServerConfig) RiskLevel(tool string) registry.Risk {
	full := ToolName(c.Name, tool)
	switch strings.ToLower(c.Risk[full]) {
	case string(registry.RiskHigh):
		return registry.RiskHigh
	case string(registry.RiskLow):
		return registry.RiskLow
	case string(registry.RiskInfo):
		return registry.RiskInfo
	default:
		return registry.RiskMedium
	}
}

// AllowsTool memeriksa allowlist per server. Kosong = semua tool diizinkan.
func (c ServerConfig) AllowsTool(tool string) bool {
	if len(c.Allowed) == 0 {
		return true
	}
	for _, a := range c.Allowed {
		if a == "*" || a == tool {
			return true
		}
	}
	return false
}

// Validate menolak config yang tidak bisa dijalankan atau tidak aman
// (nama bentrok dengan tool native). Aturan transport dipisah tegas:
// stdio memakai command (+args/env), http/sse memakai URL — mencampur
// keduanya berarti config yang salah dipahami user, dan menelaninya
// diam-diam akan menimbulkan server yang "tidak bisa connect tanpa
// alasan jelas".
func (c ServerConfig) Validate() error {
	if !nameRe.MatchString(c.Name) {
		return fmt.Errorf("nama server MCP harus snake_case: %q", c.Name)
	}
	if native, ok := registry.Get(c.Name); ok {
		return fmt.Errorf("nama %q bentrok dengan tool native %q", c.Name, native.Name)
	}
	switch c.TransportKind() {
	case TransportHTTP, TransportSSE:
		if strings.TrimSpace(c.Command) != "" || len(c.Args) > 0 {
			return fmt.Errorf("server MCP %q: transport %s tidak memakai command/args — isi URL saja", c.Name, c.TransportKind())
		}
		if len(c.Headers) > 0 {
			for k, v := range c.Headers {
				if strings.TrimSpace(k) == "" || strings.ContainsAny(k, " \t:") {
					return fmt.Errorf("server MCP %q: header %q tidak valid — isi KEY=value tanpa spasi/titik dua pada KEY", c.Name, k)
				}
				if strings.TrimSpace(v) == "" {
					return fmt.Errorf("server MCP %q: header %q kosong", c.Name, k)
				}
			}
		}
		u, err := url.Parse(c.URL)
		if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
			return fmt.Errorf("server MCP %q: url harus http(s) valid", c.Name)
		}
		if u.User != nil {
			return fmt.Errorf("server MCP %q: url tidak boleh memuat kredensial userinfo — gunakan auth headers", c.Name)
		}
	case TransportStdio:
		if strings.TrimSpace(c.URL) != "" {
			return fmt.Errorf("server MCP %q: transport stdio tidak memakai url", c.Name)
		}
		if len(c.Headers) > 0 {
			return fmt.Errorf("server MCP %q: transport stdio tidak memakai headers — headers hanya untuk server remote (http/sse)", c.Name)
		}
		if strings.TrimSpace(c.Command) == "" {
			return fmt.Errorf("server MCP %q: command wajib diisi", c.Name)
		}
	default:
		return fmt.Errorf("server MCP %q: transport %q tidak dikenal (%s|%s|%s)", c.Name, c.Transport, TransportStdio, TransportHTTP, TransportSSE)
	}
	if c.TimeoutS < 0 || c.TimeoutS > MaxTimeoutS {
		return fmt.Errorf("server MCP %q: timeout_s harus di 0..%d", c.Name, MaxTimeoutS)
	}
	for tool, level := range c.Risk {
		switch strings.ToLower(level) {
		case string(registry.RiskInfo), string(registry.RiskLow),
			string(registry.RiskMedium), string(registry.RiskHigh):
		default:
			return fmt.Errorf("server MCP %q: risk tool %q = %q tidak dikenal", c.Name, tool, level)
		}
	}
	return nil
}

// Config adalah seluruh konfigurasi MCP milik user.
type Config struct {
	Servers []ServerConfig `json:"servers"`
}

// Get mengembalikan config satu server.
func (c Config) Get(name string) (ServerConfig, bool) {
	for _, s := range c.Servers {
		if s.Name == name {
			return s, true
		}
	}
	return ServerConfig{}, false
}

// Names mengembalikan nama server terurut — dipakai audit dan UI.
func (c Config) Names() []string {
	out := make([]string, 0, len(c.Servers))
	for _, s := range c.Servers {
		out = append(out, s.Name)
	}
	sort.Strings(out)
	return out
}

// LoadConfig membaca config dari settings DB. Key yang belum ada =
// config kosong, bukan error.
func LoadConfig(ctx context.Context, db *store.DB) (Config, error) {
	raw, ok, err := db.GetSetting(ctx, SettingMCP)
	if err != nil {
		return Config{}, err
	}
	if !ok || strings.TrimSpace(raw) == "" {
		return Config{}, nil
	}
	return ParseConfig(raw)
}

// ParseConfig men-decode dan memvalidasi blob config.
func ParseConfig(raw string) (Config, error) {
	var c Config
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		return Config{}, fmt.Errorf("config MCP rusak: %w", err)
	}
	seen := map[string]bool{}
	for _, s := range c.Servers {
		if err := s.Validate(); err != nil {
			return Config{}, err
		}
		if seen[s.Name] {
			return Config{}, fmt.Errorf("server MCP duplikat: %q", s.Name)
		}
		seen[s.Name] = true
	}
	return c, nil
}

// EncodeConfig men-serialize config untuk disimpan.
func EncodeConfig(c Config) (string, error) {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return "", fmt.Errorf("serialize config MCP: %w", err)
	}
	return string(b), nil
}
