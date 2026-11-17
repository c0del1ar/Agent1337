package browser

// Katalog platform bug bounty + alur login/logout/status untuk UI
// (browser_binding.go). Login adalah AKSI USER: jendela browser headed
// dibuka di URL login (di browser yang SAMA dengan sesi agent — cookie
// tinggal di profil keluarga itu), user mengetik kredensialnya sendiri —
// aplikasi tidak pernah melihat/menyimpan kredensial platform. Semua
// operasi di sini lewat driver seam: bekerja sama baik di keluarga
// chromium (CDP) maupun firefox (BiDi).

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Platform satu platform bug bounty yang dikenal app. Daftar ini DATA —
// nambah platform cukup tambah entri (binding/UI mengalir otomatis).
type Platform struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	BaseURL  string `json:"baseUrl"`
	LoginURL string `json:"loginUrl"`
	// ProbeURL halaman untuk cek status login; ProbeLoggedIn substring
	// yang ada SAAT login, ProbeLoggedOut substring saat TIDAK login.
	ProbeURL       string `json:"probeUrl"`
	ProbeLoggedIn  string `json:"probeLoggedIn"`
	ProbeLoggedOut string `json:"probeLoggedOut"`
}

// Platforms katalog bawaan. Probe pakai halaman ringan, best-effort:
// bisa "unknown" (network, perubahan UI platform) tanpa membuat login
// gagal — status hanya indikator UI.
var Platforms = []Platform{
	{
		ID:             "bugcrowd",
		Name:           "Bugcrowd",
		BaseURL:        "https://bugcrowd.com",
		LoginURL:       "https://bugcrowd.com/user/sign_in",
		ProbeURL:       "https://bugcrowd.com/dashboard",
		ProbeLoggedIn:  "Dashboard",
		ProbeLoggedOut: "sign_in",
	},
	{
		ID:             "hackerone",
		Name:           "HackerOne",
		BaseURL:        "https://hackerone.com",
		LoginURL:       "https://hackerone.com/users/sign_in",
		ProbeURL:       "https://hackerone.com/settings",
		ProbeLoggedIn:  "Account settings",
		ProbeLoggedOut: "sign_in",
	},
	{
		// Best-effort: probe markers bisa bergeser mengikuti UI platform —
		// status unknown bukan kegagalan.
		ID:             "intigriti",
		Name:           "Intigriti",
		BaseURL:        "https://app.intigriti.com",
		LoginURL:       "https://app.intigriti.com/auth/login",
		ProbeURL:       "https://app.intigriti.com/researcher",
		ProbeLoggedIn:  "submissions",
		ProbeLoggedOut: "login",
	},
	{
		ID:             "yeswehack",
		Name:           "YesWeHack",
		BaseURL:        "https://app.yeswehack.com",
		LoginURL:       "https://app.yeswehack.com/login",
		ProbeURL:       "https://app.yeswehack.com/account",
		ProbeLoggedIn:  "program",
		ProbeLoggedOut: "login",
	},
}

// PlatformByID cari katalog by id.
func PlatformByID(id string) (Platform, bool) {
	for _, p := range Platforms {
		if p.ID == id {
			return p, true
		}
	}
	return Platform{}, false
}

// ---- status ---------------------------------------------------------------

// StatusInfo status satu platform untuk UI.
type StatusInfo struct {
	Platform Platform `json:"platform"`
	// Status: "logged_in" | "logged_out" | "unknown".
	Status string `json:"status"`
	// Detail pesan singkat saat unknown (mis. halaman probe gagal).
	Detail string `json:"detail,omitempty"`
}

// DetectedBrowser mirror Detected untuk UI — plus flag aktif.
type DetectedBrowser struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Family Family `json:"family"`
	Active bool   `json:"active"`
}

// StatusInfoAll ringkasan lengkap untuk binding BrowserStatus.
type StatusInfoAll struct {
	ProfileRoot string `json:"profileRoot"`
	// Active browser yang dipakai sesi agent saat ini (path) — kosong
	// bila belum pernah diluncurkan; Family keluarganya.
	Active    string            `json:"active,omitempty"`
	Family    Family            `json:"family,omitempty"`
	Headless  bool              `json:"headless"`
	Running   bool              `json:"running"`
	Detected  []DetectedBrowser `json:"detected"`
	Platforms []StatusInfo      `json:"platforms"`
}

