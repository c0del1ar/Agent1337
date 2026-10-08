package gateway

// Jalur tool MCP di gateway (PLAN/12 §5). Yang diuji di sini adalah
// FUNGSI gateway — validasi param, plan mode, confirmation gate, dan
// jejak audit mcp.invoke. Perilaku server-nya sendiri (spawn, timeout,
// kill) sudah ditutup test-nya di internal/mcp.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"agent1337/internal/audit"
	"agent1337/internal/registry"
)

// fakeMCP adalah provider MCP yang tidak menjalankan apa pun: cukup
// mengembalikan manifest dan hasil yang sudah ditentukan, supaya test
// gateway mengukur keputusan gateway.
type fakeMCP struct {
	tools    []*registry.Tool
	calls    []string
	lastArgs map[string]any
	sum      *registry.SummarySpec
	err      error
}

func (f *fakeMCP) Tools() []*registry.Tool { return f.tools }

func (f *fakeMCP) Invoke(_ context.Context, tool string, args map[string]any, _ string) (*registry.SummarySpec, []registry.ArtifactRef, error) {
	f.calls = append(f.calls, tool)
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

func mcpTool(name string, risk registry.Risk, params []registry.Param) *registry.Tool {
	return &registry.Tool{
		Name:        name,
		Version:     "1.0.0",
		Category:    "external",
		Kind:        registry.KindUtility,
		Description: "tool external dari server MCP",
		Params:      params,
		RiskLevel:   risk,
		InputKind:   registry.InputNetwork,
	}
}

func echoParams() []registry.Param {
	return []registry.Param{
		{Name: "text", Type: registry.ParamString, Required: true, Description: "teks"},
	}
}

// Tool MCP dikenal gateway dan dieksekusi inline: tidak jadi task, dan
// hasilnya dikembalikan sebagai Summary.
func TestMCPToolExecutesInline(t *testing.T) {
	g := newTestGateway(t)
	f := &fakeMCP{
		tools: []*registry.Tool{mcpTool("mcp_acme__echo", registry.RiskLow, echoParams())},
		sum:   &registry.SummarySpec{Tool: "mcp_acme__echo", Status: "ok", Fields: map[string]any{"out": "hihi"}},
	}
	g.SetMCPProvider(f)

	res := g.Execute(context.Background(), "mcp_acme__echo",
		map[string]any{"text": "hi"}, "conv", nil)
	if res.Status != "ok" {
		t.Fatalf("status = %s (%s), ingin ok", res.Status, res.Error)
	}
	if res.TaskID != "" {
		t.Errorf("tool MCP creating task %q — harus inline", res.TaskID)
	}
	if res.Summary == nil || res.Summary.Fields["out"] != "hihi" {
		t.Errorf("summary = %+v, ingin out=hihi", res.Summary)
	}
	if len(f.calls) != 1 || f.calls[0] != "mcp_acme__echo" {
		t.Errorf("provider dipanggil %v, ingin sekali dengan nama tool", f.calls)
	}
}

// Tanpa provider, penolakan harus menyebut MCP — bukan "unknown tool",
// yang akan membuat model menyimpulkan tool-nya tidak pernah ada.
func TestMCPWithoutProviderIsRejected(t *testing.T) {
	g := newTestGateway(t)
	res := g.Execute(context.Background(), "mcp_acme__echo",
		map[string]any{"text": "hi"}, "conv", nil)
	if res.Status != "rejected" || !strings.Contains(res.Error, "MCP tidak aktif") {
		t.Fatalf("res = %+v, ingin rejected karena MCP tidak aktif", res)
	}
}

// Server yang tidak ada di daftar provider: gateway sudah tahu polanya
// (mcp_x__y) tapi tidak punya manifest-nya → unknown tool, bukan crash.
func TestMCPUnknownServerIsRejected(t *testing.T) {
	g := newTestGateway(t)
	g.SetMCPProvider(&fakeMCP{})
	res := g.Execute(context.Background(), "mcp_acme__echo",
		map[string]any{"text": "hi"}, "conv", nil)
	if res.Status != "rejected" || !strings.Contains(res.Error, "tidak tersedia") {
		t.Fatalf("res = %+v, ingin rejected unknown tool", res)
	}
}

// Parameter divalidasi seperti tool lain: jalur MCP tidak boleh jadi
// celah melewati validasi param.
func TestMCPValidatesParams(t *testing.T) {
	g := newTestGateway(t)
	f := &fakeMCP{tools: []*registry.Tool{mcpTool("mcp_acme__echo", registry.RiskLow, echoParams())}}
	g.SetMCPProvider(f)

	res := g.Execute(context.Background(), "mcp_acme__echo",
		map[string]any{"text": 42}, "conv", nil)
	if res.Status != "rejected" {
		t.Fatalf("status = %s, ingin rejected untuk param salah tipe", res.Status)
	}
	if len(f.calls) != 0 {
		t.Errorf("provider dijalankan %v walau param invalid", f.calls)
	}
}

// Plan mode menolak tool eksekusi sebelum apa pun dijalankan.
func TestMCPRespectsPlanMode(t *testing.T) {
	g := newTestGateway(t)
	ctx := context.Background()
	if err := g.db.SetSetting(ctx, "agent.mode.conv", "\"plan\""); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	f := &fakeMCP{tools: []*registry.Tool{mcpTool("mcp_acme__echo", registry.RiskLow, echoParams())}}
	g.SetMCPProvider(f)

	res := g.Execute(ctx, "mcp_acme__echo", map[string]any{"text": "hi"}, "conv", nil)
	if res.Status != "rejected" || !strings.Contains(res.Error, "plan mode") {
		t.Fatalf("res = %+v, ingin ditolak plan mode", res)
	}
	if len(f.calls) != 0 {
		t.Errorf("provider dijalankan %v di plan mode", f.calls)
	}
}

// Tool MCP berisiko tinggi tetap lewat confirmation gate: O-2 berlaku
// untuk kode pihak ketiga, bukan cuma tool bawaan.
func TestMCPHighRiskNeedsApproval(t *testing.T) {
	g := newTestGateway(t)
	f := &fakeMCP{tools: []*registry.Tool{mcpTool("mcp_acme__danger", registry.RiskHigh, echoParams())}}
	g.SetMCPProvider(f)

	res := g.Execute(context.Background(), "mcp_acme__danger",
		map[string]any{"text": "hi"}, "", nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %s (%s), ingin pending_confirmation", res.Status, res.Error)
	}
	if res.TaskID == "" {
		t.Fatal("task pending harus punya ID supaya bisa di-approve user")
	}
	if len(f.calls) != 0 {
		t.Errorf("server dijalankan %v sebelum user menyetujui", f.calls)
	}
}

// Jejak audit mcp.invoke: server, tool, durasi, outcome. Event terpisah
// dari tool.invoke karena sumbernya pihak ketiga.
func TestMCPAuditTrail(t *testing.T) {
	g := newTestGateway(t)
	f := &fakeMCP{tools: []*registry.Tool{mcpTool("mcp_acme__echo", registry.RiskLow, echoParams())}}
	g.SetMCPProvider(f)
	ctx := context.Background()

	if res := g.Execute(ctx, "mcp_acme__echo", map[string]any{"text": "hi"}, "conv", nil); res.Status != "ok" {
		t.Fatalf("status = %s", res.Status)
	}
	f.err = errFake
	if res := g.Execute(ctx, "mcp_acme__echo", map[string]any{"text": "hi"}, "conv", nil); res.Status != "error" {
		t.Fatalf("status = %s, ingin error", res.Status)
	}

	rows := auditDetailFor(t, g, audit.EventMCPInvoke)
	if len(rows) != 2 {
		t.Fatalf("mcp.invoke = %d baris, ingin 2 (satu ok satu error)", len(rows))
	}
	if rows[0].outcome != audit.OutcomeOk || rows[1].outcome != audit.OutcomeError {
		t.Errorf("outcome = %q/%q, ingin ok/error", rows[0].outcome, rows[1].outcome)
	}
	for i, row := range rows {
		if row.detail["server"] != "acme" {
			t.Errorf("baris %d: server = %v, ingin acme", i, row.detail["server"])
		}
		if row.detail["tool"] != "echo" {
			t.Errorf("baris %d: tool = %v, ingin echo", i, row.detail["tool"])
		}
		if _, ok := row.detail["duration_ms"]; !ok {
			t.Errorf("baris %d: duration_ms tidak ada: %v", i, row.detail)
		}
	}
	if rows[0].tool != "mcp_acme__echo" {
		t.Errorf("kolom tool = %q, ingin nama lengkap mcp_acme__echo", rows[0].tool)
	}
}

// Argumen ikut masuk audit (lewat args), disITIVE dari tool biasa.
func TestMCPAuditCarriesArgs(t *testing.T) {
	g := newTestGateway(t)
	f := &fakeMCP{tools: []*registry.Tool{mcpTool("mcp_acme__echo", registry.RiskLow, echoParams())}}
	g.SetMCPProvider(f)

	g.Execute(context.Background(), "mcp_acme__echo", map[string]any{"text": "hi"}, "conv", nil)
	rows := auditDetailFor(t, g, audit.EventMCPInvoke)
	if len(rows) != 1 {
		t.Fatalf("mcp.invoke = %d baris", len(rows))
	}
	args, ok := rows[0].detail["args"].(map[string]any)
	if !ok || args["text"] != "hi" {
		t.Errorf("detail.args = %v, ingin {text: hi}", rows[0].detail["args"])
	}
}

// Konvensi nama: hanya mcp_<server>__<tool> yang dikenali.
func TestMCPToolNameHelpers(t *testing.T) {
	yes := []string{"mcp_acme__echo", "mcp_a__b", "mcp_acme__with__double"}
	for _, n := range yes {
		if !IsMCPTool(n) {
			t.Errorf("IsMCPTool(%q) = false, ingin true", n)
		}
	}
	no := []string{"", "shell_run", "mcp_", "mcp_acme", "mcp_acme__", "mcp__echo", "mcp___echo", "agent_spawn"}
	for _, n := range no {
		if IsMCPTool(n) {
			t.Errorf("IsMCPTool(%q) = true, ingin false", n)
		}
	}
	server, tool, ok := splitMCPTool("mcp_acme__with__double")
	if !ok || server != "acme" || tool != "with__double" {
		t.Errorf("splitMCPTool = %q/%q/%v, ingin acme/with__double/true", server, tool, ok)
	}
}

// errFake dipakai untuk memaksa provider mengembalikan error.
var errFake = errors.New("server MCP gagal")

// auditRow adalah satu baris audit yang sudah diurai.
type auditRow struct {
	tool    string
	detail  map[string]any
	outcome string
}

// auditDetailFor membaca baris audit untuk satu event, terurut lama ke
// baru supaya test bisa mencocokkan urutan pemanggilan.
func auditDetailFor(t *testing.T, g *Gateway, event audit.Event) []auditRow {
	t.Helper()
	rows, err := g.db.Query("SELECT tool, detail, outcome FROM audit WHERE event = ? ORDER BY id", string(event))
	if err != nil {
		t.Fatalf("query audit: %v", err)
	}
	defer rows.Close()
	var out []auditRow
	for rows.Next() {
		var tool, detail, outcome string
		if err := rows.Scan(&tool, &detail, &outcome); err != nil {
			t.Fatalf("scan: %v", err)
		}
		var line map[string]any
		if err := json.Unmarshal([]byte(detail), &line); err != nil {
			t.Fatalf("detail bukan JSON: %v", err)
		}
		d, _ := line["detail"].(map[string]any)
		out = append(out, auditRow{tool: tool, detail: d, outcome: outcome})
	}
	return out
}

// errTyped adalah error provider yang mengimplementasikan gateway
// MCPModelError (seperti mcp.MCPError di produksi): teks teknis untuk
// audit, ModelMessage untuk model.
type errTyped struct{}

func (errTyped) Error() string { return "TEKNIS: handshake gagal: connection reset" }
func (errTyped) ModelMessage() string {
	return "MCP server \"acme\" is not running — check Settings."
}

// Error provider terkategori tiba ke model sebagai ModelMessage, dan
// teks teknisnya hanya masuk audit.
func TestMCPErrorSurfacesModelMessage(t *testing.T) {
	g := newTestGateway(t)
	g.SetMCPProvider(&fakeMCP{
		tools: []*registry.Tool{mcpTool("mcp_acme__echo", registry.RiskLow, echoParams())},
		err:   errTyped{},
	})

	res := g.Execute(context.Background(), "mcp_acme__echo", map[string]any{"text": "x"}, "", nil)
	if res.Status != "error" {
		t.Fatalf("status = %s, ingin error", res.Status)
	}
	if res.Error != "MCP server \"acme\" is not running — check Settings." {
		t.Errorf("Error = %q, ingin ModelMessage", res.Error)
	}
	rows := auditDetailFor(t, g, audit.EventMCPInvoke)
	if len(rows) != 1 {
		t.Fatalf("audit mcp.invoke = %d baris, ingin 1", len(rows))
	}
	if e, _ := rows[0].detail["err"].(string); !strings.Contains(e, "TEKNIS") {
		t.Errorf("audit err = %v, ingin teks teknis", rows[0].detail["err"])
	}
}
