package gateway

// Regresi: task MCP berisiko tinggi yang disetujui user harus BENAR-BENAR
// berjalan. Bug sebelumnya: gateway memarkir task dengan benar, user
// menyetujui, taskmgr melepas ke worker — dan worker mati dengan
// "tool not found" karena mcp_<server>__<tool> tidak pernah ada di
// fixed registry. Test ini mengunci jalur lengkapnya:
//
//	Execute → pending_confirmation → Approve → RunExternal → completed,
//	dengan jejak audit mcp.invoke dan summary yang sampai ke TaskSummary.

import (
	"context"
	"strings"
	"testing"
	"time"

	"agent1337/internal/audit"
	"agent1337/internal/registry"
	"agent1337/internal/taskmgr"
)

// fakeMCPRun meniru provider MCP yang benar-benar menjalankan tool.
type fakeMCPRun struct {
	fakeMCP
	invoked  int
	lastConv string
	sum      *registry.SummarySpec
}

func (f *fakeMCPRun) Invoke(_ context.Context, tool string, args map[string]any, convID string) (*registry.SummarySpec, []registry.ArtifactRef, error) {
	f.invoked++
	f.lastConv = convID
	f.lastArgs = args
	if f.err != nil {
		return nil, nil, f.err
	}
	s := f.sum
	if s == nil {
		s = &registry.SummarySpec{Tool: tool, Status: "ok"}
	}
	return s, nil, nil
}

// TestMCPHighRiskApprovedRunsToCompletion adalah inti regresi: approve
// harus menghasilkan eksekusi nyata, bukan task failed.
func TestMCPHighRiskApprovedRunsToCompletion(t *testing.T) {
	g := newTestGateway(t)
	f := &fakeMCPRun{
		fakeMCP: fakeMCP{tools: []*registry.Tool{
			mcpTool("mcp_acme__danger", registry.RiskHigh, echoParams()),
		}},
		sum: &registry.SummarySpec{
			Tool: "mcp_acme__danger", Status: "ok",
			Fields: map[string]any{"out": "executed"},
		},
	}
	g.SetMCPProvider(f)

	res := g.Execute(context.Background(), "mcp_acme__danger",
		map[string]any{"text": "hi"}, "", nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %s (%s), ingin pending_confirmation", res.Status, res.Error)
	}
	if f.invoked != 0 {
		t.Fatalf("provider dijalankan %d kali sebelum approve", f.invoked)
	}

	if err := g.tasks.Approve(res.TaskID); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	// Tunggu terminal lewat TaskSummary — jalur yang persis dipakai
	// agent loop setelah keputusan gate.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	summary, _, err := g.TaskSummary(ctx, res.TaskID)
	if err != nil {
		t.Fatalf("TaskSummary: %v", err)
	}
	if summary.Status != string(taskmgr.StatusCompleted) {
		t.Fatalf("summary.Status = %q, ingin completed (task MCP approved harus jalan)", summary.Status)
	}
	if f.invoked != 1 {
		t.Fatalf("provider dijalankan %d kali, ingin tepat 1 setelah approve", f.invoked)
	}
	if got, _ := summary.Fields["out"].(string); got != "executed" {
		t.Errorf("Fields[out] = %v, ingin executed (summary runner harus terbaca TaskSummary)", summary.Fields["out"])
	}

	// Audit mcp.invoke harus mencatat eksekusi pasca-approve dengan task ID.
	rows := auditDetailFor(t, g, audit.EventMCPInvoke)
	if len(rows) != 1 {
		t.Fatalf("mcp.invoke = %d baris, ingin 1", len(rows))
	}
	if rows[0].outcome != audit.OutcomeOk {
		t.Errorf("outcome = %q, ingin ok", rows[0].outcome)
	}
	if tid, _ := rows[0].detail["task"].(string); !strings.HasPrefix(tid, "t_") {
		t.Errorf("detail.task = %v, ingin task ID t_*", rows[0].detail["task"])
	}
}

// RunExternal dengan nama non-MCP harus menyerahkan kembali (handled
// false) — supaya taskmgr tidak pernah menganggap tool asing "sukses".
func TestRunExternalRejectsNonMCPName(t *testing.T) {
	g := newTestGateway(t)
	_, handled, err := g.RunExternal(context.Background(), "port_scan", registry.Input{}, nil)
	if handled || err != nil {
		t.Fatalf("RunExternal(port_scan) = handled %v err %v, ingin false/nil", handled, err)
	}
}

// Error provider pasca-approve: task berakhir failed, tapi error yang
// kembali ke taskmgr tetap satu (bukan nil) supaya failReason jujur.
func TestRunExternalMCPErrorFailsTask(t *testing.T) {
	g := newTestGateway(t)
	f := &fakeMCPRun{
		fakeMCP: fakeMCP{tools: []*registry.Tool{
			mcpTool("mcp_acme__danger", registry.RiskHigh, echoParams()),
		}},
	}
	f.err = errTyped{}
	g.SetMCPProvider(f)

	res := g.Execute(context.Background(), "mcp_acme__danger",
		map[string]any{"text": "hi"}, "", nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %s, ingin pending_confirmation", res.Status)
	}
	if err := g.tasks.Approve(res.TaskID); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	summary, _, err := g.TaskSummary(ctx, res.TaskID)
	if err != nil {
		t.Fatalf("TaskSummary: %v", err)
	}
	if summary.Status != string(taskmgr.StatusFailed) {
		t.Fatalf("summary.Status = %q, ingin failed", summary.Status)
	}
	// Pesan model (ModelMessage) ikut ke Notes supaya terlihat di summary.json.
	joined := strings.Join(summary.Notes, " ")
	if !strings.Contains(joined, "is not running") {
		t.Errorf("Notes = %v, ingin memuat ModelMessage", summary.Notes)
	}
}
