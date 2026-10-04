package gateway

// Deny list per-tool (PLAN/13 §5 #6): parsing, penegakan di Execute
// (termasuk tool MCP dan mode full access), jejak audit policy.deny,
// dan penyaringan manifest.

import (
	"context"
	"strings"
	"testing"

	"agent1337/internal/audit"
	"agent1337/internal/registry"
	"agent1337/internal/store"
)

func setDenyList(t *testing.T, db *store.DB, raw string) {
	t.Helper()
	if err := db.SetSetting(context.Background(), SettingToolDeny, `"`+raw+`"`); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
}

func TestParseDenyPatterns(t *testing.T) {
	pats, err := ParseDenyPatterns("http_.*\n# komentar\n\nshell_run, mcp_untrusted__.*")
	if err != nil {
		t.Fatalf("ParseDenyPatterns: %v", err)
	}
	if len(pats) != 3 {
		t.Fatalf("pola = %d, ingin 3 (komentar & baris kosong dibuang)", len(pats))
	}
	if !DeniedBy(pats, "http_probe") || !DeniedBy(pats, "http_probe_v2") {
		t.Error("http_.* harus menangkap varian http_*")
	}
	if !DeniedBy(pats, "shell_run") {
		t.Error("nama polos harus cocok dirinya sendiri (anchored)")
	}
	if !DeniedBy(pats, "mcp_untrusted__eval") {
		t.Error("pola server MCP harus menangkap tool server itu")
	}
	if DeniedBy(pats, "port_scan") || DeniedBy(pats, "mcp_lain__eval") {
		t.Error("tool di luar pola tidak boleh ikut terlarang")
	}
	// Anchored: http_.* tidak boleh menangkap pre_http_.
	if DeniedBy(pats, "pre_http_probe") {
		t.Error("pola harus anchored penuh")
	}
}

func TestParseDenyPatternsInvalid(t *testing.T) {
	if _, err := ParseDenyPatterns("port_scan\n[unclosed"); err == nil {
		t.Fatal("pola regex rusak harus ditolak")
	} else if !strings.Contains(err.Error(), "unclosed") {
		t.Errorf("error harus menyebut polanya: %v", err)
	}
}

func TestDenyListRejectsAtExecute(t *testing.T) {
	g := newTestGateway(t)
	registerPortScan()
	setDenyList(t, g.db, "port_scan")

	res := g.Execute(context.Background(), "port_scan", map[string]any{"targets": "127.0.0.1:1-2"}, "", nil)
	if res.Status != "rejected" || !strings.Contains(res.Error, "deny list") {
		t.Fatalf("res = %+v, ingin ditolak karena deny list", res)
	}
	rows := auditDetailFor(t, g, audit.EventPolicyDeny)
	if len(rows) != 1 || rows[0].tool != "port_scan" || rows[0].outcome != audit.OutcomeRejected {
		t.Fatalf("audit policy.deny = %+v, ingin satu baris port_scan/rejected", rows)
	}
	if reason, _ := rows[0].detail["reason"].(string); !strings.Contains(reason, "deny list") {
		t.Errorf("reason = %q, ingin menyebut deny list", reason)
	}

	// Tool lain tetap jalan — kebijakan presisi per pola.
	registerDiscoverHosts()
	res = g.Execute(context.Background(), "discover_hosts", map[string]any{"targets": "127.0.0.1/30"}, "", nil)
	if res.Status != "ok" {
		t.Fatalf("discover_hosts = %+v, ingin tetap dieksekusi", res)
	}
}

func TestDenyListFullAccessNoBypass(t *testing.T) {
	g := newTestGateway(t)
	registerPortScan()
	setDenyList(t, g.db, "port_scan")
	if err := g.db.SetSetting(context.Background(), SettingModeGlobal, `"full"`); err != nil {
		t.Fatalf("SetSetting mode: %v", err)
	}

	res := g.Execute(context.Background(), "port_scan", map[string]any{"targets": "127.0.0.1:80"}, "", nil)
	if res.Status != "rejected" {
		t.Fatalf("full access = %+v, ingin tetap ditolak — deny list di atas mode", res)
	}
}

func TestDenyListCoversMCPTools(t *testing.T) {
	g := newTestGateway(t)
	g.SetMCPProvider(&fakeMCP{tools: []*registry.Tool{mcpTool("mcp_acme__echo", registry.RiskInfo, echoParams())}})
	setDenyList(t, g.db, "mcp_acme__.*")

	res := g.Execute(context.Background(), "mcp_acme__echo", map[string]any{"text": "x"}, "", nil)
	if res.Status != "rejected" || !strings.Contains(res.Error, "deny list") {
		t.Fatalf("res = %+v, ingin ditolak sebelum provider MCP dipanggil", res)
	}
	if g.mcp.(*fakeMCP).calls != nil {
		t.Errorf("provider dipanggil %v, ingin 0 (ditolak lebih dulu)", g.mcp.(*fakeMCP).calls)
	}
}

func TestFilterAllowed(t *testing.T) {
	pats, err := ParseDenyPatterns("agent_spawn")
	if err != nil {
		t.Fatal(err)
	}
	tools := []*registry.Tool{
		{Name: "port_scan"}, {Name: "agent_spawn"}, {Name: "http_probe"},
	}
	got := FilterAllowed(pats, tools)
	if len(got) != 2 || got[0].Name != "port_scan" || got[1].Name != "http_probe" {
		t.Fatalf("FilterAllowed = %v, ingin port_scan + http_probe", toolNamesOf(got))
	}
	// Tanpa pola: daftar kembali apa adanya (slice yang sama, bukan salinan
	// baru — pemanggil tidak mengubahnya).
	if got := FilterAllowed(nil, tools); len(got) != 3 {
		t.Fatalf("FilterAllowed(nil) = %d tool, ingin 3", len(got))
	}
}

func toolNamesOf(tools []*registry.Tool) []string {
	out := make([]string, 0, len(tools))
	for _, t := range tools {
		out = append(out, t.Name)
	}
	return out
}

func TestDenyListBrokenPatternIsInert(t *testing.T) {
	g := newTestGateway(t)
	registerPortScan()
	// Pola rusak disimpan lewat jalur luar (langsung SQL) — kebijakan
	// mati, tool tetap jalan. Jangan pernah gagal-tertutup.
	setDenyList(t, g.db, "[unclosed")
	res := g.Execute(context.Background(), "port_scan", map[string]any{"targets": "127.0.0.1/32"}, "", nil)
	if res.Status != "ok" {
		t.Fatalf("res = %+v, ingin jalan — pola rusak tidak boleh menolak segalanya", res)
	}
}
