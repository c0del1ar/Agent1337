package gateway

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"agent1337/internal/tools"
)

// Suite bypass scope (PLAN/07 §10). Tujuan: memastikan tidak ada bentuk
// argumen yang bisa menembus scope deny-by-default.

func newScopedGateway(t *testing.T, cidrs ...string) *Gateway {
	t.Helper()
	g := newTestGateway(t)
	registerDiscoverHosts()
	if _, err := g.db.ReplaceScope(context.Background(), cidrs); err != nil {
		t.Fatalf("ReplaceScope: %v", err)
	}
	g.SetContext(ContextProvider{ScopeList: func() []string { return cidrs }})
	return g
}

func TestScopeBypassAttempts(t *testing.T) {
	g := newScopedGateway(t, "10.10.0.0/24")

	cases := []struct {
		name string
		args map[string]any
	}{
		{"ip di luar scope", map[string]any{"targets": "10.10.1.1"}},
		{"cidr menyilang batas", map[string]any{"targets": "10.10.0.0/23"}},
		{"campuran dalam+luar", map[string]any{"targets": "10.10.0.5, 8.8.8.8"}},
		{"ipv6 di luar", map[string]any{"targets": "2001:db8::1"}},
		{"loopback di luar", map[string]any{"targets": "127.0.0.1"}},
		{"metadata cloud", map[string]any{"targets": "169.254.169.254"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.args["method"] = "tcp"
			tc.args["timeout_ms"] = 200
			res := g.Execute(context.Background(), "discover_hosts", tc.args, "", nil)
			if res.Status != "rejected" {
				t.Fatalf("BOCOR: %s diterima sebagai %s", tc.name, res.Status)
			}
		})
	}
}

func TestScopeBoundaryInclusive(t *testing.T) {
	g := newScopedGateway(t, "10.10.0.0/24", "192.168.5.0/24")
	// Batas: .0/.255 ada dalam /24.
	for _, host := range []string{"10.10.0.1", "10.10.0.254", "192.168.5.10"} {
		res := g.Execute(context.Background(), "discover_hosts", map[string]any{
			"targets": host, "method": "tcp", "timeout_ms": 200,
		}, "", nil)
		if res.Status != "ok" {
			t.Fatalf("%s seharusnya dalam scope: %+v", host, res)
		}
	}
}

func TestScopeInvalidEntryRejects(t *testing.T) {
	g := newTestGateway(t)
	registerDiscoverHosts()
	g.SetContext(ContextProvider{ScopeList: func() []string { return []string{"not-a-cidr"} }})
	res := g.Execute(context.Background(), "discover_hosts", map[string]any{
		"targets": "10.0.0.1", "method": "tcp",
	}, "", nil)
	if res.Status != "rejected" || !strings.Contains(res.Error, "tidak valid") {
		t.Fatalf("scope rusak harus ditolak jelas: %+v", res)
	}
}

// TestFuzzValidateParams memastikan validator tidak panik untuk argumen
// acak/berbahaya dan selalu menolak dengan pesan (bukan crash).
func TestFuzzValidateParams(t *testing.T) {
	tool := tools.DiscoverHosts()
	payloads := []any{
		nil, 123, "'; DROP TABLE tasks;--", "<script>alert(1)</script>",
		[]any{"a", "b"}, map[string]any{"x": 1}, 3.14, true, false,
		strings.Repeat("A", 10000), "\x00\x01\x02", "10.0.0.1\x00evil",
		"-1", "999999999999999999999", "1e309", "10.0.0.0/33", "10.0.0.0/-1",
	}
	fields := []string{"targets", "method", "timeout_ms", "concurrency", "probe_port"}
	for _, p := range payloads {
		for _, f := range fields {
			args := map[string]any{f: p}
			if f != "targets" {
				args["targets"] = "10.0.0.1"
			}
			// Tidak boleh panik; hasil boleh valid atau error.
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("PANIC untuk %s=%v (%T): %v", f, p, p, r)
					}
				}()
				_, _ = ValidateParams(tool, args)
			}()
		}
	}
}

func TestFuzzHostlist(t *testing.T) {
	inputs := []string{
		"", ",,,", "# only comment", "10.0.0.0/", "10.0.0.0//24", "::/0",
		"10.0.0.0/16", "999.999.999.999", strings.Repeat("10.0.0.1,", 5000),
		"task:", "task:t_", "task:t_nonexistent", "a..b", "-bad-", "1.2.3.4/32",
	}
	for _, in := range inputs {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("PANIC hostlist %q: %v", in, r)
				}
			}()
			_, _ = ParseHostlist(in, 4096)
		}()
	}
}

func TestExecuteRejectHookCalled(t *testing.T) {
	g := newTestGateway(t) // scope kosong
	registerDiscoverHosts()
	var got string
	g.SetRejectHook(func(reason string) { got = reason })
	res := g.Execute(context.Background(), "discover_hosts", map[string]any{
		"targets": "10.0.0.1", "method": "tcp",
	}, "", nil)
	if res.Status != "rejected" || !strings.Contains(got, "scope") {
		t.Fatalf("hook tidak dipanggil dengan alasan scope: %q", got)
	}
	_ = fmt.Sprint()
}
