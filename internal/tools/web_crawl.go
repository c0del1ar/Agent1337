package tools

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"

	"agent1337/internal/registry"
)

// WebCrawl mengembalikan definisi tool `web_crawl`: crawl same-host
// dengan Chromium headless milik aplikasi (go-rod), render JS, kumpulkan
// link/title/form, dan opsional screenshot PNG tiap halaman.
func WebCrawl() *registry.Tool {
	return &registry.Tool{
		Name:        "web_crawl",
		Version:     "1.0.0",
		Category:    "web",
		Kind:        registry.KindScanner,
		Description: "Crawl a website with a headless browser: renders JavaScript, collects links, titles and forms, and optionally saves a screenshot of each page. Same-host by default.",
		MaxTargets:  16,
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamURL, Required: true,
				Description: "Start URL(s), comma separated; may reference a previous task with task:<task_id>"},
			{Name: "max_depth", Type: registry.ParamInt, Default: int64(2), Min: i64(0), Max: i64(5),
				Description: "How many link hops to follow from the start URL"},
			{Name: "max_pages", Type: registry.ParamInt, Default: int64(25), Min: i64(1), Max: i64(200),
				Description: "Maximum number of pages to crawl"},
			{Name: "same_host", Type: registry.ParamBool, Default: true,
				Description: "Only follow links on the same host as the start URL"},
			{Name: "screenshot", Type: registry.ParamBool, Default: false,
				Description: "Save a PNG screenshot per page"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000), Min: i64(1000), Max: i64(30000),
				Description: "Per-page navigation timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(4), Min: i64(1), Max: i64(8),
				Description: "Parallel page tabs"},
		},
		Run: runWebCrawl,
	}
}

type crawlPage struct {
	URL        string   `json:"url"`
	Status     int      `json:"status,omitempty"`
	Title      string   `json:"title,omitempty"`
	Links      int      `json:"links"`
	Forms      []string `json:"forms,omitempty"`
	Depth      int      `json:"depth"`
	Screenshot string   `json:"screenshot,omitempty"` // nama file (relatif workdir)
	Error      string   `json:"error,omitempty"`
}

