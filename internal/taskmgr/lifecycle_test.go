package taskmgr

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"

	"agent1337/internal/registry"
	"agent1337/internal/store"
)

type eventSinkFunc func(string, any)

func (f eventSinkFunc) Emit(name string, payload any) { f(name, payload) }

func awaitTaskSignal(t *testing.T, signal <-chan struct{}, label string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", label)
	}
}

func TestShutdownClosesAdmissionAndUnblocksEnqueue(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stop   func(*Manager)
		status Status
		reason string
	}{
		{"stop", (*Manager).Stop, StatusCanceled, "canceled_by_shutdown"},
		{"interrupted", (*Manager).StopInterrupted, StatusFailed, "interrupted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, db := newTestManager(t)
			// A one-entry queue with no consumers forces the second submit
			// to wait for shutdown. A parked task needs no queue entry.
			m.queue = make(chan *Task, 1)
			t.Cleanup(m.Stop)
			tool := &registry.Tool{Name: "shutdown_fixture", Version: "1.0.0", Kind: registry.KindUtility}
			queued, err := m.Submit(tool, nil, "")
			if err != nil {
				t.Fatal(err)
			}
			parked, err := m.SubmitPending(tool, nil, "", gateVerdict())
			if err != nil {
				t.Fatal(err)
			}
			created := make(chan struct{})
			m.SetSink(eventSinkFunc(func(event string, _ any) {
				if event == "task:created" {
					close(created)
				}
			}))
			submitted := make(chan error, 1)
			go func() {
				_, err := m.Submit(tool, nil, "")
				submitted <- err
			}()
			awaitTaskSignal(t, created, "second queued task")
			tc.stop(m)
			select {
			case err := <-submitted:
				if !errors.Is(err, errManagerStopping) {
					t.Fatalf("blocked enqueue returned %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("enqueue stayed blocked after shutdown")
			}
			if _, err := m.Submit(tool, nil, ""); !errors.Is(err, errManagerStopping) {
				t.Fatalf("closed manager accepted a task: %v", err)
			}
			if _, err := m.SubmitPending(tool, nil, "", gateVerdict()); !errors.Is(err, errManagerStopping) {
				t.Fatalf("closed manager accepted a pending gate: %v", err)
			}
			if len(m.tasks) != 3 {
				t.Fatalf("registered %d tasks, want 3", len(m.tasks))
			}
			for id := range m.tasks {
				assertTaskStatus(t, m, db, id, tc.status)
				row, err := db.GetTask(context.Background(), id)
				if err != nil || row.FailReason == nil || *row.FailReason != tc.reason {
					t.Fatalf("unexpected shutdown result for %s: %+v, %v", id, row, err)
				}
			}
			row, err := db.GetTask(context.Background(), parked.ID)
			if err != nil || row.GateDecision != "denied" {
				t.Fatalf("pending gate left open: %+v, %v", row, err)
			}
			if queued.GetStatus() != tc.status {
				t.Fatal("first queued task not finalized")
			}
		})
	}
}

func TestShutdownWaitsForAdmittedRegistration(t *testing.T) {
	m, db := newTestManager(t)
	t.Cleanup(m.Stop)
	conv, err := db.CreateConversation(context.Background(), "shutdown registration", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	resolving := make(chan struct{})
	release, unblock := taskTestBarrier(t)
	m.SetWorkspaceResolver(func(string) (string, bool) {
		close(resolving)
		<-release
		return "", false
	})
	tool := &registry.Tool{Name: "register_fixture", Version: "1.0.0", Kind: registry.KindUtility}
	type result struct {
		task *Task
		err  error
	}
	registered := make(chan result, 1)
	go func() {
		task, err := m.SubmitPending(tool, nil, conv.ID, gateVerdict())
		registered <- result{task, err}
	}()
	awaitTaskSignal(t, resolving, "admitted submission")
	stopped := make(chan struct{})
	go func() {
		m.Stop()
		close(stopped)
	}()
	awaitTaskSignal(t, m.stopping, "shutdown starting")
	unblock()
	awaitTaskSignal(t, stopped, "shutdown")
	select {
	case got := <-registered:
		if got.err != nil {
			t.Fatal(got.err)
		}
		assertTaskStatus(t, m, db, got.task.ID, StatusCanceled)
	case <-time.After(5 * time.Second):
		t.Fatal("admitted registration did not return")
	}
}

func TestTaskSinkCanDenyFromApprovalEvent(t *testing.T) {
	m, db := newTestManager(t)
	var events []string
	var denyErr error
	m.SetSink(eventSinkFunc(func(name string, payload any) {
		events = append(events, name)
		if name == "task:approval_required" {
			denyErr = m.Deny(payload.(approvalPayload).TaskID, "fixture denial")
		}
	}))
	done := make(chan struct{})
	var task *Task
	var submitErr error
	go func() {
		task, submitErr = m.SubmitPending(&registry.Tool{Name: "reentrant_gate", Version: "1.0.0"}, nil, "", gateVerdict())
		close(done)
	}()
	awaitTaskSignal(t, done, "reentrant denial")
	if submitErr != nil || denyErr != nil {
		t.Fatalf("submit=%v deny=%v", submitErr, denyErr)
	}
	assertTaskStatus(t, m, db, task.ID, StatusCanceled)
	want := []string{"task:created", "task:approval_required", "task:gate_decision", "task:status"}
	if len(events) != len(want) {
		t.Fatalf("events = %v, want %v", events, want)
	}
	for i, name := range want {
		if events[i] != name {
			t.Fatalf("events = %v, want %v", events, want)
		}
	}
}

func rejectCanceledWrites(t *testing.T, db *store.DB) {
	t.Helper()
	_, err := db.ExecContext(context.Background(), `
		CREATE TRIGGER reject_canceled BEFORE UPDATE OF status ON tasks
		WHEN NEW.status = 'canceled' BEGIN SELECT RAISE(ABORT, 'fixture refusal'); END;`)
	if err != nil {
		t.Fatal(err)
	}
}

func allowCanceledWrites(t *testing.T, db *store.DB) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), "DROP TRIGGER reject_canceled"); err != nil {
		t.Fatal(err)
	}
}

