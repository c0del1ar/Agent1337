//go:build windows

package main

import (
	"os"

	"golang.org/x/sys/windows"
)

// isPathReparsePoint also catches directory junctions and other Windows
// reparse points that os.Lstat may not report as ModeSymlink.
func isPathReparsePoint(path string) (bool, error) {
	if _, err := os.Lstat(path); err != nil {
		return false, err
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false, err
	}
	attrs, err := windows.GetFileAttributes(p)
	if err != nil {
		return false, err
	}
	return attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0, nil
}
