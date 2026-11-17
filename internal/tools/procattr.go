package tools

// procattr.go — delegasi ke internal/proctree: satu implementasi
// pengelolaan process group/job untuk semua subprocess milik app
// (shell_run, MCP stdio, launcher browser). Isi lama (unix/windows)
// dipindah utuh ke paket proctree; nama package-private di sini tinggal
// alias supaya shell_run tidak berubah.

import (
	"os/exec"

	"agent1337/internal/proctree"
)

// setProcessGroup pasang group isolation SEBELUM cmd.Start().
func setProcessGroup(cmd *exec.Cmd) { proctree.SetProcessGroup(cmd) }

// processTree alias Tree — method kill/release ikut terbawa.
type processTree = proctree.Tree

// newProcessTree wajib SESUDAH cmd.Start() berhasil.
func newProcessTree(cmd *exec.Cmd) (*processTree, error) { return proctree.New(cmd) }
