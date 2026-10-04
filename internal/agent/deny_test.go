package agent

// Deny list sisi manifest (PLAN/13 §5 #6): tool yang dilarang kebijakan
// tools.deny tidak ditawarkan ke model. Penegakan kedua ada di gateway
// (internal/gateway/deny_test.go) — dua lapis yang independen.

import (
	"context"
	"sync"
	"testing"

	"agent1337/internal/registry"
)

var denyOnce sync.Once

// registerDenyTool mendaftarkan tool dummy sekali — Register panic untuk
// duplicate, dan registry bersifat global untuk seluruh package test.
func registerDenyTool() {
	denyOnce.Do(func() {
		registry.Register(&registry.Tool{
			Name:        "denytest_probe",
			Version:     "1.0.0",
			Category:    "test",
			Kind:        registry.KindUtility,
			Description: "tool dummy untuk test deny list",
			Run: func(_ context.Context, _ registry.Input, _ registry.Emitter) (registry.Output, error) {
				return registry.Output{}, nil
			},
		})
	})
}

func TestTurnToolsFilteredHidesDeniedTools(t *testing.T) {
	registerDenyTool()

	rt, db, _ := newTestRuntimeWithLLM(t, mockCapLLM(t, 0).URL)
	ctx := context.Background()

	full := rt.turnToolsFiltered(ctx)
	var hasDummy bool
	for _, tool := range full {
		if tool.Name == "denytest_probe" {
			hasDummy = true
		}
	}
	if !hasDummy {
		t.Fatal("denytest_probe harus ada di manifest tanpa deny list")
	}

	if err := db.SetSetting(ctx, "tools.deny", `"denytest_.*\nmcp_forbidden__.*"`); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	filtered := rt.turnToolsFiltered(ctx)
	for _, tool := range filtered {
		if tool.Name == "denytest_probe" {
			t.Error("denytest_probe masih ditawarkan padahal dilarang")
		}
	}
	if len(filtered) != len(full)-1 {
		t.Errorf("manifest terfilter = %d tool, ingin %d", len(filtered), len(full)-1)
	}

	// Daftar kosong: kembali penuh.
	if err := db.SetSetting(ctx, "tools.deny", `""`); err != nil {
		t.Fatalf("SetSetting kosong: %v", err)
	}
	if again := rt.turnToolsFiltered(ctx); len(again) != len(full) {
		t.Errorf("tanpa deny list = %d tool, ingin %d", len(again), len(full))
	}
}
