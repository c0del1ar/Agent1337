package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"agent1337/internal/desktop"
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

func TestBootstrapFailureReleasesWorkspaceForNextLaunch(t *testing.T) {
	root := t.TempDir()
	// Fail after the lock and logger have been opened, before any native window starts.
	if err := os.Mkdir(filepath.Join(root, "app.db"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGENT1337_WORKSPACE", root)
	if err := runDesktop(); err == nil {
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
