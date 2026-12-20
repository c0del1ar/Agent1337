package browser

// Operasi sesi: open/navigate/click/type/screenshot/close — lapisan tipis
// di atas driver seam di atas kontrak registry.BrowserManager. Semua path
// di sini mematuhi aturan §9: ref mati = error jujur "snapshot ulang",
// bukan menebak locator; setiap aksi satu observasi murah (URL/title) —
// detail konten hanya lewat Snapshot. Logika khusus protokol (trusted
// input, dialog, cookie) hidup di driver, bukan di sini.

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"agent1337/internal/registry"
)

const (
	navTimeoutMin = 1000
	navTimeoutMax = 30000
	navTimeoutDef = 15000
	echoTextMax   = 200
)

// refRe format ref yang sah — nilai ref masuk selector CSS, jadi
// karakter lain ditolak (bukan di-escape).
var refRe = regexp.MustCompile(`^e[1-9][0-9]*$`)

// isPlatformHost host dari katalog platform (login window) — cookie
// auth profile TIDAK dipasang di sana supaya sesi login user yang
// mengisi jendela login tidak tertimpa cookie target.
func isPlatformHost(host string) bool {
	for _, p := range Platforms {
		if strings.EqualFold(host, hostOf(p.BaseURL)) {
			return true
		}
	}
	return false
}

// parseCookieHeader "a=1; b=2" → pasangan [name, value]. Nilai boleh
// mengandung '=' (base64 padding) — split pada '=' PERTAMA saja.
func parseCookieHeader(v string) [][2]string {
	var out [][2]string
	for _, part := range strings.Split(v, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		eq := strings.Index(part, "=")
		if eq <= 0 {
			continue
		}
		name := strings.TrimSpace(part[:eq])
		val := strings.TrimSpace(part[eq+1:])
		if name == "" {
			continue
		}
		out = append(out, [2]string{name, val})
	}
	return out
}

// Open membuka (atau memakai ulang) sesi percakapan. Idempoten: sesi
// sudah ada → dipakai ulang (Reused), tidak menumpuk tab. URL awal
// opsional; browser diluncurkan headless mengikuti setting browser.headless
// kecuali HeadlessOverride diisi (relaunch — sesi lain mati jujur).
//
// opts.Auth (di-resolve gateway dari param auth_profile — nilai tidak
// pernah param model) mengikat profil sesi ke percakapan: hanya kind
// cookie yang didukung browser; bearer/header ditolak jujur (pakai
// login window). Cookies dipasang per-host saat navigasi (§9).
func (m *Manager) Open(ctx context.Context, convID string, opts registry.BrowserOpenOpts) (registry.BrowserPageInfo, error) {
	headless := m.settingBool(ctx, SettingHeadless, false)
	if opts.HeadlessOverride != nil {
		headless = *opts.HeadlessOverride
	}

	var auth *registry.AuthHeader
	if opts.Auth != nil {
		if opts.Auth.Name != "Cookie" {
			return registry.BrowserPageInfo{}, fmt.Errorf(
				"auth profile %s cannot be used in the browser (cookie kind only) — for platform sessions, log in via Settings → Platform sessions",
				strings.ToLower(opts.Auth.Name),
			)
		}
		if len(parseCookieHeader(opts.Auth.Value)) == 0 {
			return registry.BrowserPageInfo{}, fmt.Errorf("auth profile cookie is empty/invalid — provide a full Cookie header (name=value; …)")
		}
		auth = opts.Auth
	}

	m.mu.Lock()
	if s, ok := m.sessions[convID]; ok && s.private == opts.Private {
		var drvReady, headlessMatch bool
		if opts.Private {
			drvReady = m.privateDrv != nil
			headlessMatch = m.privateHeadless == headless
		} else {
			drvReady = m.drv != nil
			headlessMatch = m.drvHeadless == headless
		}
		if drvReady && headlessMatch {
			s.mu.Lock()
			s.lastUsed = m.now()
			// Re-bind auth: open ulang dengan profil lain menggantikan yang
			// lama; open tanpa auth TIDAK melepas profil yang sudah terikat.
			if auth != nil {
				s.auth = auth
			}
			s.mu.Unlock()
			m.mu.Unlock()
			if opts.URL != "" {
				return m.Navigate(ctx, convID, opts.URL, navTimeoutDef)
			}
			return pageInfoOf(s), nil
		}
	}
	m.mu.Unlock()

	var drv driver
	var err error
	if opts.Private {
		m.mu.Lock()
		drv, err = m.ensurePrivateBrowserLocked(ctx, headless)
		m.mu.Unlock()
	} else {
		drv, err = m.ensureBrowser(ctx, headless)
	}
	if err != nil {
		return registry.BrowserPageInfo{}, err
	}
	// Sesi lama percakapan yang sama (bila ada) ditutup — satu tab per conv.
	m.mu.Lock()
	if old, ok := m.sessions[convID]; ok {
		_ = old.tab.Close(context.Background())
		delete(m.sessions, convID)
	}
	m.mu.Unlock()

	tab, err := drv.NewTab(ctx)
	if err != nil {
		return registry.BrowserPageInfo{}, err
	}
	s := &session{convID: convID, tab: tab, private: opts.Private, refs: map[string]string{}, lastUsed: m.now(), auth: auth}
	m.dialogWatch(s)
	m.mu.Lock()
	m.sessions[convID] = s
	m.mu.Unlock()
	if auth != nil {
		m.log.Info("browser: session bound to auth profile (cookie)", "conv", convID)
	}
	m.log.Info("browser: session opened", "conv", convID, "headless", headless, "private", opts.Private, "family", string(drv.Family()))

	if opts.URL != "" {
		return m.Navigate(ctx, convID, opts.URL, navTimeoutDef)
	}
	return pageInfoOf(s), nil
}

