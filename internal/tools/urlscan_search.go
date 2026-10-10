package tools

// urlscan_search — riwayat scan publik sebuah domain atau IP via
// urlscan.io: URL yang pernah dipindai, IP/ASN hasil resolusi, server,
// dan judul halaman. READ-ONLY + PASIF: query ke layanan pihak ketiga
// (urlscan.io), TIDAK ada koneksi ke target. Target yang dicek terlihat
// oleh urlscan.io.
//
// URL hasil scan (state "scan") bisa dirantai: Target-nya URL asli yang
// pernah dipindai (mis. ke http_probe/web_crawl). Hasil adalah arsip
// publik — bisa memuat halaman lama yang sudah tidak ada.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"agent1337/internal/registry"
)

// urlscanBase URL dasar API urlscan.io; test mengganti var ini.
var urlscanBase = "https://urlscan.io"

// urlscanReadCap batas byte respons JSON per target.
const urlscanReadCap = 4 << 20

// UrlscanSearch mengembalikan definisi tool `urlscan_search`.
func UrlscanSearch() *registry.Tool {
	return &registry.Tool{
		Name:        "urlscan_search",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1596.005",
		MitreName:   "Search Open Technical Databases: Scan Databases",
		MaxTargets:  16,
		ChainStates: []string{"scan"},
		Description: "Search public urlscan.io scans of a domain or IP: previously scanned URLs, resolved IP/ASN, server banner and page title. Scanned URLs are emitted as chainable rows (state scan). No connection to the target; the queried domain/IP is disclosed to urlscan.io.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "Domains or IPs to search; may reference a previous task with task:<task_id>"},
			{Name: "limit", Type: registry.ParamInt, Default: int64(50), Min: i64(1), Max: i64(200),
				Description: "Maximum scanned URLs to emit per target"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(15000), Min: i64(1000), Max: i64(30000),
				Description: "HTTP timeout per target in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(2), Min: i64(1), Max: i64(4),
				Description: "Parallel lookups"},
		},
		Run: runUrlscanSearch,
	}
}

type urlscanScanRow struct {
	URL        string `json:"url"`
	IP         string `json:"ip,omitempty"`
	ASN        string `json:"asn,omitempty"`
	ASNName    string `json:"asnname,omitempty"`
	Server     string `json:"server,omitempty"`
	Status     string `json:"status,omitempty"`
	Title      string `json:"title,omitempty"`
	ScanID     string `json:"scan_id,omitempty"`
	Result     string `json:"result,omitempty"`
	Screenshot string `json:"screenshot,omitempty"`
}

type urlscanResult struct {
	Target      string           `json:"target"`
	Query       string           `json:"query,omitempty"`
	Total       int              `json:"total"`
	Emitted     int              `json:"emitted"`
	Truncated   bool             `json:"truncated,omitempty"`
	Scans       []urlscanScanRow `json:"scans,omitempty"`
	State       string           `json:"state"` // scans | none | invalid | error
	Detail      string           `json:"detail,omitempty"`
	RateLimited bool             `json:"rate_limited,omitempty"`
}

// urlscanResponse skema respons search API (subset yang dipakai).
type urlscanResponse struct {
	Total   int `json:"total"`
	Results []struct {
		ID   string `json:"_id"`
		Task struct {
			URL string `json:"url"`
		} `json:"task"`
		Page struct {
			URL     string `json:"url"`
			IP      string `json:"ip"`
			ASN     string `json:"asn"`
			ASNName string `json:"asnname"`
			Server  string `json:"server"`
			Status  string `json:"status"`
			Title   string `json:"title"`
		} `json:"page"`
		Result     string `json:"result"`
		Screenshot string `json:"screenshot"`
	} `json:"results"`
}

