package tools

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"agent1337/internal/registry"
)

// WebFuzz mengembalikan definisi tool `web_fuzz`: enumerasi path/direktori
// pada HTTP(S) dari embedded wordlist, dengan kalibrasi soft-404 supaya
// server yang "200 untuk semua path" tidak reported sebagai 100% hit.
//
// Sengaja TIDAK memakai Chromium (berbeda dengan web_crawl): fuzzing butuh
// ribuan request HTTP cheaply, bukan render JS.
func WebFuzz() *registry.Tool {
	return &registry.Tool{
		Name:        "web_fuzz",
		Version:     "1.0.0",
		Category:    "web",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1595.003",
		ChainStates: []string{"found"},
		MitreName:   "Active Scanning: Wordlist Scanning",
		Description: "Find hidden paths and directories on a web server using a built-in path wordlist. Calibrates against soft-404 responses so a server that returns 200 for everything is not reported as all-found. Use this instead of running ffuf/gobuster/dirb in a shell.",
		MaxTargets:  8,
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamURL, Required: true,
				Description: "Base URL(s) to fuzz, comma separated; may reference a previous task with task:<task_id>"},
			{Name: "wordlist", Type: registry.ParamString, Default: "default",
				Description: "Built-in path wordlist size (small|default) OR managed project wordlist reference \"wl:<name>\" (files under <workspace>/wordlists/ — see wordlist_info)"},
			authProfileParam(),
			{Name: "base_path", Type: registry.ParamString, Default: "",
				Description: "Prefix prepended to every word, e.g. \"/app\" to fuzz /app/admin"},
			{Name: "extensions", Type: registry.ParamString, Default: "",
				Description: "Comma-separated extensions to also try, e.g. \".php,.html\" (each word is tried bare AND with every extension)"},
			{Name: "status_filter", Type: registry.ParamString, Default: "200,204,301,302,307,401,403",
				Description: "Comma-separated HTTP status codes treated as \"found\", or \"all\""},
			{Name: "match_size", Type: registry.ParamInt, Default: int64(-1), Min: i64(-1), Max: i64(10485760),
				Description: "Only report paths whose body length equals this; -1 disables the size filter"},
			{Name: "follow_redirects", Type: registry.ParamBool, Default: false,
				Description: "Follow 3xx redirects instead of reporting the redirect itself"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(8000), Min: i64(500), Max: i64(30000),
				Description: "Per-request timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(20), Min: i64(1), Max: i64(50),
				Description: "Parallel HTTP requests per base URL"},
			{Name: "max_requests", Type: registry.ParamInt, Default: int64(2000), Min: i64(1), Max: i64(20000),
				Description: "Hard cap on total requests (targets x words x extensions)"},
		},
		Run: runWebFuzz,
	}
}

// fuzzHit adalah satu temuan yang lolos filter.
type fuzzHit struct {
	URL      string `json:"url"`
	Word     string `json:"word"`
	Status   int    `json:"status"`
	Size     int    `json:"size"`
	Kind     string `json:"kind,omitempty"` // redirect location / content-type
	Filtered string `json:"filtered,omitempty"`
}

// fuzzProbe adalah hasil satu request (dipakai kalibrasi & evaluate).
type fuzzProbe struct {
	status  int
	size    int
	loc     string
	ctype   string
	err     error
	elapsed time.Duration
}

