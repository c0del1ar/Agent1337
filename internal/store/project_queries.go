package store

import (
	"context"
	"database/sql"
	"fmt"
)

// ProjectArtifactRow is an artifact joined to its task/Run/conversation
// provenance for project-scoped Workbench queries.
type ProjectArtifactRow struct {
	Artifact
	Tool           string `json:"tool,omitempty"`
	TaskStatus     string `json:"taskStatus,omitempty"`
	RunID          string `json:"runId,omitempty"`
	ConversationID string `json:"conversationId,omitempty"`
	ConvProjectID  string `json:"-"`
	RunProjectID   string `json:"-"`
}

const projectArtifactColumns = `
	a.id, a.task_id, a.name, a.path, a.kind, a.size_bytes, a.entries, a.created_at,
	COALESCE(t.tool, ''), COALESCE(t.status, ''), COALESCE(t.run_id, ''),
	COALESCE(t.conversation_id, ''), COALESCE(c.workspace_id, ''), COALESCE(r.project_id, '')`

const projectArtifactJoins = `
	FROM artifacts a
	LEFT JOIN tasks t ON t.id = a.task_id
	LEFT JOIN conversations c ON c.id = t.conversation_id
	LEFT JOIN runs r ON r.id = t.run_id`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanProjectArtifact(sc rowScanner) (ProjectArtifactRow, error) {
	var row ProjectArtifactRow
	err := sc.Scan(
		&row.ID, &row.TaskID, &row.Name, &row.Path, &row.Kind, &row.SizeBytes,
		&row.Entries, &row.CreatedAt, &row.Tool, &row.TaskStatus, &row.RunID,
		&row.ConversationID, &row.ConvProjectID, &row.RunProjectID,
	)
	return row, err
}

// ListProjectArtifacts returns artifacts produced by tasks belonging to one
// project, newest first. A task with contradictory conversation/Run project
// ownership is excluded rather than leaked across projects.
func (d *DB) ListProjectArtifacts(ctx context.Context, projectID string, limit int) ([]ProjectArtifactRow, error) {
	if limit <= 0 {
		limit = 200
	}
	if limit > 500 {
		limit = 500
	}
	rows, err := d.QueryContext(ctx,
		`SELECT `+projectArtifactColumns+projectArtifactJoins+`
		WHERE (
			(c.workspace_id = ? AND (r.id IS NULL OR r.project_id = '' OR r.project_id = ?))
			OR
			(r.project_id = ? AND (c.id IS NULL OR c.workspace_id = '' OR c.workspace_id = ?))
		)
		ORDER BY a.created_at DESC, a.id DESC LIMIT ?`,
		projectID, projectID, projectID, projectID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list project artifacts: %w", err)
	}
	defer rows.Close()
	out := make([]ProjectArtifactRow, 0, minInt(limit, 32))
	for rows.Next() {
		row, err := scanProjectArtifact(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// ListConversationArtifacts returns artifacts whose producing task belongs
// to the requested conversation, even when that conversation has no project.
func (d *DB) ListConversationArtifacts(ctx context.Context, convID string) ([]ProjectArtifactRow, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+projectArtifactColumns+projectArtifactJoins+`
		WHERE t.conversation_id = ?
			AND (r.id IS NULL OR (r.conversation_id = t.conversation_id
				AND (r.project_id = '' OR r.project_id = c.workspace_id)))
		ORDER BY a.created_at DESC`, convID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var artifacts []ProjectArtifactRow
	for rows.Next() {
		row, err := scanProjectArtifact(rows)
		if err != nil {
			return nil, err
		}
		artifacts = append(artifacts, row)
	}
	return artifacts, rows.Err()
}

// GetArtifactProvenance resolves one artifact and its task/Run/conversation
// ownership metadata. Callers validate project containment and ownership.
func (d *DB) GetArtifactProvenance(ctx context.Context, artifactID string) (ProjectArtifactRow, error) {
	row, err := scanProjectArtifact(d.QueryRowContext(ctx,
		`SELECT `+projectArtifactColumns+projectArtifactJoins+` WHERE a.id = ?`, artifactID))
	if err == sql.ErrNoRows {
		return ProjectArtifactRow{}, fmt.Errorf("store: artifact %s not found", artifactID)
	}
	if err != nil {
		return ProjectArtifactRow{}, fmt.Errorf("store: get artifact provenance: %w", err)
	}
	return row, nil
}

// ListProjectTaskIDs returns recent task IDs belonging to one project using
// the same ownership rules as project artifacts.
func (d *DB) ListProjectTaskIDs(ctx context.Context, projectID string, limit int) ([]string, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	rows, err := d.QueryContext(ctx, `
		SELECT t.id
		FROM tasks t
		LEFT JOIN conversations c ON c.id = t.conversation_id
		LEFT JOIN runs r ON r.id = t.run_id
		WHERE (
			(c.workspace_id = ? AND (r.id IS NULL OR r.project_id = '' OR r.project_id = ?))
			OR
			(r.project_id = ? AND (c.id IS NULL OR c.workspace_id = '' OR c.workspace_id = ?))
		)
		ORDER BY t.created_at DESC, t.id DESC LIMIT ?`,
		projectID, projectID, projectID, projectID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list project tasks: %w", err)
	}
	defer rows.Close()
	out := make([]string, 0, minInt(limit, 32))
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
