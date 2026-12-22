package store

// Sesi Private/Ephemeral: purge seluruh state percakapan ephemeral dari
// DB (pesan, task + result/log/artifact, attachment row, traffic flow,
// compaction, exploration node) dan kembalikan daftar workdir task untuk
// dihapus pemanggil. File asli lampiran TIDAK dihapus — attachment adalah
// live-reference ke file milik user (tidak pernah disalin app).

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

// EphemeralPurgeReport merangkum apa yang dihapus untuk satu percakapan
// ephemeral. Workdirs dihapus pemanggil (store tidak menyentuh disk).
type EphemeralPurgeReport struct {
	Workdirs      []string
	AttachmentIDs []string
	Tasks         int
	TrafficFlows  int
	Messages      int
}

// ListEphemeralConversationIDs mengembalikan seluruh id percakapan
// ephemeral yang tersisa (startup/shutdown purge).
func (d *DB) ListEphemeralConversationIDs(ctx context.Context) ([]string, error) {
	rows, err := d.QueryContext(ctx, `SELECT id FROM conversations WHERE ephemeral = 1`)
	if err != nil {
		return nil, fmt.Errorf("store: list ephemeral conversations: %w", err)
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

// PurgeEphemeralConversation menghapus seluruh state milik percakapan
// ephemeral dalam satu transaksi. Percakapan non-ephemeral ditolak —
// jalur ini hanya untuk sesi Private.
func (d *DB) PurgeEphemeralConversation(ctx context.Context, id string) (EphemeralPurgeReport, error) {
	var rep EphemeralPurgeReport
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return rep, fmt.Errorf("store: begin purge: %w", err)
	}
	defer tx.Rollback()

	var eph int
	if err := tx.QueryRowContext(ctx, `SELECT ephemeral FROM conversations WHERE id = ?`, id).Scan(&eph); err != nil {
		if err == sql.ErrNoRows {
			return rep, fmt.Errorf("store: conversation %s not found", id)
		}
		return rep, err
	}
	if eph == 0 {
		return rep, fmt.Errorf("store: conversation %s bukan sesi private", id)
	}

	// Attachment yang dirujuk pesan percakapan ini.
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages WHERE conversation_id = ?`, id).Scan(&rep.Messages); err != nil {
		return rep, err
	}
	attRows, err := tx.QueryContext(ctx, `
		SELECT attachments FROM messages
		WHERE conversation_id = ? AND attachments IS NOT NULL AND attachments != '[]'`, id)
	if err != nil {
		return rep, err
	}
	seen := map[string]bool{}
	for attRows.Next() {
		var raw string
		if err := attRows.Scan(&raw); err != nil {
			attRows.Close()
			return rep, err
		}
		var ids []string
		if json.Unmarshal([]byte(raw), &ids) != nil {
			continue
		}
		for _, aid := range ids {
			if aid != "" && !seen[aid] {
				seen[aid] = true
				rep.AttachmentIDs = append(rep.AttachmentIDs, aid)
			}
		}
	}
	if err := attRows.Err(); err != nil {
		attRows.Close()
		return rep, err
	}
	attRows.Close()

	// Workdir task + jumlah task.
	taskRows, err := tx.QueryContext(ctx, `SELECT workdir FROM tasks WHERE conversation_id = ?`, id)
	if err != nil {
		return rep, err
	}
	for taskRows.Next() {
		var wd string
		if err := taskRows.Scan(&wd); err != nil {
			taskRows.Close()
			return rep, err
		}
		if wd != "" {
			rep.Workdirs = append(rep.Workdirs, wd)
		}
		rep.Tasks++
	}
	if err := taskRows.Err(); err != nil {
		taskRows.Close()
		return rep, err
	}
	taskRows.Close()

	// Traffic flow + tautan finding_traffic.
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM traffic_flows WHERE conversation_id = ?`, id).Scan(&rep.TrafficFlows); err != nil {
		return rep, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM finding_traffic WHERE flow_id IN (SELECT id FROM traffic_flows WHERE conversation_id = ?)`, id); err != nil {
		return rep, fmt.Errorf("store: purge finding_traffic: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM traffic_flows WHERE conversation_id = ?`, id); err != nil {
		return rep, fmt.Errorf("store: purge traffic_flows: %w", err)
	}

	for _, aid := range rep.AttachmentIDs {
		if _, err := tx.ExecContext(ctx, `DELETE FROM attachments WHERE id = ?`, aid); err != nil {
			return rep, fmt.Errorf("store: purge attachment: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM compaction WHERE conversation_id = ?`, id); err != nil && !isNoSuchTable(err) {
		return rep, fmt.Errorf("store: purge compaction: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM exploration_nodes WHERE conversation_id = ?`, id); err != nil && !isNoSuchTable(err) {
		return rep, fmt.Errorf("store: purge exploration_nodes: %w", err)
	}
	// Temuan tetap milik proyek; lepaskan tautan ke percakapan ephemeral
	// supaya tidak ada referensi yatim.
	if _, err := tx.ExecContext(ctx, `UPDATE findings SET conversation_id = NULL WHERE conversation_id = ?`, id); err != nil && !isNoSuchTable(err) {
		return rep, fmt.Errorf("store: detach findings: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM tasks WHERE conversation_id = ?`, id); err != nil {
		return rep, fmt.Errorf("store: purge tasks: %w", err)
	}
	// Run rows and their timeline belong to the private session and must not
	// survive after the ephemeral conversation is discarded.
	if _, err := tx.ExecContext(ctx, `DELETE FROM runs WHERE conversation_id = ?`, id); err != nil {
		return rep, fmt.Errorf("store: purge runs: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM conversations WHERE id = ?`, id); err != nil {
		return rep, fmt.Errorf("store: purge conversation: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return rep, fmt.Errorf("store: commit purge: %w", err)
	}
	return rep, nil
}

func isNoSuchTable(err error) bool {
	return err != nil && (containsFold(err.Error(), "no such table") || containsFold(err.Error(), "does not exist"))
}

func containsFold(s, sub string) bool {
	if len(sub) == 0 {
		return true
	}
	for i := 0; i+len(sub) <= len(s); i++ {
		match := true
		for j := 0; j < len(sub); j++ {
			a, b := s[i+j], sub[j]
			if a >= 'A' && a <= 'Z' {
				a += 'a' - 'A'
			}
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if a != b {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}
