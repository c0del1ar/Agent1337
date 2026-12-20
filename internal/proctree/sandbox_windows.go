//go:build windows

package proctree

import (
	"os/exec"
	"sync"
)

// cmdPolicies menyimpan policy per *exec.Cmd sampai proctree.New.
var cmdPolicies sync.Map

func setCmdPolicy(cmd *exec.Cmd, p Policy) { cmdPolicies.Store(cmd, p) }

func takeCmdPolicy(cmd *exec.Cmd) (Policy, bool) {
	v, ok := cmdPolicies.LoadAndDelete(cmd)
	if !ok {
		return Policy{}, false
	}
	return v.(Policy), true
}

// applySandboxPlatform menyimpan policy per *exec.Cmd; limit Job Object
// dipasang di New (proctree.New) setelah proses hidup.
func applySandboxPlatform(cmd *exec.Cmd, policy Policy) ([]string, bool) {
	setCmdPolicy(cmd, policy)
	return nil, true
}

// runWrapper tidak dipakai di Windows (sandbox lewat Job Object).
func runWrapper(spec SandboxSpec) error { return nil }
