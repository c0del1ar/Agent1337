package tools

// js_analyze — ekstraksi endpoint, host internal, referensi sourcemap,
// dan secret dari JavaScript (issue #26). Analisis statis murni: JS
// TIDAK PERNAH dieksekusi atau di-render (itu tugas web_crawl).
//
// Sumber: URL (SATU GET per URL, cap 5 MB) atau file lampiran user.
// Deteksi secret MEMAKAI ULANG korpus credential_exposed — tidak ada
// korpus secret baru yang harus dirawat; nilai disamarkan secara
// default (semantik redact credential_exposed).
//
// Korpus regex endpoint tetap: path api-ish dan path multi-segmen
// dalam string literal, plus host absolut. Aset statis jelas
// (.css/.png/...) dibuang. Baris hasil: state endpoint|host|
// sourcemap|secret — endpoint chainable ke web_vuln_probe.

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"agent1337/internal/registry"
)

const (
	jsAnalyzeMaxBytes = 5 << 20
	jsAnalyzeMaxRows  = 200
)

// jsSourceMapRe referensi sourcemap di komentar tail (toleran spasi
// antara // dan #/@ — keduanya dijumpai di dunia nyata).
var jsSourceMapRe = regexp.MustCompile(`//\s*[#@]\s*sourceMappingURL=([^\s'"]+)`)

// jsAPIPathRe path api-ish dalam string literal.
var jsAPIPathRe = regexp.MustCompile("['\"`](/(?:api|apis|v[0-9]+|v[0-9]+(?:.[0-9]+)?|rest|graphql|gql|rpc|auth|oauth|user|users|admin|account|internal|private|public|debug|_next/data)[A-Za-z0-9_~./%{}:-]*)['\"`]")

// jsPathRe path multi-segmen umum (≥2 segmen path) dalam string literal.
var jsPathRe = regexp.MustCompile("['\"`](/[A-Za-z0-9_~.-]+(?:/[A-Za-z0-9_~.$-]+){1,6})['\"`]")

// jsURLRe URL absolut → host.
var jsURLRe = regexp.MustCompile(`https?://([A-Za-z0-9.-]+)`)

// jsStaticExt ekstensi aset statis yang bukan endpoint API.
var jsStaticExt = map[string]bool{
	".css": true, ".js": true, ".mjs": true, ".png": true, ".jpg": true,
	".jpeg": true, ".gif": true, ".svg": true, ".webp": true, ".ico": true,
	".woff": true, ".woff2": true, ".ttf": true, ".eot": true, ".map": true,
	".mp4": true, ".webm": true, ".txt": true,
}

// JSAnalyze mengembalikan definisi tool `js_analyze`.
func JSAnalyze() *registry.Tool {
	return &registry.Tool{
		Name:        "js_analyze",
		Version:     "1.0.0",
		Category:    "web",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1592",
		MitreName:   "Gather Victim Host Information",
		ChainStates: []string{"endpoint"},
		Description: "Static analysis of JavaScript: extract API endpoints/routes and internal hostnames (fixed regex corpus), sourcemap references, and exposed secrets — reusing the credential_exposed provider corpus (70+ formats), masked by default. " +
			"Source is one or more URLs (exactly ONE GET each, 5 MB cap) and/or a user-attached file. The JS is never executed or rendered. Endpoint rows chain into web_vuln_probe; secrets/sourcemaps feed finding_create.",
		Params: []registry.Param{
			{Name: "urls", Type: registry.ParamURL,
				Description: "JS bundle URLs (http(s)://…), comma/newline separated"},
			{Name: "file", Type: registry.ParamFile,
				Description: "Attached JS file (filename or att:<id>)"},
			{Name: "redact", Type: registry.ParamBool, Default: true,
				Description: "Mask secret values in output (default true)"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(8000), Min: i64(500), Max: i64(30000),
				Description: "Per-request timeout in milliseconds (URL mode)"},
		},
		Run: runJSAnalyze,
	}
}

// jsRow satu baris hasil.
type jsRow struct {
	Kind     string `json:"kind"`
	Value    string `json:"value"`
	Severity string `json:"severity,omitempty"`
	Source   string `json:"source"`
}

