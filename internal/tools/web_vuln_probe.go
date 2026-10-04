package tools

// web_vuln_probe — pemeriksaan kerentanan web berbasis SIGNATURE statis
// (M-C, PLAN/10 §2.2: T1190). DETECTION, BUKAN EKSPLOITASI.
//
// Aturan main (§0 + O-2):
//   - RiskLevel=high di manifest → wajib persetujuan user via gate M-A.
//   - Semua probe pakai CANARY pasif, tidak ada payload eksploitasi nyata
//     (tidak ada shell, tidak ada exfiltration, tidak ada brute force).
//   - Cap request keras PER TARGET — bukan alat spam.
//   - Hanya terhadap target yang user-defined (targeting itu milik user).

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"agent1337/internal/registry"
)

// Batas runtime web_vuln_probe — keras, bukan saran.
const (
	webVulnMaxTargets = 32
	// webVulnMaxReqPerTarget = biaya SATU pass penuh kelima check atas satu
	// target: sqli 1 + xss 1 + header 1 + lfi len(lfiPayloads) +
	// redirect len(redirectParams) = 13. Cap ini membatasi TRAFIK (anti-spam),
	// bukan memotong check: kalau cap < kebutuhan, check berurutan akhir bisa
	// tidak jalan sama sekali. 32 target x 13 = 416 request, tetap bounded.
	webVulnMaxReqPerTarget = 13
	webVulnTimeout         = 8 * time.Second
	webVulnMaxBody         = 512 * 1024
)

// sqlErrorSignatures: pesan error DB yang bocor di response body.
var sqlErrorSignatures = []string{
	"you have an error in your sql syntax", // MySQL
	"warning: mysql",                       // MySQL
	"unclosed quotation mark",              // MSSQL
	"unterminated quoted string",           // PostgreSQL
	"sql syntax error",                     // generic
	"ora-00933", "ora-01756",               // Oracle
	"pg_query", "sqlite_master", // PostgreSQL/SQLite
}

// lfiSignatures: konten /etc/passwd yang bocor.
var lfiSignatures = []string{
	"root:x:0:0:", "root:*:0:0:", "bin:x:1:1:", "/bin/bash", "/bin/sh",
}

var redirectParams = []string{"next", "redirect", "url", "return", "returnurl", "goto", "dest", "destination"}

// lfiPayloads: traversal pasif pada nilai param.
var lfiPayloads = []string{
	"../../../../etc/passwd",
	"....//....//....//etc/passwd",
}

// webVulnCheckOrder urutan EKSEKUSI check — slice tetap, bukan iterasi map.
// Go mengacak urutan iterasi map. Sebelumnya `for name := range enabled`
// membuat check mana yang kebagian sisa cap berubah SETIAP RUN, jadi hasil
// scan tidak deterministik: kandidat sqli kadang muncul, kadang hilang pada
// scan yang persis sama. Check 1-request didahulukan; check multi-probe
// (redirect, lfi) paling akhir.
var webVulnCheckOrder = []string{"sqli", "xss", "header", "lfi", "redirect"}

// WebVulnProbe membuat tool `web_vuln_probe`.
func WebVulnProbe() *registry.Tool {
	return &registry.Tool{
		Name:     "web_vuln_probe",
		Version:  "1.0.0",
		Category: "web",
		Kind:     registry.KindScanner,
		// O-2: tool ini HIGH RISK di manifest — gateway M-A memarkirnya
		// sebagai pending_confirmation sampai user menyetujui. Model tidak
		// bisa mem-bypass: verdict dibangun gateway dari manifest.
		RiskLevel:   registry.RiskHigh,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1190",
		ChainStates: []string{"candidate*"},
		MitreName:   "Exploit Public-Facing Application",
		Description: "Signature-based vulnerability DETECTION on user-defined web targets: SQL error echo, reflected XSS canary, open redirect behavior, header injection, LFI path probes. Canary-based detection, never exploitation; hard request caps per target. Requires user approval.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamURL, Required: true,
				Description: "Target URL(s), http(s)://host/path (user-defined targets only)"},
			{Name: "checks", Type: registry.ParamString, Default: "",
				Description: "Comma-separated subset: sqli,xss,redirect,header,lfi. Default: all five"},
		},
		Run: runWebVulnProbe,
	}
}

// targetsParam membaca param targets: []string dari gateway, ATAU string
// comma-separated dari pemanggilan langsung (dev/test).
func targetsParam(params map[string]any) []string {
	switch v := params["targets"].(type) {
	case []string:
		return v
	case string:
		var out []string
		for _, part := range strings.Split(v, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				out = append(out, part)
			}
		}
		return out
	}
	return nil
}

