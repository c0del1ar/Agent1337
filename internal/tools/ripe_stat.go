package tools

// ripe_stat — intel routing via RIPEstat: ASN → pemegang + daftar prefix
// yang diumumkan; IP → prefix penutup + ASN pengumum. READ-ONLY +
// PASIF: query ke layanan pihak ketiga (stat.ripe.net), TIDAK ada
// koneksi ke target. Target yang dicek terlihat oleh RIPEstat.
//
// Prefix hasil (state "prefix") adalah CIDR yang bisa dirantai ke
// consumer hostlist (discover_hosts/port_scan) — gateway mengekspansi
// CIDR saat dipakai, jadi jangan mengirim CIDR besar langsung ke tool
// ini: kirim satu IP, lalu rantai prefix hasilnya.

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
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"agent1337/internal/registry"
)

// ripeStatBase URL dasar RIPEstat; test mengganti var ini.
var ripeStatBase = "https://stat.ripe.net"

// ripeStatReadCap batas byte respons JSON per target (announced-prefixes
// AS besar bisa ratusan KB).
const ripeStatReadCap = 8 << 20

// ripeStatMaxPrefixes batas baris prefix yang dilaporkan per ASN.
const ripeStatMaxPrefixes = 100

// RipeStat mengembalikan definisi tool `ripe_stat`.
func RipeStat() *registry.Tool {
	return &registry.Tool{
		Name:        "ripe_stat",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1590.005",
		MitreName:   "Gather Victim Network Information: IP Addresses",
		MaxTargets:  32,
		ChainStates: []string{"prefix"},
		Description: "Routing intelligence from RIPEstat: for an ASN, its holder and announced prefixes (chainable CIDR rows); for an IP, the covering prefix and announcing ASN. No packets to the target; the queried ASN/IP is disclosed to stat.ripe.net.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "ASNs (AS13335 or 13335) or single IPs to look up; may reference a previous task with task:<task_id>"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(15000), Min: i64(1000), Max: i64(30000),
				Description: "HTTP timeout per target in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(2), Min: i64(1), Max: i64(4),
				Description: "Parallel lookups"},
		},
		Run: runRipeStat,
	}
}

type ripePrefixRow struct {
	Prefix string `json:"prefix"`
}

type ripeResult struct {
	Target      string          `json:"target"`
	Kind        string          `json:"kind,omitempty"` // asn | ip
	Resource    string          `json:"resource,omitempty"`
	Holder      string          `json:"holder,omitempty"`
	Announced   bool            `json:"announced,omitempty"`
	Block       string          `json:"block,omitempty"`
	Related     []string        `json:"related_prefixes,omitempty"`
	ASNs        []string        `json:"asns,omitempty"`
	Prefixes    []ripePrefixRow `json:"prefixes,omitempty"`
	PrefixCount int             `json:"prefix_count,omitempty"`
	Truncated   bool            `json:"truncated,omitempty"`
	State       string          `json:"state"` // asn | prefix | unknown | invalid | error
	Detail      string          `json:"detail,omitempty"`
}

// ripeEnvelope bentuk umum respons RIPEstat.
type ripeEnvelope struct {
	Status     string          `json:"status"`
	StatusCode int             `json:"status_code"`
	Data       json.RawMessage `json:"data"`
}

type ripeASOverview struct {
	Type      string `json:"type"`
	Resource  string `json:"resource"`
	Holder    string `json:"holder"`
	Announced bool   `json:"announced"`
	Block     struct {
		Resource string `json:"resource"`
		Desc     string `json:"desc"`
		Name     string `json:"name"`
	} `json:"block"`
}

type ripePrefixOverview struct {
	Resource        string   `json:"resource"`
	Announced       bool     `json:"announced"`
	IsLessSpecific  bool     `json:"is_less_specific"`
	RelatedPrefixes []string `json:"related_prefixes"`
	ASNs            []struct {
		ASN    int64  `json:"asn"`
		Holder string `json:"holder"`
	} `json:"asns"`
	Block struct {
		Resource string `json:"resource"`
		Desc     string `json:"desc"`
		Name     string `json:"name"`
	} `json:"block"`
}

type ripeAnnouncedPrefixes struct {
	Prefixes []struct {
		Prefix string `json:"prefix"`
	} `json:"prefixes"`
}

