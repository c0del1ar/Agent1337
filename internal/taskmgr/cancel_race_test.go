package taskmgr

// Regression coverage for lifecycle ordering between cancellation and worker
// finalization. Individual mutexes can be race-free while the observable state
// transition is still out of order (terminal state overwritten by a stale
// nonterminal publish).

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"agent1337/internal/registry"
	"agent1337/internal/store"
)

// lifecycleSink records task:status events in publication order and lets tests
// wait on a condition instead of sleeping for a fixed duration.
type lifecycleSink struct {
	mu       sync.Mutex
	statuses []statusPayload
	notify   chan struct{}
	onStatus func(statusPayload)
}

func newLifecycleSink() *lifecycleSink {
	return &lifecycleSink{notify: make(chan struct{}, 1)}
}

func (s *lifecycleSink) setOnStatus(fn func(statusPayload)) {
	s.mu.Lock()
	s.onStatus = fn
	s.mu.Unlock()
}

func (s *lifecycleSink) Emit(event string, payload any) {
	if event != "task:status" {
		return
	}
	p, ok := payload.(statusPayload)
	if !ok {
		return
	}
	s.mu.Lock()
	s.statuses = append(s.statuses, p)
	cb := s.onStatus
	s.mu.Unlock()
	select {
	case s.notify <- struct{}{}:
	default:
	}
	if cb != nil {
		cb(p)
	}
}

func (s *lifecycleSink) statusesFor(taskID string) []statusPayload {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]statusPayload, 0, len(s.statuses))
	for _, p := range s.statuses {
		if p.TaskID == taskID {
			out = append(out, p)
		}
	}
	return out
}

func (s *lifecycleSink) waitForStatus(taskID string, pred func(statusPayload) bool, timeout time.Duration) bool {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		for _, p := range s.statusesFor(taskID) {
			if pred(p) {
				return true
			}
		}
		select {
		case <-s.notify:
		case <-deadline.C:
			return false
		}
	}
}

// firstNonTerminalAfterTerminal returns the first nonterminal status event
// published after any terminal event for the task.
func (s *lifecycleSink) firstNonTerminalAfterTerminal(taskID string) (statusPayload, bool) {
	seenTerminal := false
	for _, p := range s.statusesFor(taskID) {
		st := Status(p.Status)
		if st.Terminal() {
			seenTerminal = true
			continue
		}
		if seenTerminal {
			return p, true
		}
	}
	return statusPayload{}, false
}

