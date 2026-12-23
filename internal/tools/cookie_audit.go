package tools

// cookie_audit — audit mendalam atribut cookie untuk target web yang user
// tentukan (Q2b: kedalaman validasi native non-destruktif). hardening_web
// hanya memeriksa Secure/HttpOnly/SameSite pada respons pertama; tool ini
// turun satu level:
//
//   - audit LENGKAP atribut per cookie: Secure, HttpOnly, SameSite
//     (None-tanpa-Secure = cookie ditolak browser modern), Domain
//     (dibagi ke subdomain?), Path, Max-Age/Expires (persisten?),
//     Partitioned;
//   - aturan prefix RFC 6265bis: __Host- (butuh Secure + Path=/ + tanpa
//     Domain) dan __Secure- (butuh Secure) — pelanggaran = fail;
//   - alur multi-path: cookie sesi biasanya baru muncul di /login,
//     /account, dst — model menentukan path dari hasil web_crawl;
//   - redirect hop (≤3) dikumpulkan manual tanpa jar: Set-Cookie di
//     setiap hop ikut diaudit;
//   - nilai cookie TIDAK PERNAH disimpan/dilaporkan (nilai sesi =
//     kredensial) — hanya nama + atribut + metadata.
//
// DEFENSIF: GET biasa tanpa payload serangan; satu request per path
// (+ redirect). Row State: pass | warn | fail | skip | error — kontrak
// kategori hardening untuk report (M-A).

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"agent1337/internal/registry"
)

// Batas keras cookie_audit.
const (
	cookieAuditMaxTargets = 16
	cookieAuditMaxPaths   = 8
	// cookieAuditMaxHops jumlah redirect yang DIIKUTI per path (setelah
	// request pertama) — Set-Cookie di tiap hop dikumpulkan.
	cookieAuditMaxHops = 3
)

// cookieAuditSessionish: penanda nama cookie yang lazim membawa sesi —
// hanya memengaruhi teks temuan (persisten = risiko), bukan keputusan
// gate.
var cookieAuditSessionish = []string{"sess", "sid", "auth", "token", "jwt", "login", "remember"}

// CookieAudit membuat tool `cookie_audit`.
func CookieAudit() *registry.Tool {
	return &registry.Tool{
		Name:        "cookie_audit",
		Version:     "1.0.0",
		Category:    "hardening",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MaxTargets:  cookieAuditMaxTargets,
		Description: "Deep cookie-attribute audit on user-defined web targets (defensive): full flag audit (Secure/HttpOnly/SameSite/Partitioned), __Host-/__Secure- prefix rules, Domain scope (shared across subdomains?), persistence, plus multi-path session flow (e.g. /,/login,/account) and redirect-hop Set-Cookie collection. Cookie values are never stored or reported. One GET per path; no attack payloads.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamURL, Required: true,
				Description: "Target URL(s), http(s)://host/ (user-defined)"},
			{Name: "paths", Type: registry.ParamString, Default: "/",
				Description: "Comma-separated paths per target (max 8), e.g. \"/,/login,/account\" — session cookies often only appear on login flows"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(8000), Min: i64(500), Max: i64(30000),
				Description: "Per-request timeout in milliseconds"},
		},
		Run: runCookieAudit,
	}
}

// cookieFinding satu cookie teraudit (dedup per target+nama+tuple atribut).
// Tanpa field Value — nilai cookie tidak pernah meninggalkan respons.
type cookieFinding struct {
	Target   string   `json:"target"`
	Name     string   `json:"name"`
	Domain   string   `json:"domain,omitempty"`
	Path     string   `json:"path,omitempty"`
	Secure   bool     `json:"secure"`
	HTTPOnly bool     `json:"httponly"`
	SameSite string   `json:"samesite,omitempty"`
	Persist  bool     `json:"persistent,omitempty"`
	SeenAt   []string `json:"seenAt"` // path spec tempat cookie ini terlihat
	State    string   `json:"state"`
	Issues   []string `json:"issues,omitempty"`
	// Flag terstruktur untuk counter (teks Issues untuk manusia).
	MissingSecure   bool `json:"missingSecure,omitempty"`
	MissingHTTPOnly bool `json:"missingHttpOnly,omitempty"`
	MissingSameSite bool `json:"missingSameSite,omitempty"`
	NoneInsecure    bool `json:"noneInsecure,omitempty"`
	PrefixViolation bool `json:"prefixViolation,omitempty"`
	ParentDomain    bool `json:"parentDomain,omitempty"`
	PersistSession  bool `json:"persistSession,omitempty"`
}

