package taskmgr

import (
	"context"
	"errors"

	"agent1337/internal/runstate"
)

var (
	errManagerStopping = errors.New("taskmgr: manager sedang berhenti")
	errTaskTransition  = errors.New("taskmgr: transisi status ditolak")
)

type taskEvent struct {
	name    string
	payload any
}

// queueEventLocked records publication order at the same point as the
// persisted transition. Only the drainer calls the sink.
func (t *Task) queueEventLocked(name string, payload any) {
	t.events = append(t.events, taskEvent{name, payload})
}

// unlockLifecycle releases the lock before calling the sink. A callback
// may reenter the manager and append events. The current drainer will
// deliver them after the callback returns.
func (m *Manager) unlockLifecycle(t *Task) {
	t.lifecycleMu.Unlock()
	m.drainTaskEvents(t)
}

func (m *Manager) drainTaskEvents(t *Task) {
	t.lifecycleMu.Lock()
	if t.drainingEvents || len(t.events) == 0 {
		t.lifecycleMu.Unlock()
		return
	}
	t.drainingEvents = true
	for len(t.events) > 0 {
		events := t.events
		t.events = nil
		t.lifecycleMu.Unlock()
		for _, event := range events {
			m.emit(event.name, event.payload)
		}
		t.lifecycleMu.Lock()
	}
	t.drainingEvents = false
	t.lifecycleMu.Unlock()
}

// taskRunsLocked keeps Run writes synchronous while routing their events
// through the same queue as task status and gate events.
func (m *Manager) taskRunsLocked(t *Task) *runstate.Service {
	runs := *m.runs
	runs.SetEmitter(t.queueEventLocked)
	return &runs
}

// beginSubmission pairs admission with shutdown under the same mutex.
// An admitted operation must finish registering the task before Stop sweeps.
func (m *Manager) beginSubmission() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	select {
	case <-m.stopping:
		return errManagerStopping
	default:
		m.submissions.Add(1)
		return nil
	}
}

func (m *Manager) enqueue(t *Task) error {
	select {
	case <-m.stopping:
		return errManagerStopping
	case m.queue <- t:
		return nil
	}
}

type taskCompletion struct {
	status Status
	reason string
	at     int64
}

// persistCompletionLocked retries only the terminal status write. A worker
// that has returned leaves its outcome here until SQLite can commit it.
func (m *Manager) persistCompletionLocked(t *Task) bool {
	result := t.finished
	if result == nil {
		return false
	}
	if err := m.setStatusLocked(t, result.status, result.reason, nil, &result.at); err != nil {
		if errors.Is(err, errTaskTransition) {
			t.finished = nil
		}
		return false
	}
	t.finished = nil
	m.recordTaskFinishedLocked(t, result.status, result.reason)
	m.queueStatusLocked(t, result.status, result.reason)
	_, _, _, decision := t.GateSnapshot()
	return decision == "approved"
}

func (m *Manager) notifyCompletion(t *Task, notify bool) {
	if notify {
		m.notifyGate(GateResolution{TaskID: t.ID, ConvID: t.ConvID, Tool: t.Tool, Approved: true})
	}
}

func (m *Manager) resolveGateLocked(t *Task, decision string, status Status, reason string, at int64, finishedAt *int64) error {
	var fail *string
	if reason != "" {
		fail = &reason
	}
	updated, err := m.db.ResolveTaskGate(context.Background(), t.ID, decision, string(status), fail, at, finishedAt)
	if err != nil {
		m.logger.Error("taskmgr: resolve gate", "task", t.ID, "err", err)
		return err
	}
	if !updated {
		return errTaskTransition
	}
	t.decideGate(decision)
	t.setStatus(status, reason)
	m.stopGateTimer(t)
	return nil
}
