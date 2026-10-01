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
// Tidak ada resume di MVP (M4); restart = task baru via chat.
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
		reason := "interrupted"
		if err := m.db.UpdateTaskStatus(ctx, row.ID, string(StatusFailed), &reason, nil, &fin); err != nil {
			m.logger.Error("taskmgr: recovery update", "task", row.ID, "err", err)
			continue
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
