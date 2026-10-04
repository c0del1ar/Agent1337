package housekeeping

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"agent1337/internal/store"
)

func newTestDB(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func mkTaskDir(t *testing.T, workspace, date, name string) string {
	t.Helper()
	dir := filepath.Join(workspace, "Results", date, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "task.log"), []byte("log"), 0o644); err != nil {
		t.Fatalf("write log: %v", err)
	}
	return dir
}

func TestRunSweepsOrphanDirsAndPrunesLogs(t *testing.T) {
	ctx := context.Background()
	workspace := t.TempDir()
	db := newTestDB(t)

	keep1 := mkTaskDir(t, workspace, "2026-10-01", "t_keep")
	keep2 := mkTaskDir(t, workspace, "2026-10-01", "t_keep2.tmp") // task hidup, belum difinalize
	orphan := mkTaskDir(t, workspace, "2026-10-02", "t_orphan")   // tanpa baris task
	// File liar langsung di bawah Results/<tanggal> tidak boleh disentuh.
	stray := filepath.Join(workspace, "Results", "2026-10-02", "notes.txt")
	if err := os.WriteFile(stray, []byte("x"), 0o644); err != nil {
		t.Fatalf("write stray: %v", err)
	}

	for _, task := range []store.Task{
		{ID: "t_keep", Tool: "port_scan", ToolVersion: "1", Status: "completed",
			Params: "{}", Workdir: keep1, CreatedAt: time.Now().Unix()},
		{ID: "t_keep2", Tool: "port_scan", ToolVersion: "1", Status: "running",
			Params: "{}", Workdir: keep2, CreatedAt: time.Now().Unix()},
	} {
		if err := db.CreateTask(ctx, task); err != nil {
			t.Fatalf("CreateTask %s: %v", task.ID, err)
		}
	}

	old := time.Now().Add(-8 * 24 * time.Hour).Unix()
	fresh := time.Now().Unix()
	if err := db.InsertLogs(ctx, "t_keep", []store.LogRow{
		{Seq: 1, TS: old, Level: "info", Msg: "old row"},
		{Seq: 2, TS: fresh, Level: "info", Msg: "fresh row"},
	}); err != nil {
		t.Fatalf("InsertLogs: %v", err)
	}

	res, err := Run(ctx, db, workspace)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.RemovedDirs != 1 {
		t.Errorf("RemovedDirs = %d, want 1 (hanya t_orphan)", res.RemovedDirs)
	}
	if res.PrunedLogs != 1 {
		t.Errorf("PrunedLogs = %d, want 1", res.PrunedLogs)
	}
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Error("folder yatim tidak terhapus")
	}
	for _, keep := range []string{keep1, keep2, stray} {
		if _, err := os.Stat(keep); err != nil {
			t.Errorf("%s ikut terhapus: %v", keep, err)
		}
	}

	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM task_logs`).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 1 {
		t.Errorf("task_logs rows = %d, want 1 (yang fresh saja)", n)
	}

	// Idempoten: putaran kedua tidak menghapus apa pun.
	res2, err := Run(ctx, db, workspace)
	if err != nil {
		t.Fatalf("Run 2: %v", err)
	}
	if res2.RemovedDirs != 0 || res2.PrunedLogs != 0 {
		t.Errorf("putaran kedua menghapus sesuatu: %+v", res2)
	}
}

// Task milik percakapan yang dihapus tetap aman: conversation_id-nya jadi
// NULL, tapi baris task tetap ada — foldernya tidak boleh tersapu.
func TestRunKeepsTaskRowsWithNullConversation(t *testing.T) {
	ctx := context.Background()
	workspace := t.TempDir()
	db := newTestDB(t)

	dir := mkTaskDir(t, workspace, "2026-10-01", "t_survivor")
	if err := db.CreateTask(ctx, store.Task{
		ID: "t_survivor", Tool: "port_scan", ToolVersion: "1", Status: "completed",
		Params: "{}", Workdir: dir, CreatedAt: time.Now().Unix(),
	}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if err := db.DeleteConversation(ctx, "conv-tidak-ada"); err == nil {
		t.Fatal("menghapus conversation yang tidak ada harusnya error")
	}

	res, err := Run(ctx, db, workspace)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.RemovedDirs != 0 {
		t.Errorf("folder task dengan baris DB tersapu (%+v)", res)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("folder task survivor hilang: %v", err)
	}
}
