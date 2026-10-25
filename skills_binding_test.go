package main

// Round-trip Skills bindings: discover dari root workspace, toggle
// persist ke settings (agent + skill_load membaca key yang sama), dan
// hitungan pemakaian dari audit. Skill fixture ditulis ke root
// workspace test.

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"agent1337/internal/audit"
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
	if len(list) != 1 || list[0].Name != "dep-scan" || !list[0].Enabled || list[0].Source != "workspace" {
		t.Fatalf("list = %+v", list)
	}

	// Disable → settings berisi nama; agent & tool baca key yang sama.
	list, err = app.SkillsToggle("dep-scan", false)
	if err != nil {
		t.Fatalf("toggle off: %v", err)
	}
	if list[0].Enabled {
		t.Fatal("toggle off tidak nyata")
	}
	settings, _ := app.db.AllSettings(context.Background())
	disabled := skills.ParseDisabled(settings[skills.SettingDisabled])
	if !disabled["dep-scan"] {
		t.Fatalf("settings tidak berisi disabled: %v", settings[skills.SettingDisabled])
	}

	// Re-enable.
	list, err = app.SkillsToggle("dep-scan", true)
	if err != nil || !list[0].Enabled {
		t.Fatalf("toggle on: %+v err=%v", list, err)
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
	if list[0].LoadCount != 2 {
		t.Fatalf("loadCount = %d, ingin 2", list[0].LoadCount)
	}
}

func TestSkillsOpenFolderValidatesPath(t *testing.T) {
	app := newWorkspaceTestApp(t)
	skillsFixture(t, app)
	if err := app.SkillsOpenFolder("/etc/passwd"); err == nil {
		t.Error("path asing harus ditolak")
	}
	list, _ := app.SkillsList()
	if err := app.SkillsOpenFolder(list[0].Path); err != nil {
		t.Errorf("path skill sah harus diterima: %v", err)
	}
}
