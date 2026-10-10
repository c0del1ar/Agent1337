package tools

// cve_lookup — intel CVE dari tiga sumber publik: detail CIRCL CVE 5.x
// (judul + skor CVSS), skor probabilitas eksploitasi EPSS (FIRST.org),
// dan flag CISA KEV (known-exploited + ransomware). READ-ONLY + PASIF:
// query ke layanan pihak ketiga (cve.circl.lu, api.first.org, cisa.gov),
// TIDAK ada koneksi ke target. Input yang bukan ID CVE valid
// diklasifikasi offline dan tidak pernah dikirim.
//
// EPSS = probabilitas CVE dieksploitasi dalam 30 hari ke depan (0..1);
// KEV = katalog CISA untuk CVE yang terbukti dieksploitasi di lapangan.
// Ketiga sumber bisa gagal terpisah — degradasi dicatat di notes.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"agent1337/internal/registry"
)

// URL dasar ketiga sumber; test mengganti var ini.
var (
	cveLookupBase = "https://cve.circl.lu"
	cveEPSSBase   = "https://api.first.org"
	cveKEVURL     = "https://www.cisa.gov/sites/default/files/feeds/known_exploited_vulnerabilities.json"
)

const (
	cveLookupReadCap = 1 << 20 // per CVE (CIRCL)
	cveKEVReadCap    = 8 << 20 // katalog KEV ~1.7MB
	cveEPSSReadCap   = 2 << 20
)

// cveIDPattern: CVE-<tahun>-<nomor minimal 4 digit>, case-insensitive.
var cveIDPattern = regexp.MustCompile(`(?i)^CVE-\d{4}-\d{4,}$`)

// CVELookup mengembalikan definisi tool `cve_lookup`.
func CVELookup() *registry.Tool {
	return &registry.Tool{
		Name:        "cve_lookup",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1588.006",
		MitreName:   "Obtain Capabilities: Vulnerabilities",
		MaxTargets:  32,
		ChainStates: []string{"critical", "high", "medium", "low", "unknown"},
		Description: "Look up CVE IDs against three public sources: CIRCL CVE 5.x details (title, CVSS severity), FIRST EPSS exploit-probability score, and CISA KEV known-exploited + ransomware flags. Non-CVE inputs are classified offline and never sent. The queried CVE IDs are disclosed to cve.circl.lu, api.first.org and cisa.gov. Chainable from vuln_fingerprint via task:<task_id>; severity rows chain into exploit_intel via task:<task_id>.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "CVE IDs (e.g. CVE-2021-44228) to look up; may reference a previous task with task:<task_id>"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000), Min: i64(1000), Max: i64(30000),
				Description: "HTTP timeout per request in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(3), Min: i64(1), Max: i64(8),
				Description: "Parallel CIRCL lookups"},
		},
		Run: runCVELookup,
	}
}

type cveLookupResult struct {
	Target         string  `json:"target"`
	State          string  `json:"state"` // critical|high|medium|low|unknown|rejected|not_found|invalid|error
	Title          string  `json:"title,omitempty"`
	CVSS           float64 `json:"cvss,omitempty"`
	CVSSSeverity   string  `json:"cvss_severity,omitempty"`
	EPSS           float64 `json:"epss,omitempty"`
	EPSSPercentile float64 `json:"epss_percentile,omitempty"`
	EPSSDate       string  `json:"epss_date,omitempty"`
	KEV            bool    `json:"kev,omitempty"`
	KEVDateAdded   string  `json:"kev_date_added,omitempty"`
	Ransomware     string  `json:"ransomware,omitempty"` // Known|Unknown
	KEVVendor      string  `json:"kev_vendor,omitempty"`
	KEVProduct     string  `json:"kev_product,omitempty"`
	RejectedReason string  `json:"rejected_reason,omitempty"`
	Detail         string  `json:"detail,omitempty"`
	RateLimited    bool    `json:"rate_limited,omitempty"`
}

