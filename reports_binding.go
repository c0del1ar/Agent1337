package main

// reports_binding.go — riwayat + perbandingan report proyek, ekspor
// task/percakapan/proyek ke HTML, ekspor STIX, dan ekspor audit JSONL.
// Semua path open berasal dari DB (hasil export), bukan path bebas dari
// frontend; binding memvalidasi kepemilikan proyek/report lebih dulu.

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agent1337/internal/audit"
	"agent1337/internal/registry"
	"agent1337/internal/report"
	"agent1337/internal/stix"
	"agent1337/internal/store"
)

// ReportListItem adalah satu baris riwayat report untuk UI.
type ReportListItem struct {
	ID        string `json:"id"`
	ProjectID string `json:"projectId"`
	Path      string `json:"path"`
	File      string `json:"file"`
	CreatedAt int64  `json:"createdAt"`
	TaskCount int    `json:"taskCount"`
}

// ProjectReports mengembalikan riwayat report satu proyek, terbaru
// dulu. Proyek fiktif ditolak (bukan sekadar list kosong) supaya UI
// tidak diam-diam menampilkan "belum ada report" untuk ID salah.
func (a *App) ProjectReports(projectID string) ([]ReportListItem, error) {
	if _, err := a.workspaceEntry(projectID); err != nil {
		return nil, err
	}
	rows, err := a.db.ListReportsByProject(a.ctx, projectID, 200)
	if err != nil {
		return nil, err
	}
	out := make([]ReportListItem, 0, len(rows))
	for _, r := range rows {
		out = append(out, ReportListItem{
			ID:        r.ID,
			ProjectID: r.ProjectID,
			Path:      r.Path,
			File:      filepath.Base(r.Path),
			CreatedAt: r.CreatedAt,
			TaskCount: r.TaskCount,
		})
	}
	return out, nil
}

// ProjectCompareReports membandingkan dua report proyek: teknik baru
// dan hilang, transisi deteksi, task baru/hilang, delta counter, dan
// delta state baris hasil. Kedua report harus milik proyek yang sama.
func (a *App) ProjectCompareReports(projectID, fromID, toID string) (report.Comparison, error) {
	if _, err := a.workspaceEntry(projectID); err != nil {
		return report.Comparison{}, err
	}
	from, err := a.reportForProject(projectID, fromID)
	if err != nil {
		return report.Comparison{}, err
	}
	to, err := a.reportForProject(projectID, toID)
	if err != nil {
		return report.Comparison{}, err
	}
	fromSnap, err := report.ParseSnapshot(from.CoverageJSON)
	if err != nil {
		return report.Comparison{}, fmt.Errorf("report %s: %w", fromID, err)
	}
	toSnap, err := report.ParseSnapshot(to.CoverageJSON)
	if err != nil {
		return report.Comparison{}, fmt.Errorf("report %s: %w", toID, err)
	}
	return report.CompareSnapshots(fromSnap, toSnap,
		reportMeta(from), reportMeta(to)), nil
}

// ProjectReportOpen membuka file report dari riwayat di aplikasi
// default. File yang sudah dihapus dari disk dilaporkan jelas, bukan
// error buka yang membingungkan.
func (a *App) ProjectReportOpen(projectID, reportID string) error {
	if _, err := a.workspaceEntry(projectID); err != nil {
		return err
	}
	rec, err := a.reportForProject(projectID, reportID)
	if err != nil {
		return err
	}
	if _, err := os.Stat(rec.Path); err != nil {
		return fmt.Errorf("file report tidak ada lagi di disk: %s", rec.Path)
	}
	return openInFileManager(rec.Path)
}

// reportForProject mengambil satu report dan memastikan ia milik proyek
// yang diminta — ID report dari proyek lain tidak boleh dibaca lewat
// proyek ini.
func (a *App) reportForProject(projectID, reportID string) (store.ReportRecord, error) {
	rec, err := a.db.GetReport(a.ctx, reportID)
	if err != nil {
		return store.ReportRecord{}, err
	}
	if rec.ProjectID != projectID {
		return store.ReportRecord{}, fmt.Errorf("report %q bukan milik proyek %q", reportID, projectID)
	}
	return rec, nil
}

func reportMeta(r store.ReportRecord) report.ReportMeta {
	return report.ReportMeta{
		ID: r.ID, Path: r.Path, CreatedAt: r.CreatedAt, TaskCount: r.TaskCount,
	}
}

// ============ audit export ============

