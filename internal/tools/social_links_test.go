package tools

// Test social_links: parser murni (parseSocialLinks/classifySocialLink) +
// alur Run dengan socialLinkFetch yang disuntik fixture (tanpa jaringan),
// fallback https→http diuji langsung terhadap httptest.

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

const socialLinksFixtureHTML = `<html><body>
<a href="https://twitter.com/intent/tweet?text=hi">share</a>
<a href="https://twitter.com/acme">x</a>
<a href="https://x.com/acme">x dup</a>
<a href="https://www.facebook.com/acme/">fb</a>
<a href="https://facebook.com/sharer/sharer.php?u=x">sharer</a>
<a href="https://www.linkedin.com/in/beaulebens">li</a>
<a href="https://www.linkedin.com/company/acme">co</a>
<a href="https://www.youtube.com/channel/UC123">yt</a>
<a href="https://www.youtube.com/watch?v=1">watch</a>
<a href="https://t.me/s/durov">tg</a>
<a href="https://discord.gg/abc123">dc</a>
<a href="https://wa.me/628123">wa</a>
<a href="https://github.com/acme?tab=repos">gh</a>
<a href="mailto:x@y.z">mail</a>
<a href="javascript:void(0)">js</a>
<a href="//instagram.com/acme">ig</a>
<a href="https://example.com/not-social">other</a>
<a href="https://x.com/">root</a>
</body></html>`

func TestParseSocialLinksFixture(t *testing.T) {
	base, _ := url.Parse("https://site.example/")
	hits := parseSocialLinks([]byte(socialLinksFixtureHTML), base)

	type want struct{ platform, url, handle string }
	wants := []want{
		{"discord", "https://discord.gg/abc123", "abc123"},
		{"facebook", "https://www.facebook.com/acme", "acme"},
		{"github", "https://github.com/acme", "acme"},
		{"instagram", "https://instagram.com/acme", "acme"},
		{"linkedin", "https://www.linkedin.com/company/acme", "acme"},
		{"linkedin", "https://www.linkedin.com/in/beaulebens", "beaulebens"},
		{"telegram", "https://t.me/s/durov", "durov"},
		{"twitter", "https://twitter.com/acme", "acme"},
		{"whatsapp", "https://wa.me/628123", "628123"},
		{"youtube", "https://www.youtube.com/channel/UC123", "UC123"},
	}
	if len(hits) != len(wants) {
		for _, h := range hits {
			t.Logf("hit: %+v", h)
		}
		t.Fatalf("hits = %d, ingin %d", len(hits), len(wants))
	}
	for i, w := range wants {
		if hits[i].Platform != w.platform || hits[i].URL != w.url || hits[i].Handle != w.handle {
			t.Errorf("hits[%d] = %+v, ingin %+v", i, hits[i], w)
		}
	}
}

func TestParseSocialLinksRelativeAndEdge(t *testing.T) {
	base, _ := url.Parse("https://site.example/base/")
	body := `<a href="/in/reluser">relative li</a>
	<a href="x.com/no-scheme">no scheme, bukan absolut</a>
	<a href="https://www.reddit.com/user/spez">reddit u</a>
	<a href="https://www.reddit.com/r/golang">reddit sub</a>
	<a href="https://snapchat.com/add/someone">snap</a>
	<a href="https://twitch.tv/streamer">tw</a>`
	hits := parseSocialLinks([]byte(body), base)
	var got []string
	for _, h := range hits {
		got = append(got, h.Platform+":"+h.Handle)
	}
	want := []string{"reddit:spez", "snapchat:someone", "twitch:streamer"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v, ingin %v", got, want)
	}
}

func TestClassifySocialLinkNoBase(t *testing.T) {
	// Tanpa base, hanya URL absolut yang bisa diklasifikasi.
	if _, ok := classifySocialLink("/in/x", nil); ok {
		t.Error("relatif tanpa base seharusnya ditolak")
	}
	if hit, ok := classifySocialLink("https://x.com/abc", nil); !ok || hit.Platform != "twitter" {
		t.Errorf("absolut tanpa base: %+v ok=%v", hit, ok)
	}
}