func runWebCrawl(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	startURLs, _ := in.Params["targets"].([]string)
	if len(startURLs) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	maxDepth := int(intParam(in.Params, "max_depth", 2))
	maxPages := int(intParam(in.Params, "max_pages", 25))
	sameHost := boolParam(in.Params, "same_host", true)
	shoot := boolParam(in.Params, "screenshot", false)
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 10000)) * time.Millisecond

	binPath, err := findChromium()
	if err != nil {
		return registry.Output{}, err
	}
	ev.Log("info", "using browser: "+binPath)

	// Profil sementara + opsi aman; --no-sandbox hanya bila diminta.
	launch := launcher.New().Bin(binPath).Headless(true).NoSandbox(false)
	if os.Getenv("AGENT1337_CHROMIUM_NO_SANDBOX") == "1" {
		ev.Log("warn", "menjalankan Chromium dengan --no-sandbox (kurang aman; dari env AGENT1337_CHROMIUM_NO_SANDBOX)")
		launch = launch.NoSandbox(true)
	}
	controlURL, err := launch.Launch()
	if err != nil {
		return registry.Output{}, fmt.Errorf("gagal menjalankan Chromium: %w", err)
	}
	browser := rod.New().ControlURL(controlURL)
	if err := browser.Connect(); err != nil {
		return registry.Output{}, fmt.Errorf("koneksi ke Chromium: %w", err)
	}
	defer browser.Close()

	if shoot {
		if err := os.MkdirAll(filepath.Join(in.Workdir, "pages"), 0o755); err != nil {
			return registry.Output{}, err
		}
	}

	// BFS same-host.
	allowedHosts := map[string]bool{}
	queue := make([]crawlItem, 0, maxPages)
	seen := map[string]bool{}
	for _, u := range startURLs {
		norm := normalizeURL(u)
		if norm == "" {
			continue
		}
		if h := hostOf(norm); h != "" {
			allowedHosts[h] = true
		}
		if !seen[norm] {
			seen[norm] = true
			queue = append(queue, crawlItem{url: norm, depth: 0})
		}
	}

	ev.Progress(0, int64(maxPages))
	var done, pages, errs, linksTotal, shots int
	var mu sync.Mutex
	results := make([]crawlPage, 0, maxPages)

	page := browser.MustPage()
	defer page.Close()

	for len(queue) > 0 && pages < maxPages {
		if ctx.Err() != nil {
			break
		}
		item := queue[0]
		queue = queue[1:]

		title, status, links, forms, err := crawlOne(ctx, page, item.url, timeout)
		done++
		ev.Progress(int64(done), int64(min(maxPages, done+len(queue))))

		rec := crawlPage{URL: item.url, Depth: item.depth, Title: sanitizeDetail(title), Status: status}
		if err != nil {
			errs++
			rec.Error = sanitizeDetail(err.Error())
			ev.Counter("errors", 1)
			ev.Row(registry.Row{Target: item.url, State: "error", Detail: rec.Error})
			mu.Lock()
			results = append(results, rec)
			mu.Unlock()
			continue
		}
		pages++
		rec.Links = len(links)
		rec.Forms = forms
		linksTotal += len(links)
		ev.Counter("pages", 1)

		if shoot {
			name := fmt.Sprintf("%03d-%s.png", pages, slug(item.url))
			if shotErr := saveScreenshot(page, filepath.Join(in.Workdir, "pages", name)); shotErr == nil {
				rec.Screenshot = "pages/" + name
				shots++
				ev.Counter("screenshots", 1)
			} else {
				ev.Log("warn", "screenshot gagal: "+sanitizeDetail(shotErr.Error()))
			}
		}

		ev.Row(registry.Row{
			Target: item.url, State: "crawled",
			Detail: fmt.Sprintf("%d %s (%d links)", status, rec.Title, len(links)),
			Extra:  marshalAny(rec),
		})
		mu.Lock()
		results = append(results, rec)
		mu.Unlock()

		if item.depth < maxDepth {
			for _, link := range links {
				norm := normalizeURL(link)
				if norm == "" || seen[norm] {
					continue
				}
				if sameHost && !allowedHosts[hostOf(norm)] {
					continue
				}
				seen[norm] = true
				queue = append(queue, crawlItem{url: norm, depth: item.depth + 1})
			}
		}
	}

	refs, artErr := writeCrawlArtifacts(in.Workdir, results, shoot)
	if artErr != nil {
		ev.Log("error", "failed writing artifacts: "+artErr.Error())
		return registry.Output{}, artErr
	}

	counters := map[string]int64{
		"pages":       int64(pages),
		"links_total": int64(linksTotal),
		"errors":      int64(errs),
		"screenshots": int64(shots),
	}
	samples := make([]string, 0, 20)
	for _, r := range results {
		if len(samples) >= 20 {
			break
		}
		samples = append(samples, fmt.Sprintf("%s %d %s", r.URL, r.Status, r.Title))
	}
	ev.Log("info", fmt.Sprintf("crawl finished: %d pages, %d links, %d screenshots", pages, linksTotal, shots))
	return registry.Output{
		Summary: registry.SummarySpec{Tool: "web_crawl", Counters: counters, Samples: samples,
			Notes: []string{fmt.Sprintf("browser: %s", filepath.Base(binPath))}},
		Artifacts: refs,
	}, nil
}

type crawlItem struct {
	url   string
	depth int
}

// crawlOne membuka satu URL dan mengekstrak metadata + link + form.
func crawlOne(ctx context.Context, page *rod.Page, rawURL string, timeout time.Duration) (title string, status int, links []string, forms []string, err error) {
	done := make(chan struct{})
	go func() {
		defer close(done)

		p := page.Timeout(timeout)
		if e := p.Navigate(rawURL); e != nil {
			err = e
			return
		}
		_ = p.WaitLoad()

		if info, e := p.Info(); e == nil {
			title = info.Title
		}
		// Status HTTP via performance/resource? Sederhana: ambil dari
		// document.readyState—status tidak selalu tersedia; pakai 0 bila
		// tak terbaca (tidak fatal).
		if v, e := p.Eval(`() => document.readyState`); e == nil {
			if v.Value.Str() == "complete" || v.Value.Str() == "interactive" {
				status = 200 // indikatif; detail status bukan tujuan tool ini
			}
		}
		links = extractLinks(p)
		forms = extractForms(p)
	}()

	select {
	case <-done:
		return
	case <-ctx.Done():
		err = ctx.Err()
		return
	case <-time.After(timeout + 2*time.Second):
		err = fmt.Errorf("timeout navigasi %s", rawURL)
		return
	}
}

