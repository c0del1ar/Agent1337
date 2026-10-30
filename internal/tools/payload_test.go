package tools

// payload_craft + encode_chain (ticket #65): generator korpus probe
// (kelas offensive pertama di produksi) dan rantai encoding benign.
// Semua deterministik — aturan §6.

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

func runForTest(t *testing.T, tool *registry.Tool, params map[string]any) registry.SummarySpec {
	t.Helper()
	out, err := tool.Run(context.Background(), registry.Input{TaskID: "u_test", Params: params}, nopEmitter{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return out.Summary
}

func TestPayloadCraftDeterministicAndComplete(t *testing.T) {
	for _, kind := range []string{"sqli", "ssti", "ssrf", "cmd"} {
		a := runForTest(t, PayloadCraft(), map[string]any{"kind": kind})
		b := runForTest(t, PayloadCraft(), map[string]any{"kind": kind})
		if len(a.Samples) == 0 {
			t.Fatalf("kind %s: korpus kosong", kind)
		}
		for i := range a.Samples {
			if a.Samples[i] != b.Samples[i] {
				t.Fatalf("kind %s: korpus tidak deterministik", kind)
			}
		}
		// Setiap note harus menyebut payload + markernya.
		if len(a.Notes) != len(a.Samples) {
			t.Fatalf("kind %s: notes %d ≠ payloads %d", kind, len(a.Notes), len(a.Samples))
		}
		for i, n := range a.Notes {
			if !strings.Contains(n, a.Samples[i]) {
				t.Errorf("kind %s note %d tidak memuat payloadnya: %s", kind, i, n)
			}
		}
	}
}

func TestPayloadCraftUnknownKindRejected(t *testing.T) {
	if _, err := PayloadCraft().Run(context.Background(), registry.Input{
		TaskID: "u_test", Params: map[string]any{"kind": "ransomware"},
	}, nopEmitter{}); err == nil {
		t.Fatal("kind di luar korpus harus ditolak")
	}
}

func TestPayloadCraftFieldsExposePayloads(t *testing.T) {
	s := runForTest(t, PayloadCraft(), map[string]any{"kind": "cmd"})
	list, ok := s.Fields["payloads"].([]string)
	if !ok || len(list) == 0 {
		t.Fatalf("Fields[payloads] harus berisi daftar: %v", s.Fields)
	}
	// Marker uid= harus ada di korpus cmd — itulah yang dicari model.
	found := false
	for _, n := range s.Notes {
		if strings.Contains(n, "uid=") {
			found = true
		}
	}
	if !found {
		t.Error("korpus cmd harus menyebut marker uid=")
	}
}

func TestEncodeChainLeftToRight(t *testing.T) {
	// "a b" → url → "a+b" → base64 → base64("a+b").
	s := runForTest(t, EncodeChain(), map[string]any{
		"input": "a b", "ops": "url,base64",
	})
	want := base64.StdEncoding.EncodeToString([]byte("a+b"))
	if got, _ := s.Fields["result"].(string); got != want {
		t.Errorf("result = %q, ingin %q", got, want)
	}
	if len(s.Notes) != 2 {
		t.Errorf("steps = %d, ingin 2", len(s.Notes))
	}
}

func TestEncodeChainUnicodeEscapesEveryRune(t *testing.T) {
	s := runForTest(t, EncodeChain(), map[string]any{"input": "aé", "ops": "unicode"})
	// Setiap rune di-escape, ASCII pun: \u0061 + \u00e9.
	if got, _ := s.Fields["result"].(string); got != `\u0061\u00e9` {
		t.Errorf("result = %q, ingin \\u0061\\u00e9", got)
	}
}

func TestEncodeChainBoundsAndUnknownOps(t *testing.T) {
	if _, err := EncodeChain().Run(context.Background(), registry.Input{
		TaskID: "u_test", Params: map[string]any{"input": "x", "ops": "rot13"},
	}, nopEmitter{}); err == nil {
		t.Fatal("op asing harus ditolak")
	}
	if _, err := EncodeChain().Run(context.Background(), registry.Input{
		TaskID: "u_test", Params: map[string]any{"input": strings.Repeat("x", 9<<10), "ops": "hex"},
	}, nopEmitter{}); err == nil {
		t.Fatal("input > 8 KB harus ditolak")
	}
	if _, err := EncodeChain().Run(context.Background(), registry.Input{
		TaskID: "u_test", Params: map[string]any{"input": "x", "ops": strings.Repeat("hex,", 9) + "hex"},
	}, nopEmitter{}); err == nil {
		t.Fatal("rantai > 8 op harus ditolak")
	}
	// Kosong = tolak, bukan panic.
	if _, err := EncodeChain().Run(context.Background(), registry.Input{
		TaskID: "u_test", Params: map[string]any{},
	}, nopEmitter{}); err == nil {
		t.Fatal("input/ops kosong harus ditolak")
	}
}
