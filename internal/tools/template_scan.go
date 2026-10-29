package tools

// template_scan (ticket #69): scanner wrapper di atas template engine
// nuclei — wave bug bounty's core slice. Binary wrapper pattern
// (DESIGN/TOOLS.md §7) + kelas offensive (ADR 0001) + ScopeOmit.
//
// Kontrak khusus tool ini:
//   - target DI LUAR scope program dibuang gateway sebelum eksekusi
//     (ScopeOmit); daftar buangannya sampai lewat Extra "scope_omitted"
//     dan muncul di Notes ringkasan — blast radius scan selalu jelas.
//   - setiap match nuclei menjadi TEMUAN (finding) ber-VRT via closure
//     "finding_save" — operator menerima ledger yang siap ditriase,
//     bukan daftar teks; statusnya otomatis (belum diverifikasi manual).
//   - baris hasil berstate "confirmed" agar bisa dirantai task:<id> ke
//     tool verifikasi lanjutan (sql_inject, dst.).

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"agent1337/internal/nativefirst"
	"agent1337/internal/registry"
)

// TemplateScan mengembalikan definisi tool `template_scan`.
func TemplateScan() *registry.Tool {
	// Wrapper pola §7: shell langsung ke nuclei diarahkan ke sini.
	nativefirst.Register("template_scan", "template-driven vuln scan (nuclei)", "nuclei")

	return &registry.Tool{
		Name:       "template_scan",
		Version:    "0.1.0",
		Category:   "web",
		Kind:       registry.KindScanner,
		RiskLevel:  registry.RiskHigh,
		Offensive:  true, // kelas offensive (ADR 0001): wajib scope + approval
		ScopeOmit:  true, // target di luar scope dibuang, bukan menolak panggilan
		Binaries:   []string{"nuclei"},
		MaxTargets: 256,
		InputKind:  registry.InputNetwork,
		// Baris match rantai-able ke tool verifikasi lanjutan.
		ChainStates: []string{"confirmed"},
		Description: "Run curated vulnerability templates (nuclei) against in-scope web targets: known CVEs, exposures, default logins, misconfigurations, takeovers. Every match is confirmed with a proof string and auto-filed as a project finding with VRT mapping where the taxonomy covers it. Offensive-class: requires the project's loaded program scope and approval; out-of-scope targets are DROPPED before the run (omissions listed in the summary). Chain http_probe/web_fuzz results via task:<id>.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "Web hosts/URLs to scan — chain prior recon via task:<id> (out-of-scope targets are dropped automatically)"},
			{Name: "templates", Type: registry.ParamString,
				Default:     defaultTemplates,
				Description: "Comma-separated nuclei template ids/dirs (default: the curated set)"},
			{Name: "severity_min", Type: registry.ParamEnum,
				Enum:        []string{"any", "low", "medium", "high", "critical"},
				Default:     "any",
				Description: "Minimum severity to include (maps to nuclei -severity)"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(25), Min: i64(1), Max: i64(100),
				Description: "Parallel templates per target"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(180000), Min: i64(5000), Max: i64(900000),
				Description: "Kill the whole process tree after this many milliseconds"},
		},
		Run: runTemplateScan,
	}
}

