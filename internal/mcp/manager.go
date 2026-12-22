package mcp

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"

	"agent1337/internal/registry"
	"agent1337/internal/store"
)

// Manager adalah pemilik semua server MCP: config, subprocess, dan daftar
// tool yang ditawarkan ke model.
//
// Satu Manager per aplikasi, dipasang di gateway sebagai provider —
// gateway mengimpor interface, bukan package ini, supaya arah dependensi
// tetap runtime → gateway → registry.
type Manager struct {
	db  *store.DB
	log *slog.Logger

	mu      sync.Mutex
	cfg     Config
	servers map[string]*server
	// spill menampung hasil tool yang melampaui batas konteks: konten
	// penuh ditulis sebagai attachment workspace dan model diberi
	// referensi att:<id> — output besar tidak hilang, dia bisa
	// digrep/dibaca lewat file tools. Dipasang dari main (yang punya
	// workspace + db); nil = perilaku lama (truncate diam-diam).
	spill ResultSpill
	// urlOpener membuka URL otorisasi OAuth di browser sistem (dipasang
	// dari startup app yang punya wails context). Required untuk
	// OAuthConnect.
	urlOpener func(string)
	// emit mengirim event elicitation ke UI; elicitPending = form yang
	// sedang menunggu jawaban user (kunci: id elicitation).
	emit          Emitter
	elicitPending map[string]*pendingElicit
	// cache berisi manifest per server. Diisi saat Refresh; dibaca
	// Tools() yang dipanggil tiap giliran, jadi TIDAK boleh menyentuh
	// proses — hanya cache.
	cache map[string][]*registry.Tool
	// errs menyimpan error terakhir per server. Refresh sengaja tidak
	// menggagalkan refresh keseluruhan, jadi map inilah SATU-SATUNYA tempat
	// user bisa melihat server mana yang tidak bisa dihubungi.
	errs map[string]error
}

// ResultSpill menampung satu hasil oversize: konten penuh ditulis ke
// penyimpanan workspace dan ID attachment-nya dikembalikan untuk
// disisipkan ke tool result sebagai referensi att:<id>.
type ResultSpill func(server, tool string, content []byte) (attID string, path string, err error)

// SetResultSpill memasang penampung hasil oversize. Dipanggil sekali
// dari main setelah workspace siap; nil menonaktifkan spill.
func (m *Manager) SetResultSpill(fn ResultSpill) {
	m.mu.Lock()
	m.spill = fn
	m.mu.Unlock()
}

// SetURLOpener memasang pembuka browser untuk alur otorisasi OAuth
// (dipanggil dari startup app yang punya wails context).
func (m *Manager) SetURLOpener(fn func(string)) {
	m.mu.Lock()
	m.urlOpener = fn
	m.mu.Unlock()
}

// OAuthConnect menjalankan alur OAuth penuh untuk satu server remote:
// discovery → registrasi dinamis → buka browser (otorisasi + PKCE) →
// tunggu callback → tukar token → simpan → probe ulang daftar tool.
// Bisa memakan menit (user berinteraksi di browser) — batasnya ctx.
func (m *Manager) OAuthConnect(ctx context.Context, name string) error {
	flow, err := m.oauthBegin(ctx, name)
	if err != nil {
		return err
	}
	m.mu.Lock()
	opener := m.urlOpener
	m.mu.Unlock()
	if opener == nil {
		_ = flow.srv.Close()
		return fmt.Errorf("browser opener belum siap — coba lagi setelah app sepenuhnya menyala")
	}
	opener(flow.authorizeURL)
	return m.oauthComplete(ctx, flow)
}

// OAuthDisconnect memutus kredensial OAuth satu server: token dihapus
// dari settings dan memori — server kembali tanpa bearer.
func (m *Manager) OAuthDisconnect(name string) error {
	return m.deleteOAuthTokens(name)
}

// OAuthStatus melaporkan kondisi kredensial OAuth untuk badge panel.
func (m *Manager) OAuthStatus(ctx context.Context, name string) (connected bool, expiresAt int64) {
	tok, err := m.loadOAuthTokens(ctx, name)
	if err != nil || tok == nil || tok.AccessToken == "" {
		return false, 0
	}
	return true, tok.ExpiresAt
}

// New membuat manager dengan config kosong. Panggil Reload sebelum dipakai.
func New(db *store.DB, logger *slog.Logger) *Manager {
	if logger == nil {
		logger = slog.Default()
	}
	return &Manager{
		db:      db,
		log:     logger,
		servers: map[string]*server{},
		cache:   map[string][]*registry.Tool{},
		errs:    map[string]error{},
	}
}

