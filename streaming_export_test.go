package main

// Ekspor laporan streaming (audit #2). Dulu exporter memuat SELURUH baris
// hasil semua task ke memori sebelum menulis satu byte pun: proyek 200
// percakapan × 200 task × ribuan baris bisa menghabiskan memori dan
// membunuh proses tepat saat deliverable paling dibutuhkan.
//
// Sekarang baris dimuat satu task pada satu waktu dan dipotong ke
// report.MaxRowsPerTask. Test di bawah menegakkan janji yang terlihat
// oleh user: laporan menyebut pemotongannya, dan snapshot coverage tetap
// menghitung baris yang tidak ikut dirender.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/report"
	"agent1337/internal/store"
)

// seedManyResults menulis n baris hasil ke satu task. Separuh "open",
// separuh "closed", supaya hitungan per state bisa diperiksa.
func seedManyResults(t *testing.T, app *App, taskID string, n int) {
	t.Helper()
	rows := make([]store.ResultRow, 0, n)
	for i := 0; i < n; i++ {
		state := "open"
		if i%2 == 1 {
			state = "closed"
		}
		rows = append(rows, store.ResultRow{
			Seq:    int64(i + 1),
			Target: fmt.Sprintf("10.0.%d.%d", i/256, i%256),
			Port:   int64(1000 + i%1000),
			State:  state,
		})
	}
	if err := app.db.InsertResults(context.Background(), taskID, rows); err != nil {
		t.Fatalf("InsertResults: %v", err)
	}
}

// TestProjectExportTruncatesRowsAndKeepsSnapshot: tabel di laporan dipotong
// ke MaxRowsPerTask, laporan mengatakannya, dan snapshot coverage tetap
// menghitung seluruh baris database.
func TestProjectExportTruncatesRowsAndKeepsSnapshot(t *testing.T) {
	app := newWorkspaceTestApp(t)
	ctx := context.Background()

	entry, err := app.workspaceAddPath(filepath.Join(t.TempDir(), "clientBig"))
	if err != nil {
		t.Fatal(err)
	}
	conv, err := app.db.CreateConversation(ctx, "Big scan", entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	seedProjectTask(t, app, conv.ID, "t_big", "port_scan", "not_detected")

	total := report.MaxRowsPerTask + 137
	seedManyResults(t, app, "t_big", total)

	dst, err := app.ProjectExportReport(entry.ID)
	if err != nil {
		t.Fatalf("ProjectExportReport: %v", err)
	}
	raw, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)

	if !strings.Contains(doc, fmt.Sprintf("<h2>Results (%d)</h2>", total)) {
		t.Errorf("judul Results harus menyebut %d baris (total database)", total)
	}
	if !strings.Contains(doc, fmt.Sprintf("Showing the first %d of %d rows", report.MaxRowsPerTask, total)) {
		t.Error("laporan harus menyebut tabelnya dipotong")
	}
	if !strings.Contains(doc, fmt.Sprintf("The remaining %d", total-report.MaxRowsPerTask)) {
		t.Error("laporan harus menyebut berapa baris yang tidak ikut")
	}
	// Hanya baris yang dirender yang boleh muncul sebagai <tr>.
	if got := strings.Count(doc, `<td class="mono">10.0.`); got != report.MaxRowsPerTask {
		t.Errorf("baris hasil dirender = %d, ingin %d", got, report.MaxRowsPerTask)
	}

	// Snapshot dihitung dari GROUP BY, bukan dari tabel yang dipotong.
	list, err := app.ProjectReports(entry.ID)
	if err != nil {
		t.Fatalf("ProjectReports: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("riwayat report = %d, ingin 1", len(list))
	}
	rec, err := app.reportForProject(entry.ID, list[0].ID)
	if err != nil {
		t.Fatalf("reportForProject: %v", err)
	}
	snap, err := report.ParseSnapshot(rec.CoverageJSON)
	if err != nil {
		t.Fatalf("ParseSnapshot: %v", err)
	}
	wantOpen := total / 2
	if total%2 == 1 {
		wantOpen++
	}
	wantClosed := total - wantOpen
	if snap.StateCounts["open"] != wantOpen || snap.StateCounts["closed"] != wantClosed {
		t.Errorf("StateCounts = %+v, ingin open=%d closed=%d (seluruh baris, bukan yang dirender)",
			snap.StateCounts, wantOpen, wantClosed)
	}
}

// TestConversationExportTruncatesRows: jalur percakapan memakai kontrak
// yang sama dengan jalur proyek.
func TestConversationExportTruncatesRows(t *testing.T) {
	app := newWorkspaceTestApp(t)
	ctx := context.Background()

	conv, err := app.db.CreateConversation(ctx, "Big chat", "")
	if err != nil {
		t.Fatal(err)
	}
	seedProjectTask(t, app, conv.ID, "t_conv_big", "port_scan", "")
	total := report.MaxRowsPerTask + 7
	seedManyResults(t, app, "t_conv_big", total)

	dst, err := app.ConversationExportReport(conv.ID)
	if err != nil {
		t.Fatalf("ConversationExportReport: %v", err)
	}
	raw, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	if !strings.Contains(doc, fmt.Sprintf("<h2>Results (%d)</h2>", total)) {
		t.Errorf("judul Results harus menyebut %d baris", total)
	}
	if !strings.Contains(doc, fmt.Sprintf("Showing the first %d of %d rows", report.MaxRowsPerTask, total)) {
		t.Error("laporan percakapan harus menyebut tabelnya dipotong")
	}
}

// TestTaskExportTruncatesRows: ekspor satu task juga dibatasi — satu
// port scan bisa menghasilkan ratusan ribu baris, dan file deliverable
// bukan tempat menyimpannya.
func TestTaskExportTruncatesRows(t *testing.T) {
	app := newWorkspaceTestApp(t)
	ctx := context.Background()

	conv, err := app.db.CreateConversation(ctx, "chat", "")
	if err != nil {
		t.Fatal(err)
	}
	seedProjectTask(t, app, conv.ID, "t_task_big", "port_scan", "")
	total := report.MaxRowsPerTask + 3
	seedManyResults(t, app, "t_task_big", total)

	dst, err := app.TaskExportReport("t_task_big")
	if err != nil {
		t.Fatalf("TaskExportReport: %v", err)
	}
	raw, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	if !strings.Contains(doc, fmt.Sprintf("<h2>Results (%d)</h2>", total)) {
		t.Errorf("judul Results harus menyebut %d baris", total)
	}
	if !strings.Contains(doc, fmt.Sprintf("Showing the first %d of %d rows", report.MaxRowsPerTask, total)) {
		t.Error("laporan task harus menyebut tabelnya dipotong")
	}
}

// TestExportLeavesNoTempFile: tulisan atomik — setelah ekspor sukses tidak
// ada file .tmp yang tertinggal di folder Reports.
func TestExportLeavesNoTempFile(t *testing.T) {
	app := newWorkspaceTestApp(t)
	ctx := context.Background()

	entry, err := app.workspaceAddPath(filepath.Join(t.TempDir(), "clientClean"))
	if err != nil {
		t.Fatal(err)
	}
	conv, err := app.db.CreateConversation(ctx, "Scan", entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	seedProjectTask(t, app, conv.ID, "t_clean", "port_scan", "")

	dst, err := app.ProjectExportReport(entry.ID)
	if err != nil {
		t.Fatalf("ProjectExportReport: %v", err)
	}
	entries, err := os.ReadDir(filepath.Dir(dst))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("file sementara tertinggal: %s", e.Name())
		}
	}
}

