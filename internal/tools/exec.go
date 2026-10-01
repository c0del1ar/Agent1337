package tools

import "os/exec"

// defaultLookPath memakai exec.LookPath (dipisah agar bisa ditukar test).
func defaultLookPath(name string) (string, error) {
	return exec.LookPath(name)
}