// AuditExport menulis salinan audit JSONL ke path pilihan user
// (Settings → Privacy; audit tidak pernah dikirim keluar — PLAN/07 §5).
func (a *App) AuditExport() (string, error) {
	path, err := a.pickPath(saveFile, pathDialogOptions{
		Title:           "Export audit log",
		DefaultFilename: "agent1337-audit.jsonl",
	})
	if err != nil || path == "" {
		return "", err
	}
	srcDir := filepath.Join(a.workspace, "audit")
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return "", err
	}
	// Write a sibling file first. Selecting the active log or an alias of
	// it must never truncate the log or leave a partial export.
	dst, err := os.Stat(path)
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	out, err := os.CreateTemp(filepath.Dir(path), ".audit-*.tmp")
	if err != nil {
		return "", err
	}
	defer os.Remove(out.Name())
	defer out.Close()
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".jsonl") || e.IsDir() || e.Type()&os.ModeSymlink != 0 {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if dst != nil && os.SameFile(dst, info) {
			return "", fmt.Errorf("choose a destination outside the source audit logs")
		}
		in, err := os.Open(filepath.Join(srcDir, e.Name()))
		if err != nil {
			return "", err
		}
		_, err = io.Copy(out, in)
		in.Close()
		if err != nil {
			return "", err
		}
	}
	if err := out.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(out.Name(), path); err != nil {
		return "", err
	}
	return path, nil
}

// ============ report export ============

// TaskExportReport merender laporan HTML satu task (dengan screenshot
// ter-embed) ke path pilihan user, lalu mengembalikan path-nya.
func (a *App) TaskExportReport(taskID string) (string, error) {
	t, err := a.db.GetTask(a.ctx, taskID)
	if err != nil {
		return "", err
	}
	dst := filepath.Join(os.TempDir(), "agent1337-"+t.Tool+"-"+taskID+".html")
	if a.desktop.ready() {
		// Mode GUI: minta path dari user.
		asked, err := a.pickPath(saveFile, pathDialogOptions{
			Title:           "Export task report",
			DefaultFilename: filepath.Base(dst),
			Filters:         []fileFilter{{DisplayName: "HTML report", Pattern: "*.html"}},
		})
		if err != nil {
			return "", err
		}
		if asked == "" {
			return "", nil // user cancel
		}
		dst = asked
	}
	counters, err := a.db.GetCounters(a.ctx, taskID)
	if err != nil {
		return "", err
	}
	// Baris dipotong ke batas yang sama dengan laporan percakapan dan
	// proyek; jumlah sebenarnya tetap dibawa ke laporan lewat RowsTotal.
	rows, rowsTotal, err := a.db.QueryResultsFiltered(a.ctx, taskID, store.ResultQuery{
		Limit: report.MaxRowsPerTask,
	})
	if err != nil {
		return "", err
	}
	arts, err := a.db.ListArtifacts(a.ctx, taskID)
	if err != nil {
		return "", err
	}
	severity, err := a.db.ResultSeverityCounts(a.ctx, taskID)
	if err != nil {
		return "", err
	}
	tr := report.TaskReport{Task: t, Counters: counters, Rows: rows, Arts: arts,
		RowsTotal: rowsTotal, Severity: severity}
	if err := report.RenderTaskReport(dst, tr); err != nil {
		return "", err
	}
	a.recordReportExport("task", "", taskID, t.Tool, 1)
	a.logger.Info("app: report exported", "task", taskID, "path", dst)
	return dst, nil
}

// ConversationExportReport merender laporan HTML seluruh task dalam
// satu percakapan (deliverable per-engagement) ke path pilihan user.
func (a *App) ConversationExportReport(convID string) (string, error) {
	conv, err := a.db.GetConversation(a.ctx, convID)
	if err != nil {
		return "", err
	}
	dst := filepath.Join(os.TempDir(), "agent1337-report-"+convID+".html")
	if a.desktop.ready() {
		asked, err := a.pickPath(saveFile, pathDialogOptions{
			Title:           "Export conversation report",
			DefaultFilename: filepath.Base(dst),
			Filters:         []fileFilter{{DisplayName: "HTML report", Pattern: "*.html"}},
		})
		if err != nil {
			return "", err
		}
		if asked == "" {
			return "", nil // user cancel
		}
		dst = asked
	}

	summaries, err := report.RenderConversationFrom(dst, conv, &reportExporter{app: a})
	if err != nil {
		return "", err
	}
	a.recordReportExport("conversation", "", convID, "", len(summaries))
	a.logger.Info("app: conversation report exported", "conv", convID, "path", dst)
	return dst, nil
}

