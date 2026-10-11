package tools

// Test dockerhub_profile: API Docker Hub diganti httptest via var
// dockerhubAPIBase. Fixture mengikuti bentuk asli hasil recon: user tidak
// ada → 404 {"message":"User not found"}; daftar repo TANPA html_url
// (dibentuk dari namespace+name); urutan bintang dilakukan di klien.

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

func withDockerhub(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	old := dockerhubAPIBase
	dockerhubAPIBase = srv.URL
	t.Cleanup(func() { dockerhubAPIBase = old })
	return srv
}

func TestDockerhubProfileRun(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/v2/users/tianon/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Errorf("User-Agent kosong")
		}
		fmt.Fprint(w, `{
			"id":"abc-123","uuid":"abc-123","username":"tianon","full_name":"Tianon Gravi",
			"location":"Calgary","company":"Docker","profile_url":"https://hub.docker.com/u/tianon/",
			"date_joined":"2013-06-01T00:00:00.000000Z","gravatar_url":"https://gravatar.com/x",
			"gravatar_email":"tianon@example.test","type":"User"
		}`)
	})
	mux.HandleFunc("/v2/repositories/tianon/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page_size") != "10" {
			t.Errorf("page_size = %q", r.URL.Query().Get("page_size"))
		}
		// Sengaja tidak urut bintang — tool harus mengurutkan di klien.
		fmt.Fprint(w, `{"count":3,"results":[
			{"name":"low","namespace":"tianon","description":"","star_count":1,"pull_count":100,"last_updated":"2024-01-01T00:00:00Z"},
			{"name":"high","namespace":"tianon","description":"popular","star_count":50,"pull_count":5000000,"last_updated":"2024-05-01T00:00:00Z"},
			{"name":"mid","namespace":"tianon","description":"","star_count":10,"pull_count":2000,"last_updated":"2024-03-01T00:00:00Z"}
		]}`)
	})
	mux.HandleFunc("/v2/users/ghost/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"errinfo":{"username":"ghost"},"message":"User not found"}`)
	})
	withDockerhub(t, mux)

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := DockerhubProfile().Run(context.Background(), registry.Input{
		TaskID: "t_dh", Workdir: workdir,
		Params: map[string]any{
			"targets":    []string{"tianon", "ghost"},
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["profiles"] != 1 || out.Summary.Counters["not_found"] != 1 ||
		out.Summary.Counters["repos"] != 3 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}

	var rows []string
	for _, r := range em.rows {
		rows = append(rows, r.Target+"|"+r.State)
	}
	want := []string{
		"ghost|not_found",
		"tianon|profile",
		"https://hub.docker.com/r/tianon/high|repo",
		"https://hub.docker.com/r/tianon/mid|repo",
		"https://hub.docker.com/r/tianon/low|repo",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows = %v\n ingin %v", rows, want)
	}
	if !strings.Contains(em.rows[1].Detail, "Tianon Gravi") || !strings.Contains(em.rows[1].Detail, "3 repo") ||
		!strings.Contains(em.rows[1].Detail, "Calgary") {
		t.Errorf("detail profil = %q", em.rows[1].Detail)
	}
	if !strings.Contains(em.rows[2].Detail, "★50 pulls=5000000") {
		t.Errorf("detail repo = %q", em.rows[2].Detail)
	}
	extra := em.rows[1].Extra
	if !strings.Contains(extra, "tianon@example.test") {
		t.Errorf("Extra tidak memuat gravatar_email: %s", extra)
	}
	raw, err := os.ReadFile(filepath.Join(workdir, "dockerhub_profiles.json"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(raw), "Tianon Gravi") {
		t.Errorf("artifact tidak memuat profil: %s", raw)
	}
}

func TestDockerhubRateLimit(t *testing.T) {
	withDockerhub(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	em := &collectEmitter{}
	out, err := DockerhubProfile().Run(context.Background(), registry.Input{
		TaskID: "t_dh_429", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"tianon"}, "timeout_ms": int64(2000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["errors"] != 1 || out.Summary.Counters["rate_limited"] != 1 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}
}

func TestDockerhubInvalidUsername(t *testing.T) {
	withDockerhub(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("request terkirim untuk username invalid: %s", r.URL)
	}))
	em := &collectEmitter{}
	out, err := DockerhubProfile().Run(context.Background(), registry.Input{
		TaskID: "t_dh_inv", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"a b", "x/y"}, "timeout_ms": int64(2000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["errors"] != 2 {
		t.Fatalf("errors = %d", out.Summary.Counters["errors"])
	}
}

func TestDockerhubRepoSortTieByName(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/v2/users/x/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"id":"1","username":"x","type":"User"}`)
	})
	mux.HandleFunc("/v2/repositories/x/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"results":[
			{"name":"beta","namespace":"x","star_count":5,"pull_count":1,"last_updated":"2024-01-01T00:00:00Z"},
			{"name":"alpha","namespace":"x","star_count":5,"pull_count":1,"last_updated":"2024-01-01T00:00:00Z"}
		]}`)
	})
	withDockerhub(t, mux)
	em := &collectEmitter{}
	_, err := DockerhubProfile().Run(context.Background(), registry.Input{
		TaskID: "t_dh_sort", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"x"}, "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(em.rows) != 3 || em.rows[1].Target != "https://hub.docker.com/r/x/alpha" || em.rows[2].Target != "https://hub.docker.com/r/x/beta" {
		t.Fatalf("rows = %+v, ingin alpha sebelum beta saat bintang sama", em.rows)
	}
}

// FuzzDockerhubUsernameValidation: validator tidak boleh meloloskan
// karakter yang bisa menyusup ke path URL.
func FuzzDockerhubUsernameValidation(f *testing.F) {
	f.Add("tianon")
	f.Add("a/b")
	f.Add("a?b=1")
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		if !dockerhubUsernameValid(s) {
			return
		}
		if strings.ContainsAny(s, " \t/@?#%&") {
			t.Fatalf("username tidak aman: %q", s)
		}
	})
}
