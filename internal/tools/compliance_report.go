package tools

// compliance_report — ringkasan temuan + status mitigasi seluruh task
// dalam percakapan (M-D, PLAN/10 §2.3). "Joins purple": menggabungkan
// status deteksi (dari user) dengan hasil tool per kategori domain.
//
// Utility (sync): data datang dari gateway (Extra["results"]), laporan
// ditulis ke <workspace>/Reports/ (utility tidak punya workdir task —
// dan memang bukan task: agregasi laporan, bukan manajemen task).
// Menghasilkan compliance.json + compliance.html (artifact kind "report"
// yang didefinisikan M-A — di sini ke filenya, bukan ke DB).

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"agent1337/internal/registry"
)

// catSummary agregasi temuan satu kategori domain.
type catSummary struct {
	Category    string   `json:"category"`
	Tasks       int      `json:"tasks"`
	Pass        int64    `json:"pass"`
	Fail        int64    `json:"fail"`
	Warn        int64    `json:"warn"`
	Detected    int      `json:"detected"`
	Rated       int      `json:"rated"`
	TopFindings []string `json:"topFindings,omitempty"`
}

// ComplianceReport membuat tool `compliance_report`.
func ComplianceReport() *registry.Tool {
	return &registry.Tool{
		Name:        "compliance_report",
		Version:     "1.0.0",
		Category:    "hardening",
		Kind:        registry.KindUtility,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNone,
		Description: "Aggregate every task in this conversation into a findings + mitigation-status summary (JSON + self-contained HTML written to the workspace Reports dir): per-domain findings, hardening pass/fail counts, and detection coverage. Call it at the end of an engagement.",
		Params:      []registry.Param{},
		Run:         runComplianceReport,
	}
}

func runComplianceReport(_ context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	results := conversationResults(in)
	if len(results) == 0 {
		return registry.Output{Summary: registry.SummarySpec{
			Tool:  "compliance_report",
			Notes: []string{"belum ada task dalam percakapan ini — jalankan tool dulu, lalu panggil compliance_report"},
		}}, nil
	}
	wsPath, _ := in.Extra["workspace_path"].(string)
	if wsPath == "" {
		return registry.Output{}, fmt.Errorf("workspace tidak tersedia")
	}
	ev.Log("info", fmt.Sprintf("mengagregasi %d task", len(results)))

	// Agregasi per kategori.
	byCat := map[string]*catSummary{}
	order := []string{}
	for _, r := range results {
		cat := r.Category
		if cat == "" {
			cat = "other"
		}
		cs, ok := byCat[cat]
		if !ok {
			cs = &catSummary{Category: cat}
			byCat[cat] = cs
			order = append(order, cat)
		}
		cs.Tasks++
		cs.Pass += r.Counters["pass"]
		cs.Fail += r.Counters["fail"]
		cs.Warn += r.Counters["warn"]
		switch r.Detection {
		case "detected", "not_detected", "unknown":
			cs.Rated++
		}
		if r.Detection == "detected" {
			cs.Detected++
		}
		if f, ok := r.Counters["candidates_total"]; ok && f > 0 {
			cs.TopFindings = append(cs.TopFindings, fmt.Sprintf("%s: %d kandidat web", r.TaskID, f))
		}
		if f, ok := r.Counters["cracked"]; ok && f > 0 {
			cs.TopFindings = append(cs.TopFindings, fmt.Sprintf("%s: %d password ter-crack", r.TaskID, f))
		}
		if f, ok := r.Counters["candidates"]; ok && f > 0 {
			cs.TopFindings = append(cs.TopFindings, fmt.Sprintf("%s: %d kandidat CVE", r.TaskID, f))
		}
		if f, ok := r.Counters["weak_algorithms_total"]; ok && f > 0 {
			cs.TopFindings = append(cs.TopFindings, fmt.Sprintf("%s: %d algoritma SSH lemah", r.TaskID, f))
		}
	}
	sort.Slice(order, func(i, j int) bool { return byCat[order[i]].Tasks > byCat[order[j]].Tasks })
	cats := make([]*catSummary, 0, len(order))
	for _, c := range order {
		cats = append(cats, byCat[c])
	}

	// Deteksi keseluruhan.
	rated, detected := 0, 0
	for _, r := range results {
		switch r.Detection {
		case "detected", "not_detected", "unknown":
			rated++
		}
		if r.Detection == "detected" {
			detected++
		}
	}

	report := map[string]any{
		"generatedAt": time.Now().UTC().Format(time.RFC3339),
		"tasks":       len(results),
		"coverage":    fmt.Sprintf("%d/%d rated, %d detected", rated, len(results), detected),
		"categories":  cats,
	}

	// Tulis ke workspace/Reports/.
	dir := filepath.Join(wsPath, "Reports")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return registry.Output{}, fmt.Errorf("buat dir Reports: %w", err)
	}
	stamp := time.Now().Format("20060102-150405")
	jsonPath := filepath.Join(dir, "compliance-"+stamp+".json")
	if b, err := json.MarshalIndent(report, "", "  "); err == nil {
		if err := os.WriteFile(jsonPath, append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}
	htmlPath := filepath.Join(dir, "compliance-"+stamp+".html")
	if err := os.WriteFile(htmlPath, []byte(renderComplianceHTML(report, cats, rated, len(results), detected)), 0o644); err != nil {
		return registry.Output{}, err
	}

	ev.Progress(1, 1)
	// Counter lewat emitter: finalize menimpa Summary.Counters dengan snapshot
	// emitter (taskmgr), jadi nilai Summary saja hilang di produksi.
	ev.Counter("tasks", int64(len(results)))
	ev.Counter("rated", int64(rated))
	ev.Counter("detected", int64(detected))
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool:   "compliance_report",
			Status: "ok",
			Counters: map[string]int64{
				"tasks": int64(len(results)), "rated": int64(rated), "detected": int64(detected),
			},
			Samples: []string{
				"JSON: " + jsonPath,
				"HTML: " + htmlPath,
			},
			Notes: []string{
				fmt.Sprintf("coverage deteksi: %d/%d rated, %d detected — lengkapi rating task di UI untuk skor penuh", rated, len(results), detected),
				"ringkasan per kategori domain di atas; file JSON + HTML di workspace untuk deliverable",
			},
		},
	}, nil
}

