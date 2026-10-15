package tools

// Test cookie_audit: (1) auditCookie murni — tabel aturan atribut/prefix;
// (2) jalur produksi end-to-end via httptest (multi-path + redirect hop);
// (3) invarian keamanan: NILAI cookie tidak pernah muncul di row/artifact;
// (4) determinisme urutan; (5) IPv6 loopback; (6) fuzz joinTargetPath.

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agent1337/internal/registry"
)

// ---------------------------------------------------------------------------
// auditCookie — murni, tabel
// ---------------------------------------------------------------------------

func TestAuditCookieTable(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name  string
		ck    http.Cookie
		state string
		// substring yang harus muncul di salah satu Issue ("" = tidak dicek)
		issue string
	}{
		{"full flags pass", http.Cookie{
			Name: "s", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
		}, "pass", ""},
		{"missing secure", http.Cookie{
			Name: "s", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		}, "warn", "tanpa Secure"},
		{"missing httponly", http.Cookie{
			Name: "s", Secure: true, SameSite: http.SameSiteLaxMode,
		}, "warn", "tanpa HttpOnly"},
		{"missing samesite", http.Cookie{
			Name: "s", Secure: true, HttpOnly: true,
		}, "warn", "tanpa SameSite"},
		{"none without secure is fail", http.Cookie{
			Name: "s", HttpOnly: true, SameSite: http.SameSiteNoneMode,
		}, "fail", "SameSite=None tanpa Secure"},
		{"none with secure warns", http.Cookie{
			Name: "s", Secure: true, HttpOnly: true, SameSite: http.SameSiteNoneMode,
		}, "warn", "lintas situs"},
		{"__host valid", http.Cookie{
			Name: "__Host-id", Secure: true, HttpOnly: true, Path: "/", SameSite: http.SameSiteLaxMode,
		}, "pass", ""},
		{"__host missing secure", http.Cookie{
			Name: "__Host-id", HttpOnly: true, Path: "/", SameSite: http.SameSiteLaxMode,
		}, "fail", "__Host-"},
		{"__host with domain", http.Cookie{
			Name: "__Host-id", Secure: true, HttpOnly: true, Path: "/", Domain: "example.com",
			SameSite: http.SameSiteLaxMode,
		}, "fail", "__Host-"},
		{"__host wrong path", http.Cookie{
			Name: "__Host-id", Secure: true, HttpOnly: true, Path: "/app",
			SameSite: http.SameSiteLaxMode,
		}, "fail", "__Host-"},
		{"__secure missing secure", http.Cookie{
			Name: "__Secure-id", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		}, "fail", "__Secure-"},
		{"__secure valid", http.Cookie{
			Name: "__Secure-id", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
		}, "pass", ""},
		{"parent domain warn", http.Cookie{
			Name: "s", Secure: true, HttpOnly: true, Domain: "example.com",
			SameSite: http.SameSiteLaxMode,
		}, "warn", "subdomain"},
		{"foreign domain warn", http.Cookie{
			Name: "s", Secure: true, HttpOnly: true, Domain: "other.example",
			SameSite: http.SameSiteLaxMode,
		}, "warn", "tidak cocok"},
		{"persistent session cookie warn", http.Cookie{
			Name: "session_id", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
			MaxAge: 86400 * 30,
		}, "warn", "persisten"},
		{"persistent non-session cookie ok", http.Cookie{
			Name: "theme", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
			MaxAge: 86400 * 30,
		}, "pass", ""},
		{"deleted cookie skip", http.Cookie{
			Name: "gone", MaxAge: -1,
		}, "skip", "dihapus"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := auditCookie(&tc.ck, "example.com", now)
			if v.State != tc.state {
				t.Errorf("state = %q, ingin %q (issues: %v)", v.State, tc.state, v.Issues)
			}
			if tc.issue != "" {
				found := false
				for _, is := range v.Issues {
					if strings.Contains(is, tc.issue) {
						found = true
						break
					}
				}
				if !found {
					t.Errorf("issue %q tidak ada di %v", tc.issue, v.Issues)
				}
			}
		})
	}
}

