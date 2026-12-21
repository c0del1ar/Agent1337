//go:build !windows

package main

import "os"

// os.Lstat already exposes symlinks on Unix; ensureNoReparseFrom checks
// ModeSymlink before calling this hook.
func isPathReparsePoint(path string) (bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return false, err
	}
	return info.Mode()&os.ModeSymlink != 0, nil
}
