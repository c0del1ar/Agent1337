package agent

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/programs"
	"agent1337/internal/store"
)

// TestSystemPromptNeutralByDefault: prompt dasar tidak membawa framing
// bug bounty (scope/findings/authorized target) — itu tugas overlay mode.
func TestSystemPromptNeutralByDefault(t *testing.T) {
	neutral := SystemPrompt(nil)
	for _, banned := range []string{
		"SCOPE GUARD", "FINDINGS:", "finding_create", "bug bounty",
		"bug-bounty", "HackerOne", "hacktivity", "widen scope",
	} {
		if strings.Contains(neutral, banned) {
			t.Errorf("SystemPrompt netral masih memuat %q", banned)
		}
	}

	on := SystemPromptForMode(nil, true)
	for _, want := range []string{"FINDINGS:", "finding_create", "BUG HUNTING PLATFORM MODE", "hacktivity_search"} {
		if !strings.Contains(on, want) {
			t.Errorf("SystemPromptForMode(true) tidak memuat %q", want)
		}
	}
}

// TestBuildContextGatesBugHuntingFraming: mode OFF = tidak ada blok
// scope/overlay; mode ON = overlay + guard block disuntik.
func TestBuildContextGatesBugHuntingFraming(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "mode-prompt", "ws_mode")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	cfg := programs.ScopeConfig{
		Platform: "hackerone", Handle: "acme", Name: "Acme",
		Entries: []programs.ScopeEntry{
			{Kind: programs.KindDomain, Value: "example.com"},
			{Kind: programs.KindDomain, Value: "evil.example.com", Excluded: true},
		},
	}
	if err := programs.Save(ctx, db, "ws_mode", cfg); err != nil {
		t.Fatalf("programs.Save: %v", err)
	}

	msgs, err := BuildContext(ctx, db, conv.ID, "hello", nil, nil)
	if err != nil {
		t.Fatalf("BuildContext mode OFF: %v", err)
	}
	sys := msgs[0].Content
	for _, banned := range []string{"SCOPE GUARD", "FINDINGS:", "OFFENSIVE TOOLS OFFLINE", "BUG HUNTING PLATFORM MODE"} {
		if strings.Contains(sys, banned) {
			t.Errorf("mode OFF: system prompt masih memuat %q", banned)
		}
	}

	cfg.BugHunting = programs.BugHuntingOn
	if err := programs.Save(ctx, db, "ws_mode", cfg); err != nil {
		t.Fatalf("programs.Save ON: %v", err)
	}
	msgs, err = BuildContext(ctx, db, conv.ID, "hello", nil, nil)
	if err != nil {
		t.Fatalf("BuildContext mode ON: %v", err)
	}
	sys = msgs[0].Content
	for _, want := range []string{"SCOPE GUARD ACTIVE", "FINDINGS:", "BUG HUNTING PLATFORM MODE", "domain example.com"} {
		if !strings.Contains(sys, want) {
			t.Errorf("mode ON: system prompt tidak memuat %q", want)
		}
	}
}

// TestPrivateSessionPromptSkipsMemoryAndInstructions: sesi ephemeral
// tidak menyuntik PROJECT INSTRUCTIONS/SKILLS dan memberi catatan PRIVATE.
func TestPrivateSessionPromptSkipsMemoryAndInstructions(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	root := t.TempDir()
	writeAt(t, filepath.Join(root, "AGENTS.md"), "SCOPE: secret team rule")

	normal, _ := db.CreateConversation(ctx, "normal", "")
	priv, _ := db.CreatePrivateConversation(ctx, "private", "")

	msgs, err := BuildContextWith(ctx, db, normal.ID, "hi", nil, nil, ContextOptions{Roots: []string{root}})
	if err != nil {
		t.Fatalf("BuildContext normal: %v", err)
	}
	joined := ""
	for _, m := range msgs {
		joined += m.Content + "\n"
	}
	if !strings.Contains(joined, "PROJECT INSTRUCTIONS") || !strings.Contains(joined, "secret team rule") {
		t.Fatalf("normal session harus membawa instruksi proyek")
	}
	if strings.Contains(msgs[0].Content, "PRIVATE SESSION") {
		t.Error("normal session tidak boleh punya PRIVATE SESSION")
	}

	msgs, err = BuildContextWith(ctx, db, priv.ID, "hi", nil, nil, ContextOptions{Roots: []string{root}})
	if err != nil {
		t.Fatalf("BuildContext private: %v", err)
	}
	joined = ""
	for _, m := range msgs {
		joined += m.Content + "\n"
	}
	if !strings.Contains(msgs[0].Content, "PRIVATE SESSION") {
		t.Error("private session harus punya catatan PRIVATE SESSION")
	}
	if strings.Contains(joined, "secret team rule") {
		t.Error("private session tidak boleh menyuntik instruksi proyek (AGENTS.md)")
	}
	for _, m := range msgs[1:] {
		if strings.Contains(m.Content, "PROJECT INSTRUCTIONS") {
			t.Errorf("private session tidak boleh punya blok instruksi proyek: %q", m.Content)
		}
	}
}
