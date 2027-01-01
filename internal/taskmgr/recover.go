package taskmgr

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Recover menandai task non-terminal dari proses sebelumnya sebagai
// failed(interrupted) — proses baru berarti mereka pasti mati — dan
// menyelesaikan folder .tmp agar artifact tidak hilang (PLAN/04 §7).
// Termasuk task paused: goroutine penjaganya tidak mewarisi proses baru.
// Restart penuh a-là-M4 bukan tujuan; pause/resume hanya hidup dalam satu
// sesi proses.
func (m *Manager) Recover() []string {
	ctx := context.Background()
	tasks, err := m.db.ListNonTerminalTasks(ctx)
	if err != nil {
		m.logger.Error("taskmgr: recovery query", "err", err)
		return nil
	}
	var recovered []string
	for _, row := range tasks {
		fin := time.Now().Unix()
		// Task yang masih menunggu persetujuan tidak pernah jalan, jadi
		// "interrupted" adalah keterangan yang salah: user memang tidak
		// pernah menyetujuinya. Tutup sebagai denied agar tidak menggantung.
		if row.Status == string(StatusPendingConfirmation) {
			reason := "not_approved_app_closed"
			updated, err := m.db.UpdateTaskStatusIfNonTerminal(ctx, row.ID, string(StatusCanceled), &reason, nil, &fin)
			if err != nil {
				m.logger.Error("taskmgr: recovery close pending gate", "task", row.ID, "err", err)
				continue
			}
			if !updated {
				m.logger.Warn("taskmgr: recovery skipped already-terminal task", "task", row.ID)
				continue
			}
			if err := m.db.SetGateDecision(ctx, row.ID, "denied", fin); err != nil {
				m.logger.Error("taskmgr: recovery gate decision", "task", row.ID, "err", err)
			}
			if row.RunID != "" {
				m.runs.PendingGateResolved(ctx, row.RunID, row.ID, row.Tool, "denied", reason)
			}
			if strings.HasSuffix(row.Workdir, ".tmp") {
				final := filepath.Join(filepath.Dir(row.Workdir), row.ID)
				if _, err := os.Stat(row.Workdir); err == nil {
					if err := os.Rename(row.Workdir, final); err != nil {
						m.logger.Error("taskmgr: recovery rename", "task", row.ID, "err", err)
					}
				}
			}
			m.logger.Warn("taskmgr: closed un-approved gated task on restart", "task", row.ID, "tool", row.Tool)
			recovered = append(recovered, row.ID)
			continue
		}
		reason := "interrupted"
		updated, err := m.db.UpdateTaskStatusIfNonTerminal(ctx, row.ID, string(StatusFailed), &reason, nil, &fin)
		if err != nil {
			m.logger.Error("taskmgr: recovery update", "task", row.ID, "err", err)
			continue
		}
		if !updated {
			m.logger.Warn("taskmgr: recovery skipped already-terminal task", "task", row.ID)
			continue
		}
		if row.RunID != "" {
			m.runs.TaskFinished(ctx, row.RunID, row.ID, row.Tool, string(StatusFailed), reason)
		}
		// Selesaikan folder .tmp → final (biarkan isi file).
		if strings.HasSuffix(row.Workdir, ".tmp") {
			final := filepath.Join(filepath.Dir(row.Workdir), row.ID)
			if _, err := os.Stat(row.Workdir); err == nil {
				if err := os.Rename(row.Workdir, final); err != nil {
					m.logger.Error("taskmgr: recovery rename", "task", row.ID, "err", err)
				}
			}
		}
		m.logger.Warn("taskmgr: recovered interrupted task", "task", row.ID, "tool", row.Tool)
		recovered = append(recovered, row.ID)
	}
	return recovered
}