// TestCancelDoesNotPublishCancelingAfterFinalize forces the worker to finish
// finalization while Manager.Cancel is still between signaling the task
// context and publishing its own status transition. Before the lifecycle fix,
// Cancel then overwrites the committed terminal state with "canceling" in
// memory, SQLite, and the status event stream.
func TestCancelDoesNotPublishCancelingAfterFinalize(t *testing.T) {
	m, db := newTestManager(t)
	sink := newLifecycleSink()
	m.SetSink(sink)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	m.Start(ctx)
	t.Cleanup(func() { m.Stop() })

	started := make(chan struct{})
	tool := &registry.Tool{
		Name:    fmt.Sprintf("cancel_finalize_race_%d", fakeToolSeq.Add(1)),
		Version: "1.0.0", Kind: registry.KindScanner, Params: []registry.Param{},
		Run: func(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
			close(started)
			<-ctx.Done()
			return registry.Output{}, ctx.Err()
		},
	}
	registry.Register(tool)

	task, err := m.Submit(tool, map[string]any{}, "")
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	waitStatus(t, m, task.ID, StatusRunning)
	<-started

	// Narrow test seam: wrap the cancel func so that, after signaling ctx, it
	// waits until the worker has published a terminal status event. This holds
	// Manager.Cancel suspended at the exact point where the old implementation
	// published a stale "canceling" transition.
	task.cancelMu.Lock()
	origCancel := task.cancelFn
	task.cancelMu.Unlock()
	if origCancel == nil {
		t.Fatal("task cancel func was not installed before running")
	}
	terminalSeen := make(chan bool, 1)
	task.SetCancel(func() {
		origCancel()
		terminalSeen <- sink.waitForStatus(task.ID, func(p statusPayload) bool {
			return Status(p.Status).Terminal()
		}, 5*time.Second)
	})

	cancelErr := make(chan error, 1)
	go func() { cancelErr <- m.Cancel(task.ID) }()
	if err := <-cancelErr; err != nil {
		t.Fatalf("Cancel: %v", err)
	}

	if !<-terminalSeen {
		t.Fatal("worker did not publish a terminal event during cancellation")
	}

	if got := task.GetStatus(); got != StatusCanceled {
		t.Fatalf("in-memory status = %s, want canceled", got)
	}
	row, err := db.GetTask(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if row.Status != string(StatusCanceled) {
		t.Fatalf("persisted status = %s, want canceled", row.Status)
	}
	if bad, ok := sink.firstNonTerminalAfterTerminal(task.ID); ok {
		t.Fatalf("status event %q was emitted after a terminal event", bad.Status)
	}
	statuses := sink.statusesFor(task.ID)
	if len(statuses) == 0 || Status(statuses[len(statuses)-1].Status) != StatusCanceled {
		t.Fatalf("last status event = %+v, want canceled", statuses)
	}
}

func startedTestManager(t *testing.T, sink EventSink) (*Manager, *store.DB) {
	t.Helper()
	m, db := newTestManager(t)
	m.SetSink(sink)
	m.Recover()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	m.Start(ctx)
	t.Cleanup(func() { m.Stop() })
	return m, db
}

func newRegisteredTool(name string, run func(context.Context, registry.Input, registry.Emitter) (registry.Output, error)) *registry.Tool {
	tool := &registry.Tool{
		Name:    fmt.Sprintf("%s_%d", name, fakeToolSeq.Add(1)),
		Version: "1.0.0", Kind: registry.KindScanner, Params: []registry.Param{},
		Run: run,
	}
	registry.Register(tool)
	return tool
}

func assertTaskStatus(t *testing.T, m *Manager, db *store.DB, taskID string, want Status) {
	t.Helper()
	task, ok := m.Get(taskID)
	if !ok {
		t.Fatalf("task %s missing from memory", taskID)
	}
	if got := task.GetStatus(); got != want {
		t.Fatalf("in-memory status for %s = %s, want %s", taskID, got, want)
	}
	row, err := db.GetTask(context.Background(), taskID)
	if err != nil {
		t.Fatalf("GetTask %s: %v", taskID, err)
	}
	if row.Status != string(want) {
		t.Fatalf("persisted status for %s = %s, want %s", taskID, row.Status, want)
	}
}

func assertNoNonTerminalAfterTerminal(t *testing.T, sink *lifecycleSink, taskID string) {
	t.Helper()
	if bad, ok := sink.firstNonTerminalAfterTerminal(taskID); ok {
		t.Fatalf("status event %q for %s was emitted after a terminal event: %+v",
			bad.Status, taskID, sink.statusesFor(taskID))
	}
}

func waitTerminalStatusEvent(t *testing.T, sink *lifecycleSink, taskID string, timeout time.Duration) {
	t.Helper()
	if !sink.waitForStatus(taskID, func(p statusPayload) bool {
		return Status(p.Status).Terminal()
	}, timeout) {
		t.Fatalf("timed out waiting for terminal status event for %s; got %+v",
			taskID, sink.statusesFor(taskID))
	}
}

func TestCancelCannotOverwriteTerminalStatus(t *testing.T) {
	terminalCases := []struct {
		name     string
		want     Status
		run      func(context.Context, registry.Input, registry.Emitter) (registry.Output, error)
		failNote string
	}{
		{
			name: "completed",
			want: StatusCompleted,
			run: func(context.Context, registry.Input, registry.Emitter) (registry.Output, error) {
				return registry.Output{}, nil
			},
		},
		{
			name: "completed_with_errors",
			want: StatusCompletedWithErrors,
			run: func(_ context.Context, _ registry.Input, ev registry.Emitter) (registry.Output, error) {
				ev.Counter("errors", 1)
				return registry.Output{}, nil
			},
		},
		{
			name: "failed",
			want: StatusFailed,
			run: func(context.Context, registry.Input, registry.Emitter) (registry.Output, error) {
				return registry.Output{}, errors.New("boom")
			},
		},
	}
	for _, tc := range terminalCases {
		t.Run(tc.name, func(t *testing.T) {
			sink := newLifecycleSink()
			m, db := startedTestManager(t, sink)
			tool := newRegisteredTool("terminal_"+tc.name, tc.run)
			task, err := m.Submit(tool, map[string]any{}, "")
			if err != nil {
				t.Fatalf("Submit: %v", err)
			}
			if !sink.waitForStatus(task.ID, func(p statusPayload) bool {
				return Status(p.Status) == tc.want
			}, 5*time.Second) {
				t.Fatalf("timed out waiting for %s; got %+v", tc.want, sink.statusesFor(task.ID))
			}
			assertTaskStatus(t, m, db, task.ID, tc.want)
			before := len(sink.statusesFor(task.ID))
			if err := m.Cancel(task.ID); err == nil {
				t.Fatalf("Cancel on terminal %s task was accepted", tc.want)
			}
			assertTaskStatus(t, m, db, task.ID, tc.want)
			if after := len(sink.statusesFor(task.ID)); after != before {
				t.Fatalf("Cancel on terminal task published extra status events: %+v", sink.statusesFor(task.ID))
			}
			assertNoNonTerminalAfterTerminal(t, sink, task.ID)
		})
	}

	t.Run("canceled", func(t *testing.T) {
		sink := newLifecycleSink()
		m, db := startedTestManager(t, sink)
		started := make(chan struct{})
		tool := newRegisteredTool("terminal_canceled", func(ctx context.Context, _ registry.Input, _ registry.Emitter) (registry.Output, error) {
			close(started)
			<-ctx.Done()
			return registry.Output{}, ctx.Err()
		})
		task, err := m.Submit(tool, map[string]any{}, "")
		if err != nil {
			t.Fatalf("Submit: %v", err)
		}
		waitStatus(t, m, task.ID, StatusRunning)
		<-started
		if err := m.Cancel(task.ID); err != nil {
			t.Fatalf("Cancel: %v", err)
		}
		waitTerminalStatusEvent(t, sink, task.ID, 5*time.Second)
		assertTaskStatus(t, m, db, task.ID, StatusCanceled)
		before := len(sink.statusesFor(task.ID))
		if err := m.Cancel(task.ID); err == nil {
			t.Fatal("second Cancel on canceled task was accepted")
		}
		assertTaskStatus(t, m, db, task.ID, StatusCanceled)
		if after := len(sink.statusesFor(task.ID)); after != before {
			t.Fatalf("repeated Cancel published extra status events: %+v", sink.statusesFor(task.ID))
		}
		assertNoNonTerminalAfterTerminal(t, sink, task.ID)
	})

	t.Run("failed_interrupted", func(t *testing.T) {
		m, db := newTestManager(t)
		sink := newLifecycleSink()
		m.SetSink(sink)
		tool := newRegisteredTool("terminal_interrupted", func(context.Context, registry.Input, registry.Emitter) (registry.Output, error) {
			return registry.Output{}, nil
		})
		task, err := m.Submit(tool, map[string]any{}, "")
		if err != nil {
			t.Fatalf("Submit: %v", err)
		}
		m.StopInterrupted()
		assertTaskStatus(t, m, db, task.ID, StatusFailed)
		row, err := db.GetTask(context.Background(), task.ID)
		if err != nil {
			t.Fatalf("GetTask: %v", err)
		}
		if row.FailReason == nil || *row.FailReason != "interrupted" {
			t.Fatalf("FailReason = %v, want interrupted", row.FailReason)
		}
		if err := m.Cancel(task.ID); err == nil {
			t.Fatal("Cancel on failed(interrupted) task was accepted")
		}
		assertTaskStatus(t, m, db, task.ID, StatusFailed)
		assertNoNonTerminalAfterTerminal(t, sink, task.ID)
	})
}

func TestConcurrentCancelDoesNotDuplicateFinalization(t *testing.T) {
	sink := newLifecycleSink()
	m, db := startedTestManager(t, sink)
	started := make(chan struct{})
	tool := newRegisteredTool("concurrent_cancel", func(ctx context.Context, _ registry.Input, _ registry.Emitter) (registry.Output, error) {
		close(started)
		<-ctx.Done()
		return registry.Output{}, ctx.Err()
	})
	task, err := m.Submit(tool, map[string]any{}, "")
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	waitStatus(t, m, task.ID, StatusRunning)
	<-started

	const n = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, n)
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func() {
			defer wg.Done()
			<-start
			errs <- m.Cancel(task.ID)
		}()
	}
	close(start)
	wg.Wait()
	close(errs)

	successes := 0
	for err := range errs {
		if err == nil {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("concurrent Cancel succeeded %d times, want exactly 1", successes)
	}
	waitTerminalStatusEvent(t, sink, task.ID, 5*time.Second)
	assertTaskStatus(t, m, db, task.ID, StatusCanceled)

	if err := m.Cancel(task.ID); err == nil {
		t.Fatal("repeated Cancel after terminal was accepted")
	}
	assertTaskStatus(t, m, db, task.ID, StatusCanceled)

	terminalEvents := 0
	for _, p := range sink.statusesFor(task.ID) {
		if Status(p.Status) == StatusCanceled {
			terminalEvents++
		}
	}
	if terminalEvents != 1 {
		t.Fatalf("terminal canceled events = %d, want 1: %+v", terminalEvents, sink.statusesFor(task.ID))
	}
	assertNoNonTerminalAfterTerminal(t, sink, task.ID)

	arts, err := db.ListArtifacts(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("ListArtifacts: %v", err)
	}
	counts := map[string]int{}
	for _, a := range arts {
		counts[a.Name]++
	}
	for _, name := range []string{"summary.json", "task.log"} {
		if counts[name] != 1 {
			t.Fatalf("artifact %s count = %d, want 1 (%+v)", name, counts[name], arts)
		}
	}
}

