package tools

// Test nextjs_middleware_bypass: fixture adalah "aplikasi Next.js mini"
// di atas httptest yang BENAR-BENAR menegakkan gerbang otorisasi
// middleware, menghormati `x-middleware-subrequest` sesuai semantik
// MAX_RECURSION_DEPTH Next.js, dan menyajikan konten berbeda untuk
// permintaan yang lolos vs yang ditolak — bukan meng-echo payload.
//
// Yang dikunci: konfirmasi diferensial 3 arah (baseline terlindungi →
// bypass 200 → kontrol depth-1 tetap terlindungi), penolakan target
// patched, penolakan kontrol yang ikut terbuka (mekanisme lain),
// penolakan catch-all/soft-404, penolakan body terlalu pendek, hit yang
// tidak tereproduksi tidak dilaporkan, determinisme 12 run, cap >= pass
// penuh, validasi path (skema/../karakter kontrol ditolak), IPv6, dan
// tidak ada kredensial/POST yang dikirim.

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"agent1337/internal/registry"
)

// ---------------------------------------------------------------------------
// Fixture: Next.js + middleware mini
// ---------------------------------------------------------------------------

type nextjsTestConfig struct {
	patched        bool   // 15.2.3: header dari klien diabaikan
	anyDepthBypass bool   // header non-kosong apa pun melewati middleware (mekanisme lain)
	catchAll       bool   // route terlindungi tidak ada; semua path → halaman catch-all 200
	renderLogin    bool   // baseline 200 berisi form login (bukan redirect)
	noProtect      bool   // middleware tidak melindungi apa pun
	flakyOnce      bool   // bypass 200 hanya pada percobaan pertama
	tinyBody       bool   // halaman terlindungi lebih pendek dari nextjsMinBody
	srcOnly        bool   // hanya varian src/middleware yang melewati middleware
	status401      bool   // baseline 401 (bukan redirect)
	prefix         string // prefix aplikasi yang harus di-strip handler
}

type nextjsTestReq struct {
	method  string
	path    string
	hasHdr  bool
	value   string
	cookies []string
}

type nextjsTestState struct {
	mu       sync.Mutex
	requests []nextjsTestReq
	// flakySeen: jumlah request ber-header bypass per path, untuk mode
	// flakyOnce (hanya request pertama per path yang benar-benar lolos).
	flakySeen map[string]int
}

const nextjsTestAdminBody = `<html><head><title>Admin</title></head><body>` +
	`<div id="app">Protected dashboard: internal metrics, user list, billing settings</div>` +
	`<a href="/admin/users">Users</a> <a href="/admin/billing">Billing</a>` +
	`</body></html>`

const nextjsTestLoginBody = `<html><body><form action="/login" method="post">` +
	`<input type="text" name="username"><input type="password" name="password">` +
	`<button>Sign in</button></form></body></html>`

const nextjsTestCatchAllBody = `<html><body><div id="__next"><h1>Page not found</h1>` +
	`<p>This page could not be found.</p></div></body></html>`

const nextjsTestTinyBody = `<html><body>ok</body></html>`

// nextjsTestProtectedPaths: path yang dilindungi middleware di fixture.
var nextjsTestProtectedPaths = map[string]bool{
	"/": true, "/admin": true, "/dashboard": true,
	"/account": true, "/settings": true, "/profile": true,
}