func runJSAnalyze(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	redact := true
	if b, ok := in.Params["redact"].(bool); ok {
		redact = b
	}
	timeoutMs := int(intParam(in.Params, "timeout_ms", 8000))
	if timeoutMs < 500 {
		timeoutMs = 500
	}
	if timeoutMs > 30000 {
		timeoutMs = 30000
	}

	type source struct{ name, text string }
	var sources []source

	if raw := strings.TrimSpace(strParam(in.Params, "file", "")); raw != "" {
		data, err := os.ReadFile(raw) // path absolut hasil resolve gateway
		if err != nil {
			return registry.Output{}, fmt.Errorf("js_analyze: baca file: %w", err)
		}
		if len(data) > jsAnalyzeMaxBytes {
			data = data[:jsAnalyzeMaxBytes]
		}
		sources = append(sources, source{name: filepathBaseOf(raw), text: string(data)})
	}
	urls, err := urlParams(in.Params, "urls")
	if err != nil {
		return registry.Output{}, err
	}
	if len(urls) > 0 {
		client := &http.Client{
			Timeout: time.Duration(timeoutMs) * time.Millisecond,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
		for _, u := range urls {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
			if err != nil {
				return registry.Output{}, err
			}
			resp, err := client.Do(req) // SATU GET per URL — tidak ada crawling
			if err != nil {
				ev.Row(registry.Row{Target: u, State: "error", Detail: sanitizeDetail(err.Error())})
				continue
			}
			body, _ := io.ReadAll(io.LimitReader(resp.Body, jsAnalyzeMaxBytes))
			resp.Body.Close()
			sources = append(sources, source{name: u, text: string(body)})
			ev.Log("info", fmt.Sprintf("js_analyze: %s → %d bytes", u, len(body)))
		}
	}
	if len(sources) == 0 {
		return registry.Output{}, fmt.Errorf("js_analyze: berikan urls atau file")
	}

	rowsByKind := map[string]int{"endpoint": 0, "host": 0, "sourcemap": 0, "secret": 0}
	counters := map[string]int64{"sources": int64(len(sources))}
	var samples []string

	emit := func(kind, value, severity, origin string) {
		if counters["rows"] >= jsAnalyzeMaxRows {
			counters["truncated"] = 1
			return
		}
		counters["rows"]++
		rowsByKind[kind]++
		counters[kind]++
		detail := fmt.Sprintf("%s: %s", kind, value)
		ev.Row(registry.Row{
			Target: origin, State: kind, Detail: sanitizeDetail(detail),
			Extra: marshalAny(jsRow{Kind: kind, Value: value, Severity: severity, Source: origin}),
		})
		if len(samples) < 8 {
			samples = append(samples, fmt.Sprintf("%s %s (%s)", kind, value, origin))
		}
	}

	for _, src := range sources {
		jsAnalyzeText(src.text, src.name, redact, emit)
	}

	// Ringkas asal untuk baris (target chainable = endpoint sebagai URL
	// utuh bila origin URL, atau nama file untuk mode file).
	ev.Counter("sources", counters["sources"])
	for k, v := range rowsByKind {
		if v > 0 {
			ev.Counter(k, int64(v))
		}
	}
	if counters["truncated"] == 1 {
		ev.Counter("truncated", 1)
	}
	if len(samples) == 0 {
		samples = append(samples, "tidak ada endpoint/host/sourcemap/secret yang diekstrak")
	}
	return registry.Output{Summary: registry.SummarySpec{
		Tool: "js_analyze", Status: "ok",
		Counters: counters, Samples: samples,
		Notes: []string{"analisis statis — JS tidak dieksekusi; secret memakai korpus credential_exposed dan disamarkan default; verifikasi eksploitasi tetap lewat tool ber-gate"},
	}}, nil
}

// jsAnalyzeText menganalisis satu teks JS. emit dipanggil per temuan.
func jsAnalyzeText(text, origin string, redact bool, emit func(kind, value, severity, origin string)) {
	seen := map[string]bool{}
	addPath := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || len(p) < 4 || seen["e:"+p] {
			return
		}
		if i := strings.LastIndexByte(p, '.'); i >= 0 {
			if jsStaticExt[strings.ToLower(p[i:])] {
				return
			}
		}
		seen["e:"+p] = true
		emit("endpoint", p, "", origin)
	}
	for _, m := range jsAPIPathRe.FindAllStringSubmatch(text, -1) {
		addPath(m[1])
	}
	for _, m := range jsPathRe.FindAllStringSubmatch(text, -1) {
		addPath(m[1])
	}

	for _, m := range jsURLRe.FindAllStringSubmatch(text, -1) {
		h := strings.ToLower(m[1])
		if h == "" || seen["h:"+h] {
			continue
		}
		seen["h:"+h] = true
		emit("host", h, "", origin)
	}

	for _, m := range jsSourceMapRe.FindAllStringSubmatch(text, -1) {
		v := m[1]
		if seen["s:"+v] {
			continue
		}
		seen["s:"+v] = true
		emit("sourcemap", v, "low", origin)
	}

	for _, f := range credScanText(origin, "js", []byte(text)) {
		val := f.Masked
		if val == "" {
			val = f.Secret
		}
		if redact {
			val = credMaskSecret(f.Secret)
		}
		if seen["c:"+f.Rule+f.Fingerprint] {
			continue
		}
		seen["c:"+f.Rule+f.Fingerprint] = true
		emit("secret", fmt.Sprintf("%s %s (%s/%s)", f.Provider, val, f.Rule, f.Severity), f.Severity, origin)
	}
}

func filepathBaseOf(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}
