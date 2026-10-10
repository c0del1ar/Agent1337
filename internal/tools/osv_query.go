package tools

// osv_query — kerentanan paket perangkat lunak via OSV.dev (Open Source
// Vulnerabilities): ecosystem:paket@versi → daftar GHSA/CVE dengan
// severity dan rentang versi perbaikan. READ-ONLY + PASIF: query POST ke
// api.osv.dev, TIDAK ada koneksi ke target. Format spec divalidasi
// offline; spec yang tidak valid tidak pernah dikirim.
//
// Ini sisi supply-chain: nama+versi PAKET yang dicek terlihat oleh OSV,
// bukan data target. OSV menggabungkan banyak sumber (GitHub Advisory,
// PyPA, RustSec, Go vuln DB, ...).

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"agent1337/internal/registry"
)

// osvBase URL dasar OSV API; test mengganti var ini.
var osvBase = "https://api.osv.dev"

// osvReadCap batas byte respons per paket (django@2.2.0 = 303KB).
const osvReadCap = 4 << 20

// osvVulnRowCap batas baris vuln per paket (paket besar bisa 75+).
const osvVulnRowCap = 50

// osvEcosystems ekosistem yang dikenal + casing kanonik OSV.
var osvEcosystems = map[string]string{
	"npm":       "npm",
	"pypi":      "PyPI",
	"go":        "Go",
	"crates.io": "crates.io",
	"rubygems":  "RubyGems",
	"nuget":     "NuGet",
	"hex":       "Hex",
	"maven":     "Maven",
}

// osvSpec spec yang sudah di-parse: satu paket@versi.
type osvSpec struct {
	Raw       string
	Ecosystem string
	Name      string
	Version   string
	Valid     bool
	Detail    string
}

// OsvQuery mengembalikan definisi tool `osv_query`.
func OsvQuery() *registry.Tool {
	return &registry.Tool{
		Name:        "osv_query",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1588.006",
		MitreName:   "Obtain Capabilities: Vulnerabilities",
		MaxTargets:  16,
		Description: "Query OSV.dev for known vulnerabilities of a package version (supply-chain recon): ecosystem:package@version, e.g. npm:lodash@4.17.20, PyPI:django@2.2.0, Maven:org.apache.logging.log4j:log4j-core@2.14.1. Returns GHSA/CVE ids, severity and fixed versions. The queried package name+version is disclosed to api.osv.dev; invalid specs are classified offline and never sent. No packets to any target.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamString, Required: true,
				Description: "Package specs ecosystem:name@version, comma/newline separated (max 16). Ecosystems: npm, PyPI, Go, crates.io, RubyGems, NuGet, Hex, Maven (Maven names need group:artifact)"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000), Min: i64(1000), Max: i64(30000),
				Description: "HTTP timeout per package in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(2), Min: i64(1), Max: i64(4),
				Description: "Parallel package queries"},
		},
		Run: runOSVQuery,
	}
}

type osvResult struct {
	Target      string      `json:"target"`
	State       string      `json:"state"` // vulns|clean|invalid|error
	Ecosystem   string      `json:"ecosystem,omitempty"`
	Name        string      `json:"name,omitempty"`
	Version     string      `json:"version,omitempty"`
	Vulns       []osvVuln   `json:"vulns,omitempty"`
	Counters    osvCounters `json:"counters"`
	Truncated   bool        `json:"truncated,omitempty"`
	Detail      string      `json:"detail,omitempty"`
	RateLimited bool        `json:"rate_limited,omitempty"`
}

type osvCounters struct {
	Critical int `json:"critical,omitempty"`
	High     int `json:"high,omitempty"`
	Medium   int `json:"medium,omitempty"`
	Low      int `json:"low,omitempty"`
	Unknown  int `json:"unknown,omitempty"`
}

type osvVuln struct {
	ID       string   `json:"id"`
	Aliases  []string `json:"aliases,omitempty"`
	Severity string   `json:"severity"` // critical|high|medium|low|unknown
	Summary  string   `json:"summary,omitempty"`
	Fixed    string   `json:"fixed,omitempty"`
}

type osvQueryRequest struct {
	Package struct {
		Name      string `json:"name"`
		Ecosystem string `json:"ecosystem"`
	} `json:"package"`
	Version string `json:"version"`
}

