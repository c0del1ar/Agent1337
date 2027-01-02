package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"agent1337/internal/agent"
	"agent1337/internal/llm"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
)

func TestDesktopShutdownDrainsWritersOnceBeforePrivatePurge(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "app.db")
	db, err := store.Open(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	private, err := db.CreatePrivateConversation(ctx, "private notes", "")
	if err != nil {
		t.Fatal(err)
	}
	normal, err := db.CreateConversation(ctx, "notes", "")
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	rt := agent.New(nil, db, func(ctx context.Context) (*llm.Client, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}, nil, nil)
	tasks := taskmgr.New(db, root, nil)
	tasks.Start(context.Background())
	host := &fakeDesktopHost{question: func(quitQuestion) (quitChoice, error) { return quitAnyway, nil }}
	a := NewApp(Deps{DB: db, Agent: rt, Tasks: tasks, Workspace: root, desktop: host})
	defer a.waitShutdown()
	for i, id := range []string{"first", "queued"} {
		if _, err := a.ChatSubmit(agent.Submission{ID: id, ConversationID: normal.ID, Text: id}); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			select {
			case <-started:
			case <-ctx.Done():
				t.Fatal("missing active request")
			}
		}
	}
	if len(rt.Queue()) != 1 {
		t.Fatal("expected one waiting message")
	}

	// Hold a real request across shutdown and perform a final SQLite write.
	entered := make(chan struct{})
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	finished := make(chan error, 1)
	h := &wailsDesktop{bridge: a}
	guard := h.guardRuntime(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		select {
		case <-release:
			finished <- db.SetSetting(ctx, "desktop.test", `"joined"`)
		case <-ctx.Done():
			finished <- ctx.Err()
		}
	}))
	request := func() int {
		w := httptest.NewRecorder()
		guard.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/wails/runtime", nil))
		return w.Code
	}
	go request()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("request never entered")
	}
	if a.beforeClose(ctx) {
		t.Fatal("quit not accepted")
	}
	if request() != http.StatusServiceUnavailable {
		t.Fatal("runtime accepted a new call")
	}
	if err := a.ChatSend(normal.ID, "late", nil); !errors.Is(err, errDesktopClosing) {
		t.Fatalf("late call: %v", err)
	}
	done := make(chan error, 2)
	for range 2 {
		go func() { done <- a.waitShutdown() }()
	}
	select {
	case <-a.ctx.Done():
	case <-ctx.Done():
		t.Fatal("shutdown did not start")
	}
	expired, cancelWait := context.WithDeadline(ctx, time.Now().Add(-time.Second))
	defer cancelWait()
	if err := a.awaitCleanup(expired); !errors.Is(err, errShutdownTimeout) {
		t.Fatalf("waiting for a held writer: %v", err)
	}
	if _, err := db.GetConversation(ctx, private.ID); err != nil {
		t.Fatal("purged while a writer was active", err)
	}
	unblock()
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal("shutdown did not finish")
		}
	}
	if err := db.Ping(); err == nil {
		t.Fatal("database not closed")
	}
	reopened, err := store.Open(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if _, err := reopened.GetConversation(ctx, private.ID); err == nil {
		t.Fatal("private session persisted")
	}
	if saved, ok, err := reopened.GetSetting(ctx, "desktop.test"); err != nil || !ok || saved != `"joined"` {
		t.Fatalf("lost last write: %q %v", saved, err)
	}
	rows, err := reopened.ListMessages(ctx, normal.ID)
	if err != nil || len(rows) < 2 {
		t.Fatalf("lost durable queue: %+v %v", rows, err)
	}
	for _, row := range rows {
		if row.Content == "queued" {
			if row.RunID != "" {
				t.Fatal("shutdown dispatched a pending turn")
			}
			return
		}
	}
	t.Fatal("queued draft missing after reopening")
}

func TestQuitDuringAdmittedWorkCanBeCanceled(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "app.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	prompts := 0
	host := &fakeDesktopHost{question: func(q quitQuestion) (quitChoice, error) {
		prompts++
		if q.AllowTray {
			t.Error("tray not available")
		}
		return cancelQuit, nil
	}}
	a := NewApp(Deps{DB: db, desktop: host})
	defer a.cancel()
	// A playbook keeps this admission even when there is no active step.
	if !a.activity.enter() {
		t.Fatal("initial admission rejected")
	}
	if !a.confirmClose(t.Context(), true) || prompts != 1 {
		t.Fatal("active work skipped the question")
	}
	a.activity.leave()
	if !a.activity.enter() {
		t.Fatal("cancel did not leave admission open")
	}
	a.activity.leave()
	if a.beforeClose(t.Context()) || prompts != 1 {
		t.Fatal("idle quit should not prompt")
	}
	if a.activity.enter() {
		t.Fatal("idle quit left admission open")
	}
}

type heldPlaybookHost struct {
	headlessDesktop
	secondStarted bool
	started       chan struct{}
	release       chan struct{}
}

func (h *heldPlaybookHost) emit(name string, payload any) {
	if name != "playbook:step" {
		return
	}
	step := payload.(PlaybookStepEvent)
	if step.Step == 2 {
		h.secondStarted = true
	}
	if step.Step == 1 && step.Status == "done" {
		close(h.started)
		<-h.release
	}
}

func (h *heldPlaybookHost) askQuit(quitQuestion) (quitChoice, error) { return quitAnyway, nil }

func TestDesktopShutdownBetweenPlaybookSteps(t *testing.T) {
	host := &heldPlaybookHost{started: make(chan struct{}), release: make(chan struct{})}
	a := newWorkspaceTestAppWithHost(t, host)
	defer a.waitShutdown()
	unblock := sync.OnceFunc(func() { close(host.release) })
	defer unblock()
	pb, err := a.PlaybookSave(Playbook{Name: "Local notes", Steps: []PlaybookStep{{Tool: "workspace_info"}, {Tool: "workspace_info"}}})
	if err != nil {
		t.Fatal(err)
	}
	proj, err := a.WorkspaceCreate("Local Notes")
	if err != nil {
		t.Fatal(err)
	}
	r, err := a.PlaybookRun(pb.ID, proj.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-host.started:
	case <-time.After(8 * time.Second):
		t.Fatal("first inline step did not finish")
	}
	if a.beforeClose(t.Context()) || !a.forcedQuit.Load() {
		t.Fatal("missing quit prompt between steps")
	}
	a.beginShutdown()
	select {
	case <-a.ctx.Done():
	case <-time.After(8 * time.Second):
		t.Fatal("app still active")
	}
	unblock()
	if err := a.waitShutdown(); err != nil {
		t.Fatal(err)
	}
	if host.secondStarted {
		t.Fatal("shutdown started another step")
	}
	db, err := store.Open(filepath.Join(a.workspace, "app.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	row, err := db.GetRun(t.Context(), r.RunID)
	if err != nil || row.Status != store.RunStatusFailed || row.ErrorKind != "interrupted" {
		t.Fatalf("playbook outcome %s / %s: %v", row.Status, row.ErrorKind, err)
	}
}