func nextjsTestHandler(cfg nextjsTestConfig, st *nextjsTestState) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if cfg.prefix != "" && strings.HasPrefix(p, cfg.prefix) {
			p = strings.TrimPrefix(p, cfg.prefix)
			if p == "" {
				p = "/"
			}
		}

		value := r.Header.Get(nextjsSubrequestHeader)
		var cookies []string
		for _, c := range r.Cookies() {
			cookies = append(cookies, c.Name+"="+c.Value)
		}
		st.mu.Lock()
		st.requests = append(st.requests, nextjsTestReq{
			method: r.Method, path: r.URL.Path,
			hasHdr: value != "", value: value, cookies: cookies,
		})
		st.mu.Unlock()

		w.Header().Set("X-Powered-By", "Next.js")

		bypass := false
		if value != "" && !cfg.patched {
			bypass = cfg.anyDepthBypass || nextjsTestHeaderBypasses(value, cfg.srcOnly)
		}
		if bypass && cfg.flakyOnce {
			st.mu.Lock()
			if st.flakySeen == nil {
				st.flakySeen = map[string]int{}
			}
			st.flakySeen[p]++
			first := st.flakySeen[p] == 1
			st.mu.Unlock()
			bypass = first
		}

		// Halaman login selalu publik (di luar matcher middleware).
		if p == "/login" {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, nextjsTestLoginBody)
			return
		}

		authed := false
		for _, c := range cookies {
			if c == "session=admin" {
				authed = true
			}
		}
		protected := !cfg.noProtect && nextjsTestProtectedPaths[p]
		if cfg.catchAll {
			protected = true
		}

		if protected && !bypass && !authed {
			if cfg.status401 {
				w.WriteHeader(http.StatusUnauthorized)
				fmt.Fprint(w, "Unauthorized")
				return
			}
			if cfg.renderLogin {
				w.Header().Set("Content-Type", "text/html")
				fmt.Fprint(w, nextjsTestLoginBody)
				return
			}
			w.Header().Set("Location", "/login?from="+p)
			w.WriteHeader(http.StatusTemporaryRedirect)
			return
		}

		w.Header().Set("Content-Type", "text/html")
		switch {
		case cfg.catchAll:
			fmt.Fprint(w, nextjsTestCatchAllBody)
		case protected:
			if cfg.tinyBody {
				fmt.Fprint(w, nextjsTestTinyBody)
				return
			}
			fmt.Fprint(w, nextjsTestAdminBody)
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, "not found")
		}
	})
}

// nextjsTestHeaderBypasses meniru MAX_RECURSION_DEPTH: middleware
// dilewati hanya bila nilai header terdiri dari nama file middleware
// yang sama diulang minimal 5 kali.
func nextjsTestHeaderBypasses(value string, srcOnly bool) bool {
	parts := strings.Split(value, ":")
	if len(parts) < nextjsRecursionDepth {
		return false
	}
	for _, p := range parts {
		if p != parts[0] {
			return false
		}
	}
	switch parts[0] {
	case "middleware":
		return !srcOnly
	case "src/middleware":
		return true
	}
	return false
}

func nextjsTestRun(t *testing.T, cfg nextjsTestConfig, extra map[string]any) (registry.Output, *nextjsTestState, *collectEmitter) {
	t.Helper()
	st := &nextjsTestState{}
	srv := httptest.NewServer(nextjsTestHandler(cfg, st))
	t.Cleanup(srv.Close)
	params := map[string]any{"targets": []string{srv.URL}, "timeout_ms": int64(5000)}
	for k, v := range extra {
		params[k] = v
	}
	out, _, em := exploitRun(t, NextJSMiddlewareBypass(), params)
	return out, st, em
}

// ---------------------------------------------------------------------------
// Konfirmasi
// ---------------------------------------------------------------------------

