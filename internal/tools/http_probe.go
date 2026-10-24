package tools

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"agent1337/internal/registry"
)

// HTTPProbe mengembalikan definisi tool S3 `http_probe`.
func HTTPProbe() *registry.Tool {
	return &registry.Tool{
		Name:        "http_probe",
		Version:     "1.0.0",
		Category:    "web",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1595.002",
		ChainStates: []string{"responded"},
		MitreName:   "Vulnerability Scanning: Service Fingerprint",
		Description: "Probe HTTP(S) services: status, title, server, tech stack, and framework fingerprint (Laravel, WordPress, etc).",
		MaxTargets:  2048,
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "Hosts to probe; may reference a previous task with task:<task_id>"},
			{Name: "ports", Type: registry.ParamString, Default: "80,443,8080,8443",
				Description: "Comma-separated ports to try per host (max 16)"},
			{Name: "https_only", Type: registry.ParamBool, Default: false,
				Description: "Only probe HTTPS"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(5000), Min: i64(500), Max: i64(30000),
				Description: "Per-request timeout in milliseconds"},
			{Name: "follow_redirects", Type: registry.ParamInt, Default: int64(3), Min: i64(0), Max: i64(5),
				Description: "Redirect hops to follow"},
			{Name: "concurrency", Type: registry.ParamInt, Default: defaultConcurrency(2), Min: i64(1), Max: i64(256),
				Description: "Parallel probes"},
			{Name: "detect_framework", Type: registry.ParamBool, Default: true,
				Description: "Fingerprint frameworks from headers/body"},
			authProfileParam(),
		},
		Run: runHTTPProbe,
	}
}

type httpResult struct {
	URL         string   `json:"url"`
	Status      int      `json:"status"`
	Title       string   `json:"title,omitempty"`
	Server      string   `json:"server,omitempty"`
	Tech        []string `json:"tech,omitempty"`
	Framework   string   `json:"framework,omitempty"`
	TLS         bool     `json:"tls"`
	RedirectTo  string   `json:"redirect_to,omitempty"`
	SecurityHdr []string `json:"security_headers,omitempty"`
}

