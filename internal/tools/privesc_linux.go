//go:build linux

package tools

// Implementasi Linux untuk privesc_linux: sudo runner nyata + pembacaan
// xattr capabilities. (Konstruktor, Run, dan helper murni hidup di
// privesc_linux_shared.go — tag-free; stub non-Linux di _other.go.)

import "context"

// realSudoRunner jalankan `sudo -n -l` non-interaktif — baca saja.
// Terikat ctx run (timeout manifest membekukan sudo hang juga).
func realSudoRunner(ctx context.Context, args ...string) (string, error) {
	runCtx, cancel := context.WithTimeout(ctx, privescSudoTimeout)
	defer cancel()
	return runCommandOutput(runCtx, "sudo", args...)
}