func runWebFuzz(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	if err := requireAuthResolved(in); err != nil {
		return registry.Output{}, err
	}
	rawTargets, err := urlParams(in.Params, "targets")
	if err != nil {
		return registry.Output{}, err
	}
	if len(rawTargets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}

	wlParam := strParam(in.Params, "wordlist", "default")
	var words []string
	// Wordlist proyek (ticket #66): referensi wl:<name> di-resolve ke
	// <workspace>/wordlists — muncul apa adanya di params task. Bukan
	// wl: → jalur bawaan embed.
	wsPath, _ := in.Extra["workspace_path"].(string)
	path, handled, refErr := ResolveWordlistRef(wsPath, wlParam)
	switch {
	case refErr != nil:
		return registry.Output{}, refErr
	case handled:
		var capped bool
		words, capped, err = loadPathWordlistFile(path)
		if err != nil {
			return registry.Output{}, err
		}
		if capped {
			ev.Log("warn", fmt.Sprintf("wordlist %s dipotong di batas %d entri", wlParam, wordlistLinesMax))
		}
	default:
		words, err = loadPathWordlist(wlParam)
	}
	if err != nil {
		return registry.Output{}, err
	}
	wantStatus, allStatus, err := parseStatusFilter(strParam(in.Params, "status_filter", "200,204,301,302,307,401,403"))
	if err != nil {
		return registry.Output{}, err
	}
	prefix := normalizeBasePath(strParam(in.Params, "base_path", ""))
	exts := parseExtensions(strParam(in.Params, "extensions", ""))
	matchSize := int(intParam(in.Params, "match_size", -1))
	follow := boolParam(in.Params, "follow_redirects", false)
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 8000)) * time.Millisecond
	conc := int(intParam(in.Params, "concurrency", 20))
	maxReq := int(intParam(in.Params, "max_requests", 2000))

	// Bangun URL dasar yang sudah dinormalisasi ( buang fragment, path
	// ensured) sehingga penggabungan path di bawah deterministik.
	bases := make([]string, 0, len(rawTargets))
	for _, raw := range rawTargets {
		if norm := normalizeURL(raw); norm != "" {
			bases = append(bases, strings.TrimSuffix(norm, "/"))
		}
	}
	if len(bases) == 0 {
		return registry.Output{}, fmt.Errorf("tidak ada URL target yang valid (butuh http/https)")
	}

	client := authClient(&http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if follow && len(via) < 3 {
				return nil
			}
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			TLSClientConfig:       &tls.Config{InsecureSkipVerify: true}, // target internal; self-signed biasa
			DialContext:           (&net.Dialer{Timeout: timeout}).DialContext,
			TLSHandshakeTimeout:   timeout,
			ResponseHeaderTimeout: timeout,
			MaxIdleConnsPerHost:   conc,
		},
	}, in.Extra)
	defer client.CloseIdleConnections()

	// Kalibrasi soft-404 per base URL: satu request ke path acak yang pasti
	// tidak ada. Signature (status+panjang body) responses "tidak ada"
	// dipakai untuk membuang false positive 200-for-everything.
	ev.Log("info", fmt.Sprintf("calibrating soft-404 baseline for %d base URL(s)", len(bases)))
	baseline := make(map[string]fuzzProbe, len(bases))
	for _, base := range bases {
		calURL := joinFuzzURL(base, prefix, randomProbePath(), "")
		p := probeFuzz(ctx, client, http.MethodGet, calURL, timeout)
		if p.err != nil {
			return registry.Output{}, fmt.Errorf("kalibrasi gagal pada %s: %w", base, p.err)
		}
		baseline[base] = p
		ev.Log("info", fmt.Sprintf("baseline %s → status %d, %d bytes", base, p.status, p.size))
	}

	// Bangun job: base × word × extension, dibatasi max_requests.
	type job struct{ full, base, word string }
	jobs := make([]job, 0, maxReq)
	truncated := false
	for _, base := range bases {
		for _, w := range words {
			if len(jobs) >= maxReq {
				truncated = true
				break
			}
			// Path polos selalu dicoba; extension adalah tambahan opsional.
			candidates := append([]string{""}, exts...)
			for _, ext := range candidates {
				if len(jobs) >= maxReq {
					truncated = true
					break
				}
				jobs = append(jobs, job{
					full: joinFuzzURL(base, prefix, w, ext),
					base: base,
					word: w + ext,
				})
			}
			if truncated {
				break
			}
		}
		if truncated {
			break
		}
	}
	if truncated {
		ev.Log("warn", fmt.Sprintf("request dibatasi max_requests=%d; wordlist dipotong (naikkan max_requests atau turunkan wordlist)", maxReq))
	}
	if len(jobs) == 0 {
		return registry.Output{}, fmt.Errorf("tidak ada request yang akan dijalankan")
	}

	total := int64(len(jobs))
	ev.Progress(0, total)

	var (
		mu       sync.Mutex
		done     int64
		requests int64
		found    int
		soft     int
		errs     int
		byCode   = map[int]int{}
		hits     = make([]fuzzHit, 0, 32)
	)

	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, j := range jobs {
		j := j
		g.Go(func() error {
			if gctx.Err() != nil {
				return gctx.Err()
			}
			p := probeFuzz(gctx, client, http.MethodGet, j.full, timeout)

			mu.Lock()
			done++
			requests++
			mu.Unlock()

			if p.err != nil {
				mu.Lock()
				errs++
				mu.Unlock()
				ev.Counter("errors", 1)
				if gctx.Err() == nil {
					ev.Log("warn", j.full+": "+sanitizeDetail(p.err.Error()))
				}
				return nil
			}

			cal := baseline[j.base]
			isSoft := p.status == cal.status && p.size == cal.size

			reason := classifyFuzz(p, isSoft, wantStatus, allStatus, matchSize)

			mu.Lock()
			byCode[p.status]++
			mu.Unlock()

			if reason != "" {
				if reason == "soft-404" {
					mu.Lock()
					soft++
					mu.Unlock()
				}
				return nil
			}

			hit := fuzzHit{URL: j.full, Word: j.word, Status: p.status, Size: p.size, Kind: p.ctype}
			if p.loc != "" {
				hit.Kind = truncateStr(p.loc, 120)
			}
			mu.Lock()
			found++
			hits = append(hits, hit)
			mu.Unlock()
			ev.Counter("found", 1)
			ev.Row(registry.Row{
				Target: j.full, State: "found",
				Detail: fmt.Sprintf("%d %d bytes", p.status, p.size),
				Extra:  marshalAny(hit),
			})
			return nil
		})
	}
	runErr := g.Wait()

	mu.Lock()
	finalDone := done
	mu.Unlock()
	ev.Progress(finalDone, total)

	if runErr != nil && ctx.Err() != nil {
		// Cancel: tetap simpan apa yang sudah ketemu.
		ev.Log("warn", "dibatalkan; temuan parsial disimpan")
	}

	refs, artErr := writeFuzzArtifacts(in.Workdir, hits)
	if artErr != nil {
		ev.Log("error", "gagal menulis artifact: "+artErr.Error())
		return registry.Output{}, artErr
	}

	counters := map[string]int64{
		"requests": requests,
		"found":    int64(found),
		"errors":   int64(errs),
		"soft_404": int64(soft),
	}
	codes := make([]string, 0, len(byCode))
	for c := range byCode {
		codes = append(codes, strconv.Itoa(c))
	}
	sort.Strings(codes)
	for _, c := range codes {
		code, _ := strconv.Atoi(c)
		counters["status_"+c] = int64(byCode[code])
	}

	samples := make([]string, 0, 20)
	for i, h := range hits {
		if i >= 20 {
			break
		}
		samples = append(samples, fmt.Sprintf("%s %d %d", h.URL, h.Status, h.Size))
	}

	notes := []string{
		"kalibrasi soft-404 aktif: response dengan status+ukuran identik dianggap tidak ada",
	}
	if soft > 0 {
		notes = append(notes, fmt.Sprintf("%d response dicoret karena cocok baseline soft-404", soft))
	}
	if truncated {
		notes = append(notes, "hasil dipotong oleh max_requests; naikkan untuk cakupan penuh")
	}
	ev.Log("info", fmt.Sprintf("fuzz selesai: %d request, %d ditemukan, %d error", requests, found, errs))

	return registry.Output{
		Summary:   registry.SummarySpec{Tool: "web_fuzz", Counters: counters, Samples: samples, Notes: notes},
		Artifacts: refs,
	}, nil
}