func TestNextJSConfirmedRedirectBaseline(t *testing.T) {
	st := &nextjsTestState{}
	srv := httptest.NewServer(nextjsTestHandler(nextjsTestConfig{}, st))
	t.Cleanup(srv.Close)
	out, dir, em := exploitRun(t, NextJSMiddlewareBypass(), map[string]any{
		"targets": []string{srv.URL}, "timeout_ms": int64(5000),
	})

	if em.counter["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (counter=%v)", em.counter["confirmed"], em.counter)
	}
	if em.counter["bypass"] != 1 {
		t.Fatalf("bypass = %d, ingin 1", em.counter["bypass"])
	}
	if em.counter["control_protected"] < 1 {
		t.Fatalf("control_protected = %d, ingin >=1", em.counter["control_protected"])
	}

	var confirmed, bypass registry.Row
	for _, r := range em.rows {
		switch r.State {
		case "confirmed":
			confirmed = r
		case "bypass":
			bypass = r
		}
	}
	if confirmed.State == "" || bypass.State == "" {
		t.Fatalf("rows tidak lengkap: %+v", em.rows)
	}
	for _, want := range []string{"pada / (baseline 307", "middleware", "kontrol 1× tetap 307"} {
		if !strings.Contains(confirmed.Detail, want) {
			t.Fatalf("detail %q tidak memuat %q", confirmed.Detail, want)
		}
	}
	if !strings.Contains(bypass.Detail, "Protected dashboard") {
		t.Fatalf("row bypass tidak memuat preview konten: %q", bypass.Detail)
	}

	if len(out.Summary.Samples) == 0 || !strings.Contains(out.Summary.Samples[0], "confirmed") {
		t.Fatalf("sample tidak melaporkan konfirmasi: %v", out.Summary.Samples)
	}

	// Bukti di artifact.
	if len(out.Artifacts) != 1 {
		t.Fatalf("artifact = %d, ingin 1", len(out.Artifacts))
	}
	line := readFileString(t, filepath.Join(dir, "nextjs_middleware_bypass.jsonl"))
	if !strings.Contains(line, `"state":"confirmed"`) || !strings.Contains(line, `"technique":"root"`) {
		t.Fatalf("jsonl tidak memuat hasil konfirmasi: %s", line)
	}

	// Header yang dikirim harus persis bentuk fixed corpus.
	sawBypass := false
	for _, r := range st.requests {
		if r.value == nextjsRepeat("middleware", nextjsRecursionDepth) {
			sawBypass = true
		}
	}
	if !sawBypass {
		t.Fatalf("header bypass tidak pernah dikirim: %+v", st.requests)
	}
}

func TestNextJSConfirmedSrcTechnique(t *testing.T) {
	out, _, em := nextjsTestRun(t, nextjsTestConfig{srcOnly: true}, nil)
	_ = out
	if em.counter["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (counter=%v)", em.counter["confirmed"], em.counter)
	}
	found := false
	for _, r := range em.rows {
		if r.State == "confirmed" && strings.Contains(r.Extra, `"technique":"src"`) {
			found = true
		}
	}
	if !found {
		t.Fatalf("teknik src tidak dilaporkan: %+v", em.rows)
	}
}

func TestNextJSPatchedVersionRejected(t *testing.T) {
	_, _, em := nextjsTestRun(t, nextjsTestConfig{patched: true}, nil)
	if em.counter["confirmed"] != 0 {
		t.Fatalf("target patched dilaporkan confirmed (counter=%v)", em.counter)
	}
	if len(em.rows) != 0 {
		t.Fatalf("target patched menghasilkan rows: %+v", em.rows)
	}
}

func TestNextJSControlExposedNotClaimed(t *testing.T) {
	// Header non-kosong apa pun melewati middleware: bukan pola CVE ini.
	_, _, em := nextjsTestRun(t, nextjsTestConfig{anyDepthBypass: true}, nil)
	if em.counter["confirmed"] != 0 {
		t.Fatalf("kontrol-terbuka dilaporkan confirmed (counter=%v)", em.counter)
	}
	if em.counter["control_exposed"] == 0 {
		t.Fatalf("control_exposed tidak dihitung (counter=%v)", em.counter)
	}
}

func TestNextJSCatchAllNotConfirmed(t *testing.T) {
	// Soft-404: bypass "membuka" halaman 200 yang sama dengan path acak.
	_, _, em := nextjsTestRun(t, nextjsTestConfig{catchAll: true}, nil)
	if em.counter["confirmed"] != 0 {
		t.Fatalf("catch-all dilaporkan confirmed (counter=%v)", em.counter)
	}
}

func TestNextJSTinyBodyRejected(t *testing.T) {
	_, _, em := nextjsTestRun(t, nextjsTestConfig{tinyBody: true}, nil)
	if em.counter["confirmed"] != 0 {
		t.Fatalf("body < %d byte dilaporkan confirmed (counter=%v)", nextjsMinBody, em.counter)
	}
}

func TestNextJSRenderedLoginNotProtected(t *testing.T) {
	// Baseline 200 berisi form login: bukan bukti middleware melindungi.
	_, _, em := nextjsTestRun(t, nextjsTestConfig{renderLogin: true}, nil)
	if em.counter["confirmed"] != 0 {
		t.Fatalf("login 200 dilaporkan confirmed (counter=%v)", em.counter)
	}
	if em.counter["protected_paths"] != 0 {
		t.Fatalf("protected_paths = %d, ingin 0", em.counter["protected_paths"])
	}
}