// circlCVEDoc subset skema CVE 5.x dari CIRCL. Metrics dibiarkan mentah:
// di JSON nyata field ini bisa array objek, string kosong, atau tidak ada.
type circlCVEDoc struct {
	CVEMetadata struct {
		State string `json:"state"`
		CVEID string `json:"cveId"`
	} `json:"cveMetadata"`
	Containers struct {
		CNA circlContainer   `json:"cna"`
		ADP []circlContainer `json:"adp"`
	} `json:"containers"`
}

type circlContainer struct {
	Title           string          `json:"title"`
	Descriptions    []circlText     `json:"descriptions"`
	Metrics         json.RawMessage `json:"metrics"`
	RejectedReasons []circlText     `json:"rejectedReasons"`
}

type circlText struct {
	Lang  string `json:"lang"`
	Value string `json:"value"`
}

type kevEntry struct {
	CVEID                      string `json:"cveID"`
	VendorProject              string `json:"vendorProject"`
	Product                    string `json:"product"`
	VulnerabilityName          string `json:"vulnerabilityName"`
	DateAdded                  string `json:"dateAdded"`
	KnownRansomwareCampaignUse string `json:"knownRansomwareCampaignUse"`
}

type kevCatalog struct {
	Vulnerabilities []kevEntry `json:"vulnerabilities"`
}

type epssEntry struct {
	CVE        string `json:"cve"`
	EPSS       string `json:"epss"`
	Percentile string `json:"percentile"`
	Date       string `json:"date"`
}

type epssResponse struct {
	Data []epssEntry `json:"data"`
}

