package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"
)

// ToolCallRecord merekam satu tool call dari assistant message.
type ToolCallRecord struct {
	ID   string         `json:"id"`
	Name string         `json:"name"`
	Args map[string]any `json:"args,omitempty"`
	// LeadText adalah teks yang mengalir pada iterasi model SEBELUM
	// tool call ini diminta (narasi "saya cek X dulu"). Disimpan pada
	// call PERTAMA tiap iterasi supaya UI bisa merender timeline
	// terjalin — teks, tool, teks — persis urutan keputusan model,
	// bukan blok langkah terpisah di atas jawaban. Kosong pada call
	// berikutnya dalam iterasi yang sama (teksnya identik, render
	// sekali) dan pada model yang memanggil tool tanpa narasi.
	LeadText string `json:"leadText,omitempty"`
}

// ToolResultRecord merekam hasil satu tool call (ringkasan, bukan raw).
type ToolResultRecord struct {
	ID        string          `json:"id"`
	Status    string          `json:"status"` // ok|rejected|error
	TaskID    string          `json:"taskId,omitempty"`
	Summary   json.RawMessage `json:"summary,omitempty"`
	Artifacts []Artifact      `json:"artifacts,omitempty"`
	Error     string          `json:"error,omitempty"`
}

// Message adalah satu pesan percakapan.
type Message struct {
	ID             string `json:"id"`
	ConversationID string `json:"conversationId"`
	RunID          string `json:"runId,omitempty"`
	Role           string `json:"role"` // user|assistant|system_error
	Content        string `json:"content"`
	// Reasoning: thinking model (reasoning_content) untuk baris assistant —
	// tampil di UI sebagai blok "Thoughts", bukan bagian dari jawaban.
	Reasoning   string             `json:"reasoning,omitempty"`
	ToolCalls   []ToolCallRecord   `json:"toolCalls,omitempty"`
	ToolResults []ToolResultRecord `json:"toolResults,omitempty"`
	Attachments []string           `json:"attachments,omitempty"`
	// ErrorKind klasifikasi error backend untuk system_error (auth|quota|
	// rate_limit|network|interrupted|provider|unknown).
	ErrorKind string `json:"errorKind,omitempty"`
	CreatedAt int64  `json:"createdAt"`
}

// InsertMessage menyimpan pesan.
func (d *DB) InsertMessage(ctx context.Context, m Message) error {
	tc, tr, att := "[]", "[]", "[]"
	if len(m.ToolCalls) > 0 {
		if b, err := json.Marshal(m.ToolCalls); err == nil {
			tc = string(b)
		}
	}
	if len(m.ToolResults) > 0 {
		if b, err := json.Marshal(m.ToolResults); err == nil {
			tr = string(b)
		}
	}
	if len(m.Attachments) > 0 {
		if b, err := json.Marshal(m.Attachments); err == nil {
			att = string(b)
		}
	}
	if m.ID == "" {
		m.ID = "m_" + ulid.Make().String()
	}
	if m.CreatedAt == 0 {
		m.CreatedAt = time.Now().Unix()
	}
	_, err := d.ExecContext(ctx, `
		INSERT INTO messages (id, conversation_id, role, content, reasoning, tool_calls, tool_results, attachments, error_kind, run_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.ConversationID, m.Role, m.Content, m.Reasoning, tc, tr, att, m.ErrorKind, NullString(m.RunID), m.CreatedAt)
	if err != nil {
		return fmt.Errorf("store: insert message: %w", err)
	}
	return nil
}

// ListMessages mengembalikan pesan percakapan terurut naik.
func (d *DB) ListMessages(ctx context.Context, conversationID string) ([]Message, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT id, conversation_id, role, content,
		       COALESCE(reasoning, ''),
		       COALESCE(tool_calls, '[]'),
		       COALESCE(tool_results, '[]'),
		       COALESCE(attachments, '[]'),
		       COALESCE(error_kind, ''),
		       COALESCE(run_id, ''),
		       created_at
		FROM messages WHERE conversation_id = ? ORDER BY created_at ASC, id ASC`, conversationID)
	if err != nil {
		return nil, fmt.Errorf("store: list messages: %w", err)
	}
	defer rows.Close()
	out := make([]Message, 0, 16)
	for rows.Next() {
		var m Message
		var tc, tr, att string
		if err := rows.Scan(&m.ID, &m.ConversationID, &m.Role, &m.Content, &m.Reasoning, &tc, &tr, &att, &m.ErrorKind, &m.RunID, &m.CreatedAt); err != nil {
			return nil, err
		}
		if tc != "" && tc != "null" {
			_ = json.Unmarshal([]byte(tc), &m.ToolCalls)
		}
		if tr != "" && tr != "null" {
			_ = json.Unmarshal([]byte(tr), &m.ToolResults)
		}
		if att != "" && att != "null" {
			_ = json.Unmarshal([]byte(att), &m.Attachments)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ListUserMessageContents mengembalikan isi pesan user percakapan ini,
// terurut naik. Hanya kolom content yang dibaca: dipakai gateway untuk
// memeriksa apakah sebuah path pernah DIKETIK user (sumber otoritas path
// di luar lampiran), jadi memuat tool_calls/attachments tidak perlu.
func (d *DB) ListUserMessageContents(ctx context.Context, conversationID string) ([]string, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT content FROM messages
		WHERE conversation_id = ? AND role = 'user'
		ORDER BY created_at ASC, id ASC`, conversationID)
	if err != nil {
		return nil, fmt.Errorf("store: list user messages: %w", err)
	}
	defer rows.Close()
	out := make([]string, 0, 16)
	for rows.Next() {
		var content string
		if err := rows.Scan(&content); err != nil {
			return nil, err
		}
		if content != "" {
			out = append(out, content)
		}
	}
	return out, rows.Err()
}

// DeleteMessage menghapus satu pesan. Dipakai saat user membatalkan
// giliran yang masih antre: pesannya sudah masuk riwayat sejak antrean
// dibuat, jadi pembatalan antrean harus menghapusnya juga — kalau tidak,
// percakapan akan menyimpan pesan yang sudah dibatalkan dan tidak akan
// pernah dibalas.
func (d *DB) DeleteMessage(ctx context.Context, id string) error {
	if _, err := d.ExecContext(ctx, `DELETE FROM messages WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: delete message: %w", err)
	}
	return nil
}

// SearchConversationIDsByContent mengembalikan id percakapan yang
// memiliki pesan dengan isi cocok query (LIKE, case-insensitive), untuk
// pencarian sidebar yang juga menjangkau isi chat (F29).
func (d *DB) SearchConversationIDsByContent(ctx context.Context, query string, limit int) ([]string, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := d.QueryContext(ctx, `
		SELECT DISTINCT conversation_id FROM messages
		WHERE content LIKE ? COLLATE NOCASE
		LIMIT ?`, "%"+q+"%", limit)
	if err != nil {
		return nil, fmt.Errorf("store: search messages: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
