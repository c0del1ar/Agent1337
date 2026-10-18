package tools

// Test web_search: provider diganti server httptest (base URL adalah var
// atau env), jadi seluruh alur parsing/dedupe/error diuji offline.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

func withWebSearchBase(t *testing.T, name string, value string) {
	t.Helper()
	switch name {
	case "duckduckgo":
		old := webSearchDuckDuckGoBase
		webSearchDuckDuckGoBase = value
		t.Cleanup(func() { webSearchDuckDuckGoBase = old })
	case "brave":
		old := webSearchBraveBase
		webSearchBraveBase = value
		t.Cleanup(func() { webSearchBraveBase = old })
	case "google":
		old := webSearchGoogleBase
		webSearchGoogleBase = value
		t.Cleanup(func() { webSearchGoogleBase = old })
	default:
		t.Fatalf("base tidak dikenal: %s", name)
	}
}

// ddgFixture meniru markup hasil DuckDuckGo (satu lewat redirect /l/).
const ddgFixture = `<html><body>
<div class="result results_links results_links_deep web-result">
  <div class="links_main links_deep result__body">
    <h2 class="result__title">
      <a rel="nofollow" class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fexample.com%2Falice&amp;rut=abc">Alice Example</a>
    </h2>
    <a class="result__snippet" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fexample.com%2Falice">Alice is a security engineer.</a>
  </div>
</div>
<div class="result results_links results_links_deep web-result">
  <div class="links_main links_deep result__body">
    <h2 class="result__title"><a class="result__a" href="https://github.com/alice">alice (Alice)</a></h2>
    <div class="result__snippet">GitHub profile of alice.</div>
  </div>
</div>
</body></html>`

