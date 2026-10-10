package tools

// shodan_internetdb — intel IP pasif via Shodan InternetDB: port terbuka,
// hostname, CPE, tag, dan CVE yang diketahui publik untuk satu alamat.
// READ-ONLY + PASIF: query ke layanan pihak ketiga (internetdb.shodan.io),
// TIDAK ada koneksi ke target. IP privat/loopback/link-local dan input
// bukan-IP tidak pernah dikirim — diklasifikasi offline.
//
// Ini layanan pihak ketiga: IP yang di-query terlihat oleh Shodan.
// Data adalah snapshot berkala (bukan hasil scan real-time) dan hanya
// menunjukkan yang pernah terlihat publik — bukan audit lengkap.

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

// internetDBBase URL dasar Shodan InternetDB; test mengganti var ini.
var internetDBBase = "https://internetdb.shodan.io"

// internetDBReadCap batas byte respons JSON per IP.
const internetDBReadCap = 512 << 10

// ShodanInternetDB mengembalikan definisi tool `shodan_internetdb`.
func ShodanInternetDB() *registry.Tool {
	return &registry.Tool{
		Name:        "shodan_internetdb",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1596.005",
		MitreName:   "Search Open Technical Databases: Scan Databases",
		MaxTargets:  32,
		Description: "Passive IP intelligence from Shodan InternetDB: open ports, hostnames, CPEs, tags and known CVEs as last seen by internet-wide scans. No packets are sent to the target; private/loopback ranges and non-IP inputs are classified offline and never queried. Queried IPs are disclosed to internetdb.shodan.io.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "IP addresses to look up; may reference a previous task with task:<task_id>"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000), Min: i64(1000), Max: i64(30000),
				Description: "HTTP timeout per IP in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(4), Min: i64(1), Max: i64(8),
				Description: "Parallel lookups"},
		},
		Run: runShodanInternetDB,
	}
}

