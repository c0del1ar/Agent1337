package gateway

import (
	"context"
	"path/filepath"
	"testing"

	"agent1337/internal/perf"
	"agent1337/internal/registry"
	"agent1337/internal/store"
)

func newClampTestDB(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// concurrencyTool adalah tool minimal ber-param "concurrency" untuk
// menguji clamp di gateway tanpa menyentuh tool produksi.
func concurrencyTool() *registry.Tool {
	return &registry.Tool{
		Name: "clamp_probe", Version: "0.1.0", Kind: registry.KindUtility,
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist},
			{Name: "concurrency", Type: registry.ParamInt,
				Default: int64(20), Min: i64p(1), Max: i64p(50)},
		},
		Run: func(context.Context, registry.Input, registry.Emitter) (registry.Output, error) {
			return registry.Output{}, nil
		},
	}
}

func TestClampConcurrencyCapsWhenSmartAgentOn(t *testing.T) {
	db := newClampTestDB(t)
	ctx := context.Background()
	if err := db.SetSetting(ctx, perf.SettingSmartAgent, `"true"`); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}

	tool := concurrencyTool()
	clean, err := ValidateParams(tool, map[string]any{
		"targets": "10.0.0.1", "concurrency": int64(50),
	})
	if err != nil {
		t.Fatalf("ValidateParams: %v", err)
	}
	clampConcurrency(tool, clean)
	if got := clean["concurrency"]; got != int64(perf.ToolConcurrency) {
		t.Errorf("concurrency = %v, want %d", got, perf.ToolConcurrency)
	}
}

func TestClampConcurrencyHonoursSmallerRequest(t *testing.T) {
	tool := concurrencyTool()
	clean, err := ValidateParams(tool, map[string]any{
		"targets": "10.0.0.1", "concurrency": int64(1),
	})
	if err != nil {
		t.Fatalf("ValidateParams: %v", err)
	}
	clampConcurrency(tool, clean)
	if got := clean["concurrency"]; got != int64(1) {
		t.Errorf("concurrency = %v, want 1 — model minta lebih sedikit, jangan dinaikkan", got)
	}
}

// Default manifest (tidak diisi model) juga ikut di-clamp: kalau tidak,
// model cukup menghilangkan param untuk melewati batas.
func TestClampConcurrencyCapsDefault(t *testing.T) {
	tool := concurrencyTool()
	clean, err := ValidateParams(tool, map[string]any{"targets": "10.0.0.1"})
	if err != nil {
		t.Fatalf("ValidateParams: %v", err)
	}
	if got := clean["concurrency"]; got != int64(20) {
		t.Fatalf("default sebelum clamp = %v, want 20", got)
	}
	clampConcurrency(tool, clean)
	if got := clean["concurrency"]; got != int64(perf.ToolConcurrency) {
		t.Errorf("concurrency = %v, want %d", got, perf.ToolConcurrency)
	}
}

// Tool tanpa param concurrency tidak boleh mendapat field baru: manifest
// tetap satu-satunya sumber kebenaran parameter.
func TestClampConcurrencyLeavesOtherToolsAlone(t *testing.T) {
	tool := &registry.Tool{
		Name: "no_concurrency", Version: "0.1.0", Kind: registry.KindUtility,
		Params: []registry.Param{{Name: "target", Type: registry.ParamString}},
	}
	clean := map[string]any{"target": "10.0.0.1"}
	clampConcurrency(tool, clean)
	if len(clean) != 1 {
		t.Errorf("clean = %v, want hanya target", clean)
	}
}
