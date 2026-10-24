package store

// DAO temuan terstruktur (issue #22). Pola tabel reports: project_id
// menunjuk registri proyek di settings.

import (
	"context"
	"fmt"
	"time"

	"github.com/oklog/ulid/v2"
)

// FindingSeverities kosakata severity TEMUAN (urut tinggi→rendah).
// "info" ada untuk paritas VRT P5 — beda dari SeverityLevels rollup
// baris hasil (tanpa info) yang dipakai report lama; jangan digabung.
var FindingSeverities = []string{"critical", "high", "medium", "low", "info"}

// ValidFindingSeverity melapor apakah severity temuan dikenal.
func ValidFindingSeverity(s string) bool {
	for _, v := range FindingSeverities {
		if v == s {
			return true
		}
	}
	return false
}

// Finding satu temuan terstruktur.
type Finding struct {
	ID             string `json:"id"`
	ProjectID      string `json:"projectId"`
	ConversationID string `json:"conversationId,omitempty"`
	TaskSeq        int64  `json:"taskSeq,omitempty"`
	Title          string `json:"title"`
	Severity       string `json:"severity"`
	CVSSVector     string `json:"cvssVector,omitempty"`
	VRTID          string `json:"vrtId,omitempty"`
	CWE            string `json:"cwe,omitempty"`
	Asset          string `json:"asset"`
	Platform       string `json:"platform,omitempty"`
	BodyMD         string `json:"bodyMd"`
	RemediationMD  string `json:"remediationMd,omitempty"`
	Evidence       string `json:"evidence"` // JSON array string
	SourceTool     string `json:"sourceTool,omitempty"`
	CreatedAt      int64  `json:"createdAt"`
	UpdatedAt      int64  `json:"updatedAt"`
}

