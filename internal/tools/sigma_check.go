package tools

// sigma_check — evaluasi kejadian log terhadap rule bergaya Sigma
// (M-E, PLAN/10 §2.4: "Evaluate simple events against Sigma-style rules").
// READ-ONLY: baris log dibaca dan dicocokkan statis; tidak ada akses
// jaringan maupun sistem sumber.
//
// BUKAN mesin Sigma penuh — subset dinyatakan jujur di output:
//   selection  = kondisi substring/prefix case-insensitive atas field
//                hasil parse baris; antar-selection OR, dalam selection AND
//   agregasi   = rule counter per subjek (brute force per user >= 5,
//                404 per IP >= 100) seperti pendekatan log_analyze
// Rule embedded dalam urutan deklarasi tetap; iterasi event × rule
// deterministik; sampel per rule = first-N by line number (kuota tetap).

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"agent1337/internal/registry"
)

// SigmaRulesVersion menandai versi rule embedded (§5 freshness).
const SigmaRulesVersion = "embedded-sigma-2026-10"

// SigmaMaxLines cap kejadian yang dievaluasi (overflow dilaporkan).
const SigmaMaxLines = 200_000

// SigmaMaxSamplesPerRule kuota sampel baris per rule (first-N by line no).
const SigmaMaxSamplesPerRule = 5

// SigmaMaxSubjects cap subjek agregasi yang dicatat per rule di artifact.
const SigmaMaxSubjects = 20

// sigmaBruteForceThreshold ambang failed password per user (sama seperti
// ambang brute-force log_analyze).
const sigmaBruteForceThreshold = 5

// sigmaWebScanThreshold ambang respons 404 per IP.
const sigmaWebScanThreshold = 100

// Jenis agregasi yang dikenali.
const (
	sigmaAggBruteforce = "bruteforce_user"
	sigmaAggScan404    = "scan_404_ip"
)

// sigmaCond satu kondisi match: substring ("contains") atau prefix atas
// satu field event — semua case-insensitive.
type sigmaCond struct {
	Field string // message | user | ip | path | status | command
	Value string
	Match string // "contains" | "prefix"
}

// sigmaSelection kumpulan kondisi yang di-AND.
type sigmaSelection []sigmaCond

// sigmaRule satu rule Sigma-style. Selections di-OR. Rule agregasi
// (Aggregation != "") memakai selection pertama sebagai kondisi feeder,
// lalu menghitung per subjek dengan ambang tetap.
type sigmaRule struct {
	ID          string
	Title       string
	Level       string // low | medium | high | critical
	Logsource   string // auth | web | syslog | any
	Selections  []sigmaSelection
	Aggregation string // "" | sigmaAggBruteforce | sigmaAggScan404
}