func runHTTPProbe(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	if err := requireAuthResolved(in); err != nil {
		return registry.Output{}, err
	}
	targets, _ := in.Params["targets"].([]string)
	ports, err := ParsePortSpec(strParam(in.Params, "ports", "80,443,8080,8443"))
	if err != nil {
		return registry.Output{}, err
	}
	if len(ports) > 16 {
		ports = ports[:16]
	}
	httpsOnly := boolParam(in.Params, "https_only", false)
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 5000)) * time.Millisecond
	follow := int(intParam(in.Params, "follow_redirects", 3))
	conc := int(intParam(in.Params, "concurrency", defaultConcurrency(2)))
	detect := boolParam(in.Params, "detect_framework", true)

	client := authClient(&http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > follow {
				return http.ErrUseLastResponse
			}
			return nil
		},
		Transport: &http.Transport{
			TLSClientConfig:       &tls.Config{InsecureSkipVerify: true}, // target internal; sertifikat self-signed biasa
			DialContext:           (&net.Dialer{Timeout: timeout}).DialContext,
			TLSHandshakeTimeout:   timeout,
			ResponseHeaderTimeout: timeout,
		},
	}, in.Extra)

	type probe struct {
		host  string
		port  int
		https bool
		url   string
	}
	var probes []probe
	for _, h := range targets {
		for _, p := range ports {
			scheme := "http"
			if httpsOnly || isTLSPort(p) {
				scheme = "https"
			}
			if httpsOnly && p == 80 {
				continue
			}
			probes = append(probes, probe{host: h, port: p, https: scheme == "https", url: fmt.Sprintf("%s://%s", scheme, net.JoinHostPort(h, itoa(p)))})
		}
	}

	total := int64(len(probes))
	ev.Progress(0, total)
	var done, responded, errs atomic.Int64
	fwCount := make(map[string]*atomic.Int64)
	var mu sync.Mutex
	rows := make([]httpResult, 0, len(probes))

	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, pr := range probes {
		if ctx.Err() != nil {
			break
		}
		pr := pr
		g.Go(func() error {
			defer func() {
				d := done.Add(1)
				ev.Progress(d, total)
			}()
			res, err := probeHTTP(ctx, client, pr.host, pr.url, detect)
			if ctx.Err() != nil {
				return nil
			}
			if err != nil {
				errs.Add(1)
				ev.Counter("errors", 1)
				ev.Row(registry.Row{Target: pr.url, State: "error", Detail: sanitizeDetail(err.Error())})
				return nil
			}
			responded.Add(1)
			ev.Counter("responded", 1)
			if res.Framework != "" {
				mu.Lock()
				if fwCount[res.Framework] == nil {
					fwCount[res.Framework] = &atomic.Int64{}
				}
				fwCount[res.Framework].Add(1)
				mu.Unlock()
				ev.Counter("fw_"+strings.ToLower(res.Framework), 1)
			}
			extra := extraJSON(map[string]any{
				"status": res.Status, "title": maskAuth(res.Title, in.Extra),
				"server": maskAuth(res.Server, in.Extra),
				"tech":   res.Tech, "framework": maskAuth(res.Framework, in.Extra),
				"tls":         res.TLS,
				"redirect_to": res.RedirectTo, "security_headers": res.SecurityHdr,
			})
			ev.Row(registry.Row{
				Target: pr.url, State: "responded",
				Detail: maskAuth(fmt.Sprintf("%d %s", res.Status, strings.TrimSpace(res.Title)), in.Extra),
				Extra:  extra,
			})
			mu.Lock()
			rows = append(rows, res)
			mu.Unlock()
			return nil
		})
	}
	runErr := g.Wait()

	refs, artErr := writeHTTPArtifacts(in.Workdir, rows)
	if artErr != nil {
		ev.Log("error", "failed writing artifacts: "+artErr.Error())
		return registry.Output{}, artErr
	}

	counters := map[string]int64{
		"targets":   total,
		"responded": responded.Load(),
		"errors":    errs.Load(),
	}
	for fw, c := range fwCount {
		counters["fw_"+strings.ToLower(fw)] = c.Load()
	}
	samples := make([]string, 0, 20)
	for _, r := range rows {
		if len(samples) >= 20 {
			break
		}
		label := r.Framework
		if label == "" {
			label = strings.Join(r.Tech, ",")
		}
		samples = append(samples, fmt.Sprintf("%s %d %s", r.URL, r.Status, label))
	}
	ev.Log("info", fmt.Sprintf("http probe finished: %d responded of %d", responded.Load(), total))
	return registry.Output{
		Summary:   registry.SummarySpec{Tool: "http_probe", Counters: counters, Samples: samples},
		Artifacts: refs,
	}, runErr
}

// probeHTTP melakukan satu probe; error berarti tidak merespons.
func probeHTTP(ctx context.Context, client *http.Client, host, url string, detect bool) (httpResult, error) {
	res := httpResult{URL: url, TLS: strings.HasPrefix(url, "https://")}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return res, err
	}
	req.Header.Set("User-Agent", "Agent1337-internal-scan/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return res, err
	}
	defer resp.Body.Close()
	res.Status = resp.StatusCode

	res.Server = header(resp, "Server")
	if loc := header(resp, "Location"); loc != "" && resp.StatusCode >= 300 && resp.StatusCode < 400 {
		res.RedirectTo = loc
	}
	for _, h := range []string{"Strict-Transport-Security", "Content-Security-Policy", "X-Frame-Options", "X-Content-Type-Options"} {
		if header(resp, h) != "" {
			res.SecurityHdr = append(res.SecurityHdr, h)
		}
	}

	body := readBodySnippet(resp.Body, 64*1024)
	if detect {
		res.Tech, res.Framework = fingerprint(resp, body)
	}
	res.Title = extractTitle(body)
	return res, nil
}

func header(resp *http.Response, name string) string {
	return strings.TrimSpace(resp.Header.Get(name))
}

func readBodySnippet(r io.Reader, limit int64) string {
	if r == nil {
		return ""
	}
	b, err := io.ReadAll(io.LimitReader(r, limit))
	if err != nil {
		return ""
	}
	return string(b)
}