func TestWebSearchDuckDuckGoParsesResults(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/html/" {
			t.Errorf("path = %s, ingin /html/", r.URL.Path)
		}
		gotQuery = r.URL.Query().Get("q")
		fmt.Fprint(w, ddgFixture)
	}))
	t.Cleanup(srv.Close)
	withWebSearchBase(t, "duckduckgo", srv.URL)

	em := &collectEmitter{}
	workdir := t.TempDir()
	out, err := WebSearch().Run(context.Background(), registry.Input{
		TaskID: "t_ws", Workdir: workdir,
		Params: map[string]any{
			"queries":     "Alice Example",
			"provider":    "duckduckgo",
			"dork":        "none",
			"max_results": int64(10),
			"timeout_ms":  int64(5000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if gotQuery != "Alice Example" {
		t.Fatalf("q = %q, ingin %q", gotQuery, "Alice Example")
	}
	if out.Summary.Counters["queries"] != 1 || out.Summary.Counters["results"] != 2 {
		t.Fatalf("counters = %v, ingin 1 query / 2 results", out.Summary.Counters)
	}
	// Baris: 1 baris query + 2 baris result.
	if len(em.rows) != 3 {
		t.Fatalf("rows = %d, ingin 3: %+v", len(em.rows), em.rows)
	}
	if em.rows[0].State != "results" {
		t.Errorf("baris query state = %s, ingin results", em.rows[0].State)
	}
	if em.rows[1].Target != "https://example.com/alice" || em.rows[1].State != "result" {
		t.Errorf("baris 1 = %+v, ingin URL redirect ter-decode + state result", em.rows[1])
	}
	if em.rows[1].Detail != "Alice Example" {
		t.Errorf("detail = %q, ingin judul", em.rows[1].Detail)
	}
	var extra map[string]any
	if err := json.Unmarshal([]byte(em.rows[1].Extra), &extra); err != nil {
		t.Fatalf("extra JSON: %v", err)
	}
	if extra["snippet"] != "Alice is a security engineer." {
		t.Errorf("snippet = %v", extra["snippet"])
	}
	if em.rows[2].Target != "https://github.com/alice" {
		t.Errorf("baris 2 target = %s", em.rows[2].Target)
	}

	for _, name := range []string{"web-search.txt", "web-search.jsonl"} {
		if _, err := os.Stat(filepath.Join(workdir, name)); err != nil {
			t.Fatalf("artifact %s: %v", name, err)
		}
	}
	if len(out.Artifacts) != 2 {
		t.Fatalf("artifacts = %+v, ingin 2", out.Artifacts)
	}
}

func TestWebSearchSearxngDedupesAndCapsDomain(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" {
			t.Errorf("path = %s, ingin /search", r.URL.Path)
		}
		if r.URL.Query().Get("format") != "json" {
			t.Errorf("format = %s, ingin json", r.URL.Query().Get("format"))
		}
		fmt.Fprint(w, `{"results":[
			{"title":"A","url":"https://example.com/a","content":"snip a","engine":"google"},
			{"title":"A utm","url":"https://example.com/a?utm_source=x","content":"dup","engine":"bing"},
			{"title":"B","url":"https://example.com/b","content":"snip b","engine":"google"},
			{"title":"C","url":"https://example.com/c","content":"snip c","engine":"bing"},
			{"title":"D over cap","url":"https://example.com/d","content":"over","engine":"google"},
			{"title":"Other","url":"https://other.org/x","content":"snip x","engine":"duckduckgo"}
		]}`)
	}))
	t.Cleanup(srv.Close)
	t.Setenv(webSearchEnvSearxngURL, srv.URL)

	em := &collectEmitter{}
	out, err := WebSearch().Run(context.Background(), registry.Input{
		TaskID: "t_ws", Workdir: t.TempDir(),
		Params: map[string]any{
			"queries": "alice", "provider": "searxng",
			"max_results": int64(10), "timeout_ms": int64(5000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// 1 baris query + 4 hasil (a, b, c, other.org/x).
	if len(em.rows) != 5 {
		t.Fatalf("rows = %d, ingin 5: %+v", len(em.rows), em.rows)
	}
	if out.Summary.Counters["results"] != 4 {
		t.Fatalf("results = %d, ingin 4", out.Summary.Counters["results"])
	}
	var targets []string
	for _, r := range em.rows[1:] {
		targets = append(targets, r.Target)
	}
	want := []string{
		"https://example.com/a",
		"https://example.com/b",
		"https://example.com/c",
		"https://other.org/x",
	}
	if strings.Join(targets, "\n") != strings.Join(want, "\n") {
		t.Fatalf("targets = %v, ingin %v", targets, want)
	}
	if !strings.Contains(em.rows[0].Detail, "2 duplikat") {
		t.Errorf("detail = %q, ingin menyebut 2 duplikat/berlebih", em.rows[0].Detail)
	}
}

func TestWebSearchDorkPresetAndSanitize(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query().Get("q")
		fmt.Fprint(w, `<html><body></body></html>`)
	}))
	t.Cleanup(srv.Close)
	withWebSearchBase(t, "duckduckgo", srv.URL)

	em := &collectEmitter{}
	_, err := WebSearch().Run(context.Background(), registry.Input{
		TaskID: "t_ws", Workdir: t.TempDir(),
		Params: map[string]any{
			"queries": "Jane \"Doe\"\\", "provider": "duckduckgo",
			"dork": "linkedin", "timeout_ms": int64(5000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := `site:linkedin.com/in "Jane Doe"`
	if gotQuery != want {
		t.Fatalf("q = %q, ingin %q", gotQuery, want)
	}
}

func TestWebSearchBraveSendsKeyAndParses(t *testing.T) {
	var gotKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("X-Subscription-Token")
		fmt.Fprint(w, `{"web":{"results":[
			{"title":"Alice","url":"https://alice.example/","description":"about alice"}
		]}}`)
	}))
	t.Cleanup(srv.Close)
	withWebSearchBase(t, "brave", srv.URL)
	t.Setenv(webSearchEnvBraveKey, "test-key")

	em := &collectEmitter{}
	out, err := WebSearch().Run(context.Background(), registry.Input{
		TaskID: "t_ws", Workdir: t.TempDir(),
		Params: map[string]any{
			"queries": "alice", "provider": "brave", "timeout_ms": int64(5000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if gotKey != "test-key" {
		t.Fatalf("header key = %q", gotKey)
	}
	if out.Summary.Counters["results"] != 1 {
		t.Fatalf("results = %d", out.Summary.Counters["results"])
	}
}

func TestWebSearchGoogleCSE(t *testing.T) {
	var gotKey, gotCX string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.URL.Query().Get("key")
		gotCX = r.URL.Query().Get("cx")
		fmt.Fprint(w, `{"items":[{"title":"Alice","link":"https://alice.example/","snippet":"about alice"}]}`)
	}))
	t.Cleanup(srv.Close)
	withWebSearchBase(t, "google", srv.URL)
	t.Setenv(webSearchEnvGoogleKey, "k")
	t.Setenv(webSearchEnvGoogleCX, "cx-1")

	em := &collectEmitter{}
	out, err := WebSearch().Run(context.Background(), registry.Input{
		TaskID: "t_ws", Workdir: t.TempDir(),
		Params: map[string]any{
			"queries": "alice", "provider": "google_cse", "timeout_ms": int64(5000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if gotKey != "k" || gotCX != "cx-1" {
		t.Fatalf("key/cx = %q/%q", gotKey, gotCX)
	}
	if out.Summary.Counters["results"] != 1 {
		t.Fatalf("results = %d", out.Summary.Counters["results"])
	}
}

func TestWebSearchProviderErrorBecomesRow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	withWebSearchBase(t, "duckduckgo", srv.URL)

	em := &collectEmitter{}
	out, err := WebSearch().Run(context.Background(), registry.Input{
		TaskID: "t_ws", Workdir: t.TempDir(),
		Params: map[string]any{
			"queries": "alice", "provider": "duckduckgo", "timeout_ms": int64(5000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["errors"] != 1 {
		t.Fatalf("errors = %d, ingin 1", out.Summary.Counters["errors"])
	}
	if len(em.rows) != 1 || em.rows[0].State != "error" {
		t.Fatalf("rows = %+v, ingin satu baris error", em.rows)
	}
}

func TestWebSearchDuckDuckGoBlockDetected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body><div class="anomaly-modal">bots use DuckDuckGo too</div></body></html>`)
	}))
	t.Cleanup(srv.Close)
	withWebSearchBase(t, "duckduckgo", srv.URL)

	em := &collectEmitter{}
	out, err := WebSearch().Run(context.Background(), registry.Input{
		TaskID: "t_ws", Workdir: t.TempDir(),
		Params: map[string]any{
			"queries": "alice", "provider": "duckduckgo", "timeout_ms": int64(5000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["errors"] != 1 {
		t.Fatalf("errors = %d, ingin 1", out.Summary.Counters["errors"])
	}
	if !strings.Contains(em.rows[0].Detail, "CAPTCHA") {
		t.Fatalf("detail = %q, ingin menyebut CAPTCHA", em.rows[0].Detail)
	}
}

func TestWebSearchMissingProviderConfig(t *testing.T) {
	t.Setenv(webSearchEnvBraveKey, "")
	_, err := WebSearch().Run(context.Background(), registry.Input{
		TaskID: "t_ws", Workdir: t.TempDir(),
		Params: map[string]any{"queries": "alice", "provider": "brave"},
	}, &collectEmitter{})
	if err == nil || !strings.Contains(err.Error(), webSearchEnvBraveKey) {
		t.Fatalf("err = %v, ingin menyebut %s", err, webSearchEnvBraveKey)
	}
}

func TestWebSearchAutoPrefersSearxng(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"results":[{"title":"Alice","url":"https://alice.example/","content":"x","engine":"google"}]}`)
	}))
	t.Cleanup(srv.Close)
	t.Setenv(webSearchEnvSearxngURL, srv.URL)

	em := &collectEmitter{}
	out, err := WebSearch().Run(context.Background(), registry.Input{
		TaskID: "t_ws", Workdir: t.TempDir(),
		Params: map[string]any{"queries": "alice", "provider": "auto", "timeout_ms": int64(5000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["results"] != 1 {
		t.Fatalf("results = %d", out.Summary.Counters["results"])
	}
	if !strings.Contains(strings.Join(out.Summary.Notes, " "), "searxng") {
		t.Fatalf("notes = %v, ingin menyebut searxng", out.Summary.Notes)
	}
}

func TestWebSearchTooManyQueries(t *testing.T) {
	queries := strings.Join([]string{"1", "2", "3", "4", "5", "6", "7", "8", "9"}, "\n")
	_, err := WebSearch().Run(context.Background(), registry.Input{
		TaskID: "t_ws", Workdir: t.TempDir(),
		Params: map[string]any{"queries": queries, "provider": "duckduckgo"},
	}, &collectEmitter{})
	if err == nil || !strings.Contains(err.Error(), "maksimal") {
		t.Fatalf("err = %v, ingin error batas query", err)
	}
}

func TestSearchDedupeKey(t *testing.T) {
	cases := map[string]string{
		"https://Example.com/a?utm_source=x&b=1#frag": "https://example.com/a?b=1",
		"http://example.com/a/":                       "http://example.com/a/",
		"//example.com/a":                             "https://example.com/a",
		"javascript:alert(1)":                         "",
		"":                                            "",
	}
	for in, want := range cases {
		if got := searchDedupeKey(in); got != want {
			t.Errorf("searchDedupeKey(%q) = %q, ingin %q", in, got, want)
		}
	}
}

func TestSearchRegistrableDomain(t *testing.T) {
	cases := map[string]string{
		"https://news.bbc.co.uk/x": "bbc.co.uk",
		"https://a.example.com/":   "example.com",
		"https://192.0.2.10/x":     "192.0.2.10",
	}
	for in, want := range cases {
		if got := searchRegistrableDomain(in); got != want {
			t.Errorf("searchRegistrableDomain(%q) = %q, ingin %q", in, got, want)
		}
	}
}

func FuzzSanitizeSearchQuery(f *testing.F) {
	for _, seed := range []string{"alice", "Jane \"Doe\"", "a\nb\tc", "\x00\x01", strings.Repeat("x", 400)} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		out := sanitizeSearchQuery(raw)
		if strings.ContainsAny(out, "\"\\\n\r\t") {
			t.Fatalf("sanitasi menyisakan karakter terlarang: %q", out)
		}
		if len(out) > webSearchQueryCap {
			t.Fatalf("panjang %d melebihi cap %d", len(out), webSearchQueryCap)
		}
		if _, err := applySearchDork("person", raw); err != nil && out != "" {
			t.Fatalf("applySearchDork gagal untuk query valid: %v", err)
		}
	})
}

func FuzzSearchDedupeKey(f *testing.F) {
	for _, seed := range []string{"https://example.com/a", "//example.com", "not a url", ""} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		_ = searchDedupeKey(raw)
		_ = searchRegistrableDomain(raw)
	})
}
