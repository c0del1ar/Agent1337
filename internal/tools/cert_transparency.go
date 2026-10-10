package tools

// cert_transparency — penemuan subdomain pasif via Certificate
// Transparency logs (crt.sh). READ-ONLY: satu query HTTPS per domain ke
// layanan publik; TIDAK ada koneksi ke target.
//
// Ini satu-satunya tool OSINT yang memakai layanan pihak ketiga: domain
// yang di-query terlihat oleh crt.sh (dan CT log yang mendasarinya).
// Keterbatasan dan keterbukaan ini disebut di Description + Notes.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"agent1337/internal/registry"
)

// crtShBase URL dasar crt.sh; test mengganti var ini.
var crtShBase = "https://crt.sh"

// crtShReadCap batas byte respons JSON (ribuan entri CT bisa besar).
const crtShReadCap = 8 << 20

// crtShNameCap batas nama unik yang disimpan per domain.
const crtShNameCap = 2048

// CertTransparency mengembalikan definisi tool `cert_transparency`.
func CertTransparency() *registry.Tool {
	return &registry.Tool{
		Name:        "cert_transparency",
		Version:     "1.0.0",
		Category:    "discovery",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1596.003",
		MitreName:   "Search Open Technical Databases: Digital Certificates",
		MaxTargets:  8,
		ChainStates: []string{"subdomain"},
		Description: "Passive subdomain discovery from Certificate Transparency logs via crt.sh: names that ever appeared in a certificate for %.domain. No connection to the target; the queried domain is disclosed to the public crt.sh service.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "Domains to query; may reference a previous task with task:<task_id>"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(30000), Min: i64(2000), Max: i64(60000),
				Description: "HTTP timeout per domain in milliseconds"},
		},
		Run: runCertTransparency,
	}
}

type ctDomainResult struct {
	Domain     string   `json:"domain"`
	Names      []string `json:"names,omitempty"`
	Wildcards  int      `json:"wildcards"`
	TotalCerts int      `json:"total_certs"`
	State      string   `json:"state"` // subdomain | none | error
	Detail     string   `json:"detail,omitempty"`
}

// crtShEntry satu entri JSON crt.sh.
type crtShEntry struct {
	CommonName string `json:"common_name"`
	NameValue  string `json:"name_value"`
	ID         int64  `json:"id"`
}

func runCertTransparency(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, _ := in.Params["targets"].([]string)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 30000)) * time.Millisecond

	client := &http.Client{Timeout: timeout}

	total := int64(len(targets))
	ev.Progress(0, total)

	results := make([]ctDomainResult, 0, len(targets))
	counts := map[string]int64{}
	for i, raw := range targets {
		if err := ctx.Err(); err != nil {
			return registry.Output{}, fmt.Errorf("dibatalkan")
		}
		domain := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
		res := queryCertTransparency(ctx, client, domain)
		results = append(results, res)
		counts[res.State]++

		state := res.State
		detail := res.Detail
		switch res.State {
		case "subdomain":
			detail = fmt.Sprintf("%d nama unik (%d wildcard, %d cert)", len(res.Names), res.Wildcards, res.TotalCerts)
			if len(res.Names) > 0 {
				show := res.Names
				if len(show) > 3 {
					show = show[:3]
				}
				detail += " — " + strings.Join(show, ", ")
			}
		case "none":
			detail = "tidak ada nama di CT log untuk domain ini"
		}
		ev.Row(registry.Row{Target: raw, State: state, Detail: sanitizeDetail(detail), Extra: marshalAny(res)})
		ev.Progress(int64(i+1), total)
	}

	for _, c := range []struct {
		key string
		n   int64
	}{
		{"domains", int64(len(targets))},
		{"subdomains", counts["subdomain"]},
		{"none", counts["none"]},
		{"errors", counts["error"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	refs, artErr := writeCTArtifacts(in.Workdir, results)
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
		case "subdomain":
			for _, n := range res.Names {
				if len(samples) >= 20 {
					break
				}
				samples = append(samples, res.Domain+" → "+n)
			}
		case "error":
			samples = append(samples, res.Domain+" error: "+truncateFor(res.Detail, 80))
		default:
			samples = append(samples, res.Domain+" "+res.State)
		}
	}
	ev.Log("info", fmt.Sprintf("cert transparency finished: %d domains, %d with names, %d errors",
		len(targets), counts["subdomain"], counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "cert_transparency",
			Counters: map[string]int64{
				"domains": int64(len(targets)), "subdomains": counts["subdomain"],
				"none": counts["none"], "errors": counts["error"],
			},
			Samples: samples,
			Notes: []string{
				"PASIF: tidak ada koneksi ke target; query ke layanan publik crt.sh (domain terlihat oleh crt.sh)",
				"bergantung pada CT log — nama yang tidak pernah masuk sertifikat tidak akan muncul",
				"wildcard (*.domain) dihitung, tidak dimasukkan sebagai nama",
			},
		},
		Artifacts: refs,
	}, nil
}

