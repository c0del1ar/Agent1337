package taskmgr

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"agent1337/internal/registry"
	"agent1337/internal/store"
)

type nopSink struct{}

func (nopSink) Emit(string, any) {}

type collectorSink struct {
	mu     sync.Mutex
	events map[string][]any
}

func newCollector() *collectorSink {
	return &collectorSink{events: map[string][]any{}}
}

func (c *collectorSink) Emit(event string, payload any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events[event] = append(c.events[event], payload)
}

func (c *collectorSink) count(event string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.events[event])
}

func newTestManager(t *testing.T) (*Manager, *store.DB) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	m := New(db, dir, nil)
	return m, db
}

// fakeTool mencatat emitter calls; bisa lambat untuk cancel test.
func fakeTool(name string, slow time.Duration) *registry.Tool {
	return &registry.Tool{
		Name: name, Version: "0.1.0", Kind: registry.KindScanner,
		Params: []registry.Param{},
		Run: func(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
			ev.Log("info", "starting "+in.TaskID)
			ev.Progress(0, 4)
			for i := 0; i < 4; i++ {
				select {
				case <-ctx.Done():
					return registry.Output{}, ctx.Err()
				case <-time.After(slow):
				}
				ev.Counter("targets", 1)
				ev.Row(registry.Row{Target: "10.0.0.1", State: "live"})
				ev.Progress(int64(i+1), 4)
			}
			ev.Log("info", "done")
			return registry.Output{Summary: registry.SummarySpec{
				Counters: map[string]int64{"targets": 4},
			}}, nil
		},
	}
}

func TestTaskLifecycle(t *testing.T) {
	m, db := newTestManager(t)
	sink := newCollector()
	m.SetSink(sink)
	m.Recover()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.Start(ctx)

	registry.Register(fakeTool("fake_scan", 1*time.Millisecond))

	res := struct{ id string }{}
	tool, _ := registry.Get("fake_scan")
	task, err := m.Submit(tool, map[string]any{"targets": []string{"10.0.0.1"}}, "")
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	res.id = task.ID

	deadline := time.After(5 * time.Second)
	for {
		got, err := db.GetTask(context.Background(), res.id)
		if err != nil {
			t.Fatalf("GetTask: %v", err)
		}
		if got.Status == "completed" {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("task tidak selesai, status=%s", got.Status)
		case <-time.After(20 * time.Millisecond):
		}
	}

	// DB konsisten: 4 rows, 4 logs, counters, artifacts.
	n, _ := db.CountResults(context.Background(), res.id, "")
	if n != 4 {
		t.Fatalf("results = %d, want 4", n)
	}
	logs, _ := db.QueryLogsAfter(context.Background(), res.id, 0, 100)
	if len(logs) != 2 {
		t.Fatalf("logs = %d, want 2", len(logs))
	}
	counters, _ := db.GetCounters(context.Background(), res.id)
	if counters["targets"] != 4 {
		t.Fatalf("counters = %v", counters)
	}
	arts, _ := db.ListArtifacts(context.Background(), res.id)
	var names []string
	for _, a := range arts {
		names = append(names, a.Name)
	}
	for _, want := range []string{"summary.json", "task.log"} {
		found := false
		for _, n := range names {
			if n == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("artifact %s tidak ada di %v", want, names)
		}
	}

	// Event batching: created + status harus terkirim.
	if sink.count("task:created") < 1 || sink.count("task:status") < 2 {
		t.Fatalf("events kurang: created=%d status=%d",
			sink.count("task:created"), sink.count("task:status"))
	}
}

func TestTaskCancel(t *testing.T) {
	m, db := newTestManager(t)
	m.SetSink(nopSink{})
	m.Recover()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.Start(ctx)

	registry.Register(fakeTool("slow_scan", 300*time.Millisecond))
	tool, _ := registry.Get("slow_scan")
	task, err := m.Submit(tool, map[string]any{}, "")
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}

	// Tunggu running lalu cancel.
	time.Sleep(50 * time.Millisecond)
	if err := m.Cancel(task.ID); err != nil {
		t.Fatalf("Cancel: %v", err)
	}

	deadline := time.After(3 * time.Second)
	for {
		got, _ := db.GetTask(context.Background(), task.ID)
		if got.Status == "canceled" {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("task tidak canceled, status=%s", got.Status)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func TestRecoveryMarksInterrupted(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	// Simulasi task yang mati saat running dari proses sebelumnya.
	err = db.CreateTask(context.Background(), store.Task{
		ID: "t_dead", Tool: "discover_hosts", ToolVersion: "1", Status: "running",
		Params: "{}", Workdir: filepath.Join(dir, "Results", "t_dead.tmp"),
		CreatedAt: time.Now().Unix(),
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	db.Close()

	db2, err := store.Open(filepath.Join(dir, "app.db"), nil)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer db2.Close()
	m := New(db2, dir, nil)
	ids := m.Recover()
	if len(ids) != 1 || ids[0] != "t_dead" {
		t.Fatalf("recovered = %v", ids)
	}
	got, _ := db2.GetTask(context.Background(), "t_dead")
	if got.Status != "failed" {
		t.Fatalf("status = %s, want failed", got.Status)
	}
	if got.FailReason == nil || *got.FailReason != "interrupted" {
		t.Fatalf("fail_reason = %v, want interrupted", got.FailReason)
	}
}