func TestCancelDuringWorkerStartup(t *testing.T) {
	t.Run("queued before worker starts", func(t *testing.T) {
		m, db := newTestManager(t)
		sink := newLifecycleSink()
		m.SetSink(sink)
		var ran atomic.Bool
		tool := newRegisteredTool("startup_never_run", func(context.Context, registry.Input, registry.Emitter) (registry.Output, error) {
			ran.Store(true)
			return registry.Output{}, nil
		})
		task, err := m.Submit(tool, map[string]any{}, "")
		if err != nil {
			t.Fatalf("Submit: %v", err)
		}
		if got := task.GetStatus(); got != StatusQueued {
			t.Fatalf("status before Start = %s, want queued", got)
		}
		if err := m.Cancel(task.ID); err != nil {
			t.Fatalf("Cancel queued: %v", err)
		}
		assertTaskStatus(t, m, db, task.ID, StatusCanceled)

		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		m.workers = 1
		m.Start(ctx)
		t.Cleanup(func() { m.Stop() })

		// Start through a second task: once it completes, the worker pool has
		// drained the earlier canceled entry from the queue too.
		otherTool := newRegisteredTool("startup_after", func(context.Context, registry.Input, registry.Emitter) (registry.Output, error) {
			return registry.Output{}, nil
		})
		other, err := m.Submit(otherTool, map[string]any{}, "")
		if err != nil {
			t.Fatalf("Submit other: %v", err)
		}
		if !sink.waitForStatus(other.ID, func(p statusPayload) bool {
			return Status(p.Status) == StatusCompleted
		}, 5*time.Second) {
			t.Fatalf("second task did not complete: %+v", sink.statusesFor(other.ID))
		}
		if ran.Load() {
			t.Fatal("task canceled while queued still executed after workers started")
		}
		assertTaskStatus(t, m, db, task.ID, StatusCanceled)
		statuses := sink.statusesFor(task.ID)
		if len(statuses) != 1 || statuses[0].Status != string(StatusCanceled) {
			t.Fatalf("canceled queued task status events = %+v, want one canceled", statuses)
		}
		assertNoNonTerminalAfterTerminal(t, sink, task.ID)
	})

	t.Run("running before tool work", func(t *testing.T) {
		sink := newLifecycleSink()
		m, db := startedTestManager(t, sink)
		started := make(chan struct{})
		release, unblock := taskTestBarrier(t)
		tool := newRegisteredTool("startup_running", func(ctx context.Context, _ registry.Input, _ registry.Emitter) (registry.Output, error) {
			close(started)
			<-release
			if err := ctx.Err(); err != nil {
				return registry.Output{}, err
			}
			return registry.Output{}, nil
		})
		task, err := m.Submit(tool, map[string]any{}, "")
		if err != nil {
			t.Fatalf("Submit: %v", err)
		}
		waitStatus(t, m, task.ID, StatusRunning)
		<-started
		if err := m.Cancel(task.ID); err != nil {
			t.Fatalf("Cancel: %v", err)
		}
		unblock()
		waitTerminalStatusEvent(t, sink, task.ID, 5*time.Second)
		assertTaskStatus(t, m, db, task.ID, StatusCanceled)
		assertNoNonTerminalAfterTerminal(t, sink, task.ID)
	})
}

