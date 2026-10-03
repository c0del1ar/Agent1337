package tools

// log_analyze — analisis log auth/web/syslog: pola mencurigakan + timeline
// (M-E, PLAN/10 §2.4). READ-ONLY. Jenis log dideteksi dari isi baris.
//
// Check per jenis (kompak, bukan SIEM):
//   auth : failed password per source-IP, invalid user, SUCCESS setelah
//          kegagalan dari IP yang sama (sinyal brute-force berhasil),
//   web  : 4xx/5xx per IP, path sensitif (/wp-login, /admin, .env),
//   umum : timeline per-menit — spike kejadian.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"agent1337/internal/registry"
)

var (
	sshFailedRe  = regexp.MustCompile(`Failed password for (?:invalid user )?(\S+) from (\S+) port (\d+)`)
	sshAcceptRe  = regexp.MustCompile(`Accepted (?:password|publickey) for (\S+) from (\S+) port`)
	sshInvalidRe = regexp.MustCompile(`Invalid user (\S+) from (\S+)`)
	accessLogRe  = regexp.MustCompile(`^(\S+) \S+ \S+ \[([^\]]+)\] "([A-Z]+) ([^ "]+)[^"]*" (\d{3}) (\d+)`)
	syslogPriRe  = regexp.MustCompile(`^\w{3} +\d+ \d\d:\d\d:\d\d \S+ [\w/.-]+(?:\[\d+\])?:`)
	sensPathRe   = regexp.MustCompile(`(?i)(wp-login|/admin|\.env|phpmyadmin|\.git|/config|xmlrpc\.php)`)
)

// LogAnalyze membuat tool `log_analyze`.
func LogAnalyze() *registry.Tool {
	return &registry.Tool{
		Name:        "log_analyze",
		Version:     "1.0.0",
		Category:    "analysis",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Analyze a log sample (SSH auth, web access, syslog): failed-login sources, invalid users, success-after-failures (brute force signal), suspicious paths, status-code counts, and per-minute activity timeline. Read-only. Pass the log as \"att:<attachment_id>\".",
		Params: []registry.Param{
			{Name: "sample", Type: registry.ParamFile, Required: true,
				Description: "Log file, \"att:<attachment_id>\""},
			{Name: "max_lines", Type: registry.ParamInt, Default: int64(200_000),
				Min: i64(1000), Max: i64(1_000_000),
				Description: "Max lines to read (default 200k)"},
		},
		Run: runLogAnalyze,
	}
}

type logFinding struct {
	Kind    string `json:"kind"`
	Subject string `json:"subject"`
	Detail  string `json:"detail"`
	Count   int    `json:"count"`
}

