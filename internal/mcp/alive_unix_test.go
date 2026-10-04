//go:build !windows

package mcp

import (
	"syscall"
)

// processAlive melapor apakah proses dengan pid masih hidup. Dipakai uji
// timeout: subprocess harus benar-benar hilang, tidak cukup kita menandai
// mati di bookkeeping sendiri.
func processAlive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}
