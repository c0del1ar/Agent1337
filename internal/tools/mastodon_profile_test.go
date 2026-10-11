package tools

// Test mastodon_profile: API mastodon.social diganti httptest via var
// mastodonAPIBase. Fixture mengikuti bentuk asli hasil recon: field
// value berisi HTML (URL di href, teks terlihat menyembunyikan skema);
// note berisi HTML; verified_at null = belum terverifikasi.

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

// Bentuk asli (terverifikasi): URL di href; teks terlihat memecah
// "https://" ke span invisible — href yang benar, bukan teks.
const mastodonFixtureAccount = `{
	"id":"1","username":"Gargron","acct":"Gargron","display_name":"Eugen Rochko",
	"note":"<p>Founder of Mastodon</p>","url":"https://mastodon.social/@Gargron",
	"created_at":"2016-03-16T00:00:00.000Z","followers_count":100000,"following_count":500,
	"statuses_count":50000,"bot":false,"locked":false,
	"fields":[
		{"name":"GitHub","value":"<a href=\"https://github.com/Gargron\" rel=\"me nofollow noopener\" target=\"_blank\"><span class=\"invisible\">https://</span><span class=\"\">github.com/Gargron</span></a>","verified_at":"2023-02-07T23:24:40.347+00:00"},
		{"name":"Portfolio","value":"<a href=\"https://eugenrochko.com\" rel=\"me nofollow noopener\" target=\"_blank\"><span class=\"invisible\">https://</span><span class=\"\">eugenrochko.com</span></a>","verified_at":"2024-07-06T01:06:10.801+00:00"},
		{"name":"No URL","value":"just text","verified_at":null}
	]
}`

// Bentuk remote (terverifikasi): stux@mstdn.social resolve lewat
// mastodon.social; semua field verified_at null.
const mastodonFixtureRemote = `{
	"id":"2","username":"stux","acct":"stux@mstdn.social","display_name":"Stux",
	"note":"<p>Info :stux:</p>","url":"https://mstdn.social/@stux",
	"created_at":"2017-04-01T00:00:00.000Z","followers_count":5000,"following_count":100,
	"statuses_count":9000,"bot":false,"locked":false,
	"fields":[
		{"name":"Info :stux:","value":"<a href=\"https://stux.me\" rel=\"nofollow noopener\" translate=\"no\" target=\"_blank\"><span class=\"invisible\">https://</span><span class=\"\">stux.me</span><span class=\"invisible\"></span></a>","verified_at":null}
	]
}`

func withMastodon(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	old := mastodonAPIBase
	mastodonAPIBase = srv.URL
	t.Cleanup(func() { mastodonAPIBase = old })
	return srv
}

