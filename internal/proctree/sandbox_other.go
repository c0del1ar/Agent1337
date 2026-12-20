//go:build !linux && !windows

package proctree

import "os/exec"

// applySandboxPlatform: platform tanpa kontainmen kernel yang didukung —
// degradasi anggun, task tetap berjalan dan catatan dikembalikan.
func applySandboxPlatform(cmd *exec.Cmd, policy Policy) ([]string, bool) {
	return []string{"sandbox: kontainmen tidak didukung di platform ini; berjalan tanpa pembatasan"}, false
}

func runWrapper(spec SandboxSpec) error {
	return nil
}
