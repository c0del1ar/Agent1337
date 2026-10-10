package tools

// Test urlscan_search: API urlscan.io diganti httptest via var urlscanBase.
// Query dinormalisasi (domain:/ip:), hasil scan didedup+diurut+dipotong di
// limit, dan baris "scan" mempertahankan URL asli untuk chaining. Plus
// kasus IPv6 loopback, determinisme, dan fuzzer parser+filter.

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"agent1337/internal/registry"
)

// urlscanFixture bentuk asli respons search API (subset yang dipakai).
const urlscanFixture = `{"results":[
 {"_id":"scan-aaa","task":{"url":"https://example.com/"},"page":{"url":"https://example.com/","ip":"93.184.216.34","asn":"AS15133","asnname":"EDGECAST","server":"nginx","status":"200","title":"Example"},"result":"https://urlscan.io/api/v1/result/scan-aaa/","screenshot":"https://urlscan.io/screenshots/scan-aaa.png"},
 {"_id":"scan-bbb","task":{"url":"https://example.com/admin"},"page":{"url":"https://example.com/admin","ip":"93.184.216.34","asn":"AS15133","asnname":"EDGECAST","server":"nginx","status":"403","title":"Forbidden"},"result":"https://urlscan.io/api/v1/result/scan-bbb/","screenshot":""},
 {"_id":"scan-dup","task":{"url":"https://example.com/"},"page":{"url":"https://example.com/","ip":"93.184.216.34"},"result":"","screenshot":""},
 {"_id":"scan-taskonly","task":{"url":"http://example.com:8080/old.php"},"page":{},"result":"","screenshot":""},
 {"_id":"scan-empty","task":{"url":""},"page":{"url":""},"result":"","screenshot":""}
],"total":42,"took":10}`

func withURLScan(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	old := urlscanBase
	urlscanBase = srv.URL
	t.Cleanup(func() { urlscanBase = old })
	return srv
}

