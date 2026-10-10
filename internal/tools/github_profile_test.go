package tools

// Test github_profile: API GitHub diganti httptest via var githubAPIBase,
// jadi alur profile/not_found/rate-limit/JSON rusak diuji offline.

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

// withGithubAPI menjalankan mux lokal sebagai pengganti api.github.com.
func withGithubAPI(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	old := githubAPIBase
	githubAPIBase = srv.URL
	t.Cleanup(func() { githubAPIBase = old })
	return srv
}

func TestGithubProfileFull(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/users/alice", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Errorf("User-Agent kosong")
		}
		fmt.Fprint(w, `{
			"login":"alice","name":"Alice Doe","company":"Acme","blog":"https://alice.example",
			"location":"Jakarta","email":"alice@acme.test","bio":"builder",
			"twitter_username":"alicedev","public_repos":12,"followers":340,"following":5,
			"created_at":"2015-03-01T00:00:00Z","updated_at":"2024-01-01T00:00:00Z"
		}`)
	})
	mux.HandleFunc("/users/alice/orgs", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"login":"acme-labs"},{"login":"awesome-tools"}]`)
	})
	mux.HandleFunc("/users/alice/repos", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[
			{"name":"tool","html_url":"https://github.com/alice/tool","language":"Go","fork":false,"stargazers_count":42,"pushed_at":"2024-05-01T00:00:00Z"},
			{"name":"old-fork","html_url":"https://github.com/alice/old-fork","language":"C","fork":true,"stargazers_count":1,"pushed_at":"2024-06-01T00:00:00Z"},
			{"name":"lib","html_url":"https://github.com/alice/lib","language":"Rust","fork":false,"stargazers_count":7,"pushed_at":"2024-04-01T00:00:00Z"}
		]`)
	})
	mux.HandleFunc("/users/ghost", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
	})
	mux.HandleFunc("/users/ratelimited", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message":"API rate limit exceeded"}`, http.StatusForbidden)
	})
	withGithubAPI(t, mux)

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := GithubProfile().Run(context.Background(), registry.Input{
		TaskID: "t_gh", Workdir: workdir,
		Params: map[string]any{
			"targets":     []string{"alice", "ghost", "ratelimited"},
			"timeout_ms":  int64(5000),
			"concurrency": int64(2),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["profiles"] != 1 || out.Summary.Counters["not_found"] != 1 || out.Summary.Counters["rate_limited"] != 1 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}
	// Repo: 2 non-fork (fork difilter), terurut pushed desc → tool lalu lib.
	if out.Summary.Counters["repos"] != 2 {
		t.Fatalf("repos = %d, ingin 2 (fork difilter)", out.Summary.Counters["repos"])
	}
	var rows []string
	for _, r := range em.rows {
		rows = append(rows, r.Target+"|"+r.State)
	}
	want := []string{
		"alice|profile",
		"https://github.com/alice/tool|repo",
		"https://github.com/alice/lib|repo",
		"ghost|not_found",
		"ratelimited|error",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows = %v, ingin %v", rows, want)
	}
	if !strings.Contains(em.rows[0].Detail, "Alice Doe") || !strings.Contains(em.rows[0].Detail, "repos=12") {
		t.Errorf("detail profil = %q", em.rows[0].Detail)
	}
	extra := em.rows[0].Extra
	for _, want := range []string{"acme-labs", "awesome-tools", "alice@acme.test"} {
		if !strings.Contains(extra, want) {
			t.Errorf("Extra tidak memuat %q: %s", want, extra)
		}
	}
	if !strings.Contains(em.rows[4].Detail, "rate limit") {
		t.Errorf("detail rate limit = %q", em.rows[4].Detail)
	}
	// Artifact.
	raw, err := os.ReadFile(filepath.Join(workdir, "github_profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc []map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("github_profiles.json: %v", err)
	}
	if len(doc) != 3 {
		t.Fatalf("artifact punya %d entri, ingin 3", len(doc))
	}
}

func TestGithubProfileInvalidUsername(t *testing.T) {
	withGithubAPI(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("tidak boleh ada request untuk username invalid: %s", r.URL.Path)
	}))
	em := &collectEmitter{}
	out, err := GithubProfile().Run(context.Background(), registry.Input{
		TaskID: "t_gh2", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"has space"}, "timeout_ms": int64(2000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["errors"] != 1 {
		t.Fatalf("errors = %d, ingin 1", out.Summary.Counters["errors"])
	}
}

func TestGithubProfileBrokenJSON(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/users/broken", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"login": not json`)
	})
	withGithubAPI(t, mux)
	em := &collectEmitter{}
	out, err := GithubProfile().Run(context.Background(), registry.Input{
		TaskID: "t_gh3", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"broken"}, "timeout_ms": int64(2000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["errors"] != 1 {
		t.Fatalf("errors = %d, ingin 1 (JSON rusak)", out.Summary.Counters["errors"])
	}
}

func TestGithubProfileDeterminism(t *testing.T) {
	mux := http.NewServeMux()
	for _, u := range []string{"b-user", "a-user", "c-user"} {
		u := u
		mux.HandleFunc("/users/"+u, func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"login":%q,"public_repos":1,"followers":2}`, u)
		})
		mux.HandleFunc("/users/"+u+"/orgs", func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `[]`)
		})
		mux.HandleFunc("/users/"+u+"/repos", func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `[]`)
		})
	}
	withGithubAPI(t, mux)

	run := func() []string {
		em := &collectEmitter{}
		_, err := GithubProfile().Run(context.Background(), registry.Input{
			TaskID: "t_det", Workdir: t.TempDir(),
			Params: map[string]any{
				"targets":     []string{"c-user", "a-user", "b-user"},
				"timeout_ms":  int64(3000),
				"concurrency": int64(3),
			},
		}, em)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		var got []string
		for _, r := range em.rows {
			got = append(got, r.Target+"|"+r.State+"|"+r.Detail)
		}
		return got
	}
	a, b := run(), run()
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatalf("dua run berbeda:\n%v\nvs\n%v", a, b)
	}
	if len(a) != 3 || !strings.HasPrefix(a[0], "a-user|") {
		t.Fatalf("rows = %v, ingin terurut a,b,c", a)
	}
}

// FuzzGithubUsernameValidation: username acak → validasi tidak panic.
func FuzzGithubUsernameValidation(f *testing.F) {
	f.Add("alice")
	f.Add("a b")
	f.Add("")
	f.Add("a/b")
	f.Add("üser")

	f.Fuzz(func(t *testing.T, u string) {
		// Hanya predikat murni — yang valid akan menyentuh jaringan.
		_ = githubUsernameValid(u)
	})
}
