package main

// Managed projects ("New Project" beginner flow): folders created by the
// app under <workspace>/Projects, with a tiny marker file for crash
// reconciliation. Registration stays in settings `workspaces.list` like
// manually-added folders; removal still detaches without deleting files.
//
// Security invariants:
//   - creation stays inside the canonical <workspace>/Projects root;
//   - user-supplied names are reduced to a single safe path component
//     (rejecting traversal, separators, control chars, Windows reserved
//     device names and oversized input);
//   - symlinks/junctions/reparse points below the workspace are rejected;
//   - existing folders are never overwritten (unique slug suffix instead);
//   - staging is populated with the full layout + marker before the
//     atomic rename, and startup reconciles interrupted creations.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/oklog/ulid/v2"

	"agent1337/internal/audit"
)

const (
	managedProjectsDir       = "Projects"
	managedStagingDir        = ".staging"
	managedProjectMarkerFile = ".agent1337-project.json"
	managedMarkerVersion     = 1
	managedMaxNameRunes      = 80
	managedMaxProjectSlug    = 60
)

// Marker lifecycle: pending -> complete on successful creation, detached
// when a registered project is intentionally removed from the registry,
// aborted when a failed creation is rolled back. Startup reconciliation
// adopts ONLY pending markers; complete/detached/aborted folders that are
// unregistered are intentional state and must never be auto-registered.
const (
	managedMarkerPending  = "pending"
	managedMarkerComplete = "complete"
	managedMarkerDetached = "detached"
	managedMarkerAborted  = "aborted"
)

