package tools

// Test wayback_urls: CDX API diganti httptest via var waybackBase;
// parser CDX murni diuji langsung + fuzzer.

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

// withWayback menjalankan server lokal sebagai pengganti web.archive.org.
func withWayback(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	old := waybackBase
	waybackBase = srv.URL
	t.Cleanup(func() { waybackBase = old })
	return srv
}

func TestWaybackURLsArchived(t *testing.T) {
	var gotQuery string
	withWayback(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		fmt.Fprint(w, `[
			["original","timestamp","statuscode","mime_type","digest"],
			["https://example.test/admin","20200101000000","200","text/html","abc"],
			["https://example.test/admin","20210101000000","200","text/html","def"],
			["https://example.test/backup.zip","20190101000000","200","application/zip","ghi"],
			["https://example.test/gone","20180101000000","404","text/html","jkl"],
			["https://example.test/old?a=1#frag","20170101000000","302","text/html","mno"],
			["https://other.test/evil","20200101000000","200","text/html","pqr"]
		]`)
	})

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := WaybackURLs().Run(context.Background(), registry.Input{
		TaskID: "t_wb", Workdir: workdir,
		Params: map[string]any{
			"targets":    []string{"example.test"},
			"limit":      int64(100),
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// Query harus bentuk CDX: url=example.test/* & output=json & collapse.
	for _, want := range []string{"url=example.test%2F%2A", "output=json", "collapse=urlkey", "fl=original"} {
		if !strings.Contains(gotQuery, want) {
			t.Errorf("query %q tidak memuat %q", gotQuery, want)
		}
	}
	if out.Summary.Counters["archived"] != 1 || out.Summary.Counters["urls"] != 3 {
		t.Fatalf("counters = %v, ingin 1 archived / 3 url", out.Summary.Counters)
	}
	// Baris: domain + 3 URL. 404 difilter, domain lain difilter,
	// duplikat admin di-dedup, query string dibuang.
	var rows []string
	for _, r := range em.rows {
		rows = append(rows, r.Target+"|"+r.State)
	}
	want := []string{
		"example.test|archived",
		"https://example.test/admin|url",
		"https://example.test/backup.zip|url",
		"https://example.test/old|url",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows = %v, ingin %v", rows, want)
	}
	// Artifact txt memuat URL, jsonl memuat record.
	raw, err := os.ReadFile(filepath.Join(workdir, "wayback-urls.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "https://example.test/backup.zip") {
		t.Errorf("txt = %s", raw)
	}
	if _, err := os.Stat(filepath.Join(workdir, "wayback-urls.jsonl")); err != nil {
		t.Error(err)
	}
}

func TestWaybackURLsEmptyAndError(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/cdx/search/cdx", func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.RawQuery, "empty.test") {
			fmt.Fprint(w, `[]`)
			return
		}
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	withWayback(t, mux.ServeHTTP)

	em := &collectEmitter{}
	out, err := WaybackURLs().Run(context.Background(), registry.Input{
		TaskID: "t_wb2", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    []string{"empty.test", "down.test"},
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["none"] != 1 || out.Summary.Counters["errors"] != 1 {
		t.Fatalf("counters = %v, ingin 1 none / 1 error", out.Summary.Counters)
	}
	if len(em.rows) != 2 {
		t.Fatalf("rows = %+v", em.rows)
	}
}

func TestWaybackURLsLimitTruncation(t *testing.T) {
	withWayback(t, func(w http.ResponseWriter, r *http.Request) {
		var b strings.Builder
		b.WriteString(`[["original","timestamp","statuscode"]`)
		for i := 0; i < 30; i++ {
			fmt.Fprintf(&b, `,["https://example.test/page%d","20200101000000","200"]`, i)
		}
		b.WriteString(`]`)
		fmt.Fprint(w, b.String())
	})

	em := &collectEmitter{}
	out, err := WaybackURLs().Run(context.Background(), registry.Input{
		TaskID: "t_wb3", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    []string{"example.test"},
			"limit":      int64(30),
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["urls"] != 30 {
		t.Fatalf("urls = %d, ingin 30", out.Summary.Counters["urls"])
	}
	if !strings.Contains(em.rows[0].Detail, "dipotong") {
		t.Errorf("detail harus menandai truncation: %q", em.rows[0].Detail)
	}
}

func TestWaybackURLsDeterminism(t *testing.T) {
	withWayback(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[
			["original","statuscode"],
			["https://example.test/z","200"],
			["https://example.test/a","200"],
			["https://example.test/m","200"]
		]`)
	})
	run := func() []string {
		em := &collectEmitter{}
		_, err := WaybackURLs().Run(context.Background(), registry.Input{
			TaskID: "t_det", Workdir: t.TempDir(),
			Params: map[string]any{"targets": []string{"example.test"}, "timeout_ms": int64(3000)},
		}, em)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		var got []string
		for _, r := range em.rows {
			got = append(got, r.Target+"|"+r.State)
		}
		return got
	}
	a, b := run(), run()
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatalf("dua run berbeda:\n%v\nvs\n%v", a, b)
	}
	// URL terurut a, m, z.
	if len(a) != 4 || a[1] != "https://example.test/a|url" || a[3] != "https://example.test/z|url" {
		t.Fatalf("rows = %v", a)
	}
}

// ---- parser unit (murni) ----

func TestParseWaybackCDX(t *testing.T) {
	body := []byte(`[
		["original","timestamp","statuscode"],
		["https://example.test/a","1","200"],
		["https://example.test/a?x=1#frag","2","200"],
		["https://example.test/b","3","500"],
		["https://example.test/c","4","301"],
		["https://other.test/d","5","200"],
		["","6","200"]
	]`)
	urls, total, err := parseWaybackCDX(body, "example.test", 100)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	// Total menghitung semua baris data (termasuk yang difilter).
	if total != 6 {
		t.Fatalf("total = %d, ingin 6", total)
	}
	want := []string{"https://example.test/a", "https://example.test/c"}
	if len(urls) != len(want) || urls[0] != want[0] || urls[1] != want[1] {
		t.Fatalf("urls = %v, ingin %v (query/fragment dibuang, dedup, 500 difilter)", urls, want)
	}
}

func TestParseWaybackCDXEdgeCases(t *testing.T) {
	// Header alternatif "url".
	urls, _, err := parseWaybackCDX([]byte(`[["url"],["https://x.test/p"]]`), "x.test", 10)
	if err != nil || len(urls) != 1 {
		t.Fatalf("header url: %v %v", urls, err)
	}
	// JSON rusak.
	if _, _, err := parseWaybackCDX([]byte(`oops`), "x.test", 10); err == nil {
		t.Fatal("JSON rusak harus error")
	}
	// Array kosong.
	if urls, _, err := parseWaybackCDX([]byte(`[]`), "x.test", 10); err != nil || len(urls) != 0 {
		t.Fatalf("array kosong: %v %v", urls, err)
	}
	// Header tanpa kolom URL.
	if _, _, err := parseWaybackCDX([]byte(`[["timestamp"]]`), "x.test", 10); err == nil {
		t.Fatal("header tanpa kolom url harus error")
	}
	// Cap dipatuhi.
	var b strings.Builder
	b.WriteString(`[["original"]`)
	for i := 0; i < 10; i++ {
		fmt.Fprintf(&b, `,["https://x.test/%d"]`, i)
	}
	b.WriteString(`]`)
	urls, _, err = parseWaybackCDX([]byte(b.String()), "x.test", 3)
	if err != nil || len(urls) != 3 {
		t.Fatalf("cap: %v %v", urls, err)
	}
}

// FuzzWaybackCDX: JSON acak → parser tidak panic; cap selalu dipatuhi.
func FuzzWaybackCDX(f *testing.F) {
	f.Add(`[["original","statuscode"],["https://x.test/a","200"]]`)
	f.Add(`[]`)
	f.Add(`[["url"],["http://x.test/","301"]]`)
	f.Add(`{"a":1}`)
	f.Add(``)
	f.Add(`[["original"],["https://x.test/`)

	f.Fuzz(func(t *testing.T, body string) {
		urls, _, _ := parseWaybackCDX([]byte(body), "x.test", 50)
		if len(urls) > 50 {
			t.Fatalf("cap dilanggar: %d", len(urls))
		}
		for i := 1; i < len(urls); i++ {
			if urls[i-1] > urls[i] {
				t.Fatalf("urls tidak terurut: %v", urls)
			}
		}
	})
}
