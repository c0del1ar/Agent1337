package store

// DAO temuan terstruktur (issue #22). Pola tabel reports: project_id
// menunjuk registri proyek di settings.

import (
	"context"
	"fmt"
	"strings"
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
	AssetID        string `json:"assetId,omitempty"`
	Platform       string `json:"platform,omitempty"`
	BodyMD         string `json:"bodyMd"`
	RemediationMD  string `json:"remediationMd,omitempty"`
	Evidence       string `json:"evidence"` // JSON array string
	SourceTool     string `json:"sourceTool,omitempty"`
	// Lifecycle (issue #23). State transitions hanya lewat
	// UpdateFindingState — InsertFinding/UpdateFinding tidak pernah
	// menyentuh state.
	State             string `json:"state"`
	SubmittedAt       int64  `json:"submittedAt,omitempty"`
	PlatformReportURL string `json:"platformReportUrl,omitempty"`
	PlatformReportID  string `json:"platformReportId,omitempty"`
	BountyAmount      int64  `json:"bountyAmount,omitempty"`
	Currency          string `json:"currency,omitempty"`
	ResolvedAt        int64  `json:"resolvedAt,omitempty"`
	CreatedAt         int64  `json:"createdAt"`
	UpdatedAt         int64  `json:"updatedAt"`
}

// State temuan (issue #23). Graf transisi di findingTransitions.
const (
	FindingDraft         = "draft"
	FindingSubmitted     = "submitted"
	FindingTriaged       = "triaged"
	FindingResolved      = "resolved"
	FindingDuplicate     = "duplicate"
	FindingNotApplicable = "not_applicable"
	FindingInformative   = "informative"
)

// findingTransitions edge sah: dari → ke. Terminal (resolved,
// duplicate, not_applicable, informative) tidak punya edge keluar —
// salah state = hapus + buat ulang (kesalahan state langka dan murah
// diperbaiki begitu; reopen menambah kompleksitas yang belum diminta).
var findingTransitions = map[string][]string{
	FindingDraft:     {FindingSubmitted},
	FindingSubmitted: {FindingTriaged, FindingDuplicate, FindingNotApplicable, FindingInformative},
	FindingTriaged:   {FindingResolved, FindingDuplicate, FindingNotApplicable, FindingInformative},
}

// FindingNextStates daftar transisi sah dari state (urut stabil).
func FindingNextStates(from string) []string {
	return findingTransitions[from]
}

// ValidFindingTransition melapor apakah edge sah.
func ValidFindingTransition(from, to string) bool {
	for _, t := range findingTransitions[from] {
		if t == to {
			return true
		}
	}
	return false
}

// FindingEvent satu transisi riwayat.
type FindingEvent struct {
	FindingID string `json:"findingId"`
	FromState string `json:"fromState"`
	ToState   string `json:"toState"`
	At        int64  `json:"at"`
}

// UpdateFindingState memindahkan state temuan sepanjang edge sah dan
// mencatat event. Meta (URL/id laporan, bounty) ikut disimpan apa adanya.
func (d *DB) UpdateFindingState(ctx context.Context, projectID, id, to string, url, reportID string, bounty int64, currency string) (Finding, error) {
	f, err := d.GetFinding(ctx, projectID, id)
	if err != nil {
		return Finding{}, err
	}
	if f.State == "" {
		f.State = FindingDraft
	}
	if !ValidFindingTransition(f.State, to) {
		next := strings.Join(findingTransitions[f.State], ", ")
		if next == "" {
			next = "— (terminal)"
		}
		return Finding{}, fmt.Errorf("store: transisi %s → %s tidak sah (dari %s boleh: %s)", f.State, to, f.State, next)
	}
	now := time.Now().Unix()
	from := f.State
	f.State = to
	switch to {
	case FindingSubmitted:
		f.SubmittedAt = now
	case FindingResolved:
		f.ResolvedAt = now
	}
	f.PlatformReportURL, f.PlatformReportID = url, reportID
	f.BountyAmount, f.Currency = bounty, currency
	f.UpdatedAt = now
	if _, err := d.ExecContext(ctx, `
		UPDATE findings SET state=?, submitted_at=?, platform_report_url=?,
			platform_report_id=?, bounty_amount=?, currency=?, resolved_at=?, updated_at=?
		WHERE id=? AND project_id=?`,
		f.State, nullInt(f.SubmittedAt), nullStr(f.PlatformReportURL),
		nullStr(f.PlatformReportID), nullInt(f.BountyAmount), nullStr(f.Currency),
		nullInt(f.ResolvedAt), f.UpdatedAt, f.ID, f.ProjectID); err != nil {
		return Finding{}, fmt.Errorf("store: update finding state: %w", err)
	}
	if _, err := d.ExecContext(ctx, `
		INSERT INTO finding_events (finding_id, project_id, from_state, to_state, at)
		VALUES (?, ?, ?, ?, ?)`, f.ID, f.ProjectID, from, to, now); err != nil {
		return Finding{}, fmt.Errorf("store: insert finding event: %w", err)
	}
	return f, nil
}

