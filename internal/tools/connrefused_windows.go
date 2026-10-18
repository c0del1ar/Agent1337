//go:build windows

package tools

// Deteksi ECONNREFUSED di Windows. syscall.ECONNREFUSED di Windows adalah
// pseudo-errno (APPLICATION_ERROR + n) yang TIDAK PERNAH sama dengan nilai
// wire: RST dari target dipetakan net ke WSAECONNREFUSED = 10061.
// errors.Is(err, syscall.ECONNREFUSED) karena itu selalu false di Windows —
// sudah diverifikasi di wine (errno 10061, Is() false). Cek harus lewat
// errno asli yang dibawa rantai net.OpError → os.SyscallError.

import (
	"errors"
	"syscall"
)

// wsaECONNREFUSED = WSAECONNREFUSED (10061).
const wsaECONNREFUSED syscall.Errno = 10061

// wsaECONNRESET = WSAECONNRESET (10054) — Windows melaporkan ICMP
// port-unreachable pada connected UDP socket sebagai connection reset.
const wsaECONNRESET syscall.Errno = 10054

// isConnRefused melaporkan apakah err adalah connection refused (RST).
func isConnRefused(err error) bool {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return errno == wsaECONNREFUSED
	}
	return false
}

// isConnReset melaporkan apakah err adalah connection reset.
func isConnReset(err error) bool {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return errno == wsaECONNRESET
	}
	return false
}