func TestNextJSNoProtectedPaths(t *testing.T) {
	_, _, em := nextjsTestRun(t, nextjsTestConfig{noProtect: true}, nil)
	if em.counter["confirmed"] != 0 {
		t.Fatalf("target tanpa proteksi dilaporkan confirmed (counter=%v)", em.counter)
	}
	if em.counter["protected_paths"] != 0 {
		t.Fatalf("protected_paths = %d, ingin 0", em.counter["protected_paths"])
	}
}

func TestNextJSStatus401Baseline(t *testing.T) {
	// Baseline 401 juga sah sebagai "terlindungi".
	_, _, em := nextjsTestRun(t, nextjsTestConfig{status401: true}, nil)
	if em.counter["confirmed"] != 1 {
		t.Fatalf("baseline 401 tidak dikonfirmasi (counter=%v)", em.counter)
	}
}

func TestNextJSFlakyHitNotConfirmed(t *testing.T) {
	_, _, em := nextjsTestRun(t, nextjsTestConfig{flakyOnce: true}, nil)
	if em.counter["confirmed"] != 0 {
		t.Fatalf("hit yang tidak tereproduksi dilaporkan confirmed (counter=%v)", em.counter)
	}
	if em.counter["unverified_hits"] == 0 {
		t.Fatalf("unverified_hits tidak dihitung (counter=%v)", em.counter)
	}
}

// ---------------------------------------------------------------------------
// Determinisme, cap, validasi
// ---------------------------------------------------------------------------

func TestNextJSDeterministicAcrossRuns(t *testing.T) {
	type sig struct {
		state     string
		path      string
		tech      string
		rows      int
		confirmed int64
	}
	var first sig
	for i := 0; i < 12; i++ {
		_, _, em := nextjsTestRun(t, nextjsTestConfig{}, nil)
		var confirmedRow registry.Row
		for _, r := range em.rows {
			if r.State == "confirmed" {
				confirmedRow = r
			}
		}
		got := sig{
			state:     fmt.Sprint(em.counter["confirmed"]),
			path:      confirmedRow.Detail,
			tech:      confirmedRow.Extra,
			rows:      len(em.rows),
			confirmed: em.counter["confirmed"],
		}
		if i == 0 {
			first = got
			continue
		}
		if got != first {
			t.Fatalf("run %d tidak deterministik:\n got=%+v\nwant=%+v", i, got, first)
		}
	}
}

func TestNextJSCapCoversFullPass(t *testing.T) {
	// Pass penuh tanpa hit: 1 probe soft-404 + per path (baseline + tiap varian).
	want := 1 + len(nextjsPaths)*(1+len(nextjsBypasses))
	if nextjsMaxReqPerTarget < want {
		t.Fatalf("cap %d < biaya pass penuh %d", nextjsMaxReqPerTarget, want)
	}
}

func TestNextJSRespectsCap(t *testing.T) {
	// 6 path terlindungi, semua varian gagal verifikasi (flaky) → tool
	// harus berhenti pada cap, bukan terus membanjiri target.
	_, st, _ := nextjsTestRun(t, nextjsTestConfig{flakyOnce: true}, nil)
	if len(st.requests) > nextjsMaxReqPerTarget {
		t.Fatalf("request = %d melebihi cap %d", len(st.requests), nextjsMaxReqPerTarget)
	}
}

func TestNextJSPathValidation(t *testing.T) {
	cases := []struct {
		raw  string
		want string // substring error; kosong = harus lolos
	}{
		{"https://evil.example/admin", "skema"},
		{"admin", "harus diawali"},
		{"/admin/../etc/passwd", ".."},
		{"/admin/%2e%2e/etc/passwd", ".."},
		{"/admin/%2E%2E/etc/passwd", ".."},
		{"//evil.example/admin", "host lain"},
		{"/admin\x00", "karakter"},
		{"/admin extra", "karakter"},
		{"/admin,", ""},
		{"/admin,/admin", ""},
	}
	for _, c := range cases {
		got, err := nextjsNormalizePaths(c.raw)
		if c.want == "" {
			if err != nil {
				t.Fatalf("%q ditolak: %v", c.raw, err)
			}
			if len(got) == 0 {
				t.Fatalf("%q menghasilkan daftar kosong", c.raw)
			}
			continue
		}
		if err == nil {
			t.Fatalf("%q diterima (hasil %v), ingin ditolak", c.raw, got)
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%q: error %q tidak memuat %q", c.raw, err, c.want)
		}
	}
}

