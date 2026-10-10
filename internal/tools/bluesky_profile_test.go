package tools

// Test bluesky_profile: server in-process menggantikan public.api.bsky.app
// (var blueskyAPIBase) — 200 profil, 400 "Profile not found" (bentuk asli
// hasil recon), 429 rate limit, dan 500 error.

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

const blueskyFixtureProfile = `{
  "did": "did:plc:oky5czdrnfjpqslsw2a5iclo",
  "handle": "jay.bsky.team",
  "displayName": "Jay",
  "description": "Founder",
  "avatar": "https://cdn.bsky.app/img/avatar/plain/x",
  "createdAt": "2022-11-17T06:31:40.296Z",
  "followersCount": 594633,
  "followsCount": 3986,
  "postsCount": 4172,
  "verification": {"verifiedStatus": "valid"}
}`

func withBluesky(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	old := blueskyAPIBase
	blueskyAPIBase = srv.URL
	t.Cleanup(func() { blueskyAPIBase = old })
	return srv
}

func TestBlueskyProfileRun(t *testing.T) {
	withBluesky(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/xrpc/app.bsky.actor.getProfile") {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Query().Get("actor") {
		case "jay.bsky.team":
			fmt.Fprint(w, blueskyFixtureProfile)
		case "ghost.bsky.social":
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":"InvalidRequest","message":"Profile not found"}`)
		case "ratelimited.bsky.social":
			w.WriteHeader(http.StatusTooManyRequests)
		case "broken.bsky.social":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	})

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := BlueskyProfile().Run(context.Background(), registry.Input{
		TaskID: "t_bsky", Workdir: workdir,
		Params: map[string]any{
			"targets":    "@jay.bsky.team, ghost.bsky.social, ratelimited.bsky.social, broken.bsky.social, bukanhandle",
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["profiles"] != 1 || out.Summary.Counters["not_found"] != 1 ||
		out.Summary.Counters["invalid"] != 1 || out.Summary.Counters["errors"] != 2 ||
		out.Summary.Counters["rate_limited"] != 1 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}

	var rows []string
	for _, r := range em.rows {
		rows = append(rows, r.Target+"|"+r.State)
	}
	want := []string{
		"broken.bsky.social|error",
		"bukanhandle|invalid",
		"ghost.bsky.social|not_found",
		"https://bsky.app/profile/jay.bsky.team|profile",
		"ratelimited.bsky.social|error",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows = %v, ingin %v", rows, want)
	}
	if !strings.Contains(em.rows[3].Detail, "Jay") || !strings.Contains(em.rows[3].Detail, "followers=594633") {
		t.Errorf("detail profil = %q", em.rows[3].Detail)
	}
	raw, err := os.ReadFile(filepath.Join(workdir, "bluesky_profiles.json"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(raw), "did:plc:oky5czdrnfjpqslsw2a5iclo") {
		t.Errorf("artifact tidak memuat DID: %s", raw)
	}
}

func TestBlueskyNormalize(t *testing.T) {
	valid := map[string]string{
		"@jay.bsky.team":                         "jay.bsky.team",
		"https://bsky.app/profile/jay.bsky.team": "jay.bsky.team",
		"bsky.app/profile/Jay.Bsky.Team?x=1":     "jay.bsky.team",
		"  some.user.bsky.social  ":              "some.user.bsky.social",
		"custom-domain.example":                  "custom-domain.example",
	}
	for in, want := range valid {
		got, ok := normalizeBlueskyHandle(in)
		if !ok || got != want {
			t.Errorf("normalize(%q) = %q ok=%v, ingin %q", in, got, ok, want)
		}
	}
	invalid := []string{"", "nohandle", "bad..dots", "-start.example", "end-.example", "spasi ada.example", strings.Repeat("a", 64) + ".example"}
	for _, in := range invalid {
		if got, ok := normalizeBlueskyHandle(in); ok {
			t.Errorf("normalize(%q) = %q, ingin ditolak", in, got)
		}
	}
}

func TestBlueskyProfileIPv6Loopback(t *testing.T) {
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("listener IPv6 loopback tidak tersedia: %v", err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, blueskyFixtureProfile)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })

	old := blueskyAPIBase
	blueskyAPIBase = "http://" + ln.Addr().String()
	t.Cleanup(func() { blueskyAPIBase = old })

	em := &collectEmitter{}
	out, err := BlueskyProfile().Run(context.Background(), registry.Input{
		TaskID: "t_bsky_v6", Workdir: t.TempDir(),
		Params: map[string]any{"targets": "jay.bsky.team", "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["profiles"] != 1 {
		t.Fatalf("profiles = %d via [::1]", out.Summary.Counters["profiles"])
	}
}

func TestBlueskyProfileDeterminism(t *testing.T) {
	withBluesky(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, blueskyFixtureProfile)
	})
	run := func(order string) []string {
		em := &collectEmitter{}
		_, err := BlueskyProfile().Run(context.Background(), registry.Input{
			TaskID: "t_det", Workdir: t.TempDir(),
			Params: map[string]any{"targets": order, "timeout_ms": int64(3000), "concurrency": int64(3)},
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
	a := run("b.bsky.social, a.bsky.social, c.bsky.social")
	b := run("c.bsky.social, a.bsky.social, b.bsky.social")
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatalf("dua run berbeda:\n%v\nvs\n%v", a, b)
	}
}

// FuzzBlueskyHandle: normalizer harus tahan input acak dan hasil yang
// diterima selalu lolos karakter yang aman untuk path URL.
func FuzzBlueskyHandle(f *testing.F) {
	f.Add("jay.bsky.team")
	f.Add("@user.bsky.social")
	f.Add("https://bsky.app/profile/x.y")
	f.Add("")
	f.Add("..")
	f.Fuzz(func(t *testing.T, s string) {
		h, ok := normalizeBlueskyHandle(s)
		if !ok {
			return
		}
		if strings.ContainsAny(h, " \t/@?#%") || strings.Contains(h, "..") {
			t.Fatalf("handle tidak aman: %q", h)
		}
	})
}