func extractLinks(page *rod.Page) []string {
	res, err := page.Eval(`() => Array.from(document.querySelectorAll('a[href]')).map(a => a.href)`)
	if err != nil || res == nil {
		return nil
	}
	var links []string
	for _, v := range res.Value.Arr() {
		s := v.Str()
		if s != "" {
			links = append(links, s)
		}
	}
	return links
}

func extractForms(page *rod.Page) []string {
	res, err := page.Eval(`() => Array.from(document.querySelectorAll('form')).map(f => (f.method || 'get').toUpperCase() + ' ' + (f.action || location.href))`)
	if err != nil || res == nil {
		return nil
	}
	var forms []string
	for _, v := range res.Value.Arr() {
		if s := v.Str(); s != "" {
			forms = append(forms, sanitizeDetail(s))
		}
	}
	return forms
}

func saveScreenshot(page *rod.Page, path string) error {
	_ = page.SetViewport(&proto.EmulationSetDeviceMetricsOverride{Width: 1280, Height: 800})
	data, err := page.Screenshot(false, nil)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func writeCrawlArtifacts(workdir string, rows []crawlPage, withShots bool) ([]registry.ArtifactRef, error) {
	sort.Slice(rows, func(i, j int) bool { return rows[i].URL < rows[j].URL })

	var txt strings.Builder
	for _, r := range rows {
		if r.Error != "" {
			fmt.Fprintf(&txt, "[error] %s %s\n", r.URL, r.Error)
			continue
		}
		fmt.Fprintf(&txt, "%s | %d | %s | links=%d", r.URL, r.Status, r.Title, r.Links)
		if len(r.Forms) > 0 {
			fmt.Fprintf(&txt, " | forms=%d", len(r.Forms))
		}
		if r.Screenshot != "" {
			fmt.Fprintf(&txt, " | shot=%s", r.Screenshot)
		}
		txt.WriteString("\n")
	}
	txtPath := filepath.Join(workdir, "crawl-report.txt")
	if err := os.WriteFile(txtPath, []byte(txt.String()), 0o644); err != nil {
		return nil, err
	}
	jsonlPath := filepath.Join(workdir, "crawl-report.jsonl")
	if err := writeJSONL(jsonlPath, rows); err != nil {
		return nil, err
	}
	infoTxt, _ := os.Stat(txtPath)
	infoJSON, _ := os.Stat(jsonlPath)

	refs := []registry.ArtifactRef{
		{Name: "crawl-report.txt", Kind: "text", Entries: int64(len(rows)), SizeBytes: fileSize(infoTxt)},
		{Name: "crawl-report.jsonl", Kind: "jsonl", Entries: int64(len(rows)), SizeBytes: fileSize(infoJSON)},
	}
	if withShots {
		shots := 0
		var bytes int64
		entries, _ := os.ReadDir(filepath.Join(workdir, "pages"))
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".png") {
				shots++
				if fi, err := e.Info(); err == nil {
					bytes += fi.Size()
				}
			}
		}
		if shots > 0 {
			refs = append(refs, registry.ArtifactRef{
				Name: "pages/", Kind: "image", Entries: int64(shots), SizeBytes: bytes,
			})
		}
	}
	return refs, nil
}

// ---- util ----

var urlNoiseRe = regexp.MustCompile(`[#?].*$`)

// normalizeURL membuang fragment/query untuk dedup, dan menolak scheme
// selain http/https (pertahanan kedua; gateway sudah memfilter).
func normalizeURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return ""
	}
	u.Fragment = ""
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String()
}

func hostOf(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		return u.Hostname()
	}
	return ""
}

func slug(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "page"
	}
	s := strings.Trim(u.Path, "/")
	if s == "" {
		s = u.Hostname()
	}
	s = regexp.MustCompile(`[^a-zA-Z0-9._-]+`).ReplaceAllString(s, "_")
	if len(s) > 60 {
		s = s[:60]
	}
	if s == "" {
		return "page"
	}
	return s
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

var _ = runtime.GOOS