// reportExporter memasok data laporan satu task pada satu waktu.
//
// Versi lama mengumpulkan baris hasil SEMUA task lebih dulu, lalu baru
// merender. Dengan batas 200 percakapan × 200 task, proyek besar berarti
// ratusan juta baris di memori dan ratusan ribu query sebelum satu byte
// HTML ditulis. Provider ini membalik urutannya: ringkasan dulu (tanpa
// baris), lalu baris dimuat saat section task itu ditulis dan dilepas
// lagi — memori puncaknya satu task.
type reportExporter struct {
	app *App
}

// summaryRowsFor mengembalikan baris yang memang dibutuhkan ringkasan.
// Hanya task hardening: checklist pass/fail dirender di level percakapan
// dan proyek, jadi barisnya harus tersedia sebelum section task ditulis.
func (e *reportExporter) summaryRowsFor(category string, taskID string) ([]store.ResultRow, int, error) {
	if category != "hardening" {
		return nil, 0, nil
	}
	return e.app.db.QueryResultsFiltered(e.app.ctx, taskID, store.ResultQuery{Limit: report.MaxRowsPerTask})
}

// Summary mengembalikan task satu percakapan tanpa baris hasil (kecuali
// hardening), sudah dilengkapi counters, artifacts, mapping ATT&CK, dan
// jumlah baris per state.
func (e *reportExporter) Summary(convID string) ([]report.TaskReport, error) {
	tasks, err := e.app.db.ListTasksByConversation(e.app.ctx, convID, 200)
	if err != nil {
		return nil, err
	}
	return e.summariesForTasks(tasks)
}

// RunSummary is the conversationless Run counterpart to Summary, used for
// project report groups backed by project-linked Runs.
func (e *reportExporter) RunSummary(runID string) ([]report.TaskReport, error) {
	tasks, err := e.app.db.ListTasksByRun(e.app.ctx, runID, 200)
	if err != nil {
		return nil, err
	}
	return e.summariesForTasks(tasks)
}

func (e *reportExporter) summariesForTasks(tasks []store.Task) ([]report.TaskReport, error) {
	out := make([]report.TaskReport, 0, len(tasks))
	for _, t := range tasks {
		counters, _ := e.app.db.GetCounters(e.app.ctx, t.ID)
		arts, err := e.app.db.ListArtifacts(e.app.ctx, t.ID)
		if err != nil {
			return nil, err
		}
		tr := report.TaskReport{Task: t, Counters: counters, Arts: arts}
		if tool, ok := registry.Get(t.Tool); ok {
			tr.MitreID = tool.MitreID
			tr.MitreName = tool.MitreName
			tr.Category = tool.Category
		}
		// Jumlah per state dihitung di SQL: snapshot tetap benar walau
		// baris yang dirender nanti dipotong.
		states, err := e.app.db.ResultStateCounts(e.app.ctx, t.ID)
		if err != nil {
			return nil, err
		}
		if len(states) > 0 {
			tr.RowStates = states
			for _, n := range states {
				tr.RowsTotal += n
			}
		}
		// Temuan per severity juga dihitung di SQL, dengan alasan yang
		// sama: rollup di laporan harus utuh walau tabel task dipotong.
		severity, err := e.app.db.ResultSeverityCounts(e.app.ctx, t.ID)
		if err != nil {
			return nil, err
		}
		if len(severity) > 0 {
			tr.Severity = severity
		}
		rows, total, err := e.summaryRowsFor(tr.Category, t.ID)
		if err != nil {
			return nil, err
		}
		if len(rows) > 0 {
			tr.Rows = rows
			tr.RowsTotal = total
		}
		out = append(out, tr)
	}
	return out, nil
}

// Detail melengkapi satu task dengan baris hasilnya, dipotong ke
// MaxRowsPerTask. RowsTotal tetap jumlah sebenarnya supaya laporan bisa
// menyebut berapa yang tidak ikut.
func (e *reportExporter) Detail(tr report.TaskReport) (report.TaskReport, error) {
	if len(tr.Rows) > 0 {
		return tr, nil // sudah dimuat untuk checklist hardening
	}
	rows, total, err := e.app.db.QueryResultsFiltered(e.app.ctx, tr.Task.ID,
		store.ResultQuery{Limit: report.MaxRowsPerTask})
	if err != nil {
		return tr, err
	}
	tr.Rows = rows
	if total > 0 {
		tr.RowsTotal = total
	}
	return tr, nil
}