func TestCancelWhilePausedOrdersStatusEvents(t *testing.T) {
	sink := newLifecycleSink()
	m, db := startedTestManager(t, sink)
	tool := newRegisteredTool("paused_cancel", func(ctx context.Context, _ registry.Input, ev registry.Emitter) (registry.Output, error) {
		for i := int64(0); ; i++ {
			ev.Progress(i, 1_000_000)
			select {
			case <-ctx.Done():
				return registry.Output{}, ctx.Err()
			case <-time.After(time.Millisecond):
			}
		}
	})
	task, err := m.Submit(tool, map[string]any{}, "")
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	waitStatus(t, m, task.ID, StatusRunning)
	if err := m.Pause(task.ID); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	waitStatus(t, m, task.ID, StatusPaused)
	assertTaskStatus(t, m, db, task.ID, StatusPaused)
	if err := m.Cancel(task.ID); err != nil {
		t.Fatalf("Cancel paused: %v", err)
	}
	waitTerminalStatusEvent(t, sink, task.ID, 5*time.Second)
	assertTaskStatus(t, m, db, task.ID, StatusCanceled)
	assertNoNonTerminalAfterTerminal(t, sink, task.ID)
	if err := m.Cancel(task.ID); err == nil {
		t.Fatal("repeated Cancel after paused cancel was accepted")
	}
	assertTaskStatus(t, m, db, task.ID, StatusCanceled)
}