// classifyFuzz mengembalikan "" bila response layak dilaporkan, atau alasan
// singkat bila filtered (dipakai sebagai nilai Field Filtered di JSONL).
func classifyFuzz(p fuzzProbe, isSoft bool, wantStatus map[int]bool, allStatus bool, matchSize int) string {
	if isSoft {
		return "soft-404"
	}
	if !allStatus && !wantStatus[p.status] {
		return "status"
	}
	if matchSize >= 0 && p.size != matchSize {
		return "size"
	}
	return ""
}

// probeFuzz melakukan satu GET dan mengukur response. Body dibatasi 1 MiB:
// yang dibutuhkan hanya panjang + lokasi redirect, bukan isi.
func probeFuzz(ctx context.Context, client *http.Client, method, rawURL string, timeout time.Duration) fuzzProbe {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return fuzzProbe{err: err, elapsed: time.Since(start)}
	}
	req.Header.Set("User-Agent", "agent1337-web_fuzz/1.0")
	req.Header.Set("Accept", "*/*")

	res, err := client.Do(req)
	if err != nil {
		return fuzzProbe{err: err, elapsed: time.Since(start)}
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
		_ = res.Body.Close()
	}()

	var p fuzzProbe
	p.status = res.StatusCode
	p.ctype = truncateStr(res.Header.Get("Content-Type"), 80)
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		p.loc = res.Header.Get("Location")
	}
	n, _ := io.Copy(io.Discard, io.LimitReader(res.Body, 1<<20))
	p.size = int(n)
	p.elapsed = time.Since(start)
	return p
}