func TestUrlscanSearchRun(t *testing.T) {
	var mu sync.Mutex
	var queries []string
	withURLScan(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		queries = append(queries, r.URL.Query().Get("q"))
		mu.Unlock()
		switch r.URL.Query().Get("q") {
		case "domain:example.com":
			fmt.Fprint(w, urlscanFixture)
		case "ip:203.0.113.9":
			fmt.Fprint(w, `{"results":[],"total":0,"took":5}`)
		case "domain:rate.example":
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	})

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := UrlscanSearch().Run(context.Background(), registry.Input{
		TaskID: "t_us", Workdir: workdir,
		Params: map[string]any{
			"targets":    []string{"example.com", "203.0.113.9", "rate.example", "bukan target"},
			"limit":      int64(2),
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["targets"] != 4 || out.Summary.Counters["scans"] != 1 ||
		out.Summary.Counters["none"] != 1 || out.Summary.Counters["results"] != 2 ||
		out.Summary.Counters["invalid"] != 1 || out.Summary.Counters["errors"] != 1 ||
		out.Summary.Counters["rate_limited"] != 1 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}

	// Query ternormalisasi: domain → domain:<host>, IP → ip:<addr>.
	if len(queries) != 3 {
		t.Fatalf("queries = %v, ingin 3 (invalid tidak di-query)", queries)
	}
	wantQ := map[string]bool{"domain:example.com": true, "ip:203.0.113.9": true, "domain:rate.example": true}
	for _, q := range queries {
		if !wantQ[q] {
			t.Errorf("query tidak terduga: %q", q)
		}
	}

	// Rows: baris target + baris scan (URL asli, urut, dedup, cap limit=2).
	var rows []string
	for _, r := range em.rows {
		rows = append(rows, r.Target+"|"+r.State)
	}
	want := []string{
		"203.0.113.9|none",
		"bukan target|invalid",
		"example.com|scans",
		"http://example.com:8080/old.php|scan",
		"https://example.com/|scan",
		"rate.example|error",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows = %v, ingin %v", rows, want)
	}

	// Detail baris scans: total + jumlah ditampilkan + truncated.
	if !strings.Contains(em.rows[2].Detail, "42 scan") || !strings.Contains(em.rows[2].Detail, "2 ditampilkan") ||
		!strings.Contains(em.rows[2].Detail, "dipotong") {
		t.Errorf("detail scans = %q", em.rows[2].Detail)
	}
	// Baris scan memuat IP/ASN/server untuk konteks.
	if !strings.Contains(em.rows[4].Detail, "93.184.216.34") || !strings.Contains(em.rows[4].Detail, "AS15133") ||
		!strings.Contains(em.rows[4].Detail, "nginx") {
		t.Errorf("detail scan kehilangan konteks: %q", em.rows[4].Detail)
	}

	raw, err := os.ReadFile(filepath.Join(workdir, "urlscan_scans.json"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	for _, wantJSON := range []string{"scan-aaa", "EDGECAST", `"state": "none"`, `"truncated": true`} {
		if !strings.Contains(string(raw), wantJSON) {
			t.Errorf("artifact tidak memuat %q", wantJSON)
		}
	}
}

func TestUrlscanSearchNormalization(t *testing.T) {
	var mu sync.Mutex
	var queries []string
	withURLScan(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		queries = append(queries, r.URL.Query().Get("q"))
		mu.Unlock()
		fmt.Fprint(w, `{"results":[],"total":0,"took":1}`)
	})

	em := &collectEmitter{}
	_, err := UrlscanSearch().Run(context.Background(), registry.Input{
		TaskID: "t_us2", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    []string{"https://Example.COM:8443/path?q=1", "example.com.", "1.1.1.1", "2001:db8::1"},
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// Skema/port/path dibuang, host di-lowercase, trailing dot dibuang,
	// IP dikanonikalisasi.
	want := map[string]int{"domain:example.com": 2, "ip:1.1.1.1": 1, "ip:2001:db8::1": 1}
	got := map[string]int{}
	for _, q := range queries {
		got[q]++
	}
	if len(queries) != 4 {
		t.Fatalf("queries = %v, ingin 4", queries)
	}
	for q, n := range want {
		if got[q] != n {
			t.Errorf("query %q = %d, ingin %d (semua: %v)", q, got[q], n, queries)
		}
	}
}

func TestUrlscanSearchIPv6Loopback(t *testing.T) {
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("listener IPv6 loopback tidak tersedia: %v", err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, urlscanFixture)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })

	old := urlscanBase
	urlscanBase = "http://" + ln.Addr().String()
	t.Cleanup(func() { urlscanBase = old })

	em := &collectEmitter{}
	out, err := UrlscanSearch().Run(context.Background(), registry.Input{
		TaskID: "t_us_v6", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"example.com"}, "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["results"] != 3 {
		t.Fatalf("results = %d via [::1]", out.Summary.Counters["results"])
	}
}

func TestUrlscanSearchDeterminism(t *testing.T) {
	withURLScan(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, urlscanFixture)
	})
	run := func(order []string) []string {
		em := &collectEmitter{}
		_, err := UrlscanSearch().Run(context.Background(), registry.Input{
			TaskID: "t_det", Workdir: t.TempDir(),
			Params: map[string]any{"targets": order, "timeout_ms": int64(3000), "concurrency": int64(2)},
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
	a := run([]string{"c.example", "a.example", "b.example"})
	b := run([]string{"b.example", "c.example", "a.example"})
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatalf("dua run berbeda:\n%v\nvs\n%v", a, b)
	}
}

func TestUrlscanScanRowsDedupSortCap(t *testing.T) {
	data, err := parseURLScanResponse([]byte(urlscanFixture))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	rows, truncated := urlscanScanRows(data, 2)
	if len(rows) != 2 || !truncated {
		t.Fatalf("rows = %d truncated=%v, ingin 2/true", len(rows), truncated)
	}
	// Urut URL; dedup membuang scan-dup; entri kosong dibuang.
	if rows[0].URL != "http://example.com:8080/old.php" || rows[1].URL != "https://example.com/" {
		t.Fatalf("rows = %+v", rows)
	}
	// Tanpa cap: 3 URL unik (dup + empty dibuang).
	all, trunc2 := urlscanScanRows(data, 10)
	if len(all) != 3 || trunc2 {
		t.Fatalf("all = %d trunc=%v, ingin 3/false", len(all), trunc2)
	}
}

// FuzzURLScanParse: parser + dedup/sort/cap harus tahan input acak.
func FuzzURLScanParse(f *testing.F) {
	f.Add(urlscanFixture)
	f.Add(`{"results":[],"total":0}`)
	f.Add(`{"results":[{"page":{"url":"https://x"}}],"total":1}`)
	f.Add(`{"results":"not-array"}`)
	f.Add(`{"results":[{"page":{"url":"https://x"}},`)
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		data, err := parseURLScanResponse([]byte(s))
		if err != nil {
			return
		}
		rows, _ := urlscanScanRows(data, 5)
		if len(rows) > 5 {
			t.Fatalf("cap dilanggar: %d", len(rows))
		}
		for i := 1; i < len(rows); i++ {
			if rows[i-1].URL > rows[i].URL {
				t.Fatalf("tidak terurut: %s > %s", rows[i-1].URL, rows[i].URL)
			}
		}
	})
}