func TestNaturalCompletionRacingCancel(t *testing.T) {
	t.Run("cancel wins before finalize", func(t *testing.T) {
		sink := newLifecycleSink()
		m, db := startedTestManager(t, sink)
		started := make(chan struct{})
		release, unblock := taskTestBarrier(t)
		tool := newRegisteredTool("natural_race_cancel", func(context.Context, registry.Input, registry.Emitter) (registry.Output, error) {
			close(started)
			<-release
			return registry.Output{}, nil
		})
		task, err := m.Submit(tool, map[string]any{}, "")
		if err != nil {
			t.Fatalf("Submit: %v", err)
		}
		waitStatus(t, m, task.ID, StatusRunning)
		<-started
		if err := m.Cancel(task.ID); err != nil {
			t.Fatalf("Cancel: %v", err)
		}
		unblock()
		waitTerminalStatusEvent(t, sink, task.ID, 5*time.Second)
		assertTaskStatus(t, m, db, task.ID, StatusCanceled)
		for _, p := range sink.statusesFor(task.ID) {
			if Status(p.Status) == StatusCompleted {
				t.Fatalf("completed status emitted after accepted cancellation: %+v", sink.statusesFor(task.ID))
			}
		}
		assertNoNonTerminalAfterTerminal(t, sink, task.ID)
	})

	t.Run("completion wins before cancel", func(t *testing.T) {
		sink := newLifecycleSink()
		m, db := startedTestManager(t, sink)
		started := make(chan struct{})
		release, unblock := taskTestBarrier(t)
		tool := newRegisteredTool("natural_race_complete", func(context.Context, registry.Input, registry.Emitter) (registry.Output, error) {
			close(started)
			<-release
			return registry.Output{}, nil
		})
		task, err := m.Submit(tool, map[string]any{}, "")
		if err != nil {
			t.Fatalf("Submit: %v", err)
		}
		waitStatus(t, m, task.ID, StatusRunning)
		<-started
		unblock()
		if !sink.waitForStatus(task.ID, func(p statusPayload) bool {
			return Status(p.Status) == StatusCompleted
		}, 5*time.Second) {
			t.Fatalf("task did not complete: %+v", sink.statusesFor(task.ID))
		}
		assertTaskStatus(t, m, db, task.ID, StatusCompleted)
		before := len(sink.statusesFor(task.ID))
		if err := m.Cancel(task.ID); err == nil {
			t.Fatal("Cancel after natural completion was accepted")
		}
		assertTaskStatus(t, m, db, task.ID, StatusCompleted)
		if after := len(sink.statusesFor(task.ID)); after != before {
			t.Fatalf("Cancel on completed task published extra events: %+v", sink.statusesFor(task.ID))
		}
		assertNoNonTerminalAfterTerminal(t, sink, task.ID)
	})
}