// TestExportSeverityRollupSurvivesTruncation: rollup severity dihitung
// dengan GROUP BY, jadi angka di laporan harus tetap sama dengan jumlah
// baris database walau tabel task dipotong. Kalau rollup dihitung dari
// baris yang dirender, engagement besar akan tampak jauh lebih ringan
// daripada kenyataannya.
func TestExportSeverityRollupSurvivesTruncation(t *testing.T) {
	app := newWorkspaceTestApp(t)
	ctx := context.Background()

	entry, err := app.workspaceAddPath(filepath.Join(t.TempDir(), "clientSev"))
	if err != nil {
		t.Fatal(err)
	}
	conv, err := app.db.CreateConversation(ctx, "Sev scan", entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	seedProjectTask(t, app, conv.ID, "t_sev_big", "osv_query", "not_detected")

	// Lebih banyak baris daripada batas render, dengan severity campuran.
	total := report.MaxRowsPerTask + 250
	rows := make([]store.ResultRow, 0, total)
	wantCritical, wantHigh := 0, 0
	for i := 0; i < total; i++ {
		sev := "low"
		switch {
		case i%50 == 0:
			sev = "critical"
			wantCritical++
		case i%10 == 0:
			sev = "high"
			wantHigh++
		}
		rows = append(rows, store.ResultRow{
			Seq:    int64(i + 1),
			Target: fmt.Sprintf("pkg:npm/mod-%d", i),
			State:  "vulnerable",
			Extra:  fmt.Sprintf(`{"severity":%q}`, sev),
		})
	}
	if err := app.db.InsertResults(ctx, "t_sev_big", rows); err != nil {
		t.Fatalf("InsertResults: %v", err)
	}

	dst, err := app.ProjectExportReport(entry.ID)
	if err != nil {
		t.Fatalf("ProjectExportReport: %v", err)
	}
	raw, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)

	if !strings.Contains(doc, fmt.Sprintf("Showing the first %d of %d rows", report.MaxRowsPerTask, total)) {
		t.Fatal("laporan harus menyebut tabelnya dipotong")
	}
	for level, want := range map[string]int{"critical": wantCritical, "high": wantHigh} {
		needle := fmt.Sprintf(`<div class="counter sev-%s"><span class="n">%d</span>`, level, want)
		if !strings.Contains(doc, needle) {
			t.Errorf("severity %s harus %d (seluruh database), tidak ditemukan %q", level, want, needle)
		}
	}
	if !strings.Contains(doc, fmt.Sprintf("<strong>%d</strong> findings rated by severity", total)) {
		t.Errorf("total temuan harus %d", total)
	}
}