// ProjectExportReport merender laporan HTML seluruh proyek (PLAN/08
// post-MVP): agregat task dari SEMUA percakapan proyek, disimpan di
// <folder proyek>/Reports/ — deliverable tinggal bersama data proyek.
// Hasilnya langsung dibuka di aplikasi default (browser).
func (a *App) ProjectExportReport(projectID string) (string, error) {
	list, err := a.loadWorkspaces()
	if err != nil {
		return "", err
	}
	var entry *WorkspaceEntry
	for i, w := range list {
		if w.ID == projectID {
			entry = &list[i]
			break
		}
	}
	if entry == nil {
		return "", fmt.Errorf("proyek %q tidak ditemukan", projectID)
	}

	convs, err := a.db.ListConversationsByWorkspace(a.ctx, projectID, 200)
	if err != nil {
		return "", err
	}
	groups := make([]report.ConvGroup, 0, len(convs))
	for _, c := range convs {
		groups = append(groups, report.ConvGroup{Conv: c})
	}
	// Conversationless project Runs (Playbook runs without a chat) are part
	// of the project deliverable too. Group them as Runs rather than
	// fabricating conversations.
	runs, err := a.db.ListRuns(a.ctx, projectID, 500)
	if err != nil {
		return "", err
	}
	for _, run := range runs {
		if run.ConversationID != "" {
			continue
		}
		taskCount, _, _, _, _ := a.db.CountRunRelations(a.ctx, run.ID)
		if taskCount == 0 {
			continue
		}
		title := fmt.Sprintf("%s run %s", run.Trigger, run.ID)
		groups = append(groups, report.ConvGroup{
			Conv: store.Conversation{
				ID: "run:" + run.ID, Title: title, CreatedAt: run.CreatedAt,
				WorkspaceID: projectID,
			},
			RunID: run.ID,
		})
	}

	name := sanitizeReportName(entry.Name)
	dst := uniqueReportPath(filepath.Join(entry.Path, "Reports"),
		fmt.Sprintf("%s-%s", name, time.Now().Format("20060102-150405")), ".html")
	findings, err := a.db.ListFindingsByProject(a.ctx, projectID, 500)
	if err != nil {
		return "", err
	}
	traffic := make(map[string][]store.TrafficFlow, len(findings))
	for _, f := range findings {
		flows, err := a.db.FindingTrafficFlows(a.ctx, projectID, f.ID)
		if err != nil {
			a.logger.Warn("app: report finding traffic", "finding", f.ID, "err", err)
			continue
		}
		if len(flows) > 0 {
			traffic[f.ID] = flows
		}
	}
	filled, err := report.RenderProjectFromTraffic(dst, entry.Name, groups, &reportExporter{app: a}, findings, traffic)
	if err != nil {
		return "", err
	}
	taskCount := 0
	for _, g := range filled {
		taskCount += len(g.Tasks)
	}
	// Riwayat report: snapshot terstruktur dihitung
	// dari data yang barusan dirender, bukan hasil parse ulang HTML.
	// Snapshot memakai RowStates (GROUP BY) yang dibawa summary, jadi
	// tetap utuh walau tabel di laporan dipotong. Kegagalan mencatat
	// riwayat tidak boleh membatalkan deliverable yang sudah tertulis —
	// file tetap valid, hanya tidak muncul di list.
	snap := report.BuildSnapshot(filled)
	raw, snapErr := snap.JSON()
	reportID := ""
	if snapErr == nil {
		rec, err := a.db.InsertReport(a.ctx, store.ReportRecord{
			ProjectID:    entry.ID,
			Path:         dst,
			Kind:         "project",
			TaskCount:    taskCount,
			CoverageJSON: raw,
		})
		if err != nil {
			a.logger.Warn("app: record report history", "project", entry.Name, "err", err)
		} else {
			reportID = rec.ID
		}
	} else {
		a.logger.Warn("app: snapshot report", "project", entry.Name, "err", snapErr)
	}
	a.recordReportExport("project", entry.ID, reportID, "", taskCount)
	a.logger.Info("app: project report exported", "project", entry.Name, "path", dst)
	// Mode GUI: report langsung tampil di aplikasi default (browser).
	// Headless mode leaves the generated report on disk.
	if a.desktop.ready() {
		_ = openInFileManager(dst)
	}
	return dst, nil
}