// Status kumpulkan browser terdeteksi + status tiap platform dengan
// probe halaman ringan. Probe best-effort: "unknown" bukan kegagalan.
func (m *Manager) Status(ctx context.Context) StatusInfoAll {
	headless := m.settingBool(ctx, SettingHeadless, false)
	out := StatusInfoAll{
		ProfileRoot: m.opts.ProfileRoot,
		Headless:    headless,
		Detected:    []DetectedBrowser{},
	}

	m.mu.Lock()
	if m.drv != nil {
		out.Running = true
		out.Active = m.drv.Binary()
		out.Family = m.drv.Family()
	}
	m.mu.Unlock()

	// Deteksi: selalu tampilkan daftar; kalau browser berjalan, tandai
	// yang aktif. Kalau belum berjalan, coba proyeksikan pilihan auto —
	// TANPA meluncurkan apa pun (probe jangan memicu relaunch).
	detected := Detect()
	if !out.Running {
		if det, err := m.selectBrowser(ctx); err == nil {
			out.Active = det.Path
			out.Family = det.Family
		}
	}
	for _, d := range detected {
		out.Detected = append(out.Detected, DetectedBrowser{
			Name: d.Name, Path: d.Path, Family: d.Family, Active: d.Path == out.Active,
		})
	}

	for _, p := range Platforms {
		st, detail := m.probePlatform(ctx, p, headless)
		out.Platforms = append(out.Platforms, StatusInfo{Platform: p, Status: st, Detail: detail})
	}
	// Probe bila browser belum hidup bisa meluncurkannya (setting
	// headless) — tutup lagi bila tidak ada sesi/jendela login tersisa.
	m.closeBrowserIfIdle()
	return out
}

// probePlatform navigasikan tab probe ke ProbeURL dan cari penanda.
// Browser yang SUDAH berjalan dipakai apa adanya (mode apa pun); yang
// belum berjalan hanya diprobe bila setting headless — jangan memunculkan
// jendela diam-diam demi indikator UI.
func (m *Manager) probePlatform(ctx context.Context, p Platform, headless bool) (string, string) {
	m.mu.Lock()
	running := m.drv != nil
	m.mu.Unlock()

	if !running && !headless {
		return "unknown", "belum pernah diluncurkan — klik Login untuk masuk"
	}

	s, err := m.probeTab(ctx, p)
	if s != "" || err != nil {
		return s, errDetail(err)
	}
	return "unknown", "penanda login tidak ditemukan"
}

func errDetail(err error) string {
	if err != nil {
		return err.Error()
	}
	return ""
}

// probeTab buka tab probe, navigasi, eval penanda, tutup tab. Selalu
// best-effort: error → status unknown dengan detail.
func (m *Manager) probeTab(ctx context.Context, p Platform) (string, error) {
	drv, err := m.ensureBrowser(ctx, m.settingBool(ctx, SettingHeadless, false))
	if err != nil {
		return "unknown", fmt.Errorf("browser: %w", err)
	}
	tab, err := drv.NewTab(ctx)
	if err != nil {
		return "unknown", fmt.Errorf("tab probe: %w", err)
	}
	defer func() { _ = tab.Close(ctx) }()

	if _, err := tab.Navigate(ctx, p.ProbeURL, actionTimeout); err != nil {
		return "unknown", fmt.Errorf("probe %s: %w", p.ID, err)
	}

	raw, err := tab.EvalJS(ctx, `() => document.body ? document.body.innerText.slice(0, 5000) : ''`)
	if err != nil {
		return "unknown", fmt.Errorf("eval probe %s: %w", p.ID, err)
	}
	var body string
	if err := decodeJSON(raw, &body); err != nil {
		return "unknown", fmt.Errorf("parse probe %s: %w", p.ID, err)
	}
	body = strings.ToLower(body)
	switch {
	case p.ProbeLoggedIn != "" && strings.Contains(body, strings.ToLower(p.ProbeLoggedIn)):
		return "logged_in", nil
	case p.ProbeLoggedOut != "" && strings.Contains(body, strings.ToLower(p.ProbeLoggedOut)):
		return "logged_out", nil
	default:
		return "", nil
	}
}