// applyAuthCookies pasang cookies auth profile untuk host URL tujuan
// sebelum navigasi. Host platform (login window) dikecualikan. Nilai
// cookie tidak pernah masuk log maupun pesan error.
func (s *session) applyAuthCookies(ctx context.Context, targetURL string) error {
	s.mu.Lock()
	auth := s.auth
	s.mu.Unlock()
	if auth == nil {
		return nil
	}
	u, err := url.Parse(targetURL)
	if err != nil || u.Hostname() == "" {
		return nil // about:blank dan sejenisnya — tidak ada yang dipasang
	}
	if isPlatformHost(u.Hostname()) {
		return nil
	}
	pairs := parseCookieHeader(auth.Value)
	if len(pairs) == 0 {
		return nil
	}
	return s.tab.ApplyCookies(ctx, targetURL, pairs)
}

// Navigate pindah halaman pada tab sesi. Skema http/https saja (about:blank
// diizinkan); file:/javascript:/data: ditolak. Ref snapshot lama mati.
func (m *Manager) Navigate(ctx context.Context, convID, rawURL string, timeoutMS int) (registry.BrowserPageInfo, error) {
	s, err := m.getSession(convID)
	if err != nil {
		return registry.BrowserPageInfo{}, err
	}
	u, err := normalizeNavURL(rawURL)
	if err != nil {
		return registry.BrowserPageInfo{}, err
	}
	t := clampTimeout(timeoutMS, navTimeoutMin, navTimeoutMax, navTimeoutDef)
	// Auth profile (kind cookie) dipasang SEBELUM navigasi supaya request
	// pertama sudah terautentikasi.
	if err := s.applyAuthCookies(ctx, u); err != nil {
		return registry.BrowserPageInfo{}, err
	}
	finalURL, err := s.tab.Navigate(ctx, u, time.Duration(t)*time.Millisecond)
	if err != nil {
		return registry.BrowserPageInfo{}, err
	}

	s.clearRefs()
	info := registry.BrowserPageInfo{URL: finalURL}
	if _, title, terr := s.tab.URLTitle(ctx); terr == nil {
		info.Title = title
	}
	info.Redirected = !sameURL(info.URL, u)
	return info, nil
}

