package store

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// EngagementSummary adalah agregat seluruh task dalam satu percakapan:
// apa yang sudah disentuh, apa yang terbuka, dan berapa temuan per severity.
//
// Sumbernya task_results, bukan counter per task. Counter adalah angka milik
// satu run — dua kali port_scan pada host yang sama akan menghitung port yang
// sama dua kali. Dengan membaca baris hasil, "3 host / 12 port terbuka" tetap
// benar berapa kali pun target itu dipindai.
type EngagementSummary struct {
	Tasks      int                `json:"tasks"`
	Failed     int                `json:"failed"`
	Running    int                `json:"running"`
	Targets    int                `json:"targets"`
	OpenPorts  int                `json:"openPorts"`
	Rows       int                `json:"rows"`
	Findings   int                `json:"findings"`
	Severity   map[string]int     `json:"severity"`
	TopTargets []EngagementTarget `json:"topTargets"`
	FirstAt    int64              `json:"firstAt"`
	LastAt     int64              `json:"lastAt"`
}

// EngagementTarget satu target beserta apa yang ditemukan padanya.
type EngagementTarget struct {
	Target   string `json:"target"`
	Open     int    `json:"open"`
	Findings int    `json:"findings"`
}

// engagementTopN membatasi daftar target. Tujuannya bukan paging: tile ini
// ringkasan, dan daftar panjang di sidebar hanya mendorong task list turun.
const engagementTopN = 5

// engagementRow adalah kolom task_results yang ikut dihitung.
type engagementRow struct {
	target string
	port   int64
	state  string
	extra  string
}

// engagementAcc mengumpulkan baris satu per satu supaya query tidak perlu
// menampung seluruh hasil percakapan di memori lebih lama dari satu baris.
type engagementAcc struct {
	summary   EngagementSummary
	targets   map[string]*EngagementTarget
	openPorts map[string]struct{}
}

func newEngagementAcc() *engagementAcc {
	return &engagementAcc{
		summary:   EngagementSummary{Severity: map[string]int{}},
		targets:   map[string]*EngagementTarget{},
		openPorts: map[string]struct{}{},
	}
}

func (a *engagementAcc) add(r engagementRow) {
	target := strings.TrimSpace(r.target)
	if target == "" {
		// Baris tanpa target tidak bisa diatribusikan ke host mana pun;
		// menghitungnya di "targets" akan membuat angkanya tidak bisa
		// dicocokkan dengan daftar di bawahnya.
		return
	}
	a.summary.Rows++

	t := a.targets[target]
	if t == nil {
		t = &EngagementTarget{Target: target}
		a.targets[target] = t
		a.summary.Targets++
	}

	if r.port > 0 && r.state == "open" {
		// Port yang sama dari dua run berbeda tetap satu port terbuka.
		key := target + "\x00" + strconv.FormatInt(r.port, 10)
		if _, seen := a.openPorts[key]; !seen {
			a.openPorts[key] = struct{}{}
			a.summary.OpenPorts++
			t.Open++
		}
	}

	if sev := extraSeverity(r.extra); sev != "" {
		a.summary.Severity[sev]++
		a.summary.Findings++
		t.Findings++
	}
}

// finish menyusun daftar target teratas. Target tanpa port terbuka dan tanpa
// temuan tidak ditampilkan: ia hanya "sudah dicoba", bukan hasil.
func (a *engagementAcc) finish() EngagementSummary {
	out := a.summary
	if out.Severity == nil {
		out.Severity = map[string]int{}
	}
	ranked := make([]EngagementTarget, 0, len(a.targets))
	for _, t := range a.targets {
		if t.Open == 0 && t.Findings == 0 {
			continue
		}
		ranked = append(ranked, *t)
	}
	// Terbanyak dulu; seri diurutkan per nama supaya urutan tidak berubah
	// antar-refresh (map Go tidak stabil).
	sort.Slice(ranked, func(i, j int) bool {
		wi, wj := ranked[i].Open+ranked[i].Findings, ranked[j].Open+ranked[j].Findings
		if wi != wj {
			return wi > wj
		}
		return ranked[i].Target < ranked[j].Target
	})
	if len(ranked) > engagementTopN {
		ranked = ranked[:engagementTopN]
	}
	out.TopTargets = ranked
	return out
}