// FindingEvents riwayat transisi satu temuan, terlama dulu.
func (d *DB) FindingEvents(ctx context.Context, projectID, id string) ([]FindingEvent, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT finding_id, from_state, to_state, at FROM finding_events
		WHERE finding_id = ? AND project_id = ? ORDER BY at ASC`, id, projectID)
	if err != nil {
		return nil, fmt.Errorf("store: finding events: %w", err)
	}
	defer rows.Close()
	var out []FindingEvent
	for rows.Next() {
		var e FindingEvent
		if err := rows.Scan(&e.FindingID, &e.FromState, &e.ToState, &e.At); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// FindingsBountyTotal total bounty temuan satu proyek (rollup UI).
func (d *DB) FindingsBountyTotal(ctx context.Context, projectID string) (int64, error) {
	var total int64
	err := d.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(bounty_amount), 0) FROM findings WHERE project_id = ?`,
		projectID).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("store: bounty total: %w", err)
	}
	return total, nil
}

// findingColumns daftar kolom SELECT satu baris temuan (dipakai
// GetFinding dan ListFindingsByProject — satu sumber kebenaran).
const findingColumns = `id, project_id, conversation_id, task_seq, title, severity,
	cvss_vector, vrt_id, cwe, asset, asset_id, platform, body_md, remediation_md,
	evidence, source_tool, state, submitted_at, platform_report_url,
	platform_report_id, bounty_amount, currency, resolved_at,
	created_at, updated_at`

// scanFinding memindai satu baris hasil ke struct.
func scanFinding(scan func(...any) error) (Finding, error) {
	var f Finding
	var convID, cvss, vrt, cwe, assetID, platform, rem, tool,
		reportURL, reportID, currency *string
	var taskSeq, submittedAt, bounty, resolvedAt *int64
	if err := scan(&f.ID, &f.ProjectID, &convID, &taskSeq, &f.Title, &f.Severity,
		&cvss, &vrt, &cwe, &f.Asset, &assetID, &platform, &f.BodyMD, &rem,
		&f.Evidence, &tool, &f.State, &submittedAt, &reportURL,
		&reportID, &bounty, &currency, &resolvedAt,
		&f.CreatedAt, &f.UpdatedAt); err != nil {
		return Finding{}, err
	}
	f.ConversationID, f.CVSSVector, f.VRTID, f.CWE = derefStr(convID), derefStr(cvss), derefStr(vrt), derefStr(cwe)
	f.AssetID = derefStr(assetID)
	f.Platform, f.RemediationMD, f.SourceTool = derefStr(platform), derefStr(rem), derefStr(tool)
	f.PlatformReportURL, f.PlatformReportID, f.Currency = derefStr(reportURL), derefStr(reportID), derefStr(currency)
	if submittedAt != nil {
		f.SubmittedAt = *submittedAt
	}
	if bounty != nil {
		f.BountyAmount = *bounty
	}
	if resolvedAt != nil {
		f.ResolvedAt = *resolvedAt
	}
	if f.State == "" {
		f.State = FindingDraft
	}
	if taskSeq != nil {
		f.TaskSeq = *taskSeq
	}
	return f, nil
}

// InsertFinding menyimpan temuan baru (id/waktu diisi bila kosong).
// Kolom lifecycle TIDAK di-insert: state default 'draft' dari schema,
// transisi selanjutnya hanya lewat UpdateFindingState.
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
	f.State = FindingDraft
	_, err := d.ExecContext(ctx, `
		INSERT INTO findings (id, project_id, conversation_id, task_seq, title,
			severity, cvss_vector, vrt_id, cwe, asset, asset_id, platform, body_md,
			remediation_md, evidence, source_tool, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.ID, f.ProjectID, nullStr(f.ConversationID), nullInt(f.TaskSeq), f.Title,
		f.Severity, nullStr(f.CVSSVector), nullStr(f.VRTID), nullStr(f.CWE),
		f.Asset, nullStr(f.AssetID), nullStr(f.Platform), f.BodyMD, nullStr(f.RemediationMD),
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
			cvss_vector=?, vrt_id=?, cwe=?, asset=?, asset_id=?, platform=?, body_md=?,
			remediation_md=?, evidence=?, source_tool=?, updated_at=?
		WHERE id=? AND project_id=?`,
		nullStr(f.ConversationID), nullInt(f.TaskSeq), f.Title, f.Severity,
		nullStr(f.CVSSVector), nullStr(f.VRTID), nullStr(f.CWE), f.Asset,
		nullStr(f.AssetID), nullStr(f.Platform), f.BodyMD, nullStr(f.RemediationMD), f.Evidence,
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
	row := d.QueryRowContext(ctx,
		`SELECT `+findingColumns+` FROM findings WHERE id = ? AND project_id = ?`, id, projectID)
	f, err := scanFinding(row.Scan)
	if err != nil {
		return Finding{}, fmt.Errorf("store: get finding: %w", err)
	}
	return f, nil
}

// ListFindingsByProject mengembalikan temuan satu proyek, terbaru dulu.
func (d *DB) ListFindingsByProject(ctx context.Context, projectID string, limit int) ([]Finding, error) {
	if limit <= 0 {
		limit = 500
	}
	rows, err := d.QueryContext(ctx,
		`SELECT `+findingColumns+` FROM findings WHERE project_id = ?
		ORDER BY updated_at DESC, id DESC LIMIT ?`, projectID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list findings: %w", err)
	}
	defer rows.Close()
	out := make([]Finding, 0, 16)
	for rows.Next() {
		f, err := scanFinding(rows.Scan)
		if err != nil {
			return nil, err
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