// queryCertTransparency menjalankan satu query crt.sh + dedup nama.
func queryCertTransparency(ctx context.Context, client *http.Client, domain string) ctDomainResult {
	res := ctDomainResult{Domain: domain}
	if domain == "" {
		res.State = "error"
		res.Detail = "domain kosong"
		return res
	}
	q := url.Values{}
	q.Set("q", "%."+domain)
	q.Set("output", "json")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, crtShBase+"/?"+q.Encode(), nil)
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	req.Header.Set("User-Agent", "Agent1337-cert_transparency/1.0")
	resp, err := client.Do(req)
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, crtShReadCap))
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	if resp.StatusCode == http.StatusNotFound {
		res.State = "none"
		return res
	}
	if resp.StatusCode != http.StatusOK {
		res.State = "error"
		res.Detail = fmt.Sprintf("HTTP %d dari crt.sh", resp.StatusCode)
		return res
	}

	names, wildcards, total, err := parseCrtShResponse(body, domain)
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	res.Names, res.Wildcards, res.TotalCerts = names, wildcards, total
	if len(names) == 0 {
		res.State = "none"
	} else {
		res.State = "subdomain"
	}
	return res
}

// parseCrtShResponse mengekstrak nama unik dari JSON crt.sh. Murni
// (tanpa I/O) supaya bisa di-fuzz. Nama difilter ke domain yang diminta
// (subdomain atau domain itu sendiri), lowercase, tanpa wildcard.
func parseCrtShResponse(body []byte, domain string) (names []string, wildcards, total int, err error) {
	var entries []crtShEntry
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, 0, 0, fmt.Errorf("JSON crt.sh tidak valid: %w", err)
	}
	seen := map[string]bool{}
	suffix := "." + domain
	for _, e := range entries {
		total++
		for _, raw := range strings.Split(e.NameValue, "\n") {
			raw = strings.TrimSpace(strings.ToLower(raw))
			if raw == "" {
				continue
			}
			if strings.HasPrefix(raw, "*.") {
				wildcards++
				continue
			}
			// Hanya nama di dalam domain yang diminta (defensif: crt.sh
			// kadang mengembalikan nama dari wildcard query lain).
			if raw != domain && !strings.HasSuffix(raw, suffix) {
				continue
			}
			if seen[raw] {
				continue
			}
			seen[raw] = true
			if len(names) < crtShNameCap {
				names = append(names, raw)
			}
		}
		if e.CommonName != "" {
			cn := strings.ToLower(strings.TrimSpace(e.CommonName))
			if strings.HasPrefix(cn, "*.") {
				wildcards++
			} else if (cn == domain || strings.HasSuffix(cn, suffix)) && !seen[cn] {
				seen[cn] = true
				if len(names) < crtShNameCap {
					names = append(names, cn)
				}
			}
		}
	}
	sort.Strings(names)
	return names, wildcards, total, nil
}

func writeCTArtifacts(workdir string, results []ctDomainResult) ([]registry.ArtifactRef, error) {
	sorted := make([]ctDomainResult, len(results))
	copy(sorted, results)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Domain < sorted[j].Domain })

	totalNames := 0
	var txt strings.Builder
	for _, res := range sorted {
		totalNames += len(res.Names)
		for _, n := range res.Names {
			fmt.Fprintf(&txt, "%s\n", n)
		}
	}
	txtPath := filepath.Join(workdir, "ct-subdomains.txt")
	if err := os.WriteFile(txtPath, []byte(txt.String()), 0o644); err != nil {
		return nil, err
	}
	jsonlPath := filepath.Join(workdir, "ct-subdomains.jsonl")
	if err := writeJSONL(jsonlPath, sorted); err != nil {
		return nil, err
	}
	infoTxt, _ := os.Stat(txtPath)
	infoJSON, _ := os.Stat(jsonlPath)
	return []registry.ArtifactRef{
		{Name: "ct-subdomains.txt", Kind: "text", Entries: int64(totalNames), SizeBytes: fileSize(infoTxt)},
		{Name: "ct-subdomains.jsonl", Kind: "jsonl", Entries: int64(len(sorted)), SizeBytes: fileSize(infoJSON)},
	}, nil
}
