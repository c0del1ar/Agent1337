package store

import (
	"context"
	"database/sql"
	"fmt"
)

// Status lifecycle agen (PLAN/11 §3.4).
const (
	AgentStatusIdle     = "idle"
	AgentStatusRunning  = "running"
	AgentStatusWaiting  = "waiting"
	AgentStatusDone     = "done"
	AgentStatusFailed   = "failed"
	AgentStatusCanceled = "canceled"
)

// Role agen.
const (
	AgentRoleOrchestrator = "orchestrator"
	AgentRoleWorker       = "worker"
)

// Kind pesan mailbox.
const (
	AgentMsgMessage  = "message"
	AgentMsgQuestion = "question"
	AgentMsgAnswer   = "answer"
	AgentMsgResult   = "result"
)

// Agent adalah satu node di pohon multi-agent.
type Agent struct {
	ID             string `json:"id"`
	ConversationID string `json:"conversationId"`
	RunID          string `json:"runId,omitempty"`
	// ParentID kosong untuk orchestrator.
	ParentID  *string `json:"parentId,omitempty"`
	Role      string  `json:"role"`
	Objective string  `json:"objective"`
	Status    string  `json:"status"`
	CreatedAt int64   `json:"createdAt"`
	Finished  *int64  `json:"finishedAt,omitempty"`

	// Result diisi dari agent_messages kind=result saat worker selesai;
	// disimpan di struct supaya collect() tidak perlu join kedua tabel.
	Result string `json:"result,omitempty"`
	// ErrorFilled alasan kegagalan worker (bukan isi pesan).
	FailReason string `json:"failReason,omitempty"`
}

// Terminal melapor apakah agen sudah berhenti (dipakai cap "aktif").
func (a Agent) Terminal() bool {
	switch a.Status {
	case AgentStatusDone, AgentStatusFailed, AgentStatusCanceled:
		return true
	}
	return false
}

// AgentMessage adalah satu entri mailbox.
type AgentMessage struct {
	ID        string `json:"id"`
	FromAgent string `json:"fromAgent"`
	ToAgent   string `json:"toAgent"`
	Kind      string `json:"kind"`
	Content   string `json:"content"`
	CreatedAt int64  `json:"createdAt"`
}

// InsertAgent menyimpan node agen baru.
func (d *DB) InsertAgent(ctx context.Context, a Agent) error {
	_, err := d.ExecContext(ctx, `
		INSERT INTO agents (id, conversation_id, parent_id, role, objective,
		                    status, created_at, finished_at, run_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.ConversationID, a.ParentID, a.Role, a.Objective,
		a.Status, a.CreatedAt, a.Finished, NullString(a.RunID))
	if err != nil {
		return fmt.Errorf("store: insert agent: %w", err)
	}
	return nil
}

// GetAgent mengembalikan satu agen by id.
func (d *DB) GetAgent(ctx context.Context, id string) (Agent, error) {
	var a Agent
	var finished sql.NullInt64
	err := d.QueryRowContext(ctx, `
		SELECT id, conversation_id, parent_id, role, objective, status,
		       created_at, finished_at, COALESCE(run_id, '')
		FROM agents WHERE id = ?`, id).
		Scan(&a.ID, &a.ConversationID, &a.ParentID, &a.Role, &a.Objective,
			&a.Status, &a.CreatedAt, &finished, &a.RunID)
	if err != nil {
		if err == sql.ErrNoRows {
			return Agent{}, fmt.Errorf("store: agent %q tidak ditemukan", id)
		}
		return Agent{}, fmt.Errorf("store: get agent: %w", err)
	}
	if finished.Valid {
		a.Finished = &finished.Int64
	}
	return a, nil
}

// SetAgentStatus memperbarui status + waktu selesai. finished_at diisi hanya
// SEKALI: COALESCE(finished_at, ?) mempertahankan waktu berhenti pertama.
// Kalau tidak, panggilan kedua (mis. recovery menandai agen stale) diam-diam
// menulis ulang durasi, dan "seberapa lama agen ini menggantung" jadi data
// yang tidak dipercaya.
func (d *DB) SetAgentStatus(ctx context.Context, id, status string, finishedAt *int64) error {
	_, err := d.ExecContext(ctx, `
		UPDATE agents
		SET status = ?,
		    finished_at = COALESCE(finished_at, ?)
		WHERE id = ?`, status, finishedAt, id)
	if err != nil {
		return fmt.Errorf("store: set agent status: %w", err)
	}
	return nil
}

// CountActiveAgents menghitung agen yang belum terminal dalam satu
// percakapan. Ini yang membatasi "maksimal 10 agen aktif" (PLAN/11 §3.3).
func (d *DB) CountActiveAgents(ctx context.Context, convID string) (int, error) {
	var n int
	err := d.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM agents
		WHERE conversation_id = ?
		  AND status IN (?, ?, ?)`,
		convID, AgentStatusIdle, AgentStatusRunning, AgentStatusWaiting).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("store: count active agents: %w", err)
	}
	return n, nil
}