func TestPauseResumeCannotOverwriteTerminalStatus(t *testing.T) {
	sink := newLifecycleSink()
	m, db := startedTestManager(t, sink)
	started := make(chan struct{})
	release, unblock := taskTestBarrier(t)
	tool := newRegisteredTool("pause_finalize_race", func(context.Context, registry.Input, registry.Emitter) (registry.Output, error) {
		close(started)
		<-release
		return registry.Output{}, nil
	})
	task, err := m.Submit(tool, map[string]any{}, "")
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	waitStatus(t, m, task.ID, StatusRunning)
	<-started
	if err := m.Pause(task.ID); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	waitStatus(t, m, task.ID, StatusPaused)
	assertTaskStatus(t, m, db, task.ID, StatusPaused)

	// Tool finishes naturally despite the pause gate (it does not emit at a
	// checkpoint). Terminal commit must remain final and refuse Resume/Pause.
	unblock()
	if !sink.waitForStatus(task.ID, func(p statusPayload) bool {
		return Status(p.Status) == StatusCompleted
	}, 5*time.Second) {
		t.Fatalf("task did not complete: %+v", sink.statusesFor(task.ID))
	}
	assertTaskStatus(t, m, db, task.ID, StatusCompleted)
	if err := m.Resume(task.ID); err == nil {
		t.Fatal("Resume on completed task was accepted")
	}
	if err := m.Pause(task.ID); err == nil {
		t.Fatal("Pause on completed task was accepted")
	}
	if err := m.Cancel(task.ID); err == nil {
		t.Fatal("Cancel on completed task was accepted")
	}
	assertTaskStatus(t, m, db, task.ID, StatusCompleted)
	assertNoNonTerminalAfterTerminal(t, sink, task.ID)
}

func pendingGateTask(t *testing.T) (*Manager, *store.DB, *lifecycleSink, *Task, func() []GateResolution) {
	t.Helper()
	m, db := newTestManager(t)
	sink := newLifecycleSink()
	m.SetSink(sink)
	var mu sync.Mutex
	var got []GateResolution
	m.SetGateNotifier(func(gr GateResolution) {
		mu.Lock()
		got = append(got, gr)
		mu.Unlock()
	})
	tool := &registry.Tool{
		Name:    fmt.Sprintf("gate_choice_%d", fakeToolSeq.Add(1)),
		Version: "1.0.0", Kind: registry.KindUtility, Params: []registry.Param{},
	}
	task, err := m.SubmitPending(tool, map[string]any{}, "", gateVerdict())
	if err != nil {
		t.Fatalf("SubmitPending: %v", err)
	}
	return m, db, sink, task, func() []GateResolution {
		mu.Lock()
		defer mu.Unlock()
		return append([]GateResolution(nil), got...)
	}
}