// templateVRT memetakan tag/template-id nuclei ke id VRT (dot path).
// Entri yang tidak dikenal korpus dibuang saat init — peta ini tidak
// pernah menghasilkan vrt_id yang ditolak finding_save.
var templateVRT = map[string]string{
	"sql-i":                 "server_side_injection.sql_injection",
	"sql-injection":         "server_side_injection.sql_injection",
	"sqli":                  "server_side_injection.sql_injection",
	"ssti":                  "server_side_injection.ssti.custom",
	"ssrf":                  "server_security_misconfiguration.server_side_request_forgery_ssrf",
	"lfi":                   "server_side_injection.file_inclusion.local",
	"local-file-inclusion":  "server_side_injection.file_inclusion.local",
	"path-traversal":        "server_security_misconfiguration.path_traversal",
	"rce":                   "server_side_injection.remote_code_execution_rce",
	"remote-code-execution": "server_side_injection.remote_code_execution_rce",
	"xss":                   "cross_site_scripting_xss.reflected",
	"stored-xss":            "cross_site_scripting_xss.stored",
	"default-login":         "server_security_misconfiguration.using_default_credentials",
	"default-credentials":   "server_security_misconfiguration.using_default_credentials",
	"takeover":              "server_security_misconfiguration.misconfigured_dns.subdomain_takeover",
	"subdomain-takeover":    "server_security_misconfiguration.misconfigured_dns.subdomain_takeover",
	"graphql":               "sensitive_data_exposure.graphql_introspection_enabled",
	"exposure":              "sensitive_data_exposure.disclosure_of_secrets.for_publicly_accessible_asset",
	"token":                 "sensitive_data_exposure.disclosure_of_secrets.for_publicly_accessible_asset",
}

// mapTemplateVRT mencari id VRT dari tag match, lalu dari template-id.
// Kosong = korpus tidak menutupi — vrt_id dibiarkan kosong (saran VRT
// tetap mengalir lewat source_tool di panel Findings). Fallback
// template-id memakai urutan deterministik (tag terpanjang/spesifik
// dulu) — iterasi map Go diacak, dan "stored-xss-panel" harus selalu
// map ke stored, bukan bergantung keberuntungan.
func mapTemplateVRT(tags []string, templateID string) string {
	for _, tag := range tags {
		tag = strings.ToLower(strings.TrimSpace(tag))
		if id, ok := templateVRT[tag]; ok {
			return id
		}
	}
	keys := make([]string, 0, len(templateVRT))
	for tag := range templateVRT {
		keys = append(keys, tag)
	}
	sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	low := strings.ToLower(templateID)
	for _, tag := range keys {
		if strings.Contains(low, tag) {
			return templateVRT[tag]
		}
	}
	return ""
}

// nucleiResult adalah baris JSON output `nuclei -json` yang relevan.
// Response body SENGAJA tidak di-parse: itu data tak berbatas.
type nucleiResult struct {
	Host       string `json:"host"`
	URL        string `json:"url,omitempty"`
	TemplateID string `json:"template-id"`
	Info       struct {
		Name     string   `json:"name"`
		Severity string   `json:"severity"`
		Tags     []string `json:"tags"`
	} `json:"info"`
	MatcherStatus    *bool    `json:"matcher-status"`
	MatcherName      string   `json:"matcher-name,omitempty"`
	Type             string   `json:"type,omitempty"`
	CURL             string   `json:"curl,omitempty"`
	ExtractedResults []string `json:"extracted-results,omitempty"`
}

// defaultTemplates adalah kurasi bawaan — satu sumber untuk Default
// manifest dan fallback Run, supaya tidak ada dua daftar yang menyimpang.
const defaultTemplates = "cves,exposures,default-logins,misconfiguration,takeovers"

// severityRank urutan keparahan untuk filter severity_min.
var severityRank = map[string]int{"info": 0, "low": 1, "medium": 2, "high": 3, "critical": 4}

// severitySet menerjemahkan severity_min menjadi nilai -severity nuclei.
func severitySet(min string) string {
	rank, ok := severityRank[min]
	if !ok || rank == 0 {
		return ""
	}
	var keep []string
	for _, s := range []string{"low", "medium", "high", "critical"} {
		if severityRank[s] >= rank {
			keep = append(keep, s)
		}
	}
	return strings.Join(keep, ",")
}

