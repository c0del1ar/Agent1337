package tools

// Test username_profile: platform pemeriksaan diganti server httptest via
// swap usernamePlatformsCommon (URLTemplate menunjuk server lokal), jadi
// seluruh alur found/not_found/error/marker diuji offline.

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

// withUsernamePlatforms mengganti daftar platform dengan server lokal.
func withUsernamePlatforms(t *testing.T, platforms []usernamePlatform) {
	t.Helper()
	old := usernamePlatformsCommon
	usernamePlatformsCommon = platforms
	t.Cleanup(func() { usernamePlatformsCommon = old })
}

func TestUsernameProfileFindsAccounts(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/alice", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<html>alice profile</html>")
	})
	// /bob tidak terdaftar → 404 dari ServeMux default.
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	withUsernamePlatforms(t, []usernamePlatform{
		{Name: "alpha", URLTemplate: srv.URL + "/%s"},
		{Name: "beta", URLTemplate: srv.URL + "/%s"},
	})

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := UsernameProfile().Run(context.Background(), registry.Input{
		TaskID: "t_user", Workdir: workdir,
		Params: map[string]any{
			"targets":     []string{"alice", "bob"},
			"timeout_ms":  int64(3000),
			"concurrency": int64(2),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["usernames"] != 2 || out.Summary.Counters["found"] != 1 {
		t.Fatalf("counters = %v, ingin 2 username / 1 found (alice; bob none)", out.Summary.Counters)
	}
	if out.Summary.Counters["checks"] != 4 {
		t.Fatalf("checks = %d, ingin 4 (2 username × 2 platform)", out.Summary.Counters["checks"])
	}
	if out.Summary.Counters["none"] != 1 {
		t.Fatalf("none = %d, ingin 1 (bob)", out.Summary.Counters["none"])
	}
	// Baris: 2 account alice (terurut alpha, beta) + 1 none bob.
	var states []string
	for _, r := range em.rows {
		states = append(states, r.Target+"|"+r.State)
	}
	want := []string{
		srv.URL + "/alice|account",
		srv.URL + "/alice|account",
		"bob|none",
	}
	if strings.Join(states, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows = %v, ingin %v", states, want)
	}
	if !strings.Contains(em.rows[0].Detail, "alpha") || !strings.Contains(em.rows[1].Detail, "beta") {
		t.Errorf("detail platform: %q / %q", em.rows[0].Detail, em.rows[1].Detail)
	}
	// Artifact.
	for _, name := range []string{"username-profiles.txt", "username-profiles.jsonl"} {
		if _, err := os.Stat(filepath.Join(workdir, name)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestUsernameProfileMarkerOn200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Hacker News membalas 200 walau user tidak ada.
		fmt.Fprint(w, "<html>No such user.</html>")
	}))
	t.Cleanup(srv.Close)

	withUsernamePlatforms(t, []usernamePlatform{
		{Name: "hn", URLTemplate: srv.URL + "/user?id=%s", NotFoundMarkers: []string{"No such user."}},
	})

	em := &collectEmitter{}
	out, err := UsernameProfile().Run(context.Background(), registry.Input{
		TaskID: "t_user2", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"ghost"}, "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["none"] != 1 {
		t.Fatalf("none = %d, ingin 1 (marker di body 200)", out.Summary.Counters["none"])
	}
	if len(em.rows) != 1 || em.rows[0].State != "none" {
		t.Fatalf("rows = %+v", em.rows)
	}
}

func TestUsernameProfileAllPlatformsError(t *testing.T) {
	// Server selalu 500 → semua check error → state error (bukan none).
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	withUsernamePlatforms(t, []usernamePlatform{
		{Name: "p1", URLTemplate: srv.URL + "/%s"},
		{Name: "p2", URLTemplate: srv.URL + "/%s"},
	})

	em := &collectEmitter{}
	out, err := UsernameProfile().Run(context.Background(), registry.Input{
		TaskID: "t_user3", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"x"}, "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["errors"] != 1 {
		t.Fatalf("errors = %d, ingin 1", out.Summary.Counters["errors"])
	}
	if len(em.rows) != 1 || em.rows[0].State != "error" {
		t.Fatalf("rows = %+v", em.rows)
	}
	if !strings.Contains(em.rows[0].Detail, "HTTP 500") {
		t.Errorf("detail = %q", em.rows[0].Detail)
	}
}

func TestUsernameProfileDeterminism(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "ok")
	}))
	t.Cleanup(srv.Close)
	withUsernamePlatforms(t, []usernamePlatform{
		{Name: "zeta", URLTemplate: srv.URL + "/%s"},
		{Name: "alpha", URLTemplate: srv.URL + "/%s"},
	})

	run := func() []string {
		em := &collectEmitter{}
		_, err := UsernameProfile().Run(context.Background(), registry.Input{
			TaskID: "t_det", Workdir: t.TempDir(),
			Params: map[string]any{
				"targets":     []string{"bob", "alice"},
				"timeout_ms":  int64(3000),
				"concurrency": int64(2),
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
	// Username terurut naik; akun per username terurut nama platform.
	if len(a) != 4 || !strings.HasPrefix(a[0], srv.URL+"/alice|account|alpha") {
		t.Fatalf("rows = %v", a)
	}
}

// ---- pure ----

func TestClassifyUsernameResponse(t *testing.T) {
	cases := []struct {
		status  int
		body    string
		markers []string
		want    string
	}{
		{200, "<html>user page</html>", nil, "found"},
		{200, "No such user.", []string{"No such user."}, "not_found"},
		{200, "NO SUCH USER.", []string{"No such user."}, "not_found"}, // case-insensitive
		{404, "", nil, "not_found"},
		{410, "", nil, "not_found"},
		{500, "", nil, "error"},
		{403, "rate limited", nil, "error"},
	}
	for _, c := range cases {
		if got := classifyUsernameResponse(c.status, []byte(c.body), c.markers); got != c.want {
			t.Errorf("classify(%d, %q, %v) = %q, ingin %q", c.status, c.body, c.markers, got, c.want)
		}
	}
}

func TestUsernamePlatformURL(t *testing.T) {
	p := usernamePlatform{Name: "x", URLTemplate: "https://example.test/user/%s"}
	if got := usernamePlatformURL("a b/c", p); got != "https://example.test/user/a%20b%2Fc" {
		t.Errorf("usernamePlatformURL = %q", got)
	}
}

// FuzzUsernameClassify: status/body acak → klasifikasi tidak panic dan
// hasilnya selalu salah satu state yang dikenal.
func FuzzUsernameClassify(f *testing.F) {
	f.Add(uint16(200), "hello")
	f.Add(uint16(404), "")
	f.Add(uint16(200), "No such user.")
	f.Add(uint16(500), "<html>")
	f.Add(uint16(301), "moved")

	f.Fuzz(func(t *testing.T, status uint16, body string) {
		got := classifyUsernameResponse(int(status), []byte(body), []string{"no such user."})
		switch got {
		case "found", "not_found", "error":
		default:
			t.Errorf("state tak dikenal: %q (status=%d)", got, status)
		}
	})
}