func runLogAnalyze(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	path, _ := in.Params["sample"].(string)
	if path == "" {
		return registry.Output{}, fmt.Errorf("sample kosong — isi param sample dengan att:<id>")
	}
	maxLines := int(intParam(in.Params, "max_lines", 200_000))

	f, err := os.Open(path)
	if err != nil {
		return registry.Output{}, fmt.Errorf("buka sampel: %w", err)
	}
	defer f.Close()
	name := filepath.Base(path)
	ev.Log("info", "log analysis: "+name)

	var (
		failByIP    = map[string]int{}
		userByIP    = map[string]string{}
		invalidByIP = map[string]int{}
		acceptIPs   = map[string]bool{}
		statusByIP  = map[string]map[int]int{}
		sensByPath  = map[string]int{}
		timeline    = map[string]int{} // minute → count
		kind        = ""
		lines       = 0
	)

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		lines++
		if lines > maxLines {
			break
		}
		if lines%8192 == 0 {
			if err := ctx.Err(); err != nil {
				return registry.Output{}, fmt.Errorf("dibatalkan")
			}
			ev.Progress(0, 0)
		}
		line := sc.Text()

		// ---- auth (ssh) ----
		if m := sshFailedRe.FindStringSubmatch(line); m != nil {
			kind = suggest(kind, "auth")
			failByIP[m[2]]++
			userByIP[m[2]] = m[1]
			if ts := minuteOf(line); ts != "" {
				timeline[ts]++
			}
			continue
		}
		if m := sshAcceptRe.FindStringSubmatch(line); m != nil {
			kind = suggest(kind, "auth")
			acceptIPs[m[2]] = true
			if ts := minuteOf(line); ts != "" {
				timeline[ts]++
			}
			continue
		}
		if m := sshInvalidRe.FindStringSubmatch(line); m != nil {
			kind = suggest(kind, "auth")
			invalidByIP[m[2]]++
			continue
		}

		// ---- web access log ----
		if m := accessLogRe.FindStringSubmatch(line); m != nil {
			kind = suggest(kind, "web")
			ip := m[1]
			status, _ := strconv.Atoi(m[5])
			if statusByIP[ip] == nil {
				statusByIP[ip] = map[int]int{}
			}
			statusByIP[ip][status/100]++
			if sensPathRe.MatchString(m[4]) {
				sensByPath[m[4]]++
			}
			if ts := minuteOfTS(m[2]); ts != "" {
				timeline[ts]++
			}
			continue
		}

		// ---- syslog umum ----
		if syslogPriRe.MatchString(line) {
			kind = suggest(kind, "syslog")
			if ts := minuteOf(line); ts != "" {
				timeline[ts]++
			}
		}
	}
	if lines > maxLines {
		ev.Log("warn", fmt.Sprintf("dipotong pada %d baris", maxLines))
	}

	var findings []logFinding

	// Brute-force: IP dengan >= 5 kegagalan.
	for ip, n := range failByIP {
		if n >= 5 {
			usr := userByIP[ip]
			finding := logFinding{Kind: "bruteforce", Subject: ip, Count: n,
				Detail: fmt.Sprintf("%d kegagalan password (terakhir user %q)", n, usr)}
			if acceptIPs[ip] {
				finding.Detail += " — IP ini juga BERHASIL login (sinyal kuat kompromi)"
				finding.Kind = "bruteforce_success"
			}
			findings = append(findings, finding)
		}
	}
	for ip, n := range invalidByIP {
		if n >= 10 {
			findings = append(findings, logFinding{Kind: "user_enumeration", Subject: ip, Count: n,
				Detail: fmt.Sprintf("%d 'invalid user' — probing nama user", n)})
		}
	}
	// Web: IP dengan banyak 404 (scanning).
	for ip, codes := range statusByIP {
		if codes[4] >= 20 {
			findings = append(findings, logFinding{Kind: "web_scanning", Subject: ip, Count: codes[4],
				Detail: fmt.Sprintf("%d respons 4xx — kemungkinan scanning", codes[4])})
		}
	}
	for path, n := range sensByPath {
		if n >= 3 {
			findings = append(findings, logFinding{Kind: "sensitive_path", Subject: path, Count: n,
				Detail: fmt.Sprintf("path sensitif diakses %d kali", n)})
		}
	}
	// Timeline spike: menit dengan kejadian >= 4x median.
	spikes := timelineSpikes(timeline)
	for _, s := range spikes {
		findings = append(findings, logFinding{Kind: "timeline_spike", Subject: s.ts, Count: s.count,
			Detail: fmt.Sprintf("spike kejadian: %d dalam satu menit (median %d)", s.count, s.median)})
	}
	sortFindings(findings)

	if b, err := json.MarshalIndent(map[string]any{
		"file": name, "lines": lines, "kind": kind, "findings": findings,
	}, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "log_analysis.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	ev.Counter("lines", int64(lines))
	ev.Counter("findings", int64(len(findings)))
	for _, fd := range findings {
		ev.Row(registry.Row{Target: fd.Subject, State: fd.Kind, Detail: fmt.Sprintf("%s (x%d)", fd.Detail, fd.Count)})
	}

	notes := []string{"read-only: log dibaca, tidak ada akses ke sistem sumber"}
	if kind == "" {
		notes = append(notes, "jenis log tidak dikenali — didukung: ssh auth, web access (combined), syslog")
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "log_analyze", Status: "ok",
			Counters: map[string]int64{
				"lines": int64(lines), "findings": int64(len(findings)), "kind_detected": kindCount(kind),
			},
			Samples: findingSamples(findings, 5),
			Notes:   notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "log_analysis.json", Kind: "json"}},
	}, nil
}