func runTemplateScan(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	omitted, _ := in.Extra["scope_omitted"].([]string)
	targets, _ := in.Params["targets"].([]string)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("tidak ada target — semua mungkin sudah dibuang scope guard")
	}

	// Daftar target: satu per baris, artifact + input -l nuclei.
	listPath := filepath.Join(in.Workdir, "targets.txt")
	if err := os.WriteFile(listPath, []byte(strings.Join(targets, "\n")+"\n"), 0o644); err != nil {
		return registry.Output{}, err
	}

	args := []string{"-l", listPath, "-json", "-silent", "-nc"}
	if sev := severitySet(strParam(in.Params, "severity_min", "any")); sev != "" {
		args = append(args, "-severity", sev)
	}
	tmpl := strings.TrimSpace(strParam(in.Params, "templates", ""))
	if tmpl == "" {
		tmpl = defaultTemplates
	}
	for _, t := range strings.Split(tmpl, ",") {
		if t = strings.TrimSpace(t); t != "" {
			args = append(args, "-t", t)
		}
	}
	if c, ok := in.Params["concurrency"].(int64); ok {
		args = append(args, "-c", fmt.Sprint(c))
	}

	save, _ := in.Extra["finding_save"].(registry.FindingSaveFunc)
	fileDedup := map[string]bool{}
	matches := 0
	fileD := 0
	var samples []string
	var raw strings.Builder

	// timeout_ms adalah anggaran SELURUH proses (deskripsi param):
	// CommandContext membunuh binary saat deadline habis, bukan sekadar
	// per-request timeout engine.
	timeoutMS := int64(180000)
	if t, ok := in.Params["timeout_ms"].(int64); ok {
		timeoutMS = t
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMS)*time.Millisecond)
	defer cancel()
	_, runErr := RunWrapped(runCtx, ev, in.Workdir, "nuclei", args, func(line string) (registry.Row, bool) {
		raw.WriteString(line + "\n")
		var nr nucleiResult
		if err := json.Unmarshal([]byte(line), &nr); err != nil {
			return registry.Row{}, false // baris non-JSON (banner, progress)
		}
		if nr.MatcherStatus != nil && !*nr.MatcherStatus {
			return registry.Row{}, false // template jalan tapi tidak match
		}
		if nr.TemplateID == "" {
			return registry.Row{}, false
		}
		matches++
		sev := strings.ToLower(nr.Info.Severity)
		if _, ok := severityRank[sev]; !ok {
			sev = "info"
		}
		proof := sanitizeDetail(nr.CURL)
		if proof == "" && len(nr.ExtractedResults) > 0 {
			proof = sanitizeDetail(nr.ExtractedResults[0])
		}
		if proof == "" {
			proof = sanitizeDetail(nr.MatcherName)
		}
		vrtID := mapTemplateVRT(nr.Info.Tags, nr.TemplateID)
		target := nr.URL
		if target == "" {
			target = nr.Host
		}
		ev.Row(registry.Row{
			Target: target,
			State:  "confirmed",
			Detail: sanitizeDetail(nr.TemplateID + " " + nr.Info.Name + " (" + sev + ")"),
			Extra: extraJSON(map[string]any{
				"template_id": nr.TemplateID, "severity": sev,
				"vrt_id": vrtID, "proof": proof,
			}),
		})
		if len(samples) < 20 {
			samples = append(samples, sanitizeDetail(target+" — "+nr.TemplateID+" ("+sev+")"))
		}
		// Temuan otomatis: satu per (template, target) per run — duplikat
		// match pada aset yang sama tidak menggandakan ledger.
		key := nr.TemplateID + "|" + target
		if save != nil && !fileDedup[key] {
			fileDedup[key] = true
			draft := registry.FindingDraft{
				Title:      sanitizeDetail("[" + nr.TemplateID + "] " + nr.Info.Name),
				Severity:   sev,
				VRTID:      vrtID,
				Asset:      sanitizeDetail(target),
				BodyMD:     templateScanBody(nr, proof),
				Evidence:   []string{"task:" + in.TaskID},
				SourceTool: "template_scan",
			}
			if _, err := save(draft); err == nil {
				fileD++
			} else {
				ev.Log("warn", "finding gagal disimpan: "+err.Error())
			}
		}
		return registry.Row{}, false // Row sudah dikirim manual di atas
	})

	// Artifact JSONL mentah (tanpa response body — hanya baris yang
	// diterima parse) untuk audit + re-test.
	rawPath := filepath.Join(in.Workdir, "template-scan.jsonl")
	_ = os.WriteFile(rawPath, []byte(raw.String()), 0o644)

	if runErr != nil {
		return registry.Output{}, runErr
	}

	// Counter via emitter — TaskSummary membaca counter dari DB, bukan
	// dari SummarySpec; yang tidak di-emit tidak pernah sampai UI/model.
	ev.Counter("targets", int64(len(targets)))
	ev.Counter("matches", int64(matches))
	ev.Counter("findings", int64(fileD))
	ev.Counter("omitted", int64(len(omitted)))

	notes := []string{
		fmt.Sprintf("template scan selesai: %d match, %d finding diauto-file", matches, fileD),
	}
	if len(omitted) > 0 {
		show := omitted
		if len(show) > 3 {
			show = show[:3]
		}
		more := ""
		if len(omitted) > 3 {
			more = ", …"
		}
		notes = append(notes, fmt.Sprintf("%d target di luar scope program DIBUANG sebelum scan: %s%s",
			len(omitted), strings.Join(show, ", "), more))
	}
	if save == nil {
		notes = append(notes, "closure finding tidak tersedia — match TIDAK diauto-file; jalankan ulang dari percakapan proyek atau file manual lewat finding_create")
	}
	if in.Extra == nil {
		// Extra task tidak pernah dipersist — task kelas yang disetujui
		// SETELAH restart app jalan tanpa daftar omitted. Jangan biarkan
		// summary diam-diam mengaku blast radius lengkap.
		notes = append(notes, "daftar target terbuang guard tidak tersedia (task dijalankan tanpa konteks parkir) — blast radius mungkin tidak tercatat")
	}
	artifacts := []registry.ArtifactRef{
		{Name: "targets.txt", Kind: "text", Entries: int64(len(targets))},
	}
	if raw.Len() > 0 {
		artifacts = append(artifacts, registry.ArtifactRef{Name: "template-scan.jsonl", Kind: "jsonl"})
	}
	return registry.Output{Summary: registry.SummarySpec{
		Tool:   "template_scan",
		Status: "ok",
		Counters: map[string]int64{
			"targets": int64(len(targets)), "matches": int64(matches),
			"findings": int64(fileD), "omitted": int64(len(omitted)),
		},
		Samples: samples,
		Notes:   notes,
	}, Artifacts: artifacts}, nil
}

