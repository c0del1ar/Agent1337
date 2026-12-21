package store

// Project-scoped evidence lookups. These queries stay bounded to one
// project and avoid scanning a fixed page of conversations, so evidence
// references remain resolvable in large projects.

import (
	"context"
	"database/sql"
	"fmt"
)

// AttachmentBelongsToProject reports whether attachmentID is referenced
// by any message in a conversation owned by projectID. It is an exact
// JSON-array membership check, not a LIKE substring match.
func (d *DB) AttachmentBelongsToProject(ctx context.Context, projectID, attachmentID string) (bool, error) {
	if projectID == "" || attachmentID == "" {
		return false, nil
	}
	var one int
	err := d.QueryRowContext(ctx, `
		SELECT 1
		FROM conversations c
		JOIN messages m ON m.conversation_id = c.id
		JOIN json_each(CASE WHEN json_valid(m.attachments) THEN m.attachments ELSE '[]' END) a
		WHERE c.workspace_id = ? AND a.value = ?
		LIMIT 1`, projectID, attachmentID).Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: attachment project lookup: %w", err)
	}
	return true, nil
}

// FindAttachmentConversation returns a project-owned conversation that
// references attachmentID, or "" when the attachment is not in the project.
func (d *DB) FindAttachmentConversation(ctx context.Context, projectID, attachmentID string) (string, error) {
	if projectID == "" || attachmentID == "" {
		return "", nil
	}
	var convID string
	err := d.QueryRowContext(ctx, `
		SELECT c.id
		FROM conversations c
		JOIN messages m ON m.conversation_id = c.id
		JOIN json_each(CASE WHEN json_valid(m.attachments) THEN m.attachments ELSE '[]' END) a
		WHERE c.workspace_id = ? AND a.value = ?
		LIMIT 1`, projectID, attachmentID).Scan(&convID)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: attachment conversation lookup: %w", err)
	}
	return convID, nil
}
