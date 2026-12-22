package main

// Platform-neutral path safety helpers for managed project roots.
// Managed projects live below <workspace>/Projects; symlinks and
// Windows junctions/reparse points must never redirect that root or a
// child to somewhere outside the workspace.

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// samePath compares cleaned absolute paths, case-insensitively on
// Windows (where the filesystem is normally case-insensitive).
func samePath(a, b string) bool {
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		aa, bb = filepath.Clean(a), filepath.Clean(b)
	}
	aa, bb = filepath.Clean(aa), filepath.Clean(bb)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(aa, bb)
	}
	return aa == bb
}

// pathInside reports whether child is inside (or equal to) dir using
// cleaned paths, with Windows case folding.
func pathInside(child, dir string) bool {
	rel, err := filepath.Rel(dir, child)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

// ensureNoReparseFrom rejects symlinks/reparse points in any existing
// component of target below root. root must already be canonical
// (EvalSymlinks); callers resolve the workspace root first so platform
// path aliases above the workspace (for example /var on macOS) do not
// cause false positives.
func ensureNoReparseFrom(root, target string) error {
	root = filepath.Clean(root)
	target = filepath.Clean(target)
	if !pathInside(target, root) {
		return fmt.Errorf("managed project path escapes workspace: %s", target)
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == "." {
		return err
	}
	cur := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			return fmt.Errorf("managed project path escapes workspace: %s", target)
		}
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if os.IsNotExist(err) {
			continue // components after this are not created yet
		}
		if err != nil {
			return fmt.Errorf("managed project path: inspect %s: %w", cur, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("managed project path contains symlink: %s", cur)
		}
		reparse, err := isPathReparsePoint(cur)
		if err != nil {
			return fmt.Errorf("managed project path: inspect %s: %w", cur, err)
		}
		if reparse {
			return fmt.Errorf("managed project path contains reparse point: %s", cur)
		}
	}
	return nil
}

// resolveCanonicalInsideRoot resolves candidate (following symlinks) and
// verifies the real path stays inside root's real path. It is used by
// file-manager and legacy artifact viewer bindings so a symlink planted
// inside a workspace/project cannot redirect reads or OS launches outside
// the allowed root.
func resolveCanonicalInsideRoot(root, candidate string) (rootReal, real string, err error) {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", "", err
	}
	rootReal, err = filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return "", "", fmt.Errorf("root folder unavailable: %w", err)
	}
	abs, err := filepath.Abs(candidate)
	if err != nil {
		return "", "", err
	}
	real, err = filepath.EvalSymlinks(abs)
	if err != nil {
		return "", "", fmt.Errorf("path tidak ada: %w", err)
	}
	if !pathInside(real, rootReal) {
		return "", "", fmt.Errorf("path di luar workspace")
	}
	return rootReal, real, nil
}

// openCanonicalWorkspaceFile opens a regular workspace file after symlink
// resolution and containment validation, using the same openat2/os.Root
// containment primitive as the project Workbench to close TOCTOU swaps.
func openCanonicalWorkspaceFile(root, candidate string) (*os.File, string, os.FileInfo, error) {
	rootReal, real, err := resolveCanonicalInsideRoot(root, candidate)
	if err != nil {
		return nil, "", nil, err
	}
	rel, err := filepath.Rel(rootReal, real)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, "", nil, fmt.Errorf("path di luar workspace")
	}
	f, err := openWorkbenchContained(rootReal, filepath.ToSlash(rel), false)
	if err != nil {
		return nil, "", nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, "", nil, err
	}
	if !info.Mode().IsRegular() {
		f.Close()
		return nil, "", nil, fmt.Errorf("path bukan file biasa")
	}
	return f, real, info, nil
}
