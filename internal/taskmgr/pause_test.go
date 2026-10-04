package taskmgr

// Pengujian pause/resume (PLAN/04 §7): task berjalan dijeda pada
// checkpoint emitter, goroutine tool tetap hidup memegang state, resume
// melanjutkan persis dari titik jeda, cancel-while-paused menutup task,
// dan pause pada task terminal ditolak.

import (
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"agent1337/internal/registry"
	"agent1337/internal/store"
)

var registerPauseToolOnce sync.Once

// pauseProbe: menghitung 0..N-1 lewat Progress (checkpoint emitter);
// selesai bila release ditutup. ticks menunjukkan berapa checkpoint yang
// sudah dicapai — setelah pause, nilainya harus berhenti naik.
var (
	pauseProbeRelease chan struct{}
	pauseProbeTicks   atomic.Int64
	pauseProbeDone    chan struct{}
)

func registerPauseTool(t *testing.T) {
	t.Helper()
	registerPauseToolOnce.Do(func() {
		registry.Register(&registry.Tool{
			Name:        "pause_probe",
			Version:     "1",
			Kind:        registry.KindScanner,
			Description: "test tool",
			Run: func(ctx context.Context, in registry.Input, em registry.Emitter) (registry.Output, error) {
				defer close(pauseProbeDone)
				for i := int64(0); ; i++ {
					em.Progress(i, 1_000_000)
					pauseProbeTicks.Store(i)
					select {
					case <-ctx.Done():
						return registry.Output{}, ctx.Err()
					case <-pauseProbeRelease:
						return registry.Output{Summary: registry.SummarySpec{Counters: map[string]int64{"done": i}}}, nil
					case <-time.After(2 * time.Millisecond):
					}
				}
			},
		})
	})
}

func newPauseManager(t *testing.T) *Manager {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	m := New(db, dir, nil)
	m.Recover()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	m.Start(ctx)
	return m
}

func waitStatus(t *testing.T, m *Manager, id string, want Status) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if tt, ok := m.Get(id); ok && tt.GetStatus() == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	status := "missing"
	if tt, ok := m.Get(id); ok {
		status = string(tt.GetStatus())
	}
	t.Fatalf("task %s tidak mencapai %s (status: %s)", id, want, status)
}

func TestPauseResumeContinuesFromCheckpoint(t *testing.T) {
	registerPauseTool(t)
	m := newPauseManager(t)
	pauseProbeRelease = make(chan struct{})
	pauseProbeDone = make(chan struct{})
	pauseProbeTicks.Store(0)

	tool, _ := registry.Get("pause_probe")
	tk, err := m.Submit(tool, map[string]any{}, "")
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	waitStatus(t, m, tk.ID, StatusRunning)

	// Biarkan beberapa tick lewat, lalu jeda.
	time.Sleep(30 * time.Millisecond)
	if err := m.Pause(tk.ID); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	waitStatus(t, m, tk.ID, StatusPaused)

	// Ticks berhenti naik saat paused: bandingkan dua sampel.
	ticksAtPause := pauseProbeTicks.Load()
	time.Sleep(30 * time.Millisecond)
	if got := pauseProbeTicks.Load(); got != ticksAtPause {
		t.Fatalf("tool masih berjalan saat paused: %d → %d", ticksAtPause, got)
	}
	// DB ikut paused.
	row, err := m.db.GetTask(context.Background(), tk.ID)
	if err != nil || row.Status != string(StatusPaused) {
		t.Fatalf("DB status = %s (%v), want paused", row.Status, err)
	}

	// Pause ganda ditolak.
	if err := m.Pause(tk.ID); err == nil {
		t.Fatal("Pause kedua harusnya ditolak")
	}

	// Resume: ticks jalan lagi lalu release → completed.
	if err := m.Resume(tk.ID); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	waitStatus(t, m, tk.ID, StatusRunning)
	close(pauseProbeRelease)
	waitStatus(t, m, tk.ID, StatusCompleted)
	<-pauseProbeDone
	if got := pauseProbeTicks.Load(); got <= ticksAtPause {
		t.Errorf("ticks setelah resume = %d, harus > %d", got, ticksAtPause)
	}

	// Resume pada task terminal ditolak.
	if err := m.Resume(tk.ID); err == nil {
		t.Fatal("Resume pada task terminal harusnya ditolak")
	}
	if err := m.Pause(tk.ID); err == nil {
		t.Fatal("Pause pada task terminal harusnya ditolak")
	}
}

func TestPauseThenCancelClosesTask(t *testing.T) {
	registerPauseTool(t)
	m := newPauseManager(t)
	pauseProbeRelease = make(chan struct{})
	pauseProbeDone = make(chan struct{})
	pauseProbeTicks.Store(0)

	tool, _ := registry.Get("pause_probe")
	tk, err := m.Submit(tool, map[string]any{}, "")
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	waitStatus(t, m, tk.ID, StatusRunning)
	time.Sleep(20 * time.Millisecond)
	if err := m.Pause(tk.ID); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	waitStatus(t, m, tk.ID, StatusPaused)

	if err := m.Cancel(tk.ID); err != nil {
		t.Fatalf("Cancel saat paused: %v", err)
	}
	waitStatus(t, m, tk.ID, StatusCanceled)
	select {
	case <-pauseProbeDone:
	case <-time.After(5 * time.Second):
		t.Fatal("goroutine tool tidak berakhir setelah cancel-while-paused")
	}
}
