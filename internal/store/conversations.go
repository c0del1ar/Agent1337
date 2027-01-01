package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/oklog/ulid/v2"
)

// Conversation adalah satu sesi percakapan.
type Conversation struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
	// WorkspaceID: proyek yang percakapan ini ikuti (PLAN/08 post-MVP
	// multi-workspace). Kosong = percakapan umum ("Tasks") tanpa proyek.
	WorkspaceID string `json:"workspaceId"`
	// Ephemeral menandai sesi Private: berjalan normal selama aktif,
	// tetapi seluruh state/artifact dibersihkan saat ditutup/restart.
	Ephemeral bool `json:"ephemeral,omitempty"`
}

// CreateConversation membuat percakapan baru (title kosong → diisi dari
// pesan pertama). workspaceID kosong = percakapan umum.
func (d *DB) CreateConversation(ctx context.Context, title, workspaceID string) (Conversation, error) {
	return d.createConversation(ctx, title, workspaceID, false)
}

// CreatePrivateConversation membuat percakapan ephemeral (sesi Private):
// lihat Ephemeral pada Conversation.
func (d *DB) CreatePrivateConversation(ctx context.Context, title, workspaceID string) (Conversation, error) {
	return d.createConversation(ctx, title, workspaceID, true)
}

func (d *DB) createConversation(ctx context.Context, title, workspaceID string, ephemeral bool) (Conversation, error) {
	now := time.Now().Unix()
	c := Conversation{ID: "c_" + ulid.Make().String(), Title: title, CreatedAt: now, UpdatedAt: now, WorkspaceID: workspaceID, Ephemeral: ephemeral}
	eph := 0
	if ephemeral {
		eph = 1
	}
	_, err := d.ExecContext(ctx, `
		INSERT INTO conversations (id, title, created_at, updated_at, workspace_id, ephemeral) VALUES (?, ?, ?, ?, ?, ?)`,
		c.ID, c.Title, c.CreatedAt, c.UpdatedAt, c.WorkspaceID, eph)
	if err != nil {
		return Conversation{}, fmt.Errorf("store: create conversation: %w", err)
	}
	return c, nil
}

// TouchConversation memperbarui updated_at (+ title bila belum berjudul).
func (d *DB) TouchConversation(ctx context.Context, id, title string) error {
	if title != "" {
		_, err := d.ExecContext(ctx, `
			UPDATE conversations SET updated_at = ?, title = CASE WHEN title = '' THEN ? ELSE title END
			WHERE id = ?`, time.Now().Unix(), title, id)
		return err
	}
	_, err := d.ExecContext(ctx, `UPDATE conversations SET updated_at = ? WHERE id = ?`, time.Now().Unix(), id)
	return err
}

// ListConversations terurut terbaru dulu.
func (d *DB) ListConversations(ctx context.Context, limit int) ([]Conversation, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT id, title, created_at, updated_at, workspace_id, ephemeral FROM conversations
		ORDER BY updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list conversations: %w", err)
	}
	defer rows.Close()
	out := make([]Conversation, 0, limit)
	for rows.Next() {
		var c Conversation
		var eph int
		if err := rows.Scan(&c.ID, &c.Title, &c.CreatedAt, &c.UpdatedAt, &c.WorkspaceID, &eph); err != nil {
			return nil, err
		}
		c.Ephemeral = eph != 0
		out = append(out, c)
	}
	return out, rows.Err()
}

// ListConversationsByWorkspace mengembalikan percakapan satu proyek
// (multi-workspace), terbaru dulu.
func (d *DB) ListConversationsByWorkspace(ctx context.Context, workspaceID string, limit int) ([]Conversation, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT id, title, created_at, updated_at, workspace_id, ephemeral FROM conversations
		WHERE workspace_id = ?
		ORDER BY updated_at DESC LIMIT ?`, workspaceID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list conversations by workspace: %w", err)
	}
	defer rows.Close()
	out := make([]Conversation, 0, limit)
	for rows.Next() {
		var c Conversation
		var eph int
		if err := rows.Scan(&c.ID, &c.Title, &c.CreatedAt, &c.UpdatedAt, &c.WorkspaceID, &eph); err != nil {
			return nil, err
		}
		c.Ephemeral = eph != 0
		out = append(out, c)
	}
	return out, rows.Err()
}

// DeleteConversation menghapus percakapan (cascade pesan; task
// conversation_id diset NULL; artifact file tetap — PLAN/06 §4).
func (d *DB) DeleteConversation(ctx context.Context, id string) error {
	res, err := d.ExecContext(ctx, `DELETE FROM conversations WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete conversation: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: conversation %s not found", id)
	}
	return nil
}