func TestCancelPersistenceFailureKeepsTaskRetryable(t *testing.T) {
	for _, pending := range []bool{false, true} {
		name := "queued"
		if pending {
			name = "pending"
		}
		t.Run(name, func(t *testing.T) {
			m, db := newTestManager(t)
			sink := newLifecycleSink()
			m.SetSink(sink)
			tool := &registry.Tool{Name: "retry_cancel", Version: "1.0.0"}
			var task *Task
			var err error
			before := StatusQueued
			if pending {
				task, err = m.SubmitPending(tool, nil, "", gateVerdict())
				before = StatusPendingConfirmation
			} else {
				task, err = m.Submit(tool, nil, "")
			}
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(m.Stop)
			rejectCanceledWrites(t, db)
			if err := m.Cancel(task.ID); err == nil {
				t.Fatal("rejected write was reported as a successful cancellation")
			}
			assertTaskStatus(t, m, db, task.ID, before)
			row, err := db.GetTask(context.Background(), task.ID)
			if err != nil || row.GateDecision != "" {
				t.Fatalf("decision changed after failed status write: %+v, %v", row, err)
			}
			if events := sink.statusesFor(task.ID); len(events) != 0 {
				t.Fatalf("published a status for rejected write: %+v", events)
			}
			allowCanceledWrites(t, db)
			if err := m.Cancel(task.ID); err != nil {
				t.Fatalf("retry Cancel: %v", err)
			}
			assertTaskStatus(t, m, db, task.ID, StatusCanceled)
		})
	}
}

func TestWorkerCompletionRetriesOnlyStatusWrite(t *testing.T) {
	m, db := newTestManager(t)
	m.workers = 1
	sink := newLifecycleSink()
	m.SetSink(sink)
	m.Start(context.Background())
	t.Cleanup(m.Stop)
	rejectCanceledWrites(t, db)
	started := make(chan struct{})
	tool := newRegisteredTool("retry_completion", func(ctx context.Context, _ registry.Input, _ registry.Emitter) (registry.Output, error) {
		close(started)
		<-ctx.Done()
		return registry.Output{}, ctx.Err()
	})
	task, err := m.Submit(tool, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	awaitTaskSignal(t, started, "worker startup")
	if err := m.Cancel(task.ID); err != nil {
		t.Fatal(err)
	}
	// With one worker, a following task reaching terminal proves that the
	// canceled task already returned from its first attempt at finalization.
	nextTool := newRegisteredTool("after_completion", func(context.Context, registry.Input, registry.Emitter) (registry.Output, error) {
		return registry.Output{}, nil
	})
	next, err := m.Submit(nextTool, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	waitTerminalStatusEvent(t, sink, next.ID, 5*time.Second)
	assertTaskStatus(t, m, db, task.ID, StatusCanceling)
	artifacts, err := db.ListArtifacts(context.Background(), task.ID)
	if err != nil || len(artifacts) != 2 {
		t.Fatalf("artifacts before retry = %v, err=%v", artifacts, err)
	}
	allowCanceledWrites(t, db)
	waitTerminalStatusEvent(t, sink, task.ID, 5*time.Second)
	assertTaskStatus(t, m, db, task.ID, StatusCanceled)
	artifacts, err = db.ListArtifacts(context.Background(), task.ID)
	if err != nil || len(artifacts) != 2 {
		t.Fatalf("retry duplicated artifacts: %v, err=%v", artifacts, err)
	}
	assertNoNonTerminalAfterTerminal(t, sink, task.ID)
}

func TestStopInterruptedKeepsRunningTaskInterrupted(t *testing.T) {
	if os.Getenv("AGENT1337_TEST_HELD_CHILD") == "1" {
		// A local child with no filesystem or network work. Its parent must reap it.
		time.Sleep(time.Minute)
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	childResult := make(chan error, 1)
	m, db := newTestManager(t)
	m.Start(t.Context())
	defer m.Stop()
	started := make(chan struct{})
	tool := fakeTool("shutdown_notes", 0)
	tool.Run = func(ctx context.Context, _ registry.Input, _ registry.Emitter) (registry.Output, error) {
		cmd := exec.CommandContext(ctx, exe, "-test.run=^TestStopInterruptedKeepsRunningTaskInterrupted$")
		cmd.Env = append(os.Environ(), "AGENT1337_TEST_HELD_CHILD=1")
		if err := cmd.Start(); err != nil {
			childResult <- err
			close(started)
			return registry.Output{}, err
		}
		close(started)
		err := cmd.Wait()
		if cmd.ProcessState == nil || ctx.Err() == nil {
			childResult <- errors.New("child ended before cancellation or was not reaped")
		} else {
			childResult <- nil
		}
		if ctx.Err() == nil {
			return registry.Output{}, err
		}
		return registry.Output{}, ctx.Err()
	}
	registry.Register(tool)
	task, err := m.Submit(tool, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	awaitTaskSignal(t, started, "running task")
	m.StopInterrupted()
	select {
	case err := <-childResult:
		if err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatal("manager returned before the child was reaped")
	}
	assertTaskStatus(t, m, db, task.ID, StatusFailed)
	row, err := db.GetTask(t.Context(), task.ID)
	if err != nil || row.FailReason == nil || *row.FailReason != "interrupted" {
		t.Fatalf("forced exit lost interruption: %+v %v", row, err)
	}
}
