//go:build !windows

package proctree

import (
	"os/exec"
	"syscall"
)

// SetProcessGroup menempatkan proses anak di process group-nya sendiri
// (setpgid). Tanpa ini, kill hanya mengenai proses langsung dan
// anak-anaknya (mis. `sh -c "sleep 999 & ..."`) tetap hidup setelah
// cancel. Harus dipanggil SEBELUM cmd.Start().
func SetProcessGroup(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

// Tree merujuk proses melalui process group-nya.
type Tree struct {
	cmd *exec.Cmd
}

// New WAJIB dipanggil SESUDAH cmd.Start() berhasil.
func New(cmd *exec.Cmd) (*Tree, error) { return newTree(cmd) }

// Kill membunuh SELURUH process group dengan SIGKILL. PID negatif berarti
// "group dengan pid itu" — inilah yang membuat anak-anak proses ikut
// mati, sesuatu yang tidak bisa dilakukan dengan cmd.Process.Kill() saja.
func (t *Tree) Kill() error { return killTree(t) }

// Release tidak melakukan apa-apa di Unix: tidak ada handle job yang perlu
// ditutup, dan group sudah mati bersama prosesnya.
func (t *Tree) Release() {}
