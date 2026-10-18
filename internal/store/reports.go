package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/oklog/ulid/v2"
)

// ReportRecord adalah satu laporan yang pernah diexport untuk sebuah
// proyek. CoverageJSON menyimpan snapshot terstruktur (lihat
// internal/report.Snapshot) dan sengaja tidak dikirim ke frontend —
// daftar riwayat cukup metadata; binding compare yang membacanya.
type ReportRecord struct {
	ID           string `json:"id"`
	ProjectID    string `json:"projectId"`
	Path         string `json:"path"`
	Kind         string `json:"kind"`
	CreatedAt    int64  `json:"createdAt"`
	TaskCount    int    `json:"taskCount"`
	CoverageJSON string `json:"-"`
}

// InsertReport merekam satu laporan yang baru ditulis ke disk.
func (d *DB) InsertReport(ctx context.Context, r ReportRecord) (ReportRecord, error) {
	if r.ID == "" {
		r.ID = "r_" + ulid.Make().String()
	}
	if r.CreatedAt == 0 {
		r.CreatedAt = time.Now().Unix()
	}
	if r.Kind == "" {
		r.Kind = "project"
	}
	if r.CoverageJSON == "" {
		r.CoverageJSON = "{}"
	}
	_, err := d.ExecContext(ctx, `
		INSERT INTO reports (id, project_id, path, kind, created_at, task_count, coverage_json)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.ProjectID, r.Path, r.Kind, r.CreatedAt, r.TaskCount, r.CoverageJSON)
	if err != nil {
		return ReportRecord{}, fmt.Errorf("store: insert report: %w", err)
	}
	return r, nil
}

// ListReportsByProject mengembalikan riwayat laporan satu proyek,
// terbaru dulu.
func (d *DB) ListReportsByProject(ctx context.Context, projectID string, limit int) ([]ReportRecord, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := d.QueryContext(ctx, `
		SELECT id, project_id, path, kind, created_at, task_count, coverage_json
		FROM reports WHERE project_id = ?
		ORDER BY created_at DESC, id DESC LIMIT ?`, projectID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list reports: %w", err)
	}
	defer rows.Close()
	out := make([]ReportRecord, 0, limit)
	for rows.Next() {
		var r ReportRecord
		if err := rows.Scan(&r.ID, &r.ProjectID, &r.Path, &r.Kind, &r.CreatedAt, &r.TaskCount, &r.CoverageJSON); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetReport by ID.
func (d *DB) GetReport(ctx context.Context, id string) (ReportRecord, error) {
	var r ReportRecord
	err := d.QueryRowContext(ctx, `
		SELECT id, project_id, path, kind, created_at, task_count, coverage_json
		FROM reports WHERE id = ?`, id).
		Scan(&r.ID, &r.ProjectID, &r.Path, &r.Kind, &r.CreatedAt, &r.TaskCount, &r.CoverageJSON)
	if err == sql.ErrNoRows {
		return ReportRecord{}, fmt.Errorf("store: report %s not found", id)
	}
	return r, err
}