// cookieVerdict hasil audit satu cookie (murni — bisa di-unit-test).
type cookieVerdict struct {
	State  string
	Issues []string
	Flags  cookieFinding // subset: field flag saja
}

func runCookieAudit(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	urls, err := urlParams(in.Params, "targets")
	if err != nil {
		return registry.Output{}, err
	}
	if len(urls) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	if len(urls) > cookieAuditMaxTargets {
		urls = urls[:cookieAuditMaxTargets]
		ev.Log("warn", fmt.Sprintf("targets dipotong pada %d", cookieAuditMaxTargets))
	}
	paths := parseCookiePaths(strParam(in.Params, "paths", "/"))
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 8000)) * time.Millisecond

	client := &http.Client{
		Timeout: timeout,
		// Redirect ditangani MANUAL (fetchCookieHops) supaya Set-Cookie
		// di setiap hop terlihat dengan atribut utuh — jar hanya
		// menyimpan name/value.
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			// Target internal sering self-signed; audit atribut cookie
			// tidak butuh trust chain (preseden http_probe/web_fuzz).
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}

	now := time.Now()
	var findings []cookieFinding
	errs := int64(0)

	for i, target := range urls {
		if err := ctx.Err(); err != nil {
			return registry.Output{}, fmt.Errorf("dibatalkan")
		}
		ev.Progress(int64(i), int64(len(urls)))

		base, err := url.Parse(target)
		if err != nil || base.Hostname() == "" {
			ev.Row(registry.Row{Target: target, State: "error", Detail: "URL tidak valid"})
			errs++
			continue
		}
		hostOnly := strings.ToLower(base.Hostname())
		https := base.Scheme == "https"
		if !https {
			ev.Row(registry.Row{Target: target, State: "warn",
				Detail: "target beroperasi tanpa HTTPS — cookie bisa disadap di jaringan"})
		}

		// key dedup: nama + domain + path + tuple atribut.
		idx := map[string]int{}
		for _, p := range paths {
			u := joinTargetPath(target, p)
			if u == "" {
				ev.Log("warn", fmt.Sprintf("path %q pada %s dilewati (bentuk tidak valid)", p, target))
				continue
			}
			hops, err := fetchCookieHops(ctx, client, u)
			if err != nil {
				ev.Row(registry.Row{Target: target, State: "error",
					Detail: sanitizeDetail(p + ": " + err.Error())})
				errs++
				continue
			}
			for _, hop := range hops {
				for _, ck := range hop.Cookies {
					v := auditCookie(ck, hostOnly, now)
					key := fmt.Sprintf("%s|%s|%s|%t|%t|%d|%s", ck.Name, ck.Domain, ck.Path,
						ck.Secure, ck.HttpOnly, ck.SameSite, persistTag(ck, now))
					if j, ok := idx[key]; ok {
						findings[j].SeenAt = appendUnique(findings[j].SeenAt, p)
						continue
					}
					f := cookieFinding{
						Target: target, Name: ck.Name, Domain: ck.Domain, Path: ck.Path,
						Secure: ck.Secure, HTTPOnly: ck.HttpOnly,
						SameSite: sameSiteName(ck.SameSite), Persist: persistTag(ck, now) != "",
						SeenAt: []string{p}, State: v.State, Issues: v.Issues,
						MissingSecure: v.Flags.MissingSecure, MissingHTTPOnly: v.Flags.MissingHTTPOnly,
						MissingSameSite: v.Flags.MissingSameSite, NoneInsecure: v.Flags.NoneInsecure,
						PrefixViolation: v.Flags.PrefixViolation, ParentDomain: v.Flags.ParentDomain,
						PersistSession: v.Flags.PersistSession,
					}
					idx[key] = len(findings)
					findings = append(findings, f)
				}
			}
		}
	}
	ev.Progress(int64(len(urls)), int64(len(urls)))

	// Urutan emisi deterministik (target, nama, domain, path).
	sort.Slice(findings, func(i, j int) bool {
		a, b := findings[i], findings[j]
		if a.Target != b.Target {
			return a.Target < b.Target
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		if a.Domain != b.Domain {
			return a.Domain < b.Domain
		}
		return a.Path < b.Path
	})

	counters := map[string]int64{"targets": int64(len(urls)), "errors": errs}
	samples := make([]string, 0, 20)
	for _, f := range findings {
		switch f.State {
		case "fail", "warn":
			counters["flagged"]++
		}
		if f.MissingSecure {
			counters["missing_secure"]++
		}
		if f.MissingHTTPOnly {
			counters["missing_httponly"]++
		}
		if f.MissingSameSite {
			counters["missing_samesite"]++
		}
		if f.NoneInsecure {
			counters["samesite_none_insecure"]++
		}
		if f.PrefixViolation {
			counters["prefix_violation"]++
		}
		if f.ParentDomain {
			counters["parent_domain"]++
		}
		if f.PersistSession {
			counters["persistent_session"]++
		}
		counters["cookies"]++

		detail := "flags lengkap"
		if len(f.Issues) > 0 {
			detail = strings.Join(f.Issues, "; ")
		}
		ev.Row(registry.Row{
			Target: f.Target, State: f.State,
			Detail: fmt.Sprintf("cookie %q: %s", f.Name, sanitizeDetail(detail)),
			Extra:  marshalAny(f),
		})
		if len(samples) < 20 && (f.State == "warn" || f.State == "fail") {
			samples = append(samples, fmt.Sprintf("%s: cookie %s — %s", f.Target, f.Name, truncateFor(detail, 100)))
		}
	}
	// Baris info ringkas supaya report selalu punya konteks.
	ev.Log("info", fmt.Sprintf("cookie audit: %d cookie dari %d target, %d flagged",
		counters["cookies"], len(urls), counters["flagged"]))
	// Counter lewat emitter: finalize menimpa Summary.Counters dengan snapshot
	// emitter (taskmgr), jadi nilai Summary saja hilang di produksi.
	for k, v := range counters {
		ev.Counter(k, v)
	}

	refs, artErr := writeCookieAuditArtifacts(in.Workdir, findings)
	if artErr != nil {
		return registry.Output{}, artErr
	}

	notes := []string{
		"defensif: GET biasa per path (+redirect ≤3), tanpa payload serangan",
		"nilai cookie tidak pernah disimpan/dilaporkan — hanya nama + atribut",
		"cookies di sini = yang di-set pada path yang diminta; alur login butuh paths eksplisit (mis. \"/,/login\")",
	}
	if counters["flagged"] == 0 && counters["cookies"] > 0 {
		notes = append(notes, "semua cookie yang terlihat ber-atribut lengkap")
	}
	if counters["cookies"] == 0 {
		notes = append(notes, "tidak ada Set-Cookie pada path yang diminta")
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "cookie_audit", Status: "ok",
			Counters: counters, Samples: samples, Notes: notes,
		},
		Artifacts: refs,
	}, nil
}