// ---- login / logout -------------------------------------------------------

// LoginStart buka jendela login headed untuk platform — DI BROWSER YANG
// SAMA dengan sesi agent (satu proses, lock profil dir). Browser yang
// sedang berjalan headless akan DIRELAUNCH headed (sesi agent mati jujur
// dengan alasan) — login butuh mata user. Tab login dilacak terpisah dari
// sesi agent; LoginDone yang menutupnya.
func (m *Manager) LoginStart(ctx context.Context, platformID string) (Platform, error) {
	p, ok := PlatformByID(platformID)
	if !ok {
		return Platform{}, fmt.Errorf("platform tidak dikenal: %q", platformID)
	}
	drv, err := m.ensureBrowser(ctx, false) // headed
	if err != nil {
		return p, err
	}
	m.mu.Lock()
	if old, ok := m.loginTabs[p.ID]; ok {
		_ = old.Close(ctx)
	}
	m.mu.Unlock()
	tab, err := drv.NewTab(ctx)
	if err != nil {
		return p, fmt.Errorf("membuka jendela login: %w", err)
	}
	if _, err := tab.Navigate(ctx, p.LoginURL, navTimeoutDef*time.Millisecond); err != nil {
		_ = tab.Close(ctx)
		return p, fmt.Errorf("navigasi login %s: %w", p.Name, err)
	}
	m.mu.Lock()
	m.loginTabs[p.ID] = tab
	m.mu.Unlock()
	m.log.Info("browser: jendela login dibuka", "platform", p.ID, "family", string(drv.Family()))
	return p, nil
}

// LoginDone tutup jendela login platform (user sudah selesai — cookie
// tinggal di profil keluarga browser aktif). Tidak memvalidasi hasil
// login: probe Status yang memberi indikasi.
func (m *Manager) LoginDone(ctx context.Context, platformID string) error {
	p, ok := PlatformByID(platformID)
	if !ok {
		return fmt.Errorf("platform tidak dikenal: %q", platformID)
	}
	m.mu.Lock()
	tab, ok := m.loginTabs[p.ID]
	if ok {
		delete(m.loginTabs, p.ID)
	}
	m.mu.Unlock()
	if !ok {
		return fmt.Errorf("tidak ada jendela login %s yang terbuka", p.Name)
	}
	_ = tab.Close(ctx)
	m.closeBrowserIfIdle()
	m.log.Info("browser: jendela login ditutup", "platform", p.ID)
	return nil
}

// Logout hapus cookie platform dari profil persisten + tutup sesi agent
// yang mungkin memegang halaman platform. Hanya cookie domain platform
// itu yang dihapus — login platform lain tidak tersentuh.
func (m *Manager) Logout(ctx context.Context, platformID string) error {
	p, ok := PlatformByID(platformID)
	if !ok {
		return fmt.Errorf("platform tidak dikenal: %q", platformID)
	}
	m.mu.Lock()
	drv := m.drv
	m.mu.Unlock()
	if drv == nil {
		return fmt.Errorf("browser tidak berjalan — tidak ada cookie untuk dihapus")
	}

	// Tutup dulu semua sesi agent: tab yang membuka halaman platform bisa
	// memunculkan cookie lagi setelah clear.
	m.mu.Lock()
	for id, s := range m.sessions {
		_ = s.tab.Close(ctx)
		delete(m.sessions, id)
	}
	m.mu.Unlock()

	if err := drv.ClearCookies(ctx, hostOf(p.BaseURL)); err != nil {
		return err
	}
	m.log.Info("browser: cookie platform dihapus", "platform", p.ID)
	return nil
}

// hostOf "https://bugcrowd.com" → "bugcrowd.com".
func hostOf(baseURL string) string {
	return strings.TrimPrefix(strings.TrimPrefix(baseURL, "https://"), "http://")
}
