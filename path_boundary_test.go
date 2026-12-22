package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Legacy workspace-open and artifact viewer bindings must not be escaped by
// a symlink planted inside the workspace. Real paths are resolved and then
// opened through the same contained primitive used by the project Workbench.
func TestLegacyWorkspacePathsRejectSymlinkEscapes(t *testing.T) {
	ws := t.TempDir()
	outside := t.TempDir()
	app := &App{workspace: ws}

	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("outside secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	outsidePNG := filepath.Join(outside, "secret.png")
	if err := os.WriteFile(outsidePNG, []byte("not actually png"), 0o644); err != nil {
		t.Fatal(err)
	}
	escape := filepath.Join(ws, "escape.txt")
	escapePNG := filepath.Join(ws, "escape.png")
	if err := os.Symlink(secret, escape); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := os.Symlink(outsidePNG, escapePNG); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}

	if err := app.WorkspaceOpen(escape); err == nil {
		t.Fatal("WorkspaceOpen opened a symlink escaping the workspace")
	}
	if _, err := app.ArtifactHex(escape, 0, 64); err == nil {
		t.Fatal("ArtifactHex read a symlink escaping the workspace")
	}
	if _, err := app.ArtifactPreview(escapePNG); err == nil {
		t.Fatal("ArtifactPreview read a symlink escaping the workspace")
	}

	// A regular file inside the workspace still works.
	inside := filepath.Join(ws, "inside.txt")
	if err := os.WriteFile(inside, []byte("inside bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	dump, err := app.ArtifactHex(inside, 0, 6)
	if err != nil {
		t.Fatalf("ArtifactHex inside workspace: %v", err)
	}
	if dump.Filename != "inside.txt" || dump.Size != int64(len("inside bytes")) || len(dump.Rows) == 0 {
		t.Fatalf("dump = %+v", dump)
	}
}
