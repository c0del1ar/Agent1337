package proctree

import (
	"os/exec"
	"strings"
	"testing"
)

func TestPolicyEnabled(t *testing.T) {
	if (Policy{}).Enabled() {
		t.Fatal("policy kosong tidak boleh Enabled")
	}
	for _, p := range []Policy{
		{ScopeGuard: true},
		{DenyEgress: true},
		{EgressHosts: []string{"127.0.0.1"}},
		{ReadOnlyPaths: []string{"/usr"}},
		{ReadWritePaths: []string{"/tmp"}},
		{MaxMemoryMB: 1},
		{MaxCPUPercent: 1},
		{MaxProcesses: 1},
		{MaxOpenFiles: 1},
	} {
		if !p.Enabled() {
			t.Errorf("policy %+v harus Enabled", p)
		}
	}
}

func TestScopePolicyGuardOffIsInert(t *testing.T) {
	p := ScopePolicy(false, []string{"example.com", "10.0.0.0/8"}, nil)
	if p.ScopeGuard || len(p.EgressHosts) != 0 {
		t.Fatalf("guard mati harus policy kosong, dapat %+v", p)
	}
}

func TestScopePolicyCollectsAndResolvesTargets(t *testing.T) {
	p := ScopePolicy(true, []string{
		"example.com",
		"*.example.com",
		"https://api.example.org:8443/path?x=1",
		"10.0.0.0/8",
		"example.com", // duplikat
		"  ",
		"not-a-cidr/zzz",
	}, func(host string) []string {
		switch host {
		case "example.com":
			return []string{"93.184.216.34"}
		case "api.example.org":
			return []string{"2001:db8::1"}
		}
		return nil
	})
	if !p.ScopeGuard {
		t.Fatal("ScopeGuard harus true")
	}
	joined := strings.Join(p.EgressHosts, ",")
	for _, token := range []string{
		"example.com", "93.184.216.34", "api.example.org",
		"2001:db8::1", "10.0.0.0/8", "127.0.0.1", "::1", "localhost",
	} {
		if !strings.Contains(joined, token) {
			t.Errorf("EgressHosts %q tidak memuat %q", joined, token)
		}
	}
	if strings.Contains(joined, "not-a-cidr") {
		t.Errorf("target tak valid tidak boleh masuk: %q", joined)
	}
	if n := strings.Count(joined, "example.com"); n != 1 {
		t.Errorf("example.com muncul %d kali di %v, ingin 1 (dedupe domain + wildcard)", n, p.EgressHosts)
	}
}

func TestApplySandboxDisabledIsNoop(t *testing.T) {
	cmd := exec.Command("/bin/true")
	notes, applied := ApplySandbox(cmd, Policy{})
	if applied || len(notes) != 0 {
		t.Fatalf("policy kosong harus no-op, dapat notes=%v applied=%v", notes, applied)
	}
	if cmd.Path != "/bin/true" {
		t.Errorf("cmd.Path berubah jadi %q", cmd.Path)
	}
}
