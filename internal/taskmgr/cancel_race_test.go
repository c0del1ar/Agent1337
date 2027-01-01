package taskmgr

// Regression coverage for lifecycle ordering between cancellation and worker
// finalization. Individual mutexes can be race-free while the observable state
// transition is still out of order (terminal state overwritten by a stale
// nonterminal publish).

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"agent1337/internal/registry"
)

// lifecycleSink records task:status events in publication order and lets tests
// wait on a condition instead of sleeping for a fixed duration.
type lifecycleSink struct {
	mu       sync.Mutex
	statuses []statusPayload
	notify   chan struct{}
}

func newLifecycleSink() *lifecycleSink {
	return &lifecycleSink{notify: make(chan struct{}, 1)}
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
	s.mu.Unlock()
	select {
	case s.notify <- struct{}{}:
	default:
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
	task.SetCancel(func() {
		origCancel()
		sink.waitForStatus(task.ID, func(p statusPayload) bool {
			return Status(p.Status).Terminal()
		}, 5*time.Second)
	})

	cancelErr := make(chan error, 1)
	go func() { cancelErr <- m.Cancel(task.ID) }()
	if err := <-cancelErr; err != nil {
		t.Fatalf("Cancel: %v", err)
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
