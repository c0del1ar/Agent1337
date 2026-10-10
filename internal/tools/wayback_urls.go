package tools

// wayback_urls — OSINT arsip web: temukan URL historis sebuah domain di
// Internet Archive CDX API. READ-ONLY: query ke archive.org; domain
// terlihat oleh pihak ketiga (disclose di manifest + notes).
//
// Berguna untuk menemukan: endpoint lama yang mungkin masih hidup,
// parameter rahasia yang pernah terindeks, halaman admin lama, file
// backup yang pernah publik. URL unik (tanpa query string) dijadikan
// baris chainable state "url".

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"agent1337/internal/registry"
)

// waybackBase URL dasar CDX API; test mengganti var ini.
var waybackBase = "https://web.archive.org"

// waybackReadCap batas byte respons CDX.
const waybackReadCap = 16 << 20

// waybackURLsPerDomain batas URL unik per domain (permintaan besar
// dibatasi; sisanya dilaporkan sebagai truncated).
const waybackURLsPerDomain = 500

// WaybackURLs mengembalikan definisi tool `wayback_urls`.
func WaybackURLs() *registry.Tool {
	return &registry.Tool{
		Name:        "wayback_urls",
		Version:     "1.0.0",
		Category:    "discovery",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1596.001",
		MitreName:   "Search Open Technical Databases: DNS/Passive DNS",
		MaxTargets:  8,
		ChainStates: []string{"url"},
		Description: "Discover historical URLs of a domain from the Internet Archive CDX API: old endpoints, admin pages, backup files and parameters that were once public. Unique URLs are emitted as chainable rows. Read-only; the queried domain is disclosed to web.archive.org.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "Domains to query (apex or subdomain); may reference a previous task with task:<task_id>"},
			{Name: "limit", Type: registry.ParamInt, Default: int64(200), Min: i64(1), Max: i64(2000),
				Description: "Maximum archived URLs to fetch per domain"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(30000), Min: i64(2000), Max: i64(60000),
				Description: "Total budget per domain in milliseconds"},
		},
		Run: runWaybackURLs,
	}
}

type waybackCDXRow struct {
	URL       string `json:"url"`
	Timestamp string `json:"timestamp"`
	Status    string `json:"statuscode"`
	Mime      string `json:"mime_type"`
	Digest    string `json:"digest"`
}

type waybackDomainResult struct {
	Domain    string   `json:"domain"`
	Total     int      `json:"total"`
	Unique    int      `json:"unique"`
	Truncated bool     `json:"truncated,omitempty"`
	URLs      []string `json:"urls,omitempty"`
	State     string   `json:"state"` // archived | none | error
	Detail    string   `json:"detail,omitempty"`
}

func runWaybackURLs(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, _ := in.Params["targets"].([]string)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	limit := int(intParam(in.Params, "limit", 200))
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 30000)) * time.Millisecond

	client := &http.Client{Timeout: timeout}

	total := int64(len(targets))
	ev.Progress(0, total)

	results := make([]waybackDomainResult, 0, len(targets))
	counts := map[string]int64{}
	urlRows := int64(0)
	for i, raw := range targets {
		if err := ctx.Err(); err != nil {
			return registry.Output{}, fmt.Errorf("dibatalkan")
		}
		domain := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
		res := queryWayback(ctx, client, domain, limit)
		results = append(results, res)
		counts[res.State]++

		detail := res.Detail
		switch res.State {
		case "archived":
			detail = fmt.Sprintf("%d URL unik dari %d arsip", res.Unique, res.Total)
			if res.Truncated {
				detail += " (dipotong di batas limit)"
			}
		case "none":
			detail = "tidak ada arsip untuk domain ini"
		}
		ev.Row(registry.Row{Target: domain, State: res.State, Detail: sanitizeDetail(detail), Extra: marshalAny(res)})
		for _, u := range res.URLs {
			urlRows++
			ev.Row(registry.Row{Target: u, State: "url", Detail: "URL arsip historis"})
		}
		ev.Progress(int64(i+1), total)
	}

	for _, c := range []struct {
		key string
		n   int64
	}{
		{"domains", int64(len(targets))},
		{"archived", counts["archived"]},
		{"none", counts["none"]},
		{"urls", urlRows},
		{"errors", counts["error"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	refs, artErr := writeWaybackArtifacts(in.Workdir, results)
	if artErr != nil {
		ev.Log("error", "failed writing artifacts: "+artErr.Error())
		return registry.Output{}, artErr
	}

	samples := make([]string, 0, 20)
	for _, res := range results {
		if len(samples) >= 20 {
			break
		}
		switch res.State {
		case "archived":
			for _, u := range res.URLs {
				if len(samples) >= 20 {
					break
				}
				samples = append(samples, res.Domain+" → "+truncateFor(u, 140))
			}
		case "error":
			samples = append(samples, res.Domain+" error: "+truncateFor(res.Detail, 80))
		default:
			samples = append(samples, res.Domain+" tanpa arsip")
		}
	}
	ev.Log("info", fmt.Sprintf("wayback finished: %d domains, %d urls, %d errors",
		len(targets), urlRows, counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "wayback_urls",
			Counters: map[string]int64{
				"domains": int64(len(targets)), "archived": counts["archived"],
				"none": counts["none"], "urls": urlRows, "errors": counts["error"],
			},
			Samples: samples,
			Notes: []string{
				"PASIF: tidak ada koneksi ke target; query ke web.archive.org (domain terlihat oleh Internet Archive)",
				"URL arsip bisa sudah mati — verifikasi dengan http_probe sebelum menyimpulkan",
				"URL unik dinormalisasi (query string dibuang) supaya tidak banjir variasi parameter",
			},
		},
		Artifacts: refs,
	}, nil
}

// queryWayback menjalankan satu query CDX + dedup URL.
func queryWayback(ctx context.Context, client *http.Client, domain string, limit int) waybackDomainResult {
	res := waybackDomainResult{Domain: domain}
	if domain == "" {
		res.State = "error"
		res.Detail = "domain kosong"
		return res
	}
	q := url.Values{}
	q.Set("url", domain+"/*")
	q.Set("output", "json")
	q.Set("fl", "original,timestamp,statuscode,mime_type,digest")
	q.Set("collapse", "urlkey")
	q.Set("limit", itoa(limit))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, waybackBase+"/cdx/search/cdx?"+q.Encode(), nil)
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	req.Header.Set("User-Agent", "Agent1337-wayback_urls/1.0")
	resp, err := client.Do(req)
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, waybackReadCap))
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	if resp.StatusCode != http.StatusOK {
		res.State = "error"
		res.Detail = fmt.Sprintf("HTTP %d dari web.archive.org", resp.StatusCode)
		return res
	}

	urls, total, err := parseWaybackCDX(body, domain, waybackURLsPerDomain)
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	res.Total, res.Unique, res.URLs = total, len(urls), urls
	// Dipotong bila server mengembalikan sebanyak limit yang diminta
	// (kemungkinan masih ada lagi) atau cap internal tercapai.
	res.Truncated = total >= limit || len(urls) >= waybackURLsPerDomain
	if len(urls) == 0 {
		res.State = "none"
	} else {
		res.State = "archived"
	}
	return res
}