// sigmaRules rule set embedded — URUTAN DEKLARASI = urutan evaluasi dan
// urutan baris hasil (jangan diacak, jangan di-map-kan).
var sigmaRules = []sigmaRule{
	{
		ID: "SIGMA-001", Title: "Auth brute force: banyak kegagalan password untuk user yang sama",
		Level: "high", Logsource: "auth",
		Selections:  []sigmaSelection{{{Field: "message", Value: "failed password", Match: "contains"}}},
		Aggregation: sigmaAggBruteforce,
	},
	{
		ID: "SIGMA-002", Title: "SSH failed password",
		Level: "medium", Logsource: "auth",
		Selections: []sigmaSelection{{{Field: "message", Value: "failed password", Match: "contains"}}},
	},
	{
		ID: "SIGMA-003", Title: "SSH invalid user (probing nama user)",
		Level: "medium", Logsource: "auth",
		Selections: []sigmaSelection{{{Field: "message", Value: "invalid user", Match: "contains"}}},
	},
	{
		ID: "SIGMA-004", Title: "SSH login root berhasil",
		Level: "high", Logsource: "auth",
		Selections: []sigmaSelection{{
			{Field: "message", Value: "accepted", Match: "contains"},
			{Field: "user", Value: "root", Match: "contains"},
		}},
	},
	{
		ID: "SIGMA-005", Title: "Web path traversal",
		Level: "high", Logsource: "web",
		Selections: []sigmaSelection{
			{{Field: "path", Value: "../", Match: "contains"}},
			{{Field: "path", Value: "..\\", Match: "contains"}},
			{{Field: "message", Value: "..%2f", Match: "contains"}},
			{{Field: "message", Value: "..%5c", Match: "contains"}},
		},
	},
	{
		ID: "SIGMA-006", Title: "Web SQL injection marker",
		Level: "high", Logsource: "web",
		Selections: []sigmaSelection{
			{{Field: "message", Value: "union select", Match: "contains"}},
			{{Field: "message", Value: "union+select", Match: "contains"}},
			{{Field: "message", Value: "union%20select", Match: "contains"}},
			{{Field: "message", Value: "' or 1=1", Match: "contains"}},
			{{Field: "message", Value: "'+or+1%3d1", Match: "contains"}},
			// Bentuk paling umum di log asli: apostrophe ter-encode %27.
			{{Field: "message", Value: "%27+or+1%3d1", Match: "contains"}},
			{{Field: "message", Value: "1'='1", Match: "contains"}},
		},
	},
	{
		ID: "SIGMA-007", Title: "Web scanning: banyak respons 404 dari IP yang sama",
		Level: "medium", Logsource: "web",
		Selections:  []sigmaSelection{{{Field: "status", Value: "404", Match: "contains"}}},
		Aggregation: sigmaAggScan404,
	},
	{
		ID: "SIGMA-008", Title: "Eksekusi perintah via sudo",
		Level: "medium", Logsource: "syslog",
		Selections: []sigmaSelection{{
			{Field: "message", Value: "sudo", Match: "contains"},
			{Field: "message", Value: "command=", Match: "contains"},
		}},
	},
	{
		ID: "SIGMA-009", Title: "Pembuatan user baru (useradd)",
		Level: "high", Logsource: "syslog",
		Selections: []sigmaSelection{{
			{Field: "message", Value: "useradd", Match: "contains"},
			{Field: "message", Value: "new user", Match: "contains"},
		}},
	},
	{
		ID: "SIGMA-010", Title: "Proses netcat (nc) terlihat",
		Level: "medium", Logsource: "any",
		// Sengaja " nc " dengan spasi — substring "nc" polos terlalu false
		// positive (jujur: indikator lemah, bukan kepastian).
		Selections: []sigmaSelection{{{Field: "message", Value: " nc ", Match: "contains"}}},
	},
}

// sigmaEvent kejadian satu baris log — hasil parse longgar. Line tetap
// asli (untuk sampel), Lower salinan lowercase (pencocokan message tanpa
// alokasi berulang).
type sigmaEvent struct {
	Line    string
	Lower   string
	Source  string // auth | web | syslog | unknown
	User    string
	IP      string
	Path    string
	Status  string
	Command string
}

// sigmaAggSubject satu subjek agregasi (user/IP): counter + sampel baris
// pertamanya (first-N by line number, kuota SigmaMaxSamplesPerRule).
type sigmaAggSubject struct {
	count   int
	samples []string
}

// sigmaRuleState akumulasi hit satu rule selama scan berjalan.
type sigmaRuleState struct {
	hits     int
	samples  []string
	subjects map[string]*sigmaAggSubject
}

// sigmaMatch satu rule yang kena, untuk artifact + baris hasil.
type sigmaMatch struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Level     string   `json:"level"`
	Logsource string   `json:"logsource"`
	Hits      int64    `json:"hits"` // rule kondisi: kejadian; agregasi: subjek
	Samples   []string `json:"samples,omitempty"`
	Subjects  []string `json:"subjects,omitempty"` // agregasi: "subjek (n)", terurut
}

