package taskmgr

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"agent1337/internal/housekeeping"
	"agent1337/internal/registry"
	"agent1337/internal/store"
)

// TestSubmitRacesHousekeepingSweep menutup regresi CI macOS/Windows:
// taskmgr.create() membuat folder kerja (MkdirAll) SEBELUM baris task
// di-commit, dan sweep housekeeping menghapus folder tanpa baris —
// di jendela itu task yang sedang lahir kehilangan workdir-nya dan
// gagal menulis artifact (task failed 0.2s setelah submit).
//
// Test menembak kedua sisi bersamaan: Submit beruntun sambil menjalankan
// sweep berkali-kali. Setiap task harus selesai completed DAN folder
// hasilnya harus masih ada — tanpa OrphanGrace, sweep akan menangkap
// folder yang lahir di antara snapshot dan scan.
func TestSubmitRacesHousekeepingSweep(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	m := New(db, dir, nil)
	m.SetSink(nopSink{})
	m.Recover()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.Start(ctx)

	tool := fakeTool("race_scan", time.Millisecond)
	registry.Register(tool)

	// Sweeper: putaran housekeeping secepat mungkin selama test.
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			if _, err := housekeeping.Run(ctx, db, dir); err != nil {
				t.Errorf("housekeeping.Run: %v", err)
				return
			}
		}
	}()

	const n = 24
	ids := make([]string, 0, n)
	for i := 0; i < n; i++ {
		task, err := m.Submit(tool, map[string]any{}, "")
		if err != nil {
			t.Fatalf("Submit %d: %v", i, err)
		}
		ids = append(ids, task.ID)
	}
	close(stop)
	<-done

	// Semua task harus terminal completed, dan workdir finalnya utuh.
	deadline := time.After(15 * time.Second)
	for _, id := range ids {
		for {
			row, err := db.GetTask(context.Background(), id)
			if err != nil {
				t.Fatalf("GetTask %s: %v", id, err)
			}
			if Status(row.Status).Terminal() {
				if row.Status != string(StatusCompleted) {
					reason := ""
					if row.FailReason != nil {
						reason = *row.FailReason
					}
					t.Fatalf("task %s = %s (%s), ingin completed — sweep menyentuh task hidup?", id, row.Status, reason)
				}
				break
			}
			select {
			case <-deadline:
				t.Fatalf("task %s timeout (status %s)", id, row.Status)
			case <-time.After(10 * time.Millisecond):
			}
		}
		// Workdir final (tanpa .tmp) harus ada: bukti folder tidak tersapu.
		final := filepath.Join(dir, "Results", time.Now().Format("2006-01-02"), id)
		if _, err := os.Stat(final); err != nil {
			// Tanggal bisa berbeda bila test melewati tengah malam —
			// cek lewat DB (workdir tercatat di baris task).
			row, _ := db.GetTask(context.Background(), id)
			if _, err2 := os.Stat(row.Workdir); err2 != nil {
				t.Fatalf("workdir task %s hilang: %v / %v", id, err, err2)
			}
		}
	}
}
