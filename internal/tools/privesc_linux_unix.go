//go:build linux

package tools

// Implementasi Linux untuk privesc_linux: uid pemilik file dan pembacaan
// xattr security.capability (syscall stdlib — tanpa dependensi baru).

import (
	"context"
	"os"
	"os/exec"
	"syscall"
)

// userInGroup apakah gid ada di daftar grup user saat ini.
func userInGroup(gid uint32) bool {
	groups, err := syscall.Getgroups()
	if err != nil {
		return false
	}
	for _, g := range groups {
		if uint32(g) == gid {
			return true
		}
	}
	return false
}

// fileGID gid pemilik file. Error → sentinel.
func fileGID(path string) uint32 {
	st, err := os.Stat(path)
	if err != nil {
		return 0xffffffff
	}
	if st, ok := st.Sys().(*syscall.Stat_t); ok {
		return st.Gid
	}
	return 0xffffffff
}

// fileUID uid pemilik file (0 = root). Error → -1 (bukan root).
func fileUID(path string) uint32 {
	st, err := os.Stat(path)
	if err != nil {
		return 0xffffffff
	}
	if st, ok := st.Sys().(*syscall.Stat_t); ok {
		return st.Uid
	}
	return 0xffffffff
}

// hasCapabilityXattr melapor apakah file memuat xattr
// security.capability (file capabilities Linux).
func hasCapabilityXattr(path string) bool {
	// Size probe dulu: Getxattr dengan buffer nil mengembalikan ukuran.
	size, err := syscall.Getxattr(path, "security.capability", nil)
	if err != nil || size <= 0 {
		return false
	}
	buf := make([]byte, size)
	_, err = syscall.Getxattr(path, "security.capability", buf)
	return err == nil
}

// runCommandOutput jalankan command dengan env bersih (§5) dan kembalikan
// stdout gabungan stderr? TIDAK — stdout saja; stderr masuk error bila
// exit non-zero. Dipakai sudo -n -l (baca daftar privilege).
func runCommandOutput(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	// Env bersih ala §5: PATH + HOME saja — sudo tidak butuh lebih.
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME")}
	out, err := cmd.Output()
	return string(out), err
}
