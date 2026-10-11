package tools

// Test devto_profile: API dev.to diganti httptest via var devtoAPIBase.
// Fixture mengikuti bentuk asli hasil recon: user tidak ada → 404
// {"error":"not found"}; artikel user tidak ada → HTTP 200 [] (bukan
// error); joined_at berformat tampilan manusia.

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

func withDevto(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	old := devtoAPIBase
	devtoAPIBase = srv.URL
	t.Cleanup(func() { devtoAPIBase = old })
	return srv
}

func TestDevtoProfileRun(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/users/by_username", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Errorf("User-Agent kosong")
		}
		switch r.URL.Query().Get("url") {
		case "ben":
			fmt.Fprint(w, `{
				"type_of":"user","id":1,"username":"ben","name":"Ben Halpern",
				"twitter_username":"bendhalpern","github_username":"benhalpern",
				"summary":"A Canadian software developer who thinks he's funny.",
				"location":"NY","website_url":"http://benhalpern.com",
				"joined_at":"Dec 27, 2015","profile_image":"https://media2.dev.to/x.png"
			}`)
		case "noarticles":
			fmt.Fprint(w, `{
				"type_of":"user","id":2,"username":"noarticles","name":"No Articles",
				"summary":"","location":"","website_url":"","joined_at":"Jan 1, 2020"
			}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"error":"not found","status":404}`)
		}
	})
	mux.HandleFunc("/api/articles", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("username") {
		case "ben":
			if r.URL.Query().Get("per_page") != "5" {
				t.Errorf("per_page = %q", r.URL.Query().Get("per_page"))
			}
			fmt.Fprint(w, `[
				{"title":"First Post","description":"d","url":"https://dev.to/ben/first-post","published_at":"2026-10-05T13:03:51Z","published_timestamp":"2026-10-05T13:03:51Z","public_reactions_count":48,"comments_count":35,"reading_time_minutes":1,"tags":"discuss, jokes","language":"en"},
				{"title":"Second Post","url":"https://dev.to/ben/second-post","published_at":"2026-09-01T00:00:00Z","published_timestamp":"2026-09-01T00:00:00Z","public_reactions_count":5,"comments_count":2,"reading_time_minutes":3,"tags":"go"}
			]`)
		default:
			fmt.Fprint(w, `[]`) // user ada tanpa artikel → 200 [] (terverifikasi)
		}
	})
	withDevto(t, mux)

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := DevtoProfile().Run(context.Background(), registry.Input{
		TaskID: "t_devto", Workdir: workdir,
		Params: map[string]any{
			"targets":    []string{"ben", "noarticles", "ghost"},
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["profiles"] != 2 || out.Summary.Counters["not_found"] != 1 ||
		out.Summary.Counters["articles"] != 2 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}

	var rows []string
	for _, r := range em.rows {
		rows = append(rows, r.Target+"|"+r.State)
	}
	want := []string{
		"ben|profile",
		"https://dev.to/ben/first-post|article",
		"https://dev.to/ben/second-post|article",
		"ghost|not_found",
		"noarticles|profile",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows = %v\n ingin %v", rows, want)
	}
	if !strings.Contains(em.rows[0].Detail, "Ben Halpern") ||
		!strings.Contains(em.rows[0].Detail, "bergabung Dec 27, 2015") ||
		!strings.Contains(em.rows[0].Detail, "tw=@bendhalpern") ||
		!strings.Contains(em.rows[0].Detail, "gh=benhalpern") {
		t.Errorf("detail profil = %q", em.rows[0].Detail)
	}
	if !strings.Contains(em.rows[1].Detail, "First Post — ♥48 💬35 — 1 mnt") {
		t.Errorf("detail artikel = %q", em.rows[1].Detail)
	}
	raw, err := os.ReadFile(filepath.Join(workdir, "devto_profiles.json"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(raw), "First Post") {
		t.Errorf("artifact tidak memuat artikel: %s", raw)
	}
}

func TestDevtoRateLimit(t *testing.T) {
	withDevto(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	em := &collectEmitter{}
	out, err := DevtoProfile().Run(context.Background(), registry.Input{
		TaskID: "t_devto_429", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"ben"}, "timeout_ms": int64(2000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["errors"] != 1 || out.Summary.Counters["rate_limited"] != 1 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}
}

func TestDevtoInvalidUsername(t *testing.T) {
	withDevto(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("request terkirim untuk username invalid: %s", r.URL)
	}))
	em := &collectEmitter{}
	out, err := DevtoProfile().Run(context.Background(), registry.Input{
		TaskID: "t_devto_inv", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"a b", "x/y"}, "timeout_ms": int64(2000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["errors"] != 2 {
		t.Fatalf("errors = %d", out.Summary.Counters["errors"])
	}
}

func TestDevtoArticlesFailureTolerated(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/users/by_username", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"type_of":"user","id":1,"username":"ben","name":"Ben","joined_at":"Dec 27, 2015"}`)
	})
	mux.HandleFunc("/api/articles", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	withDevto(t, mux)
	em := &collectEmitter{}
	out, err := DevtoProfile().Run(context.Background(), registry.Input{
		TaskID: "t_devto_art", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"ben"}, "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// Profil tetap dilaporkan; artikel gagal tidak membatalkan profil.
	if out.Summary.Counters["profiles"] != 1 || out.Summary.Counters["articles"] != 0 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}
}

// FuzzDevtoUsernameValidation: validator tidak boleh meloloskan karakter
// yang bisa menyusup ke query URL.
func FuzzDevtoUsernameValidation(f *testing.F) {
	f.Add("ben")
	f.Add("a/b")
	f.Add("a?b=1")
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		if !devtoUsernameValid(s) {
			return
		}
		if strings.ContainsAny(s, " \t/@?#%&") {
			t.Fatalf("username tidak aman: %q", s)
		}
	})
}
