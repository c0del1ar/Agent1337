package main

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// openWorkbenchContained opens a project-relative path on Linux using
// openat2 with RESOLVE_BENEATH | RESOLVE_NO_SYMLINKS | RESOLVE_NO_MAGICLINKS.
// This prevents both directory traversal and a time-of-check/time-of-use
// symlink swap from escaping the project root. Falls back to os.Root on
// kernels without openat2 support (still anchored to the project root).
func openWorkbenchContained(root, rel string, wantDir bool) (*os.File, error) {
	name := filepath.FromSlash(rel)
	if name == "" {
		name = "."
	}
	rootFD, err := unix.Open(root, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if err == nil {
		flags := uint64(unix.O_RDONLY | unix.O_CLOEXEC)
		if wantDir {
			flags |= uint64(unix.O_DIRECTORY)
		}
		how := &unix.OpenHow{
			Flags:   flags,
			Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS,
		}
		fd, openErr := unix.Openat2(rootFD, name, how)
		_ = unix.Close(rootFD)
		if openErr == nil {
			f := os.NewFile(uintptr(fd), filepath.Join(root, name))
			if f == nil {
				_ = unix.Close(fd)
				return nil, errors.New("workbench: invalid file descriptor")
			}
			return f, nil
		}
		if !errors.Is(openErr, unix.ENOSYS) && !errors.Is(openErr, unix.EINVAL) {
			return nil, openErr
		}
		return openViaRoot(root, rel)
	}
	if !errors.Is(err, unix.EINVAL) && !errors.Is(err, unix.ENOSYS) {
		return nil, err
	}
	return openViaRoot(root, rel)
}