// parseWaybackCDX mengubah JSON CDX → URL unik tersortir. Format CDX
// JSON adalah array-of-array: baris pertama header, sisanya data.
// Murni (tanpa I/O) supaya bisa di-fuzz.
func parseWaybackCDX(body []byte, domain string, cap int) (urls []string, total int, err error) {
	var raw [][]string
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, 0, fmt.Errorf("JSON CDX tidak valid: %w", err)
	}
	if len(raw) == 0 {
		return nil, 0, nil
	}
	header := raw[0]
	col := map[string]int{}
	for i, h := range header {
		col[h] = i
	}
	urlIdx, ok := col["original"]
	if !ok {
		// Beberapa respons memakai nama "url".
		urlIdx, ok = col["url"]
		if !ok {
			return nil, 0, fmt.Errorf("header CDX tanpa kolom url")
		}
	}
	statusIdx, hasStatus := col["statuscode"]

	seen := map[string]bool{}
	suffix := "." + domain
	for _, row := range raw[1:] {
		if urlIdx >= len(row) {
			continue
		}
		total++
		u := strings.TrimSpace(row[urlIdx])
		if u == "" {
			continue
		}
		// Filter domain (defensif: CDX kadang membalas domain lain).
		lower := strings.ToLower(u)
		if !strings.Contains(lower, domain+"/") && !strings.Contains(lower, domain+":") &&
			!strings.HasSuffix(lower, domain) && !strings.Contains(lower, suffix) {
			continue
		}
		// Hanya arsip sukses (2xx/3xx) — 404 arsip bukan URL hidup.
		if hasStatus && statusIdx < len(row) {
			st := strings.TrimSpace(row[statusIdx])
			if st != "" && !strings.HasPrefix(st, "2") && !strings.HasPrefix(st, "3") {
				continue
			}
		}
		// Normalisasi: buang fragment, pertahankan path; query dibuang
		// supaya variasi parameter tidak membanjiri hasil.
		key := u
		if parsed, err := url.Parse(u); err == nil {
			parsed.Fragment = ""
			parsed.RawQuery = ""
			key = parsed.String()
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		urls = append(urls, key)
		if len(urls) >= cap {
			break
		}
	}
	sort.Strings(urls)
	return urls, total, nil
}

func writeWaybackArtifacts(workdir string, results []waybackDomainResult) ([]registry.ArtifactRef, error) {
	var txt strings.Builder
	total := 0
	for _, res := range results {
		fmt.Fprintf(&txt, "== %s [%s] %d url unik dari %d arsip\n", res.Domain, res.State, res.Unique, res.Total)
		for _, u := range res.URLs {
			txt.WriteString(u)
			txt.WriteString("\n")
			total++
		}
	}
	txtPath := workdir + "/wayback-urls.txt"
	if err := os.WriteFile(txtPath, []byte(txt.String()), 0o644); err != nil {
		return nil, err
	}
	jsonlPath := workdir + "/wayback-urls.jsonl"
	if err := writeJSONL(jsonlPath, results); err != nil {
		return nil, err
	}
	infoTxt, _ := os.Stat(txtPath)
	infoJSON, _ := os.Stat(jsonlPath)
	return []registry.ArtifactRef{
		{Name: "wayback-urls.txt", Kind: "text", Entries: int64(total), SizeBytes: fileSize(infoTxt)},
		{Name: "wayback-urls.jsonl", Kind: "jsonl", Entries: int64(len(results)), SizeBytes: fileSize(infoJSON)},
	}, nil
}
