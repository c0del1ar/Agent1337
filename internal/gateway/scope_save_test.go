package gateway

// Closure scope_add (tool scope_add): dedupe kind+value, validasi,
// meta, dan audit scope.change — diuji langsung dengan DB test.

import (
	"context"
	"strings"
	"testing"

	"agent1337/internal/programs"
	"agent1337/internal/registry"
)

func TestScopeSaveForAddsValidatesDedupes(t *testing.T) {
	g := newTestGateway(t)
	ctx := context.Background()
	conv, err := g.db.CreateConversation(ctx, "test", "ws_scope")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}

	fn := g.scopeSaveFor(ctx, conv.ID)
	if fn == nil {
		t.Fatal("closure nil untuk percakapan proyek")
	}

	// Batch pertama: dua entri sah + satu tidak sah (cidr rusak) → error,
	// tidak ada write parsial.
	_, err = fn([]registry.ScopeEntryDraft{
		{Kind: "wildcard_domain", Value: "*.vinted.com"},
		{Kind: "cidr", Value: "bukan-cidr"},
	}, registry.ScopeMeta{})
	if err == nil || !strings.Contains(err.Error(), "bukan-cidr") {
		t.Fatalf("cidr rusak harus ditolak dengan nama entri: %v", err)
	}

	// Batch sah: dua entri + meta.
	res, err := fn([]registry.ScopeEntryDraft{
		{Kind: "wildcard_domain", Value: "*.vinted.com"},
		{Kind: "url", Value: "https://vinted.com/"},
	}, registry.ScopeMeta{Platform: "bugcrowd", Name: "Vinted", Handle: "vinted-uab-mbb"})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if res.Added != 2 || res.Total != 2 {
		t.Fatalf("res = %+v", res)
	}

	cfg, ok := programs.Load(ctx, g.db, "ws_scope")
	if !ok || len(cfg.Entries) != 2 {
		t.Fatalf("scope tersimpan = %+v", cfg)
	}
	if cfg.Platform != "bugcrowd" || cfg.Name != "Vinted" || cfg.Handle != "vinted-uab-mbb" {
		t.Errorf("meta tidak tersimpan: %+v", cfg)
	}

	// Batch kedua: satu duplikat + satu baru → hanya baru yang masuk.
	res2, err := fn([]registry.ScopeEntryDraft{
		{Kind: "wildcard_domain", Value: "*.vinted.com"},
		{Kind: "domain", Value: "staging.vinted.com"},
	}, registry.ScopeMeta{})
	if err != nil {
		t.Fatalf("save 2: %v", err)
	}
	if res2.Added != 1 || res2.Duplicates != 1 || res2.Total != 3 {
		t.Fatalf("res2 = %+v", res2)
	}

	// Percakapan tanpa proyek → closure nil (tool menolak jujur).
	conv2, err := g.db.CreateConversation(ctx, "test", "")
	if err != nil {
		t.Fatalf("CreateConversation umum: %v", err)
	}
	if g.scopeSaveFor(ctx, conv2.ID) != nil {
		t.Error("percakapan umum tidak boleh punya closure scope_save")
	}
}
