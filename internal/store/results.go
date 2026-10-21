package store

import (
	"context"
	"fmt"
)

// ResultRow adalah satu baris hasil scanner (tabel task_results).
// Seq ditugaskan task manager (urut per task).
type ResultRow struct {
	Seq    int64  `json:"seq"`
	Target string `json:"target"`
	Port   int64  `json:"port,omitempty"`
	State  string `json:"state"`
	Detail string `json:"detail,omitempty"`
	Extra  string `json:"extra,omitempty"` // JSON tool-specific
	DurMS  int64  `json:"durMs,omitempty"`
}

// InsertResults menulis batch baris hasil dalam satu transaksi.
func (d *DB) InsertResults(ctx context.Context, taskID string, rows []ResultRow) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, r := range rows {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO task_results (task_id, seq, target, port, state, detail, extra, dur_ms)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			taskID, r.Seq, r.Target, r.Port, r.State, r.Detail, r.Extra, r.DurMS)
		if err != nil {
			return fmt.Errorf("store: insert result: %w", err)
		}
	}
	return tx.Commit()
}

// QueryResults mengembalikan satu halaman hasil terurut seq.
func (d *DB) QueryResults(ctx context.Context, taskID, state string, offset, limit int) ([]ResultRow, error) {
	q := `SELECT seq, target, port, state, detail, extra, dur_ms FROM task_results WHERE task_id = ?`
	args := []any{taskID}
	if state != "" {
		q += ` AND state = ?`
		args = append(args, state)
	}
	q += ` ORDER BY seq LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	rows, err := d.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: query results: %w", err)
	}
	defer rows.Close()
	out := make([]ResultRow, 0, limit)
	for rows.Next() {
		var r ResultRow
		if err := rows.Scan(&r.Seq, &r.Target, &r.Port, &r.State, &r.Detail, &r.Extra, &r.DurMS); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CountResults menghitung baris hasil, dengan filter state opsional.
func (d *DB) CountResults(ctx context.Context, taskID, state string) (int, error) {
	q := `SELECT COUNT(*) FROM task_results WHERE task_id = ?`
	args := []any{taskID}
	if state != "" {
		q += ` AND state = ?`
		args = append(args, state)
	}
	var n int
	if err := d.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: count results: %w", err)
	}
	return n, nil
}

// ResultStateCounts mengembalikan jumlah baris per state untuk satu task.
// Laporan memakai ini untuk snapshot dan ringkasan: menghitung di SQL
// membuat ekspor tidak perlu memuat baris hasil hanya untuk menghitungnya.
func (d *DB) ResultStateCounts(ctx context.Context, taskID string) (map[string]int, error) {
	rows, err := d.QueryContext(ctx,
		`SELECT state, COUNT(*) FROM task_results WHERE task_id = ? GROUP BY state`, taskID)
	if err != nil {
		return nil, fmt.Errorf("store: result state counts: %w", err)
	}
	defer rows.Close()
	out := make(map[string]int, 8)
	for rows.Next() {
		var (
			state string
			n     int
		)
		if err := rows.Scan(&state, &n); err != nil {
			return nil, err
		}
		out[state] = n
	}
	return out, rows.Err()
}

// ResultSeverityCounts mengembalikan jumlah temuan per tingkat severity
// untuk satu task, dibaca dari payload tool.
//
// Seperti ResultStateCounts, hitungannya dilakukan di SQL: laporan tidak
// perlu memuat baris hasil hanya untuk menghitung, dan angkanya tetap
// benar walau tabel di laporan dipotong ke MaxRowsPerTask.
//
// Hanya dua kunci tingkat atas yang dipakai — `severity` (osv_query,
// vuln_fingerprint, credential_exposed) dan `cvss_severity` (cve_lookup).
// Baris dengan payload bukan JSON dilewati lewat json_valid: kolom ini
// diisi tool dan tidak boleh membuat ekspor gagal.
func (d *DB) ResultSeverityCounts(ctx context.Context, taskID string) (map[string]int, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT COALESCE(
		         NULLIF(CAST(json_extract(extra, '$.severity') AS TEXT), ''),
		         NULLIF(CAST(json_extract(extra, '$.cvss_severity') AS TEXT), ''),
		         ''
		       ) AS sev,
		       COUNT(*)
		FROM task_results
		WHERE task_id = ? AND json_valid(extra)
		GROUP BY sev`, taskID)
	if err != nil {
		return nil, fmt.Errorf("store: result severity counts: %w", err)
	}
	defer rows.Close()
	out := make(map[string]int, len(SeverityLevels))
	for rows.Next() {
		var (
			raw   string
			count int
		)
		if err := rows.Scan(&raw, &count); err != nil {
			return nil, err
		}
		// Label di luar skala ("unknown", "info", angka) tidak dihitung:
		// memasukkannya membuat "temuan" berarti "ada baris".
		if level := normalizeEngagementSeverity(raw); level != "" {
			out[level] += count
		}
	}
	return out, rows.Err()
}

// ResultQuery filter + sort tabel Results (PLAN/05 §4.2).
type ResultQuery struct {
	State   string
	Search  string // substring target/detail
	SortBy  string // target|port|state|dur_ms
	SortDir string // asc|desc
	Offset  int
	Limit   int
}

var resultSortColumns = map[string]string{
	"target": "target",
	"port":   "port",
	"state":  "state",
	"dur_ms": "dur_ms",
	"seq":    "seq",
}

// QueryResultsFiltered mengembalikan halaman hasil dengan filter + sort.
func (d *DB) QueryResultsFiltered(ctx context.Context, taskID string, q ResultQuery) ([]ResultRow, int, error) {
	where := ` FROM task_results WHERE task_id = ?`
	args := []any{taskID}
	if q.State != "" {
		where += ` AND state = ?`
		args = append(args, q.State)
	}
	if q.Search != "" {
		where += ` AND (target LIKE ? OR detail LIKE ?)`
		like := "%" + q.Search + "%"
		args = append(args, like, like)
	}

	var total int
	if err := d.QueryRowContext(ctx, `SELECT COUNT(*)`+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("store: count filtered results: %w", err)
	}

	col, ok := resultSortColumns[q.SortBy]
	if !ok {
		col = "seq"
	}
	dir := "ASC"
	if q.SortDir == "desc" {
		dir = "DESC"
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 50
	}

	query := `SELECT seq, target, port, state, detail, extra, dur_ms` + where +
		fmt.Sprintf(` ORDER BY %s %s, seq ASC LIMIT ? OFFSET ?`, col, dir)
	args = append(args, limit, q.Offset)

	rows, err := d.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("store: query results: %w", err)
	}
	defer rows.Close()
	out := make([]ResultRow, 0, limit)
	for rows.Next() {
		var r ResultRow
		if err := rows.Scan(&r.Seq, &r.Target, &r.Port, &r.State, &r.Detail, &r.Extra, &r.DurMS); err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}