type webVulnFinding struct {
	Check    string `json:"check"`
	URL      string `json:"url"`
	Evidence string `json:"evidence,omitempty"`
}

// vulnChecker satu jenis check: return findings + berapa request dipakai.
type vulnChecker func(ctx context.Context, c *vulnClient, target string, used *int) []webVulnFinding

func runWebVulnProbe(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	urls := targetsParam(in.Params)
	if len(urls) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	if len(urls) > webVulnMaxTargets {
		urls = urls[:webVulnMaxTargets]
		ev.Log("warn", fmt.Sprintf("targets dipotong pada %d", webVulnMaxTargets))
	}
	enabled := map[string]vulnChecker{
		"sqli":     checkSQLError,
		"xss":      checkReflection,
		"redirect": checkOpenRedirect,
		"header":   checkHeaderInjection,
		"lfi":      checkLFI,
	}
	want := map[string]bool{}
	if raw := strings.TrimSpace(strParam(in.Params, "checks", "")); raw != "" {
		for _, c := range strings.Split(raw, ",") {
			name := strings.TrimSpace(strings.ToLower(c))
			if _, ok := enabled[name]; ok {
				want[name] = true
			} else if name != "" {
				return registry.Output{}, fmt.Errorf("check %q tidak dikenal (sqli,xss,redirect,header,lfi)", name)
			}
		}
	}
	if len(want) == 0 {
		for name := range enabled {
			want[name] = true
		}
	}

	// Canary acak per-run: kalau muncul di response, refleksi nyata —
	// bukan cache / kebetulan konten.
	canaryRaw := make([]byte, 6)
	_, _ = rand.Read(canaryRaw)
	canary := "zz" + hex.EncodeToString(canaryRaw) + "zz"

	client := &vulnClient{
		h: &http.Client{
			Timeout: webVulnTimeout,
			// Redirect TIDAK diikuti: untuk open redirect, header Location
			// respons pertamalah yang diperiksa.
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		canary: canary,
	}

	var findings []webVulnFinding
	for i, target := range urls {
		if err := ctx.Err(); err != nil {
			return registry.Output{}, fmt.Errorf("dibatalkan")
		}
		ev.Progress(int64(i), int64(len(urls)))
		used := 0
		for _, name := range webVulnCheckOrder {
			if !want[name] || used >= webVulnMaxReqPerTarget {
				continue
			}
			fs := enabled[name](ctx, client, target, &used)
			findings = append(findings, fs...)
		}
	}

	perCheck := map[string]int64{}
	for _, f := range findings {
		perCheck[f.Check]++
		ev.Row(registry.Row{Target: f.URL, State: "candidate_" + f.Check, Detail: f.Evidence})
	}
	ev.Progress(1, 1)

	notes := []string{
		"DETECTION bukan eksploitasi: canary pasif + error signature; tidak ada payload destruktif",
		fmt.Sprintf("cap keras %d request/target, %d target", webVulnMaxReqPerTarget, webVulnMaxTargets),
		"kandidat butuh verifikasi manual — refleksi canary bukan konfirmasi XSS, error SQL bukan konfirmasi injeksi",
	}
	if len(findings) == 0 {
		notes = append(notes, "tidak ada kandidat terdeteksi")
	}
	samples := make([]string, 0, len(findings))
	for _, f := range findings {
		samples = append(samples, fmt.Sprintf("%s @ %s", f.Check, f.URL))
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "web_vuln_probe", Status: "ok",
			Counters: map[string]int64{
				"candidates_total": int64(len(findings)),
				"candidates_sqli":  perCheck["sqli"], "candidates_xss": perCheck["xss"],
				"candidates_redirect": perCheck["redirect"], "candidates_header": perCheck["header"],
				"candidates_lfi": perCheck["lfi"],
			},
			Samples: samples,
			Notes:   notes,
		},
		Artifacts: []registry.ArtifactRef{}, // temuan = rows + report; tidak ada file
	}, nil
}

// vulnClient HTTP client + canary per-run.
type vulnClient struct {
	h      *http.Client
	canary string
}

// get GET satu URL; return status, header, body (capped).
func (c *vulnClient) get(ctx context.Context, rawurl string) (int, http.Header, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawurl, nil)
	if err != nil {
		return 0, nil, "", err
	}
	req.Header.Set("User-Agent", "Agent1337-vulnprobe/1.0")
	resp, err := c.h.Do(req)
	if err != nil {
		return 0, nil, "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, webVulnMaxBody))
	return resp.StatusCode, resp.Header, string(body), nil
}

// firstQueryParam: param pertama dari query string URL.
func firstQueryParam(rawurl string) string {
	u, err := url.Parse(rawurl)
	if err != nil {
		return ""
	}
	for k := range u.Query() {
		return k
	}
	return ""
}

