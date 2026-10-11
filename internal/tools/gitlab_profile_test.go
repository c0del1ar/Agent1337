package tools

// Test gitlab_profile: API GitLab diganti httptest via var gitlabAPIBase.
// Fixture mengikuti bentuk asli hasil recon: /users cocok persis, tidak
// ada → [] HTTP 200; project tanpa field language.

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

func withGitlab(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	old := gitlabAPIBase
	gitlabAPIBase = srv.URL
	t.Cleanup(func() { gitlabAPIBase = old })
	return srv
}

func TestGitlabProfileRun(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/users", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Errorf("User-Agent kosong")
		}
		switch r.URL.Query().Get("username") {
		case "alice":
			fmt.Fprint(w, `[{"id":42,"username":"alice","name":"Alice Doe","state":"active","locked":false,"public_email":"alice@acme.test","web_url":"https://gitlab.com/alice"}]`)
		case "banned":
			fmt.Fprint(w, `[{"id":43,"username":"banned","name":"Banned User","state":"blocked","locked":true,"web_url":"https://gitlab.com/banned"}]`)
		default:
			fmt.Fprint(w, `[]`) // tidak ada = [] HTTP 200 (terverifikasi)
		}
	})
	mux.HandleFunc("/api/v4/users/42/projects", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("per_page") != "10" || r.URL.Query().Get("order_by") != "last_activity_at" {
			t.Errorf("query project = %s", r.URL.RawQuery)
		}
		fmt.Fprint(w, `[
			{"name":"tool","path_with_namespace":"alice/tool","description":"scanner","visibility":"public","star_count":42,"forks_count":5,"last_activity_at":"2024-05-01T00:00:00Z","web_url":"https://gitlab.com/alice/tool","default_branch":"main","topics":["security"]},
			{"name":"lib","path_with_namespace":"alice/lib","visibility":"private","star_count":7,"forks_count":1,"last_activity_at":"2024-04-01T00:00:00Z","web_url":"https://gitlab.com/alice/lib"}
		]`)
	})
	mux.HandleFunc("/api/v4/users/43/projects", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[]`)
	})
	withGitlab(t, mux)

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := GitlabProfile().Run(context.Background(), registry.Input{
		TaskID: "t_gl", Workdir: workdir,
		Params: map[string]any{
			"targets":    []string{"alice", "banned", "ghost"},
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["profiles"] != 2 || out.Summary.Counters["not_found"] != 1 ||
		out.Summary.Counters["projects"] != 2 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}

	var rows []string
	for _, r := range em.rows {
		rows = append(rows, r.Target+"|"+r.State)
	}
	want := []string{
		"alice|profile",
		"https://gitlab.com/alice/tool|project",
		"https://gitlab.com/alice/lib|project",
		"banned|profile",
		"ghost|not_found",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows = %v\n ingin %v", rows, want)
	}
	if !strings.Contains(em.rows[0].Detail, "Alice Doe") || !strings.Contains(em.rows[0].Detail, "2 project") ||
		!strings.Contains(em.rows[0].Detail, "alice@acme.test") {
		t.Errorf("detail profil = %q", em.rows[0].Detail)
	}
	if !strings.Contains(em.rows[1].Detail, "alice/tool ★42 forks=5 public") {
		t.Errorf("detail project = %q", em.rows[1].Detail)
	}
	if !strings.Contains(em.rows[3].Detail, "state=blocked") || !strings.Contains(em.rows[3].Detail, "locked") {
		t.Errorf("detail banned = %q", em.rows[3].Detail)
	}
	raw, err := os.ReadFile(filepath.Join(workdir, "gitlab_profiles.json"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(raw), "alice/tool") {
		t.Errorf("artifact tidak memuat project: %s", raw)
	}
}

func TestGitlabRateLimit(t *testing.T) {
	withGitlab(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	em := &collectEmitter{}
	out, err := GitlabProfile().Run(context.Background(), registry.Input{
		TaskID: "t_gl_429", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"alice"}, "timeout_ms": int64(2000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["errors"] != 1 || out.Summary.Counters["rate_limited"] != 1 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}
	if !strings.Contains(em.rows[0].Detail, "rate limit") {
		t.Errorf("detail = %q", em.rows[0].Detail)
	}
}

func TestGitlabInvalidUsername(t *testing.T) {
	withGitlab(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("request terkirim untuk username invalid: %s", r.URL)
	}))
	em := &collectEmitter{}
	out, err := GitlabProfile().Run(context.Background(), registry.Input{
		TaskID: "t_gl_inv", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"a b", "x/y"}, "timeout_ms": int64(2000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["errors"] != 2 {
		t.Fatalf("errors = %d", out.Summary.Counters["errors"])
	}
}

func TestGitlabDeterminism(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/users", func(w http.ResponseWriter, r *http.Request) {
		u := r.URL.Query().Get("username")
		fmt.Fprintf(w, `[{"id":1,"username":%q,"name":"N","state":"active","web_url":"https://gitlab.com/%s"}]`, u, u)
	})
	mux.HandleFunc("/api/v4/users/1/projects", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[]`)
	})
	withGitlab(t, mux)
	run := func(targets []string) []string {
		em := &collectEmitter{}
		_, err := GitlabProfile().Run(context.Background(), registry.Input{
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

// FuzzGitlabUsernameValidation: validator tidak boleh meloloskan
// karakter yang bisa menyusup ke query URL.
func FuzzGitlabUsernameValidation(f *testing.F) {
	f.Add("alice")
	f.Add("a/b")
	f.Add("a?b=1")
	f.Add("")
	f.Add("nama dengan spasi")
	f.Fuzz(func(t *testing.T, s string) {
		if !gitlabUsernameValid(s) {
			return
		}
		if strings.ContainsAny(s, " \t/@?#%&") {
			t.Fatalf("username tidak aman: %q", s)
		}
	})
}
