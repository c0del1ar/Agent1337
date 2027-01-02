package agent

import (
	"context"
	"errors"
	"slices"

	"agent1337/internal/perf"
)

// RefreshConversationLimit applies Smart Agent's chat limit immediately.
func (r *Runtime) RefreshConversationLimit(ctx context.Context) {
	limit := 2
	if perf.Enabled(ctx, r.db) {
		limit = 1
	}
	r.queueMu.Lock()
	r.conversationLimit = limit
	r.queueMu.Unlock()
	r.dispatchQueued()
}

type turnSlot struct {
	cancel context.CancelFunc
	done   chan struct{}
}

func (r *Runtime) turnAdmissionErrorLocked(convID string) error {
	if r.shuttingDown {
		return errors.New("the app is shutting down")
	}
	if convID == "" || r.closingConversations[convID] {
		return errors.New("the conversation is unavailable")
	}
	return nil
}

// tryStartTurn admits synchronous callers only when they will not overtake
// an eligible queued turn. A queue for a busy chat does not hold other slots.
func (r *Runtime) tryStartTurn(ctx context.Context, convID string) (context.Context, func(), error) {
	r.queueMu.Lock()
	defer r.queueMu.Unlock()
	if err := r.turnAdmissionErrorLocked(convID); err != nil {
		return nil, nil, err
	}
	if len(r.scheduled) >= r.conversationLimit || r.scheduled[convID] != nil {
		return nil, nil, ErrTurnInProgress
	}
	for _, item := range r.queue {
		if item.convID == convID || (item.ready && r.scheduled[item.convID] == nil) {
			return nil, nil, ErrTurnInProgress
		}
	}
	turnCtx, release := r.reserveTurnLocked(ctx, convID)
	return turnCtx, release, nil
}

func (r *Runtime) reserveTurnLocked(ctx context.Context, convID string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	slot := &turnSlot{cancel: cancel, done: make(chan struct{})}
	if r.scheduled == nil {
		r.scheduled = make(map[string]*turnSlot)
	}
	r.scheduled[convID] = slot
	return ctx, func() {
		cancel()
		r.queueMu.Lock()
		delete(r.scheduled, convID)
		// Rotate this conversation behind other waiting conversations.
		// Preserve FIFO within each conversation.
		var next []queuedTurn
		r.queue = slices.DeleteFunc(r.queue, func(it queuedTurn) bool {
			if it.convID != convID {
				return false
			}
			next = append(next, it)
			return true
		})
		r.queue = append(r.queue, next...)
		close(slot.done)
		r.queueMu.Unlock()
		r.dispatchQueued()
	}
}

func (r *Runtime) dispatchQueued() {
	r.queueMu.Lock()
	defer r.queueMu.Unlock()
	if r.shuttingDown {
		return
	}
	for len(r.scheduled) < r.conversationLimit {
		seen := make(map[string]bool)
		idx := slices.IndexFunc(r.queue, func(it queuedTurn) bool {
			if seen[it.convID] || r.scheduled[it.convID] != nil || r.closingConversations[it.convID] {
				return false
			}
			seen[it.convID] = true
			return it.ready
		})
		if idx < 0 {
			return
		}
		item := r.queue[idx]
		r.queue = slices.Delete(r.queue, idx, idx+1)
		ctx, cancel := context.WithTimeout(context.Background(), queuedTurnTimeout)
		ctx, release := r.reserveTurnLocked(ctx, item.convID)
		go func() {
			defer release()
			defer cancel()
			r.runQueued(ctx, item)
		}()
	}
}

// HasConversationWork includes turns admitted but not yet streaming and
// messages that are still waiting for a slot.
func (r *Runtime) HasConversationWork() bool {
	r.queueMu.Lock()
	defer r.queueMu.Unlock()
	return len(r.scheduled) != 0 || len(r.queue) != 0
}

// Shutdown rejects new work, cancels active chat turns and waits for cleanup
// before the app closes SQLite. Pending submissions are recovered as
// interrupted when the next process opens the database.
func (r *Runtime) Shutdown() {
	r.queueMu.Lock()
	r.shuttingDown = true
	slots := make([]*turnSlot, 0, len(r.scheduled))
	for _, slot := range r.scheduled {
		slots = append(slots, slot)
	}
	r.queueMu.Unlock()
	for _, slot := range slots {
		slot.cancel()
	}
	for _, slot := range slots {
		<-slot.done
	}
	_ = r.stopWorkers(context.Background(), "", "", true)
}

// CloseConversation keeps new turns out until deletion has finished.
func (r *Runtime) CloseConversation(ctx context.Context, convID string, remove func() error) error {
	r.queueMu.Lock()
	if r.closingConversations[convID] {
		r.queueMu.Unlock()
		return errors.New("the conversation is already closing")
	}
	if r.closingConversations == nil {
		r.closingConversations = make(map[string]bool)
	}
	r.closingConversations[convID] = true
	slot := r.scheduled[convID]
	r.queueMu.Unlock()
	defer func() {
		r.queueMu.Lock()
		delete(r.closingConversations, convID)
		r.queueMu.Unlock()
		r.dispatchQueued()
	}()
	r.QueueDropConversation(ctx, convID)
	if slot != nil {
		slot.cancel()
		select {
		case <-slot.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err := r.stopWorkers(ctx, convID, "", true); err != nil {
		return err
	}
	return remove()
}
