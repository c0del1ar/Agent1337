package tools

// robtex_intel — intel AS/BGP + passive DNS via Robtex free API:
// IP → ASN/route/negara + riwayat nama host (reverse PDNS), domain →
// riwayat alamat/nama (forward PDNS). READ-ONLY + PASIF: query ke
// freeapi.robtex.com, TIDAK ada koneksi ke target. Alamat privat
// diklasifikasi offline dan tidak pernah dikirim.
//
// Passive DNS = catatan historis resolusi yang dikumpulkan dari cache
// resolver; bisa memuat host yang sudah lama tidak aktif. Timestamp
// Unix (time_first/time_last) ditampilkan sebagai tanggal UTC.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"agent1337/internal/registry"
)

// robtexBase URL dasar Robtex free API; test mengganti var ini.
var robtexBase = "https://freeapi.robtex.com"

// robtexReadCap batas byte respons per panggilan.
const robtexReadCap = 4 << 20

// robtexRowCap batas baris PDNS per target.
const robtexRowCap = 100

// RobtexIntel mengembalikan definisi tool `robtex_intel`.
func RobtexIntel() *registry.Tool {
	return &registry.Tool{
		Name:        "robtex_intel",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1596.001",
		MitreName:   "Search Open Technical Databases: DNS/Passive DNS",
		MaxTargets:  32,
		ChainStates: []string{"pdns"},
		Description: "Infrastructure intel via Robtex free API: for an IP, the announcing AS/route/country plus reverse passive-DNS hostname history; for a domain, forward passive-DNS history (A/AAAA/NS/MX/CNAME records with first/last seen). Passive — no packets to the target. Private IPs are classified offline and never sent. Queried IPs/domains are disclosed to freeapi.robtex.com. PDNS hostnames chain via task:<task_id>.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "IP addresses or domain names to look up; may reference a previous task with task:<task_id>"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000), Min: i64(1000), Max: i64(30000),
				Description: "HTTP timeout per request in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(2), Min: i64(1), Max: i64(4),
				Description: "Parallel lookups"},
		},
		Run: runRobtexIntel,
	}
}

type robtexResult struct {
	Target      string          `json:"target"`
	State       string          `json:"state"` // as|pdns|none|private|invalid|error
	IP          string          `json:"ip,omitempty"`
	ASN         int             `json:"asn,omitempty"`
	ASName      string          `json:"asname,omitempty"`
	ASDesc      string          `json:"asdesc,omitempty"`
	Country     string          `json:"country,omitempty"`
	BGPRoute    string          `json:"bgproute,omitempty"`
	WhoisDesc   string          `json:"whoisdesc,omitempty"`
	RouteDesc   string          `json:"routedesc,omitempty"`
	PasHosts    int             `json:"pas_hosts,omitempty"`
	PDNS        []robtexPDNSRec `json:"pdns,omitempty"`
	Truncated   bool            `json:"truncated,omitempty"`
	Detail      string          `json:"detail,omitempty"`
	RateLimited bool            `json:"rate_limited,omitempty"`
}

type robtexPDNSRec struct {
	RRName    string `json:"rrname"`
	RRData    string `json:"rrdata"`
	RRType    string `json:"rrtype"`
	TimeFirst int64  `json:"time_first"`
	TimeLast  int64  `json:"time_last"`
	Count     int    `json:"count"`
}

type robtexIPQuery struct {
	Status    string `json:"status"`
	City      string `json:"city"`
	Country   string `json:"country"`
	ASN       int    `json:"as"`
	BGPRoute  string `json:"bgproute"`
	ASName    string `json:"asname"`
	ASDesc    string `json:"asdesc"`
	WhoisDesc string `json:"whoisdesc"`
	RouteDesc string `json:"routedesc"`
	// pas = entri passive-DNS ringkas pada respons ipquery: o = nama host,
	// t = waktu (Unix detik, NUMBER di API nyata — RawMessage supaya tipe
	// apa pun tidak menggagalkan unmarshal; nilainya tidak dipakai).
	Pas []struct {
		O string          `json:"o"`
		T json.RawMessage `json:"t"`
	} `json:"pas"`
}

