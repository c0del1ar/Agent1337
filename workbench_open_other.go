//go:build !linux

package main

import "os"

// openWorkbenchContained uses os.Root containment on non-Linux platforms.
// os.Root rejects components that resolve outside the anchored project root;
// pre-open symlink/reparse checks provide the stricter policy on top of it.
func openWorkbenchContained(root, rel string, wantDir bool) (*os.File, error) {
	return openViaRoot(root, rel)
}