// minuteOf ekstrak menit dari timestamp syslog (prefix baris).
func minuteOf(line string) string {
	// "Oct  3 12:34:56 ..." → "12:34"
	if i := strings.Index(line, ":"); i > 8 {
		parts := strings.Fields(line[:i+6])
		if len(parts) >= 3 {
			return parts[len(parts)-2] + ":" + parts[len(parts)-1]
		}
	}
	return ""
}

// minuteOfTS ekstrak menit dari format access log "02/Jan/2026:12:34:56".
func minuteOfTS(ts string) string {
	i := strings.Index(ts, ":")
	if i < 0 {
		return ""
	}
	rest := ts[i+1:]
	if len(rest) >= 5 {
		return ts[:i] + ":" + rest[:5]
	}
	return ""
}

type spike struct {
	ts     string
	count  int
	median int
}

// timelineSpikes menit dengan kejadian >= 4x median (jika cukup data).
func timelineSpikes(tl map[string]int) []spike {
	if len(tl) < 10 {
		return nil
	}
	vals := make([]int, 0, len(tl))
	for _, v := range tl {
		vals = append(vals, v)
	}
	sort.Ints(vals)
	median := vals[len(vals)/2]
	if median == 0 {
		return nil
	}
	var out []spike
	for ts, v := range tl {
		if v >= median*4 && v >= 10 {
			out = append(out, spike{ts: ts, count: v, median: median})
		}
	}
	// Tie-break ts wajib: sort.Slice tidak stabil dan pemotongan ke 5 di
	// bawahnya akan mengambil spike yang berbeda tiap run kalau count-nya
	// sama. bandingkan dua-duanya supaya total order.
	sort.Slice(out, func(i, j int) bool {
		if out[i].count != out[j].count {
			return out[i].count > out[j].count
		}
		return out[i].ts < out[j].ts
	})
	if len(out) > 5 {
		out = out[:5]
	}
	return out
}

func suggest(cur, cand string) string {
	if cur == cand || cur == "auth" {
		return cur
	}
	if cur == "" {
		return cand
	}
	return cur // first detected wins for naming
}

func kindCount(kind string) int64 {
	if kind == "" {
		return 0
	}
	return 1
}

func sortFindings(fs []logFinding) {
	weight := map[string]int{"bruteforce_success": 0, "bruteforce": 1, "user_enumeration": 2, "web_scanning": 3, "sensitive_path": 4, "timeline_spike": 5}
	// SliceStable saja tidak cukup: urutan masuknya finding berasal dari
	// iterasi map, jadi "stabil" hanya mempertahankan urutan acak itu.
	// Tie-break Subject+Count membuat pengurutan total.
	sort.SliceStable(fs, func(i, j int) bool {
		if weight[fs[i].Kind] != weight[fs[j].Kind] {
			return weight[fs[i].Kind] < weight[fs[j].Kind]
		}
		if fs[i].Subject != fs[j].Subject {
			return fs[i].Subject < fs[j].Subject
		}
		return fs[i].Count > fs[j].Count
	})
}

func findingSamples(fs []logFinding, n int) []string {
	var out []string
	for _, f := range fs {
		if len(out) >= n {
			break
		}
		out = append(out, fmt.Sprintf("%s: %s", f.Kind, f.Subject))
	}
	return out
}
