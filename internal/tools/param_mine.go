package tools

// param_mine — penemuan parameter tersembunyi ala Arjun dengan korpus
// nama TETAP (issue #25). Model memilih endpoint; nama parameter,
// nilai canary, dan struktur batch tidak pernah dari model.
//
// Strategi (batch → bisect → verifikasi):
//   - Dua request baseline per transport. Kalau keduanya berbeda,
//     endpoint tidak stabil (CSRF token/timestamp) → sinyal
//     status/panjang dimatikan, hanya refleksi canary yang dipakai.
//   - Batch 25 param per request (semua bernilai canary tetap). Respons
//     identik baseline → 25 param dibuang SEKALIGUS.
//   - Batch yang berbeda di-bisect rekursif sampai param tunggal.
//   - Param tunggal diverifikasi ULANG sendirian: harus berbeda dari
//     baseline lagi (stabil) sebelum jadi kandidat.
//
// Transport: query (GET), form (POST application/x-www-form-urlencoded),
// json (POST application/json, flat object). Cap keras max_requests
// (default 300, maks 600) + response ≤1 MB. Tidak ada payload — nama
// polos + nilai canary alfanumerik; konfirmasi eksploitasi tetap milik
// tool ber-gate (web_vuln_probe, sql_inject, ...).

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"agent1337/internal/registry"
)

const (
	paramMineBatch      = 25
	paramMineMaxBody    = 1 << 20
	paramMineCanary     = "pm1neCanary" // alfanumerik saja, tanpa makna
	paramMineDefaultReq = 300
	paramMineMaxReqCap  = 600
)

// ParamMine mengembalikan definisi tool `param_mine`.
func ParamMine() *registry.Tool {
	return &registry.Tool{
		Name:        "param_mine",
		Version:     "1.1.0",
		Category:    "web",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1595.002",
		MitreName:   "Active Scanning: Wordlist Scanning",
		MaxTargets:  1,
		ChainStates: []string{"candidate"},
		Description: "Hidden-parameter discovery on ONE user-designated endpoint with a fixed built-in name corpus (~950 names, no user wordlists, names only — never payloads): batches of 25 parameters per request, recursive bisection of differing batches, and per-parameter re-verification, across query/form/json transports. " +
			"Unstable responses (per-request CSRF/timestamps) disable status/length signals and keep reflection only. Candidates are unconfirmed leads — verify with web_vuln_probe / sql_inject (task:<id> chaining, both need approval).",
		Params: []registry.Param{
			{Name: "target", Type: registry.ParamURL, Required: true,
				Description: "Single endpoint URL, http(s)://host/path"},
			{Name: "transports", Type: registry.ParamString, Default: "query,form,json",
				Description: "Comma-separated subset: query,form,json. Default: all three"},
			{Name: "max_requests", Type: registry.ParamInt, Default: int64(paramMineDefaultReq),
				Min: i64(20), Max: i64(paramMineMaxReqCap),
				Description: "Hard request budget for the whole run"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(8000), Min: i64(500), Max: i64(30000),
				Description: "Per-request timeout in milliseconds"},
			authProfileParam(),
		},
		Run: runParamMine,
	}
}

// loadParamCorpus membaca korpus nama parameter embed, split whitespace,
// dedup, terurut deterministik.
func loadParamCorpus() ([]string, error) {
	b, err := wordlistsFS.ReadFile("wordlists/params-default.txt")
	if err != nil {
		return nil, fmt.Errorf("baca korpus param: %w", err)
	}
	seen := map[string]bool{}
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
		if line == "" {
			continue
		}
		for _, tok := range strings.Fields(line) {
			tok = strings.TrimSpace(tok)
			if tok == "" || seen[tok] {
				continue
			}
			seen[tok] = true
			out = append(out, tok)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("korpus param kosong")
	}
	sort.Strings(out)
	return out, nil
}

// paramMineResp signature respons untuk perbandingan.
type paramMineResp struct {
	status    int
	body      string
	reflected bool // canary muncul di body
	err       error
}

type paramMineBudget struct {
	max  int
	used int
}

func (b *paramMineBudget) take() error {
	if b.used >= b.max {
		return fmt.Errorf("budget request habis (%d)", b.max)
	}
	b.used++
	return nil
}