// InsertFinding menyimpan temuan baru (id/waktu diisi bila kosong).
func (d *DB) InsertFinding(ctx context.Context, f Finding) (Finding, error) {
	if f.ID == "" {
		f.ID = "f_" + ulid.Make().String()
	}
	now := time.Now().Unix()
	if f.CreatedAt == 0 {
		f.CreatedAt = now
	}
	f.UpdatedAt = now
	if f.Evidence == "" {
		f.Evidence = "[]"
	}
	_, err := d.ExecContext(ctx, `
		INSERT INTO findings (id, project_id, conversation_id, task_seq, title,
			severity, cvss_vector, vrt_id, cwe, asset, platform, body_md,
			remediation_md, evidence, source_tool, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.ID, f.ProjectID, nullStr(f.ConversationID), nullInt(f.TaskSeq), f.Title,
		f.Severity, nullStr(f.CVSSVector), nullStr(f.VRTID), nullStr(f.CWE),
		f.Asset, nullStr(f.Platform), f.BodyMD, nullStr(f.RemediationMD),
		f.Evidence, nullStr(f.SourceTool), f.CreatedAt, f.UpdatedAt)
	if err != nil {
		return Finding{}, fmt.Errorf("store: insert finding: %w", err)
	}
	return f, nil
}

// UpdateFinding menimpa isi temuan (updatedAt diperbarui).
func (d *DB) UpdateFinding(ctx context.Context, f Finding) error {
	f.UpdatedAt = time.Now().Unix()
	res, err := d.ExecContext(ctx, `
		UPDATE findings SET conversation_id=?, task_seq=?, title=?, severity=?,
			cvss_vector=?, vrt_id=?, cwe=?, asset=?, platform=?, body_md=?,
			remediation_md=?, evidence=?, source_tool=?, updated_at=?
		WHERE id=? AND project_id=?`,
		nullStr(f.ConversationID), nullInt(f.TaskSeq), f.Title, f.Severity,
		nullStr(f.CVSSVector), nullStr(f.VRTID), nullStr(f.CWE), f.Asset,
		nullStr(f.Platform), f.BodyMD, nullStr(f.RemediationMD), f.Evidence,
		nullStr(f.SourceTool), f.UpdatedAt, f.ID, f.ProjectID)
	if err != nil {
		return fmt.Errorf("store: update finding: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: temuan %s tidak ditemukan di proyek %s", f.ID, f.ProjectID)
	}
	return nil
}

// GetFinding by id, terikat proyek.
func (d *DB) GetFinding(ctx context.Context, projectID, id string) (Finding, error) {
	var f Finding
	var convID, cvss, vrt, cwe, platform, rem, tool *string
	var taskSeq *int64
	err := d.QueryRowContext(ctx, `
		SELECT id, project_id, conversation_id, task_seq, title, severity,
			cvss_vector, vrt_id, cwe, asset, platform, body_md, remediation_md,
			evidence, source_tool, created_at, updated_at
		FROM findings WHERE id = ? AND project_id = ?`, id, projectID).
		Scan(&f.ID, &f.ProjectID, &convID, &taskSeq, &f.Title, &f.Severity,
			&cvss, &vrt, &cwe, &f.Asset, &platform, &f.BodyMD, &rem,
			&f.Evidence, &tool, &f.CreatedAt, &f.UpdatedAt)
	if err != nil {
		return Finding{}, fmt.Errorf("store: get finding: %w", err)
	}
	f.ConversationID, f.CVSSVector, f.VRTID, f.CWE = derefStr(convID), derefStr(cvss), derefStr(vrt), derefStr(cwe)
	f.Platform, f.RemediationMD, f.SourceTool = derefStr(platform), derefStr(rem), derefStr(tool)
	if taskSeq != nil {
		f.TaskSeq = *taskSeq
	}
	return f, nil
}

// ListFindingsByProject mengembalikan temuan satu proyek, terbaru dulu.
func (d *DB) ListFindingsByProject(ctx context.Context, projectID string, limit int) ([]Finding, error) {
	if limit <= 0 {
		limit = 500
	}
	rows, err := d.QueryContext(ctx, `
		SELECT id, project_id, conversation_id, task_seq, title, severity,
			cvss_vector, vrt_id, cwe, asset, platform, body_md, remediation_md,
			evidence, source_tool, created_at, updated_at
		FROM findings WHERE project_id = ?
		ORDER BY updated_at DESC, id DESC LIMIT ?`, projectID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list findings: %w", err)
	}
	defer rows.Close()
	out := make([]Finding, 0, 16)
	for rows.Next() {
		var f Finding
		var convID, cvss, vrt, cwe, platform, rem, tool *string
		var taskSeq *int64
		if err := rows.Scan(&f.ID, &f.ProjectID, &convID, &taskSeq, &f.Title,
			&f.Severity, &cvss, &vrt, &cwe, &f.Asset, &platform, &f.BodyMD,
			&rem, &f.Evidence, &tool, &f.CreatedAt, &f.UpdatedAt); err != nil {
			return nil, err
		}
		f.ConversationID, f.CVSSVector, f.VRTID, f.CWE = derefStr(convID), derefStr(cvss), derefStr(vrt), derefStr(cwe)
		f.Platform, f.RemediationMD, f.SourceTool = derefStr(platform), derefStr(rem), derefStr(tool)
		if taskSeq != nil {
			f.TaskSeq = *taskSeq
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// DeleteFinding menghapus temuan, terikat proyek.
func (d *DB) DeleteFinding(ctx context.Context, projectID, id string) error {
	res, err := d.ExecContext(ctx,
		`DELETE FROM findings WHERE id = ? AND project_id = ?`, id, projectID)
	if err != nil {
		return fmt.Errorf("store: delete finding: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: temuan %s tidak ditemukan di proyek %s", id, projectID)
	}
	return nil
}

// SeverityCounts agregat severity temuan satu proyek (rollup UI/report).
func (d *DB) SeverityCounts(ctx context.Context, projectID string) (map[string]int64, error) {
	rows, err := d.QueryContext(ctx,
		`SELECT severity, COUNT(*) FROM findings WHERE project_id = ? GROUP BY severity`,
		projectID)
	if err != nil {
		return nil, fmt.Errorf("store: severity counts: %w", err)
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var sev string
		var n int64
		if err := rows.Scan(&sev, &n); err != nil {
			return nil, err
		}
		out[sev] = n
	}
	return out, rows.Err()
}

// nullStr/derefStr helpers nullable kolom.
func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func nullInt(n int64) any {
	if n == 0 {
		return nil
	}
	return n
}
