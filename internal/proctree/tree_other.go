//go:build !linux && !windows

package proctree

import (
	"os/exec"
	"syscall"
)

func newTree(cmd *exec.Cmd) (*Tree, error) { return &Tree{cmd: cmd}, nil }

func killTree(t *Tree) error {
	if t == nil || t.cmd == nil || t.cmd.Process == nil {
		return nil
	}
	pid := t.cmd.Process.Pid
	if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil {
		if err2 := t.cmd.Process.Kill(); err2 != nil {
			return err
		}
	}
	return nil
}
