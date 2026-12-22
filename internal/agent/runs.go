package agent

import (
	"context"
	"sync"

	"agent1337/internal/gateway"
	"agent1337/internal/store"
)

// runTracker translates live tool/gate activity into Run lifecycle states
// without changing the single-turn runtime. It exists per bounded chat
// turn: active calls count executing work; blocked calls are awaiting a
// confirmation gate. A Run switches to waiting_approval only when every
// active call is blocked on a gate - independent tool progress keeps it
// executing.
type runTracker struct {
	r     *Runtime
	runID string

	mu      sync.Mutex
	active  int
	blocked int
	closed  bool

	refreshMu sync.Mutex
}

type runTrackerKey struct{}

func withRunTracker(ctx context.Context, tr *runTracker) context.Context {
	return context.WithValue(ctx, runTrackerKey{}, tr)
}

func runTrackerFromContext(ctx context.Context) *runTracker {
	if ctx == nil {
		return nil
	}
	tr, _ := ctx.Value(runTrackerKey{}).(*runTracker)
	return tr
}

func newRunTracker(r *Runtime, runID string) *runTracker {
	return &runTracker{r: r, runID: runID}
}

func (t *runTracker) beginCall() {
	if t == nil {
		return
	}
	t.mu.Lock()
	if !t.closed {
		t.active++
	}
	t.mu.Unlock()
	// Re-evaluate immediately: starting an independent call while a gate is
	// blocked must move the Run back to executing instead of leaving it in
	// waiting_approval until that call finishes.
	t.refresh()
}

func (t *runTracker) endCall() {
	if t == nil {
		return
	}
	t.mu.Lock()
	if !t.closed && t.active > 0 {
		t.active--
	}
	t.mu.Unlock()
	t.refresh()
}

func (t *runTracker) beginBlocked() {
	if t == nil {
		return
	}
	t.mu.Lock()
	if !t.closed {
		t.blocked++
	}
	t.mu.Unlock()
	t.refresh()
}

func (t *runTracker) endBlocked() {
	if t == nil {
		return
	}
	t.mu.Lock()
	if !t.closed && t.blocked > 0 {
		t.blocked--
	}
	t.mu.Unlock()
	t.refresh()
}

func (t *runTracker) close() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.closed = true
	t.mu.Unlock()
}

// refresh recomputes executing/waiting_approval from persisted pending
// gate count plus live call state. Terminal Runs are never modified.
func (t *runTracker) refresh() {
	if t == nil || t.runID == "" {
		return
	}
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	active, blocked := t.active, t.blocked
	t.mu.Unlock()

	t.refreshMu.Lock()
	defer t.refreshMu.Unlock()

	ctx := context.Background()
	run, err := t.r.db.GetRun(ctx, t.runID)
	if err != nil || store.RunTerminal(run.Status) {
		return
	}
	want := ""
	if run.PendingGateCount > 0 && blocked > 0 && blocked >= active {
		want = store.RunStatusWaitingApproval
	} else if run.Status == store.RunStatusWaitingApproval && active > 0 && active > blocked {
		want = store.RunStatusExecuting
	}
	if want != "" && want != run.Status {
		if _, err := t.r.runs.Transition(ctx, t.runID, want, "", nil); err != nil {
			t.r.log.Debug("agent: run tracker transition skipped", "run", t.runID, "want", want, "err", err)
		}
	}
}

// startExecutionRun creates and starts a Run at actual execution start
// (never for queued messages), then attaches execution metadata to ctx.
func (r *Runtime) startExecutionRun(ctx context.Context, spec store.Run) (context.Context, string, error) {
	run, err := r.runs.Create(ctx, spec)
	if err != nil {
		return ctx, "", err
	}
	if _, err := r.runs.Start(ctx, run.ID); err != nil {
		_ = r.runs.Finish(context.WithoutCancel(ctx), run.ID, store.RunStatusFailed, "start", map[string]any{"reason": "start"})
		return ctx, run.ID, err
	}
	out := gateway.WithRunID(ctx, run.ID)
	if run.ProjectID != "" {
		out = gateway.WithProjectID(out, run.ProjectID)
	}
	return out, run.ID, nil
}

// latestRunID returns the newest Run for a conversation (parent for
// Continue/Retry ancestry). Empty when no prior Run exists.
func (r *Runtime) latestRunID(ctx context.Context, convID string) string {
	if convID == "" {
		return ""
	}
	runs, err := r.db.ListRunsByConversation(ctx, convID, 1)
	if err != nil || len(runs) == 0 {
		return ""
	}
	return runs[0].ID
}

// finishRun is a small nil-safe wrapper used by runtime turn endings.
func (r *Runtime) finishRun(ctx context.Context, runID, status, errorKind string, outcome map[string]any) {
	if runID == "" {
		return
	}
	if err := r.runs.Finish(context.WithoutCancel(ctx), runID, status, errorKind, outcome); err != nil {
		r.log.Warn("agent: finish run", "run", runID, "status", status, "err", err)
	}
}

func (r *Runtime) transitionRun(ctx context.Context, runID, status, errorKind string, outcome map[string]any) {
	if runID == "" {
		return
	}
	if _, err := r.runs.Transition(context.WithoutCancel(ctx), runID, status, errorKind, outcome); err != nil {
		r.log.Warn("agent: transition run", "run", runID, "status", status, "err", err)
	}
}

func (r *Runtime) addRunEvent(ctx context.Context, runID, kind, label, taskID, agentID string, detail map[string]any) {
	if runID == "" {
		return
	}
	_, _ = r.runs.AddEvent(context.WithoutCancel(ctx), runID, kind, label, taskID, agentID, detail)
}

// failExecutionBeforeTurn closes a Run when context assembly/provider
// preflight failed before runTurn could take over.
func (r *Runtime) failExecutionBeforeTurn(ctx context.Context, runID, errorKind string) {
	r.finishRun(ctx, runID, store.RunStatusFailed, errorKind, map[string]any{"reason": errorKind})
}