func TestNextJSPathDefaultCorpus(t *testing.T) {
	got, err := nextjsNormalizePaths("")
	if err != nil {
		t.Fatalf("default ditolak: %v", err)
	}
	if len(got) != len(nextjsPaths) {
		t.Fatalf("default = %v, ingin korpus %v", got, nextjsPaths)
	}
	for i := range nextjsPaths {
		if got[i] != nextjsPaths[i] {
			t.Fatalf("default = %v, ingin %v", got, nextjsPaths)
		}
	}
}

func TestNextJSPathDedupAndBound(t *testing.T) {
	got, err := nextjsNormalizePaths("/a,/a,/b,/c,/d,/e,/f,/g,/h")
	if err != nil {
		t.Fatalf("validasi: %v", err)
	}
	if len(got) > nextjsMaxPaths {
		t.Fatalf("path = %d melebihi batas %d", len(got), nextjsMaxPaths)
	}
	seen := map[string]bool{}
	for _, p := range got {
		if seen[p] {
			t.Fatalf("duplikat %q di %v", p, got)
		}
		seen[p] = true
	}
}

func TestNextJSBasePathPrefix(t *testing.T) {
	st := &nextjsTestState{}
	srv := httptest.NewServer(nextjsTestHandler(nextjsTestConfig{prefix: "/app"}, st))
	t.Cleanup(srv.Close)
	_, _, em := exploitRun(t, NextJSMiddlewareBypass(), map[string]any{
		"targets": []string{srv.URL + "/app"}, "paths": "/admin", "timeout_ms": int64(5000),
	})
	if em.counter["confirmed"] != 1 {
		t.Fatalf("base path tidak dikonfirmasi (counter=%v)", em.counter)
	}
	found := false
	for _, r := range st.requests {
		if r.path == "/app/admin" {
			found = true
		}
	}
	if !found {
		t.Fatalf("path tidak memakai prefix aplikasi: %+v", st.requests)
	}
}

// ---------------------------------------------------------------------------
// Keamanan perilaku
// ---------------------------------------------------------------------------

func TestNextJSDoesNotSendCredentialsOrWrite(t *testing.T) {
	_, st, _ := nextjsTestRun(t, nextjsTestConfig{}, nil)
	for _, r := range st.requests {
		if r.method != http.MethodGet {
			t.Fatalf("method %s terkirim — tool hanya boleh GET", r.method)
		}
		if len(r.cookies) != 0 {
			t.Fatalf("cookie terkirim: %v", r.cookies)
		}
	}
}

func TestNextJSNeverFollowsRedirect(t *testing.T) {
	_, st, _ := nextjsTestRun(t, nextjsTestConfig{}, nil)
	for _, r := range st.requests {
		if strings.HasPrefix(r.path, "/login") {
			t.Fatalf("redirect diikuti ke %s — harus berhenti pada 3xx", r.path)
		}
	}
}

func TestNextJSMissingTarget(t *testing.T) {
	_, err := NextJSMiddlewareBypass().Run(testCtx(), registry.Input{
		Params: map[string]any{"targets": []string{}}, Workdir: t.TempDir(),
	}, nopEmitter{})
	if err == nil {
		t.Fatal("targets kosong harus error")
	}
}

func TestNextJSIPv6Target(t *testing.T) {
	l := startV6Server(t, nextjsTestHandler(nextjsTestConfig{}, &nextjsTestState{}))
	_, port, err := net.SplitHostPort(l.Addr().String())
	if err != nil {
		t.Fatalf("split: %v", err)
	}
	out, _, em := exploitRun(t, NextJSMiddlewareBypass(), map[string]any{
		"targets": []string{"http://[::1]:" + port},
	})
	_ = out
	if em.counter["confirmed"] != 1 {
		t.Fatalf("IPv6 tidak dikonfirmasi (counter=%v)", em.counter)
	}
}