// fingerprint mendeteksi stack dari header + body — tanda statis saja,
// tanpa request tambahan (PLAN/03 S3).
func fingerprint(resp *http.Response, body string) (tech []string, framework string) {
	add := func(s string) { tech = append(tech, s) }
	if xpb := header(resp, "X-Powered-By"); xpb != "" {
		switch {
		case strings.Contains(xpb, "PHP"):
			add("PHP")
		case strings.Contains(xpb, "Express"):
			add("Express")
		case strings.Contains(xpb, "ASP.NET"):
			add("ASP.NET")
		default:
			add(xpb)
		}
	}
	if header(resp, "X-Drupal-Cache") != "" || strings.Contains(body, "Drupal.settings") {
		framework = "Drupal"
	}
	lower := strings.ToLower(body)
	switch {
	case header(resp, "X-Laravel-Cache") != "" || strings.Contains(lower, "laravel_session") || hasCookie(resp, "laravel_session", "XSRF-TOKEN"):
		framework = "Laravel"
	case strings.Contains(lower, "wp-content/") || strings.Contains(lower, "wp-login") || hasCookie(resp, "wordpress_logged_in"):
		framework = "WordPress"
	case strings.Contains(lower, "_next/static") || header(resp, "X-Nextjs-Cache") != "":
		if framework == "" {
			framework = "Next.js"
		}
		add("Next.js")
	case strings.Contains(lower, "django") && header(resp, "X-CSRFTOKEN") != "":
		framework = "Django"
	}
	if header(resp, "X-AspNet-Version") != "" {
		add(".NET")
	}
	if strings.Contains(lower, "jquery") {
		add("jQuery")
	}
	sort.Strings(tech)
	return tech, framework
}

func hasCookie(resp *http.Response, names ...string) bool {
	for _, c := range resp.Cookies() {
		for _, n := range names {
			if strings.EqualFold(c.Name, n) {
				return true
			}
		}
	}
	return false
}

func extractTitle(body string) string {
	lower := strings.ToLower(body)
	idx := strings.Index(lower, "<title")
	if idx < 0 {
		return ""
	}
	rest := body[idx:]
	gt := strings.Index(rest, ">")
	if gt < 0 || gt+1 >= len(rest) {
		return ""
	}
	rest = rest[gt+1:]
	end := strings.Index(strings.ToLower(rest), "</title>")
	if end < 0 {
		return ""
	}
	title := strings.TrimSpace(rest[:end])
	if len(title) > 200 {
		title = title[:200]
	}
	return title
}

func isTLSPort(p int) bool {
	return p == 443 || p == 8443 || p == 8834 || p == 9443
}

func sanitizeDetail(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

func boolParam(params map[string]any, key string, def bool) bool {
	switch v := params[key].(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(v, "true") || v == "1"
	}
	return def
}

func writeHTTPArtifacts(workdir string, rows []httpResult) ([]registry.ArtifactRef, error) {
	sort.Slice(rows, func(i, j int) bool { return rows[i].URL < rows[j].URL })

	var txt strings.Builder
	for _, r := range rows {
		fmt.Fprintf(&txt, "%s %d", r.URL, r.Status)
		if r.Title != "" {
			fmt.Fprintf(&txt, " | %s", r.Title)
		}
		if r.Framework != "" {
			fmt.Fprintf(&txt, " | %s", r.Framework)
		}
		txt.WriteString("\n")
	}
	txtPath := filepath.Join(workdir, "http-report.txt")
	if err := os.WriteFile(txtPath, []byte(txt.String()), 0o644); err != nil {
		return nil, err
	}
	jsonlPath := filepath.Join(workdir, "http-report.jsonl")
	if err := writeJSONL(jsonlPath, rows); err != nil {
		return nil, err
	}
	infoTxt, _ := os.Stat(txtPath)
	infoJSON, _ := os.Stat(jsonlPath)
	return []registry.ArtifactRef{
		{Name: "http-report.txt", Kind: "text", Entries: int64(len(rows)), SizeBytes: fileSize(infoTxt)},
		{Name: "http-report.jsonl", Kind: "jsonl", Entries: int64(len(rows)), SizeBytes: fileSize(infoJSON)},
	}, nil
}
