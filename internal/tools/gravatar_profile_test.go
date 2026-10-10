package tools

// Test gravatar_profile: server in-process menggantikan
// secure.gravatar.com (var gravatarProfileBase) — profil penuh dengan
// accounts[], profil minimal, 404 "User not found", 404 HTML (avatar ada
// tanpa profil publik → state "avatar"), JSON rusak, dan rate limit.
// Test privasi mengunci kontrak: HANYA hash MD5 yang keluar dari mesin,
// alamat penuh tidak pernah dikirim (sama dengan email_osint).

import (
	"context"
	"crypto/md5"
	"encoding/hex"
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

// gravatarFixtureFull bentuk asli respons secure.gravatar.com (recon):
// profil lengkap dengan accounts[] — termasuk satu akun tanpa URL yang
// harus dibuang.
const gravatarFixtureFull = `{"entry":[{
  "hash":"22bd03ace6f176bfe0c593650bcf45d8",
  "requestHash":"22bd03ace6f176bfe0c593650bcf45d8",
  "profileUrl":"https://gravatar.com/beau",
  "preferredUsername":"beau",
  "displayName":"Beau Lebens",
  "aboutMe":"Lead of WooCommerce",
  "currentLocation":"Golden, CO",
  "job_title":"Lead, WooCommerce",
  "company":"Automattic",
  "accounts":[
    {"domain":"linkedin.com","display":"beaulebens","url":"https://www.linkedin.com/in/beaulebens","username":"beaulebens","verified":true,"name":"LinkedIn","shortname":"linkedin"},
    {"domain":"github.com","display":"beaulebens","url":"https://github.com/beaulebens","username":"beaulebens","verified":true,"name":"GitHub","shortname":"github"},
    {"domain":"","display":"no url","url":"","username":"","verified":false,"name":"","shortname":""}
  ]
}]}`

// gravatarFixtureMinimal bentuk profil yang hanya punya field inti
// (terverifikasi live untuk test@test.com).
const gravatarFixtureMinimal = `{"entry":[{
  "hash":"b642b4217b34b1e8d3bd915fc65c4452",
  "profileUrl":"https://gravatar.com/steve88",
  "preferredUsername":"steve88",
  "displayName":"steve88"
}]}`

func gravatarHash(email string) string {
	sum := md5.Sum([]byte(strings.ToLower(strings.TrimSpace(email))))
	return hex.EncodeToString(sum[:])
}

func withGravatarProfile(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	old := gravatarProfileBase
	gravatarProfileBase = srv.URL
	t.Cleanup(func() { gravatarProfileBase = old })
	return srv
}

func TestGravatarProfileRun(t *testing.T) {
	fullHash := gravatarHash("beau@automattic.com")
	minHash := gravatarHash("test@test.com")
	avatarOnlyHash := gravatarHash("support@wordpress.com")

	withGravatarProfile(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/avatar/"):
			// Probe ?d=404: 200 = avatar ada tanpa profil publik.
			if strings.TrimPrefix(r.URL.Path, "/avatar/") == avatarOnlyHash {
				w.WriteHeader(http.StatusOK)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		case r.URL.Path == "/"+fullHash+".json":
			fmt.Fprint(w, gravatarFixtureFull)
		case r.URL.Path == "/"+minHash+".json":
			fmt.Fprint(w, gravatarFixtureMinimal)
		default:
			// 404 JSON khas untuk profil tidak ada.
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `"User not found"`)
		}
	})

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := GravatarProfile().Run(context.Background(), registry.Input{
		TaskID: "t_gv", Workdir: workdir,
		Params: map[string]any{
			"targets":    "beau@automattic.com, test@test.com, support@wordpress.com, ghost@example.test, bukan-email",
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["emails"] != 5 || out.Summary.Counters["profiles"] != 2 ||
		out.Summary.Counters["avatar_only"] != 1 || out.Summary.Counters["not_found"] != 1 ||
		out.Summary.Counters["invalid"] != 1 || out.Summary.Counters["accounts"] != 2 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}

	// Rows deterministik: email terurut; profil lalu akun-akunnya.
	var rows []string
	for _, r := range em.rows {
		rows = append(rows, r.Target+"|"+r.State)
	}
	want := []string{
		"https://gravatar.com/beau|profile",
		"https://github.com/beaulebens|account",
		"https://www.linkedin.com/in/beaulebens|account",
		"bukan-email|invalid",
		"ghost@example.test|not_found",
		"support@wordpress.com|avatar",
		"https://gravatar.com/steve88|profile",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows = %v, ingin %v", rows, want)
	}
	if !strings.Contains(em.rows[0].Detail, "Beau Lebens") || !strings.Contains(em.rows[0].Detail, "2 akun tertaut") {
		t.Errorf("detail profil = %q", em.rows[0].Detail)
	}
	// Akun tanpa URL dibuang (3 di fixture, 2 yang tersisa).
	raw, err := os.ReadFile(filepath.Join(workdir, "gravatar_profiles.json"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if strings.Contains(string(raw), "no url") {
		t.Errorf("akun tanpa URL ikut tertulis: %s", raw)
	}
	if !strings.Contains(string(raw), "Golden, CO") {
		t.Errorf("artifact tidak memuat lokasi: %s", raw)
	}
}

func TestGravatarProfileHashOnlyPrivacy(t *testing.T) {
	// Server mencatat SEMUA path yang diterima — alamat penuh tidak boleh
	// pernah muncul; hanya hash MD5 (kontrak sama dengan email_osint).
	var paths []string
	withGravatarProfile(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path+"?"+r.URL.RawQuery)
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `"User not found"`)
	})

	em := &collectEmitter{}
	if _, err := GravatarProfile().Run(context.Background(), registry.Input{
		TaskID: "t_gv2", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    "secret.person@private-domain.test",
			"timeout_ms": int64(3000),
		},
	}, em); err != nil {
		t.Fatalf("Run: %v", err)
	}
	wantHash := gravatarHash("secret.person@private-domain.test")
	if len(paths) == 0 {
		t.Fatal("server tidak menerima request apa pun")
	}
	for _, p := range paths {
		if strings.Contains(p, "secret.person") || strings.Contains(p, "private-domain") {
			t.Fatalf("alamat penuh bocor: %q", p)
		}
	}
	if !strings.Contains(paths[0], "/"+wantHash+".json") {
		t.Fatalf("path pertama = %q, ingin hash %s", paths[0], wantHash)
	}
	// 404 JSON → tool memeriksa avatar; itu juga harus hash-only.
	if len(paths) < 2 || !strings.Contains(paths[1], "/avatar/"+wantHash) || !strings.Contains(paths[1], "d=404") {
		t.Fatalf("avatar check = %q, ingin /avatar/%s?d=404", paths[len(paths)-1], wantHash)
	}
}