func TestPersistTag(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if got := persistTag(&http.Cookie{Name: "s"}, now); got != "" {
		t.Errorf("cookie sesi = %q, ingin kosong", got)
	}
	if got := persistTag(&http.Cookie{Name: "s", MaxAge: 3600}, now); got != "Max-Age=3600" {
		t.Errorf("Max-Age = %q", got)
	}
	future := now.Add(48 * time.Hour)
	got := persistTag(&http.Cookie{Name: "s", Expires: future}, now)
	if !strings.HasPrefix(got, "expires ") {
		t.Errorf("expires = %q", got)
	}
	// Expires di masa lalu = cookie dihapus efektif → bukan persisten.
	if got := persistTag(&http.Cookie{Name: "s", Expires: now.Add(-time.Hour)}, now); got != "" {
		t.Errorf("expires lampau = %q, ingin kosong", got)
	}
}

// ---------------------------------------------------------------------------
// joinTargetPath — murni
// ---------------------------------------------------------------------------

func TestJoinTargetPath(t *testing.T) {
	cases := []struct {
		target, path, want string
	}{
		{"http://h.example/", "/", "http://h.example/"},
		{"http://h.example", "login", "http://h.example/login"},
		{"http://h.example/", "/login?next=1", "http://h.example/login?next=1"},
		{"https://h.example:8443/app", "/x", "https://h.example:8443/x"},
		// Path tidak boleh mengganti host / menyelundupkan scheme.
		{"http://h.example/", "http://evil.example/", ""},
		{"http://h.example/", "//evil.example/", ""},
		{"http://h.example/", "  ", "http://h.example/"},
	}
	for _, tc := range cases {
		if got := joinTargetPath(tc.target, tc.path); got != tc.want {
			t.Errorf("joinTargetPath(%q, %q) = %q, ingin %q", tc.target, tc.path, got, tc.want)
		}
	}
}

// ---------------------------------------------------------------------------
// end-to-end httptest
// ---------------------------------------------------------------------------

// runCookieAuditTool menjalankan tool dengan emitter pengumpul di workdir
// yang dikembalikan supaya artifact bisa dibaca test.
func runCookieAuditTool(t *testing.T, params map[string]any) (registry.Output, *collectEmitter, string) {
	t.Helper()
	em := &collectEmitter{}
	workdir := t.TempDir()
	out, err := CookieAudit().Run(context.Background(), registry.Input{
		TaskID: "t_cookie", Workdir: workdir, Params: params,
	}, em)
	if err != nil {
		t.Fatalf("cookie_audit: %v", err)
	}
	return out, em, workdir
}

func TestCookieAuditEndToEnd(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			http.SetCookie(w, &http.Cookie{Name: "weak", Value: "SUPERSECRET123"}) // tanpa flag
			http.SetCookie(w, &http.Cookie{
				Name: "good", Value: "v", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
			})
			fmt.Fprint(w, "ok")
		case "/login":
			http.SetCookie(w, &http.Cookie{
				Name: "session_id", Value: "SESSVALUE456", Secure: true, HttpOnly: true,
				SameSite: http.SameSiteLaxMode, MaxAge: 86400 * 30,
			})
			fmt.Fprint(w, "login")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	out, em, workdir := runCookieAuditTool(t, map[string]any{
		"targets": srv.URL, "paths": "/,/login",
	})

	// 3 cookie unik (weak, good, session_id); weak warn; session warn (persisten).
	if got := out.Summary.Counters["cookies"]; got != 3 {
		t.Fatalf("cookies = %d, ingin 3 (rows: %v)", got, em.rows)
	}
	if out.Summary.Counters["flagged"] != 2 {
		t.Errorf("flagged = %d, ingin 2", out.Summary.Counters["flagged"])
	}
	if out.Summary.Counters["missing_secure"] != 1 ||
		out.Summary.Counters["missing_httponly"] != 1 ||
		out.Summary.Counters["missing_samesite"] != 1 {
		t.Errorf("counter flag salah: %v", out.Summary.Counters)
	}
	if out.Summary.Counters["persistent_session"] != 1 {
		t.Errorf("persistent_session = %d, ingin 1", out.Summary.Counters["persistent_session"])
	}

	// Invarian keamanan: NILAI cookie tidak boleh muncul di mana pun —
	// row, samples, notes, artifacts.
	assertNoCookieValues(t, out, em, []string{"SUPERSECRET123", "SESSVALUE456"})

	// Artifact ditulis.
	if len(out.Artifacts) != 2 {
		t.Fatalf("artifacts = %d, ingin 2", len(out.Artifacts))
	}
	raw, err := os.ReadFile(filepath.Join(workdir, "cookies.txt"))
	if err != nil {
		t.Fatalf("cookies.txt: %v", err)
	}
	txt := string(raw)
	for _, want := range []string{"weak", "good", "session_id", "login"} {
		if !strings.Contains(txt, want) {
			t.Errorf("cookies.txt tidak memuat %q:\n%s", want, txt)
		}
	}
}

