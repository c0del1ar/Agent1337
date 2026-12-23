//go:build linux

package proctree

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLandlockFSAccessRespectsABI(t *testing.T) {
	if got := landlockFSAccess(1); got != llFSv1 {
		t.Fatalf("ABI v1 access = %#x, want %#x", got, llFSv1)
	}
	if got := landlockFSAccess(2); got != llFSv2 {
		t.Fatalf("ABI v2 access = %#x, want %#x", got, llFSv2)
	}
	if got := landlockFSAccess(4); got != llFSv3 {
		t.Fatalf("ABI v4 access = %#x, want %#x (IOCTL_DEV must be excluded)", got, llFSv3)
	}
	if got := landlockFSAccess(5); got != llFSv5 {
		t.Fatalf("ABI v5 access = %#x, want %#x", got, llFSv5)
	}
	if got := landlockFSAccess(0); got != 0 {
		t.Fatalf("ABI v0 access = %#x, want 0", got)
	}
}

func TestSandboxWrapperDeniesFilePath(t *testing.T) {
	if landlockABI() < 1 {
		t.Skip("Landlock tidak tersedia di kernel ini")
	}
	dir := t.TempDir()
	secret := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(secret, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	policy := Policy{
		ReadOnlyPaths:  DefaultReadOnlyPaths(),
		ReadWritePaths: []string{work}, // sengaja TANPA /tmp: secret ada di /tmp
	}
	cmd := exec.Command("/bin/sh", "-c", "cat "+secret)
	cmd.Dir = work
	notes, applied := ApplySandbox(cmd, policy)
	t.Logf("notes=%v applied=%v", notes, applied)
	if !applied {
		t.Fatal("expected applied")
	}
	out, err := cmd.CombinedOutput()
	t.Logf("out=%q err=%v", out, err)
	if err == nil {
		t.Fatalf("expected read of secret outside allowlist to fail, got output %q", out)
	}
}

func TestSandboxWrapperAllowsWorkdirAndReadsSystem(t *testing.T) {
	work := t.TempDir()
	policy := Policy{
		ReadOnlyPaths:  DefaultReadOnlyPaths(),
		ReadWritePaths: DefaultReadWritePaths(work),
	}
	cmd := exec.Command("/bin/sh", "-c", "echo hi > out.txt; cat /etc/hostname >/dev/null && echo OK")
	cmd.Dir = work
	_, applied := ApplySandbox(cmd, policy)
	if !applied {
		t.Fatal("expected applied")
	}
	out, err := cmd.CombinedOutput()
	t.Logf("out=%q err=%v", out, err)
	if err != nil {
		t.Fatalf("command in workdir failed: %v: %s", err, out)
	}
	b, err := os.ReadFile(filepath.Join(work, "out.txt"))
	if err != nil || strings.TrimSpace(string(b)) != "hi" {
		t.Fatalf("write in workdir not persisted: %v %q", err, b)
	}
}

func TestSandboxWrapperDeniesEgress(t *testing.T) {
	work := t.TempDir()
	policy := Policy{
		ReadOnlyPaths:  DefaultReadOnlyPaths(),
		ReadWritePaths: DefaultReadWritePaths(work),
		EgressHosts:    []string{"192.0.2.1"},
	}
	// Use a small helper: go test binary? Use /bin/sh with timeout not available.
	// Instead use python3 or nc if present.
	prog := ""
	if _, err := exec.LookPath("python3"); err == nil {
		prog = "python3 -c \"import socket,sys\ns=socket.socket()\ns.settimeout(2)\ntry:\n s.connect(('1.1.1.1',443))\n print('CONNECTED')\nexcept Exception as e:\n print('DENIED:'+type(e).__name__+':'+str(e))\""
	}
	if prog == "" {
		t.Skip("python3 not available")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", prog)
	cmd.Dir = work
	if _, applied := ApplySandbox(cmd, policy); !applied {
		t.Fatal("expected applied")
	}
	out, err := cmd.CombinedOutput()
	t.Logf("out=%q err=%v", out, err)
	if strings.Contains(string(out), "CONNECTED") {
		t.Fatalf("egress to 1.1.1.1 allowed: %s", out)
	}
	if !strings.Contains(string(out), "DENIED") {
		t.Fatalf("expected denial, got %q err=%v", out, err)
	}
}
