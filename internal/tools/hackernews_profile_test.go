package tools

// Test hackernews_profile: API Algolia diganti httptest via var
// hackernewsAPIBase. Kasus kunci: quirk HTTP 500 untuk user tidak ada —
// dikonfirmasi lewat endpoint pencarian (200 + 0 hit = not_found, ada
// hit = profil terdegradasi). about berisi HTML (&#x27; dsb).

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

const hackernewsFixtureUser = `{"username":"pg","about":"<p>Bug fixer. Creator of <a href=\"https://example.com\">Y Combinator</a>. It&#x27;s fine.</p>","karma":155631}`

const hackernewsFixtureStories = `{"hits":[
	{"objectID":"1001","title":"Launch HN: Foo","created_at":"2026-10-01T00:00:00Z","points":250,"num_comments":80},
	{"objectID":"1002","title":"Ask HN: Bar","created_at":"2026-09-01T00:00:00Z","points":10,"num_comments":5}
],"nbHits":2}`

const hackernewsFixtureComments = `{"hits":[
	{"objectID":"2001","story_title":"On Lisp","created_at":"2026-10-02T00:00:00Z","points":null,"num_comments":null},
	{"objectID":"2002","story_title":"Go 1.25","created_at":"2026-09-20T00:00:00Z"}
],"nbHits":2}`

func withHackernews(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	old := hackernewsAPIBase
	hackernewsAPIBase = srv.URL
	t.Cleanup(func() { hackernewsAPIBase = old })
	return srv
}