func TestSocialLinksRunWithFixture(t *testing.T) {
	old := socialLinkFetch
	socialLinkFetch = func(ctx context.Context, client *http.Client, host string) ([]byte, string, error) {
		switch host {
		case "alpha.example":
			return []byte(`<a href="https://github.com/alpha">gh</a><a href="https://x.com/alpha">x</a>`),
				"https://alpha.example/", nil
		case "beta.example":
			return []byte(`<html><body>tidak ada tautan sosial</body></html>`),
				"https://beta.example/", nil
		default:
			return nil, "", fmt.Errorf("koneksi gagal")
		}
	}
	t.Cleanup(func() { socialLinkFetch = old })

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := SocialLinks().Run(context.Background(), registry.Input{
		TaskID: "t_soc", Workdir: workdir,
		Params: map[string]any{"targets": []string{"beta.example", "alpha.example", "dead.example"}, "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["sites"] != 3 || out.Summary.Counters["social"] != 2 ||
		out.Summary.Counters["none"] != 1 || out.Summary.Counters["errors"] != 1 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}
	var rows []string
	for _, r := range em.rows {
		rows = append(rows, r.Target+"|"+r.State)
	}
	want := []string{
		"https://github.com/alpha|social",
		"https://x.com/alpha|social",
		"beta.example|none",
		"dead.example|error",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows = %v, ingin %v", rows, want)
	}
	if !strings.Contains(em.rows[0].Detail, "github handle=alpha") {
		t.Errorf("detail = %q", em.rows[0].Detail)
	}
	raw, err := os.ReadFile(filepath.Join(workdir, "social_links.json"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(raw), "github.com/alpha") || !strings.Contains(string(raw), "koneksi gagal") {
		t.Errorf("artifact tidak lengkap: %s", raw)
	}
}

func TestSocialLinksDeterminism(t *testing.T) {
	old := socialLinkFetch
	socialLinkFetch = func(ctx context.Context, client *http.Client, host string) ([]byte, string, error) {
		return []byte(`<a href="https://t.me/` + host + `">tg</a>`), "https://" + host + "/", nil
	}
	t.Cleanup(func() { socialLinkFetch = old })

	run := func(order []string) []string {
		em := &collectEmitter{}
		_, err := SocialLinks().Run(context.Background(), registry.Input{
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
	a := run([]string{"b.example", "a.example", "c.example"})
	b := run([]string{"c.example", "a.example", "b.example"})
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatalf("dua run berbeda:\n%v\nvs\n%v", a, b)
	}
	if len(a) != 3 || !strings.HasPrefix(a[0], "https://t.me/a.example") {
		t.Fatalf("rows tidak terurut: %v", a)
	}
}

func TestFetchSiteHTMLHTTPSFirst(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<html><body>tls ok</body></html>")
	}))
	t.Cleanup(srv.Close)

	host := strings.TrimPrefix(srv.URL, "https://")
	body, finalURL, err := fetchSiteHTML(context.Background(), srv.Client(), host)
	if err != nil {
		t.Fatalf("fetchSiteHTML: %v", err)
	}
	if !strings.Contains(string(body), "tls ok") {
		t.Errorf("body = %q", body)
	}
	if !strings.HasPrefix(finalURL, "https://") {
		t.Errorf("finalURL = %q, ingin https", finalURL)
	}
}

func TestFetchSiteHTMLHTTPFallback(t *testing.T) {
	// Server polos HTTP: percobaan https gagal (bukan TLS), fallback http
	// harus berhasil — inilah alur host dari hostlist tanpa skema.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<html><body>http fallback</body></html>")
	}))
	t.Cleanup(srv.Close)

	host := strings.TrimPrefix(srv.URL, "http://")
	body, finalURL, err := fetchSiteHTML(context.Background(), &http.Client{Timeout: 3000_000_000}, host)
	if err != nil {
		t.Fatalf("fetchSiteHTML: %v", err)
	}
	if !strings.Contains(string(body), "http fallback") {
		t.Errorf("body = %q", body)
	}
	if !strings.HasPrefix(finalURL, "http://") {
		t.Errorf("finalURL = %q, ingin http", finalURL)
	}
}

func TestSocialLinksIPv6Loopback(t *testing.T) {
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("listener IPv6 loopback tidak tersedia: %v", err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<a href="https://github.com/v6">gh</a>`)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })

	body, _, err := fetchSiteHTML(context.Background(), &http.Client{Timeout: 3000_000_000}, ln.Addr().String())
	if err != nil {
		t.Fatalf("fetchSiteHTML via [::1]: %v", err)
	}
	hits := parseSocialLinks(body, nil)
	if len(hits) != 1 || hits[0].URL != "https://github.com/v6" {
		t.Fatalf("hits = %+v", hits)
	}
}

// FuzzSocialLinksHTML: parser harus tahan HTML acak (tidak panic, tidak
// menggantung) dan hasilnya selalu URL https tanpa query/fragment.
func FuzzSocialLinksHTML(f *testing.F) {
	f.Add(`<a href="https://x.com/a">x</a>`)
	f.Add(`<a href="//t.me/durov">tg</a>`)
	f.Add(`<a href="https://linkedin.com/in/a?trk=1#frag">li</a>`)
	f.Add("")
	f.Add("<<>><a href=")
	base, _ := url.Parse("https://site.example/base")
	f.Fuzz(func(t *testing.T, s string) {
		hits := parseSocialLinks([]byte(s), base)
		for _, h := range hits {
			if !strings.HasPrefix(h.URL, "https://") {
				t.Fatalf("URL tidak https: %q", h.URL)
			}
			if strings.ContainsAny(h.URL, "?#") {
				t.Fatalf("URL membawa query/fragment: %q", h.URL)
			}
		}
		_, _ = classifySocialLink(s, base)
		_, _ = classifySocialLink(s, nil)
	})
}