type internetDBResult struct {
	Target      string   `json:"target"`
	IP          string   `json:"ip,omitempty"`
	Ports       []int    `json:"ports,omitempty"`
	Hostnames   []string `json:"hostnames,omitempty"`
	CPEs        []string `json:"cpes,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Vulns       []string `json:"vulns,omitempty"`
	State       string   `json:"state"` // host | none | private | invalid | error
	Detail      string   `json:"detail,omitempty"`
	RateLimited bool     `json:"rate_limited,omitempty"`
}

// internetDBResponse skema respons InternetDB (subset yang dipakai).
type internetDBResponse struct {
	IP        string   `json:"ip"`
	Ports     []int    `json:"ports"`
	Hostnames []string `json:"hostnames"`
	CPEs      []string `json:"cpes"`
	Tags      []string `json:"tags"`
	Vulns     []string `json:"vulns"`
}

func runShodanInternetDB(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, _ := in.Params["targets"].([]string)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 10000)) * time.Millisecond
	concurrency := int(intParam(in.Params, "concurrency", 4))
	if concurrency < 1 {
		concurrency = 1
	}

	client := &http.Client{Timeout: timeout}

	total := int64(len(targets))
	ev.Progress(0, total)

	results := make([]internetDBResult, len(targets))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(concurrency)
	var done atomic.Int64
	for i, raw := range targets {
		i, raw := i, raw
		g.Go(func() error {
			if err := gctx.Err(); err != nil {
				return nil
			}
			results[i] = queryInternetDB(gctx, client, strings.TrimSpace(raw))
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
	for _, res := range results {
		counts[res.State]++
		if res.RateLimited {
			counts["rate_limited"]++
		}
		detail := res.Detail
		switch res.State {
		case "host":
			parts := make([]string, 0, 3)
			parts = append(parts, fmt.Sprintf("%d port", len(res.Ports)))
			if len(res.Hostnames) > 0 {
				parts = append(parts, fmt.Sprintf("%d hostname", len(res.Hostnames)))
			}
			if len(res.Vulns) > 0 {
				parts = append(parts, fmt.Sprintf("%d CVE", len(res.Vulns)))
			}
			detail = strings.Join(parts, ", ")
		case "none":
			detail = "tidak ada data publik untuk IP ini"
		}
		ev.Row(registry.Row{Target: res.Target, State: res.State, Detail: sanitizeDetail(detail), Extra: marshalAny(res)})
	}

	for _, c := range []struct {
		key string
		n   int64
	}{
		{"ips", int64(len(targets))},
		{"hosts", counts["host"]},
		{"none", counts["none"]},
		{"private", counts["private"]},
		{"invalid", counts["invalid"]},
		{"errors", counts["error"]},
		{"rate_limited", counts["rate_limited"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writeInternetDBArtifact(in.Workdir, results); err != nil {
		ev.Log("error", "failed writing artifact: "+err.Error())
		return registry.Output{}, err
	}

	samples := make([]string, 0, 20)
	for _, res := range results {
		if len(samples) >= 20 {
			break
		}
		switch res.State {
		case "host":
			s := fmt.Sprintf("%s → %d port", res.Target, len(res.Ports))
			if len(res.Vulns) > 0 {
				s += fmt.Sprintf(", %d CVE", len(res.Vulns))
			}
			if len(res.Hostnames) > 0 {
				s += " — " + truncateFor(res.Hostnames[0], 60)
			}
			samples = append(samples, s)
		case "private":
			samples = append(samples, res.Target+" → alamat privat/loopback (tidak dikirim ke layanan)")
		default:
			samples = append(samples, res.Target+" → "+res.State+": "+truncateFor(res.Detail, 100))
		}
	}
	ev.Log("info", fmt.Sprintf("internetdb finished: %d hosts, %d none, %d private, %d errors",
		counts["host"], counts["none"], counts["private"], counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "shodan_internetdb",
			Counters: map[string]int64{
				"ips": int64(len(targets)), "hosts": counts["host"],
				"none": counts["none"], "private": counts["private"],
				"invalid": counts["invalid"], "errors": counts["error"],
				"rate_limited": counts["rate_limited"],
			},
			Samples: samples,
			Notes: []string{
				"read-only + pasif: query ke layanan publik Shodan InternetDB — IP yang dicek terlihat oleh layanan itu (alamat privat/bukan-IP tidak pernah dikirim)",
				"data adalah snapshot scan internet-wide berkala, bukan scan real-time dan bukan audit lengkap — port yang tidak terlihat bukan berarti tertutup",
				"port/CVE yang tampil adalah yang pernah terlihat publik; verifikasi sebelum bertindak",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "internetdb_hosts.json", Kind: "json"}},
	}, nil
}

// queryInternetDB memproses satu target: non-IP dan bogon diklasifikasi
// offline, sisanya via API.
func queryInternetDB(ctx context.Context, client *http.Client, target string) internetDBResult {
	res := internetDBResult{Target: target}
	ip := net.ParseIP(target)
	if ip == nil {
		res.State = "invalid"
		res.Detail = "bukan alamat IP"
		return res
	}
	res.IP = ip.String()
	if ipGeoIsBogon(ip) {
		res.State = "private"
		res.Detail = "alamat privat/loopback/link-local — tidak ada data publik"
		return res
	}

	endpoint := internetDBBase + "/" + url.PathEscape(ip.String())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		res.State = "error"
		res.Detail = "request: " + err.Error()
		return res
	}
	req.Header.Set("User-Agent", "Agent1337-shodan_internetdb/1.0")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		res.State = "error"
		res.Detail = "http: " + err.Error()
		return res
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, internetDBReadCap))
	if err != nil {
		res.State = "error"
		res.Detail = "baca respons: " + err.Error()
		return res
	}

	switch resp.StatusCode {
	case http.StatusOK:
		data, err := parseInternetDBResponse(body)
		if err != nil {
			res.State = "error"
			res.Detail = "respons bukan JSON valid: " + err.Error()
			return res
		}
		res.Ports = data.Ports
		res.Hostnames = data.Hostnames
		res.CPEs = data.CPEs
		res.Tags = data.Tags
		res.Vulns = data.Vulns
		res.State = "host"
		return res
	case http.StatusNotFound:
		res.State = "none"
		res.Detail = "tidak ada data publik untuk IP ini"
		return res
	case http.StatusTooManyRequests:
		res.State = "error"
		res.RateLimited = true
		res.Detail = "rate limited oleh InternetDB (HTTP 429) — coba lagi nanti"
		return res
	default:
		res.State = "error"
		res.Detail = fmt.Sprintf("HTTP %d dari layanan", resp.StatusCode)
		return res
	}
}

// parseInternetDBResponse mengekstrak field respons InternetDB. Murni
// supaya bisa di-fuzz.
func parseInternetDBResponse(body []byte) (internetDBResponse, error) {
	var data internetDBResponse
	if err := json.Unmarshal(body, &data); err != nil {
		return internetDBResponse{}, err
	}
	return data, nil
}

func writeInternetDBArtifact(workdir string, results []internetDBResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/internetdb_hosts.json", append(b, '\n'), 0o644)
}