// sigmaReport isi artifact sigma_check.json.
type sigmaReport struct {
	File            string       `json:"file"`
	RulesVersion    string       `json:"rulesVersion"`
	RulesTotal      int          `json:"rulesTotal"`
	EventsTotal     int64        `json:"eventsTotal"`
	EventsTruncated bool         `json:"eventsTruncated,omitempty"`
	RulesMatched    int          `json:"rulesMatched"`
	HitsTotal       int64        `json:"hitsTotal"`
	Matches         []sigmaMatch `json:"matches"`
	Notes           []string     `json:"notes,omitempty"`
}

// SigmaCheck membuat tool `sigma_check`.
func SigmaCheck() *registry.Tool {
	return &registry.Tool{
		Name:        "sigma_check",
		Version:     "1.0.0",
		Category:    "analysis",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Evaluate log events against a compact embedded Sigma-style rule set (" + SigmaRulesVersion + "): SSH brute force per user, failed/invalid logins, root login, path traversal, SQL injection markers, 404 scanning per IP, sudo command execution, user creation, netcat. Substring/prefix matching plus aggregation, fully offline. Read-only. Pass the log as \"att:<attachment_id>\".",
		Params: []registry.Param{
			{Name: "events", Type: registry.ParamFile, Required: true,
				Description: "Log file (ssh auth / web access / syslog), \"att:<attachment_id>\""},
		},
		Run: runSigmaCheck,
	}
}

func runSigmaCheck(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	path, _ := in.Params["events"].(string)
	if path == "" {
		return registry.Output{}, fmt.Errorf("events kosong — isi param events dengan att:<id>")
	}
	f, err := os.Open(path)
	if err != nil {
		return registry.Output{}, fmt.Errorf("buka events: %w", err)
	}
	defer f.Close()
	name := filepath.Base(path)
	ev.Log("info", "sigma check ("+SigmaRulesVersion+"): "+name)

	states := newSigmaStates()

	var (
		events    int64
		truncated bool
	)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		if events >= SigmaMaxLines {
			truncated = true
			break
		}
		events++
		if events%8192 == 0 {
			if err := ctx.Err(); err != nil {
				return registry.Output{}, fmt.Errorf("dibatalkan")
			}
			ev.Progress(0, 0)
		}
		sigmaApplyEvent(states, sc.Text())
	}
	if truncated {
		ev.Log("warn", fmt.Sprintf("evaluasi dipotong pada %d baris", SigmaMaxLines))
	}

	matches, hitsTotal := finalizeSigmaMatches(states)

	rep := sigmaReport{
		File:            name,
		RulesVersion:    SigmaRulesVersion,
		RulesTotal:      len(sigmaRules),
		EventsTotal:     events,
		EventsTruncated: truncated,
		RulesMatched:    len(matches),
		HitsTotal:       hitsTotal,
		Matches:         matches,
		Notes: []string{
			"subset Sigma: selection substring/prefix case-insensitive (OR antar selection, AND dalam selection) + agregasi per user/IP — bukan mesin Sigma penuh",
			"hit rule agregasi dihitung per subjek (user/IP) yang lewat ambang, bukan per baris",
		},
	}
	if truncated {
		rep.Notes = append(rep.Notes, fmt.Sprintf("evaluasi dipotong pada %d baris", SigmaMaxLines))
	}
	if len(matches) == 0 {
		rep.Notes = append(rep.Notes, "tidak ada rule yang cocok")
	}

	if b, err := json.MarshalIndent(rep, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "sigma_check.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	ev.Counter("events_total", events)
	ev.Counter("rules_matched", int64(len(matches)))
	ev.Counter("hits_total", hitsTotal)

	// Baris hasil per rule yang kena — urutan = urutan deklarasi rule.
	for _, m := range matches {
		detail := fmt.Sprintf("%s (x%d)", m.Title, m.Hits)
		if len(m.Subjects) > 0 {
			shown := m.Subjects
			if len(shown) > 3 {
				shown = shown[:3]
			}
			detail += " — " + strings.Join(shown, ", ")
		}
		ev.Row(registry.Row{Target: m.ID, State: m.Level, Detail: detail})
	}

	var samples []string
	for _, m := range matches {
		if len(samples) >= 5 {
			break
		}
		samples = append(samples, fmt.Sprintf("%s %s (x%d)", m.ID, m.Title, m.Hits))
	}
	notes := []string{
		"read-only: log dibaca dan dicocokkan statis, tidak ada akses ke sistem sumber",
	}
	if truncated {
		notes = append(notes, fmt.Sprintf("evaluasi dipotong pada %d baris", SigmaMaxLines))
	}
	if len(matches) == 0 {
		notes = append(notes, "tidak ada rule yang cocok")
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "sigma_check", Status: "ok",
			Counters: map[string]int64{
				"events_total":  events,
				"rules_matched": int64(len(matches)),
				"hits_total":    hitsTotal,
			},
			Samples: samples,
			Notes:   notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "sigma_check.json", Kind: "json"}},
	}, nil
}