func runUrlscanSearch(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, _ := in.Params["targets"].([]string)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	limit := int(intParam(in.Params, "limit", 50))
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 15000)) * time.Millisecond
	concurrency := int(intParam(in.Params, "concurrency", 2))
	if concurrency < 1 {
		concurrency = 1
	}

	client := &http.Client{Timeout: timeout}

	total := int64(len(targets))
	ev.Progress(0, total)

	results := make([]urlscanResult, len(targets))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(concurrency)
	var done atomic.Int64
	for i, raw := range targets {
		i, raw := i, raw
		g.Go(func() error {
			if err := gctx.Err(); err != nil {
				return nil
			}
			results[i] = queryUrlscan(gctx, client, strings.TrimSpace(raw), limit)
			ev.Progress(done.Add(1), total)
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return registry.Output{}, err
	}
	if err := ctx.Err(); err != nil {
		return registry.Output{}, fmt.Errorf("dibatalkan")
	}

	// Emisi SETELAH semua selesai: urutan deterministik (target).
	sort.Slice(results, func(i, j int) bool { return results[i].Target < results[j].Target })

	counts := map[string]int64{}
	scanRows := int64(0)
	for _, res := range results {
		counts[res.State]++
		if res.RateLimited {
			counts["rate_limited"]++
		}
		detail := res.Detail
		switch res.State {
		case "scans":
			detail = fmt.Sprintf("%d scan, %d ditampilkan", res.Total, res.Emitted)
			if res.Truncated {
				detail += " (dipotong di batas limit)"
			}
		case "none":
			detail = "tidak ada scan publik untuk target ini"
		}
		ev.Row(registry.Row{Target: res.Target, State: res.State, Detail: sanitizeDetail(detail), Extra: marshalAny(res)})
		for _, s := range res.Scans {
			scanRows++
			sd := s.URL
			if s.IP != "" {
				sd += " → " + s.IP
			}
			if s.ASN != "" {
				sd += " (" + s.ASN + ")"
			}
			if s.Server != "" {
				sd += " server=" + truncateFor(s.Server, 40)
			}
			ev.Row(registry.Row{Target: s.URL, State: "scan", Detail: sanitizeDetail(sd)})
		}
	}

	for _, c := range []struct {
		key string
		n   int64
	}{
		{"targets", int64(len(targets))},
		{"scans", counts["scans"]},
		{"none", counts["none"]},
		{"results", scanRows},
		{"invalid", counts["invalid"]},
		{"errors", counts["error"]},
		{"rate_limited", counts["rate_limited"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writeUrlscanArtifact(in.Workdir, results); err != nil {
		ev.Log("error", "failed writing artifact: "+err.Error())
		return registry.Output{}, err
	}

	samples := make([]string, 0, 20)
	for _, res := range results {
		if len(samples) >= 20 {
			break
		}
		switch res.State {
		case "scans":
			for _, s := range res.Scans {
				if len(samples) >= 20 {
					break
				}
				samples = append(samples, res.Target+" → "+truncateFor(s.URL, 140))
			}
		case "error":
			samples = append(samples, res.Target+" error: "+truncateFor(res.Detail, 80))
		default:
			samples = append(samples, res.Target+" tanpa scan publik")
		}
	}
	ev.Log("info", fmt.Sprintf("urlscan finished: %d targets, %d scan rows, %d none, %d errors",
		len(targets), scanRows, counts["none"], counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "urlscan_search",
			Counters: map[string]int64{
				"targets": int64(len(targets)), "scans": counts["scans"],
				"none": counts["none"], "results": scanRows,
				"invalid": counts["invalid"], "errors": counts["error"],
				"rate_limited": counts["rate_limited"],
			},
			Samples: samples,
			Notes: []string{
				"read-only + pasif: query ke layanan publik urlscan.io — target yang dicek terlihat oleh layanan itu",
				"hasil adalah arsip scan publik pihak ketiga; halaman bisa sudah berubah/tidak ada saat ini",
				"URL hasil (state scan) bisa dirantai ke http_probe/web_crawl untuk verifikasi langsung",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "urlscan_scans.json", Kind: "json"}},
	}, nil
}

// queryUrlscan mencari scan publik satu target (domain atau IP).
func queryUrlscan(ctx context.Context, client *http.Client, target string, limit int) urlscanResult {
	res := urlscanResult{Target: target}
	// Normalisasi bentuk umum: strip skema/port/path, ambil host lowercase
	// (nama DNS case-insensitive; query urlscan lebih baik kanonik).
	host := target
	if strings.Contains(host, "://") {
		if u, err := url.Parse(host); err == nil && u.Host != "" {
			host = u.Hostname()
		}
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "" || strings.ContainsAny(host, " \t/?") {
		res.State = "invalid"
		res.Detail = "bukan domain atau IP valid"
		return res
	}

	// Query: IP → ip:<addr>, lainnya → domain:<host>.
	q := "domain:" + host
	if ip := net.ParseIP(host); ip != nil {
		q = "ip:" + ip.String()
		host = ip.String()
	}
	res.Query = q

	endpoint := urlscanBase + "/api/v1/search/?q=" + url.QueryEscape(q) + "&size=" + itoa(limit)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		res.State = "error"
		res.Detail = "request: " + err.Error()
		return res
	}
	req.Header.Set("User-Agent", "Agent1337-urlscan_search/1.0")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		res.State = "error"
		res.Detail = "http: " + err.Error()
		return res
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, urlscanReadCap))
	if err != nil {
		res.State = "error"
		res.Detail = "baca respons: " + err.Error()
		return res
	}

	switch resp.StatusCode {
	case http.StatusOK:
		data, err := parseURLScanResponse(body)
		if err != nil {
			res.State = "error"
			res.Detail = "respons bukan JSON valid: " + err.Error()
			return res
		}
		res.Total = data.Total
		res.Scans, res.Truncated = urlscanScanRows(data, limit)
		res.Emitted = len(res.Scans)
		if res.Emitted == 0 {
			res.State = "none"
			res.Detail = "tidak ada scan publik untuk target ini"
			return res
		}
		res.State = "scans"
		return res
	case http.StatusTooManyRequests:
		res.State = "error"
		res.RateLimited = true
		res.Detail = "rate limited oleh urlscan.io (HTTP 429) — coba lagi nanti"
		return res
	default:
		res.State = "error"
		res.Detail = fmt.Sprintf("HTTP %d dari layanan", resp.StatusCode)
		return res
	}
}

// parseURLScanResponse mengekstrak field respons search API. Murni
// supaya bisa di-fuzz.
func parseURLScanResponse(body []byte) (urlscanResponse, error) {
	var data urlscanResponse
	if err := json.Unmarshal(body, &data); err != nil {
		return urlscanResponse{}, err
	}
	return data, nil
}

// urlscanScanRows membangun baris scan dari results: dedup per URL (pakai
// page.url, fallback task.url), urut URL, potong di limit. Murni supaya
// bisa di-fuzz.
func urlscanScanRows(data urlscanResponse, limit int) ([]urlscanScanRow, bool) {
	if limit < 1 {
		limit = 1
	}
	seen := make(map[string]bool)
	rows := make([]urlscanScanRow, 0, len(data.Results))
	for _, r := range data.Results {
		u := r.Page.URL
		if u == "" {
			u = r.Task.URL
		}
		if u == "" || seen[u] {
			continue
		}
		seen[u] = true
		rows = append(rows, urlscanScanRow{
			URL: u, IP: r.Page.IP, ASN: r.Page.ASN, ASNName: r.Page.ASNName,
			Server: r.Page.Server, Status: r.Page.Status, Title: r.Page.Title,
			ScanID: r.ID, Result: r.Result, Screenshot: r.Screenshot,
		})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].URL < rows[j].URL })
	truncated := false
	if len(rows) > limit {
		rows = rows[:limit]
		truncated = true
	}
	return rows, truncated
}

func writeUrlscanArtifact(workdir string, results []urlscanResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/urlscan_scans.json", append(b, '\n'), 0o644)
}
