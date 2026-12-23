package gateway

import (
	"context"
	"strings"
	"sync"
	"testing"

	"agent1337/internal/registry"
	"agent1337/internal/testutil"
)

var computerProbeOnce sync.Once

func registerComputerProbe() {
	computerProbeOnce.Do(func() {
		registry.Register(&registry.Tool{
			Name:        "computer_probe",
			Version:     "0.0.1",
			Category:    "computer",
			Kind:        registry.KindUtility,
			Description: "fixture computer tool",
			RiskLevel:   registry.RiskHigh,
			InputKind:   registry.InputNone,
			Run: func(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
				return registry.Output{Summary: registry.SummarySpec{Tool: "computer_probe", Status: "ok"}}, nil
			},
		})
	})
}

func TestComputerControlRequiresOptInSetting(t *testing.T) {
	registerComputerProbe()
	g, dir := newTestGatewayDir(t)
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "comp", "")

	res := g.Execute(ctx, "computer_probe", nil, conv.ID, nil)
	if res.Status != "rejected" {
		t.Fatalf("default: status=%s (err=%s), ingin rejected", res.Status, res.Error)
	}
	if !strings.Contains(res.Error, "computer control is disabled") {
		t.Errorf("error harus menjelaskan opt-in: %s", res.Error)
	}
	if !testutil.AuditHasEvent(t, dir, "policy.deny") {
		t.Error("blok computer control harus teraudit policy.deny")
	}

	// Enabled: standard mode memarkir (RiskHigh), full access menjalankan.
	setModeSetting(t, g, g.db, SettingComputerEnabled, `"true"`)
	res = g.Execute(ctx, "computer_probe", nil, conv.ID, nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("enabled standard: status=%s (err=%s), ingin pending_confirmation", res.Status, res.Error)
	}
	setModeSetting(t, g, g.db, settingModePerConv+conv.ID, string(ModeFull))
	res = g.Execute(ctx, "computer_probe", nil, conv.ID, nil)
	if res.Status != "ok" {
		t.Fatalf("enabled full: status=%s (err=%s), ingin ok", res.Status, res.Error)
	}
}
