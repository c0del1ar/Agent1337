package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agent1337/internal/housekeeping"
)

func TestWorkspaceCreateManagedProject(t *testing.T) {
	app := newWorkspaceTestApp(t)

	entry, err := app.WorkspaceCreate("Acme Client!")
	if err != nil {
		t.Fatalf("WorkspaceCreate: %v", err)
	}
	wsReal, err := filepath.EvalSymlinks(app.workspace)
	if err != nil {
		t.Fatal(err)
	}
	wantPath := filepath.Join(wsReal, "Projects", "acme-client")
	if !samePath(entry.Path, wantPath) {
		t.Fatalf("path = %s, want %s", entry.Path, wantPath)
	}
	if entry.Name != "Acme Client!" {
		t.Fatalf("name = %q, want Acme Client!", entry.Name)
	}
	for _, dir := range []string{"audit", "Attachments", "Results", "logs"} {
		if st, err := os.Stat(filepath.Join(entry.Path, dir)); err != nil || !st.IsDir() {
			t.Errorf("layout directory %s missing: %v", dir, err)
		}
	}
	m, ok := readManagedMarker(entry.Path)
	if !ok || m.ID != entry.ID || m.Status != "complete" {
		t.Fatalf("marker = %+v/%v, want complete marker for %s", m, ok, entry.ID)
	}
	list, err := app.WorkspaceList()
	if err != nil || len(list) != 1 || list[0].ID != entry.ID {
		t.Fatalf("WorkspaceList = %+v/%v, want one managed project", list, err)
	}
	// Detach keeps the folder and its marker intact.
	if err := app.WorkspaceRemove(entry.ID); err != nil {
		t.Fatalf("WorkspaceRemove: %v", err)
	}
	if _, err := os.Stat(filepath.Join(entry.Path, "Results")); err != nil {
		t.Errorf("managed folder must survive detach: %v", err)
	}
}

