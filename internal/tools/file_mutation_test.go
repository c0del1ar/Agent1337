package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

func TestApprovedFileMutationRejectsAnOlderVersion(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "notes.txt")
	if err := os.WriteFile(path, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	first := map[string]any{"file": path, "old_string": "original", "new_string": "first edit"}
	second := map[string]any{"root": root, "rel_path": "notes.txt", "content": "second edit"}
	_, firstApproval, err := PrepareFileApproval("edit_file", first)
	if err != nil {
		t.Fatal(err)
	}
	_, secondApproval, err := PrepareFileApproval("write_file", second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runEditFile(t.Context(), registry.Input{Params: first, Extra: firstApproval}, nopEmitter{}); err != nil {
		t.Fatal(err)
	}
	if _, err := runWriteFile(t.Context(), registry.Input{Params: second, Extra: secondApproval}, nopEmitter{}); err == nil || !strings.Contains(err.Error(), "file changed") {
		t.Fatalf("stale approval was accepted: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "first edit" {
		t.Fatalf("newer contents were lost: %q, %v", got, err)
	}
}