// assertNoCookieValues memastikan string sensitif tidak bocor ke output
// yang bisa dilihat model/user.
func assertNoCookieValues(t *testing.T, out registry.Output, em *collectEmitter, secrets []string) {
	t.Helper()
	haystack := fmt.Sprintf("%v", out.Summary)
	for _, r := range em.rows {
		haystack += fmt.Sprintf("%v", r)
	}
	for _, s := range secrets {
		if strings.Contains(haystack, s) {
			t.Errorf("NILAI cookie %q bocor ke output", s)
		}
	}
}

func TestCookieAuditRedirectHopCollected(t *testing.T) {
	var base string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			// Cookie di-set DI RESPONS REDIRECT — jar biasa akan
			// menyimpannya, tapi kita mengumpulkan per-hop.
			http.SetCookie(w, &http.Cookie{Name: "hop1", Value: "a"})
			http.Redirect(w, r, base+"/landing", http.StatusFound)
		case "/landing":
			http.SetCookie(w, &http.Cookie{Name: "hop2", Value: "b"})
			fmt.Fprint(w, "landed")
		}
	}))
	t.Cleanup(srv.Close)
	base = srv.URL

	out, em, _ := runCookieAuditTool(t, map[string]any{"targets": srv.URL})

	names := map[string]bool{}
	for _, r := range em.rows {
		names[r.Detail] = true
	}
	if out.Summary.Counters["cookies"] != 2 {
		t.Fatalf("cookies = %d, ingin 2 (redirect hop + landing)", out.Summary.Counters["cookies"])
	}
	if !strings.Contains(fmt.Sprint(names), `"hop1"`) || !strings.Contains(fmt.Sprint(names), `"hop2"`) {
		t.Errorf("cookie hop tidak lengkap: %v", em.rows)
	}
}

func TestCookieAuditNoneInsecureFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{
			Name: "csrf", Value: "x", HttpOnly: true, SameSite: http.SameSiteNoneMode,
		})
		fmt.Fprint(w, "ok")
	}))
	t.Cleanup(srv.Close)

	out, em, _ := runCookieAuditTool(t, map[string]any{"targets": srv.URL})
	if out.Summary.Counters["samesite_none_insecure"] != 1 {
		t.Fatalf("samesite_none_insecure = %d, ingin 1", out.Summary.Counters["samesite_none_insecure"])
	}
	found := false
	for _, r := range em.rows {
		if r.State == "fail" && strings.Contains(r.Detail, "csrf") {
			found = true
		}
	}
	if !found {
		t.Errorf("row fail untuk SameSite=None tanpa Secure tidak ada: %v", em.rows)
	}
}