// recordReportExport menulis satu event audit untuk deliverable yang
// sudah berhasil ditulis. Detail sengaja tanpa path absolut: audit
// sentral cukup menunjuk jenis + proyek/percakapan/task + jumlah isi
// (task untuk HTML, indikator untuk STIX); path folder proyek bisa
// memuat nama klien dan file-nya sendiri sudah berada di folder proyek.
// Kegagalan audit tidak membatalkan export — file sudah tertulis dan
// tetap milik user.
func (a *App) recordReportExport(kind, projectID, refID, tool string, count int) {
	if a.audit == nil {
		return
	}
	detail := audit.Detail{
		"kind": kind, "count": count,
	}
	// Kolom task_id audit hanya diisi untuk export per-task; ID proyek/
	// percakapan hidup di detail supaya kolomnya tidak berisi ID asing.
	taskID := ""
	switch kind {
	case "project":
		detail["project"] = projectID
		detail["report"] = refID
	case "conversation":
		detail["conversation"] = refID
	case "task":
		detail["task"] = refID
		detail["tool"] = tool
		taskID = refID
	case "stix":
		detail["project"] = projectID
	}
	if err := a.audit.Record(audit.EventReportExport, tool, taskID, detail, audit.OutcomeOk); err != nil {
		a.logger.Warn("app: audit report export", "kind", kind, "err", err)
	}
}

// sanitizeReportName membuat nama proyek aman sebagai nama file.
func sanitizeReportName(name string) string {
	out := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		default:
			return '-'
		}
	}, name)
	if out == "" {
		return "project"
	}
	return out
}

// uniqueReportPath mengembalikan path yang belum ada. Dua export dalam
// detik yang sama (klik ganda) tidak boleh saling menimpa — riwayat
// report menyimpan path, dan dua baris yang menunjuk file yang sama
// membuat perbandingan menyesatkan.
func uniqueReportPath(dir, base, ext string) string {
	dst := filepath.Join(dir, base+ext)
	for i := 1; ; i++ {
		if _, err := os.Stat(dst); os.IsNotExist(err) {
			return dst
		}
		dst = filepath.Join(dir, fmt.Sprintf("%s-%d%s", base, i, ext))
	}
}

// ProjectExportStix men-serialisasi IOC sebuah proyek menjadi bundle
// STIX 2.1 (PLAN/14), supaya temuan bisa di-push ke
// MISP/OpenCTI atau dikirim ke CERT. Export-only: import feed adalah
// keputusan terpisah yang lebih besar.
//
// Sumber IOC (bukan tebakan — hanya yang sudah diproduksi):
//   - artifact iocs.json dari tool ioc_extract (hash, IP, domain, URL, email)
//   - baris temuan blocklist_check (state "listed")
//   - baris kandidat subdomain_takeover (state "candidate"/"dangling")
//
// File ditulis ke <folder proyek>/Reports/<name>-<ts>.stix.json, sama
// dengan konvensi report proyek.
func (a *App) ProjectExportStix(projectID string) (string, error) {
	list, err := a.loadWorkspaces()
	if err != nil {
		return "", err
	}
	var entry *WorkspaceEntry
	for i, w := range list {
		if w.ID == projectID {
			entry = &list[i]
			break
		}
	}
	if entry == nil {
		return "", fmt.Errorf("proyek %q tidak ditemukan", projectID)
	}

	convs, err := a.db.ListConversationsByWorkspace(a.ctx, projectID, 200)
	if err != nil {
		return "", err
	}
	indicators, stats, err := a.collectStixIndicators(projectID, convs)
	if err != nil {
		return "", err
	}
	if len(indicators) == 0 {
		return "", fmt.Errorf("tidak ada IOC untuk di-export: jalankan ioc_extract (atau blocklist_check / subdomain_takeover) di proyek ini dulu")
	}

	bundle, err := stix.Bundle(indicators, time.Now())
	if err != nil {
		return "", err
	}
	name := sanitizeReportName(entry.Name)
	dst := filepath.Join(entry.Path, "Reports",
		fmt.Sprintf("%s-%s.stix.json", name, time.Now().Format("20060102-150405")))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(dst, bundle.JSON, 0o644); err != nil {
		return "", err
	}
	a.recordReportExport("stix", entry.ID, "", "", len(indicators))
	a.logger.Info("app: project stix exported", "project", entry.Name,
		"path", dst, "indicators", len(indicators))
	// Ringkasan terakhir supaya UI bisa menampilkan jumlah per kind.
	_ = stats
	return dst, nil
}

