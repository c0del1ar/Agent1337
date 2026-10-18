package main

// Report history + compare (NEXT-MILESTONE §2): daftar report yang
// pernah diexport per proyek, perbandingan dua snapshot, dan buka file
// report dari riwayat.
//
// Semua path berasal dari DB (hasil export), bukan dari frontend:
// binding menerima ID proyek + ID report, memvalidasi keduanya saling
// terkait, lalu membuka file yang tercatat. Frontend tidak pernah
// mengirim path bebas ke file manager.

import (
	"fmt"
	"os"
	"path/filepath"

	"agent1337/internal/report"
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