func runCVELookup(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, _ := in.Params["targets"].([]string)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 10000)) * time.Millisecond
	concurrency := int(intParam(in.Params, "concurrency", 3))
	if concurrency < 1 {
		concurrency = 1
	}

	client := &http.Client{Timeout: timeout}

	total := int64(len(targets))
	ev.Progress(0, total)

	results := make([]cveLookupResult, len(targets))
	valid := make([]int, 0, len(targets))
	for i, raw := range targets {
		t := strings.TrimSpace(raw)
		if !cveIDPattern.MatchString(t) {
			results[i] = cveLookupResult{Target: t, State: "invalid",
				Detail: "bukan ID CVE valid (contoh: CVE-2021-44228)"}
			continue
		}
		results[i] = cveLookupResult{Target: strings.ToUpper(t)}
		valid = append(valid, i)
	}

	var notes []string
	// KEV sekali untuk semua CVE; gagal → degradasi + note.
	kevMap := map[string]kevEntry{}
	if len(valid) > 0 {
		if m, err := fetchKEV(ctx, client); err != nil {
			notes = append(notes, "KEV tidak tersedia: "+err.Error()+" — flag known-exploited tidak dicek")
		} else {
			kevMap = m
		}
	}
	// EPSS satu panggilan batch untuk semua CVE; gagal → degradasi + note.
	epssMap := map[string]epssEntry{}
	if len(valid) > 0 {
		cves := make([]string, 0, len(valid))
		for _, i := range valid {
			cves = append(cves, results[i].Target)
		}
		if m, err := fetchEPSS(ctx, client, cves); err != nil {
			notes = append(notes, "EPSS tidak tersedia: "+err.Error()+" — skor eksploitasi tidak dicek")
		} else {
			epssMap = m
		}
	}

	done := atomic.Int64{}
	done.Store(int64(len(targets) - len(valid)))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(concurrency)
	for _, i := range valid {
		i := i
		g.Go(func() error {
			if err := gctx.Err(); err != nil {
				return nil
			}
			results[i] = queryCVE(gctx, client, results[i].Target, kevMap, epssMap)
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
		if res.KEV {
			counts["kev"]++
		}
		if res.Ransomware == "Known" {
			counts["ransomware"]++
		}
		if res.RateLimited {
			counts["rate_limited"]++
		}
		ev.Row(registry.Row{Target: res.Target, State: res.State, Detail: sanitizeDetail(res.Detail), Extra: marshalAny(res)})
	}

	for _, c := range []struct {
		key string
		n   int64
	}{
		{"cves", int64(len(targets))},
		{"critical", counts["critical"]},
		{"high", counts["high"]},
		{"medium", counts["medium"]},
		{"low", counts["low"]},
		{"unknown", counts["unknown"]},
		{"rejected", counts["rejected"]},
		{"not_found", counts["not_found"]},
		{"invalid", counts["invalid"]},
		{"kev", counts["kev"]},
		{"ransomware", counts["ransomware"]},
		{"errors", counts["error"]},
		{"rate_limited", counts["rate_limited"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writeCVELookupArtifact(in.Workdir, results); err != nil {
		ev.Log("error", "failed writing artifact: "+err.Error())
		return registry.Output{}, err
	}

	samples := make([]string, 0, 20)
	for _, res := range results {
		if len(samples) >= 20 {
			break
		}
		s := res.Target + " " + res.State
		if res.Detail != "" {
			s += ": " + truncateFor(res.Detail, 100)
		}
		samples = append(samples, s)
	}

	notes = append(notes,
		"read-only + pasif: query ke CIRCL/EPSS/CISA — ID CVE yang dicek terlihat oleh layanan-layanan itu (input bukan-CVE tidak pernah dikirim)",
		"EPSS = probabilitas eksploitasi 30 hari ke depan (bukan bukti eksploitasi); KEV = katalog CISA untuk CVE yang terbukti dieksploitasi di lapangan",
		"severity dari CVSS base score CIRCL; 'unknown' berarti detail ada tapi skor tidak tersedia",
	)
	ev.Log("info", fmt.Sprintf("cve_lookup finished: %d critical, %d high, %d kev, %d errors",
		counts["critical"], counts["high"], counts["kev"], counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "cve_lookup",
			Counters: map[string]int64{
				"cves": int64(len(targets)), "critical": counts["critical"],
				"high": counts["high"], "medium": counts["medium"], "low": counts["low"],
				"unknown": counts["unknown"], "rejected": counts["rejected"],
				"not_found": counts["not_found"], "invalid": counts["invalid"],
				"kev": counts["kev"], "ransomware": counts["ransomware"],
				"errors": counts["error"], "rate_limited": counts["rate_limited"],
			},
			Samples: samples,
			Notes:   notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "cve_lookup.json", Kind: "json"}},
	}, nil
}

// queryCVE memproses satu CVE: EPSS + KEV dari peta yang sudah diambil,
// detail CIRCL per CVE.
func queryCVE(ctx context.Context, client *http.Client, cve string, kev map[string]kevEntry, epss map[string]epssEntry) cveLookupResult {
	res := cveLookupResult{Target: cve}

	if e, ok := epss[cve]; ok {
		res.EPSS, _ = strconv.ParseFloat(e.EPSS, 64)
		res.EPSSPercentile, _ = strconv.ParseFloat(e.Percentile, 64)
		res.EPSSDate = e.Date
	}
	if k, ok := kev[cve]; ok {
		res.KEV = true
		res.KEVDateAdded = k.DateAdded
		res.Ransomware = k.KnownRansomwareCampaignUse
		res.KEVVendor = k.VendorProject
		res.KEVProduct = k.Product
	}

	endpoint := cveLookupBase + "/api/cve/" + cve
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		res.State = "error"
		res.Detail = "request: " + err.Error()
		return res
	}
	req.Header.Set("User-Agent", "Agent1337-cve_lookup/1.0")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		res.State = "error"
		res.Detail = "http: " + err.Error()
		return res
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, cveLookupReadCap))
	if err != nil {
		res.State = "error"
		res.Detail = "baca respons: " + err.Error()
		return res
	}

	var doc circlCVEDoc
	docOK := false
	switch resp.StatusCode {
	case http.StatusOK:
		if err := json.Unmarshal(body, &doc); err != nil {
			res.State = "error"
			res.Detail = "respons bukan JSON valid: " + err.Error()
			return res
		}
		docOK = true
	case http.StatusNotFound:
		// CIRCL memakai 200 + {} untuk CVE tak dikenal; 404 diperlakukan sama.
	case http.StatusTooManyRequests:
		res.State = "error"
		res.RateLimited = true
		res.Detail = "rate limited oleh CIRCL (HTTP 429) — coba lagi nanti"
		return res
	default:
		res.State = "error"
		res.Detail = fmt.Sprintf("HTTP %d dari CIRCL", resp.StatusCode)
		return res
	}

	empty := !docOK || (doc.CVEMetadata.State == "" && doc.Containers.CNA.Title == "" && len(doc.Containers.ADP) == 0)
	if empty {
		if res.KEV || res.EPSS > 0 {
			res.State = "unknown"
			res.Detail = cveDetailCompose(res, "", 0)
			if res.Detail == "" {
				res.Detail = "tidak ada detail CIRCL; data dari EPSS/KEV saja"
			}
			return res
		}
		res.State = "not_found"
		res.Detail = "tidak ditemukan di CIRCL/EPSS/KEV"
		return res
	}

	if strings.EqualFold(doc.CVEMetadata.State, "REJECTED") {
		res.State = "rejected"
		reason := ""
		if len(doc.Containers.CNA.RejectedReasons) > 0 {
			reason = truncateFor(doc.Containers.CNA.RejectedReasons[0].Value, 140)
		}
		if reason == "" {
			reason = "ditolak tanpa alasan tercatat"
		}
		res.RejectedReason = reason
		res.Detail = "CVE ditolak: " + reason
		return res
	}

	title := cveTitle(doc)
	sev, score := cveSeverity(doc)
	res.Title = title
	res.CVSS = score
	res.CVSSSeverity = sev
	if sev == "" {
		res.State = "unknown"
	} else {
		res.State = sev
	}
	res.Detail = cveDetailCompose(res, title, score)
	return res
}

