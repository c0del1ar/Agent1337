package perf

import (
	"context"
	"path/filepath"
	"testing"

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

func TestEnabledDefaultOff(t *testing.T) {
	db := newTestDB(t)
	if Enabled(context.Background(), db) {
		t.Fatal("Enabled = true tanpa setting; default harus MATI (perilaku lama)")
	}
}

func TestEnabledReadsQuotedAndPlainValues(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		{`"true"`, true}, // hasil SettingsSave (JSON string)
		{`true`, true},   // JSON bool (ditulis manual)
		{`"1"`, true},
		{`"on"`, true},
		{`"false"`, false},
		{`"0"`, false},
		{`""`, false},
		{`garbage`, false},
	} {
		db := newTestDB(t)
		if err := db.SetSetting(ctx, SettingSmartAgent, tc.raw); err != nil {
			t.Fatalf("SetSetting: %v", err)
		}
		if got := Enabled(ctx, db); got != tc.want {
			t.Errorf("Enabled(%s) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestLimitsUseNormalValueWhenOff(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()

	if got := ToolConcurrencyLimit(ctx, db, 20); got != 20 {
		t.Errorf("ToolConcurrencyLimit = %d, want 20 (mode normal)", got)
	}
	if got := ParallelToolLimit(ctx, db, 4); got != 4 {
		t.Errorf("ParallelToolLimit = %d, want 4 (mode normal)", got)
	}
	if got := WorkerLimit(ctx, db, 10); got != 10 {
		t.Errorf("WorkerLimit = %d, want 10 (mode normal)", got)
	}
	if got := StreamFlushInterval(ctx, db, 50); got != 50 {
		t.Errorf("StreamFlushInterval = %d, want 50 (mode normal)", got)
	}
	if got := TaskBatchInterval(ctx, db, 200); got != 200 {
		t.Errorf("TaskBatchInterval = %d, want 200 (mode normal)", got)
	}
}

func TestLimitsCapWhenOn(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	if err := db.SetSetting(ctx, SettingSmartAgent, `"true"`); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}

	if got := ToolConcurrencyLimit(ctx, db, 50); got != ToolConcurrency {
		t.Errorf("ToolConcurrencyLimit = %d, want %d", got, ToolConcurrency)
	}
	if got := ParallelToolLimit(ctx, db, 4); got != ParallelToolCalls {
		t.Errorf("ParallelToolLimit = %d, want %d", got, ParallelToolCalls)
	}
	if got := WorkerLimit(ctx, db, 10); got != ConcurrentWorkers {
		t.Errorf("WorkerLimit = %d, want %d", got, ConcurrentWorkers)
	}
	if got := StreamFlushInterval(ctx, db, 50); got != StreamFlushIntervalMS {
		t.Errorf("StreamFlushInterval = %d, want %d", got, StreamFlushIntervalMS)
	}
	if got := TaskBatchInterval(ctx, db, 200); got != TaskBatchIntervalMS {
		t.Errorf("TaskBatchInterval = %d, want %d", got, TaskBatchIntervalMS)
	}
}

// Nilai yang sudah lebih kecil dari batas dihormati: mode ini ada untuk
// memakai LEBIH SEDIKIT resource, bukan untuk menaikkan permintaan.
func TestLimitsNeverRaiseSmallerValues(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	if err := db.SetSetting(ctx, SettingSmartAgent, `"true"`); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}

	if got := ToolConcurrencyLimit(ctx, db, 1); got != 1 {
		t.Errorf("ToolConcurrencyLimit = %d, want 1", got)
	}
	if got := ParallelToolLimit(ctx, db, 1); got != 1 {
		t.Errorf("ParallelToolLimit = %d, want 1", got)
	}
	if got := WorkerLimit(ctx, db, 2); got != 2 {
		t.Errorf("WorkerLimit = %d, want 2", got)
	}
	if got := StreamFlushInterval(ctx, db, 200); got != 200 {
		t.Errorf("StreamFlushInterval = %d, want 200 (jangan mempercepat paksa)", got)
	}
}
