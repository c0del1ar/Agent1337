package mcp

import (
	"strings"
	"testing"
)

// Import config dari tool lain: Claude Desktop / .mcp.json / ekspor
// milik aplikasi ini — kandidat selalu DISABLED dan server rusak
// dilaporkan di skipped, bukan menggagalkan seluruh impor.
func TestParseImportShapes(t *testing.T) {
	t.Run("claude desktop stdio", func(t *testing.T) {
		cands, skipped, err := ParseImport(`{"mcpServers":{"context7":{"command":"npx","args":["-y","@context7/mcp"],"env":{"API_KEY":"k"}}}}`)
		if err != nil || len(cands) != 1 || len(skipped) != 0 {
			t.Fatalf("parse = %v, %d cands, %d skipped", err, len(cands), len(skipped))
		}
		c := cands[0]
		if c.Name != "context7" || c.Command != "npx" || c.Env["API_KEY"] != "k" || c.Enabled {
			t.Fatalf("kandidat = %+v", c)
		}
	})

	t.Run(".mcp.json remote http dengan headers", func(t *testing.T) {
		raw := `{"mcpServers":{"GitHub":{"type":"http","url":"https://api.githubcopilot.com/mcp/","headers":{"Authorization":"Bearer pat"}}}}`
		cands, _, err := ParseImport(raw)
		if err != nil || len(cands) != 1 {
			t.Fatalf("parse = %v, %d cands", err, len(cands))
		}
		c := cands[0]
		if c.Name != "github" || c.Transport != TransportHTTP || c.Headers["Authorization"] != "Bearer pat" {
			t.Fatalf("kandidat = %+v", c)
		}
	})

	t.Run("sse type dipertahankan", func(t *testing.T) {
		cands, _, err := ParseImport(`{"mcpServers":{"burp":{"type":"sse","url":"http://127.0.0.1:9876"}}}`)
		if err != nil || len(cands) != 1 || cands[0].Transport != TransportSSE {
			t.Fatalf("parse = %v, %+v", err, cands)
		}
	})

	t.Run("url tanpa type jatuh ke http", func(t *testing.T) {
		cands, _, err := ParseImport(`{"mcpServers":{"remote":{"url":"https://x.example/mcp"}}}`)
		if err != nil || cands[0].Transport != TransportHTTP {
			t.Fatalf("parse = %v, %+v", err, cands)
		}
	})

	t.Run("ekspor milik aplikasi ini", func(t *testing.T) {
		raw := `{"servers":[{"name":"acme","command":"acme-cli","enabled":true}]}`
		cands, _, err := ParseImport(raw)
		if err != nil || len(cands) != 1 || cands[0].Name != "acme" || cands[0].Enabled {
			t.Fatalf("parse = %v, %+v", err, cands)
		}
	})

	t.Run("peta polos tanpa pembungkus", func(t *testing.T) {
		cands, _, err := ParseImport(`{"my_tool":{"command":"/usr/bin/my_tool","args":["serve"]}}`)
		if err != nil || len(cands) != 1 || cands[0].Name != "my_tool" {
			t.Fatalf("parse = %v, %+v", err, cands)
		}
	})
}

func TestParseImportSanitizesAndDedupesNames(t *testing.T) {
	raw := `{"mcpServers":{
		"My Server!":{"command":"a"},
		"my server?":{"command":"b"},
		"context7":{"command":"c"}
	}}`
	cands, _, err := ParseImport(raw)
	if err != nil {
		t.Fatalf("ParseImport: %v", err)
	}
	// "My Server!" dan "my server?" sanitasi ke nama sama → duplikat
	// dapat suffix angka.
	names := map[string]bool{}
	for _, c := range cands {
		names[c.Name] = true
	}
	if !names["my_server"] || !names["my_server_2"] || !names["context7"] {
		t.Fatalf("names = %v", names)
	}
	if len(cands) != 3 {
		t.Fatalf("cands = %d, ingin 3", len(cands))
	}
}

func TestParseImportSkipsBrokenServers(t *testing.T) {
	raw := `{"mcpServers":{
		"broken":{"args":["tanpa","command"]},
		"stdio_with_headers":{"command":"x","headers":{"Authorization":"Bearer x"}},
		"good":{"command":"y"}
	}}`
	cands, skipped, err := ParseImport(raw)
	if err != nil {
		t.Fatalf("ParseImport: %v", err)
	}
	if len(cands) != 1 || cands[0].Name != "good" {
		t.Fatalf("cands = %+v, hanya good yang lolos", cands)
	}
	if len(skipped) != 2 {
		t.Fatalf("skipped = %v, ingin 2", skipped)
	}
	for _, sk := range skipped {
		if !strings.Contains(sk, ":") {
			t.Errorf("skipped tanpa alasan: %q", sk)
		}
	}
}

func TestParseImportRejectsGarbage(t *testing.T) {
	for _, raw := range []string{`not json`, `{"mcpServers":{}}`, `{"theme":"dark"}`} {
		if _, _, err := ParseImport(raw); err == nil {
			t.Errorf("ParseImport(%q) = nil error, ingin gagal", raw)
		}
	}
}
