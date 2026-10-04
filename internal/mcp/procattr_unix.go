//go:build !windows

package mcp

import (
	"os/exec"
	"syscall"
)

// setProcessGroup menempatkan subprocess server MCP di process group-nya
// sendiri (setpgid). Tanpa ini, kill hanya mengenai proses langsung dan
// anak-anaknya — `npx`  yang melalui node, atau server yang menjalankan
// tool shell — tetap hidup setelah app ditutup. Harus dipanggil SEBELUM
// cmd.Start().
func setProcessGroup(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

// processTree merujuk proses lewat process group-nya.
type processTree struct {
	cmd *exec.Cmd
}

// newProcessTree tidak melakukan apa-apa di Unix: setpgid sudah dipasang
// sebelum Start, jadi group siap begitu proses hidup. WAJIB dipanggil
// SESUDAH cmd.Start() berhasil.
func newProcessTree(cmd *exec.Cmd) (*processTree, error) {
	return &processTree{cmd: cmd}, nil
}

// kill membunuh SELURUH process group dengan SIGKILL. PID negatif berarti
// "group dengan pid itu" — itulah yang membuat anak-anak proses ikut mati,
// sesuatu yang tidak bisa dilakukan dengan cmd.Process.Kill() saja.
func (pt *processTree) kill() error {
	if pt == nil || pt.cmd == nil || pt.cmd.Process == nil {
		return nil
	}
	pid := pt.cmd.Process.Pid
	if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil {
		// Group mungkin sudah tidak ada (proses selesai normal); coba
		// proses langsung sebagai jaring pengaman.
		if err2 := pt.cmd.Process.Kill(); err2 != nil {
			return err
		}
	}
	return nil
}

// release tidak melakukan apa-apa di Unix: group sudah mati bersama
// prosesnya, dan tidak ada handle yang perlu ditutup.
func (pt *processTree) release() {}
