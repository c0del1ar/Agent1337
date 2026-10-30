package gateway

// Kelas offensive di produksi (ticket #65): payload_craft adalah tool
// pertama yang menyatakan Offensive di luar fixture — mesin yang sama
// (class.block tanpa scope, parkir dengan scope) kini terbukti pada
// tool nyata. encode_chain (benign, RiskInfo) sebagai pembanding:
// jalan di mana saja tanpa scope.

import (
	"context"
	"sync"
	"testing"

	"agent1337/internal/registry"
	"agent1337/internal/tools"
)

var productionClassOnce sync.Once

func registerProductionClassTools() {
	productionClassOnce.Do(func() {
		registry.Register(tools.PayloadCraft())
		registry.Register(tools.EncodeChain())
	})
}

func TestPayloadCraftBlockedWithoutScopeAtGateway(t *testing.T) {
	registerProductionClassTools()
	g, dir := newTestGatewayDir(t)
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "pc-umum", "")

	res := g.Execute(ctx, "payload_craft", map[string]any{"kind": "sqli"}, conv.ID, nil)
	if res.Status != "rejected" {
		t.Fatalf("status = %s, ingin rejected (kelas offensive tanpa scope)", res.Status)
	}
	if !auditHasEvent(t, dir, "class.block") {
		t.Error("blok kelas harus teraudit (class.block)")
	}
}

func TestPayloadCraftParksWithScopeLoaded(t *testing.T) {
	registerProductionClassTools()
	g, _ := newTestGatewayDir(t)
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "pc-scope", "ws_guard")
	saveGuardScope(t, g.db, "ws_guard", true)

	res := g.Execute(ctx, "payload_craft", map[string]any{"kind": "sqli"}, conv.ID, nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %s, ingin pending_confirmation (kelas selalu ber-gate)", res.Status)
	}
	if err := g.tasks.Approve(res.TaskID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	// Utility ber-gate: setelah disetujui, ringkasan korpus dikembalikan.
	spec, _, err := g.TaskSummary(ctx, res.TaskID)
	if err != nil {
		t.Fatalf("TaskSummary: %v", err)
	}
	// Status taskmgr terminal ("completed"); counter dari emitter.
	if spec.Status != "completed" || spec.Counters["payloads"] == 0 {
		t.Errorf("ringkasan payload_craft salah: %+v", spec)
	}
}

func TestEncodeChainNeedsNoScopeAnywhere(t *testing.T) {
	registerProductionClassTools()
	g, _ := newTestGatewayDir(t)
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "ec-umum", "")

	// RiskInfo + bukan kelas: jalan di percakapan umum tanpa scope.
	res := g.Execute(ctx, "encode_chain", map[string]any{
		"input": "a b", "ops": "url,base64",
	}, conv.ID, nil)
	if res.Status != "ok" || res.Summary == nil {
		t.Fatalf("encode_chain harus jalan tanpa scope: %+v", res)
	}
	if got, _ := res.Summary.Fields["result"].(string); got == "" {
		t.Errorf("hasil transformasi kosong: %+v", res.Summary.Fields)
	}
}