// randomProbePath menghasilkan path yang pasti tidak ada (random 12 hex),
// dipakai sebagai request kalibrasi.
func randomProbePath() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		// Kegagalan RNG bukan alasan gagalkan fuzz; path tetap unlikely.
		return "zz-agent1337-probe-0000"
	}
	return "zz-agent1337-probe-" + hex.EncodeToString(b[:])
}

// joinFuzzURL merakit base + prefix + word (+ ext) dengan_path yang benar,
// meng-normalisasi "//" di tengah path.
func joinFuzzURL(base, prefix, word, ext string) string {
	b, err := url.Parse(base)
	if err != nil {
		return base
	}
	p := strings.Trim(strings.TrimSuffix(b.Path, "/"), "/")
	segs := make([]string, 0, 3)
	// Segmen kosong dilewati agar prefix "/" atau word "/x/" tidak
	// menghasilkan "//" di tengah path.
	for _, s := range []string{p, strings.Trim(prefix, "/"), strings.Trim(word, "/")} {
		if s != "" {
			segs = append(segs, s)
		}
	}
	b.Path = "/" + strings.Join(segs, "/") + ext
	return b.String()
}

// normalizeBasePath membersihkan prefix: slash di awal, tanpa trailing slash.
func normalizeBasePath(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "/")
	if s == "" {
		return ""
	}
	return s
}

// parseExtensions menerima ".php,.html" atau "php,html" → [".php",".html"].
func parseExtensions(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		if !strings.HasPrefix(p, ".") {
			p = "." + p
		}
		if len(p) > 2 && !strings.ContainsAny(p, "/?# ") {
			out = append(out, p)
		}
	}
	return out
}