// ---------------------------------------------------------------------------
// Parser / helper
// ---------------------------------------------------------------------------

func TestNextJSRepeat(t *testing.T) {
	if got := nextjsRepeat("middleware", 5); got != "middleware:middleware:middleware:middleware:middleware" {
		t.Fatalf("repeat = %q", got)
	}
	if got := nextjsRepeat("x", 0); got != "" {
		t.Fatalf("repeat depth 0 = %q", got)
	}
	for _, b := range nextjsBypasses {
		if got := strings.Split(b.value(), ":"); len(got) != nextjsRecursionDepth {
			t.Fatalf("%s: depth %d, ingin %d", b.name, len(got), nextjsRecursionDepth)
		}
		if b.control() == b.value() {
			t.Fatalf("%s: nilai kontrol sama dengan nilai bypass", b.name)
		}
	}
}

func TestNextJSLoginish(t *testing.T) {
	for _, loc := range []string{"/login", "/users/signin", "/auth/sso", "/session/new"} {
		if !nextjsLoginish(loc) {
			t.Fatalf("%q tidak dikenali sebagai login", loc)
		}
	}
	for _, loc := range []string{"", "/home", "/admin/users"} {
		if nextjsLoginish(loc) {
			t.Fatalf("%q salah dikenali sebagai login", loc)
		}
	}
}

func TestNextJSProtectedPredicate(t *testing.T) {
	if !nextjsProtected(nextjsProbe{status: 401}) || !nextjsProtected(nextjsProbe{status: 403}) {
		t.Fatal("401/403 harus dianggap terlindungi")
	}
	if !nextjsProtected(nextjsProbe{status: 307, location: "/login"}) {
		t.Fatal("redirect ke login harus dianggap terlindungi")
	}
	if nextjsProtected(nextjsProbe{status: 200}) {
		t.Fatal("200 tanpa Location bukan bukti terlindungi")
	}
	if nextjsProtected(nextjsProbe{status: 302, location: "/home"}) {
		t.Fatal("redirect non-login bukan bukti terlindungi")
	}
}

func TestNextJSExposedPredicate(t *testing.T) {
	base := nextjsProbe{status: 307, location: "/login"}
	soft := nextjsProbe{status: 404}
	good := nextjsProbe{status: 200, length: 400, body: strings.Repeat("protected content ", 30)}

	if !nextjsExposed(base, good, soft) {
		t.Fatal("bypass yang sah ditolak")
	}
	if nextjsExposed(base, nextjsProbe{status: 200, length: 400, body: nextjsTestLoginBody}, soft) {
		t.Fatal("halaman login diterima sebagai konten terlindungi")
	}
	if nextjsExposed(base, nextjsProbe{status: 200, length: 10, body: "ok"}, soft) {
		t.Fatal("body terlalu pendek diterima")
	}
	if nextjsExposed(base, good, nextjsProbe{status: 200, length: 410, body: strings.Repeat("x", 410)}) {
		t.Fatal("catch-all 200 diterima sebagai konten terlindungi")
	}
	if nextjsExposed(nextjsProbe{status: 200, length: 400, body: "open"}, good, soft) {
		t.Fatal("baseline yang tidak terlindungi tidak boleh jadi dasar konfirmasi")
	}
}

func TestNextJSBaseURL(t *testing.T) {
	cases := map[string]string{
		"https://h.example":       "https://h.example",
		"https://h.example/":      "https://h.example",
		"https://h.example/app":   "https://h.example/app",
		"https://h.example/app/":  "https://h.example/app",
		"http://[::1]:3000/app":   "http://[::1]:3000/app",
		"HTTPS://h.example/app//": "https://h.example/app",
	}
	for in, want := range cases {
		got, err := nextjsBaseURL(in)
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		if got != want {
			t.Fatalf("%q → %q, ingin %q", in, got, want)
		}
	}
	for _, bad := range []string{"not a url", "ftp://h.example", "file:///etc/passwd", "gopher://h.example"} {
		if _, err := nextjsBaseURL(bad); err == nil {
			t.Fatalf("%q diterima — hanya http/https yang boleh", bad)
		}
	}
}
