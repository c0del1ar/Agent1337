package tools

// social_links — socmed finder: ekstraktor tautan media sosial dari
// halaman situs target. Mengambil homepage situs itu sendiri (https dulu,
// fallback http), lalu mengklasifikasikan tautan keluar ke platform sosial
// populer beserta handle-nya. READ-ONLY: tidak ada login, tidak ada pihak
// ketiga — hanya situs target yang dihubungi.

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/sync/errgroup"

	"agent1337/internal/registry"
)

// socialLinkReadCap batas byte HTML per situs.
const socialLinkReadCap = 2 << 20

// socialLinkMaxPerSite batas tautan sosial yang dilaporkan per situs.
const socialLinkMaxPerSite = 100

// socialLinkFetch mengambil HTML satu host; var supaya test bisa
// menyuntikkan hasil tanpa jaringan.
var socialLinkFetch = fetchSiteHTML

// socialPlatform satu platform sosial yang dikenali dari host tautan.
type socialPlatform struct {
	Name string
	// Hosts dicocokkan sebagai suffix label (host atau *.host).
	Hosts []string
	// Prefixes: segmen path pertama yang berarti handle ada di segmen
	// berikutnya (mis. linkedin.com/in/<slug>, t.me/s/<kanal>).
	Prefixes map[string]bool
}

// socialPlatforms platform yang tautannya lazim dipakai sebagai sinyal
// kepemilikan akun. Urutan tidak berpengaruh (host unik per platform).
var socialPlatforms = []socialPlatform{
	{Name: "twitter", Hosts: []string{"x.com", "twitter.com"}},
	{Name: "facebook", Hosts: []string{"facebook.com", "fb.com"}},
	{Name: "instagram", Hosts: []string{"instagram.com"}},
	{Name: "linkedin", Hosts: []string{"linkedin.com"},
		Prefixes: map[string]bool{"in": true, "company": true, "school": true}},
	{Name: "youtube", Hosts: []string{"youtube.com"},
		Prefixes: map[string]bool{"c": true, "user": true, "channel": true}},
	{Name: "tiktok", Hosts: []string{"tiktok.com"}},
	{Name: "github", Hosts: []string{"github.com"}},
	{Name: "gitlab", Hosts: []string{"gitlab.com"}},
	{Name: "telegram", Hosts: []string{"t.me", "telegram.me"},
		Prefixes: map[string]bool{"s": true}},
	{Name: "discord", Hosts: []string{"discord.gg", "discord.com", "discordapp.com"},
		Prefixes: map[string]bool{"invite": true}},
	{Name: "threads", Hosts: []string{"threads.net"}},
	{Name: "vk", Hosts: []string{"vk.com"}},
	{Name: "reddit", Hosts: []string{"reddit.com"},
		Prefixes: map[string]bool{"u": true, "user": true}},
	{Name: "medium", Hosts: []string{"medium.com"}},
	{Name: "pinterest", Hosts: []string{"pinterest.com"}},
	{Name: "snapchat", Hosts: []string{"snapchat.com"},
		Prefixes: map[string]bool{"add": true}},
	{Name: "twitch", Hosts: []string{"twitch.tv"}},
	{Name: "whatsapp", Hosts: []string{"wa.me"}},
}

// socialSkipSegments segmen path pertama yang bukan profil (tombol share,
// embed, pencarian, konten) — tautan ini lazim di situs dan bukan akun.
var socialSkipSegments = map[string]bool{
	"intent": true, "share": true, "sharer": true, "sharing": true,
	"sharearticle": true, "plugins": true, "widgets": true, "embed": true,
	"watch": true, "playlist": true, "results": true, "search": true,
	"hashtag": true, "explore": true, "login": true, "signin": true,
	"signup": true, "register": true, "profile.php": true, "pages": true,
	"p": true, "reel": true, "reels": true, "stories": true, "tv": true,
	"i": true, "home": true, "feed": true,
	"r": true, "comments": true, "groups": true, "events": true,
	"marketplace": true, "gaming": true,
	"pin": true, "videos": true, "directory": true,
	"video": true, "wall": true, "photo": true, "photos": true,
}