type osvQueryResponse struct {
	Vulns []struct {
		ID               string         `json:"id"`
		Aliases          []string       `json:"aliases"`
		Summary          string         `json:"summary"`
		Details          string         `json:"details"`
		DatabaseSpecific map[string]any `json:"database_specific"`
		Affected         []osvAffected  `json:"affected"`
	} `json:"vulns"`
}

type osvAffected struct {
	Ranges []struct {
		Events []map[string]string `json:"events"`
	} `json:"ranges"`
}

// parseOSVSpec memecah "ecosystem:nama@versi" → spec tervalidasi. Murni
// supaya bisa di-fuzz: ekosistem dicocokkan case-insensitive, versi
// diambil setelah '@' TERAKHIR (nama Maven/npm bisa mengandung ':' dan
// '@' scope).
func parseOSVSpec(raw string) osvSpec {
	s := osvSpec{Raw: strings.TrimSpace(raw)}
	if s.Raw == "" {
		s.Detail = "spec kosong"
		return s
	}
	colon := strings.Index(s.Raw, ":")
	if colon <= 0 || colon == len(s.Raw)-1 {
		s.Detail = "format harus ecosystem:paket@versi (contoh: npm:lodash@4.17.20)"
		return s
	}
	eco := strings.ToLower(strings.TrimSpace(s.Raw[:colon]))
	canon, ok := osvEcosystems[eco]
	if !ok {
		s.Detail = "ekosistem tidak dikenal: " + s.Raw[:colon]
		return s
	}
	rest := strings.TrimSpace(s.Raw[colon+1:])
	at := strings.LastIndex(rest, "@")
	if at <= 0 || at == len(rest)-1 {
		s.Detail = "versi wajib: ecosystem:paket@versi"
		return s
	}
	s.Ecosystem = canon
	s.Name = strings.TrimSpace(rest[:at])
	s.Version = strings.TrimSpace(rest[at+1:])
	if s.Name == "" || s.Version == "" {
		s.Detail = "nama paket dan versi tidak boleh kosong"
		return s
	}
	s.Valid = true
	return s
}