func TestHackernewsProfileRun(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/users/pg", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Errorf("User-Agent kosong")
		}
		fmt.Fprint(w, hackernewsFixtureUser)
	})
	mux.HandleFunc("/api/v1/search_by_date", func(w http.ResponseWriter, r *http.Request) {
		tags := r.URL.Query().Get("tags")
		switch {
		case strings.Contains(tags, "author_pg") && strings.Contains(tags, "story"):
			fmt.Fprint(w, hackernewsFixtureStories)
		case strings.Contains(tags, "author_pg") && strings.Contains(tags, "comment"):
			fmt.Fprint(w, hackernewsFixtureComments)
		default:
			fmt.Fprint(w, `{"hits":[]}`)
		}
	})
	withHackernews(t, mux)

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := HackernewsProfile().Run(context.Background(), registry.Input{
		TaskID: "t_hn", Workdir: workdir,
		Params: map[string]any{
			"targets":    []string{"pg"},
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["profiles"] != 1 || out.Summary.Counters["stories"] != 2 ||
		out.Summary.Counters["comments"] != 2 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}

	var rows []string
	for _, r := range em.rows {
		rows = append(rows, r.Target+"|"+r.State)
	}
	want := []string{
		"pg|profile",
		"https://news.ycombinator.com/item?id=1001|story",
		"https://news.ycombinator.com/item?id=1002|story",
		"https://news.ycombinator.com/item?id=2001|comment",
		"https://news.ycombinator.com/item?id=2002|comment",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows = %v\n ingin %v", rows, want)
	}
	if !strings.Contains(em.rows[0].Detail, "karma=155631") {
		t.Errorf("detail profil = %q", em.rows[0].Detail)
	}
	// about HTML dibersihkan; entitas &#x27; ter-unescape; tag hilang.
	if strings.Contains(em.rows[0].Detail, "<p>") || strings.Contains(em.rows[0].Detail, "&#x27;") {
		t.Errorf("detail masih mengandung HTML: %q", em.rows[0].Detail)
	}
	if !strings.Contains(em.rows[0].Detail, "It's fine.") {
		t.Errorf("entitas tidak ter-unescape: %q", em.rows[0].Detail)
	}
	if !strings.Contains(em.rows[1].Detail, "Launch HN: Foo — 250 poin — 80 komentar") {
		t.Errorf("detail story = %q", em.rows[1].Detail)
	}
	if !strings.Contains(em.rows[3].Detail, "pada On Lisp") {
		t.Errorf("detail comment = %q", em.rows[3].Detail)
	}
	raw, err := os.ReadFile(filepath.Join(workdir, "hackernews_profiles.json"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(raw), "155631") {
		t.Errorf("artifact tidak memuat karma: %s", raw)
	}
}

// Quirk Algolia: user tidak ada → HTTP 500 (bukan 404). Bila kedua query
// aktivitas 200 + 0 hit → not_found.
func TestHackernewsMissingUser500Quirk(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/users/ghost", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprint(w, "<html>error</html>")
	})
	mux.HandleFunc("/api/v1/search_by_date", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"hits":[],"nbHits":0}`)
	})
	withHackernews(t, mux)

	em := &collectEmitter{}
	out, err := HackernewsProfile().Run(context.Background(), registry.Input{
		TaskID: "t_hn_500", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"ghost"}, "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["not_found"] != 1 || out.Summary.Counters["errors"] != 0 {
		t.Fatalf("counters = %v — 500 + 0 hit harus not_found", out.Summary.Counters)
	}
	if em.rows[0].State != "not_found" {
		t.Fatalf("state = %q", em.rows[0].State)
	}
}

// Quirk Algolia: 500 tapi ADA aktivitas → profil terdegradasi (karma
// tidak tersedia, aktivitas tetap dilaporkan).
func TestHackernewsDegradedProfile(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/users/degraded", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	mux.HandleFunc("/api/v1/search_by_date", func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Query().Get("tags"), "comment") {
			fmt.Fprint(w, hackernewsFixtureComments)
			return
		}
		fmt.Fprint(w, `{"hits":[],"nbHits":0}`)
	})
	withHackernews(t, mux)

	em := &collectEmitter{}
	out, err := HackernewsProfile().Run(context.Background(), registry.Input{
		TaskID: "t_hn_deg", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"degraded"}, "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["profiles"] != 1 || out.Summary.Counters["comments"] != 2 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}
	if !strings.Contains(em.rows[0].Detail, "profil tidak tersedia") {
		t.Errorf("detail = %q, harus menandai profil terdegradasi", em.rows[0].Detail)
	}
}

// 500 + pencarian gagal juga → error (bukan not_found palsu).
func TestHackernewsSearchFailureIsError(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/users/unknown", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	mux.HandleFunc("/api/v1/search_by_date", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	})
	withHackernews(t, mux)
	em := &collectEmitter{}
	out, err := HackernewsProfile().Run(context.Background(), registry.Input{
		TaskID: "t_hn_err", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"unknown"}, "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["errors"] != 1 || out.Summary.Counters["not_found"] != 0 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}
}

func TestHackernewsInvalidUsername(t *testing.T) {
	withHackernews(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("request terkirim untuk username invalid: %s", r.URL)
	}))
	em := &collectEmitter{}
	out, err := HackernewsProfile().Run(context.Background(), registry.Input{
		TaskID: "t_hn_inv", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"a b", "x/y", "c,d"}, "timeout_ms": int64(2000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["errors"] != 3 {
		t.Fatalf("errors = %d", out.Summary.Counters["errors"])
	}
}

func TestHackernewsDeterminism(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/users/", func(w http.ResponseWriter, r *http.Request) {
		u := strings.TrimPrefix(r.URL.Path, "/api/v1/users/")
		fmt.Fprintf(w, `{"username":%q,"about":"x","karma":1}`, u)
	})
	mux.HandleFunc("/api/v1/search_by_date", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"hits":[]}`)
	})
	withHackernews(t, mux)
	run := func(targets []string) []string {
		em := &collectEmitter{}
		_, err := HackernewsProfile().Run(context.Background(), registry.Input{
			TaskID: "t_det", Workdir: t.TempDir(),
			Params: map[string]any{"targets": targets, "timeout_ms": int64(3000), "concurrency": int64(3)},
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
	a := run([]string{"b", "a", "c"})
	b := run([]string{"c", "a", "b"})
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatalf("dua run berbeda:\n%v\nvs\n%v", a, b)
	}
}

// FuzzHackernewsUsernameValidation: validator tidak boleh meloloskan
// karakter yang bisa menyusup ke path/query URL.
func FuzzHackernewsUsernameValidation(f *testing.F) {
	f.Add("pg")
	f.Add("a/b")
	f.Add("a?b=1")
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		if !hackernewsUsernameValid(s) {
			return
		}
		if strings.ContainsAny(s, " \t/@?#%&,") {
			t.Fatalf("username tidak aman: %q", s)
		}
	})
}
