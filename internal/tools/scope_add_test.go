package tools

import (
	"context"
	"strings"
	"testing"

	"agent1337/internal/registry"
)


// scope_add menulis lewat closure registry.ScopeSaveFunc di Extra —
// mock di sini menangkap panggilan untuk asersi.

func TestScopeAddSavesEntriesAndMeta(t *testing.T) {
	var gotEntries []registry.ScopeEntryDraft
	var gotMeta registry.ScopeMeta
	fn := registry.ScopeSaveFunc(func(entries []registry.ScopeEntryDraft, meta registry.ScopeMeta) (registry.ScopeSaveResult, error) {
		gotEntries = entries
		gotMeta = meta
		return registry.ScopeSaveResult{Added: 2, Duplicates: 1, Total: 9}, nil
	})

	res, err := ScopeAdd().Run(context.Background(), registry.Input{
		Params: map[string]any{
			"entries": []map[string]any{
				{"kind": "wildcard_domain", "value": "*.vinted.com"},
				{"kind": "url", "value": "https://vinted.com/"},
				{"kind": "cidr", "value": "203.0.113.0/24"},
			},
			"platform":     "bugcrowd",
			"program_name": "Vinted",
		},
		Extra: map[string]any{"scope_save": fn},
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}

	if len(gotEntries) != 3 {
		t.Fatalf("entries = %v, want 3", gotEntries)
	}
	if gotEntries[0].Kind != "wildcard_domain" || gotEntries[2].Excluded {
		t.Errorf("draft salah: %v", gotEntries)
	}
	if gotMeta.Platform != "bugcrowd" || gotMeta.Name != "Vinted" {
		t.Errorf("meta = %v", gotMeta)
	}
	if res.Summary.Counters["added"] != 2 || res.Summary.Counters["duplicates"] != 1 {
		t.Errorf("counters = %v", res.Summary.Counters)
	}
	notes := strings.Join(res.Summary.Notes, " ")
	if !strings.Contains(notes, "9 entri") {
		t.Errorf("notes tidak menyebut total: %s", notes)
	}
}

func TestScopeAddRejectsBadEntries(t *testing.T) {
	fn := registry.ScopeSaveFunc(func([]registry.ScopeEntryDraft, registry.ScopeMeta) (registry.ScopeSaveResult, error) {
		t.Fatal("closure tidak boleh terpanggil untuk entri tidak sah")
		return registry.ScopeSaveResult{}, nil
	})
	cases := []map[string]any{
		{"entries": []map[string]any{{"kind": "bogus", "value": "x"}}},
		{"entries": []map[string]any{{"kind": "domain", "value": ""}}},
		{"entries": []map[string]any{}},
	}
	for i, params := range cases {
		paramsCopy := params
		_, err := ScopeAdd().Run(context.Background(), registry.Input{
			Params: paramsCopy,
			Extra:  map[string]any{"scope_save": fn},
		}, nopEmitter{})
		if err == nil {
			t.Fatalf("case %d harus error", i)
		}
	}
}

func TestScopeAddRequiresConversationScopeClosure(t *testing.T) {
	// Tanpa Extra sama sekali (panggilan di luar percakapan proyek).
	_, err := ScopeAdd().Run(context.Background(), registry.Input{
		Params: map[string]any{"entries": []map[string]any{{"kind": "domain", "value": "x.com"}}},
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "project conversation") {
		t.Fatalf("tanpa closure harus error jujur, got %v", err)
	}
	// Extra ada tapi closure tidak di-inject (build tanpa wiring).
	_, err = ScopeAdd().Run(context.Background(), registry.Input{
		Params: map[string]any{"entries": []map[string]any{{"kind": "domain", "value": "x.com"}}},
		Extra:  map[string]any{"workspace_path": "x"},
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "project conversation") {
		t.Fatalf("closure nil harus error jujur, got %v", err)
	}
}