// cveTitle memilih judul: cna.title, lalu adp[].title, lalu deskripsi
// pertama. Murni.
func cveTitle(doc circlCVEDoc) string {
	if t := strings.TrimSpace(doc.Containers.CNA.Title); t != "" {
		return truncateFor(t, 160)
	}
	for _, a := range doc.Containers.ADP {
		if t := strings.TrimSpace(a.Title); t != "" {
			return truncateFor(t, 160)
		}
	}
	if len(doc.Containers.CNA.Descriptions) > 0 {
		return truncateFor(strings.TrimSpace(doc.Containers.CNA.Descriptions[0].Value), 160)
	}
	return ""
}

// cveSeverity menentukan severity + skor: skor CVSS numerik dari cna
// ATAU adp mana pun (ambil tertinggi — CIRCL menaruh CVSS di adp[1]
// untuk banyak CVE), fallback ke rating teks. Murni.
func cveSeverity(doc circlCVEDoc) (string, float64) {
	containers := append([]circlContainer{doc.Containers.CNA}, doc.Containers.ADP...)
	bestSev := ""
	bestScore := 0.0
	for _, c := range containers {
		if sev, score := cveCVSSScore(c.Metrics); sev != "" && score > bestScore {
			bestSev, bestScore = sev, score
		}
	}
	if bestSev != "" {
		return bestSev, bestScore
	}
	for _, c := range containers {
		if sev := cveTextSeverity(c.Metrics); sev != "" {
			return sev, 0
		}
	}
	return "", 0
}

// cveCVSSScore mengekstrak skor CVSS numerik dari array metrics CVE 5.x
// (cvssV4_0/v3_1/v3_0/v2_0). Murni supaya bisa di-fuzz.
func cveCVSSScore(raw json.RawMessage) (string, float64) {
	if len(raw) == 0 {
		return "", 0
	}
	var metrics []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &metrics); err != nil {
		return "", 0
	}
	for _, m := range metrics {
		for _, key := range []string{"cvssV4_0", "cvssV3_1", "cvssV3_0", "cvssV2_0"} {
			v, ok := m[key]
			if !ok {
				continue
			}
			var cvss struct {
				BaseScore    float64 `json:"baseScore"`
				BaseSeverity string  `json:"baseSeverity"`
			}
			if err := json.Unmarshal(v, &cvss); err != nil {
				continue
			}
			if cvss.BaseScore <= 0 {
				continue
			}
			// CVSS secara definisi 0.0–10.0; data upstream rusak di luar
			// rentang itu tidak boleh lolos ke output.
			if cvss.BaseScore > 10 {
				cvss.BaseScore = 10
			}
			if s := normalizeSeverity(cvss.BaseSeverity); s != "" {
				return s, cvss.BaseScore
			}
			return severityFromScore(cvss.BaseScore), cvss.BaseScore
		}
	}
	return "", 0
}

