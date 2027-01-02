package desktop

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestWorkspaceLockAcrossProcesses(t *testing.T) {
	// A subprocess uses the same test binary to exercise the actual OS lock.
	if root := os.Getenv("AGENT1337_TEST_LOCK_ROOT"); root != "" {
		lock, err := LockWorkspace(root)
		switch {
		case errors.Is(err, ErrWorkspaceBusy):
			os.Exit(23)
		case err != nil:
			t.Fatal(err)
		default:
			// This subprocess intentionally exits without closing the handle.
			_ = lock
			os.Exit(0)
		}
	}

	root := t.TempDir()
	acquireFromChild := func(path string, wantBusy bool) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestWorkspaceLockAcrossProcesses$")
		cmd.Env = append(os.Environ(), "AGENT1337_TEST_LOCK_ROOT="+path)
		output, err := cmd.CombinedOutput()
		if wantBusy {
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 23 {
				t.Fatalf("child should see busy workspace, got %v: %s", err, output)
			}
			return
		}
		if err != nil {
			t.Fatalf("child should acquire free workspace, got %v: %s", err, output)
		}
	}
	lock, err := LockWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Close() })

	acquireFromChild(root, true)
	if alias := filepath.Join(t.TempDir(), "alias"); os.Symlink(root, alias) == nil {
		acquireFromChild(alias, true)
	}
	acquireFromChild(t.TempDir(), false)

	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	acquireFromChild(root, false)
	afterExit, err := LockWorkspace(root)
	if err != nil {
		t.Fatalf("lock was not released when child exited: %v", err)
	}
	_ = afterExit.Close()
}

func TestLaunchLockDoesNotReleaseWorkspace(t *testing.T) {
	root := t.TempDir()
	launch, err := LockLaunch(root)
	if err != nil {
		t.Fatal(err)
	}
	defer launch.Close()
	owner, err := LockWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	if second, err := LockLaunch(root); !errors.Is(err, ErrWorkspaceBusy) {
		if second != nil {
			_ = second.Close()
		}
		t.Fatalf("launch during bootstrap must not register the native ID: %v", err)
	}
	if err := launch.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := LockLaunch(root)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	if second, err := LockWorkspace(root); !errors.Is(err, ErrWorkspaceBusy) {
		if second != nil {
			_ = second.Close()
		}
		t.Fatalf("launch after DOM ready must not open SQLite: %v", err)
	}
}
