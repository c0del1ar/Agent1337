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

// isConnReset melaporkan apakah err adalah connection reset. Untuk
// connected UDP socket di Unix, ICMP port-unreachable dari host tujuan
// dipetakan ke ECONNREFUSED; ECONNRESET tetap diterima sebagai sinyal
// liveness yang sama (varian BSD/macOS).
func isConnReset(err error) bool {
	return errors.Is(err, syscall.ECONNRESET)
}