// Click klik elemen berdasarkan ref snapshot terakhir. Ref tidak dikenal
// atau DOM berubah → error jujur (model snapshot ulang).
func (m *Manager) Click(ctx context.Context, convID, ref string) (registry.BrowserActionResult, error) {
	s, err := m.getSession(convID)
	if err != nil {
		return registry.BrowserActionResult{}, err
	}
	desc, err := s.resolveRef(ref)
	if err != nil {
		return registry.BrowserActionResult{}, err
	}
	if err := s.ensureRefAlive(ctx, ref); err != nil {
		return registry.BrowserActionResult{}, staleErr(ref, desc, err)
	}
	pre := pageInfoOf(s)
	if err := s.tab.Click(ctx, ref); err != nil {
		return registry.BrowserActionResult{}, staleErr(ref, desc, err)
	}

	res := registry.BrowserActionResult{BrowserPageInfo: pageInfoOf(s)}
	res.Redirected = !sameURL(res.URL, pre.URL)
	res.Alert = s.takeAlert()
	if res.Redirected {
		s.clearRefs()
	}
	return res, nil
}

// Type isikan teks ke elemen (ref) dan opsional Enter (submit form).
// Semantik input (trusted keystroke vs value-set+dispatch) ditangani
// driver per keluarga; hasilnya sama: form React/Vue menerima nilai.
func (m *Manager) Type(ctx context.Context, convID, ref, text string, pressEnter bool) (registry.BrowserActionResult, error) {
	s, err := m.getSession(convID)
	if err != nil {
		return registry.BrowserActionResult{}, err
	}
	desc, err := s.resolveRef(ref)
	if err != nil {
		return registry.BrowserActionResult{}, err
	}
	if err := s.ensureRefAlive(ctx, ref); err != nil {
		return registry.BrowserActionResult{}, staleErr(ref, desc, err)
	}
	if tag, terr := tagNameOf(s.tab, ctx, ref); terr == nil && tag == "select" {
		return registry.BrowserActionResult{}, fmt.Errorf("element %s is a <select> — use browser_click and pick an option (direct set not supported yet)", desc)
	}
	if err := s.tab.Type(ctx, ref, text, pressEnter); err != nil {
		return registry.BrowserActionResult{}, fmt.Errorf("type into %s: %w", desc, err)
	}
	res := registry.BrowserActionResult{
		BrowserPageInfo: pageInfoOf(s),
		TypedText:       truncateStr(text, echoTextMax),
		Alert:           s.takeAlert(),
	}
	return res, nil
}

// Screenshot simpan PNG viewport halaman sebagai bukti untuk USER
// (model membaca snapshot, bukan pixel). File 0600 — bisa memuat konten
// sesi login.
func (m *Manager) Screenshot(ctx context.Context, convID, dir string) (string, error) {
	s, err := m.getSession(convID)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("screenshot folder: %w", err)
	}
	png, err := s.tab.Screenshot(ctx)
	if err != nil {
		return "", fmt.Errorf("screenshot: %w", err)
	}
	path := filepath.Join(dir, fmt.Sprintf("browser_%d.png", m.now().Unix()))
	if err := os.WriteFile(path, png, 0o600); err != nil {
		return "", fmt.Errorf("write screenshot: %w", err)
	}
	return path, nil
}

// Close menutup sesi percakapan. Browser ditutup bila tidak ada sesi/
// login tab tersisa (lock profil dir dilepas).
func (m *Manager) Close(ctx context.Context, convID string) error {
	m.mu.Lock()
	s, ok := m.sessions[convID]
	if ok {
		delete(m.sessions, convID)
	}
	m.mu.Unlock()
	if !ok {
		return fmt.Errorf("browser session does not exist")
	}
	_ = s.tab.Close(ctx)
	m.closeBrowserIfIdle()
	m.log.Info("browser: session closed", "conv", convID)
	return nil
}