// parseSigmaEvent mengklasifikasi satu baris log menjadi event. Urutan
// cek tetap: ssh auth → web access → syslog; kecocokan pertama menentukan
// source. Memakai ulang regex parser log_analyze (paket sama).
func parseSigmaEvent(line string) sigmaEvent {
	e := sigmaEvent{Line: line, Lower: strings.ToLower(line), Source: "unknown"}
	if m := sshFailedRe.FindStringSubmatch(line); m != nil {
		e.Source = "auth"
		e.User = m[1]
		e.IP = m[2]
		return e
	}
	if m := sshAcceptRe.FindStringSubmatch(line); m != nil {
		e.Source = "auth"
		e.User = m[1]
		e.IP = m[2]
		return e
	}
	if m := sshInvalidRe.FindStringSubmatch(line); m != nil {
		e.Source = "auth"
		e.User = m[1]
		e.IP = m[2]
		return e
	}
	if m := accessLogRe.FindStringSubmatch(line); m != nil {
		e.Source = "web"
		e.IP = m[1]
		e.Path = m[4]
		e.Status = m[5]
		return e
	}
	if syslogPriRe.MatchString(line) {
		e.Source = "syslog"
		if i := strings.Index(line, "COMMAND="); i >= 0 {
			e.Command = strings.TrimSpace(line[i+len("COMMAND="):])
		}
	}
	return e
}

// sigmaLogsourceMatch "any" cocok semua source; selain itu harus sama.
func sigmaLogsourceMatch(ruleSource, evSource string) bool {
	return ruleSource == "any" || ruleSource == evSource
}

// sigmaCondMet evaluasi satu kondisi atas event — case-insensitive.
// Field tak dikenal tidak pernah cocok (jujur, bukan fallback bebas).
func sigmaCondMet(e sigmaEvent, c sigmaCond) bool {
	var hay string
	switch c.Field {
	case "message":
		hay = e.Lower
	case "user":
		hay = e.User
	case "ip":
		hay = e.IP
	case "path":
		hay = e.Path
	case "status":
		hay = e.Status
	case "command":
		hay = e.Command
	default:
		return false
	}
	needle := strings.ToLower(c.Value)
	if c.Match == "prefix" {
		return strings.HasPrefix(hay, needle)
	}
	return strings.Contains(hay, needle)
}

