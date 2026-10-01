package tools

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

func TestNormalizeURL(t *testing.T) {
	cases := map[string]string{
		"http://a.example/x#frag":  "http://a.example/x",
		"https://b.example":        "https://b.example/",
		"ftp://c.example/x":        "", // scheme tidak diizinkan
		"javascript:alert(1)":      "",
		"not a url":                "",
		"http://a.example/p?q=1#z": "http://a.example/p?q=1",
	}
	for in, want := range cases {
		if got := normalizeURL(in); got != want {
			t.Errorf("normalizeURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSlug(t *testing.T) {
	if got := slug("http://a.example/path/to/page"); got != "path_to_page" {
		t.Errorf("slug = %q", got)
	}
	if got := slug("http://a.example/"); got != "a.example" {
		t.Errorf("slug root = %q", got)
	}
}

// crawlFixture membuat situs 3 halaman + 1 link keluar host.
func crawlFixture(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<html><head><title>Home</title></head><body>
			<a href="/a">A</a> <a href="/b">B</a>
			<a href="https://example.invalid/out">external</a>
			<form method="post" action="/login"><input name="u"></form>
			</body></html>`)
	})
	mux.HandleFunc("/a", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><head><title>Page A</title></head><body><a href="/">home</a></body></html>`)
	})
	mux.HandleFunc("/b", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><head><title>Page B</title></head><body><a href="/c">C</a></body></html>`)
	})
	mux.HandleFunc("/c", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><head><title>Page C</title></head><body>leaf</body></html>`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func requireChromium(t *testing.T) {
	t.Helper()
	if _, err := findChromium(); err != nil {
		t.Skipf("Chromium tidak tersedia, lewati test crawl: %v", err)
	}
}

func TestWebCrawlCrawlsSameHostAndScreenshots(t *testing.T) {
	requireChromium(t)
	srv := crawlFixture(t)

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := WebCrawl().Run(context.Background(), registry.Input{
		TaskID: "t_crawl",
		Params: map[string]any{
			"targets":     []string{srv.URL + "/"},
			"max_depth":   int64(2),
			"max_pages":   int64(10),
			"same_host":   true,
			"screenshot":  true,
			"timeout_ms":  int64(15000),
			"concurrency": int64(2),
		},
		Workdir: workdir,
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	// 4 halaman (/, /a, /b, /c) — link external diabaikan (same_host).
	if out.Summary.Counters["pages"] < 3 {
		t.Fatalf("pages = %d, counters=%v", out.Summary.Counters["pages"], out.Summary.Counters)
	}
	if out.Summary.Counters["screenshots"] < 3 {
		t.Fatalf("screenshots = %d", out.Summary.Counters["screenshots"])
	}
	for _, f := range []string{"crawl-report.txt", "crawl-report.jsonl"} {
		if _, err := os.Stat(filepath.Join(workdir, f)); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(workdir, "pages"))
	if len(entries) < 3 {
		t.Fatalf("screenshot files = %d", len(entries))
	}
	// Pastikan PNG valid (magic bytes).
	var pngPath string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".png") {
			pngPath = filepath.Join(workdir, "pages", e.Name())
			break
		}
	}
	data, _ := os.ReadFile(pngPath)
	if len(data) < 8 || string(data[:4]) != "\x89PNG" {
		t.Fatalf("file bukan PNG valid: %s", pngPath)
	}
}

func TestWebCrawlMaxPages(t *testing.T) {
	requireChromium(t)
	srv := crawlFixture(t)
	out, err := WebCrawl().Run(context.Background(), registry.Input{
		TaskID: "t_crawl2",
		Params: map[string]any{
			"targets": []string{srv.URL + "/"}, "max_depth": int64(3),
			"max_pages": int64(2), "same_host": true, "screenshot": false,
			"timeout_ms": int64(15000),
		},
		Workdir: t.TempDir(),
	}, &collectEmitter{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if n := out.Summary.Counters["pages"]; n > 2 {
		t.Fatalf("pages = %d, max_pages=2 dilanggar", n)
	}
}
