// Package housekeeping menjalankan retensi & kebersihan workspace
// (PLAN/06 §5): prune task_logs lama di DB, dan menyapu folder Results
// yatim — folder kerja tanpa baris task sama sekali (sisa crash sebelum
// task tercatat, atau DB yang dibangun ulang). Housekeeping berjalan
// saat app start lalu tiap 24 jam.
//
// Aturan keamanan sweep: folder HANYA dihapus bila tidak ada baris task
// dengan id atau workdir yang cocok. Task yang masih hidup (queued/
// running) punya baris, jadi folder .tmp-nya aman; file task.log yang
// lengkap juga tak tersentuh (retensi file = selamanya, §5).
package housekeeping

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agent1337/internal/store"
)

// LogRetention adalah batas umur baris task_logs di DB. File task.log
// di workdir tidak pernah diprune (D5: investigasi tetap bisa dari file).
const LogRetention = 7 * 24 * time.Hour

// Interval adalah jeda antar putaran housekeeping (PLAN/06 §5:
// "app start + every 24 hours").
const Interval = 24 * time.Hour

// Result ringkasan satu putaran.
type Result struct {
	PrunedLogs  int64 // baris task_logs dihapus
	RemovedDirs int   // folder Results yatim dihapus
}

// Start menjalankan satu putaran segera lalu tiap Interval sampai ctx
// selesai. Panic goroutine tidak boleh membunuh app: error dicatat.
func Start(ctx context.Context, db *store.DB, workspace string, logger *slog.Logger) {
	if logger == nil {
		logger = slog.Default()
	}
	go func() {
		runOnce := func() {
			res, err := Run(ctx, db, workspace)
			if err != nil {
				logger.Error("housekeeping: run", "err", err)
				return
			}
			if res.PrunedLogs > 0 || res.RemovedDirs > 0 {
				logger.Info("housekeeping: done",
					"prunedLogs", res.PrunedLogs, "removedDirs", res.RemovedDirs)
			}
		}
		runOnce()
		ticker := time.NewTicker(Interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				runOnce()
			}
		}
	}()
}

// Run menjalankan satu putaran housekeeping secara sinkron.
func Run(ctx context.Context, db *store.DB, workspace string) (Result, error) {
	var res Result

	pruned, err := db.PruneLogsOlderThan(ctx, time.Now().Add(-LogRetention).Unix())
	if err != nil {
		return res, err
	}
	res.PrunedLogs = pruned

	removed, err := sweepOrphans(ctx, db, workspace)
	if err != nil {
		return res, err
	}
	res.RemovedDirs = removed
	return res, nil
}

// sweepOrphans menghapus folder <workspace>/Results/<tanggal>/<task>[.tmp]
// yang tidak punya baris task sama sekali.
func sweepOrphans(ctx context.Context, db *store.DB, workspace string) (int, error) {
	days, err := os.ReadDir(filepath.Join(workspace, "Results"))
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil // workspace belum pernah menjalankan task
		}
		return 0, err
	}

	// Snapshot id + workdir semua task. Volume kecil (rubah ribuan);
	// cukup untuk satu SELECT.
	ids := map[string]bool{}
	workdirs := map[string]bool{}
	rows, err := db.QueryContext(ctx, `SELECT id, workdir FROM tasks`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, workdir string
		if err := rows.Scan(&id, &workdir); err != nil {
			return 0, err
		}
		ids[id] = true
		workdirs[filepath.Clean(workdir)] = true
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}

	removed := 0
	for _, day := range days {
		if !day.IsDir() {
			continue
		}
		dayPath := filepath.Join(workspace, "Results", day.Name())
		entries, err := os.ReadDir(dayPath)
		if err != nil {
			continue // folder tanggal dibuang user / permission — biarkan
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			dirPath := filepath.Join(dayPath, e.Name())
			id := strings.TrimSuffix(e.Name(), ".tmp")
			if ids[id] || workdirs[filepath.Clean(dirPath)] {
				continue // task-nya ada di DB — milik Recover/taskmgr
			}
			if err := os.RemoveAll(dirPath); err != nil {
				continue // gagal hapus satu folder tidak membatalkan sweep
			}
			removed++
		}
	}
	return removed, nil
}
