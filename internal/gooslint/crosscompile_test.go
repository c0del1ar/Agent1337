package gooslint

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestCrossCompileGateCatchesOSOnlySymbol proves the CI cross-compile gate
// catches a tagged-free file that references a symbol defined only in an
// OS-specific implementation file. The Windows build must fail while the
// Linux build succeeds.
func TestCrossCompileGateCatchesOSOnlySymbol(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	write("go.mod", "module fixture\n\ngo 1.21\n")
	write("impl_linux.go", "package fixture\n\nfunc platformOnly() string { return \"linux\" }\n")
	write("use.go", "package fixture\n\nfunc Use() string { return platformOnly() }\n")

	run := func(goos string) (string, error) {
		t.Helper()
		cmd := exec.Command("go", "build", "./...")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GOOS="+goos,
			"GOARCH=amd64",
			"CGO_ENABLED=0",
			"GO111MODULE=on",
			"GOWORK=off",
		)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	if out, err := run("windows"); err == nil {
		t.Fatalf("GOOS=windows build unexpectedly succeeded with linux-only symbol (output: %s)", out)
	} else if !strings.Contains(out, "platformOnly") {
		t.Fatalf("GOOS=windows build failed for wrong reason: %v\n%s", err, out)
	}
	if out, err := run("linux"); err != nil {
		t.Fatalf("GOOS=linux control build failed: %v\n%s", err, out)
	}
}