// SocialLinks mengembalikan definisi tool `social_links`.
func SocialLinks() *registry.Tool {
	return &registry.Tool{
		Name:        "social_links",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1593.001",
		MitreName:   "Search Open Websites/Domains: Social Media",
		MaxTargets:  16,
		ChainStates: []string{"social"},
		Description: "Find a site's social-media presence: fetches the homepage (https first, http fallback) and extracts profile links to X/Twitter, Facebook, Instagram, LinkedIn, YouTube, TikTok, GitHub, Telegram, Discord, Threads, VK, Reddit, Medium, Pinterest, Snapchat, Twitch, GitLab and WhatsApp, with the account handle. Read-only; only the target site itself is contacted.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "Sites (hosts) whose homepage is scanned; may reference a previous task with task:<task_id>"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000), Min: i64(1000), Max: i64(30000),
				Description: "Per-request timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(4), Min: i64(1), Max: i64(8),
				Description: "Parallel sites"},
		},
		Run: runSocialLinks,
	}
}

type socialHit struct {
	Platform string `json:"platform"`
	URL      string `json:"url"`
	Handle   string `json:"handle,omitempty"`
}

type socialSiteResult struct {
	Site   string      `json:"site"`
	URL    string      `json:"url,omitempty"` // URL final setelah redirect
	State  string      `json:"state"`         // social | none | error
	Hits   []socialHit `json:"hits,omitempty"`
	Detail string      `json:"detail,omitempty"`
}

