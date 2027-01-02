package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

var ErrWorkspaceBusy = errors.New("the workspace is already open")

// LockWorkspace serializes processes that use the same workspace. The lock
// lives on the open file descriptor, so an interrupted process leaves only
// the filename behind. Never unlink it while another process may have it open.
func LockWorkspace(root string) (*os.File, error) {
	return lockFile(root, ".agent1337.lock")
}

// LockLaunch keeps another process from registering the native instance ID
// between workspace acquisition and the owner's first ready webview.
func LockLaunch(root string) (*os.File, error) {
	return lockFile(root, ".agent1337.launch.lock")
}

func lockFile(root, name string) (*os.File, error) {
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("resolve workspace for lock: %w", err)
	}
	file, err := os.OpenFile(filepath.Join(canonical, name), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open workspace lock: %w", err)
	}
	if err := lockWorkspaceFile(file); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("acquire workspace lock: %w", err)
	}
	return file, nil
}
