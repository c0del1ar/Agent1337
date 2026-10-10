package tools

// ip_geo — geolokasi + ASN/ISP per alamat IP via layanan publik
// ipwho.is. READ-ONLY: query ke layanan pihak ketiga, TIDAK ada koneksi
// ke target. IP privat/loopback/link-local tidak dikirim ke mana pun —
// diklasifikasi offline.
//
// Ini layanan pihak ketiga: IP yang di-query terlihat oleh ipwho.is.
// Keterbukaan ini disebut di Description + Notes. Akurasi geolokasi
// bersifat perkiraan tingkat kota/region.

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

// ipGeoBase URL dasar ipwho.is; test mengganti var ini.
var ipGeoBase = "https://ipwho.is"

// ipGeoReadCap batas byte respons JSON per IP.
const ipGeoReadCap = 256 << 10

// IPGeo mengembalikan definisi tool `ip_geo`.
func IPGeo() *registry.Tool {
	return &registry.Tool{
		Name:        "ip_geo",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1590.005",
		MitreName:   "Gather Victim Network Information: IP Addresses",
		MaxTargets:  64,
		ChainStates: []string{"located"},
		Description: "Geolocate IPs and hosts (country, region, city, coordinates) with ASN/ISP/org via the public ipwho.is API. No connection to the target; private/loopback/link-local ranges are classified offline and never sent. Queried IPs are disclosed to ipwho.is.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "IPs or hostnames to geolocate; may reference a previous task with task:<task_id>"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000), Min: i64(1000), Max: i64(30000),
				Description: "HTTP timeout per IP in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(4), Min: i64(1), Max: i64(8),
				Description: "Parallel lookups"},
		},
		Run: runIPGeo,
	}
}

type ipGeoResult struct {
	Target      string  `json:"target"`
	IP          string  `json:"ip,omitempty"`
	Type        string  `json:"type,omitempty"` // IPv4 | IPv6
	Continent   string  `json:"continent,omitempty"`
	Country     string  `json:"country,omitempty"`
	CountryCode string  `json:"country_code,omitempty"`
	Region      string  `json:"region,omitempty"`
	City        string  `json:"city,omitempty"`
	Latitude    float64 `json:"latitude,omitempty"`
	Longitude   float64 `json:"longitude,omitempty"`
	ASN         int64   `json:"asn,omitempty"`
	Org         string  `json:"org,omitempty"`
	ISP         string  `json:"isp,omitempty"`
	Timezone    string  `json:"timezone,omitempty"`
	State       string  `json:"state"` // located | private | reserved | error
	Detail      string  `json:"detail,omitempty"`
}

// ipGeoResponse skema respons ipwho.is (subset yang dipakai).
type ipGeoResponse struct {
	IP          string  `json:"ip"`
	Success     bool    `json:"success"`
	Message     string  `json:"message"`
	Type        string  `json:"type"`
	Continent   string  `json:"continent"`
	Country     string  `json:"country"`
	CountryCode string  `json:"country_code"`
	Region      string  `json:"region"`
	City        string  `json:"city"`
	Latitude    float64 `json:"latitude"`
	Longitude   float64 `json:"longitude"`
	Connection  struct {
		ASN    int64  `json:"asn"`
		Org    string `json:"org"`
		ISP    string `json:"isp"`
		Domain string `json:"domain"`
	} `json:"connection"`
	Timezone struct {
		ID string `json:"id"`
	} `json:"timezone"`
}

// ipGeoIsBogon melaporkan apakah IP privat/loopback/link-local/multicast
// /unspecified — tidak layak dikirim ke layanan publik.
func ipGeoIsBogon(ip net.IP) bool {
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
}