// AgentDepth menghitung kedalaman agen di pohon. Orchestrator = 1.
// Dipakai untuk menegakkan cap kedalaman 3.
func (d *DB) AgentDepth(ctx context.Context, id string) (int, error) {
	depth := 0
	cur := id
	// Pohon yang rusak (parent hilang) tidak boleh membuat func ini
	// berputar tanpa henti; maxDepthWalk sengaja jauh di atas cap
	// kedalaman bisnis mana pun.
	const maxDepthWalk = 64
	for cur != "" && depth < maxDepthWalk {
		depth++
		var parent sql.NullString
		err := d.QueryRowContext(ctx, `SELECT parent_id FROM agents WHERE id = ?`, cur).
			Scan(&parent)
		if err != nil {
			if err == sql.ErrNoRows {
				return depth, nil // root yang hilang: hitung yang kita punya
			}
			return 0, fmt.Errorf("store: agent depth: %w", err)
		}
		if !parent.Valid {
			break
		}
		cur = parent.String
	}
	return depth, nil
}

// ListChildAgents mengembalikan anak langsung sebuah agen, urut lama→baru.
func (d *DB) ListChildAgents(ctx context.Context, parentID string) ([]Agent, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT id, conversation_id, parent_id, role, objective, status,
		       created_at, finished_at, COALESCE(run_id, '')
		FROM agents WHERE parent_id = ? ORDER BY created_at ASC`, parentID)
	if err != nil {
		return nil, fmt.Errorf("store: list child agents: %w", err)
	}
	return scanAgents(rows)
}

func scanAgents(rows *sql.Rows) ([]Agent, error) {
	defer rows.Close()
	out := []Agent{}
	for rows.Next() {
		var a Agent
		var finished sql.NullInt64
		if err := rows.Scan(&a.ID, &a.ConversationID, &a.ParentID, &a.Role,
			&a.Objective, &a.Status, &a.CreatedAt, &finished, &a.RunID); err != nil {
			return nil, fmt.Errorf("store: scan agent: %w", err)
		}
		if finished.Valid {
			a.Finished = &finished.Int64
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// InsertAgentMessage menempelkan satu pesan ke mailbox.
func (d *DB) InsertAgentMessage(ctx context.Context, m AgentMessage) error {
	_, err := d.ExecContext(ctx, `
		INSERT INTO agent_messages (id, from_agent, to_agent, kind, content, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		m.ID, m.FromAgent, m.ToAgent, m.Kind, m.Content, m.CreatedAt)
	if err != nil {
		return fmt.Errorf("store: insert agent message: %w", err)
	}
	return nil
}

// ListAgentMessages mengembalikan mailbox satu penerima secara kronologis.
func (d *DB) ListAgentMessages(ctx context.Context, toAgent string, limit int) ([]AgentMessage, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := d.QueryContext(ctx, `
		SELECT id, from_agent, to_agent, kind, content, created_at
		FROM agent_messages WHERE to_agent = ?
		ORDER BY created_at ASC, id ASC LIMIT ?`, toAgent, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list agent messages: %w", err)
	}
	defer rows.Close()
	out := []AgentMessage{}
	for rows.Next() {
		var m AgentMessage
		if err := rows.Scan(&m.ID, &m.FromAgent, &m.ToAgent, &m.Kind,
			&m.Content, &m.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan agent message: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// WorkerResult mengambil laporan akhir yang DIKIRIMKAN oleh satu worker
// (bukan yang dikirim kepadanya).
//
// Hasil worker beralamat ke INDUK-nya di mailbox, jadi pencarian harus
// memfilter from_agent. Mencari to_agent akan selalu kosong dan collect
// akan melaporkan worker yang jelas sudah selesai sebagai "tanpa hasil".
func (d *DB) WorkerResult(ctx context.Context, workerID string) (string, bool, error) {
	var content string
	err := d.QueryRowContext(ctx, `
		SELECT content FROM agent_messages
		WHERE from_agent = ? AND kind = ?
		ORDER BY created_at DESC, id DESC LIMIT 1`, workerID, AgentMsgResult).
		Scan(&content)
	if err != nil {
		if err == sql.ErrNoRows {
			return "", false, nil
		}
		return "", false, fmt.Errorf("store: worker result: %w", err)
	}
	return content, true, nil
}

// ListUnfinishedAgents mengembalikan agen yang bukan status terminal di SELURUH
// workspace. Dipakai saat startup untuk menandai worker yang mati bersama
// aplikasi sebagai canceled — tanpa ini, cap "10 aktif" akan terkunci selamanya
// karena agen)yang mati masih terhitung aktif.
func (d *DB) ListUnfinishedAgents(ctx context.Context) ([]Agent, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT id, conversation_id, parent_id, role, objective, status,
		       created_at, finished_at, COALESCE(run_id, '')
		FROM agents
		WHERE status NOT IN (?, ?, ?)
		ORDER BY created_at ASC`,
		AgentStatusDone, AgentStatusFailed, AgentStatusCanceled)
	if err != nil {
		return nil, fmt.Errorf("store: list unfinished agents: %w", err)
	}
	return scanAgents(rows)
}

// ListAgentsByConversation mengembalikan seluruh agen dalam satu percakapan,
// urut pembuatan. Dipakai untuk reconstructing pohon (UI §4) dan untuk
// enforcement cap, bukan hanya untuk debug.
func (d *DB) ListAgentsByConversation(ctx context.Context, convID string) ([]Agent, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT id, conversation_id, parent_id, role, objective, status,
		       created_at, finished_at, COALESCE(run_id, '')
		FROM agents WHERE conversation_id = ? ORDER BY created_at ASC, id ASC`, convID)
	if err != nil {
		return nil, fmt.Errorf("store: list agents by conversation: %w", err)
	}
	return scanAgents(rows)
}