// Reload membaca config terbaru dari settings, menutup server yang tidak
// lagi ada atau dinonaktifkan, lalu me-refresh daftar tool.
//
// Dipanggil saat startup dan setiap kali user mengubah config di Settings.
func (m *Manager) Reload(ctx context.Context) error {
	cfg, err := LoadConfig(ctx, m.db)
	if err != nil {
		return err
	}

	m.mu.Lock()
	m.cfg = cfg
	for name, s := range m.servers {
		cur, ok := cfg.Get(name)
		if !ok || !cur.Enabled || !sameProcessConfig(cur, s.cfg) {
			// Server yang hilang, dimatikan, atau dipindah ke proses lain
			// harus berhenti: subprocess yang dibiarkan hidup tanpa bisa
			// dipakai adalah kebocoran proses yang tidak terlihat.
			s.close()
			delete(m.servers, name)
			delete(m.cache, name)
			delete(m.errs, name)
		}
	}
	m.mu.Unlock()

	return m.Refresh(ctx)
}

// sameProcessConfig melapor apakah dua config menunjuk PROSES yang
// sama. Config yang berubah hanya di allowlist/risk/timeout tidak
// perlu mematikan sesi; perubahan command/args/env (stdio) atau URL
// dan transport (http/sse) berarti target lain — sesi lama harus
// ditutup.
func sameProcessConfig(a, b ServerConfig) bool {
	if a.TransportKind() == TransportHTTP || a.TransportKind() == TransportSSE {
		return a.Transport == b.Transport && a.URL == b.URL
	}
	return a.Command == b.Command &&
		slicesEqual(a.Args, b.Args) &&
		mapsEqual(a.Env, b.Env) &&
		a.Transport == b.Transport
}

func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// Refresh membangun daftar tool untuk semua server aktif.
//
// Server yang gagal connecting TIDAK menggagalkan seluruh refresh: satu
// server rusak tidak boleh membuat tool server lain hilang dari prompt.
// Kegagalan dicatat di m.errs dan dilaporkan lewat Status(). Error
// pertama dikembalikan HANYA untuk logger — pemanggil tidak boleh
// menganggap seluruh refresh gagal.
func (m *Manager) Refresh(ctx context.Context) error {
	m.mu.Lock()
	cfg := m.cfg
	m.mu.Unlock()

	for _, sc := range cfg.Servers {
		if !sc.Enabled {
			continue
		}
		tools, err := m.probe(ctx, sc)
		m.mu.Lock()
		if err != nil {
			m.log.Warn("mcp: server tidak bisa dibaca", "server", sc.Name, "err", RedactConfigText(err.Error(), sc))
			m.errs[sc.Name] = err
			delete(m.cache, sc.Name)
		} else {
			m.cache[sc.Name] = tools
			delete(m.errs, sc.Name)
		}
		m.mu.Unlock()
	}
	return nil
}

// probe me-spawn server, mengambil tools/list, lalu menyimpan sesinya untuk
// dipakai ulang. Sesi yang berhasil TIDAK ditutup di sini.
func (m *Manager) probe(ctx context.Context, sc ServerConfig) ([]*registry.Tool, error) {
	s, err := m.serverFor(sc)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLocked(ctx); err != nil {
		return nil, err
	}
	out := make([]*registry.Tool, 0, len(s.tools))
	for _, t := range s.tools {
		if !sc.AllowsTool(t.Name) {
			continue
		}
		out = append(out, s.manifest(t))
	}
	return out, nil
}

// serverFor mengembalikan (dan membuat bila perlu) handle server.
// Token OAuth dimuat dari settings tiap kali: refresh bisa menggantinya
// dari jalur lain, dan DB adalah sumber kebenarannya.
func (m *Manager) serverFor(sc ServerConfig) (*server, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	name := sc.Name
	tok, _ := m.loadOAuthTokens(context.Background(), name)
	refresh := func() error { return m.refreshTokens(context.Background(), name) }
	if s, ok := m.servers[name]; ok {
		s.cfg = sc
		s.spill = m.spill
		s.oauth = tok
		s.authRefresh = refresh
		s.mgr = m
		return s, nil
	}
	s := &server{cfg: sc, mgr: m, spill: m.spill, oauth: tok, authRefresh: refresh}
	m.servers[name] = s
	return s, nil
}