func runOSVQuery(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	raw, _ := in.Params["targets"].(string)
	targets := splitCommaList(raw)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	if len(targets) > 16 {
		targets = targets[:16]
	}
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 10000)) * time.Millisecond
	concurrency := int(intParam(in.Params, "concurrency", 2))
	if concurrency < 1 {
		concurrency = 1
	}

	client := &http.Client{Timeout: timeout}

	total := int64(len(targets))
	ev.Progress(0, total)

	results := make([]osvResult, len(targets))
	specs := make([]osvSpec, len(targets))
	validIdx := make([]int, 0, len(targets))
	for i, t := range targets {
		s := parseOSVSpec(t)
		specs[i] = s
		if !s.Valid {
			results[i] = osvResult{Target: s.Raw, State: "invalid", Detail: s.Detail}
			continue
		}
		results[i] = osvResult{Target: s.Raw, Ecosystem: s.Ecosystem, Name: s.Name, Version: s.Version}
		validIdx = append(validIdx, i)
	}

	done := atomic.Int64{}
	done.Store(int64(len(targets) - len(validIdx)))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(concurrency)
	for _, i := range validIdx {
		i := i
		g.Go(func() error {
			if err := gctx.Err(); err != nil {
				return nil
			}
			results[i] = queryOSV(gctx, client, results[i], specs[i])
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
	sevTotal := map[string]int64{}
	vulnTotal := int64(0)
	truncated := false
	for _, res := range results {
		counts[res.State]++
		if res.Truncated {
			truncated = true
		}
		if res.RateLimited {
			counts["rate_limited"]++
		}
		vulnTotal += int64(res.Counters.Critical + res.Counters.High + res.Counters.Medium + res.Counters.Low + res.Counters.Unknown)
		sevTotal["critical"] += int64(res.Counters.Critical)
		sevTotal["high"] += int64(res.Counters.High)
		sevTotal["medium"] += int64(res.Counters.Medium)
		sevTotal["low"] += int64(res.Counters.Low)
		sevTotal["unknown"] += int64(res.Counters.Unknown)
	}
	for _, res := range results {
		detail := res.Detail
		switch res.State {
		case "vulns":
			detail = osvCountersDetail(res)
		case "clean":
			detail = "tidak ada kerentanan yang terdaftar untuk versi ini"
		}
		ev.Row(registry.Row{Target: res.Target, State: res.State, Detail: sanitizeDetail(detail), Extra: marshalAny(res)})
		for _, v := range res.Vulns {
			extra := fmt.Sprintf("%s %s", res.Name, res.Version)
			if v.Fixed != "" {
				extra += " → fixed " + v.Fixed
			}
			ev.Row(registry.Row{Target: v.ID, State: v.Severity, Detail: sanitizeDetail(osvVulnDetail(v, res)), Extra: extra})
		}
	}

	for _, c := range []struct {
		key string
		n   int64
	}{
		{"packages", int64(len(targets))},
		{"vulns", vulnTotal}, // total baris vuln (dipotong di 50/paket)
		{"critical", sevTotal["critical"]},
		{"high", sevTotal["high"]},
		{"medium", sevTotal["medium"]},
		{"low", sevTotal["low"]},
		{"unknown", sevTotal["unknown"]},
		{"clean", counts["clean"]},
		{"invalid", counts["invalid"]},
		{"truncated", boolCount(truncated)},
		{"errors", counts["error"]},
		{"rate_limited", counts["rate_limited"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writeOSVArtifact(in.Workdir, results); err != nil {
		ev.Log("error", "failed writing artifact: "+err.Error())
		return registry.Output{}, err
	}

	samples := make([]string, 0, 20)
	for _, res := range results {
		if len(samples) >= 20 {
			break
		}
		switch res.State {
		case "vulns":
			samples = append(samples, fmt.Sprintf("%s → %d vuln (%d critical, %d high)", res.Target, len(res.Vulns), res.Counters.Critical, res.Counters.High))
		case "clean":
			samples = append(samples, res.Target+" → bersih (tidak ada advisory)")
		case "invalid":
			samples = append(samples, res.Target+" → invalid: "+truncateFor(res.Detail, 80))
		default:
			samples = append(samples, res.Target+" → "+res.State+": "+truncateFor(res.Detail, 100))
		}
	}
	ev.Log("info", fmt.Sprintf("osv_query finished: %d paket, %d vuln, %d errors",
		len(targets), vulnTotal, counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "osv_query",
			Counters: map[string]int64{
				"packages": int64(len(targets)),
				"vulns":    vulnTotal,
				"critical": sevTotal["critical"], "high": sevTotal["high"],
				"medium": sevTotal["medium"], "low": sevTotal["low"],
				"unknown": sevTotal["unknown"], "clean": counts["clean"],
				"invalid": counts["invalid"], "truncated": boolCount(truncated),
				"errors": counts["error"], "rate_limited": counts["rate_limited"],
			},
			Samples: samples,
			Notes: []string{
				"read-only + pasif: query ke api.osv.dev — nama+versi PAKET yang dicek terlihat oleh layanan itu (spec tidak valid tidak pernah dikirim)",
				"OSV menggabungkan banyak sumber advisory (GitHub, PyPA, RustSec, Go, ...); 'clean' berarti tidak ada advisory terdaftar, bukan jaminan bebas kerentanan",
				"baris vuln per paket dibatasi " + itoa(osvVulnRowCap) + " — cek artifact JSON untuk daftar lengkap",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "osv_query.json", Kind: "json"}},
	}, nil
}

// queryOSV satu paket: POST /v1/query.
func queryOSV(ctx context.Context, client *http.Client, res osvResult, spec osvSpec) osvResult {
	reqBody := osvQueryRequest{Version: spec.Version}
	reqBody.Package.Name = spec.Name
	reqBody.Package.Ecosystem = spec.Ecosystem
	body, err := json.Marshal(reqBody)
	if err != nil {
		res.State = "error"
		res.Detail = "marshal: " + err.Error()
		return res
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, osvBase+"/v1/query", bytes.NewReader(body))
	if err != nil {
		res.State = "error"
		res.Detail = "request: " + err.Error()
		return res
	}
	req.Header.Set("User-Agent", "Agent1337-osv_query/1.0")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		res.State = "error"
		res.Detail = "http: " + err.Error()
		return res
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, osvReadCap))
	if err != nil {
		res.State = "error"
		res.Detail = "baca respons: " + err.Error()
		return res
	}

	switch resp.StatusCode {
	case http.StatusOK:
		vulns, err := parseOSVResponse(respBody)
		if err != nil {
			res.State = "error"
			res.Detail = "respons bukan JSON valid: " + err.Error()
			return res
		}
		if len(vulns) == 0 {
			res.State = "clean"
			return res
		}
		res.State = "vulns"
		for _, v := range vulns {
			sev := v.Severity
			switch sev {
			case "critical":
				res.Counters.Critical++
			case "high":
				res.Counters.High++
			case "medium":
				res.Counters.Medium++
			case "low":
				res.Counters.Low++
			default:
				res.Counters.Unknown++
			}
			if len(res.Vulns) < osvVulnRowCap {
				res.Vulns = append(res.Vulns, v)
			} else {
				res.Truncated = true
			}
		}
		return res
	case http.StatusTooManyRequests:
		res.State = "error"
		res.RateLimited = true
		res.Detail = "rate limited oleh OSV (HTTP 429) — coba lagi nanti"
		return res
	default:
		res.State = "error"
		res.Detail = fmt.Sprintf("HTTP %d dari OSV", resp.StatusCode)
		return res
	}
}

// parseOSVResponse mengekstrak vuln dari respons OSV: id, alias CVE,
// severity (database_specific dulu, fallback keyword), summary, dan
// versi fixed pertama dari events. Murni supaya bisa di-fuzz.
func parseOSVResponse(body []byte) ([]osvVuln, error) {
	var doc osvQueryResponse
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, err
	}
	out := make([]osvVuln, 0, len(doc.Vulns))
	for _, v := range doc.Vulns {
		sev := osvSeverity(v.DatabaseSpecific, v.Summary, v.Details)
		fixed := ""
		for _, a := range v.Affected {
			for _, r := range a.Ranges {
				for _, ev := range r.Events {
					if f := ev["fixed"]; f != "" && fixed == "" {
						fixed = f
					}
				}
			}
			if fixed != "" {
				break
			}
		}
		out = append(out, osvVuln{
			ID:       v.ID,
			Aliases:  v.Aliases,
			Severity: sev,
			Summary:  truncateFor(strings.TrimSpace(v.Summary), 140),
			Fixed:    fixed,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		wi, wj := osvSeverityWeight(out[i].Severity), osvSeverityWeight(out[j].Severity)
		if wi != wj {
			return wi < wj
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// osvSeverity menentukan severity: database_specific.severity dulu
// (CRITICAL/HIGH/MODERATE/LOW), fallback keyword di summary/details.
// Murni.
func osvSeverity(db map[string]any, summary, details string) string {
	if db != nil {
		if s, ok := db["severity"].(string); ok {
			if n := normalizeSeverity(s); n != "" {
				return n
			}
		}
	}
	text := strings.ToUpper(summary + " " + details)
	switch {
	case strings.Contains(text, "CRITICAL"):
		return "critical"
	case strings.Contains(text, "HIGH"):
		return "high"
	case strings.Contains(text, "MODERATE"), strings.Contains(text, "MEDIUM"):
		return "medium"
	case strings.Contains(text, "LOW"):
		return "low"
	}
	return "unknown"
}

func osvSeverityWeight(s string) int {
	switch s {
	case "critical":
		return 0
	case "high":
		return 1
	case "medium":
		return 2
	case "low":
		return 3
	default:
		return 4
	}
}

// osvCountersDetail merangkai ringkasan counter paket. Murni.
func osvCountersDetail(res osvResult) string {
	var parts []string
	for _, c := range []struct {
		name string
		n    int
	}{{"critical", res.Counters.Critical}, {"high", res.Counters.High},
		{"medium", res.Counters.Medium}, {"low", res.Counters.Low}, {"unknown", res.Counters.Unknown}} {
		if c.n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", c.name, c.n))
		}
	}
	s := fmt.Sprintf("%d vuln", len(res.Vulns))
	if len(parts) > 0 {
		s += " (" + strings.Join(parts, ", ") + ")"
	}
	if res.Truncated {
		s += " — dipotong di " + itoa(osvVulnRowCap)
	}
	return s
}

// osvVulnDetail merangkai detail baris vuln. Murni.
func osvVulnDetail(v osvVuln, res osvResult) string {
	var parts []string
	cve := ""
	for _, a := range v.Aliases {
		if strings.HasPrefix(strings.ToUpper(a), "CVE-") {
			cve = a
			break
		}
	}
	if cve != "" {
		parts = append(parts, cve)
	}
	if v.Summary != "" {
		parts = append(parts, v.Summary)
	}
	if v.Fixed != "" {
		parts = append(parts, "fixed "+v.Fixed)
	}
	return strings.Join(parts, " — ")
}

func boolCount(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func writeOSVArtifact(workdir string, results []osvResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/osv_query.json", append(b, '\n'), 0o644)
}