// ---- helper sesi ---------------------------------------------------------

// resolveRef cek ref dikenal di snapshot terakhir; kembalikan deskripsi
// elemen untuk pesan error dan kartu approval.
func (s *session) resolveRef(ref string) (string, error) {
	if !refRe.MatchString(ref) {
		return "", fmt.Errorf("ref %q is invalid — use a ref from browser_snapshot", ref)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	desc, ok := s.refs[ref]
	if !ok {
		return "", fmt.Errorf("ref %s is not in the latest snapshot — re-snapshot first", ref)
	}
	return desc, nil
}

// ensureRefAlive cek cepat (tanpa menunggu) bahwa elemen masih ada —
// ref stale terdeteksi instan, bukan setelah timeout lookup. JS-nya
// sama untuk kedua keluarga.
func (s *session) ensureRefAlive(ctx context.Context, ref string) error {
	res, err := s.tab.EvalJS(ctx, "(ref) => !!document.querySelector('[data-a1337-ref='+JSON.stringify(ref)+']')", ref)
	if err != nil {
		return fmt.Errorf("page cannot be evaluated (tab dead/reloaded?): %w", err)
	}
	var exists bool
	if err := decodeJSON(res, &exists); err != nil || !exists {
		return fmt.Errorf("element no longer exists (stale ref)")
	}
	return nil
}

// takeAlert ambil (sekali) pesan dialog JS yang tercatat sejak aksi
// terakhir; kosong = tidak ada dialog.
func (s *session) takeAlert() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.alert
	s.alert = ""
	return a
}

func (s *session) clearRefs() {
	s.mu.Lock()
	s.refs = map[string]string{}
	s.mu.Unlock()
}

// setRefs pasang peta ref hasil snapshot baru.
func (s *session) setRefs(refs map[string]string) {
	s.mu.Lock()
	s.refs = refs
	s.mu.Unlock()
}

// ---- helper DOM ----------------------------------------------------------

// tagNameOf baca tag elemen via eval — dipakai Type untuk menolak <select>.
func tagNameOf(tab tabHandle, ctx context.Context, ref string) (string, error) {
	res, err := tab.EvalJS(ctx,
		"(ref) => { const el = document.querySelector('[data-a1337-ref='+JSON.stringify(ref)+']'); return el ? el.tagName.toLowerCase() : '' }",
		ref)
	if err != nil {
		return "", err
	}
	var tag string
	if err := decodeJSON(res, &tag); err != nil {
		return "", err
	}
	return tag, nil
}

// ---- helper umum ---------------------------------------------------------

func normalizeNavURL(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	if u == "" {
		return "", fmt.Errorf("url is empty")
	}
	if u == "about:blank" {
		return u, nil
	}
	parsed, err := url.Parse(u)
	if err != nil || parsed.Scheme == "" {
		return "", fmt.Errorf("invalid url: %q", raw)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("scheme %q not allowed (http/https only; file:/javascript:/data: rejected)", parsed.Scheme)
	}
	if parsed.Host == "" {
		return "", fmt.Errorf("url without host: %q", raw)
	}
	return parsed.String(), nil
}

// sameURL perbandingan longgar untuk deteksi redirect/berpindah halaman.
func sameURL(a, b string) bool {
	ta, tb := strings.TrimSuffix(a, "/"), strings.TrimSuffix(b, "/")
	return strings.EqualFold(ta, tb)
}

func clampTimeout(v, min, max, def int) int {
	if v == 0 {
		return def
	}
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

// truncateStr aman rune (judul/nilai halaman bisa multibyte).
func truncateStr(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// staleErr pesan konsisten untuk ref yang DOM-nya berubah.
func staleErr(ref, desc string, cause error) error {
	return fmt.Errorf("ref %s (%s) is stale — the DOM changed; re-snapshot: %w", ref, desc, cause)
}