func runRipeStat(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, _ := in.Params["targets"].([]string)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 15000)) * time.Millisecond
	concurrency := int(intParam(in.Params, "concurrency", 2))
	if concurrency < 1 {
		concurrency = 1
	}

	client := &http.Client{Timeout: timeout}

	total := int64(len(targets))
	ev.Progress(0, total)

	results := make([]ripeResult, len(targets))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(concurrency)
	var done atomic.Int64
	for i, raw := range targets {
		i, raw := i, raw
		g.Go(func() error {
			if err := gctx.Err(); err != nil {
				return nil
			}
			results[i] = queryRipeStat(gctx, client, strings.TrimSpace(raw))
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
	prefixRows := int64(0)
	for _, res := range results {
		counts[res.State]++
		detail := res.Detail
		switch res.State {
		case "asn":
			detail = res.Holder
			if len(res.Prefixes) > 0 {
				detail += fmt.Sprintf(" — %d prefix", len(res.Prefixes))
				if res.Truncated {
					detail += fmt.Sprintf(" (dipotong dari %d)", res.PrefixCount)
				}
			}
		case "prefix":
			if res.Holder != "" {
				detail = res.Resource + " — " + res.Holder
			} else {
				detail = res.Resource
			}
			if !res.Announced {
				detail += " (tidak diumumkan langsung)"
			}
		case "unknown":
			detail = "tidak ada data untuk resource ini"
		}
		// Mode IP: Target baris = CIDR prefix penutup (bukan IP input) —
		// baris ini yang chainable ke consumer hostlist, dan gateway
		// mengekspansi CIDR-nya saat dipakai.
		rowTarget := res.Target
		if res.Kind == "ip" && res.State == "prefix" && res.Resource != "" {
			rowTarget = res.Resource
		}
		ev.Row(registry.Row{Target: rowTarget, State: res.State, Detail: sanitizeDetail(detail), Extra: marshalAny(res)})
		for _, p := range res.Prefixes {
			prefixRows++
			pd := "prefix diumumkan"
			if res.Holder != "" {
				pd += " oleh " + truncateFor(res.Holder, 60)
			}
			ev.Row(registry.Row{Target: p.Prefix, State: "prefix", Detail: sanitizeDetail(pd)})
		}
	}

	for _, c := range []struct {
		key string
		n   int64
	}{
		{"targets", int64(len(targets))},
		{"asns", counts["asn"]},
		{"prefixes", counts["prefix"]},
		{"prefix_rows", prefixRows},
		{"unknown", counts["unknown"]},
		{"invalid", counts["invalid"]},
		{"errors", counts["error"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writeRipeArtifact(in.Workdir, results); err != nil {
		ev.Log("error", "failed writing artifact: "+err.Error())
		return registry.Output{}, err
	}

	samples := make([]string, 0, 20)
	for _, res := range results {
		if len(samples) >= 20 {
			break
		}
		switch res.State {
		case "asn":
			s := res.Target + " → " + truncateFor(res.Holder, 70)
			if len(res.Prefixes) > 0 {
				s += " (" + res.Prefixes[0].Prefix + " …)"
			}
			samples = append(samples, s)
		case "prefix":
			samples = append(samples, res.Target+" → "+res.Resource+" ("+truncateFor(res.Holder, 60)+")")
		case "error":
			samples = append(samples, res.Target+" error: "+truncateFor(res.Detail, 80))
		default:
			samples = append(samples, res.Target+" → "+res.State)
		}
	}
	ev.Log("info", fmt.Sprintf("ripe stat finished: %d asn, %d prefix, %d unknown, %d errors",
		counts["asn"], counts["prefix"], counts["unknown"], counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "ripe_stat",
			Counters: map[string]int64{
				"targets": int64(len(targets)), "asns": counts["asn"],
				"prefixes": counts["prefix"], "prefix_rows": prefixRows,
				"unknown": counts["unknown"], "invalid": counts["invalid"],
				"errors": counts["error"],
			},
			Samples: samples,
			Notes: []string{
				"read-only + pasif: query ke RIPEstat (stat.ripe.net) — ASN/IP yang dicek terlihat oleh layanan itu",
				"prefix hasil (state prefix) adalah CIDR pengumuman BGP — bisa dipakai sebagai target discover_hosts/port_scan lewat chaining",
				"BGP adalah pandangan routing, bukan kepemilikan aset: prefix bisa diumumkan pihak lain (transit/hijack)",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "ripe_stat.json", Kind: "json"}},
	}, nil
}

// queryRipeStat memproses satu target: ASN → holder + prefix; IP → prefix
// penutup + ASN pengumum.
func queryRipeStat(ctx context.Context, client *http.Client, target string) ripeResult {
	res := ripeResult{Target: target}

	// Klasifikasi target: ASN (AS13335 / 13335) atau IP.
	if asn, ok := parseASN(target); ok {
		res.Kind = "asn"
		res.Resource = "AS" + itoa(int(asn))
		return queryRipeASN(ctx, client, res, asn)
	}
	if ip := net.ParseIP(target); ip != nil {
		res.Kind = "ip"
		res.Resource = ip.String()
		return queryRipePrefix(ctx, client, res)
	}
	res.State = "invalid"
	res.Detail = "bukan ASN (AS13335/13335) atau alamat IP"
	return res
}

// parseASN mengenali "AS13335" / "as13335" / "13335" dalam rentang sah.
func parseASN(s string) (int64, bool) {
	up := strings.ToUpper(strings.TrimSpace(s))
	up = strings.TrimPrefix(up, "AS")
	if up == "" || len(up) > 10 {
		return 0, false
	}
	n, err := strconv.ParseInt(up, 10, 64)
	if err != nil || n < 1 || n > 4294967295 {
		return 0, false
	}
	return n, true
}

// queryRipeASN mengambil as-overview + announced-prefixes satu ASN.
func queryRipeASN(ctx context.Context, client *http.Client, res ripeResult, asn int64) ripeResult {
	raw, status, err := ripeGet(ctx, client, "/data/as-overview/data.json?resource=AS"+itoa(int(asn)))
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	if status != http.StatusOK {
		res.State = "error"
		res.Detail = fmt.Sprintf("HTTP %d dari RIPEstat", status)
		return res
	}
	var env ripeEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		res.State = "error"
		res.Detail = "respons bukan JSON valid: " + err.Error()
		return res
	}
	ov, err := parseRipeASOverview(env.Data)
	if err != nil {
		res.State = "error"
		res.Detail = "data as-overview tidak valid: " + err.Error()
		return res
	}
	if strings.TrimSpace(ov.Holder) == "" {
		res.State = "unknown"
		res.Detail = "RIPEstat tidak mengenal ASN ini"
		return res
	}
	res.Holder = ov.Holder
	res.Announced = ov.Announced
	res.Block = ov.Block.Resource

	// announced-prefixes: best-effort — kegagalan di sini tidak
	// menggagalkan baris ASN.
	if praw, pstatus, perr := ripeGet(ctx, client, "/data/announced-prefixes/data.json?resource=AS"+itoa(int(asn))); perr == nil && pstatus == http.StatusOK {
		var penv ripeEnvelope
		if json.Unmarshal(praw, &penv) == nil {
			prefixes, total, truncated := parseRipeAnnouncedPrefixes(penv.Data, ripeStatMaxPrefixes)
			res.PrefixCount = total
			res.Truncated = truncated
			for _, p := range prefixes {
				res.Prefixes = append(res.Prefixes, ripePrefixRow{Prefix: p})
			}
		}
	}
	res.State = "asn"
	return res
}

// queryRipePrefix mengambil prefix-overview satu IP.
func queryRipePrefix(ctx context.Context, client *http.Client, res ripeResult) ripeResult {
	raw, status, err := ripeGet(ctx, client, "/data/prefix-overview/data.json?resource="+url.QueryEscape(res.Resource))
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	if status != http.StatusOK {
		res.State = "error"
		res.Detail = fmt.Sprintf("HTTP %d dari RIPEstat", status)
		return res
	}
	var env ripeEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		res.State = "error"
		res.Detail = "respons bukan JSON valid: " + err.Error()
		return res
	}
	ov, err := parseRipePrefixOverview(env.Data)
	if err != nil {
		res.State = "error"
		res.Detail = "data prefix-overview tidak valid: " + err.Error()
		return res
	}
	if strings.TrimSpace(ov.Resource) == "" {
		res.State = "unknown"
		res.Detail = "RIPEstat tidak punya data prefix untuk IP ini"
		return res
	}
	res.Resource = ov.Resource
	res.Announced = ov.Announced
	res.Related = ov.RelatedPrefixes
	res.Block = ov.Block.Resource
	for _, a := range ov.ASNs {
		res.ASNs = append(res.ASNs, "AS"+itoa(int(a.ASN)))
		if res.Holder == "" {
			res.Holder = a.Holder
		}
	}
	res.State = "prefix"
	return res
}

// parseRipeASOverview mem-parse data as-overview. Murni supaya bisa
// di-fuzz.
func parseRipeASOverview(data json.RawMessage) (ripeASOverview, error) {
	var ov ripeASOverview
	if err := json.Unmarshal(data, &ov); err != nil {
		return ripeASOverview{}, err
	}
	return ov, nil
}

// parseRipePrefixOverview mem-parse data prefix-overview. Murni supaya
// bisa di-fuzz.
func parseRipePrefixOverview(data json.RawMessage) (ripePrefixOverview, error) {
	var ov ripePrefixOverview
	if err := json.Unmarshal(data, &ov); err != nil {
		return ripePrefixOverview{}, err
	}
	return ov, nil
}

// parseRipeAnnouncedPrefixes mem-parse data announced-prefixes: buang
// entri kosong, urut, potong di limit. Mengembalikan (prefix terpotong,
// total sebelum potong, dipotong?). Murni supaya bisa di-fuzz.
func parseRipeAnnouncedPrefixes(data json.RawMessage, limit int) ([]string, int, bool) {
	var ap ripeAnnouncedPrefixes
	if err := json.Unmarshal(data, &ap); err != nil {
		return nil, 0, false
	}
	prefixes := make([]string, 0, len(ap.Prefixes))
	for _, p := range ap.Prefixes {
		if p.Prefix != "" {
			prefixes = append(prefixes, p.Prefix)
		}
	}
	sort.Strings(prefixes)
	total := len(prefixes)
	if limit < 1 {
		limit = 1
	}
	truncated := total > limit
	if truncated {
		prefixes = prefixes[:limit]
	}
	return prefixes, total, truncated
}

// ripeGet GET satu path RIPEstat dengan UA tool.
func ripeGet(ctx context.Context, client *http.Client, path string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ripeStatBase+path, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "Agent1337-ripe_stat/1.0")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, ripeStatReadCap))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return body, resp.StatusCode, nil
}

func writeRipeArtifact(workdir string, results []ripeResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/ripe_stat.json", append(b, '\n'), 0o644)
}