// cveTextSeverity mengekstrak rating severity teks dari metrik "other"
// (mis. Red Hat severity rating / CISA). Murni.
func cveTextSeverity(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var metrics []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &metrics); err != nil {
		return ""
	}
	for _, m := range metrics {
		v, ok := m["other"]
		if !ok {
			continue
		}
		var other struct {
			Content json.RawMessage `json:"content"`
		}
		if json.Unmarshal(v, &other) != nil || len(other.Content) == 0 {
			continue
		}
		var c1 struct {
			Other string `json:"other"`
		}
		if json.Unmarshal(other.Content, &c1) == nil {
			if s := normalizeSeverity(c1.Other); s != "" {
				return s
			}
		}
		var c2 struct {
			Value string `json:"value"`
		}
		if json.Unmarshal(other.Content, &c2) == nil {
			if s := normalizeSeverity(c2.Value); s != "" {
				return s
			}
		}
	}
	return ""
}

// normalizeSeverity memetakan label severity bebas ke 4 tingkat tetap.
// Murni.
func normalizeSeverity(s string) string {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "CRITICAL":
		return "critical"
	case "HIGH":
		return "high"
	case "MEDIUM", "MODERATE":
		return "medium"
	case "LOW":
		return "low"
	}
	return ""
}

// severityFromScore memetakan CVSS base score ke tingkat. Murni.
func severityFromScore(score float64) string {
	switch {
	case score >= 9:
		return "critical"
	case score >= 7:
		return "high"
	case score >= 4:
		return "medium"
	case score > 0:
		return "low"
	}
	return ""
}

// cveDetailCompose merangkai detail baris: judul — CVSS — EPSS — KEV —
// vendor produk. Murni.
func cveDetailCompose(res cveLookupResult, title string, score float64) string {
	var parts []string
	if title != "" {
		parts = append(parts, title)
	}
	if score > 0 {
		parts = append(parts, fmt.Sprintf("CVSS %.1f", score))
	}
	if res.EPSS > 0 {
		parts = append(parts, fmt.Sprintf("EPSS %.3f (p%d)", res.EPSS, int(res.EPSSPercentile*100+0.5)))
	}
	if res.KEV {
		s := "KEV: known-exploited"
		if res.Ransomware == "Known" {
			s += " (ransomware: Known)"
		}
		parts = append(parts, s)
	}
	if res.KEV && res.KEVVendor != "" {
		parts = append(parts, res.KEVVendor+" "+res.KEVProduct)
	}
	return strings.Join(parts, " — ")
}

// fetchKEV mengunduh katalog KEV sekali; dipakai untuk semua CVE.
func fetchKEV(ctx context.Context, client *http.Client) (map[string]kevEntry, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cveKEVURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Agent1337-cve_lookup/1.0")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, cveKEVReadCap))
	if err != nil {
		return nil, err
	}
	var cat kevCatalog
	if err := json.Unmarshal(body, &cat); err != nil {
		return nil, err
	}
	m := make(map[string]kevEntry, len(cat.Vulnerabilities))
	for _, v := range cat.Vulnerabilities {
		m[v.CVEID] = v
	}
	return m, nil
}

// fetchEPSS satu panggilan batch untuk semua CVE.
func fetchEPSS(ctx context.Context, client *http.Client, cves []string) (map[string]epssEntry, error) {
	endpoint := cveEPSSBase + "/data/v1/epss?cve=" + strings.Join(cves, ",")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Agent1337-cve_lookup/1.0")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, cveEPSSReadCap))
	if err != nil {
		return nil, err
	}
	var out epssResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	m := make(map[string]epssEntry, len(out.Data))
	for _, e := range out.Data {
		m[e.CVE] = e
	}
	return m, nil
}

func writeCVELookupArtifact(workdir string, results []cveLookupResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/cve_lookup.json", append(b, '\n'), 0o644)
}
