package tools

// greynoise_community — klasifikasi IP via GreyNoise Community API:
// apakah alamat pernah terlihat memindai internet (noise), merupakan
// layanan bisnis umum (RIOT), atau tidak pernah teramati. READ-ONLY +
// PASIF: query ke layanan pihak ketiga (api.greynoise.io), TIDAK ada
// koneksi ke target. IP privat/loopback/link-local dan input bukan-IPv4
// tidak pernah dikirim — diklasifikasi offline.
//
// Ini layanan pihak ketiga: IP yang di-query terlihat oleh GreyNoise.
// Komunitas API hanya menerima IPv4 — IPv6 dilaporkan "unsupported"
// tanpa dikirim.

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

// greyNoiseBase URL dasar GreyNoise Community API; test mengganti var ini.
var greyNoiseBase = "https://api.greynoise.io"

// greyNoiseReadCap batas byte respons JSON per IP.
const greyNoiseReadCap = 256 << 10

// GreyNoiseCommunity mengembalikan definisi tool `greynoise_community`.
func GreyNoiseCommunity() *registry.Tool {
	return &registry.Tool{
		Name:        "greynoise_community",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1596.005",
		MitreName:   "Search Open Technical Databases: Scan Databases",
		MaxTargets:  32,
		Description: "Classify IPv4 addresses via GreyNoise Community: internet scanner (noise), common business service (RIOT), or never observed. Useful to separate background scanning noise from targeted activity. No packets are sent to the target; private/loopback and non-IPv4 inputs are classified offline and never queried. Queried IPs are disclosed to api.greynoise.io.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "IPv4 addresses to classify; may reference a previous task with task:<task_id>"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000), Min: i64(1000), Max: i64(30000),
				Description: "HTTP timeout per IP in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(4), Min: i64(1), Max: i64(8),
				Description: "Parallel lookups"},
		},
		Run: runGreyNoise,
	}
}

type greyNoiseResult struct {
	Target         string `json:"target"`
	IP             string `json:"ip,omitempty"`
	Noise          bool   `json:"noise,omitempty"`
	RIOT           bool   `json:"riot,omitempty"`
	Classification string `json:"classification,omitempty"`
	Name           string `json:"name,omitempty"`
	Link           string `json:"link,omitempty"`
	LastSeen       string `json:"last_seen,omitempty"`
	Message        string `json:"message,omitempty"`
	State          string `json:"state"` // scanner | riot | observed | quiet | private | unsupported | invalid | error
	Detail         string `json:"detail,omitempty"`
	RateLimited    bool   `json:"rate_limited,omitempty"`
}

// greyNoiseResponse skema respons Community API (subset yang dipakai).
type greyNoiseResponse struct {
	IP             string `json:"ip"`
	Noise          bool   `json:"noise"`
	RIOT           bool   `json:"riot"`
	Classification string `json:"classification"`
	Name           string `json:"name"`
	Link           string `json:"link"`
	LastSeen       string `json:"last_seen"`
	Message        string `json:"message"`
}