func TestPendingGateDecisionsRemainCoherent(t *testing.T) {
	assertOneCancellation := func(t *testing.T, resolutions func() []GateResolution, reason string) {
		t.Helper()
		got := resolutions()
		if len(got) != 1 {
			t.Fatalf("gate resolutions = %+v, want exactly 1", got)
		}
		if got[0].Approved || got[0].Reason != reason {
			t.Fatalf("gate resolution = %+v, want denied with reason %q", got[0], reason)
		}
	}

	t.Run("cancel pending rejects approve and deny", func(t *testing.T) {
		m, db, sink, task, resolutions := pendingGateTask(t)
		if err := m.Cancel(task.ID); err != nil {
			t.Fatalf("Cancel: %v", err)
		}
		if err := m.Approve(task.ID); err == nil {
			t.Fatal("Approve after cancel-pending was accepted")
		}
		if err := m.Deny(task.ID, "late"); err == nil {
			t.Fatal("Deny after cancel-pending was accepted")
		}
		assertTaskStatus(t, m, db, task.ID, StatusCanceled)
		row, _ := db.GetTask(context.Background(), task.ID)
		if row.GateDecision != "denied" || row.FailReason == nil || *row.FailReason != "canceled_by_user" {
			t.Fatalf("gate row = decision %q fail %v", row.GateDecision, row.FailReason)
		}
		assertOneCancellation(t, resolutions, "canceled_by_user")
		assertNoNonTerminalAfterTerminal(t, sink, task.ID)
	})

	t.Run("approve then cancel queued", func(t *testing.T) {
		m, db, sink, task, resolutions := pendingGateTask(t)
		if err := m.Approve(task.ID); err != nil {
			t.Fatalf("Approve: %v", err)
		}
		assertTaskStatus(t, m, db, task.ID, StatusQueued)
		if err := m.Cancel(task.ID); err != nil {
			t.Fatalf("Cancel queued after approve: %v", err)
		}
		assertTaskStatus(t, m, db, task.ID, StatusCanceled)
		row, _ := db.GetTask(context.Background(), task.ID)
		if row.GateDecision != "approved" {
			t.Fatalf("GateDecision = %q, want approved", row.GateDecision)
		}
		assertOneCancellation(t, resolutions, "canceled_by_user")
		assertNoNonTerminalAfterTerminal(t, sink, task.ID)
	})

	t.Run("deny pending rejects cancel", func(t *testing.T) {
		m, db, sink, task, resolutions := pendingGateTask(t)
		if err := m.Deny(task.ID, "user menolak"); err != nil {
			t.Fatalf("Deny: %v", err)
		}
		if err := m.Cancel(task.ID); err == nil {
			t.Fatal("Cancel after deny was accepted")
		}
		assertTaskStatus(t, m, db, task.ID, StatusCanceled)
		row, _ := db.GetTask(context.Background(), task.ID)
		if row.FailReason == nil || *row.FailReason != "user menolak" {
			t.Fatalf("FailReason = %v, want user menolak", row.FailReason)
		}
		assertOneCancellation(t, resolutions, "user menolak")
		assertNoNonTerminalAfterTerminal(t, sink, task.ID)
	})

	t.Run("timeout deny rejects cancel", func(t *testing.T) {
		m, db, sink, task, resolutions := pendingGateTask(t)
		if err := m.autoDeny(task.ID); err != nil {
			t.Fatalf("autoDeny: %v", err)
		}
		if err := m.Cancel(task.ID); err == nil {
			t.Fatal("Cancel after approval timeout was accepted")
		}
		assertTaskStatus(t, m, db, task.ID, StatusCanceled)
		row, _ := db.GetTask(context.Background(), task.ID)
		if row.FailReason == nil || *row.FailReason != "approval_timeout" {
			t.Fatalf("FailReason = %v, want approval_timeout", row.FailReason)
		}
		assertOneCancellation(t, resolutions, "approval_timeout")
		assertNoNonTerminalAfterTerminal(t, sink, task.ID)
	})

	t.Run("cancel pending is idempotent against late timeout", func(t *testing.T) {
		m, db, sink, task, resolutions := pendingGateTask(t)
		if err := m.Cancel(task.ID); err != nil {
			t.Fatalf("Cancel: %v", err)
		}
		if err := m.autoDeny(task.ID); err != nil {
			t.Fatalf("autoDeny after cancel = %v, want nil no-op", err)
		}
		assertTaskStatus(t, m, db, task.ID, StatusCanceled)
		assertOneCancellation(t, resolutions, "canceled_by_user")
		assertNoNonTerminalAfterTerminal(t, sink, task.ID)
	})
}