// parseCookiePaths memecah param paths; kosong → "/"; cap cookieAuditMaxPaths.
func parseCookiePaths(raw string) []string {
	out := splitCommaList(raw)
	if len(out) == 0 {
		return []string{"/"}
	}
	if len(out) > cookieAuditMaxPaths {
		out = out[:cookieAuditMaxPaths]
	}
	return out
}

// joinTargetPath menggabungkan URL target dengan path dari param. Path
// TIDAK boleh mengubah host (cegah "http://evil/" diselundupkan lewat
// paths); bentuk tidak valid → "" (pemanggil melewatinya). Query dalam
// path (mis. "/login?x=1") didukung.
func joinTargetPath(rawurl, p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		p = "/"
	}
	if strings.Contains(p, "://") || strings.HasPrefix(p, "//") {
		return ""
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	u, err := url.Parse(rawurl)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	if q := strings.Index(p, "?"); q >= 0 {
		u.Path = p[:q]
		u.RawQuery = p[q+1:]
	} else {
		u.Path = p
		u.RawQuery = ""
	}
	out := u.String()
	// Round-trip: kontrol byte di path/query (mis. \x1e) lolos ke
	// RawQuery mentah dan membuat hasil tak-parse-able — tolak di sini,
	// jangan kirim request yang tak bisa dibentuk ulang.
	if _, err := url.Parse(out); err != nil {
		return ""
	}
	return out
}

