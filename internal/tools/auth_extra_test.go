package tools

// Invarian replay sesi (issue #28): header hanya dari Extra (bukan
// param), request membawanya, nilai sesi TIDAK PERNAH muncul di
// row/artifact tersimpan (echo server ditopengi), dan task recovery
// tanpa header menolak jalan.

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

const testSession = "sess=topsecret123"

func authFixture(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != testSession {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte("login required"))
			return
		}
		// Judul meng-echo cookie — harus ditopengi di row.
		_, _ = w.Write([]byte("<html><title>welcome " + testSession + "</title><body>private</body></html>"))
	}))
}

func portOf(t *testing.T, srvURL string) string {
	t.Helper()
	_, port, err := net.SplitHostPort(strings.TrimPrefix(srvURL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	return port
}

func runHTTPProbeAuth(t *testing.T, srvURL string, extra map[string]any) ([]registry.Row, error) {
	t.Helper()
	// http_probe memakai hostlist + ports — pecah URL fixture.
	host := strings.TrimPrefix(strings.TrimPrefix(srvURL, "http://"), "https://")
	hostPart, portPart, _ := net.SplitHostPort(host)
	var rows []registry.Row
	_, err := HTTPProbe().Run(context.Background(), registry.Input{
		// Workdir wajib: tanpa ini http_probe menulis report ke CWD.
		Workdir: t.TempDir(),
		Params: map[string]any{
			"targets": []string{hostPart}, "ports": portPart,
			"timeout_ms": int64(3000), "auth_profile": "admin",
		},
		Extra: extra,
	}, rowCollector{&rows})
	return rows, err
}

func TestAuthReplayHeaderAppliedAndMasked(t *testing.T) {
	srv := authFixture(t)
	defer srv.Close()

	withAuth := map[string]any{"auth_header": registry.AuthHeader{Name: "Cookie", Value: testSession}}
	rows, err := runHTTPProbeAuth(t, srv.URL, withAuth)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	found := false
	for _, r := range rows {
		if r.State != "responded" {
			continue
		}
		found = true
		if !strings.Contains(r.Detail, "200") {
			t.Errorf("dengan sesi harus 200: %s", r.Detail)
		}
		if strings.Contains(r.Detail, testSession) || strings.Contains(r.Extra, testSession) {
			t.Errorf("nilai sesi bocor di row: %s / %s", r.Detail, r.Extra)
		}
		if !strings.Contains(r.Detail, authMask) && !strings.Contains(r.Extra, authMask) {
			t.Errorf("echo sesi harus ditopengi: %s / %s", r.Detail, r.Extra)
		}
	}
	if !found {
		t.Fatalf("tidak ada baris responded: %v", rows)
	}

	// Tanpa sesi (param auth_profile pun tidak ada): 401 — perbedaan
	// terlihat, sesi terbukti dipakai pada run pertama.
	var anon []registry.Row
	_, err = HTTPProbe().Run(context.Background(), registry.Input{
		Workdir: t.TempDir(),
		Params: map[string]any{
			"targets": []string{"127.0.0.1"}, "ports": portOf(t, srv.URL),
			"timeout_ms": int64(3000),
		},
	}, rowCollector{&anon})
	if err != nil {
		t.Fatalf("run anonim: %v", err)
	}
	sawAnon := false
	for _, r := range anon {
		if strings.Contains(r.Detail, "401") {
			sawAnon = true
		}
	}
	if !sawAnon {
		t.Errorf("tanpa sesi harus 401: %v", anon)
	}
}

func TestRequireAuthResolvedRejectsRecoveredTask(t *testing.T) {
	// Param auth_profile tanpa Extra (task recovery setelah restart).
	err := requireAuthResolved(registry.Input{Params: map[string]any{"auth_profile": "admin"}})
	if err == nil || !strings.Contains(err.Error(), "restart") {
		t.Fatalf("recovery tanpa header harus ditolak jujur: %v", err)
	}
	// Tanpa param auth_profile: bebas.
	if err := requireAuthResolved(registry.Input{Params: map[string]any{}}); err != nil {
		t.Errorf("tanpa auth_profile tidak boleh ditolak: %v", err)
	}
}

func TestMaskAuthNoopWithoutHeader(t *testing.T) {
	if got := maskAuth("plain", nil); got != "plain" {
		t.Errorf("maskAuth tanpa header mengubah teks: %q", got)
	}
	if got := maskAuth("v="+testSession, map[string]any{"auth_header": registry.AuthHeader{Name: "Cookie", Value: testSession}}); strings.Contains(got, testSession) {
		t.Errorf("mask gagal: %q", got)
	}
}

// TestAuthReplayWebCrawlGatedPage: web_crawl dengan header sesi menjangkau
// halaman di balik login; anonim tidak. Butuh Chromium (pola test crawl
// lain: skip bila tidak tersedia).
func TestAuthReplayWebCrawlGatedPage(t *testing.T) {
	requireChromium(t)
	const secret = "sess=crawlsession42"
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != secret {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte("<html><title>login</title></html>"))
			return
		}
		_, _ = w.Write([]byte("<html><title>private " + secret + "</title><a href='/p2'>next</a></html>"))
	})
	mux.HandleFunc("/p2", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != secret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte("<html><title>page2</title></html>"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	run := func(extra map[string]any) []registry.Row {
		var rows []registry.Row
		out, err := WebCrawl().Run(context.Background(), registry.Input{
			// Workdir wajib: tanpa ini artifact crawl (crawl-report.jsonl)
			// ditulis relatif ke CWD — bocor ke folder source (ticket #64
			// menemukannya saat full suite).
			Workdir: t.TempDir(),
			Params: map[string]any{
				"targets": []string{srv.URL}, "max_pages": int64(5),
				"max_depth": int64(1), "concurrency": int64(1), "timeout_ms": int64(20000),
				"auth_profile": "admin",
			},
			Extra: extra,
		}, rowCollector{&rows})
		if err != nil {
			t.Fatalf("web_crawl: %v", err)
		}
		_ = out
		return rows
	}

	withAuth := map[string]any{"auth_header": registry.AuthHeader{Name: "Cookie", Value: secret}}
	var saw401with, sawPrivate bool
	rows := run(withAuth)
	for _, r := range rows {
		if strings.Contains(r.Detail, "401") {
			saw401with = true
		}
		if strings.Contains(r.Detail, "private") {
			sawPrivate = true
		}
		if strings.Contains(r.Detail, secret) || strings.Contains(r.Extra, secret) {
			t.Errorf("sesi bocor dari web_crawl: %s / %s", r.Detail, r.Extra)
		}
	}
	if saw401with || !sawPrivate {
		t.Errorf("dengan sesi harus menjangkau halaman privat (401=%v private=%v rows=%+v)", saw401with, sawPrivate, rows)
	}

	// Anonim (tanpa param sesi): semua 401.
	var anonPrivate bool
	var anonRows []registry.Row
	anonOut, err := WebCrawl().Run(context.Background(), registry.Input{
		Workdir: t.TempDir(),
		Params: map[string]any{
			"targets": []string{srv.URL}, "max_pages": int64(5),
			"max_depth": int64(1), "concurrency": int64(1), "timeout_ms": int64(20000),
		},
	}, rowCollector{&anonRows})
	if err != nil {
		t.Fatalf("web_crawl anonim: %v", err)
	}
	for _, s := range anonOut.Summary.Samples {
		if strings.Contains(s, "private") {
			anonPrivate = true
		}
	}
	for _, r := range anonRows {
		if strings.Contains(r.Detail, "private") {
			anonPrivate = true
		}
	}
	if anonPrivate {
		t.Error("run anonim tidak boleh menjangkau halaman privat")
	}
}
