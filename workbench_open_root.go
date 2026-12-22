package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// openViaRoot opens a project-relative path through an os.Root anchored to
// the project directory. os.Root prevents any path component from escaping
// the root even when the filesystem changes concurrently.
func openViaRoot(root, rel string) (*os.File, error) {
	fi, err := os.Lstat(root)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("project root is not a safe directory")
	}
	if reparse, err := isPathReparsePoint(root); err != nil || reparse {
		return nil, fmt.Errorf("project root is a reparse point")
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	name := filepath.FromSlash(rel)
	if name == "" {
		name = "."
	}
	return r.Open(name)
}
