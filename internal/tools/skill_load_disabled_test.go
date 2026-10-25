package tools

// Guard opt-in/out: skill dinonaktifkan tidak pernah dimuat skill_load.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

func TestSkillLoadRefusesDisabled(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, ".skills", "my-playbook")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "---\nname: my-playbook\ndescription: test skill\n---\nDo the thing."
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	run := func(extra map[string]any) error {
		_, err := SkillLoad().Run(context.Background(), registry.Input{
			Params: map[string]any{"name": "my-playbook"},
			Extra: map[string]any{
				"skill_roots":     []string{dir},
				"skills_disabled": extra["skills_disabled"],
			},
		}, rowCollector{nil})
		return err
	}

	// Aktif: muat normal.
	if err := run(map[string]any{"skills_disabled": map[string]bool{}}); err != nil {
		t.Fatalf("skill aktif harus termuat: %v", err)
	}
	// Nonaktif: ditolak dengan pesan yang menunjuk Settings.
	err := run(map[string]any{"skills_disabled": map[string]bool{"my-playbook": true}})
	if err == nil || !strings.Contains(err.Error(), "Settings") {
		t.Fatalf("skill nonaktif harus ditolak: %v", err)
	}
}
