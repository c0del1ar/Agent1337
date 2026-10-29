package gateway

// Paritas binary wrapper (ticket #64): wrapper adalah tool registry
// biasa — melewati jalur yang sama dengan tool native: redirect
// native-first, scope guard proyek, audit invoke, dan pesan
// missing-binary yang jelas. Tidak ada jalur samping.

import (
	"context"
	"strings"
	"sync"
	"testing"

	"agent1337/internal/registry"
	"agent1337/internal/tools"
)

var wrapperOnce sync.Once

// registerWrapperFixtures memasang dua fixture wrapper: satu dengan
// saudara native (untuk steering) dan satu polos (untuk audit/scope).
// Tidak mendaftarkan binary sungguhan — Run memang RequireBinaries dan
// gagal dengan pesan missing-binary; di seam ini yang dibuktikan adalah
// jalur gateway-nya, bukan binary-nya.
func registerWrapperFixtures() {
	wrapperOnce.Do(func() {
		registry.Register(&registry.Tool{
			Name:        "wrapper_probe",
			Version:     "0.0.1",
			Category:    "utility",
			Kind:        registry.KindUtility,
			Description: "fixture wrapper dengan saudara native",
			Params: []registry.Param{
				{Name: "targets", Type: registry.ParamHostlist, Description: "target"},
			},
			RiskLevel:   registry.RiskLow,
			Binaries:    []string{"wrapper_probe_bin"},
			NativeFirst: tools.SiblingNativeFirst("port_scan"),
			Run: func(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
				if err := tools.RequireBinaries("wrapper_probe", "wrapper_probe_bin"); err != nil {
					return registry.Output{}, err
				}
				_, err := tools.RunWrapped(ctx, ev, "wrapper_probe_bin", nil,
					func(string) (registry.Row, bool) { return registry.Row{}, false })
				return registry.Output{Summary: registry.SummarySpec{Tool: "wrapper_probe", Status: "ok"}}, err
			},
		})
		registry.Register(&registry.Tool{
			Name:        "wrapper_raw_probe",
			Version:     "0.0.1",
			Category:    "utility",
			Kind:        registry.KindUtility,
			Description: "fixture wrapper polos tanpa saudara native",
			Params: []registry.Param{
				{Name: "targets", Type: registry.ParamHostlist, Description: "target"},
			},
			RiskLevel: registry.RiskLow,
			Binaries:  []string{"wrapper_raw_probe_bin"},
			Run: func(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
				if err := tools.RequireBinaries("wrapper_raw_probe", "wrapper_raw_probe_bin"); err != nil {
					return registry.Output{}, err
				}
				_, err := tools.RunWrapped(ctx, ev, "wrapper_raw_probe_bin", nil,
					func(string) (registry.Row, bool) { return registry.Row{}, false })
				return registry.Output{Summary: registry.SummarySpec{Tool: "wrapper_raw_probe", Status: "ok"}}, err
			},
		})
	})
}

func TestWrapperSteeredToNativeSibling(t *testing.T) {
	registerWrapperFixtures()
	registerPortScan()
	g, _ := newTestGatewayDir(t)
	ctx := context.Background()
	conv, err := g.db.CreateConversation(ctx, "wrapper-sibling", "ws_guard")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	saveGuardScope(t, g.db, "ws_guard", true)

	res := g.Execute(ctx, "wrapper_probe", map[string]any{"targets": "example.com"}, conv.ID, nil)
	if res.Status != "rejected" {
		t.Fatalf("status = %s, ingin rejected (diarahkan ke saudara native)", res.Status)
	}
	if !strings.Contains(res.Error, "port_scan") {
		t.Errorf("redirect harus menyebut saudara native: %s", res.Error)
	}
}

func TestWrapperScopeGuardApplies(t *testing.T) {
	registerWrapperFixtures()
	g, _ := newTestGatewayDir(t)
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "wrapper-scope", "ws_guard")
	saveGuardScope(t, g.db, "ws_guard", true)

	res := g.Execute(ctx, "wrapper_raw_probe", map[string]any{"targets": "scanme.nmap.org"}, conv.ID, nil)
	if res.Status != "rejected" || !strings.Contains(res.Error, "scope") {
		t.Fatalf("scope guard harus menjangkau wrapper: %+v", res)
	}
}

func TestWrapperAuditedAndMissingBinaryNamed(t *testing.T) {
	registerWrapperFixtures()
	g, dir := newTestGatewayDir(t)
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "wrapper-audit", "")

	res := g.Execute(ctx, "wrapper_raw_probe", map[string]any{"targets": "127.0.0.1"}, conv.ID, nil)
	if res.Status != "error" {
		t.Fatalf("status = %s, ingin error (binary tidak terpasang)", res.Status)
	}
	if !strings.Contains(res.Error, "wrapper_raw_probe_bin") {
		t.Errorf("error harus menyebut binary yang kurang: %s", res.Error)
	}
	if !auditHasEvent(t, dir, "tool.invoke") {
		t.Error("invoke wrapper harus teraudit seperti tool native")
	}
}