func runGreyNoise(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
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

	results := make([]greyNoiseResult, len(targets))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(concurrency)
	var done atomic.Int64
	for i, raw := range targets {
		i, raw := i, raw
		g.Go(func() error {
			if err := gctx.Err(); err != nil {
				return nil
			}
			results[i] = queryGreyNoise(gctx, client, strings.TrimSpace(raw))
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
		case "scanner":
			detail = res.Classification
			if res.Name != "" {
				detail += " — " + res.Name
			}
			if res.LastSeen != "" {
				detail += " (terakhir " + res.LastSeen + ")"
			}
		case "riot":
			detail = "layanan bisnis umum"
			if res.Name != "" {
				detail = res.Name + " — layanan bisnis umum"
			}
		case "observed":
			detail = "pernah teramati, bukan scanner yang dikenal"
		case "quiet":
			detail = "tidak pernah teramati memindai internet"
		}
		ev.Row(registry.Row{Target: res.Target, State: res.State, Detail: sanitizeDetail(detail), Extra: marshalAny(res)})
	}

	for _, c := range []struct {
		key string
		n   int64
	}{
		{"ips", int64(len(targets))},
		{"scanners", counts["scanner"]},
		{"riot", counts["riot"]},
		{"observed", counts["observed"]},
		{"quiet", counts["quiet"]},
		{"private", counts["private"]},
		{"unsupported", counts["unsupported"]},
		{"invalid", counts["invalid"]},
		{"errors", counts["error"]},
		{"rate_limited", counts["rate_limited"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writeGreyNoiseArtifact(in.Workdir, results); err != nil {
		ev.Log("error", "failed writing artifact: "+err.Error())
		return registry.Output{}, err
	}

	samples := make([]string, 0, 20)
	for _, res := range results {
		if len(samples) >= 20 {
			break
		}
		switch res.State {
		case "scanner":
			samples = append(samples, fmt.Sprintf("%s → scanner (%s) %s", res.Target, res.Classification, truncateFor(res.Name, 60)))
		case "riot":
			samples = append(samples, fmt.Sprintf("%s → layanan bisnis (%s)", res.Target, truncateFor(res.Name, 60)))
		case "quiet":
			samples = append(samples, res.Target+" → tidak pernah teramati")
		case "private":
			samples = append(samples, res.Target+" → alamat privat/loopback (tidak dikirim ke layanan)")
		default:
			samples = append(samples, res.Target+" → "+res.State+": "+truncateFor(res.Detail, 100))
		}
	}
	ev.Log("info", fmt.Sprintf("greynoise finished: %d scanner, %d riot, %d quiet, %d errors",
		counts["scanner"], counts["riot"], counts["quiet"], counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "greynoise_community",
			Counters: map[string]int64{
				"ips": int64(len(targets)), "scanners": counts["scanner"],
				"riot": counts["riot"], "observed": counts["observed"],
				"quiet": counts["quiet"], "private": counts["private"],
				"unsupported": counts["unsupported"], "invalid": counts["invalid"],
				"errors": counts["error"], "rate_limited": counts["rate_limited"],
			},
			Samples: samples,
			Notes: []string{
				"read-only + pasif: query ke GreyNoise Community API — IP yang dicek terlihat oleh layanan itu (alamat privat/bukan-IPv4 tidak pernah dikirim)",
				"noise=true berarti alamat terlihat memindai internet secara umum — bukan bukti aktivitas yang menyasar organisasi Anda",
				"API komunitas hanya IPv4; IPv6 dilaporkan unsupported tanpa dikirim",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "greynoise_ips.json", Kind: "json"}},
	}, nil
}

// queryGreyNoise memproses satu target: bogon/non-IPv4 diklasifikasi
// offline, sisanya via API.
func queryGreyNoise(ctx context.Context, client *http.Client, target string) greyNoiseResult {
	res := greyNoiseResult{Target: target}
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
	if ip.To4() == nil {
		res.State = "unsupported"
		res.Detail = "GreyNoise Community hanya menerima IPv4"
		return res
	}

	endpoint := greyNoiseBase + "/v3/community/" + url.PathEscape(ip.String())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		res.State = "error"
		res.Detail = "request: " + err.Error()
		return res
	}
	req.Header.Set("User-Agent", "Agent1337-greynoise_community/1.0")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		res.State = "error"
		res.Detail = "http: " + err.Error()
		return res
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, greyNoiseReadCap))
	if err != nil {
		res.State = "error"
		res.Detail = "baca respons: " + err.Error()
		return res
	}

	switch resp.StatusCode {
	case http.StatusOK:
		data, err := parseGreyNoiseResponse(body)
		if err != nil {
			res.State = "error"
			res.Detail = "respons bukan JSON valid: " + err.Error()
			return res
		}
		res.Noise = data.Noise
		res.RIOT = data.RIOT
		res.Classification = data.Classification
		res.Name = data.Name
		res.Link = data.Link
		res.LastSeen = data.LastSeen
		res.Message = data.Message
		res.State = greyNoiseState(data)
		return res
	case http.StatusNotFound:
		// "IP not observed scanning the internet." — sinyal negatif yang
		// bermakna, bukan error.
		res.State = "quiet"
		res.Detail = "tidak pernah teramati memindai internet"
		return res
	case http.StatusTooManyRequests:
		res.State = "error"
		res.RateLimited = true
		res.Detail = "rate limited oleh GreyNoise (HTTP 429) — coba lagi nanti"
		return res
	default:
		res.State = "error"
		res.Detail = fmt.Sprintf("HTTP %d dari layanan", resp.StatusCode)
		return res
	}
}

// parseGreyNoiseResponse mengekstrak field respons Community API. Murni
// supaya bisa di-fuzz.
func parseGreyNoiseResponse(body []byte) (greyNoiseResponse, error) {
	var data greyNoiseResponse
	if err := json.Unmarshal(body, &data); err != nil {
		return greyNoiseResponse{}, err
	}
	return data, nil
}

// greyNoiseState memetakan klasifikasi respons: RIOT diutamakan, lalu
// noise, sisanya observed. Murni supaya bisa di-fuzz.
func greyNoiseState(data greyNoiseResponse) string {
	switch {
	case data.RIOT:
		return "riot"
	case data.Noise:
		return "scanner"
	default:
		return "observed"
	}
}

func writeGreyNoiseArtifact(workdir string, results []greyNoiseResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/greynoise_ips.json", append(b, '\n'), 0o644)
}
