//go:build !linux

package tools

// Stub non-Linux untuk privesc_linux: tool tetap compile di build
// Windows (pola hardening_windows), live checks menghasilkan skip-state
// di run time — file uid selalu "bukan root", xattr selalu tidak ada.

import "context"

func fileUID(path string) uint32 { return 0xffffffff }

func fileGID(path string) uint32 { return 0xffffffff }

func userInGroup(gid uint32) bool { return false }

func hasCapabilityXattr(path string) bool { return false }

func runCommandOutput(ctx context.Context, name string, args ...string) (string, error) {
	return "", context.Canceled
}

// realSudoRunner stub non-Linux: sudo -n tidak dieksekusi di sini
// (tool tetap compile; live check sudo menghasilkan discovered saja).
func realSudoRunner(ctx context.Context, args ...string) (string, error) {
	return "", context.Canceled
}
