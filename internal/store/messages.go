package store

import (
	"context"
	"database/sql"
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
type MessageInput struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Text      string `json:"text,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

type Message struct {
	ID              string         `json:"id"`
	ConversationID  string         `json:"conversationId"`
	SubmissionID    string         `json:"submissionId,omitempty"`
	SubmissionState string         `json:"submissionState,omitempty"`
	ResponseState   string         `json:"responseState,omitempty"`
	Inputs          []MessageInput `json:"inputs,omitempty"`
	RunID           string         `json:"runId,omitempty"`
	Role            string         `json:"role"` // user|assistant|system_error
	Content         string         `json:"content"`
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
	return insertMessage(ctx, d, m)
}

type messageWriter interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func insertMessage(ctx context.Context, writer messageWriter, m Message) error {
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
	inputs, err := json.Marshal(m.Inputs)
	if err != nil {
		return err
	}
	_, err = writer.ExecContext(ctx, `
		INSERT INTO messages (id, conversation_id, role, content, reasoning, tool_calls, tool_results,
			attachments, error_kind, run_id, created_at, submission_id, submission_state, inputs_json, response_state)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.ConversationID, m.Role, m.Content, m.Reasoning, tc, tr, att, m.ErrorKind,
		NullString(m.RunID), m.CreatedAt, NullString(m.SubmissionID), m.SubmissionState, string(inputs), m.ResponseState)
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
		       created_at, COALESCE(submission_id, ''), submission_state, inputs_json, response_state
		FROM messages WHERE conversation_id = ? ORDER BY created_at ASC, id ASC`, conversationID)
	if err != nil {
		return nil, fmt.Errorf("store: list messages: %w", err)
	}
	defer rows.Close()
	out := make([]Message, 0, 16)
	for rows.Next() {
		var m Message
		var tc, tr, att, inputs string
		if err := rows.Scan(&m.ID, &m.ConversationID, &m.Role, &m.Content, &m.Reasoning, &tc, &tr, &att, &m.ErrorKind, &m.RunID, &m.CreatedAt, &m.SubmissionID, &m.SubmissionState, &inputs, &m.ResponseState); err != nil {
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
		_ = json.Unmarshal([]byte(inputs), &m.Inputs)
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
		  AND submission_state NOT IN ('queued', 'canceled', 'interrupted', 'failed')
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

// SubmissionMessageID looks up an accepted submission, including terminal ones.
func (d *DB) SubmissionMessageID(ctx context.Context, convID, submissionID string) (string, int64, error) {
	var id string
	var createdAt int64
	err := d.QueryRowContext(ctx, `SELECT id, created_at FROM messages WHERE conversation_id = ? AND submission_id = ?`,
		convID, submissionID).Scan(&id, &createdAt)
	if err == sql.ErrNoRows {
		return "", 0, nil
	}
	return id, createdAt, err
}

// SetSubmissionState records queue lifecycle without changing legacy message rows.
func (d *DB) SetSubmissionState(ctx context.Context, id, state string) error {
	_, err := d.ExecContext(ctx, `UPDATE messages SET submission_state = ? WHERE id = ? AND submission_state <> ''`, state, id)
	return err
}

func (d *DB) InterruptChatSubmissions(ctx context.Context) error {
	_, err := d.ExecContext(ctx, `UPDATE messages SET submission_state = 'interrupted' WHERE submission_state IN ('queued', 'started')`)
	return err
}

// CommitChatResponse saves the response and its Run outcome as a single durable change.
func (d *DB) CommitChatResponse(ctx context.Context, m Message, status string) error {
	if m.RunID == "" {
		return d.InsertMessage(ctx, m)
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM runs WHERE id = ? AND conversation_id = ?`, m.RunID, m.ConversationID).Scan(&current); err != nil {
		return err
	}
	if !ValidRunTransition(current, status) || RunTerminal(current) {
		return fmt.Errorf("store: cannot save chat response from run state %s", current)
	}
	if err := insertMessage(ctx, tx, m); err != nil {
		return err
	}
	var finishedAt *int64
	if RunTerminal(status) {
		now := time.Now().Unix()
		finishedAt = &now
	}
	outcome, err := json.Marshal(map[string]string{"reason": m.ResponseState, "messageId": m.ID})
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE runs SET status = ?, outcome_json = ?, finished_at = ?
		WHERE id = ?`, status, string(outcome), finishedAt, m.RunID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE messages SET submission_state = 'finished'
		WHERE submission_state = 'started' AND id = (SELECT initiating_message_id FROM runs WHERE id = ?)`, m.RunID); err != nil {
		return err
	}
	return tx.Commit()
}