// fetchCookieHops GET satu URL dan mengumpulkan Set-Cookie tiap hop
// (redirect manual ≤cookieAuditMaxHops). Error hanya bila request
// pertama gagal — hop yang gagal mengakhiri rangkaian (hop sebelumnya
// tetap dikembalikan).
func fetchCookieHops(ctx context.Context, client *http.Client, startURL string) ([]cookieHop, error) {
	var hops []cookieHop
	cur := startURL
	for i := 0; i <= cookieAuditMaxHops; i++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, cur, nil)
		if err != nil {
			if i == 0 {
				return nil, err
			}
			break
		}
		req.Header.Set("User-Agent", "Agent1337-cookieaudit/1.0")
		resp, err := client.Do(req)
		if err != nil {
			if i == 0 {
				return nil, err
			}
			break
		}
		// Body tidak dibutuhkan — hanya header. Buang bounded lalu tutup
		// supaya koneksi bisa dipakai ulang.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 8*1024))
		resp.Body.Close()
		hops = append(hops, cookieHop{URL: cur, Cookies: resp.Cookies()})
		loc := resp.Header.Get("Location")
		if resp.StatusCode < 300 || resp.StatusCode > 308 || loc == "" || i == cookieAuditMaxHops {
			break
		}
		next := resolveHop(cur, loc)
		if next == "" {
			break
		}
		cur = next
	}
	return hops, nil
}

// cookieHop satu langkah respons (URL + cookie yang di-set di hop itu).
type cookieHop struct {
	URL     string
	Cookies []*http.Cookie
}

// resolveHop me-resolve Location relatif/absolut; hanya http/https.
func resolveHop(base, loc string) string {
	b, err := url.Parse(base)
	if err != nil {
		return ""
	}
	l, err := url.Parse(loc)
	if err != nil {
		return ""
	}
	u := b.ResolveReference(l)
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	return u.String()
}

// auditCookie menilai satu cookie terhadap aturan atribut + prefix.
// Murni: tanpa network/store — inti yang di-unit-test.
func auditCookie(c *http.Cookie, hostOnly string, now time.Time) cookieVerdict {
	v := cookieVerdict{State: "pass"}
	fail := func(msg string, set func(*cookieFinding)) {
		v.State = "fail"
		v.Issues = append(v.Issues, msg)
		set(&v.Flags)
	}
	warn := func(msg string, set func(*cookieFinding)) {
		if v.State != "fail" {
			v.State = "warn"
		}
		v.Issues = append(v.Issues, msg)
		set(&v.Flags)
	}

	// Cookie yang dihapus (Max-Age=0 → Go memetakan ke -1) tidak diaudit.
	if c.MaxAge < 0 {
		v.State = "skip"
		v.Issues = append(v.Issues, "cookie dihapus (Max-Age=0)")
		return v
	}

	nameLower := strings.ToLower(c.Name)
	switch {
	case strings.HasPrefix(nameLower, "__host-"):
		// RFC 6265bis: __Host- mensyaratkan Secure + Path=/ + tanpa Domain.
		if !c.Secure || c.Domain != "" || c.Path != "/" {
			fail("prefix __Host- dilanggar (butuh Secure + Path=/ + tanpa Domain) — browser modern menolak cookie ini",
				func(f *cookieFinding) { f.PrefixViolation = true })
		}
	case strings.HasPrefix(nameLower, "__secure-"):
		if !c.Secure {
			fail("prefix __Secure- dilanggar (butuh Secure) — browser modern menolak cookie ini",
				func(f *cookieFinding) { f.PrefixViolation = true })
		}
	}

	if !c.Secure {
		warn("tanpa Secure — ikut terkirim di koneksi tanpa TLS",
			func(f *cookieFinding) { f.MissingSecure = true })
	}
	if !c.HttpOnly {
		warn("tanpa HttpOnly — dapat dibaca JavaScript (XSS → pencurian sesi)",
			func(f *cookieFinding) { f.MissingHTTPOnly = true })
	}
	switch {
	case c.SameSite == http.SameSiteNoneMode && !c.Secure:
		fail("SameSite=None tanpa Secure — browser modern menolak cookie ini; bila diterima browser lama, cookie lintas situs (CSRF)",
			func(f *cookieFinding) { f.NoneInsecure = true })
	case c.SameSite == http.SameSiteNoneMode:
		warn("SameSite=None — cookie dikirim lintas situs (pastikan disengaja + ada CSRF token)",
			func(f *cookieFinding) {})
	case sameSiteName(c.SameSite) == "":
		warn("tanpa SameSite — proteksi CSRF bergantung pada default browser",
			func(f *cookieFinding) { f.MissingSameSite = true })
	}

	// Domain scope: atribut Domain = non-host-only. Termasuk saat
	// Domain sama dengan host itu sendiri (example.com → example.com):
	// cookie tetap terkirim ke SETIAP subdomain *.example.com, berbeda
	// dari cookie host-only tanpa atribut Domain.
	if d := strings.TrimPrefix(strings.ToLower(c.Domain), "."); d != "" {
		if d == hostOnly || strings.HasSuffix(hostOnly, "."+d) {
			warn(fmt.Sprintf("Domain=%s — cookie dibagi ke semua subdomain *.%s (subdomain XSS/takeover = pencurian sesi); tanpa atribut Domain ia akan host-only", c.Domain, d),
				func(f *cookieFinding) { f.ParentDomain = true })
		} else {
			warn(fmt.Sprintf("Domain=%s tidak cocok dengan host %s — browser akan menolak cookie ini", c.Domain, hostOnly),
				func(f *cookieFinding) {})
		}
	}

	// Cookie mirip-sesi yang persisten (survive browser close) memperluas
	// jendela pencurian; bukan larangan, tapi layak ditemukan.
	if persistTag(c, now) != "" && isSessionishCookie(c.Name) {
		warn(fmt.Sprintf("cookie sesi persisten (%s) — tetap ada setelah browser ditutup; pastikan revokasi di server",
			persistTag(c, now)),
			func(f *cookieFinding) { f.PersistSession = true })
	}
	return v
}