// Attachment adalah file target yang dilampirkan user (disalin ke
// workspace, immutable).
type Attachment struct {
	ID        string `json:"id"`
	Filename  string `json:"filename"`
	Path      string `json:"path"`
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"sizeBytes"`
	LineCount int64  `json:"lineCount,omitempty"`
	// Kind lampiran (M-A): "targets" (daftar host/URL) atau "sample"
	// (file untuk tool berbasis file). Default kolom: targets.
	Kind      string `json:"kind,omitempty"`
	CreatedAt int64  `json:"createdAt"`
}

// InsertAttachment merekam attachment.
func (d *DB) InsertAttachment(ctx context.Context, a Attachment) error {
	// Normalisasi kind: kosong = alur lama → "targets". Insert dengan
	// string kosong eksplisit menimpa DEFAULT kolom, jadi normalisasi
	// harus di sini, bukan diandalkan pada schema.
	if a.Kind == "" {
		a.Kind = "targets"
	}
	_, err := d.ExecContext(ctx, `
		INSERT INTO attachments (id, filename, path, sha256, size_bytes, line_count, kind, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.Filename, a.Path, a.SHA256, a.SizeBytes, a.LineCount, a.Kind, a.CreatedAt)
	if err != nil {
		return fmt.Errorf("store: insert attachment: %w", err)
	}
	return nil
}

// GetAttachment by ID.
func (d *DB) GetAttachment(ctx context.Context, id string) (Attachment, error) {
	var a Attachment
	err := d.QueryRowContext(ctx, `
		SELECT id, filename, path, sha256, size_bytes, line_count, COALESCE(kind, 'targets'), created_at
		FROM attachments WHERE id = ?`, id).
		Scan(&a.ID, &a.Filename, &a.Path, &a.SHA256, &a.SizeBytes, &a.LineCount, &a.Kind, &a.CreatedAt)
	if err == sql.ErrNoRows {
		return Attachment{}, fmt.Errorf("store: attachment %s not found", id)
	}
	return a, err
}

// GetAttachments by banyak ID (urut sesuai input).
func (d *DB) GetAttachments(ctx context.Context, ids []string) ([]Attachment, error) {
	out := make([]Attachment, 0, len(ids))
	for _, id := range ids {
		a, err := d.GetAttachment(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

// AttachmentReceipt is the display metadata for a file already added to a conversation.
type AttachmentReceipt struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	SizeBytes int64  `json:"sizeBytes"`
	Folder    bool   `json:"folder,omitempty"`
}

// ListConversationAttachmentReceipts reads metadata only. File access is
// checked separately when the user requests a preview.
func (d *DB) ListConversationAttachmentReceipts(ctx context.Context, conversationID string) ([]AttachmentReceipt, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT DISTINCT a.id, a.filename, a.size_bytes, COALESCE(a.kind, '') = 'folder'
		FROM messages m
		JOIN json_each(CASE WHEN json_valid(m.attachments) THEN m.attachments ELSE '[]' END) ref
		JOIN attachments a ON a.id = ref.value
		WHERE m.conversation_id = ? AND m.role = 'user' AND ref.type = 'text' AND typeof(ref.key) = 'integer'`,
		conversationID)
	if err != nil {
		return nil, fmt.Errorf("store: list attachment receipts: %w", err)
	}
	defer rows.Close()
	receipts := make([]AttachmentReceipt, 0)
	for rows.Next() {
		var receipt AttachmentReceipt
		if err := rows.Scan(&receipt.ID, &receipt.Name, &receipt.SizeBytes, &receipt.Folder); err != nil {
			return nil, err
		}
		receipts = append(receipts, receipt)
	}
	return receipts, rows.Err()
}

// GetConversationAttachmentIDs mengumpulkan SEMUA id attachment yang
// dirujuk pesan-pesan percakapan ini (urut kronologis, unik). Ini himpunan
// live-reference per PERCAKAPAN, bukan per giliran: file yang dilampirkan
// user di giliran sebelumnya tetap bisa dirujuk model sepanjang sesi —
// tetap himpunan tertutup milik user (tidak ada path sembarang).
func (d *DB) GetConversationAttachmentIDs(ctx context.Context, conversationID string) ([]string, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT attachments FROM messages
		WHERE conversation_id = ? AND attachments IS NOT NULL AND attachments != '[]'
		  AND submission_state NOT IN ('queued', 'canceled', 'interrupted', 'failed')
		ORDER BY created_at ASC, id ASC`, conversationID)
	if err != nil {
		return nil, fmt.Errorf("store: attachment ids percakapan: %w", err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	var out []string
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if raw == "" || raw == "null" {
			continue
		}
		var ids []string
		if err := json.Unmarshal([]byte(raw), &ids); err != nil {
			continue // baris rusak dilewati, jangan gagalkan seluruh giliran
		}
		for _, id := range ids {
			if id != "" && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	return out, rows.Err()
}

// GetConversation by ID.
func (d *DB) GetConversation(ctx context.Context, id string) (Conversation, error) {
	var c Conversation
	var eph int
	err := d.QueryRowContext(ctx, `
		SELECT id, title, created_at, updated_at, workspace_id, ephemeral FROM conversations WHERE id = ?`, id).
		Scan(&c.ID, &c.Title, &c.CreatedAt, &c.UpdatedAt, &c.WorkspaceID, &eph)
	if err == sql.ErrNoRows {
		return Conversation{}, fmt.Errorf("store: conversation %s not found", id)
	}
	c.Ephemeral = eph != 0
	return c, err
}
