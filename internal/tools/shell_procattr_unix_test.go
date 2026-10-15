//go:build !windows

package tools

import "testing"

// Process group harus benar-benar dibuat; tanpa ini kill tree tidak
// akan pernah menjangkau anak di Unix. Test ini butuh syscall.SysProcAttr
// POSIX (Setpgid/Pgid tidak ada di windows), jadi ia hidup di file ber-tag
// build — bukan skip runtime — supaya `go vet` windows tetap bersih.
func TestSetProcessGroupIsolatesFromApp(t *testing.T) {
	cmd, err := newShellCommand("/bin/sh", "sh", "echo $$", t.TempDir(), buildShellEnvOK(t))
	if err != nil {
		t.Fatal(err)
	}
	setProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Wait() }()
	// Setpgid: pgid proses harus = pid-nya sendiri, bukan pgid aplikasi.
	// Kalau tidak, kill(-pgid) bisa mengenai proses kita sendiri.
	if cmd.SysProcAttr == nil {
		t.Fatal("setProcessGroup tidak memasang SysProcAttr")
	}
	// Setpgid=true + Pgid=0 → kernel memberi anak group dengan pid-nya
	// sendiri. Kalau Pgid diisi nilai statis, group bisa bentrok.
	if !cmd.SysProcAttr.Setpgid {
		t.Error("SysProcAttr.Setpgid = false; anak tidak di-isolate dan kill(-pgid) bisa mengenai aplikasi")
	}
	if cmd.SysProcAttr.Pgid != 0 {
		t.Errorf("SysProcAttr.Pgid = %d, ingin 0 (kernel memakai pid anak)", cmd.SysProcAttr.Pgid)
	}
}

func buildShellEnvOK(t *testing.T) []string {
	t.Helper()
	env, _, err := buildShellEnv("")
	if err != nil {
		t.Fatal(err)
	}
	return env
}