// parseStatusFilter menerima daftar kode (200,204) atau "all". Nilai
// all=true berarti setiap kode status lolos (kecuali soft-404).
func parseStatusFilter(s string) (map[int]bool, bool, error) {
	out := map[int]bool{}
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, false, fmt.Errorf("status_filter kosong")
	}
	if strings.EqualFold(s, "all") {
		return out, true, nil
	}
	for _, part := range strings.Split(s, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		code, err := strconv.Atoi(p)
		if err != nil || code < 100 || code > 599 {
			return nil, false, fmt.Errorf("status_filter: %q bukan kode HTTP 100-599 yang valid", p)
		}
		out[code] = true
	}
	if len(out) == 0 {
		return nil, false, fmt.Errorf("status_filter tidak berisi kode HTTP yang valid")
	}
	return out, false, nil
}

// normalizeWordlistLine aturan entri path: trim spasi, buang komentar,
// lepas slash depan/belakang.
func normalizeWordlistLine(line string) string {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return ""
	}
	return strings.Trim(line, "/")
}

// loadPathWordlistFile membaca wordlist dari disk — khusus wordlist
// terkelola proyek (wl:<name>, ticket #66) yang sudah di-resolve ke
// dalam folder wordlists. Baris dibatasi wordlistLinesMax agar file
// raksasa tidak membengkakkan memori sekalipun diadopsi.
func loadPathWordlistFile(path string) ([]string, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, fmt.Errorf("baca wordlist: %w", err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	seen := map[string]bool{}
	var out []string
	for sc.Scan() {
		if len(out) >= wordlistLinesMax {
			return out, true, nil
		}
		line := normalizeWordlistLine(sc.Text())
		if line == "" || seen[line] {
			continue
		}
		seen[line] = true
		out = append(out, line)
	}
	if err := sc.Err(); err != nil {
		return nil, false, fmt.Errorf("baca wordlist: %w", err)
	}
	if len(out) == 0 {
		return nil, false, fmt.Errorf("wordlist kosong (baris non-komentar) — cek wordlist_info untuk katalog")
	}
	return out, false, nil
}

// loadPathWordlist membaca wordlist path embed (tidak pernah dari disk
// user) dan menolak duplikat agar tidak membuang budget request.
func loadPathWordlist(name string) ([]string, error) {
	file := "wordlists/paths-default.txt"
	switch name {
	case "small":
		file = "wordlists/paths-small.txt"
	case "default", "":
		// default
	default:
		return nil, fmt.Errorf("wordlist %q tidak dikenal", name)
	}
	b, err := wordlistsFS.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("baca wordlist: %w", err)
	}
	seen := map[string]bool{}
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		line = normalizeWordlistLine(line)
		if line == "" || seen[line] {
			continue
		}
		seen[line] = true
		out = append(out, line)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("wordlist kosong")
	}
	return out, nil
}

func writeFuzzArtifacts(workdir string, hits []fuzzHit) ([]registry.ArtifactRef, error) {
	sort.Slice(hits, func(i, j int) bool { return hits[i].URL < hits[j].URL })

	var txt strings.Builder
	for _, h := range hits {
		fmt.Fprintf(&txt, "%s | %d | %d bytes", h.URL, h.Status, h.Size)
		if h.Kind != "" {
			fmt.Fprintf(&txt, " | %s", h.Kind)
		}
		txt.WriteString("\n")
	}
	txtPath := filepath.Join(workdir, "fuzz-report.txt")
	if err := os.WriteFile(txtPath, []byte(txt.String()), 0o644); err != nil {
		return nil, err
	}
	jsonlPath := filepath.Join(workdir, "fuzz-report.jsonl")
	if err := writeJSONL(jsonlPath, hits); err != nil {
		return nil, err
	}
	infoTxt, _ := os.Stat(txtPath)
	infoJSON, _ := os.Stat(jsonlPath)
	return []registry.ArtifactRef{
		{Name: "fuzz-report.txt", Kind: "text", Entries: int64(len(hits)), SizeBytes: fileSize(infoTxt)},
		{Name: "fuzz-report.jsonl", Kind: "jsonl", Entries: int64(len(hits)), SizeBytes: fileSize(infoJSON)},
	}, nil
}