// injectParam mengganti/menambah nilai param dengan payload.
func injectParam(rawurl, param, value string) string {
	u, err := url.Parse(rawurl)
	if err != nil {
		return rawurl
	}
	q := u.Query()
	q.Set(param, value)
	u.RawQuery = q.Encode()
	return u.String()
}

// checkSQLError: tanda kutip tunggal → bila error SQL bocor di body,
// input masuk ke query tanpa sanitasi. Pasif: hanya memicu pesan error.
func checkSQLError(ctx context.Context, c *vulnClient, target string, used *int) []webVulnFinding {
	param := firstQueryParam(target)
	if param == "" {
		return nil
	}
	*used++
	payloadURL := injectParam(target, param, "'"+c.canary)
	_, _, body, err := c.get(ctx, payloadURL)
	if err != nil {
		return nil
	}
	low := strings.ToLower(body)
	for _, sig := range sqlErrorSignatures {
		if strings.Contains(low, sig) {
			return []webVulnFinding{{Check: "sqli", URL: payloadURL,
				Evidence: "SQL error signature \"" + sig + "\" muncul setelah tanda kutip — input masuk ke query tanpa sanitasi (KANDIDAT)"}}
		}
	}
	return nil
}

// checkReflection: HTML canary ter-refleksi MENTAH (tidak di-escape).
func checkReflection(ctx context.Context, c *vulnClient, target string, used *int) []webVulnFinding {
	param := firstQueryParam(target)
	if param == "" {
		param = "q"
	}
	*used++
	payloadURL := injectParam(target, param, "<b>"+c.canary+"</b>")
	_, _, body, err := c.get(ctx, payloadURL)
	if err != nil {
		return nil
	}
	if strings.Contains(body, "<b>"+c.canary+"</b>") {
		return []webVulnFinding{{Check: "xss", URL: payloadURL,
			Evidence: "HTML canary ter-refleksi tanpa escaping — cek konteks & CSP manual (KANDIDAT)"}}
	}
	return nil
}

// checkOpenRedirect: param redirect umum → bila server 30x ke domain
// canary eksternal, param itu mengendalikan redirect.
func checkOpenRedirect(ctx context.Context, c *vulnClient, target string, used *int) []webVulnFinding {
	evil := "https://" + c.canary + ".example.invalid/"
	for _, p := range redirectParams {
		if *used >= webVulnMaxReqPerTarget {
			return nil
		}
		payloadURL := injectParam(target, p, evil)
		*used++
		status, header, _, err := c.get(ctx, payloadURL)
		if err != nil {
			return nil
		}
		loc := header.Get("Location")
		if status >= 301 && status <= 308 && strings.Contains(loc, c.canary) {
			return []webVulnFinding{{Check: "redirect", URL: payloadURL,
				Evidence: "server me-redirect ke domain eksternal dari param '" + p + "' (KANDIDAT open redirect)"}}
		}
	}
	return nil
}

// checkHeaderInjection: CRLF di nilai param; bila header canary muncul di
// response, server meneruskan input ke header.
func checkHeaderInjection(ctx context.Context, c *vulnClient, target string, used *int) []webVulnFinding {
	param := firstQueryParam(target)
	if param == "" {
		return nil
	}
	*used++
	payloadURL := injectParam(target, param, c.canary+"\r\nX-Agent1337-Injected: 1")
	_, header, _, err := c.get(ctx, payloadURL)
	if err != nil {
		return nil
	}
	if header.Get("X-Agent1337-Injected") == "1" {
		return []webVulnFinding{{Check: "header", URL: payloadURL,
			Evidence: "header canary muncul di response — CRLF injection di param '" + param + "' (KANDIDAT)"}}
	}
	return nil
}

// checkLFI: path traversal pasif pada param; bila /etc/passwd terbaca,
// param masuk ke file access.
func checkLFI(ctx context.Context, c *vulnClient, target string, used *int) []webVulnFinding {
	param := firstQueryParam(target)
	if param == "" {
		return nil
	}
	for _, payload := range lfiPayloads {
		if *used >= webVulnMaxReqPerTarget {
			return nil
		}
		*used++
		payloadURL := injectParam(target, param, payload)
		_, _, body, err := c.get(ctx, payloadURL)
		if err != nil {
			return nil
		}
		for _, sig := range lfiSignatures {
			if strings.Contains(body, sig) {
				return []webVulnFinding{{Check: "lfi", URL: payloadURL,
					Evidence: "/etc/passwd content terbaca lewat param '" + param + "' (KANDIDAT LFI)"}}
			}
		}
	}
	return nil
}