// sigmaRuleConditionsMet evaluasi selections subset Sigma: antar-selection
// OR, kondisi dalam satu selection AND.
func sigmaRuleConditionsMet(e sigmaEvent, sels []sigmaSelection) bool {
	if len(sels) == 0 {
		return false
	}
	for _, sel := range sels {
		ok := true
		for _, c := range sel {
			if !sigmaCondMet(e, c) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// newSigmaStates state kosong untuk satu pass evaluasi. Diekstrak supaya
// detection_payloads mengevaluasi sampel lewat mesin yang PERSIS sama
// dengan sigma_check (satu sumber kebenaran).
func newSigmaStates() []sigmaRuleState {
	states := make([]sigmaRuleState, len(sigmaRules))
	for i := range states {
		states[i].subjects = map[string]*sigmaAggSubject{}
	}
	return states
}

// sigmaApplyEvent menguji satu baris terhadap SEMUA rule (urutan deklarasi
// tetap — determinisme). Sampel ter-append berurutan baris → first-N by
// line number tanpa sort tambahan.
func sigmaApplyEvent(states []sigmaRuleState, line string) {
	e := parseSigmaEvent(line)
	for ri := range sigmaRules {
		r := &sigmaRules[ri]
		if !sigmaLogsourceMatch(r.Logsource, e.Source) {
			continue
		}
		if !sigmaRuleConditionsMet(e, r.Selections) {
			continue
		}
		st := &states[ri]
		switch r.Aggregation {
		case sigmaAggBruteforce, sigmaAggScan404:
			key := e.User
			if r.Aggregation == sigmaAggScan404 {
				key = e.IP
			}
			if key == "" {
				key = "(unknown)"
			}
			sub := st.subjects[key]
			if sub == nil {
				sub = &sigmaAggSubject{}
				st.subjects[key] = sub
			}
			sub.count++
			if len(sub.samples) < SigmaMaxSamplesPerRule {
				sub.samples = append(sub.samples, e.Line)
			}
		default:
			st.hits++
			if len(st.samples) < SigmaMaxSamplesPerRule {
				st.samples = append(st.samples, e.Line)
			}
		}
	}
}

// finalizeSigmaMatches mengubah state akumulasi menjadi daftar match
// (urutan = urutan deklarasi rule) + total hit. Rule agregasi: subjek yang
// lewat ambang jadi hit; key terurut sort.Strings — deterministik walau
// sumbernya map.
func finalizeSigmaMatches(states []sigmaRuleState) ([]sigmaMatch, int64) {
	matches := make([]sigmaMatch, 0, len(sigmaRules))
	var hitsTotal int64
	for ri := range sigmaRules {
		r := &sigmaRules[ri]
		st := &states[ri]
		m := sigmaMatch{ID: r.ID, Title: r.Title, Level: r.Level, Logsource: r.Logsource}
		if r.Aggregation != "" {
			threshold := sigmaBruteForceThreshold
			if r.Aggregation == sigmaAggScan404 {
				threshold = sigmaWebScanThreshold
			}
			// Map hanya untuk KOLEKSI key; urutan output ditentukan
			// sort.Strings (total order) — deterministik.
			keys := make([]string, 0, len(st.subjects))
			for k, sub := range st.subjects {
				if sub.count >= threshold {
					keys = append(keys, k)
				}
			}
			sort.Strings(keys)
			m.Hits = int64(len(keys))
			for i, k := range keys {
				if i >= SigmaMaxSubjects {
					m.Subjects = append(m.Subjects, fmt.Sprintf("… (+%d more)", len(keys)-SigmaMaxSubjects))
					break
				}
				m.Subjects = append(m.Subjects, fmt.Sprintf("%s (%d)", k, st.subjects[k].count))
			}
			// Sampel rule agregasi: baris pertama tiap subjek terurut
			// nama, digabung sampai kuota.
			for _, k := range keys {
				for _, s := range st.subjects[k].samples {
					if len(m.Samples) >= SigmaMaxSamplesPerRule {
						break
					}
					m.Samples = append(m.Samples, s)
				}
				if len(m.Samples) >= SigmaMaxSamplesPerRule {
					break
				}
			}
		} else {
			m.Hits = int64(st.hits)
			m.Samples = st.samples
		}
		if m.Hits > 0 {
			matches = append(matches, m)
			hitsTotal += m.Hits
		}
	}
	return matches, hitsTotal
}