// Tools mengembalikan seluruh manifest MCP yang aktif, urut nama.
// Aman dipanggil dari jalur giliran: tidak menyentuh proses, hanya cache.
func (m *Manager) Tools() []*registry.Tool {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*registry.Tool
	for _, tools := range m.cache {
		out = append(out, tools...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Call menjalankan satu tool MCP. Parameter sudah tervalidasi gateway.
//
// Alur: pastikan proses hidup → cek allowlist → call dengan timeout keras.

// Invoke mengimplementasikan gateway.MCPProvider: nama metodenya
// sengaja dibedakan dari Call supaya iface gateway terbaca apa yang
// dia mau, dan supaya pemanggilan dari bridge/UI tetap memakai Call.
func (m *Manager) Invoke(ctx context.Context, toolName string, args map[string]any, convID string) (*registry.SummarySpec, []registry.ArtifactRef, error) {
	return m.callConv(ctx, toolName, args, convID)
}

// Call versi tanpa conversation (UI/test langsung) — elicitation tetap
// jalan, event-nya tanpa routing percakapan.
func (m *Manager) Call(ctx context.Context, toolName string, args map[string]any) (*registry.SummarySpec, []registry.ArtifactRef, error) {
	return m.callConv(ctx, toolName, args, "")
}

func (m *Manager) callConv(ctx context.Context, toolName string, args map[string]any, convID string) (*registry.SummarySpec, []registry.ArtifactRef, error) {
	serverName, tool, ok := SplitToolName(toolName)
	if !ok {
		return nil, nil, &MCPError{Kind: ErrBadName, Tool: toolName,
			Detail: fmt.Sprintf("nama tool MCP tidak valid: %q", toolName)}
	}

	m.mu.Lock()
	sc, found := m.cfg.Get(serverName)
	m.mu.Unlock()
	if !found || !sc.Enabled {
		return nil, nil, &MCPError{Kind: ErrServerDisabled, Server: serverName}
	}
	if !sc.AllowsTool(tool) {
		return nil, nil, &MCPError{Kind: ErrNotAllowed, Server: serverName, Tool: tool}
	}

	s, err := m.serverFor(sc)
	if err != nil {
		return nil, nil, err
	}
	if err := s.ensure(ctx); err != nil {
		return nil, nil, err
	}
	spec, err := s.call(ctx, tool, args, convID)
	if err != nil {
		return nil, nil, err
	}
	return spec, nil, nil
}

// Servers mengembalikan ringkasan config untuk UI. Slice hasilnya TIDAK
// pernah nil meski config kosong: Go men-serialize slice nil sebagai
// JSON null, dan frontend yang membaca .map(...) di atasnya akan
// crash — bug panel Settings yang kosong total (bukan pesan "tidak ada
// server") saat user belum mendaftarkan server apa pun.
func (m *Manager) Servers() []ServerConfig {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]ServerConfig, len(m.cfg.Servers))
	copy(out, m.cfg.Servers)
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ServerStatus adalah kondisi satu server untuk ditampilkan di Settings.
type ServerStatus struct {
	Name      string `json:"name"`
	Enabled   bool   `json:"enabled"`
	ToolCount int    `json:"tool_count"`
	// Err diisi hanya kalau server tidak bisa dihubungi saat refresh
	// terakhir. Server dengan Err != nil tidak menawarkan tool ke model.
	Err string `json:"error,omitempty"`
}

// Status melaporkan kondisi tiap server hasil refresh terakhir. Dipakai
// Settings supaya user tahu server mana yang tidak merespons, tanpa
// harus menggagalkan seluruh penyimpanan config.
func (m *Manager) Status() []ServerStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]ServerStatus, 0, len(m.cfg.Servers))
	for _, sc := range m.cfg.Servers {
		st := ServerStatus{Name: sc.Name, Enabled: sc.Enabled, ToolCount: len(m.cache[sc.Name])}
		if err := m.errs[sc.Name]; err != nil {
			st.Err = RedactConfigText(err.Error(), sc)
		}
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Test melakukan handshake + tools/list untuk satu server tanpa menyimpan
// sesinya — dipakai tombol "Test connection" di Settings. Hasilnya
// deskripsi tool apa adanya supaya user bisa menilai sebelum mengaktifkan.
func (m *Manager) Test(ctx context.Context, name string) ([]*registry.Tool, error) {
	m.mu.Lock()
	sc, found := m.cfg.Get(name)
	m.mu.Unlock()
	if !found {
		return nil, fmt.Errorf("server MCP %q tidak terdaftar", name)
	}

	s := &server{cfg: sc}
	if err := s.ensure(ctx); err != nil {
		return nil, err
	}
	defer s.close()
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*registry.Tool, 0, len(s.tools))
	for _, t := range s.tools {
		out = append(out, s.manifest(t))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Save memvalidasi config baru, menyimpannya, lalu reload.
//
// Error yang dikembalikan HANYA yang membuat config tidak tersimpan
// (validasi, duplikat, kegagalan tulis). Server yang gagal dihubungi
// tidak membatalkan penyimpanan — config-nya sudah benar, yang salah
// adalah server-nya, dan user harus bisa menyimpan lalu memperbaikinya
// lewat Status().
func (m *Manager) Save(ctx context.Context, cfg Config) error {
	seen := map[string]bool{}
	for _, s := range cfg.Servers {
		if err := s.Validate(); err != nil {
			return err
		}
		if seen[s.Name] {
			return fmt.Errorf("server MCP duplikat: %q", s.Name)
		}
		seen[s.Name] = true
	}
	raw, err := EncodeConfig(cfg)
	if err != nil {
		return err
	}
	if err := m.db.SetSetting(ctx, SettingMCP, raw); err != nil {
		return err
	}
	return m.Reload(ctx)
}

// Close mematikan semua subprocess. Dipanggil saat app keluar.
func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.servers {
		s.close()
	}
	m.servers = map[string]*server{}
	m.cache = map[string][]*registry.Tool{}
	m.errs = map[string]error{}
}

// String deskripsi singkat untuk log.
func (m *Manager) String() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return fmt.Sprintf("mcp.Manager{servers:%s}", strings.Join(m.cfg.Names(), ","))
}