// templateScanBody merakit body markdown temuan otomatis: apa, di mana,
// bukti, dan pengingat bahwa ini UNTUK DIVERIFIKASI — template match
// bukan kepastian, operator yang memutuskan lapornya.
func templateScanBody(nr nucleiResult, proof string) string {
	var b strings.Builder
	b.WriteString("**Template scan match — auto-filed, belum diverifikasi manual.**\n\n")
	fmt.Fprintf(&b, "- Template: `%s` (%s)\n", sanitizeDetail(nr.TemplateID), sanitizeDetail(nr.Info.Name))
	target := nr.URL
	if target == "" {
		target = nr.Host
	}
	fmt.Fprintf(&b, "- Target: %s\n", target)
	fmt.Fprintf(&b, "- Severity (nuclei): %s\n", strings.ToLower(nr.Info.Severity))
	if len(nr.Info.Tags) > 0 {
		fmt.Fprintf(&b, "- Tags: %s\n", sanitizeDetail(strings.Join(nr.Info.Tags, ", ")))
	}
	b.WriteString("\n## Proof\n\n")
	if proof != "" {
		b.WriteString("```\n" + proof + "\n```\n")
	} else {
		b.WriteString("_Match tanpa proof string dari engine — verifikasi manual dulu._\n")
	}
	b.WriteString("\nVerifikasi manual sebelum melapor; sesuaikan severity dan vrt_id bila perlu.\n")
	return b.String()
}