func TestMastodonProfileRun(t *testing.T) {
	withMastodon(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/v1/accounts/lookup") {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("User-Agent") == "" {
			t.Errorf("User-Agent kosong")
		}
		switch r.URL.Query().Get("acct") {
		case "Gargron":
			fmt.Fprint(w, mastodonFixtureAccount)
		case "stux@mstdn.social":
			fmt.Fprint(w, mastodonFixtureRemote)
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"error":"Record not found"}`)
		}
	})

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := MastodonProfile().Run(context.Background(), registry.Input{
		TaskID: "t_masto", Workdir: workdir,
		Params: map[string]any{
			"targets":    "@Gargron, stux@mstdn.social, ghost, bukan akun!",
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["profiles"] != 2 || out.Summary.Counters["not_found"] != 1 ||
		out.Summary.Counters["invalid"] != 1 || out.Summary.Counters["links"] != 3 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}

	var rows []string
	for _, r := range em.rows {
		rows = append(rows, r.Target+"|"+r.State)
	}
	want := []string{
		"Gargron|profile",
		"https://github.com/Gargron|link",
		"https://eugenrochko.com|link",
		"bukan akun!|invalid",
		"ghost|not_found",
		"stux@mstdn.social|profile",
		"https://stux.me|link",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows = %v\n ingin %v", rows, want)
	}
	// Profil: bio HTML dibersihkan, statistik ada.
	if !strings.Contains(em.rows[0].Detail, "Eugen Rochko") ||
		!strings.Contains(em.rows[0].Detail, "followers=100000") ||
		!strings.Contains(em.rows[0].Detail, "Founder of Mastodon") {
		t.Errorf("detail profil = %q", em.rows[0].Detail)
	}
	if strings.Contains(em.rows[0].Detail, "<p>") {
		t.Errorf("bio masih HTML: %q", em.rows[0].Detail)
	}
	// Link: href yang dipakai (bukan teks yang menyembunyikan skema);
	// verified vs belum.
	if !strings.Contains(em.rows[1].Detail, "GitHub — terverifikasi") {
		t.Errorf("detail link = %q", em.rows[1].Detail)
	}
	if !strings.Contains(em.rows[6].Detail, "belum terverifikasi") {
		t.Errorf("detail link remote = %q", em.rows[6].Detail)
	}
	raw, err := os.ReadFile(filepath.Join(workdir, "mastodon_profiles.json"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(raw), "Gargron") {
		t.Errorf("artifact tidak memuat akun: %s", raw)
	}
}

func TestMastodonRateLimit(t *testing.T) {
	withMastodon(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	})
	em := &collectEmitter{}
	out, err := MastodonProfile().Run(context.Background(), registry.Input{
		TaskID: "t_masto_429", Workdir: t.TempDir(),
		Params: map[string]any{"targets": "Gargron", "timeout_ms": int64(2000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["errors"] != 1 || out.Summary.Counters["rate_limited"] != 1 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}
}

func TestMastodonInvalidNeverSent(t *testing.T) {
	withMastodon(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("request terkirim untuk akun invalid: %s", r.URL)
	})
	em := &collectEmitter{}
	out, err := MastodonProfile().Run(context.Background(), registry.Input{
		TaskID: "t_masto_inv", Workdir: t.TempDir(),
		Params: map[string]any{"targets": "a b, x/y, @, user@, @user@host@extra", "timeout_ms": int64(2000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["invalid"] != 5 {
		t.Fatalf("invalid = %d, ingin 5", out.Summary.Counters["invalid"])
	}
}

func TestMastodonNormalize(t *testing.T) {
	valid := map[string]string{
		"Gargron":               "Gargron",
		"@Gargron":              "Gargron",
		"stux@mstdn.social":     "stux@mstdn.social",
		"Stux@Mstdn.Social":     "Stux@mstdn.social", // host di-lowercase
		"@user@sub.example.org": "user@sub.example.org",
		"user.name":             "user.name",
		"a_b-c":                 "a_b-c",
	}
	for in, want := range valid {
		got, ok := normalizeMastodonAcct(in)
		if !ok || got != want {
			t.Errorf("normalize(%q) = %q ok=%v, ingin %q", in, got, ok, want)
		}
	}
	invalid := []string{"", "@", "a b", "x/y", "user@", "@user@host@extra", "user@nodot", "user@-bad.example", strings.Repeat("a", 200) + "@x.example"}
	for _, in := range invalid {
		if got, ok := normalizeMastodonAcct(in); ok {
			t.Errorf("normalize(%q) = %q, ingin ditolak", in, got)
		}
	}
}

func TestMastodonFieldHref(t *testing.T) {
	// Bentuk asli: href dulu, teks menyembunyikan skema.
	v := `<a href="https://github.com/Gargron" rel="me nofollow noopener" target="_blank"><span class="invisible">https://</span><span class="">github.com/Gargron</span></a>`
	if got := mastodonFieldHref(v); got != "https://github.com/Gargron" {
		t.Errorf("href = %q", got)
	}
	// Atribut terbalik (target dulu) — tetap href yang diambil.
	v2 := `<a target="_blank" href="https://eugenrochko.com" rel="me">x</a>`
	if got := mastodonFieldHref(v2); got != "https://eugenrochko.com" {
		t.Errorf("href2 = %q", got)
	}
	for _, in := range []string{"", "plain text", `<a href="javascript:alert(1)">x</a>`, `<a href="ftp://x">x</a>`, `<a href="x">y</a>`} {
		if got := mastodonFieldHref(in); got != "" {
			t.Errorf("href(%q) = %q, ingin kosong", in, got)
		}
	}
}

func TestMastodonDeterminism(t *testing.T) {
	withMastodon(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, mastodonFixtureAccount)
	})
	run := func(targets string) []string {
		em := &collectEmitter{}
		_, err := MastodonProfile().Run(context.Background(), registry.Input{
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
	a := run("c, a, b")
	b := run("b, c, a")
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatalf("dua run berbeda:\n%v\nvs\n%v", a, b)
	}
}

// FuzzMastodonParse: normalizer acct + ekstraktor href harus tahan
// input acak; hasil valid selalu aman untuk query URL dan href yang
// diterima selalu http(s).
func FuzzMastodonParse(f *testing.F) {
	f.Add("Gargron")
	f.Add("@stux@mstdn.social")
	f.Add("user.name")
	f.Add("")
	f.Add(`<a href="https://x.example">y</a>`)
	f.Fuzz(func(t *testing.T, s string) {
		if acct, ok := normalizeMastodonAcct(s); ok {
			if strings.ContainsAny(acct, " \t/?#%&") {
				t.Fatalf("acct tidak aman: %q", acct)
			}
		}
		if href := mastodonFieldHref(s); href != "" {
			if !strings.HasPrefix(href, "http://") && !strings.HasPrefix(href, "https://") {
				t.Fatalf("href tidak aman: %q", href)
			}
		}
	})
}
