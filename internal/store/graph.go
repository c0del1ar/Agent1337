package store

// DAO graf aset persisten + graf eksplorasi + ledger coverage
// (migrasi 0013). Aset unik per (project, kind, value): recon berulang
// memperbarui baris yang sama (last_seen, meta digabung).

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"
)

// Asset satu simpul aset proyek.
type Asset struct {
	ID        string `json:"id"`
	ProjectID string `json:"projectId"`
	Kind      string `json:"kind"`
	Value     string `json:"value"`
	Host      string `json:"host,omitempty"`
	IP        string `json:"ip,omitempty"`
	Service   string `json:"service,omitempty"`
	Tech      string `json:"tech,omitempty"` // JSON array string
	FirstSeen int64  `json:"firstSeen"`
	LastSeen  int64  `json:"lastSeen"`
	MetaJSON  string `json:"metaJson,omitempty"`
}

// Asset kinds dikenal.
const (
	AssetHost    = "host"
	AssetIP      = "ip"
	AssetURL     = "url"
	AssetDomain  = "domain"
	AssetService = "service"
	AssetTech    = "tech"
	AssetOther   = "other"
)

// UpsertAsset menyisipkan aset baru atau memperbarui yang sudah ada
// (kunci: project_id, kind, value). Nilai dinormalisasi lowercase dan
// di-trim supaya "Example.com" dan "example.com" satu baris.
func (d *DB) UpsertAsset(ctx context.Context, a Asset) (Asset, error) {
	a.Value = strings.ToLower(strings.TrimSpace(a.Value))
	a.Kind = strings.ToLower(strings.TrimSpace(a.Kind))
	if a.Kind == "" {
		a.Kind = AssetOther
	}
	if a.Value == "" {
		return Asset{}, fmt.Errorf("store: asset value wajib diisi")
	}
	now := time.Now().Unix()
	existing, err := d.getAssetByKey(ctx, a.ProjectID, a.Kind, a.Value)
	switch {
	case err == nil:
		a.ID = existing.ID
		a.FirstSeen = existing.FirstSeen
		a.LastSeen = now
		if a.Host == "" {
			a.Host = existing.Host
		}
		if a.IP == "" {
			a.IP = existing.IP
		}
		if a.Service == "" {
			a.Service = existing.Service
		}
		if a.Tech == "" {
			a.Tech = existing.Tech
		}
		if a.MetaJSON == "" {
			a.MetaJSON = existing.MetaJSON
		}
		if _, err := d.ExecContext(ctx, `
			UPDATE assets SET host=?, ip=?, service=?, tech=?, last_seen=?, meta_json=?
			WHERE id=? AND project_id=?`,
			nullStr(a.Host), nullStr(a.IP), nullStr(a.Service), nullStr(a.Tech),
			a.LastSeen, nullStr(a.MetaJSON), a.ID, a.ProjectID); err != nil {
			return Asset{}, fmt.Errorf("store: update asset: %w", err)
		}
		return a, nil
	default:
		a.ID = "as_" + ulid.Make().String()
		a.FirstSeen, a.LastSeen = now, now
		if _, err := d.ExecContext(ctx, `
			INSERT INTO assets (id, project_id, kind, value, host, ip, service,
				tech, first_seen, last_seen, meta_json)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			a.ID, a.ProjectID, a.Kind, a.Value, nullStr(a.Host), nullStr(a.IP),
			nullStr(a.Service), nullStr(a.Tech), a.FirstSeen, a.LastSeen,
			nullStr(a.MetaJSON)); err != nil {
			return Asset{}, fmt.Errorf("store: insert asset: %w", err)
		}
		return a, nil
	}
}

func (d *DB) getAssetByKey(ctx context.Context, projectID, kind, value string) (Asset, error) {
	row := d.QueryRowContext(ctx, `
		SELECT id, project_id, kind, value, host, ip, service, tech,
			first_seen, last_seen, meta_json
		FROM assets WHERE project_id = ? AND kind = ? AND value = ?`,
		projectID, kind, value)
	return scanAssetRow(row.Scan)
}

func scanAssetRow(scan func(...any) error) (Asset, error) {
	var a Asset
	var host, ip, svc, tech, meta *string
	if err := scan(&a.ID, &a.ProjectID, &a.Kind, &a.Value, &host, &ip, &svc,
		&tech, &a.FirstSeen, &a.LastSeen, &meta); err != nil {
		return Asset{}, err
	}
	a.Host, a.IP, a.Service, a.Tech, a.MetaJSON = derefStr(host), derefStr(ip),
		derefStr(svc), derefStr(tech), derefStr(meta)
	return a, nil
}

// ListAssets daftar aset proyek, terbaru dulu.
func (d *DB) ListAssets(ctx context.Context, projectID string, limit int) ([]Asset, error) {
	if limit <= 0 {
		limit = 500
	}
	rows, err := d.QueryContext(ctx, `
		SELECT id, project_id, kind, value, host, ip, service, tech,
			first_seen, last_seen, meta_json
		FROM assets WHERE project_id = ?
		ORDER BY last_seen DESC, id DESC LIMIT ?`, projectID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list assets: %w", err)
	}
	defer rows.Close()
	out := make([]Asset, 0, 32)
	for rows.Next() {
		a, err := scanAssetRow(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// AssetCounts jumlah aset per kind (rollup UI).
func (d *DB) AssetCounts(ctx context.Context, projectID string) (map[string]int64, error) {
	rows, err := d.QueryContext(ctx,
		`SELECT kind, COUNT(*) FROM assets WHERE project_id = ? GROUP BY kind`, projectID)
	if err != nil {
		return nil, fmt.Errorf("store: asset counts: %w", err)
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var kind string
		var n int64
		if err := rows.Scan(&kind, &n); err != nil {
			return nil, err
		}
		out[kind] = n
	}
	return out, rows.Err()
}

// AssetEdge relasi antar aset.
type AssetEdge struct {
	ProjectID string `json:"projectId"`
	FromAsset string `json:"fromAsset"`
	ToAsset   string `json:"toAsset"`
	Relation  string `json:"relation"`
	CreatedAt int64  `json:"createdAt"`
}

// UpsertAssetEdge mencatat relasi aset (idempoten).
func (d *DB) UpsertAssetEdge(ctx context.Context, e AssetEdge) error {
	if e.Relation == "" {
		e.Relation = "other"
	}
	if e.CreatedAt == 0 {
		e.CreatedAt = time.Now().Unix()
	}
	_, err := d.ExecContext(ctx, `
		INSERT OR IGNORE INTO asset_edges (project_id, from_asset, to_asset, relation, created_at)
		VALUES (?, ?, ?, ?, ?)`, e.ProjectID, e.FromAsset, e.ToAsset, e.Relation, e.CreatedAt)
	if err != nil {
		return fmt.Errorf("store: upsert asset edge: %w", err)
	}
	return nil
}

// ListAssetEdges daftar relasi proyek.
func (d *DB) ListAssetEdges(ctx context.Context, projectID string, limit int) ([]AssetEdge, error) {
	if limit <= 0 {
		limit = 500
	}
	rows, err := d.QueryContext(ctx, `
		SELECT project_id, from_asset, to_asset, relation, created_at
		FROM asset_edges WHERE project_id = ? ORDER BY created_at ASC LIMIT ?`, projectID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list asset edges: %w", err)
	}
	defer rows.Close()
	var out []AssetEdge
	for rows.Next() {
		var e AssetEdge
		if err := rows.Scan(&e.ProjectID, &e.FromAsset, &e.ToAsset, &e.Relation, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// CoverageEntry satu baris ledger coverage (apa yang sudah diuji pada aset).
type CoverageEntry struct {
	ID         string `json:"id"`
	ProjectID  string `json:"projectId"`
	Asset      string `json:"asset"`
	Technique  string `json:"technique"`
	Status     string `json:"status"` // tested|finding|skipped|planned
	Note       string `json:"note,omitempty"`
	SourceTool string `json:"sourceTool,omitempty"`
	TaskID     string `json:"taskId,omitempty"`
	CreatedAt  int64  `json:"createdAt"`
	UpdatedAt  int64  `json:"updatedAt"`
}

// UpsertCoverage mencatat status coverage satu (project, asset, technique).
func (d *DB) UpsertCoverage(ctx context.Context, c CoverageEntry) (CoverageEntry, error) {
	asset := strings.ToLower(strings.TrimSpace(c.Asset))
	tech := strings.ToLower(strings.TrimSpace(c.Technique))
	if asset == "" || tech == "" {
		return CoverageEntry{}, fmt.Errorf("store: coverage butuh asset dan technique")
	}
	now := time.Now().Unix()
	row := d.QueryRowContext(ctx, `
		SELECT id, project_id, asset, technique, status, note, source_tool, task_id,
			created_at, updated_at
		FROM coverage_entries WHERE project_id = ? AND asset = ? AND technique = ?`,
		c.ProjectID, asset, tech)
	var existing CoverageEntry
	var note, tool, taskID *string
	err := row.Scan(&existing.ID, &existing.ProjectID, &existing.Asset, &existing.Technique,
		&existing.Status, &note, &tool, &taskID, &existing.CreatedAt, &existing.UpdatedAt)
	if err == nil {
		existing.Status = c.Status
		if c.Note != "" {
			existing.Note = c.Note
		}
		if c.SourceTool != "" {
			existing.SourceTool = c.SourceTool
		}
		if c.TaskID != "" {
			existing.TaskID = c.TaskID
		}
		existing.UpdatedAt = now
		if _, err := d.ExecContext(ctx, `
			UPDATE coverage_entries SET status=?, note=?, source_tool=?, task_id=?, updated_at=?
			WHERE id=? AND project_id=?`,
			existing.Status, nullStr(existing.Note), nullStr(existing.SourceTool),
			nullStr(existing.TaskID), existing.UpdatedAt, existing.ID, existing.ProjectID); err != nil {
			return CoverageEntry{}, fmt.Errorf("store: update coverage: %w", err)
		}
		return existing, nil
	}
	c.ID = "cv_" + ulid.Make().String()
	c.Asset, c.Technique = asset, tech
	if c.Status == "" {
		c.Status = "tested"
	}
	c.CreatedAt, c.UpdatedAt = now, now
	if _, err := d.ExecContext(ctx, `
		INSERT INTO coverage_entries (id, project_id, asset, technique, status,
			note, source_tool, task_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.ProjectID, c.Asset, c.Technique, c.Status, nullStr(c.Note),
		nullStr(c.SourceTool), nullStr(c.TaskID), c.CreatedAt, c.UpdatedAt); err != nil {
		return CoverageEntry{}, fmt.Errorf("store: insert coverage: %w", err)
	}
	return c, nil
}

// ListCoverage daftar ledger coverage proyek, terbaru dulu.
func (d *DB) ListCoverage(ctx context.Context, projectID string, limit int) ([]CoverageEntry, error) {
	if limit <= 0 {
		limit = 500
	}
	rows, err := d.QueryContext(ctx, `
		SELECT id, project_id, asset, technique, status, note, source_tool, task_id,
			created_at, updated_at
		FROM coverage_entries WHERE project_id = ?
		ORDER BY updated_at DESC, id DESC LIMIT ?`, projectID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list coverage: %w", err)
	}
	defer rows.Close()
	out := make([]CoverageEntry, 0, 32)
	for rows.Next() {
		var c CoverageEntry
		var note, tool, taskID *string
		if err := rows.Scan(&c.ID, &c.ProjectID, &c.Asset, &c.Technique, &c.Status,
			&note, &tool, &taskID, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		c.Note, c.SourceTool, c.TaskID = derefStr(note), derefStr(tool), derefStr(taskID)
		out = append(out, c)
	}
	return out, rows.Err()
}

// CoverageCounts ringkasan per status (rollup UI/assessment card).
func (d *DB) CoverageCounts(ctx context.Context, projectID string) (map[string]int64, error) {
	rows, err := d.QueryContext(ctx,
		`SELECT status, COUNT(*) FROM coverage_entries WHERE project_id = ? GROUP BY status`, projectID)
	if err != nil {
		return nil, fmt.Errorf("store: coverage counts: %w", err)
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var s string
		var n int64
		if err := rows.Scan(&s, &n); err != nil {
			return nil, err
		}
		out[s] = n
	}
	return out, rows.Err()
}
