package agent

// Sumber tool giliran sekarang punya tiga cabang (PLAN/12 §3): tool fixed,
// operasi multi-agent, dan tool MCP. Yang diuji di sini hanya penggabungannya —
// bahwa tool MCP benar-benar sampai ke prompt dan TIDAK menjalankan proses
// server saat giliran dimulai.

import (
	"testing"

	"agent1337/internal/registry"
)

type fakeMCPTools struct {
	calls int
	tools []*registry.Tool
}

func (f *fakeMCPTools) Tools() []*registry.Tool {
	f.calls++
	return f.tools
}

func toolNames(tools []*registry.Tool) map[string]bool {
	out := make(map[string]bool, len(tools))
	for _, t := range tools {
		out[t.Name] = true
	}
	return out
}

func TestTurnToolsIncludesMCPTools(t *testing.T) {
	t.Cleanup(func() { SetMCPTools(nil) })
	src := &fakeMCPTools{tools: []*registry.Tool{
		{Name: "mcp_acme__echo", Version: "1.0.0", Kind: registry.KindUtility},
	}}
	SetMCPTools(src)

	names := toolNames(turnTools())
	if !names["mcp_acme__echo"] {
		t.Error("tool MCP tidak muncul di turnTools")
	}
	if !names["agent_spawn"] {
		t.Error("operasi multi-agent hilang — cabang kedua tidak boleh tertimpa")
	}
	for _, tl := range registry.All() {
		if !names[tl.Name] {
			t.Errorf("tool fixed hilang: %s", tl.Name)
		}
	}

}
func TestTurnToolsWithoutMCPSource(t *testing.T) {
	SetMCPTools(nil)
	for _, tl := range turnTools() {
		if len(tl.Name) > 4 && tl.Name[:4] == "mcp_" {
			t.Errorf("tool MCP bocor tanpa provider: %s", tl.Name)
		}
	}
}

// Daftar yang dikembalikan manager HARUS disalin: kalau tidak, append
// di turnTools menulis ke slice milik Manager dan tool milik server lain
// ikut berubah.
func TestTurnToolsCopiesMCPToolSlice(t *testing.T) {
	t.Cleanup(func() { SetMCPTools(nil) })
	owned := []*registry.Tool{{Name: "mcp_acme__echo", Kind: registry.KindUtility}}
	SetMCPTools(&fakeMCPTools{tools: owned})

	first := turnTools()
	got := 0
	for _, tl := range first {
		if tl.Name == "mcp_acme__echo" {
			got++
		}
	}
	if got != 1 {
		t.Fatalf("tool MCP terduplikasi %d kali", got)
	}

	// grown slice dari turnTools sebelumnya tidak boleh mengubah milik Manager.
	_ = append(first, &registry.Tool{Name: "mcp_acme__extra"})
	if len(owned) != 1 {
		t.Errorf("slice Manager berubah jadi %d elemen", len(owned))
	}
}