// paramMineDo satu request sesuai transport.
func paramMineDo(ctx context.Context, client *http.Client, target, transport string, params map[string]string, budget *paramMineBudget) (paramMineResp, error) {
	if err := budget.take(); err != nil {
		return paramMineResp{}, err
	}
	var req *http.Request
	var err error
	switch transport {
	case "query":
		u, perr := url.Parse(target)
		if perr != nil {
			return paramMineResp{}, perr
		}
		q := u.Query()
		for k, v := range params {
			q.Set(k, v)
		}
		u.RawQuery = q.Encode()
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	case "form":
		form := url.Values{}
		for k, v := range params {
			form.Set(k, v)
		}
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, target,
			strings.NewReader(form.Encode()))
		if err == nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
	case "json":
		obj := map[string]string{}
		for k, v := range params {
			obj[k] = v
		}
		body, merr := json.Marshal(obj)
		if merr != nil {
			return paramMineResp{}, merr
		}
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
		}
	default:
		return paramMineResp{}, fmt.Errorf("transport %q tidak dikenal", transport)
	}
	if err != nil {
		return paramMineResp{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return paramMineResp{err: err}, nil
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, paramMineMaxBody))
	body := string(raw)
	return paramMineResp{
		status:    resp.StatusCode,
		body:      body,
		reflected: strings.Contains(body, paramMineCanary),
	}, nil
}

// paramCandidate satu kandidat terverifikasi.
type paramCandidate struct {
	Param     string `json:"param"`
	Transport string `json:"transport"`
	Signals   string `json:"signals"`
}

func runParamMine(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	if err := requireAuthResolved(in); err != nil {
		return registry.Output{}, err
	}
	target := jwtSingleTarget(in.Params, "target")
	if target == "" || (!strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://")) {
		return registry.Output{}, fmt.Errorf("target harus satu URL http(s)://…")
	}
	want, err := exploitSubset(strParam(in.Params, "transports", "query,form,json"),
		[]string{"query", "form", "json"})
	if err != nil {
		return registry.Output{}, err
	}
	names, err := loadParamCorpus()
	if err != nil {
		return registry.Output{}, err
	}
	maxReq := int(intParam(in.Params, "max_requests", paramMineDefaultReq))
	if maxReq < 20 {
		maxReq = 20
	}
	if maxReq > paramMineMaxReqCap {
		maxReq = paramMineMaxReqCap
	}
	timeoutMs := int(intParam(in.Params, "timeout_ms", 8000))
	client := authClient(&http.Client{
		Timeout: time.Duration(timeoutMs) * time.Millisecond,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}, in.Extra)
	budget := &paramMineBudget{max: maxReq}

	ev.Log("info", fmt.Sprintf("param_mine: %d nama, transport %v, budget %d", len(names), want, maxReq))
	var (
		mu         sync.Mutex
		candidates []paramCandidate
		truncated  bool
	)
	totalTransports := int64(len(want))
	ev.Progress(0, totalTransports)

	for _, transport := range []string{"query", "form", "json"} {
		if !want[transport] {
			continue
		}
		found, stopped := paramMineTransport(ctx, client, target, transport, names, budget, ev)
		mu.Lock()
		candidates = append(candidates, found...)
		mu.Unlock()
		if stopped {
			truncated = true
			ev.Log("warn", fmt.Sprintf("budget habis di transport %s — korpus dipotong", transport))
		}
		ev.Progress(1, totalTransports)
	}

	counters := map[string]int64{
		"requests":   int64(budget.used),
		"candidates": int64(len(candidates)),
	}
	if truncated {
		counters["truncated"] = 1
	}
	var samples []string
	for _, c := range candidates {
		u := paramMineTargetURL(target, c.Param, c.Transport)
		detail := fmt.Sprintf("param %s (%s): %s", c.Param, c.Transport, c.Signals)
		ev.Row(registry.Row{
			Target: u, State: "candidate", Detail: sanitizeDetail(detail),
			Extra: marshalAny(c),
		})
		samples = append(samples, fmt.Sprintf("%s [%s] — %s", c.Param, c.Transport, c.Signals))
	}
	if len(samples) == 0 {
		samples = append(samples, "tidak ada parameter tersembunyi yang terdeteksi")
	}
	return registry.Output{Summary: registry.SummarySpec{
		Tool: "param_mine", Status: "ok",
		Counters: counters, Samples: samples,
		Notes: []string{"kandidat belum terkonfirmasi — verifikasi lewat web_vuln_probe / sql_inject (perlu approval); korpus hanya nama, tanpa payload"},
	}}, nil
}

