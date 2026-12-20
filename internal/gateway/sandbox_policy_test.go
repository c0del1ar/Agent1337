package gateway

// Test wiring kontainmen proctree (P2 core-gaps): policy sandbox
// dirakit dari scope program proyek dan ikut ke Extra tool; guard mati
// tidak menghasilkan policy.

import (
	"context"
	"strings"
	"testing"

	"agent1337/internal/proctree"
	"agent1337/internal/programs"
)

func TestSandboxPolicyFromScopeGuard(t *testing.T) {
	g := newTestGateway(t)
	ctx := context.Background()
	conv, err := g.db.CreateConversation(ctx, "test", "ws_sandbox")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	cfg := programs.ScopeConfig{
		Guard: true,
		Entries: []programs.ScopeEntry{
			{Kind: programs.KindCIDR, Value: "10.0.0.0/8"},
			{Kind: programs.KindWildcardDomain, Value: "*.target.test"},
			{Kind: programs.KindDomain, Value: "excluded.test", Excluded: true},
			{Kind: programs.KindOther, Value: "notes"},
		},
	}
	if err := programs.Save(ctx, g.db, "ws_sandbox", cfg); err != nil {
		t.Fatalf("programs.Save: %v", err)
	}

	extras := g.projectExtrasFor(ctx, conv.ID)
	raw, ok := extras["sandbox_policy"]
	if !ok {
		t.Fatal("guard aktif harus memberi Extra sandbox_policy")
	}
	p, ok := raw.(proctree.Policy)
	if !ok {
		t.Fatalf("sandbox_policy bertipe %T, ingin proctree.Policy", raw)
	}
	if !p.ScopeGuard {
		t.Error("ScopeGuard harus true")
	}
	joined := strings.Join(p.EgressHosts, ",")
	for _, want := range []string{"10.0.0.0/8", "target.test"} {
		if !strings.Contains(joined, want) {
			t.Errorf("EgressHosts %q tidak memuat %q", joined, want)
		}
	}
	if strings.Contains(joined, "excluded.test") {
		t.Errorf("entri excluded tidak boleh masuk EgressHosts: %q", joined)
	}
}

func TestSandboxPolicyAbsentWhenGuardOff(t *testing.T) {
	g := newTestGateway(t)
	ctx := context.Background()
	conv, err := g.db.CreateConversation(ctx, "test", "ws_sandbox_off")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	saveGuardScope(t, g.db, "ws_sandbox_off", false)
	extras := g.projectExtrasFor(ctx, conv.ID)
	if _, ok := extras["sandbox_policy"]; ok {
		t.Fatal("guard mati tidak boleh memberi sandbox_policy")
	}
}

func TestSandboxPolicyAbsentWithoutWorkspace(t *testing.T) {
	g := newTestGateway(t)
	ctx := context.Background()
	conv, err := g.db.CreateConversation(ctx, "test", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	if extras := g.projectExtrasFor(ctx, conv.ID); extras != nil {
		t.Fatalf("percakapan tanpa proyek harus nil extras, dapat %v", extras)
	}
}