// managedProjectMarker is written into managed project directories so a
// crash between rename and registry save can be reconciled safely.
type managedProjectMarker struct {
	Version   int    `json:"version"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt int64  `json:"createdAt"`
	Status    string `json:"status,omitempty"` // pending | complete
}

// WorkspaceCreate creates and registers a managed project below
// <workspace>/Projects. It does not create authorization scope: a
// project folder and its Authorized Scope are deliberately separate.
func (a *App) WorkspaceCreate(name string) (*WorkspaceEntry, error) {
	displayName, baseSlug, err := validateManagedProjectName(name)
	if err != nil {
		return nil, err
	}

	a.workspaceMu.Lock()
	defer a.workspaceMu.Unlock()

	root, err := a.managedProjectsRootLocked()
	if err != nil {
		return nil, err
	}
	list, err := a.loadWorkspaces()
	if err != nil {
		return nil, err
	}
	target, entryName, err := chooseManagedProject(root, list, baseSlug, displayName)
	if err != nil {
		return nil, err
	}

	id := "ws_" + ulid.Make().String()
	stagingRoot := filepath.Join(root, managedStagingDir)
	if err := os.MkdirAll(stagingRoot, 0o755); err != nil {
		return nil, fmt.Errorf("projects: create staging root: %w", err)
	}
	if err := ensureNoReparseFrom(root, stagingRoot); err != nil {
		return nil, err
	}
	stagingDir := filepath.Join(stagingRoot, id)
	if err := os.Mkdir(stagingDir, 0o755); err != nil {
		return nil, fmt.Errorf("projects: create staging folder: %w", err)
	}
	stagingLive := true
	defer func() {
		if stagingLive {
			_ = os.RemoveAll(stagingDir)
		}
	}()
	// Layout is complete before the folder becomes visible under its
	// final name.
	for _, dir := range []string{"audit", "Attachments", "Results", "logs"} {
		if err := os.MkdirAll(filepath.Join(stagingDir, dir), 0o755); err != nil {
			return nil, fmt.Errorf("projects: create %s: %w", dir, err)
		}
	}
	now := time.Now().Unix()
	if err := writeManagedMarker(stagingDir, managedProjectMarker{
		Version: managedMarkerVersion, ID: id, Name: entryName, CreatedAt: now, Status: managedMarkerPending,
	}); err != nil {
		return nil, err
	}

	// Check the destination immediately before rename and never clobber
	// an existing directory (including one created concurrently).
	if _, err := os.Lstat(target); err == nil {
		return nil, fmt.Errorf("projects: destination already exists: %s", target)
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("projects: inspect destination: %w", err)
	}
	if err := ensureNoReparseFrom(root, target); err != nil {
		return nil, err
	}
	if err := os.Rename(stagingDir, target); err != nil {
		return nil, fmt.Errorf("projects: finalize folder: %w", err)
	}
	stagingLive = false
	targetLive := true
	defer func() {
		if targetLive {
			cleanupManagedProjectTarget(target)
		}
	}()

	entry := WorkspaceEntry{ID: id, Name: entryName, Path: target}
	list = append(list, entry)
	if err := a.saveWorkspaces(list); err != nil {
		return nil, err
	}
	targetLive = false
	// The registry entry is now authoritative. If this best-effort marker
	// update is interrupted, the folder remains pending while registered;
	// reconciliation finalizes that marker on next start without re-adopting.
	if err := writeManagedMarker(target, managedProjectMarker{
		Version: managedMarkerVersion, ID: id, Name: entryName, CreatedAt: now, Status: managedMarkerComplete,
	}); err != nil {
		a.logger.Warn("projects: finalize marker after registry save", "project", id, "err", err)
	}
	if a.audit != nil {
		a.audit.Record(audit.EventWorkspaceAdd, "", "", audit.Detail{
			"id": entry.ID, "name": entry.Name, "path": entry.Path, "managed": true,
		}, audit.OutcomeOk)
	}
	return &entry, nil
}

// managedProjectsRootLocked resolves the canonical managed root and
// creates it if needed. Caller holds workspaceMu.
func (a *App) managedProjectsRootLocked() (string, error) {
	abs, err := filepath.Abs(a.workspace)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return "", fmt.Errorf("projects: create workspace: %w", err)
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("projects: resolve workspace: %w", err)
	}
	root := filepath.Join(real, managedProjectsDir)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", fmt.Errorf("projects: create root: %w", err)
	}
	if err := ensureNoReparseFrom(real, root); err != nil {
		return "", err
	}
	info, err := os.Lstat(root)
	if err != nil {
		return "", fmt.Errorf("projects: inspect root: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("projects: root is not a directory: %s", root)
	}
	return root, nil
}

// validateManagedProjectName validates user input and derives a safe
// single-component slug. Display name is trimmed; slug lowercases ASCII
// and replaces separators with '-'.
func validateManagedProjectName(name string) (displayName, slug string, err error) {
	displayName = strings.TrimSpace(name)
	if displayName == "" {
		return "", "", fmt.Errorf("project name is required")
	}
	if !utf8.ValidString(displayName) {
		return "", "", fmt.Errorf("project name must be valid UTF-8")
	}
	if utf8.RuneCountInString(displayName) > managedMaxNameRunes {
		return "", "", fmt.Errorf("project name is too long (max %d characters)", managedMaxNameRunes)
	}
	if displayName == "." || displayName == ".." {
		return "", "", fmt.Errorf("project name cannot be dot or dot-dot")
	}
	if strings.ContainsAny(displayName, `/\`) {
		return "", "", fmt.Errorf("project name cannot contain path separators")
	}
	for _, r := range displayName {
		if r < 0x20 || r == 0x7f {
			return "", "", fmt.Errorf("project name cannot contain control characters")
		}
	}
	if windowsReservedBase(displayName) {
		return "", "", fmt.Errorf("project name %q is reserved on Windows", displayName)
	}

	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(displayName) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		default:
			if b.Len() > 0 && !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	slug = strings.Trim(b.String(), "-")
	if slug == "" {
		slug = "project"
	}
	if len(slug) > managedMaxProjectSlug {
		slug = strings.TrimRight(slug[:managedMaxProjectSlug], "-")
		if slug == "" {
			slug = "project"
		}
	}
	if windowsReservedBase(slug) {
		slug += "-project"
	}
	if slug == managedStagingDir {
		slug += "-project"
	}
	return displayName, slug, nil
}

func windowsReservedBase(name string) bool {
	base := strings.TrimRight(strings.TrimSpace(name), ". ")
	if base == "" {
		return false
	}
	stem := base
	if i := strings.IndexByte(stem, '.'); i >= 0 {
		stem = stem[:i]
	}
	upper := strings.ToUpper(stem)
	switch upper {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	if len(upper) == 4 && (strings.HasPrefix(upper, "COM") || strings.HasPrefix(upper, "LPT")) {
		c := upper[3]
		return c >= '1' && c <= '9'
	}
	return false
}

// chooseManagedProject picks a non-colliding slug/path and display name.
// Collisions are resolved with -2, -3, ... rather than overwriting or
// reusing an existing folder.
func chooseManagedProject(root string, list []WorkspaceEntry, baseSlug, baseName string) (string, string, error) {
	for i := 1; i <= 999; i++ {
		slug := baseSlug
		name := baseName
		if i > 1 {
			slug = fmt.Sprintf("%s-%d", baseSlug, i)
			name = fmt.Sprintf("%s (%d)", baseName, i)
		}
		target := filepath.Join(root, slug)
		if !pathInside(target, root) || samePath(target, root) {
			return "", "", fmt.Errorf("projects: invalid target path")
		}
		pathTaken := false
		nameTaken := false
		for _, w := range list {
			if samePath(w.Path, target) {
				pathTaken = true
			}
			if strings.EqualFold(strings.TrimSpace(w.Name), strings.TrimSpace(name)) {
				nameTaken = true
			}
		}
		if pathTaken || nameTaken {
			continue
		}
		if _, err := os.Lstat(target); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return "", "", fmt.Errorf("projects: inspect destination: %w", err)
		}
		return target, name, nil
	}
	return "", "", fmt.Errorf("projects: too many projects with this name")
}

func writeManagedMarker(dir string, m managedProjectMarker) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, managedProjectMarkerFile+".tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return fmt.Errorf("projects: write marker: %w", err)
	}
	if err := os.Rename(tmp, filepath.Join(dir, managedProjectMarkerFile)); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("projects: install marker: %w", err)
	}
	return nil
}

// cleanupManagedProjectTarget marks a failed creation aborted before
// removal so a locked/partially removed folder can never be mistaken for
// an interrupted creation on the next startup.
func cleanupManagedProjectTarget(dir string) {
	if m, ok := readManagedMarker(dir); ok {
		m.Status = managedMarkerAborted
		_ = writeManagedMarker(dir, m)
	}
	for attempt := 0; attempt < 3; attempt++ {
		err := os.RemoveAll(dir)
		if err == nil || os.IsNotExist(err) {
			return
		}
		time.Sleep(time.Duration(attempt+1) * 50 * time.Millisecond)
	}
}

func readManagedMarker(dir string) (managedProjectMarker, bool) {
	path := filepath.Join(dir, managedProjectMarkerFile)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
		return managedProjectMarker{}, false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return managedProjectMarker{}, false
	}
	var m managedProjectMarker
	if err := json.Unmarshal(raw, &m); err != nil {
		return managedProjectMarker{}, false
	}
	if m.Version != managedMarkerVersion || !strings.HasPrefix(m.ID, "ws_") ||
		len(m.ID) > 64 || strings.TrimSpace(m.Name) == "" ||
		!utf8.ValidString(m.Name) || strings.ContainsAny(m.Name, `/\`) ||
		strings.ContainsAny(m.ID, `/\`) {
		return managedProjectMarker{}, false
	}
	for _, r := range m.ID + m.Name {
		if r < 0x20 || r == 0x7f {
			return managedProjectMarker{}, false
		}
	}
	return m, true
}

// reconcileManagedProjects runs at startup before the UI reads projects.
// It:
//   - removes app-owned staging folders left by an interrupted create;
//   - adopts complete/pending managed folders whose marker is valid but
//     whose registry save was interrupted;
//   - never touches folder contents or manually added projects.
//
// Caller must not hold workspaceMu.
func (a *App) reconcileManagedProjects() error {
	if a.workspace == "" || a.db == nil {
		return nil
	}
	a.workspaceMu.Lock()
	defer a.workspaceMu.Unlock()

	abs, err := filepath.Abs(a.workspace)
	if err != nil {
		return err
	}
	real, err := filepath.EvalSymlinks(abs)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("projects: resolve workspace: %w", err)
	}
	root := filepath.Join(real, managedProjectsDir)
	info, err := os.Lstat(root)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("projects: inspect root: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("projects: root is a symlink: %s", root)
	}
	if err := ensureNoReparseFrom(real, root); err != nil {
		return err
	}
	if !info.IsDir() {
		return nil
	}

	// Clean only staging directories carrying our marker.
	stagingRoot := filepath.Join(root, managedStagingDir)
	if entries, err := os.ReadDir(stagingRoot); err == nil {
		if err := ensureNoReparseFrom(root, stagingRoot); err == nil {
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				dir := filepath.Join(stagingRoot, e.Name())
				if err := ensureNoReparseFrom(stagingRoot, dir); err != nil {
					continue
				}
				if _, ok := readManagedMarker(dir); ok {
					_ = os.RemoveAll(dir)
				}
			}
		}
	}

	list, err := a.loadWorkspaces()
	if err != nil {
		return err
	}
	changed := false
	adopted := 0
	entries, err := os.ReadDir(root)
	if err != nil {
		return fmt.Errorf("projects: read root: %w", err)
	}
	for _, e := range entries {
		if !e.IsDir() || e.Name() == managedStagingDir {
			continue
		}
		dir := filepath.Join(root, e.Name())
		m, ok := readManagedMarker(dir)
		if !ok {
			continue
		}
		if err := ensureNoReparseFrom(root, dir); err != nil {
			a.logger.Warn("projects: skip unsafe marker dir", "dir", dir, "err", err)
			continue
		}
		var pathMatch *WorkspaceEntry
		idMatch := false
		for i := range list {
			if samePath(list[i].Path, dir) {
				pathMatch = &list[i]
			}
			if list[i].ID == m.ID {
				idMatch = true
			}
		}
		pending := m.Status == managedMarkerPending
		if pathMatch != nil {
			// Interrupted after registry save but before marker finalize:
			// complete the marker for the same registered project only.
			if pathMatch.ID == m.ID && pending {
				m.Status = managedMarkerComplete
				_ = writeManagedMarker(dir, m)
			}
			continue
		}
		if idMatch {
			continue // same id already points elsewhere; do not duplicate
		}
		if !pending {
			// complete/detached/aborted folders are intentional state:
			// a valid marker alone never implies auto-registration.
			continue
		}
		entry := WorkspaceEntry{ID: m.ID, Name: m.Name, Path: dir}
		list = append(list, entry)
		changed = true
		adopted++
		m.Status = managedMarkerComplete
		_ = writeManagedMarker(dir, m)
		if a.audit != nil {
			a.audit.Record(audit.EventWorkspaceAdd, "", "", audit.Detail{
				"id": entry.ID, "name": entry.Name, "path": entry.Path,
				"managed": true, "recovered": true,
			}, audit.OutcomeOk)
		}
	}
	if changed {
		if err := a.saveWorkspaces(list); err != nil {
			return err
		}
		a.logger.Warn("projects: reconciled interrupted managed project creation", "adopted", adopted)
	}
	return nil
}
