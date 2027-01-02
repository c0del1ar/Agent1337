package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"agent1337/internal/agent"
	"agent1337/internal/desktop"
	"agent1337/internal/llm"
	"agent1337/internal/store"
)

type fakeDesktopHost struct {
	headlessDesktop
	pick     func(pathDialogKind, pathDialogOptions) (string, error)
	question func(quitQuestion) (quitChoice, error)
	alerts   int
	events   []string
	visible  bool
}

func (f *fakeDesktopHost) showError(string, string) { f.alerts++ }
func (f *fakeDesktopHost) ready() bool              { return true }
func (f *fakeDesktopHost) hide()                    { f.visible = false }
func (f *fakeDesktopHost) emit(name string, _ any)  { f.events = append(f.events, name) }
func (f *fakeDesktopHost) askQuit(q quitQuestion) (quitChoice, error) {
	return f.question(q)
}
func (f *fakeDesktopHost) pickPath(kind pathDialogKind, options pathDialogOptions) (string, error) {
	return f.pick(kind, options)
}

func TestHeadlessDesktopDialogReturnsUnavailable(t *testing.T) {
	app := NewApp(Deps{})
	defer app.cancel()
	_, err := app.AttachmentPick("reference", "")
	if !errors.Is(err, errDesktopUnavailable) {
		t.Fatalf("got %v, want %v", err, errDesktopUnavailable)
	}
}

func TestDesktopDialogCancellationDoesNotRegisterAnAttachment(t *testing.T) {
	desktop := &fakeDesktopHost{
		pick: func(kind pathDialogKind, options pathDialogOptions) (string, error) {
			if kind != openFile || options.Title != "Attach file as reference" || len(options.Filters) != 1 {
				t.Fatalf("unexpected picker: %v %+v", kind, options)
			}
			return "", nil
		},
	}
	app := NewApp(Deps{desktop: desktop})
	defer app.cancel()
	// With no database, attempting to register after Cancel would fail.
	if attachment, err := app.AttachmentPick("reference", ""); err != nil || attachment != nil {
		t.Fatalf("cancel returned attachment=%+v, err=%v", attachment, err)
	}
	app.DesktopAction("approvals", "")
	if !reflect.DeepEqual(desktop.events, []string{"desktop:action"}) {
		t.Fatalf("events = %v", desktop.events)
	}
}

func TestWindowCloseWhileChatActive(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), "app.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	started := make(chan struct{})
	rt := agent.New(nil, db, func(ctx context.Context) (*llm.Client, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}, nil, nil)
	defer rt.Shutdown()
	conv, err := db.CreateConversation(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeDesktopHost{visible: true}
	app := NewApp(Deps{DB: db, Agent: rt, desktop: fake})
	defer app.cancel()
	if app.beforeClose(ctx) {
		t.Fatal("an empty workspace prevented close")
	}
	expired, cancel := context.WithCancel(ctx)
	cancel()
	if !app.beforeClose(expired) || fake.alerts != 1 {
		t.Fatal("an activity read failure must cancel close and explain why")
	}
	fake.alerts = 0
	if _, err := rt.Submit(ctx, agent.Submission{ID: "test-close", ConversationID: conv.ID, Text: "Review meeting notes"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("chat did not reach the provider boundary")
	}

	fake.question = func(quitQuestion) (quitChoice, error) {
		if !app.confirmClose(ctx, true) {
			t.Fatal("a second close must wait for the open prompt")
		}
		return quitAnyway, errors.New("dialog unavailable")
	}
	if !app.beforeClose(ctx) || fake.alerts != 1 || app.forcedQuit.Load() {
		t.Fatal("a failed prompt must leave work running and notify the user")
	}
	answer := cancelQuit
	fake.question = func(q quitQuestion) (quitChoice, error) {
		if q.AllowTray != app.trayReady.Load() || q.Message == "" {
			t.Fatalf("unexpected dialog: %+v", q)
		}
		return answer, nil
	}
	if !app.beforeClose(ctx) || !rt.HasConversationWork() {
		t.Fatal("Cancel must preserve the active turn")
	}
	app.trayReady.Store(true)
	answer = keepInTray
	if !app.confirmClose(ctx, true) || fake.visible || !rt.HasConversationWork() {
		t.Fatal("a ready tray must keep the active turn running")
	}
	answer = quitAnyway
	if app.beforeClose(ctx) || !app.forcedQuit.Load() {
		t.Fatal("Quit anyway must allow interruption")
	}
}

func TestBootstrapFailureReleasesWorkspaceForNextLaunch(t *testing.T) {
	root := t.TempDir()
	// Fail after the lock and logger have been opened, before any native window starts.
	if err := os.Mkdir(filepath.Join(root, "app.db"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGENT1337_WORKSPACE", root)
	if err := runDesktop(&wailsDesktop{}); err == nil {
		t.Fatal("bootstrap succeeded with a directory in place of app.db")
	}
	lock, err := desktop.LockWorkspace(root)
	if err != nil {
		t.Fatalf("bootstrap leaked the workspace lock: %v", err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestDesktopSinkDropsEventsAfterDetach(t *testing.T) {
	host := &fakeDesktopHost{}
	app := NewApp(Deps{desktop: host})
	defer app.cancel()
	sink := desktopEventSink{app: app}
	sink.Emit("chat:delta", "first")
	app.desktop = headlessDesktop{}
	// A late status callback must not even try to read the closed store.
	sink.Emit("task:status", statusDTO{TaskID: "late", Status: "completed"})
	if !reflect.DeepEqual(host.events, []string{"chat:delta"}) {
		t.Fatalf("events = %v", host.events)
	}
}