func TestCancelingOneTaskDoesNotSerializeOtherTasks(t *testing.T) {
	sink := newLifecycleSink()
	m, db := startedTestManager(t, sink)
	started := make(chan struct{})
	slowTool := newRegisteredTool("blocked_cancel", func(ctx context.Context, _ registry.Input, _ registry.Emitter) (registry.Output, error) {
		close(started)
		<-ctx.Done()
		return registry.Output{}, ctx.Err()
	})
	slowTask, err := m.Submit(slowTool, map[string]any{}, "")
	if err != nil {
		t.Fatalf("Submit slow: %v", err)
	}
	waitStatus(t, m, slowTask.ID, StatusRunning)
	<-started

	entered := make(chan struct{})
	unblock := make(chan struct{})
	var blockOnce sync.Once
	var unblockOnce sync.Once
	release := func() { unblockOnce.Do(func() { close(unblock) }) }
	t.Cleanup(release)
	sink.setOnStatus(func(p statusPayload) {
		if p.TaskID == slowTask.ID && p.Status == string(StatusCanceling) {
			blockOnce.Do(func() {
				close(entered)
				<-unblock
			})
		}
	})

	cancelDone := make(chan error, 1)
	go func() { cancelDone <- m.Cancel(slowTask.ID) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		release()
		select {
		case err := <-cancelDone:
			t.Fatalf("Cancel returned %v without publishing canceling; statuses=%+v", err, sink.statusesFor(slowTask.ID))
		default:
		}
		t.Fatalf("Cancel did not publish canceling status; statuses=%+v", sink.statusesFor(slowTask.ID))
	}

	// The slow task's sink is blocked. An unrelated task must still be
	// able to start and complete.
	otherTool := newRegisteredTool("unrelated_task", func(context.Context, registry.Input, registry.Emitter) (registry.Output, error) {
		return registry.Output{}, nil
	})
	otherTask, err := m.Submit(otherTool, map[string]any{}, "")
	if err != nil {
		release()
		t.Fatalf("Submit other: %v", err)
	}
	if !sink.waitForStatus(otherTask.ID, func(p statusPayload) bool {
		return Status(p.Status) == StatusCompleted
	}, 5*time.Second) {
		release()
		t.Fatalf("unrelated task was blocked by another task's cancellation: %+v", sink.statusesFor(otherTask.ID))
	}
	release()

	select {
	case err := <-cancelDone:
		if err != nil {
			t.Fatalf("Cancel: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Cancel did not return after status publication unblocked")
	}
	waitTerminalStatusEvent(t, sink, slowTask.ID, 5*time.Second)
	assertTaskStatus(t, m, db, slowTask.ID, StatusCanceled)
	assertTaskStatus(t, m, db, otherTask.ID, StatusCompleted)
	assertNoNonTerminalAfterTerminal(t, sink, slowTask.ID)
	assertNoNonTerminalAfterTerminal(t, sink, otherTask.ID)
}

// taskTestBarrier releases a blocked worker before manager teardown even
// when a test fails before its explicit release.
func taskTestBarrier(t *testing.T) (<-chan struct{}, func()) {
	t.Helper()
	ch := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(ch) }) }
	t.Cleanup(release)
	return ch, release
}