// collectStixIndicators mengumpulkan IOC dari task-task proyek, termasuk
// task conversationless yang tertaut lewat Run. Return: indicator list +
// hitungan per kind (untuk log/UI).
func (a *App) collectStixIndicators(projectID string, convs []store.Conversation) ([]stix.Indicator, map[string]int, error) {
	var out []stix.Indicator
	stats := map[string]int{}
	seen := map[string]bool{}

	add := func(kind, value, source string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		key := kind + "|" + strings.ToLower(value)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, stix.Indicator{Kind: kind, Value: value, Source: source})
		stats[kind]++
	}
	collectTask := func(t store.Task) error {
		source := t.Tool + "/" + t.ID
		// ioc_extract: baca artifact penuh (rows cuma sample).
		if t.Tool == "ioc_extract" {
			arts, err := a.db.ListArtifacts(a.ctx, t.ID)
			if err != nil {
				return err
			}
			for _, art := range arts {
				if art.Name != "iocs.json" {
					continue
				}
				if err := a.stixFromIOCArtifact(art.Path, source, add); err != nil {
					a.logger.Warn("app: stix read iocs.json", "task", t.ID, "err", err)
				}
			}
			return nil
		}
		// Task findings yang berbentuk IOC: hanya state yang memang
		// temuan (listed / candidate / dangling), bukan seluruh baris.
		if t.Tool != "blocklist_check" && t.Tool != "subdomain_takeover" {
			return nil
		}
		rows, _, err := a.db.QueryResultsFiltered(a.ctx, t.ID, store.ResultQuery{Limit: 100000})
		if err != nil {
			return err
		}
		for _, r := range rows {
			switch {
			case t.Tool == "blocklist_check" && r.State == "listed":
				add(ipKind(r.Target), r.Target, source)
			case t.Tool == "subdomain_takeover" && (r.State == "candidate" || r.State == "dangling"):
				add("domain-name", r.Target, source)
			}
		}
		return nil
	}

	for _, conv := range convs {
		tasks, err := a.db.ListTasksByConversation(a.ctx, conv.ID, 200)
		if err != nil {
			return nil, nil, err
		}
		for _, t := range tasks {
			if err := collectTask(t); err != nil {
				return nil, nil, err
			}
		}
	}
	runs, err := a.db.ListRuns(a.ctx, projectID, 500)
	if err != nil {
		return nil, nil, err
	}
	for _, run := range runs {
		if run.ConversationID != "" {
			continue
		}
		tasks, err := a.db.ListTasksByRun(a.ctx, run.ID, 500)
		if err != nil {
			return nil, nil, err
		}
		for _, t := range tasks {
			if err := collectTask(t); err != nil {
				return nil, nil, err
			}
		}
	}
	return out, stats, nil
}

// stixFromIOCArtifact mem-parse satu iocs.json hasil ioc_extract dan
// memanggil add() per IOC. Bentuk file adalah kontrak internal tool
// (lihat internal/tools/ioc_extract.go) — parse toleran: field hilang
// berarti tidak ada, bukan error.
func (a *App) stixFromIOCArtifact(path, source string, add func(kind, value, source string)) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	raw = raw[:min(len(raw), 32<<20)]
	var doc struct {
		IOCs struct {
			SHA256  []string `json:"sha256"`
			SHA1    []string `json:"sha1"`
			MD5     []string `json:"md5"`
			URLs    []string `json:"urls"`
			IPs     []string `json:"ips"`
			Domains []string `json:"domains"`
			Emails  []string `json:"emails"`
		} `json:"iocs"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return err
	}
	for _, h := range doc.IOCs.SHA256 {
		add("file:hash:sha256", h, source)
	}
	for _, h := range doc.IOCs.SHA1 {
		add("file:hash:sha1", h, source)
	}
	for _, h := range doc.IOCs.MD5 {
		add("file:hash:md5", h, source)
	}
	for _, u := range doc.IOCs.URLs {
		add("url", u, source)
	}
	for _, ip := range doc.IOCs.IPs {
		add(ipKind(ip), ip, source)
	}
	for _, d := range doc.IOCs.Domains {
		add("domain-name", d, source)
	}
	for _, e := range doc.IOCs.Emails {
		add("email-addr", e, source)
	}
	return nil
}

// ipKind memilih ipv4-addr/ipv6-addr dari bentuk string (STIX punya dua
// tipe objek; salah pilih = pattern tidak valid di MISP).
func ipKind(ip string) string {
	if strings.Contains(ip, ":") {
		return "ipv6-addr"
	}
	return "ipv4-addr"
}
