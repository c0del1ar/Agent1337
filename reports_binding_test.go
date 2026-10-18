package main

// Report history + compare (NEXT-MILESTONE §2): export mencatat
// snapshot, riwayat terurut, compare menghasilkan delta nyata, dan
// report proyek lain tidak bisa dibaca lewat proyek yang salah.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/report"
	"agent1337/internal/store"
)

// seedProjectTask membuat task sintetis di percakapan proyek.
func seedProjectTask(t *testing.T, app *App, convID, id, tool string, detection string) {
	t.Helper()
	ctx := context.Background()
	conv := convID
	if err := app.db.CreateTask(ctx, store.Task{
		ID: id, ConversationID: &conv, Tool: tool, ToolVersion: "1.0.0",
		Status: "completed", CreatedAt: 1000,
		Workdir: filepath.Join(t.TempDir(), id),
	}); err != nil {
		t.Fatalf("CreateTask %s: %v", id, err)
	}
	if detection != "" {
		if err := app.db.SetTaskDetection(ctx, id, detection, "", ""); err != nil {
			t.Fatalf("SetTaskDetection %s: %v", id, err)
		}
	}
}

func TestProjectExportReportRecordsHistory(t *testing.T) {
	app := newWorkspaceTestApp(t)
	ctx := context.Background()

	entry, err := app.workspaceAddPath(filepath.Join(t.TempDir(), "clientA"))
	if err != nil {
		t.Fatal(err)
	}
	conv, err := app.db.CreateConversation(ctx, "Scan", entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	seedProjectTask(t, app, conv.ID, "t_hist_1", "port_scan", "not_detected")

	first, err := app.ProjectExportReport(entry.ID)
	if err != nil {
		t.Fatalf("export 1: %v", err)
	}
	// Export kedua dalam detik yang sama harus menulis file BERBEDA —
	// riwayat tidak boleh punya dua baris menunjuk file yang sama.
	second, err := app.ProjectExportReport(entry.ID)
	if err != nil {
		t.Fatalf("export 2: %v", err)
	}
	if first == second {
		t.Fatalf("dua export menulis path yang sama: %s", first)
	}

	list, err := app.ProjectReports(entry.ID)
	if err != nil {
		t.Fatalf("ProjectReports: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("riwayat = %d baris, ingin 2", len(list))
	}
	if list[0].Path != second || list[1].Path != first {
		t.Errorf("urutan riwayat = %q,%q, ingin terbaru dulu", list[0].Path, list[1].Path)
	}
	for _, item := range list {
		if item.TaskCount != 1 {
			t.Errorf("TaskCount = %d, ingin 1", item.TaskCount)
		}
		if item.File != filepath.Base(item.Path) || item.ProjectID != entry.ID {
			t.Errorf("item = %+v", item)
		}
		if _, err := os.Stat(item.Path); err != nil {
			t.Errorf("file report tidak ada: %v", err)
		}
	}

	// Proyek fiktif ditolak, bukan list kosong.
	if _, err := app.ProjectReports("ws_tidak_ada"); err == nil {
		t.Error("ProjectReports untuk proyek fiktif harus error")
	}
}

func TestProjectCompareReports(t *testing.T) {
	app := newWorkspaceTestApp(t)
	ctx := context.Background()

	entry, err := app.workspaceAddPath(filepath.Join(t.TempDir(), "clientB"))
	if err != nil {
		t.Fatal(err)
	}
	conv, err := app.db.CreateConversation(ctx, "Purple", entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	seedProjectTask(t, app, conv.ID, "t_cmp_1", "port_scan", "not_detected")
	if _, err := app.ProjectExportReport(entry.ID); err != nil {
		t.Fatalf("export 1: %v", err)
	}
	list, err := app.ProjectReports(entry.ID)
	if err != nil || len(list) != 1 {
		t.Fatalf("riwayat awal = %+v/%v", list, err)
	}
	fromID := list[0].ID

	// Perubahan antar report: deteksi task lama naik, teknik baru muncul.
	if err := app.db.SetTaskDetection(ctx, "t_cmp_1", "detected", "alert", "RULE-1"); err != nil {
		t.Fatal(err)
	}
	seedProjectTask(t, app, conv.ID, "t_cmp_2", "discover_hosts", "detected")
	if _, err := app.ProjectExportReport(entry.ID); err != nil {
		t.Fatalf("export 2: %v", err)
	}
	list, err = app.ProjectReports(entry.ID)
	if err != nil || len(list) != 2 {
		t.Fatalf("riwayat = %+v/%v", list, err)
	}
	toID := list[0].ID

	cmp, err := app.ProjectCompareReports(entry.ID, fromID, toID)
	if err != nil {
		t.Fatalf("ProjectCompareReports: %v", err)
	}
	if cmp.From.ID != fromID || cmp.To.ID != toID {
		t.Errorf("meta = %+v → %+v", cmp.From, cmp.To)
	}
	if len(cmp.TasksAdded) != 1 || cmp.TasksAdded[0].ID != "t_cmp_2" {
		t.Errorf("TasksAdded = %+v", cmp.TasksAdded)
	}
	if len(cmp.TasksRemoved) != 0 {
		t.Errorf("TasksRemoved = %+v", cmp.TasksRemoved)
	}
	if len(cmp.TechniquesGained) != 1 || cmp.TechniquesGained[0].ID != "T1018" {
		t.Errorf("TechniquesGained = %+v", cmp.TechniquesGained)
	}
	if len(cmp.Transitions) != 1 || cmp.Transitions[0].Technique != "T1046" ||
		cmp.Transitions[0].From != "not_detected" || cmp.Transitions[0].To != "detected" {
		t.Errorf("Transitions = %+v", cmp.Transitions)
	}
	if cmp.FromCoverage != (report.Coverage{Total: 1, Rated: 1, Detected: 0}) ||
		cmp.ToCoverage != (report.Coverage{Total: 2, Rated: 2, Detected: 2}) {
		t.Errorf("coverage = %+v → %+v", cmp.FromCoverage, cmp.ToCoverage)
	}

	// Report proyek lain tidak boleh dibaca lewat proyek ini.
	other, err := app.workspaceAddPath(filepath.Join(t.TempDir(), "clientC"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.ProjectCompareReports(other.ID, fromID, toID); err == nil {
		t.Error("compare lintas proyek harus ditolak")
	}
	if _, err := app.ProjectCompareReports(entry.ID, fromID, "r_tidak_ada"); err == nil {
		t.Error("report fiktif harus ditolak")
	}
}

func TestProjectReportOpen(t *testing.T) {
	app := newWorkspaceTestApp(t)
	ctx := context.Background()

	entry, err := app.workspaceAddPath(filepath.Join(t.TempDir(), "clientD"))
	if err != nil {
		t.Fatal(err)
	}
	conv, err := app.db.CreateConversation(ctx, "D", entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	seedProjectTask(t, app, conv.ID, "t_open_1", "port_scan", "")
	path, err := app.ProjectExportReport(entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	list, err := app.ProjectReports(entry.ID)
	if err != nil || len(list) != 1 {
		t.Fatalf("riwayat = %+v/%v", list, err)
	}

	// File hilang dari disk: error jelas, bukan sukses palsu. (File
	// manager tidak dipanggil pada jalur ini karena Stat gagal dulu.)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	err = app.ProjectReportOpen(entry.ID, list[0].ID)
	if err == nil || !strings.Contains(err.Error(), "tidak ada lagi") {
		t.Fatalf("ProjectReportOpen file hilang = %v, ingin error 'tidak ada lagi'", err)
	}
	if err := app.ProjectReportOpen(entry.ID, "r_tidak_ada"); err == nil {
		t.Error("report fiktif harus ditolak")
	}
}
