package store

import (
	"context"
	"testing"
	"time"
)

// PLAN/06 §5: task_logs di-DB di-prune > 7 hari; file task.log tidak
// tersentuh (dilindungi housekeeping, diuji di package-nya).
func TestPruneLogsOlderThan(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	defer db.Close()

	now := time.Now().Unix()
	if err := db.CreateTask(ctx, Task{
		ID: "t_1", Tool: "port_scan", ToolVersion: "1", Status: "completed",
		Params: "{}", Workdir: "/tmp/t_1", CreatedAt: now,
	}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	rows := []LogRow{
		{Seq: 1, TS: now - 8*24*3600, Level: "info", Msg: "lama"},
		{Seq: 2, TS: now - 7*24*3600 - 60, Level: "info", Msg: "tepat lewat batas"},
		{Seq: 3, TS: now - 7*24*3600 + 60, Level: "info", Msg: "tepat di dalam batas"},
		{Seq: 4, TS: now, Level: "info", Msg: "baru"},
	}
	if err := db.InsertLogs(ctx, "t_1", rows); err != nil {
		t.Fatalf("InsertLogs: %v", err)
	}

	pruned, err := db.PruneLogsOlderThan(ctx, now-7*24*3600)
	if err != nil {
		t.Fatalf("PruneLogsOlderThan: %v", err)
	}
	if pruned != 2 {
		t.Errorf("pruned = %d, want 2", pruned)
	}

	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM task_logs WHERE task_id = 't_1'`).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 2 {
		t.Errorf("sisa baris = %d, want 2", n)
	}
}
