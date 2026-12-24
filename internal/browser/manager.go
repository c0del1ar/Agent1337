package browser

// Session manager browser milik aplikasi (ADR 0004, driver ganda ADR
// 0003): SATU browser milik app dengan profil PERSISTEN per keluarga —
// login platform bug bounty (Bugcrowd, HackerOne, dst.) dilakukan sekali
// lewat jendela login user, cookie tetap di disk, dan tool browser_*
// mengoperasikan sesi itu untuk membaca engagement dan mengirim laporan.
//
// Ini PENGEcualian statefulness kedua yang disengaja (pola listener
// registry, DESIGN/TOOLS.md §8/§9):
//   - Sesi (tab + peta ref) memory-only dengan idle TTL — restart app
//     menghapusnya, dan task/panggilan setelahnya gagal JUJUR dengan
//     "panggil browser_open dulu", tidak pernah mengarang keadaan.
//   - Login TIDAK hilang saat restart: profil dir persisten (0700)
//     adalah milik user, bukan state proses. Profil PER KELUARGA
//     (chromium/ firefox/ — format cookie kedua keluarga berbeda).
//   - SATU proses browser per app (lock profil dir): jendela login dan
//     tab sesi berbagi browser yang sama. Ganti keluarga/mode headless
//     berarti relaunch — semua sesi mati dengan pesan jujur.
//   - Nilai cookie TIDAK PERNAH dibaca/di-log/di-audit di sini; isi
//     halaman hanya keluar lewat snapshot ter-bound (untrusted input).

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"agent1337/internal/registry"
)

// Keys settings (nilai mentah JSON — dibaca lewat SettingsFn supaya
// paket ini tidak impor store, pola sama dengan MCP spill).
const (
	SettingHeadless    = "browser.headless"
	SettingIdleTimeout = "browser.idle_timeout_min"
	// SettingBinary pilih browser agent: "auto" (default — default OS,
	// lalu keluarga chromium, lalu firefox) atau path absolut binary
	// yang terdeteksi (Detected.Path dari Status). ADR 0005.
	SettingBinary = "browser.binary"
)

// Batas struktural manager.
const (
	idleTTLDefault = 15 * time.Minute
	idleTTLMax     = 2 * time.Hour
	reapInterval   = 30 * time.Second
	actionTimeout  = 8 * time.Second
	// Stabilitas pasca-aksi: dua screenshot berturut mirip ≥ similarity.
	settleSample  = 300 * time.Millisecond
	settleSim     = 0.9
	settleTimeout = 3 * time.Second
)

// refAttr atribut yang disuntikkan snapshot ke elemen — locator
// eksplisit yang tidak menebak selector (pola ref control-browser).
const refAttr = "data-a1337-ref"

// Options konstruksi manager. SettingsFn wajib; lihat New.
type Options struct {
	// ProfileRoot folder induk profil browser persisten (cookies login
	// user). Manager memakai sub-diri PER KELUARGA: <root>/chromium/,
	// <root>/firefox/ — format cookie kedua keluarga berbeda. Dibuat
	// 0700 saat browser pertama diluncurkan.
	ProfileRoot string
	Logger      *slog.Logger
	// SettingsFn membaca nilai mentah settings by key ("" bila tiada).
	// Di-inject dari main.go supaya paket ini bebas store.
	SettingsFn func(ctx context.Context, key string) (string, bool)
}

// Manager implementasi registry.BrowserManager + permukaan UI login
// (Status/LoginStart/LoginDone/Logout) yang dipakai browser_binding.go.
type Manager struct {
	opts Options
	log  *slog.Logger

	mu          sync.Mutex
	drv         driver // browser proses aktif (nil = mati)
	drvHeadless bool   // mode browser aktif saat ini
	sessions    map[string]*session
	loginTabs   map[string]tabHandle // platform id → tab jendela login

	// Private/Ephemeral: proses browser terpisah dengan profil dir
	// sementara — cookies/login user tidak pernah bernoda ke sesi private
	// dan seluruh jejak profil hilang saat sesi private terakhir tutup.
	privateDrv        driver
	privateHeadless   bool
	privateProfileDir string

	reaperStop chan struct{}
	reaperOnce sync.Once

	// now jam yang bisa ditukar test.
	now func() time.Time
}

// session satu percakapan: SATU tab + peta ref snapshot terakhir.
type session struct {
	convID  string
	tab     tabHandle
	private bool

	mu       sync.Mutex
	refs     map[string]string // ref → deskripsi elemen (pesan error/stale)
	lastUsed time.Time
	alert    string // pesan dialog JS terakhir (alert/confirm/prompt)

	// auth profile sesi (ADR 0004/§9): di-resolve gateway dari param
	// auth_profile — HANYA kind cookie (header name "Cookie"). Nilai
	// tidak pernah di-log; cookies dipasang per-host saat navigasi,
	// host platform bug bounty dikecualikan agar login window yang
	// diisi user tidak tertimpa.
	auth *registry.AuthHeader
}