// SeverityLevels adalah tingkat severity yang diakui, dari paling berat.
// Dipakai histogram laporan supaya urutannya sama dengan tile engagement
// di UI (frontend/src/lib/engagement.ts SEVERITY_ORDER).
var SeverityLevels = []string{"critical", "high", "medium", "low"}

// SeverityOfExtra mengembalikan tingkat severity dari payload tool, atau
// string kosong kalau payload tidak membawa rating yang masuk skala.
// Diekspor supaya jalur laporan yang membaca baris di memori memakai
// pemetaan yang sama dengan agregat di SQL.
func SeverityOfExtra(raw string) string { return extraSeverity(raw) }

// extraSeverity mengambil severity dari payload tool. Hanya dua kunci tingkat
// atas yang dipakai: `severity` (osv_query, vuln_fingerprint,
// credential_exposed) dan `cvss_severity` (cve_lookup). Payload yang bukan
// JSON diabaikan — kolom ini diisi tool dan tidak boleh membuat agregat gagal.
func extraSeverity(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(raw), &obj); err != nil {
		return ""
	}
	for _, key := range []string{"severity", "cvss_severity"} {
		s, ok := obj[key].(string)
		if !ok {
			continue
		}
		if n := normalizeEngagementSeverity(s); n != "" {
			return n
		}
	}
	return ""
}

// normalizeEngagementSeverity memetakan label severity bebas ke empat tingkat
// yang dipakai UI. Label lain ("unknown", "info") sengaja tidak dihitung:
// memasukkannya ke histogram akan membuat "temuan" berarti "ada baris".
func normalizeEngagementSeverity(s string) string {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "CRITICAL":
		return "critical"
	case "HIGH", "IMPORTANT":
		return "high"
	case "MEDIUM", "MODERATE":
		return "medium"
	case "LOW", "MINOR":
		return "low"
	}
	return ""
}

// EngagementSummary menghitung agregat hasil seluruh task milik satu
// percakapan. Read-only: tidak menyentuh workspace, tool, maupun gateway.
func (d *DB) EngagementSummary(ctx context.Context, conversationID string) (EngagementSummary, error) {
	if conversationID == "" {
		// Tanpa filter ini query akan membaca seluruh tabel hasil; lebih
		// baik menolak daripada diam-diam mengembalikan angka global yang
		// terlihat seperti angka percakapan.
		return EngagementSummary{}, fmt.Errorf("store: engagement summary butuh conversation id")
	}

	acc := newEngagementAcc()

	var tasks, failed, running, firstAt, lastAt int64
	err := d.QueryRowContext(ctx, `
		SELECT COUNT(*),
		       COALESCE(SUM(CASE WHEN status IN ('failed','completed_with_errors') THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN status IN ('queued','running','canceling','paused') THEN 1 ELSE 0 END), 0),
		       COALESCE(MIN(created_at), 0),
		       COALESCE(MAX(COALESCE(finished_at, started_at, created_at)), 0)
		FROM tasks WHERE conversation_id = ?`, conversationID).
		Scan(&tasks, &failed, &running, &firstAt, &lastAt)
	if err != nil {
		return EngagementSummary{}, fmt.Errorf("store: engagement task stats: %w", err)
	}
	acc.summary.Tasks = int(tasks)
	acc.summary.Failed = int(failed)
	acc.summary.Running = int(running)
	acc.summary.FirstAt = firstAt
	acc.summary.LastAt = lastAt

	rows, err := d.QueryContext(ctx, `
		SELECT r.target, COALESCE(r.port, 0), r.state, COALESCE(r.extra, '')
		FROM task_results r
		JOIN tasks t ON t.id = r.task_id
		WHERE t.conversation_id = ?`, conversationID)
	if err != nil {
		return EngagementSummary{}, fmt.Errorf("store: engagement rows: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var r engagementRow
		if err := rows.Scan(&r.target, &r.port, &r.state, &r.extra); err != nil {
			return EngagementSummary{}, err
		}
		acc.add(r)
	}
	if err := rows.Err(); err != nil {
		return EngagementSummary{}, err
	}
	return acc.finish(), nil
}