func runSocialLinks(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, _ := in.Params["targets"].([]string)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 10000)) * time.Millisecond
	conc := int(intParam(in.Params, "concurrency", 4))

	// Target bisa internal dengan sertifikat self-signed (pola http_probe);
	// redirect dibatasi supaya tidak berputar.
	client := &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 5 {
				return http.ErrUseLastResponse
			}
			return nil
		},
		Transport: &http.Transport{
			TLSClientConfig:       &tls.Config{InsecureSkipVerify: true},
			DialContext:           (&net.Dialer{Timeout: timeout}).DialContext,
			TLSHandshakeTimeout:   timeout,
			ResponseHeaderTimeout: timeout,
		},
	}

	total := int64(len(targets))
	ev.Progress(0, total)

	var mu sync.Mutex
	results := make([]socialSiteResult, 0, len(targets))
	done := int64(0)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, raw := range targets {
		site := strings.TrimSpace(raw)
		g.Go(func() error {
			res := scanSocialSite(gctx, client, site)
			mu.Lock()
			results = append(results, res)
			done++
			ev.Progress(done, total)
			mu.Unlock()
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return registry.Output{}, err
	}
	if err := ctx.Err(); err != nil {
		return registry.Output{}, fmt.Errorf("dibatalkan")
	}

	// Emisi deterministik setelah semua worker selesai.
	sort.Slice(results, func(i, j int) bool { return results[i].Site < results[j].Site })
	counts := map[string]int64{}
	hitTotal := int64(0)
	for _, res := range results {
		counts[res.State]++
		for _, hit := range res.Hits {
			hitTotal++
			detail := hit.Platform
			if hit.Handle != "" {
				detail += " handle=" + hit.Handle
			}
			ev.Row(registry.Row{Target: hit.URL, State: "social",
				Detail: sanitizeDetail(detail), Extra: marshalAny(hit)})
		}
		switch res.State {
		case "none":
			ev.Row(registry.Row{Target: res.Site, State: "none",
				Detail: "tidak ada tautan media sosial di halaman"})
		case "error":
			ev.Row(registry.Row{Target: res.Site, State: "error",
				Detail: sanitizeDetail(res.Detail)})
		}
	}
	for _, c := range []struct {
		key string
		n   int64
	}{
		{"sites", int64(len(targets))},
		{"social", hitTotal},
		{"none", counts["none"]},
		{"errors", counts["error"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writeSocialArtifact(in.Workdir, results); err != nil {
		ev.Log("error", "failed writing artifact: "+err.Error())
		return registry.Output{}, err
	}

	samples := make([]string, 0, 20)
	for _, res := range results {
		if len(samples) >= 20 {
			break
		}
		switch res.State {
		case "social":
			names := make([]string, 0, len(res.Hits))
			seen := map[string]bool{}
			for _, h := range res.Hits {
				if !seen[h.Platform] {
					seen[h.Platform] = true
					names = append(names, h.Platform)
				}
			}
			samples = append(samples, fmt.Sprintf("%s → %d tautan (%s)",
				res.Site, len(res.Hits), strings.Join(names, ", ")))
		case "error":
			samples = append(samples, res.Site+" error: "+truncateFor(res.Detail, 80))
		default:
			samples = append(samples, res.Site+" → tidak ada tautan sosial")
		}
	}
	ev.Log("info", fmt.Sprintf("social links finished: %d tautan dari %d situs, %d error",
		hitTotal, len(targets), counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "social_links",
			Counters: map[string]int64{
				"sites": int64(len(targets)), "social": hitTotal,
				"none": counts["none"], "errors": counts["error"],
			},
			Samples: samples,
			Notes: []string{
				"read-only: hanya homepage situs target yang diambil (https dulu, fallback http); tidak ada pihak ketiga",
				"tautan sosial adalah sinyal kepemilikan akun — akun bisa milik orang lain, verifikasi manual",
				"URL dinormalkan: https, tanpa query/fragment; sub-path konten dipangkas ke akar profil",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "social_links.json", Kind: "json"}},
	}, nil
}

// scanSocialSite mengambil satu situs dan mengklasifikasikan tautannya.
func scanSocialSite(ctx context.Context, client *http.Client, site string) socialSiteResult {
	res := socialSiteResult{Site: site}
	if site == "" {
		res.State = "error"
		res.Detail = "site kosong"
		return res
	}
	body, finalURL, err := socialLinkFetch(ctx, client, site)
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	res.URL = finalURL
	base, err := url.Parse(finalURL)
	if err != nil {
		base = nil
	}
	hits := parseSocialLinks(body, base)
	res.Hits = hits
	if len(hits) > 0 {
		res.State = "social"
	} else {
		res.State = "none"
	}
	return res
}

// fetchSiteHTML mengambil HTML halaman: https dicoba dulu, fallback ke
// http bila https tidak bisa dihubungi (host dari hostlist tidak membawa
// skema). Mengembalikan body + URL final (setelah redirect) sebagai basis
// resolusi tautan relatif.
func fetchSiteHTML(ctx context.Context, client *http.Client, host string) ([]byte, string, error) {
	httpsURL, httpURL := siteSchemeURLs(host)
	body, finalURL, err := getSitePage(ctx, client, httpsURL)
	if err == nil {
		return body, finalURL, nil
	}
	httpsErr := err
	body, finalURL, err = getSitePage(ctx, client, httpURL)
	if err == nil {
		return body, finalURL, nil
	}
	return nil, "", fmt.Errorf("https: %s; http: %s",
		sanitizeDetail(httpsErr.Error()), sanitizeDetail(err.Error()))
}

func getSitePage(ctx context.Context, client *http.Client, u string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "Agent1337-social_links/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, socialLinkReadCap))
	if err != nil {
		return nil, "", err
	}
	final := u
	if resp.Request != nil && resp.Request.URL != nil {
		final = resp.Request.URL.String()
	}
	return body, final, nil
}

// siteSchemeURLs membentuk pasangan URL https/http dari host. Host dari
// hostlist tidak membawa port; bentuk "host:port" hanya muncul di test.
func siteSchemeURLs(host string) (httpsURL, httpURL string) {
	h := host
	if ip := net.ParseIP(host); ip != nil && ip.To4() == nil {
		h = "[" + host + "]" // IPv6 literal butuh kurung di authority
	}
	return "https://" + h, "http://" + h
}

// parseSocialLinks memindai HTML dan mengembalikan tautan sosial unik,
// terurut (platform, URL). Murni supaya bisa di-fuzz.
func parseSocialLinks(body []byte, base *url.URL) []socialHit {
	var hits []socialHit
	seen := map[string]bool{}
	z := html.NewTokenizer(bytes.NewReader(body))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			continue
		}
		name, hasAttr := z.TagName()
		if string(name) != "a" || !hasAttr {
			continue
		}
		href := ""
		for {
			k, v, more := z.TagAttr()
			if string(k) == "href" {
				href = string(v)
			}
			if !more {
				break
			}
		}
		if href == "" {
			continue
		}
		hit, ok := classifySocialLink(href, base)
		if !ok {
			continue
		}
		key := hit.Platform + "|" + strings.ToLower(hit.Handle)
		if seen[key] {
			continue
		}
		seen[key] = true
		hits = append(hits, hit)
		if len(hits) >= socialLinkMaxPerSite {
			break
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Platform != hits[j].Platform {
			return hits[i].Platform < hits[j].Platform
		}
		return hits[i].URL < hits[j].URL
	})
	return hits
}

// classifySocialLink mengubah satu href menjadi hit bila menunjuk profil
// sosial yang dikenali. Murni supaya bisa di-fuzz.
func classifySocialLink(href string, base *url.URL) (socialHit, bool) {
	ref, err := url.Parse(strings.TrimSpace(href))
	if err != nil {
		return socialHit{}, false
	}
	// Skema non-web (mailto:, javascript:, tel:) bukan tautan profil.
	if ref.Scheme != "" && ref.Scheme != "http" && ref.Scheme != "https" {
		return socialHit{}, false
	}
	var abs *url.URL
	switch {
	case ref.IsAbs():
		abs = ref
	case base != nil:
		abs = base.ResolveReference(ref)
	default:
		return socialHit{}, false
	}
	host := strings.ToLower(abs.Hostname())
	for _, p := range socialPlatforms {
		if !hostMatches(host, p.Hosts) {
			continue
		}
		segments := urlPathSegments(abs.Path)
		if len(segments) == 0 {
			return socialHit{}, false
		}
		seg0 := strings.ToLower(segments[0])
		if socialSkipSegments[seg0] {
			return socialHit{}, false
		}
		var pathParts []string
		if p.Prefixes[seg0] {
			if len(segments) < 2 {
				return socialHit{}, false
			}
			pathParts = segments[:2]
		} else {
			pathParts = segments[:1]
		}
		handle := strings.TrimPrefix(pathParts[len(pathParts)-1], "@")
		handle = strings.TrimSpace(handle)
		if handle == "" || strings.ContainsAny(handle, " \t\r\n\"'<>") {
			return socialHit{}, false
		}
		// URL kanonik: https, host huruf kecil, path akar profil saja
		// (query/fragment dan sub-path konten dibuang).
		u := "https://" + host + "/" + strings.Join(pathParts, "/")
		return socialHit{Platform: p.Name, URL: u, Handle: handle}, true
	}
	return socialHit{}, false
}

// hostMatches mencocokkan hostname dengan suffix label: "x.com" cocok
// untuk "x.com" dan "www.x.com", tidak untuk "notx.com".
func hostMatches(host string, hosts []string) bool {
	for _, h := range hosts {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}

// urlPathSegments memecah path URL menjadi segmen non-kosong.
func urlPathSegments(p string) []string {
	var out []string
	for _, seg := range strings.Split(p, "/") {
		if seg = strings.TrimSpace(seg); seg != "" {
			out = append(out, seg)
		}
	}
	return out
}

func writeSocialArtifact(workdir string, results []socialSiteResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/social_links.json", append(b, '\n'), 0o644)
}