var _ registry.BrowserManager = (*Manager)(nil)

// New membangun manager dan menyalakan reaper idle. Shutdown() wajib
// dipanggil saat app keluar supaya proses browser ikut mati.
func New(opts Options) *Manager {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.SettingsFn == nil {
		opts.SettingsFn = func(context.Context, string) (string, bool) { return "", false }
	}
	m := &Manager{
		opts:       opts,
		log:        opts.Logger,
		sessions:   map[string]*session{},
		loginTabs:  map[string]tabHandle{},
		reaperStop: make(chan struct{}),
		now:        time.Now,
	}
	go m.reapLoop()
	return m
}

// Shutdown menutup seluruh tab sesi + jendela login + proses browser.
// Dipanggil dari OnShutdown Wails.
func (m *Manager) Shutdown() {
	m.reaperOnce.Do(func() { close(m.reaperStop) })
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closeBrowserLocked("app shutdown")
}

// profileDirFor sub-diri profil per keluarga.
func (m *Manager) profileDirFor(f Family) string {
	return filepath.Join(m.opts.ProfileRoot, string(f))
}

// ---- lifecycle browser -------------------------------------------------

// ensureBrowser mengembalikan driver aktif, meluncurkan bila perlu.
// Pemilihan binary ikut setting browser.binary (auto → default OS →
// urutan keluarga, ADR 0005). Bila mode headless minta beda dari yang
// berjalan, relaunch: semua sesi ditutup dengan alasan jelas (kebijakan
// §9 — jujur, bukan diam).
func (m *Manager) ensureBrowser(ctx context.Context, headless bool) (driver, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.drv != nil {
		if m.drvHeadless == headless {
			return m.drv, nil
		}
		m.closePersistentLocked("headless mode changed (relaunch)")
	}
	det, err := m.selectBrowser(ctx)
	if err != nil {
		return nil, err
	}
	profileDir := m.profileDirFor(det.Family)
	var drv driver
	switch det.Family {
	case FamilyFirefox:
		drv, err = newBIDIDriver(det.Path, headless, profileDir, m.log)
	case FamilyChromium, "":
		drv, err = newCDPDriver(det.Path, headless, profileDir, m.log)
	}
	if err != nil {
		return nil, err
	}
	m.drv = drv
	m.drvHeadless = headless
	return drv, nil
}

// closeBrowserLocked menutup seluruh sesi + login tab + proses browser
// (termasuk proses private + profil temp-nya). m.mu HARUS terkunci.
func (m *Manager) closeBrowserLocked(reason string) {
	m.closePersistentLocked(reason)
	m.closePrivateLocked(reason)
}

// closePersistentLocked menutup sesi non-private + login tab + proses
// browser persisten saja (proses private tidak disentuh). m.mu HARUS terkunci.
func (m *Manager) closePersistentLocked(reason string) {
	for id, s := range m.sessions {
		if s.private {
			continue
		}
		_ = s.tab.Close(context.Background())
		delete(m.sessions, id)
	}
	for id, t := range m.loginTabs {
		_ = t.Close(context.Background())
		delete(m.loginTabs, id)
	}
	if m.drv != nil {
		m.drv.Close(reason)
		m.drv = nil
	}
}

// closePrivateLocked menutup proses browser private + sesi private yang
// tersisa, lalu menghapus folder profil sementara. m.mu HARUS terkunci.
func (m *Manager) closePrivateLocked(reason string) {
	closed := false
	for id, s := range m.sessions {
		if s.private {
			_ = s.tab.Close(context.Background())
			delete(m.sessions, id)
			closed = true
		}
	}
	if m.privateDrv != nil {
		m.privateDrv.Close(reason)
		m.privateDrv = nil
		closed = true
	}
	if m.privateProfileDir != "" {
		_ = os.RemoveAll(m.privateProfileDir)
		m.privateProfileDir = ""
		closed = true
	}
	if closed {
		m.log.Info("browser: private browser closed", "reason", reason)
	}
}

// closeBrowserIfIdle menutup browser bila tidak ada sesi maupun login tab,
// dan menutup proses private bila tidak ada sesi private tersisa.
func (m *Manager) closeBrowserIfIdle() {
	m.mu.Lock()
	defer m.mu.Unlock()
	hasPrivate, hasPersistent := false, len(m.loginTabs) > 0
	for _, s := range m.sessions {
		if s.private {
			hasPrivate = true
		} else {
			hasPersistent = true
		}
	}
	if m.privateDrv != nil && !hasPrivate {
		m.closePrivateLocked("no active private sessions")
	}
	if m.drv != nil && !hasPersistent {
		m.closePersistentLocked("no active sessions")
	}
}