func TestWorkspaceCreateCollisionAndExistingFolder(t *testing.T) {
	app := newWorkspaceTestApp(t)
	first, err := app.WorkspaceCreate("Client")
	if err != nil {
		t.Fatal(err)
	}
	second, err := app.WorkspaceCreate("Client")
	if err != nil {
		t.Fatal(err)
	}
	if samePath(first.Path, second.Path) || !strings.HasSuffix(second.Path, "client-2") {
		t.Fatalf("second path = %s, first = %s; want distinct -2 suffix", second.Path, first.Path)
	}
	if second.Name != "Client (2)" {
		t.Fatalf("second name = %q, want Client (2)", second.Name)
	}
	// Case-insensitive name/slug collision (Windows parity) picks a new path.
	thirdCase, err := app.WorkspaceCreate("client")
	if err != nil {
		t.Fatal(err)
	}
	if samePath(thirdCase.Path, first.Path) || samePath(thirdCase.Path, second.Path) ||
		!strings.HasSuffix(thirdCase.Path, "client-3") {
		t.Fatalf("case-collision path = %s, want client-3", thirdCase.Path)
	}

	// A pre-existing unmanaged folder must not be reused or overwritten.
	root := filepath.Join(filepath.Dir(first.Path))
	existing := filepath.Join(root, "pre-existing")
	if err := os.MkdirAll(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(existing, "keep.txt")
	if err := os.WriteFile(sentinel, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	third, err := app.WorkspaceCreate("Pre Existing")
	if err != nil {
		t.Fatal(err)
	}
	if samePath(third.Path, existing) || !strings.HasSuffix(third.Path, "pre-existing-2") {
		t.Fatalf("third path = %s, want pre-existing-2", third.Path)
	}
	raw, err := os.ReadFile(sentinel)
	if err != nil || string(raw) != "keep" {
		t.Fatalf("existing folder was modified: %q %v", raw, err)
	}
}

func TestWorkspaceCreateRejectsUnsafeNames(t *testing.T) {
	app := newWorkspaceTestApp(t)
	bad := []string{
		"", "   ", ".", "..", "../escape", `a/b`, `a\b`,
		"CON", "con.txt", "NUL", "COM1", "LPT9.log", "bad\x00name", strings.Repeat("x", 100),
	}
	for _, name := range bad {
		if _, err := app.WorkspaceCreate(name); err == nil {
			t.Errorf("WorkspaceCreate(%q) succeeded, want rejection", name)
		}
	}
	if list, _ := app.WorkspaceList(); len(list) != 0 {
		t.Fatalf("rejected names registered projects: %+v", list)
	}
}

func TestWorkspaceCreateRejectsSymlinkedProjectsRoot(t *testing.T) {
	app := newWorkspaceTestApp(t)
	outside := t.TempDir()
	root := filepath.Join(app.workspace, "Projects")
	if err := os.MkdirAll(filepath.Dir(root), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, root); err != nil {
		t.Skipf("symlink unavailable on this platform: %v", err)
	}
	if _, err := app.WorkspaceCreate("Escaped"); err == nil {
		t.Fatal("WorkspaceCreate followed a symlinked Projects root")
	}
	if _, err := os.Stat(filepath.Join(outside, "escaped")); !os.IsNotExist(err) {
		t.Fatalf("managed creation wrote outside workspace: %v", err)
	}
}

func TestReconcileManagedProjectsAdoptsAndCleansStaging(t *testing.T) {
	app := newWorkspaceTestApp(t)
	root, err := app.managedProjectsRootLocked()
	if err != nil {
		t.Fatal(err)
	}
	id := "ws_01RECOVERY0000000000000000"
	dir := filepath.Join(root, "interrupted")
	if err := os.MkdirAll(filepath.Join(dir, "Results"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeManagedMarker(dir, managedProjectMarker{
		Version: 1, ID: id, Name: "Interrupted", CreatedAt: 1, Status: managedMarkerPending,
	}); err != nil {
		t.Fatal(err)
	}
	staging := filepath.Join(root, managedStagingDir, "ws_01STALE00000000000000000000")
	if err := os.MkdirAll(staging, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeManagedMarker(staging, managedProjectMarker{
		Version: 1, ID: "ws_01STALE00000000000000000000", Name: "Stale", CreatedAt: 1, Status: managedMarkerPending,
	}); err != nil {
		t.Fatal(err)
	}
	unowned := filepath.Join(root, managedStagingDir, "unowned")
	if err := os.MkdirAll(unowned, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := app.reconcileManagedProjects(); err != nil {
		t.Fatalf("reconcileManagedProjects: %v", err)
	}
	list, err := app.WorkspaceList()
	if err != nil || len(list) != 1 || list[0].ID != id || !samePath(list[0].Path, dir) {
		t.Fatalf("reconciled list = %+v/%v, want adopted %s", list, err, id)
	}
	if m, ok := readManagedMarker(dir); !ok || m.Status != managedMarkerComplete {
		t.Fatalf("adopted marker = %+v/%v, want complete", m, ok)
	}
	if _, err := os.Stat(staging); !os.IsNotExist(err) {
		t.Errorf("stale app-owned staging folder not removed: %v", err)
	}
	if _, err := os.Stat(unowned); err != nil {
		t.Errorf("unowned staging-like folder removed: %v", err)
	}
}

func TestHousekeepingLeavesManagedProjectsAlone(t *testing.T) {
	app := newWorkspaceTestApp(t)
	entry, err := app.WorkspaceCreate("Keep Me")
	if err != nil {
		t.Fatal(err)
	}
	// Make the project folder look old; only workspace/Results orphans
	// are sweep candidates, never Projects/.
	old := time.Now().Add(-2 * housekeeping.OrphanGrace)
	if err := os.Chtimes(entry.Path, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := housekeeping.Run(context.Background(), app.db, app.workspace); err != nil {
		t.Fatalf("housekeeping.Run: %v", err)
	}
	if _, err := os.Stat(filepath.Join(entry.Path, "Results")); err != nil {
		t.Errorf("managed project removed by housekeeping: %v", err)
	}
	// Manual add still rejects managed folders because they are nested
	// inside the main workspace.
	if _, err := app.workspaceAddPath(entry.Path); err == nil {
		t.Error("workspaceAddPath accepted a managed project inside main workspace")
	}
}

func TestWorkspaceRemoveDoesNotReconcileDetachedProject(t *testing.T) {
	app := newWorkspaceTestApp(t)
	entry, err := app.WorkspaceCreate("Detached Project")
	if err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(entry.Path, "Results", "keep.txt")
	if err := os.WriteFile(sentinel, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.WorkspaceRemove(entry.ID); err != nil {
		t.Fatalf("WorkspaceRemove: %v", err)
	}
	if _, err := os.Stat(entry.Path); err != nil {
		t.Fatalf("detached folder must stay on disk: %v", err)
	}
	if m, ok := readManagedMarker(entry.Path); !ok || m.Status != managedMarkerDetached {
		t.Fatalf("detached marker = %+v/%v, want detached", m, ok)
	}

	if err := app.reconcileManagedProjects(); err != nil {
		t.Fatalf("reconcileManagedProjects: %v", err)
	}
	list, err := app.WorkspaceList()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("detached project was auto-registered by reconciliation: %+v", list)
	}
	if raw, err := os.ReadFile(sentinel); err != nil || string(raw) != "keep" {
		t.Fatalf("detached project contents changed: %q %v", raw, err)
	}

	// Even a legacy/unrecognized non-pending marker with valid fields must
	// not be adopted merely because the folder is unregistered.
	orphan := filepath.Join(filepath.Dir(entry.Path), "complete-unregistered")
	if err := os.MkdirAll(filepath.Join(orphan, "Results"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeManagedMarker(orphan, managedProjectMarker{
		Version: 1, ID: "ws_01COMPLETE0000000000000000", Name: "Complete Orphan",
		CreatedAt: 1, Status: managedMarkerComplete,
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.reconcileManagedProjects(); err != nil {
		t.Fatal(err)
	}
	if list, _ := app.WorkspaceList(); len(list) != 0 {
		t.Fatalf("unregistered complete marker was adopted: %+v", list)
	}
	if _, err := os.Stat(orphan); err != nil {
		t.Fatalf("unregistered complete folder should stay untouched: %v", err)
	}
}