func runIPGeo(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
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

	results := make([]ipGeoResult, len(targets))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(concurrency)
	var done atomic.Int64
	for i, raw := range targets {
		i, raw := i, raw
		g.Go(func() error {
			if err := gctx.Err(); err != nil {
				return nil
			}
			results[i] = queryIPGeo(gctx, client, strings.TrimSpace(raw))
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
		detail := res.Detail
		switch res.State {
		case "located":
			parts := make([]string, 0, 4)
			loc := strings.Trim(strings.Join([]string{res.City, res.Region, res.Country}, ", "), ", ")
			if loc != "" {
				parts = append(parts, loc)
			}
			if res.Org != "" {
				parts = append(parts, "ASN"+itoa(int(res.ASN))+" "+res.Org)
			} else if res.ISP != "" {
				parts = append(parts, res.ISP)
			}
			detail = strings.Join(parts, " — ")
		}
		ev.Row(registry.Row{Target: res.Target, State: res.State, Detail: sanitizeDetail(detail), Extra: marshalAny(res)})
	}

	for _, c := range []struct {
		key string
		n   int64
	}{
		{"ips", int64(len(targets))},
		{"located", counts["located"]},
		{"private", counts["private"]},
		{"reserved", counts["reserved"]},
		{"errors", counts["error"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writeIPGeoArtifact(in.Workdir, results); err != nil {
		ev.Log("error", "failed writing artifact: "+err.Error())
		return registry.Output{}, err
	}

	samples := make([]string, 0, 20)
	for _, res := range results {
		if len(samples) >= 20 {
			break
		}
		switch res.State {
		case "located":
			samples = append(samples, fmt.Sprintf("%s → %s, %s (%s) ASN%d %s",
				res.Target, res.City, res.Country, res.CountryCode, res.ASN, truncateFor(res.Org, 60)))
		case "private":
			samples = append(samples, res.Target+" → alamat privat/loopback (tidak dikirim ke layanan)")
		default:
			samples = append(samples, res.Target+" → "+res.State+": "+truncateFor(res.Detail, 100))
		}
	}
	ev.Log("info", fmt.Sprintf("ip geo finished: %d located, %d private, %d errors",
		counts["located"], counts["private"], counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "ip_geo",
			Counters: map[string]int64{
				"ips": int64(len(targets)), "located": counts["located"],
				"private": counts["private"], "reserved": counts["reserved"],
				"errors": counts["error"],
			},
			Samples: samples,
			Notes: []string{
				"read-only: query ke layanan publik ipwho.is — IP yang dicek terlihat oleh layanan itu (alamat privat tidak pernah dikirim)",
				"geolokasi perkiraan tingkat kota/region (basis data IP, bukan posisi pasti); koordinat bisa meleset puluhan km",
				"ASN/ISP menunjukkan jaringan pengumum alamat, bukan pemilik perangkat",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "ip_geo.json", Kind: "json"}},
	}, nil
}

// queryIPGeo memproses satu target: bogon dicek offline, sisanya via API.
func queryIPGeo(ctx context.Context, client *http.Client, target string) ipGeoResult {
	res := ipGeoResult{Target: target}
	if ip := net.ParseIP(target); ip != nil && ipGeoIsBogon(ip) {
		res.IP = ip.String()
		res.State = "private"
		res.Detail = "alamat privat/loopback/link-local — tidak ada data publik"
		return res
	}

	endpoint := ipGeoBase + "/" + url.PathEscape(target)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		res.State = "error"
		res.Detail = "request: " + err.Error()
		return res
	}
	req.Header.Set("User-Agent", "Agent1337-ip_geo/1.0")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		res.State = "error"
		res.Detail = "http: " + err.Error()
		return res
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, ipGeoReadCap))
	if err != nil {
		res.State = "error"
		res.Detail = "baca respons: " + err.Error()
		return res
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		res.State = "error"
		res.Detail = "rate limited oleh ipwho.is (HTTP 429) — coba lagi nanti"
		return res
	}
	if resp.StatusCode != http.StatusOK {
		res.State = "error"
		res.Detail = fmt.Sprintf("HTTP %d dari layanan", resp.StatusCode)
		return res
	}

	var data ipGeoResponse
	if err := json.Unmarshal(body, &data); err != nil {
		res.State = "error"
		res.Detail = "respons bukan JSON valid: " + err.Error()
		return res
	}
	if !data.Success {
		msg := strings.TrimSpace(data.Message)
		if strings.Contains(strings.ToLower(msg), "reserved") {
			res.State = "reserved"
			res.Detail = msg
			return res
		}
		res.State = "error"
		if msg == "" {
			msg = "layanan menolak query"
		}
		res.Detail = msg
		return res
	}

	res.IP = data.IP
	res.Type = data.Type
	res.Continent = data.Continent
	res.Country = data.Country
	res.CountryCode = data.CountryCode
	res.Region = data.Region
	res.City = data.City
	res.Latitude = data.Latitude
	res.Longitude = data.Longitude
	res.ASN = data.Connection.ASN
	res.Org = data.Connection.Org
	if res.Org == "" {
		res.Org = data.Connection.ISP
	}
	res.ISP = data.Connection.ISP
	res.Timezone = data.Timezone.ID
	res.State = "located"
	return res
}

func writeIPGeoArtifact(workdir string, results []ipGeoResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/ip_geo.json", append(b, '\n'), 0o644)
}
