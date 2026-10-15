//go:build !windows

package tools

// Deteksi ECONNREFUSED di Unix: errno asli, errors.Is menangani
// pembungkusan (net.OpError → os.SyscallError → syscall.Errno).

import (
	"errors"
	"syscall"
)

// isConnRefused melaporkan apakah err adalah connection refused (RST).
func isConnRefused(err error) bool {
	return errors.Is(err, syscall.ECONNREFUSED)
}