// renderComplianceHTML laporan HTML self-contained ringkas.
func renderComplianceHTML(report map[string]any, cats []*catSummary, rated, total, detected int) string {
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><title>Compliance report</title>`)
	b.WriteString(`<style>body{font-family:-apple-system,Segoe UI,Arial,sans-serif;max-width:860px;margin:0 auto;padding:24px;color:#1a2430;background:#f7f8f9}
table{border-collapse:collapse;width:100%;font-size:13px;background:#fff;border-radius:8px}th,td{text-align:left;padding:6px 10px;border-bottom:1px solid #e3e7ea}th{background:#f1f3f5}
.pill{padding:1px 8px;border-radius:6px;font-size:11px;font-weight:600}.ok{background:#d8efdf;color:#227a41}.miss{background:#f7dcd8;color:#a83a30}.warn{background:#f7ecd4;color:#8a6a1f}
h1{font-size:20px}h2{font-size:14px;color:#52616f;text-transform:uppercase}</style></head><body>`)
	b.WriteString(`<h1>Compliance & mitigation status</h1>`)
	b.WriteString(`<p>Coverage: <strong>` + fmt.Sprint(rated) + `/` + fmt.Sprint(total) + `</strong> rated · <strong>` + fmt.Sprint(detected) + `</strong> detected</p>`)
	b.WriteString(`<table><thead><tr><th>Domain</th><th>Tasks</th><th>Pass</th><th>Fail</th><th>Warn</th><th>Detected</th><th>Top findings</th></tr></thead><tbody>`)
	for _, c := range cats {
		find := "—"
		if len(c.TopFindings) > 0 {
			// Escape per temuan, lalu gabung dengan <br>. Meng-escape hasil
			// gabungan ikut meng-escape pemisahnya, sehingga sel berisi teks
			// "&lt;br&gt;" alih-alih baris baru.
			escaped := make([]string, 0, len(c.TopFindings))
			for _, f := range c.TopFindings {
				escaped = append(escaped, html.EscapeString(f))
			}
			find = strings.Join(escaped, "<br>")
		}
		fmt.Fprintf(&b, `<tr><td>%s</td><td>%d</td><td><span class="pill ok">%d</span></td><td><span class="pill miss">%d</span></td><td><span class="pill warn">%d</span></td><td>%d/%d</td><td>%s</td></tr>`,
			html.EscapeString(c.Category), c.Tasks, c.Pass, c.Fail, c.Warn, c.Detected, c.Rated, find)
	}
	b.WriteString(`</tbody></table>`)
	b.WriteString(`<p style="color:#8a97a4;font-size:12px">Generated by Agent1337 compliance_report · ` + html.EscapeString(fmt.Sprint(report["generatedAt"])) + `</p>`)
	b.WriteString(`</body></html>`)
	return b.String()
}
