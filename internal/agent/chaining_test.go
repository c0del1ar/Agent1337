package agent

// TestChainStatesDocumented (spec #80 retro, ticket #84): setiap tool
// ber-ChainStates di registry WAJIB punya entri di ChainTable — integrasi
// ini terlewat tiga kali (template_scan, delivery_fetch, beacon pairing)
// sebelum review menangkapnya. Test ini mengganti disiplin manual dengan
// gerbang deterministik, mengikuti pola TestNativeFirstToolsExist.

import (
	"sort"
	"strings"
	"testing"

	"agent1337/internal/registry"
	"agent1337/internal/tools"
)

func chainStatesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	sa := append([]string(nil), a...)
	sb := append([]string(nil), b...)
	sort.Strings(sa)
	sort.Strings(sb)
	for i := range sa {
		if sa[i] != sb[i] {
			return false
		}
	}
	return true
}

// registerAllForChainTest registrasi toleran-duplikat: agent_test lain
// mungkin sudah mendaftarkan sebagian tool — RegisterAll akan panic pada
// duplicate, jadi daftar manual via RegisterFns dengan skip.
func registerAllForChainTest(t *testing.T) {
	t.Helper()
	for _, fn := range tools.RegisterFns() {
		tool := fn()
		if _, exists := registry.Get(tool.Name); !exists {
			registry.Register(tool)
		}
	}
}

func TestChainStatesDocumented(t *testing.T) {
	registerAllForChainTest(t)

	documented := map[string][]string{}
	for _, e := range ChainTable {
		if _, dup := documented[e.Tool]; dup {
			t.Errorf("ChainTable: entri duplikat untuk %q", e.Tool)
		}
		documented[e.Tool] = e.States
	}

	for _, tool := range registry.All() {
		if len(tool.ChainStates) == 0 {
			continue
		}
		states, ok := documented[tool.Name]
		if !ok {
			t.Errorf("tool %q mendeklarasikan ChainStates %v tapi TIDAK ada di ChainTable — tambahkan entri (integrasi terlewat = model tidak tahu tool ini chainable)", tool.Name, tool.ChainStates)
			continue
		}
		if !chainStatesEqual(states, tool.ChainStates) {
			t.Errorf("tool %q: ChainTable states %v ≠ manifest %v — selaraskan", tool.Name, states, tool.ChainStates)
		}
	}
}

func TestChainTableEntriesRegistered(t *testing.T) {
	registerAllForChainTest(t)

	registered := map[string][]string{}
	for _, tool := range registry.All() {
		registered[tool.Name] = tool.ChainStates
	}
	for _, e := range ChainTable {
		manifest, ok := registered[e.Tool]
		if !ok {
			t.Errorf("ChainTable menyarankan %q, tapi tool itu tidak terdaftar di registry", e.Tool)
			continue
		}
		if !chainStatesEqual(manifest, e.States) {
			t.Errorf("tool %q: ChainTable states %v ≠ manifest %v — selaraskan", e.Tool, e.States, manifest)
		}
	}
}

func TestRenderChainTableCoversAllEntries(t *testing.T) {
	rendered := RenderChainTable()
	for _, e := range ChainTable {
		if !strings.Contains(rendered, e.Tool+" ("+strings.Join(e.States, ", ")+")") {
			t.Errorf("renderer tidak memuat entri %q: %s", e.Tool, rendered)
		}
	}
}