func TestGravatarProfileBrokenJSONAndRateLimit(t *testing.T) {
	brokenHash := gravatarHash("broken@example.test")
	rateHash := gravatarHash("rate@example.test")
	withGravatarProfile(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/" + brokenHash + ".json":
			w.WriteHeader(http.StatusOK)
			fmt.Fprint(w, `{not json`)
		case "/" + rateHash + ".json":
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `"User not found"`)
		}
	})

	em := &collectEmitter{}
	out, err := GravatarProfile().Run(context.Background(), registry.Input{
		TaskID: "t_gv3", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    "broken@example.test, rate@example.test",
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["errors"] != 2 || out.Summary.Counters["rate_limited"] != 1 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}
	if len(em.rows) != 2 || em.rows[0].State != "error" || em.rows[1].State != "error" {
		t.Fatalf("rows = %+v", em.rows)
	}
}

func TestGravatarMD5(t *testing.T) {
	// MD5 dari bentuk lowercase + trim — persis yang dihitung Gravatar.
	if got := gravatarMD5("  Beau@Automattic.COM "); got != "22bd03ace6f176bfe0c593650bcf45d8" {
		t.Errorf("gravatarMD5 = %s", got)
	}
}

func TestSortAndCapAccounts(t *testing.T) {
	var accounts []gravatarAccount
	for i := 0; i < 30; i++ {
		accounts = append(accounts, gravatarAccount{URL: fmt.Sprintf("https://ex.com/%02d", i)})
	}
	accounts = append(accounts, gravatarAccount{URL: ""}) // dibuang
	got := sortAndCapAccounts(accounts)
	if len(got) != gravatarMaxAccounts {
		t.Fatalf("len = %d, ingin %d", len(got), gravatarMaxAccounts)
	}
	if got[0].URL != "https://ex.com/00" || got[len(got)-1].URL != "https://ex.com/19" {
		t.Fatalf("urutan/cap salah: first=%s last=%s", got[0].URL, got[len(got)-1].URL)
	}
}

func TestGravatarProfileIPv6Loopback(t *testing.T) {
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("listener IPv6 loopback tidak tersedia: %v", err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/avatar/") {
			w.WriteHeader(http.StatusOK)
			return
		}
		fmt.Fprint(w, gravatarFixtureMinimal)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })

	old := gravatarProfileBase
	gravatarProfileBase = "http://" + ln.Addr().String()
	t.Cleanup(func() { gravatarProfileBase = old })

	em := &collectEmitter{}
	out, err := GravatarProfile().Run(context.Background(), registry.Input{
		TaskID: "t_gv_v6", Workdir: t.TempDir(),
		Params: map[string]any{"targets": "test@test.com", "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["profiles"] != 1 {
		t.Fatalf("profiles = %d via [::1]", out.Summary.Counters["profiles"])
	}
}

func TestGravatarProfileDeterminism(t *testing.T) {
	withGravatarProfile(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, gravatarFixtureMinimal)
	})
	run := func(order string) []string {
		em := &collectEmitter{}
		_, err := GravatarProfile().Run(context.Background(), registry.Input{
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
	a := run("bbb@x.test, aaa@x.test, ccc@x.test")
	b := run("ccc@x.test, aaa@x.test, bbb@x.test")
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatalf("dua run berbeda:\n%v\nvs\n%v", a, b)
	}
}

// FuzzGravatarProfileParse: parser JSON + filter akun harus tahan input
// acak.
func FuzzGravatarProfileParse(f *testing.F) {
	f.Add(gravatarFixtureFull)
	f.Add(gravatarFixtureMinimal)
	f.Add(`{"entry":[]}`)
	f.Add(`"User not found"`)
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		entries, err := parseGravatarProfile([]byte(s))
		if err != nil {
			return
		}
		for _, e := range entries {
			_ = sortAndCapAccounts(e.Accounts)
		}
		_ = gravatarMD5(s)
	})
}