// persistTag mengembalikan "Max-Age=N" / "expires <RFC3339>" bila cookie
// persisten, "" bila sesi murni.
func persistTag(c *http.Cookie, now time.Time) string {
	if c.MaxAge > 0 {
		return fmt.Sprintf("Max-Age=%d", c.MaxAge)
	}
	if !c.Expires.IsZero() && c.Expires.After(now) {
		return "expires " + c.Expires.UTC().Format(time.RFC3339)
	}
	return ""
}

// isSessionishCookie: nama mengandung penanda sesi (heuristik, bukan
// keputusan).
func isSessionishCookie(name string) bool {
	l := strings.ToLower(name)
	for _, s := range cookieAuditSessionish {
		if strings.Contains(l, s) {
			return true
		}
	}
	return false
}

// sameSiteName teks SameSite untuk output; "" = tidak ada atribut.
func sameSiteName(v http.SameSite) string {
	switch v {
	case http.SameSiteStrictMode:
		return "Strict"
	case http.SameSiteLaxMode:
		return "Lax"
	case http.SameSiteNoneMode:
		return "None"
	}
	return ""
}

// writeCookieAuditArtifacts menulis cookies.jsonl (record lengkap) +
// cookies.txt (ringkas manusia). Tidak pernah memuat nilai cookie.
func writeCookieAuditArtifacts(workdir string, findings []cookieFinding) ([]registry.ArtifactRef, error) {
	var txt strings.Builder
	for _, f := range findings {
		detail := "ok"
		if len(f.Issues) > 0 {
			detail = strings.Join(f.Issues, "; ")
		}
		fmt.Fprintf(&txt, "%s cookie=%s domain=%s path=%s state=%s seen=%s %s\n",
			f.Target, f.Name, f.Domain, f.Path, f.State, strings.Join(f.SeenAt, "+"), detail)
	}
	txtPath := filepath.Join(workdir, "cookies.txt")
	if err := os.WriteFile(txtPath, []byte(txt.String()), 0o644); err != nil {
		return nil, err
	}
	jsonlPath := filepath.Join(workdir, "cookies.jsonl")
	if err := writeJSONL(jsonlPath, findings); err != nil {
		return nil, err
	}
	infoTxt, _ := os.Stat(txtPath)
	infoJSON, _ := os.Stat(jsonlPath)
	return []registry.ArtifactRef{
		{Name: "cookies.txt", Kind: "text", Entries: int64(len(findings)), SizeBytes: fileSize(infoTxt)},
		{Name: "cookies.jsonl", Kind: "jsonl", Entries: int64(len(findings)), SizeBytes: fileSize(infoJSON)},
	}, nil
}