func TestCookieAuditDeterministicOrder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Sengaja banyak cookie — urutan emisi harus stabil antar-run.
		for i := 0; i < 8; i++ {
			http.SetCookie(w, &http.Cookie{Name: fmt.Sprintf("c%d", i), Value: "v"})
		}
		fmt.Fprint(w, "ok")
	}))
	t.Cleanup(srv.Close)

	var first []string
	for run := 0; run < 3; run++ {
		_, em, _ := runCookieAuditTool(t, map[string]any{"targets": srv.URL})
		var order []string
		for _, r := range em.rows {
			order = append(order, r.Detail)
		}
		if run == 0 {
			first = order
			continue
		}
		if strings.Join(order, "\n") != strings.Join(first, "\n") {
			t.Fatalf("urutan run %d berbeda:\n%v\nvs\n%v", run, order, first)
		}
	}
}

func TestCookieAuditIPv6Loopback(t *testing.T) {
	l, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("listener IPv6 loopback tidak tersedia: %v", err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "v6", Value: "x", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
		fmt.Fprint(w, "ok")
	})}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })

	target := "http://" + l.Addr().String() + "/"
	out, _, _ := runCookieAuditTool(t, map[string]any{"targets": target})
	if out.Summary.Counters["cookies"] != 1 {
		t.Fatalf("cookies = %d, ingin 1 untuk %s", out.Summary.Counters["cookies"], target)
	}
}

func TestCookieAuditPathSchemeInjectionRejected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "s", Value: "v"})
		fmt.Fprint(w, "ok")
	}))
	t.Cleanup(srv.Close)

	// paths berisi URL penuh → harus dilewati (bukan request ke host lain),
	// tapi path "/" tetap jalan.
	out, _, _ := runCookieAuditTool(t, map[string]any{
		"targets": srv.URL, "paths": "http://evil.example/,/",
	})
	if out.Summary.Counters["cookies"] != 1 {
		t.Fatalf("cookies = %d, ingin 1 (path injeksi dilewati)", out.Summary.Counters["cookies"])
	}
}

func TestCookieAuditEmptyTargets(t *testing.T) {
	_, err := CookieAudit().Run(context.Background(), registry.Input{
		TaskID: "t", Workdir: t.TempDir(), Params: map[string]any{},
	}, &collectEmitter{})
	if err == nil {
		t.Fatal("targets kosong = nil error, ingin ditolak")
	}
}

func TestCookieAuditNoCookiesNotes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "no cookies here")
	}))
	t.Cleanup(srv.Close)

	out, _, _ := runCookieAuditTool(t, map[string]any{"targets": srv.URL})
	if out.Summary.Counters["cookies"] != 0 {
		t.Fatalf("cookies = %d, ingin 0", out.Summary.Counters["cookies"])
	}
	joined := strings.Join(out.Summary.Notes, " ")
	if !strings.Contains(joined, "tidak ada Set-Cookie") {
		t.Errorf("notes tidak menjelaskan kondisi kosong: %v", out.Summary.Notes)
	}
}

// ---------------------------------------------------------------------------
// fuzz
// ---------------------------------------------------------------------------

func FuzzJoinTargetPath(f *testing.F) {
	f.Add("http://h.example/", "/login")
	f.Add("https://h.example:8443/", "/x?y=1")
	f.Add("http://h.example/", "http://evil.example/")
	f.Add("bukan url", "/x")
	f.Add("http://h.example/", "//x")

	f.Fuzz(func(t *testing.T, target, path string) {
		out := joinTargetPath(target, path)
		if out == "" {
			return
		}
		u, err := url.Parse(out)
		if err != nil {
			t.Fatalf("joinTargetPath menghasilkan URL tak-parse-able: %q dari (%q, %q)", out, target, path)
		}
		// Invarian: host TIDAK PERNAH berubah dari target asli.
		orig, err := url.Parse(target)
		if err != nil {
			t.Fatalf("target tak-parse-able lolos: %q", target)
		}
		if u.Hostname() != orig.Hostname() {
			t.Fatalf("host berubah: %q → %q", orig.Hostname(), u.Hostname())
		}
	})
}
