package main

// Round-trip Skills bindings: discover dari root workspace, toggle
// persist ke settings (agent + skill_load membaca key yang sama), dan
// hitungan pemakaian dari audit. Skill fixture ditulis ke root
// workspace test.

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"agent1337/internal/audit"
	"agent1337/internal/gateway"
	"agent1337/internal/skills"
)

func skillsFixture(t *testing.T, app *App) {
	t.Helper()
	dir := filepath.Join(app.workspace, ".skills", "dep-scan")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "---\nname: dep-scan\ndescription: Scan dependencies for known CVEs\n---\nRun osv_query."
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSkillsListToggleRoundTrip(t *testing.T) {
	app := newWorkspaceTestApp(t)
	skillsFixture(t, app)

	list, err := app.SkillsList()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	// Workspace juga berisi skill bawaan hasil seed — cari fixture-nya.
	var fixture *SkillInfo
	for i := range list {
		if list[i].Name == "dep-scan" {
			fixture = &list[i]
		}
	}
	if fixture == nil || !fixture.Enabled || fixture.Source != "workspace" {
		t.Fatalf("fixture dep-scan salah: %+v", list)
	}

	// Disable → settings berisi nama; agent & tool baca key yang sama.
	list, err = app.SkillsToggle("dep-scan", false)
	if err != nil {
		t.Fatalf("toggle off: %v", err)
	}
	for _, sk := range list {
		if sk.Name == "dep-scan" && sk.Enabled {
			t.Fatal("toggle off tidak nyata")
		}
	}
	settings, _ := app.db.AllSettings(context.Background())
	disabled := skills.ParseDisabled(settings[skills.SettingDisabled])
	if !disabled["dep-scan"] {
		t.Fatalf("settings tidak berisi disabled: %v", settings[skills.SettingDisabled])
	}

	// Re-enable.
	list, err = app.SkillsToggle("dep-scan", true)
	if err != nil {
		t.Fatalf("toggle on: %v", err)
	}
	for _, sk := range list {
		if sk.Name == "dep-scan" && !sk.Enabled {
			t.Fatal("toggle on tidak nyata")
		}
	}

	// Nama asing ditolak.
	if _, err := app.SkillsToggle("ghost", true); err == nil {
		t.Error("skill tak dikenal harus ditolak")
	}
}

func TestSkillsLoadCountFromAudit(t *testing.T) {
	app := newWorkspaceTestApp(t)
	skillsFixture(t, app)
	// Dua pemanggilan skill_load tercatat di audit — bentuk detail
	// sama persis dengan auditArgs produksi: {"args":{"name":...}}.
	for i := 0; i < 2; i++ {
		if err := app.audit.Record(audit.EventToolInvoke, "skill_load", "", audit.Detail{
			"args": map[string]any{"name": "dep-scan"},
		}, audit.OutcomeOk); err != nil {
			t.Fatal(err)
		}
	}
	list, err := app.SkillsList()
	if err != nil {
		t.Fatal(err)
	}
	for _, sk := range list {
		if sk.Name != "dep-scan" {
			continue
		}
		if sk.LoadCount != 2 {
			t.Fatalf("loadCount = %d, ingin 2", sk.LoadCount)
		}
		return
	}
	t.Fatal("fixture dep-scan tidak ditemukan")
}

func TestSkillsOpenFolderValidatesPath(t *testing.T) {
	app := newWorkspaceTestApp(t)
	skillsFixture(t, app)
	if err := app.SkillsOpenFolder("/etc/passwd"); err == nil {
		t.Error("path asing harus ditolak")
	}
	list, _ := app.SkillsList()
	for _, sk := range list {
		if sk.Name != "dep-scan" {
			continue
		}
		if err := app.SkillsOpenFolder(sk.Path); err != nil {
			t.Errorf("path skill sah harus diterima: %v", err)
		}
		return
	}
	t.Fatal("fixture dep-scan tidak ditemukan")
}

func TestChatSkillsReturnsEnabledReferencesForTheConversation(t *testing.T) {
	app := newWorkspaceTestApp(t)
	app.gateway.SetContext(gateway.ContextProvider{
		WorkspacePath: app.workspace,
		ProjectRoot:   app.workspaceForConversation,
	})
	skillsFixture(t, app)
	conv, err := app.db.CreateConversation(app.ctx, "Notes", "")
	if err != nil {
		t.Fatal(err)
	}
	check := func(convID, name string, want bool) {
		t.Helper()
		list, err := app.ChatSkills(convID, "")
		if err != nil {
			t.Fatal(err)
		}
		if found := slices.ContainsFunc(list, func(skill ChatSkillInfo) bool { return skill.Name == name }); found != want {
			t.Fatalf("skill %q present = %t, want %t", name, found, want)
		}
	}
	check(conv.ID, "dep-scan", true)

	private, err := app.db.CreatePrivateConversation(app.ctx, "Private", "")
	if err != nil {
		t.Fatal(err)
	}
	check(private.ID, "dep-scan", false)
	if _, err := app.SkillsToggle("dep-scan", false); err != nil {
		t.Fatal(err)
	}
	check(conv.ID, "dep-scan", false)
}
