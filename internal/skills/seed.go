package skills

// Bundled hunting skills yang di-seed ke workspace saat startup —
// copy-once: berkas yang sudah ada (hasil editan user) tidak pernah
// ditimpa, jadi penyempurnaan playbook milik user bertahan lintas
// versi aplikasi.

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed bundled/*/SKILL.md
var bundledFS embed.FS

// Seed menulis skill bawaan ke <root>/.skills/ bila belum ada.
// idempoten dan mempertahankan hasil edit user.
func Seed(root string) error {
	if root == "" {
		return nil
	}
	entries, err := bundledFS.ReadDir("bundled")
	if err != nil {
		return fmt.Errorf("skills: baca bundle: %w", err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		raw, err := bundledFS.ReadFile("bundled/" + e.Name() + "/SKILL.md")
		if err != nil {
			continue
		}
		dir := filepath.Join(root, DirName, e.Name())
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("skills: seed %s: %w", e.Name(), err)
		}
		dst := filepath.Join(dir, FileName)
		if _, err := os.Stat(dst); err == nil {
			continue // sudah ada — jangan timpa editan user
		}
		if err := os.WriteFile(dst, raw, 0o644); err != nil {
			return fmt.Errorf("skills: seed %s: %w", e.Name(), err)
		}
	}
	return nil
}