// paramMineTargetURL merender target chainable: URL dengan param
// terpasang di query string (konvensi consumer url).
func paramMineTargetURL(target, param, transport string) string {
	u, err := url.Parse(target)
	if err != nil {
		return target
	}
	q := u.Query()
	q.Set(param, "")
	u.RawQuery = q.Encode()
	return u.String()
}

// paramMineTransport satu pass transport: baseline ganda → batch →
// bisect → verifikasi. stopped=true bila budget habis selesai korpus.
func paramMineTransport(ctx context.Context, client *http.Client, target, transport string, names []string, budget *paramMineBudget, ev registry.Emitter) ([]paramCandidate, bool) {
	// Dua baseline: kalau berbeda, hanya sinyal refleksi yang stabil.
	b1, err := paramMineDo(ctx, client, target, transport, nil, budget)
	if err != nil || b1.err != nil {
		ev.Log("warn", fmt.Sprintf("%s: baseline gagal: %v", transport, errOr(b1.err, err)))
		return nil, false
	}
	b2, err := paramMineDo(ctx, client, target, transport, nil, budget)
	if err != nil {
		return nil, true
	}
	unstable := b1.status != b2.status || b1.body != b2.body
	if unstable {
		ev.Log("info", fmt.Sprintf("%s: respons tidak stabil antar-baseline — hanya sinyal refleksi dipakai", transport))
	}
	// same membandingkan signature terhadap baseline #1 — hanya sah
	// dipanggil saat endpoint stabil.
	same := func(r paramMineResp) bool {
		return r.status == b1.status && r.body == b1.body
	}

	var found []paramCandidate
	signalOf := func(r paramMineResp) string {
		var parts []string
		if r.status != b1.status {
			parts = append(parts, fmt.Sprintf("status %d→%d", b1.status, r.status))
		}
		if r.reflected && !strings.Contains(b1.body, paramMineCanary) {
			parts = append(parts, "canary terrefleksi")
		}
		if len(parts) == 0 {
			parts = append(parts, "isi berubah")
		}
		return strings.Join(parts, ", ")
	}

	// Batch → bisect.
	var bisect func(chunk []string) bool // true = budget habis
	bisect = func(chunk []string) bool {
		if len(chunk) == 1 {
			// Verifikasi ulang: param sendirian, harus tetap berbeda.
			single := map[string]string{chunk[0]: paramMineCanary}
			r, err := paramMineDo(ctx, client, target, transport, single, budget)
			if err != nil {
				return true
			}
			if r.err != nil {
				return false
			}
			if (unstable && r.reflected) || (!unstable && !same(r)) {
				found = append(found, paramCandidate{
					Param: chunk[0], Transport: transport, Signals: signalOf(r),
				})
			}
			return false
		}
		params := map[string]string{}
		for _, n := range chunk {
			params[n] = paramMineCanary
		}
		r, err := paramMineDo(ctx, client, target, transport, params, budget)
		if err != nil {
			return true
		}
		if r.err != nil {
			return false
		}
		// Batch menarik bila berbeda ATAU canary terrefleksi.
		interesting := (unstable && r.reflected) || (!unstable && !same(r)) || (!unstable && r.reflected)
		if !interesting {
			return false
		}
		mid := len(chunk) / 2
		if bisect(chunk[:mid]) {
			return true
		}
		return bisect(chunk[mid:])
	}

	stopped := false
	for i := 0; i < len(names); i += paramMineBatch {
		end := i + paramMineBatch
		if end > len(names) {
			end = len(names)
		}
		if bisect(names[i:end]) {
			stopped = true
			break
		}
	}
	return found, stopped
}

func errOr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}