func runRobtexIntel(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, _ := in.Params["targets"].([]string)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 10000)) * time.Millisecond
	concurrency := int(intParam(in.Params, "concurrency", 2))
	if concurrency < 1 {
		concurrency = 1
	}

	client := &http.Client{Timeout: timeout}

	total := int64(len(targets))
	ev.Progress(0, total)

	results := make([]robtexResult, len(targets))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(concurrency)
	var done atomic.Int64
	for i, raw := range targets {
		i, raw := i, raw
		g.Go(func() error {
			if err := gctx.Err(); err != nil {
				return nil
			}
			results[i] = queryRobtex(gctx, client, strings.TrimSpace(raw))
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
	pdnsRows := int64(0)
	truncated := false
	for _, res := range results {
		counts[res.State]++
		if res.ASN > 0 {
			counts["asns"]++
		}
		pdnsRows += int64(len(res.PDNS))
		if res.Truncated {
			truncated = true
		}
		if res.RateLimited {
			counts["rate_limited"]++
		}
		if net.ParseIP(res.Target) != nil {
			counts["ips"]++
		} else {
			counts["domains"]++
		}
	}
	for _, res := range results {
		detail := res.Detail
		switch res.State {
		case "as":
			detail = robtexASDetail(res)
			// PDNS gagal setelah ipquery sukses: detail AS tetap, catatan
			// kegagalan PDNS ikut terlihat.
			if res.Detail != "" {
				detail += " — " + res.Detail
			}
		case "pdns":
			detail = robtexPDNSDetail(res)
		}
		ev.Row(registry.Row{Target: res.Target, State: res.State, Detail: sanitizeDetail(detail), Extra: marshalAny(res)})
		// Baris PDNS individual supaya bisa dirantai (host consumer):
		// mode reverse (IP) → hostname (rrname); mode forward (domain) → rrdata.
		reverse := res.IP != ""
		for _, rec := range res.PDNS {
			target := rec.RRData
			if reverse {
				target = rec.RRName
			}
			if target == "" {
				continue
			}
			ev.Row(registry.Row{
				Target: target, State: "pdns",
				Detail: fmt.Sprintf("%s %s ↔ %s — pertama %s, terakhir %s, x%d",
					rec.RRType, rec.RRName, rec.RRData, robtexDate(rec.TimeFirst), robtexDate(rec.TimeLast), rec.Count),
				Extra: marshalAny(rec),
			})
		}
	}

	for _, c := range []struct {
		key string
		n   int64
	}{
		{"targets", int64(len(targets))},
		{"ips", counts["ips"]},
		{"domains", counts["domains"]},
		{"asns", counts["asns"]},
		{"pdns_records", pdnsRows},
		{"none", counts["none"]},
		{"private", counts["private"]},
		{"invalid", counts["invalid"]},
		{"truncated", boolCount(truncated)},
		{"errors", counts["error"]},
		{"rate_limited", counts["rate_limited"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writeRobtexArtifact(in.Workdir, results); err != nil {
		ev.Log("error", "failed writing artifact: "+err.Error())
		return registry.Output{}, err
	}

	samples := make([]string, 0, 20)
	for _, res := range results {
		if len(samples) >= 20 {
			break
		}
		switch res.State {
		case "as":
			samples = append(samples, fmt.Sprintf("%s → AS%d %s (%s)", res.Target, res.ASN, truncateFor(res.ASName, 40), res.Country))
		case "pdns":
			samples = append(samples, fmt.Sprintf("%s → %d record passive-DNS", res.Target, len(res.PDNS)))
		case "none":
			samples = append(samples, res.Target+" → tidak ada data")
		default:
			samples = append(samples, res.Target+" → "+res.State+": "+truncateFor(res.Detail, 100))
		}
	}
	ev.Log("info", fmt.Sprintf("robtex_intel finished: %d as, %d pdns, %d none, %d errors",
		counts["as"], counts["pdns"], counts["none"], counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "robtex_intel",
			Counters: map[string]int64{
				"targets": int64(len(targets)), "ips": counts["ips"], "domains": counts["domains"],
				"asns": counts["asns"], "pdns_records": pdnsRows,
				"none": counts["none"], "private": counts["private"], "invalid": counts["invalid"],
				"truncated": boolCount(truncated), "errors": counts["error"], "rate_limited": counts["rate_limited"],
			},
			Samples: samples,
			Notes: []string{
				"read-only + pasif: query ke freeapi.robtex.com — IP/domain yang dicek terlihat oleh layanan itu (alamat privat tidak pernah dikirim)",
				"passive DNS = riwayat resolusi dari cache resolver pihak ketiga; bisa memuat host lama/tidak aktif — verifikasi sebelum bertindak",
				"baris PDNS per target dibatasi " + itoa(robtexRowCap) + " (urut rrname) — daftar lengkap ada di artifact robtex_intel.json",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "robtex_intel.json", Kind: "json"}},
	}, nil
}

// queryRobtex memproses satu target: IP → ipquery + pdns reverse;
// domain → pdns forward.
func queryRobtex(ctx context.Context, client *http.Client, target string) robtexResult {
	res := robtexResult{Target: target}
	if ip := net.ParseIP(target); ip != nil {
		if ipGeoIsBogon(ip) {
			res.State = "private"
			res.Detail = "alamat privat/loopback/link-local — tidak ada data publik"
			return res
		}
		res.IP = ip.String()

		// ipquery: AS/BGP/negara.
		body, status, err := robtexGet(ctx, client, robtexBase+"/ipquery/"+res.IP)
		if err != nil {
			res.State = "error"
			res.Detail = err.Error()
			return res
		}
		switch status {
		case http.StatusOK:
			var q robtexIPQuery
			if err := json.Unmarshal(body, &q); err != nil {
				res.State = "error"
				res.Detail = "respons bukan JSON valid: " + err.Error()
				return res
			}
			res.ASN = q.ASN
			res.ASName = q.ASName
			res.ASDesc = q.ASDesc
			res.Country = q.Country
			res.BGPRoute = q.BGPRoute
			res.WhoisDesc = q.WhoisDesc
			res.RouteDesc = q.RouteDesc
			res.PasHosts = len(q.Pas)
			if q.ASN == 0 && q.BGPRoute == "" && q.Country == "" {
				res.State = "none"
				res.Detail = "tidak ada data AS/BGP untuk alamat ini"
			} else {
				res.State = "as"
			}
		case http.StatusTooManyRequests:
			res.State = "error"
			res.RateLimited = true
			res.Detail = "rate limited oleh Robtex (HTTP 429) — coba lagi nanti"
			return res
		default:
			res.State = "error"
			res.Detail = fmt.Sprintf("HTTP %d dari Robtex ipquery", status)
			return res
		}

		// pdns reverse: riwayat hostname untuk IP.
		recs, err := robtexPDNS(ctx, client, robtexBase+"/pdns/reverse/"+res.IP)
		if err != nil {
			// ipquery sudah berhasil — simpan AS, catat PDNS gagal.
			res.Detail = "AS ok; PDNS gagal: " + err.Error()
			return res
		}
		recs, trunc := robtexCapPDNS(recs)
		res.PDNS = recs
		res.Truncated = trunc
		return res
	}

	// Domain mode: pdns forward.
	if !validRobtexDomain(target) {
		res.State = "invalid"
		res.Detail = "bukan IP atau domain valid"
		return res
	}
	recs, err := robtexPDNS(ctx, client, robtexBase+"/pdns/forward/"+target)
	if err != nil {
		res.State = "error"
		res.Detail = err.Error()
		return res
	}
	if len(recs) == 0 {
		res.State = "none"
		res.Detail = "tidak ada riwayat passive-DNS untuk domain ini"
		return res
	}
	recs, trunc := robtexCapPDNS(recs)
	res.State = "pdns"
	res.PDNS = recs
	res.Truncated = trunc
	return res
}

// robtexGet satu GET dengan UA + read cap; mengembalikan body, status.
func robtexGet(ctx context.Context, client *http.Client, url string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("request: %w", err)
	}
	req.Header.Set("User-Agent", "Agent1337-robtex_intel/1.0")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("http: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, robtexReadCap))
	if err != nil {
		return nil, 0, fmt.Errorf("baca respons: %w", err)
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, resp.StatusCode, nil
	}
	return body, resp.StatusCode, nil
}

// robtexPDNS mengambil + parse stream NDJSON PDNS. Murni parsing-nya
// (parseRobtexPDNSStream) supaya bisa di-fuzz.
func robtexPDNS(ctx context.Context, client *http.Client, url string) ([]robtexPDNSRec, error) {
	body, status, err := robtexGet(ctx, client, url)
	if err != nil {
		return nil, err
	}
	switch status {
	case http.StatusOK:
		return parseRobtexPDNSStream(body), nil
	case http.StatusTooManyRequests:
		return nil, fmt.Errorf("rate limited oleh Robtex (HTTP 429) — coba lagi nanti")
	case http.StatusNotFound:
		return nil, nil // dianggap kosong
	default:
		return nil, fmt.Errorf("HTTP %d dari Robtex pdns", status)
	}
}

// parseRobtexPDNSStream parse NDJSON: satu objek JSON per baris; baris
// rusak dilewati (stream bisa terpotong di read cap). Murni supaya bisa
// di-fuzz.
func parseRobtexPDNSStream(body []byte) []robtexPDNSRec {
	var out []robtexPDNSRec
	sc := bufio.NewScanner(bytes.NewReader(body))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var rec robtexPDNSRec
		if err := json.Unmarshal(line, &rec); err != nil {
			continue
		}
		if rec.RRName == "" && rec.RRData == "" {
			continue
		}
		out = append(out, rec)
	}
	return out
}

// robtexCapPDNS mengurutkan record (rrname, rrdata, tipe) dan memotong
// ke robtexRowCap. Murni.
func robtexCapPDNS(recs []robtexPDNSRec) ([]robtexPDNSRec, bool) {
	sort.Slice(recs, func(i, j int) bool {
		if recs[i].RRName != recs[j].RRName {
			return recs[i].RRName < recs[j].RRName
		}
		if recs[i].RRType != recs[j].RRType {
			return recs[i].RRType < recs[j].RRType
		}
		return recs[i].RRData < recs[j].RRData
	})
	if len(recs) > robtexRowCap {
		return recs[:robtexRowCap], true
	}
	return recs, false
}

// validRobtexDomain validasi domain sederhana untuk path URL (tanpa
// skema/path/spasi). Murni.
func validRobtexDomain(s string) bool {
	if s == "" || len(s) > 253 {
		return false
	}
	if strings.ContainsAny(s, " /?@\t:#") {
		return false
	}
	labels := strings.Split(s, ".")
	for _, l := range labels {
		if l == "" || len(l) > 63 {
			return false
		}
		for _, r := range l {
			if !(r == '-' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
				return false
			}
		}
	}
	return true
}

// robtexDate konversi Unix detik → "2006-01-02" UTC; 0 → "?".
func robtexDate(ts int64) string {
	if ts <= 0 {
		return "?"
	}
	return time.Unix(ts, 0).UTC().Format("2006-01-02")
}

// robtexASDetail rangkai detail baris AS. Murni.
func robtexASDetail(res robtexResult) string {
	var parts []string
	name := res.ASName
	if name == "" {
		name = res.ASDesc
	}
	if name == "" {
		name = "?"
	}
	parts = append(parts, fmt.Sprintf("AS%d %s", res.ASN, name))
	if res.BGPRoute != "" {
		parts = append(parts, "route "+res.BGPRoute)
	}
	if res.Country != "" {
		parts = append(parts, res.Country)
	}
	if res.PasHosts > 0 {
		parts = append(parts, fmt.Sprintf("%d host di pas", res.PasHosts))
	}
	if len(res.PDNS) > 0 {
		parts = append(parts, fmt.Sprintf("%d host di PDNS", len(res.PDNS)))
	}
	return strings.Join(parts, " — ")
}

// robtexPDNSDetail rangkai detail baris domain PDNS. Murni.
func robtexPDNSDetail(res robtexResult) string {
	n := len(res.PDNS)
	types := map[string]int{}
	for _, r := range res.PDNS {
		types[r.RRType]++
	}
	keys := make([]string, 0, len(types))
	for k := range types {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s %d", k, types[k]))
	}
	s := fmt.Sprintf("%d record passive-DNS", n)
	if len(parts) > 0 {
		s += " (" + strings.Join(parts, ", ") + ")"
	}
	if res.Truncated {
		s += " — dipotong di " + itoa(robtexRowCap)
	}
	return s
}

func writeRobtexArtifact(workdir string, results []robtexResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/robtex_intel.json", append(b, '\n'), 0o644)
}
