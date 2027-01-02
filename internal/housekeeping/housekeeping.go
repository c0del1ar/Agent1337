// Package housekeeping menjalankan retensi & kebersihan workspace
// (PLAN/06 §5): prune task_logs lama di DB, dan menyapu folder Results
// yatim — folder kerja tanpa baris task sama sekali (sisa crash sebelum
// task tercatat, atau DB yang dibangun ulang). Housekeeping berjalan
// saat app start lalu tiap 24 jam.
//
// Aturan keamanan sweep: folder HANYA dihapus bila (a) tidak ada baris
// task dengan id atau workdir yang cocok, DAN (b) umurnya melewati
// OrphanGrace. Syarat (b) menutup balapan dengan taskmgr.create():
// folder kerja dibuat (MkdirAll) SEBELUM baris task-nya di-commit, dan
// di jendela singkat itu folder tampak yatim padahal task sedang lahir
// (terbukti sebagai kegagalan CI macOS/Windows). Yatim sungguhan — sisa
// crash — selalu lebih tua dari grace, jadi tidak ada yang lolos sapu.
// Task yang masih hidup (queued/running) punya baris, jadi folder
// .tmp-nya aman; file task.log yang lengkap juga tak tersentuh
// (retensi file = selamanya, §5).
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

// OrphanGrace adalah umur minimum folder sebelum boleh disapu sebagai
// yatim. Folder kerja dibuat (MkdirAll) SEBELUM baris task di-commit —
// di jendela itu folder sah tampak tanpa baris; tanpa grace, sweep
// menghapus folder task yang sedang lahir (balapan yang menggagalkan
// CI macOS/Windows: task failed 0.2s setelah submit). Yatim sungguhan
// selalu lebih tua dari grace, jadi tidak ada pembersihan yang hilang.
const OrphanGrace = 5 * time.Minute

// ReportRetention adalah jumlah report TERBARU yang dipertahankan per
// proyek di tabel `reports` (riwayat + snapshot compare). File HTML di
// disk tidak pernah dihapus oleh housekeeping — deliverable milik user.
// 100 cukup untuk membandingkan lintas engagement tanpa tabel tumbuh
// tanpa batas; list UI meminta maksimum 200, jadi cap ini yang menang.
const ReportRetention = 100

// Result ringkasan satu putaran.
type Result struct {
	PrunedLogs    int64 // baris task_logs dihapus
	PrunedReports int64 // baris riwayat report dihapus (file di disk tetap)
	RemovedDirs   int   // folder Results yatim dihapus
}

// Start menjalankan satu putaran segera lalu tiap Interval sampai ctx
// selesai. Panic goroutine tidak boleh membunuh app: error dicatat.
func Start(ctx context.Context, db *store.DB, workspace string, logger *slog.Logger) <-chan struct{} {
	if logger == nil {
		logger = slog.Default()
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		runOnce := func() {
			res, err := Run(ctx, db, workspace)
			if err != nil {
				logger.Error("housekeeping: run", "err", err)
				return
			}
			if res.PrunedLogs > 0 || res.PrunedReports > 0 || res.RemovedDirs > 0 {
				logger.Info("housekeeping: done",
					"prunedLogs", res.PrunedLogs, "prunedReports", res.PrunedReports,
					"removedDirs", res.RemovedDirs)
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
	return done
}

// Run menjalankan satu putaran housekeeping secara sinkron.
func Run(ctx context.Context, db *store.DB, workspace string) (Result, error) {
	var res Result

	pruned, err := db.PruneLogsOlderThan(ctx, time.Now().Add(-LogRetention).Unix())
	if err != nil {
		return res, err
	}
	res.PrunedLogs = pruned

	// Riwayat report: keep ReportRetention terbaru per proyek. File HTML
	// di disk tidak disentuh — user tetap punya semua deliverable.
	prunedReports, err := db.PruneReports(ctx, ReportRetention)
	if err != nil {
		return res, err
	}
	res.PrunedReports = prunedReports

	removed, err := sweepOrphans(ctx, db, workspace)
	if err != nil {
		return res, err
	}
	res.RemovedDirs = removed
	return res, nil
}

// sweepOrphans menghapus folder <workspace>/Results/<tanggal>/<task>[.tmp]
// yang tidak punya baris task sama sekali DAN sudah lebih tua dari
// OrphanGrace. Dua syarat, dua alasan berbeda:
//   - baris task: folder milik task yang tercatat (hidup atau selesai)
//     tidak pernah disentuh;
//   - umur: menutup balapan dengan taskmgr.create() yang membuat folder
//     sebelum baris task-nya commit — folder yang baru lahir tidak boleh
//     dianggap yatim hanya karena snapshot SELECT mendahului INSERT.
func sweepOrphans(ctx context.Context, db *store.DB, workspace string) (int, error) {
	days, err := os.ReadDir(filepath.Join(workspace, "Results"))
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil // workspace belum pernah menjalankan task
		}
		return 0, err
	}

	// Kumpulkan kandidat LEBIH DULU, baru ambil snapshot DB: urutan ini
	// membuat jendela balapan menyempit ke satu arah yang aman — folder
	// yang dibuat setelah pengumpulan tidak terlihat putaran ini, dan
	// folder yang terlihat pasti sudah dicek terhadap baris task yang
	// di-commit sesudahnya. Grace di atas menutup sisa jendelanya.
	cutoff := time.Now().Add(-OrphanGrace)
	type candidate struct{ dir, name string }
	var candidates []candidate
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
			info, err := e.Info()
			if err != nil || info.ModTime().After(cutoff) {
				continue // belum lewat grace (atau tak terbaca) — jangan sentuh
			}
			candidates = append(candidates, candidate{
				dir: filepath.Join(dayPath, e.Name()), name: e.Name(),
			})
		}
	}
	if len(candidates) == 0 {
		return 0, nil
	}

	// Snapshot id + workdir semua task. Volume kecil (ribuan); cukup
	// untuk satu SELECT.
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
	for _, c := range candidates {
		id := strings.TrimSuffix(c.name, ".tmp")
		if ids[id] || workdirs[filepath.Clean(c.dir)] {
			continue // task-nya ada di DB — milik Recover/taskmgr
		}
		if err := os.RemoveAll(c.dir); err != nil {
			continue // gagal hapus satu folder tidak membatalkan sweep
		}
		removed++
	}
	return removed, nil
}