// ensurePrivateBrowser mengembalikan driver browser private, meluncurkan
// proses terpisah dengan profil dir sementara bila perlu. m.mu HARUS
// terkunci saat keluar dari helper internal ini (dipanggil dengan lock).
func (m *Manager) ensurePrivateBrowserLocked(ctx context.Context, headless bool) (driver, error) {
	if m.privateDrv != nil {
		if m.privateHeadless == headless {
			return m.privateDrv, nil
		}
		m.closePrivateLocked("private headless mode changed (relaunch)")
	}
	det, err := m.selectBrowser(ctx)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "agent1337-browser-private-")
	if err != nil {
		return nil, fmt.Errorf("browser: private profile dir: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	var drv driver
	switch det.Family {
	case FamilyFirefox:
		drv, err = newBIDIDriver(det.Path, headless, dir, m.log)
	case FamilyChromium, "":
		drv, err = newCDPDriver(det.Path, headless, dir, m.log)
	}
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	m.privateDrv = drv
	m.privateHeadless = headless
	m.privateProfileDir = dir
	m.log.Info("browser: private browser launched", "headless", headless, "family", string(det.Family))
	return drv, nil
}

// ---- sesi ---------------------------------------------------------------

// getSession mengembalikan sesi percakapan (touch lastUsed). Error jujur
// bila sesi mati (idle/restart/relaunch) — pemanggil harus browser_open.
func (m *Manager) getSession(convID string) (*session, error) {
	m.mu.Lock()
	s, ok := m.sessions[convID]
	m.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("browser session does not exist (closed by idle timeout/restart/relaunch) — call browser_open first")
	}
	s.mu.Lock()
	s.lastUsed = m.now()
	s.mu.Unlock()
	return s, nil
}

// dialogWatch pasang langganan dialog untuk tab sesi via driver: teks
// alert/confirm/prompt dicatat, dialog ditutup otomatis (dismiss) supaya
// JS halaman tidak memblokir aksi berikutnya.
func (m *Manager) dialogWatch(s *session) {
	s.tab.WatchPrompts(func(msg string) {
		s.mu.Lock()
		s.alert = msg
		s.mu.Unlock()
	})
}

// pageInfoOf info tab: URL + title via driver.
func pageInfoOf(s *session) registry.BrowserPageInfo {
	url, title, err := s.tab.URLTitle(context.Background())
	if err != nil || url == "" {
		return registry.BrowserPageInfo{URL: "about:blank"}
	}
	return registry.BrowserPageInfo{URL: url, Title: title}
}

// ---- settings -----------------------------------------------------------

// settingStr menurunkan nilai settings mentah (JSON) ke string polos:
// `"true"` (quoted) → true, `true` (bool JSON) → true.
func settingStr(raw string) string {
	var s string
	if err := json.Unmarshal([]byte(raw), &s); err == nil {
		return s
	}
	return raw
}

func (m *Manager) settingBool(ctx context.Context, key string, def bool) bool {
	raw, ok := m.opts.SettingsFn(ctx, key)
	if !ok || raw == "" {
		return def
	}
	b, err := strconv.ParseBool(strings.TrimSpace(settingStr(raw)))
	if err != nil {
		return def
	}
	return b
}

func (m *Manager) idleTTL(ctx context.Context) time.Duration {
	raw, ok := m.opts.SettingsFn(ctx, SettingIdleTimeout)
	if !ok || raw == "" {
		return idleTTLDefault
	}
	n, err := strconv.Atoi(strings.TrimSpace(settingStr(raw)))
	if err != nil || n <= 0 {
		return idleTTLDefault
	}
	d := time.Duration(n) * time.Minute
	if d > idleTTLMax {
		return idleTTLMax
	}
	return d
}

// ---- reaper --------------------------------------------------------------

func (m *Manager) reapLoop() {
	ticker := time.NewTicker(reapInterval)
	defer ticker.Stop()
	for {
		select {
		case <-m.reaperStop:
			return
		case <-ticker.C:
		}
		m.reapOnce()
	}
}

// reapOnce menutup sesi yang melewati idle TTL (setting dibaca tiap siklus
// agar perubahan setting langsung berlaku), lalu menutup browser bila
// tidak ada yang tersisa.
func (m *Manager) reapOnce() {
	ctx := context.Background()
	ttl := m.idleTTL(ctx)
	cut := m.now().Add(-ttl)

	m.mu.Lock()
	var expired []string
	for id, s := range m.sessions {
		s.mu.Lock()
		idle := s.lastUsed.Before(cut)
		s.mu.Unlock()
		if idle {
			expired = append(expired, id)
		}
	}
	for _, id := range expired {
		if s, ok := m.sessions[id]; ok {
			_ = s.tab.Close(context.Background())
			delete(m.sessions, id)
		}
	}
	m.mu.Unlock()
	if len(expired) > 0 {
		m.log.Info("browser: idle sessions closed", "count", len(expired), "ttl", ttl.String())
		m.closeBrowserIfIdle()
	}
}
