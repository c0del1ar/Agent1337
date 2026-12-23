package taskmgr

import (
	"context"
	"fmt"
	"testing"

	"agent1337/internal/registry"
	"agent1337/internal/testutil"
)

// TestEmitterCountersAreAdditiveInStore proves that emitting several
// per-event deltas stores their sum (not a doubled total) in task_counters,
// which is what TaskSummary reads back.
func TestEmitterCountersAreAdditiveInStore(t *testing.T) {
	m, db := newTestManager(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	m.Start(ctx)

	tool := &registry.Tool{
		Name:    fmt.Sprintf("counter_additive_%d", fakeToolSeq.Add(1)),
		Version: "1.0.0",
		Kind:    registry.KindScanner,
		Run: func(_ context.Context, _ registry.Input, ev registry.Emitter) (registry.Output, error) {
			for i := 0; i < 3; i++ {
				ev.Counter("attempts", 1)
			}
			ev.Counter("found", 2)
			return registry.Output{Summary: registry.SummarySpec{
				Tool: "counter_additive", Status: "ok",
				Counters: map[string]int64{"attempts": 3, "found": 2},
			}}, nil
		},
	}
	registry.Register(tool)

	task, err := m.Submit(tool, map[string]any{}, "")
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	row := testutil.WaitTerminal(t, db, task.ID)
	if row.Status != string(StatusCompleted) {
		t.Fatalf("status = %s, want completed", row.Status)
	}
	counters, err := db.GetCounters(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("GetCounters: %v", err)
	}
	if counters["attempts"] != 3 || counters["found"] != 2 {
		t.Fatalf("stored counters = %v, want attempts=3 found=2 (additive deltas, no double count)", counters)
	}
}
