package taskmgr

import (
	"context"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"agent1337/internal/perf"
	"agent1337/internal/registry"
)

// concurrentProbe melacak berapa task yang benar-benar berjalan bersamaan.
type concurrentProbe struct {
	running atomic.Int64
	peak    atomic.Int64
}

func (p *concurrentProbe) enter() {
	n := p.running.Add(1)
	for {
		cur := p.peak.Load()
		if n <= cur || p.peak.CompareAndSwap(cur, n) {
			return
		}
	}
}

func (p *concurrentProbe) exit() { p.running.Add(-1) }

// slowProbeTool adalah tool scanner yang menahan slot cukup lama untuk
// membuat overlap teramati.
func slowProbeTool(p *concurrentProbe, hold time.Duration) *registry.Tool {
	return &registry.Tool{
		Name: uniqueToolName("smart_probe"), Version: "0.1.0", Kind: registry.KindScanner,
		Run: func(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
			p.enter()
			defer p.exit()
			select {
			case <-ctx.Done():
				return registry.Output{}, ctx.Err()
			case <-time.After(hold):
			}
			return registry.Output{}, nil
		},
	}
}

var smartToolSeq atomic.Int64

func uniqueToolName(base string) string {
	return base + "_" + strconv.FormatInt(smartToolSeq.Add(1), 10)
}

func waitAllTerminal(t *testing.T, m *Manager, ids []string) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		done := 0
		for _, id := range ids {
			if task, ok := m.task(id); ok && task.GetStatus().Terminal() {
				done++
			}
		}
		if done == len(ids) {
			return
		}
		select {
		case <-deadline:
			t.Fatalf("task belum selesai: %d/%d", done, len(ids))
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func (m *Manager) task(id string) (*Task, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tasks[id]
	return t, ok
}

// Smart Agent menahan task agar hanya satu yang berjalan pada satu waktu,
// meski worker pool punya lebih banyak goroutine.
func TestSmartAgentSerializesTasks(t *testing.T) {
	m, _ := newTestManager(t)
	m.SetSink(nopSink{})
	m.Recover()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.Start(ctx)
	defer m.Stop()

	probe := &concurrentProbe{}
	tool := slowProbeTool(probe, 60*time.Millisecond)
	registry.Register(tool)

	// Nyalakan mode hemat secara langsung: test ini menguji limiter, bukan
	// pembacaan settings (itu TestSmartAgentRefreshReadsSetting).
	m.smartAgent.Store(true)

	const n = 4
	ids := make([]string, 0, n)
	for i := 0; i < n; i++ {
		task, err := m.Submit(tool, map[string]any{}, "")
		if err != nil {
			t.Fatalf("Submit: %v", err)
		}
		ids = append(ids, task.ID)
	}

	waitAllTerminal(t, m, ids)
	if peak := probe.peak.Load(); peak > smartAgentLimit {
		t.Errorf("peak task bersamaan = %d, want <= %d", peak, smartAgentLimit)
	}
}

// Mode normal tetap paralel: limiter tidak boleh diam-diam menserialkan
// semua pekerjaan.
func TestNormalModeStillRunsTasksConcurrently(t *testing.T) {
	m, _ := newTestManager(t)
	if m.workers < 2 {
		t.Skipf("worker pool = %d, tidak bisa mengamati paralelisme", m.workers)
	}
	m.SetSink(nopSink{})
	m.Recover()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.Start(ctx)
	defer m.Stop()

	probe := &concurrentProbe{}
	tool := slowProbeTool(probe, 150*time.Millisecond)
	registry.Register(tool)

	ids := make([]string, 0, 2)
	for i := 0; i < 2; i++ {
		task, err := m.Submit(tool, map[string]any{}, "")
		if err != nil {
			t.Fatalf("Submit: %v", err)
		}
		ids = append(ids, task.ID)
	}

	waitAllTerminal(t, m, ids)
	if peak := probe.peak.Load(); peak < 2 {
		t.Errorf("peak task bersamaan = %d, want >= 2 (mode normal harus paralel)", peak)
	}
}

// Toggle di Settings harus berlaku tanpa restart: refresh membaca setting.
func TestSmartAgentRefreshReadsSetting(t *testing.T) {
	m, db := newTestManager(t)
	ctx := context.Background()

	if m.smartAgent.Load() {
		t.Fatal("default harus MATI")
	}
	if err := db.SetSetting(ctx, perf.SettingSmartAgent, `"true"`); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	m.refreshSmartAgent()
	if !m.smartAgent.Load() {
		t.Fatal("refresh tidak menyalakan mode setelah setting disimpan")
	}
	if err := db.SetSetting(ctx, perf.SettingSmartAgent, `"false"`); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	m.refreshSmartAgent()
	if m.smartAgent.Load() {
		t.Fatal("refresh tidak mematikan mode setelah setting dihapus")
	}
}

// Stop tidak boleh menggantung saat worker tertahan menunggu slot.
func TestStopWhileWaitingForSlot(t *testing.T) {
	m, _ := newTestManager(t)
	m.SetSink(nopSink{})
	m.Recover()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.Start(ctx)

	probe := &concurrentProbe{}
	tool := slowProbeTool(probe, 5*time.Second)
	registry.Register(tool)
	m.smartAgent.Store(true)

	if _, err := m.Submit(tool, map[string]any{}, ""); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	// Task kedua akan menunggu slot; pastikan Submit sudah masuk queue.
	if _, err := m.Submit(tool, map[string]any{}, ""); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	time.Sleep(100 * time.Millisecond)

	stopped := make(chan struct{})
	go func() {
		m.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop menggantung — worker yang menunggu slot tidak dibangunkan")
	}
}
