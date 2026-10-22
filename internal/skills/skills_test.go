package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFile membuat berkas beserta foldernya.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func TestDiscoverFolderAndFlatLayouts(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, DirName, "web-audit", FileName),
		"---\nname: web-audit\ndescription: Audit a web app end to end\n---\n\nStep 1.\n")
	writeFile(t, filepath.Join(root, DirName, "report.md"),
		"---\ndescription: Client report format\n---\n\nUse the template.\n")
	// Berkas yang bukan markdown dan folder tanpa SKILL.md dilewati.
	writeFile(t, filepath.Join(root, DirName, "notes.txt"), "ignore me")
	writeFile(t, filepath.Join(root, DirName, "broken", "other.md"), "x")

	got := Discover([]string{root})
	if len(got) != 2 {
		t.Fatalf("skill = %d (%+v), ingin 2", len(got), got)
	}
	if got[0].Name != "report" || got[1].Name != "web-audit" {
		t.Fatalf("urutan nama = %s,%s", got[0].Name, got[1].Name)
	}
	if got[1].Description != "Audit a web app end to end" {
		t.Errorf("deskripsi = %q", got[1].Description)
	}
	if got[0].Description != "Client report format" {
		t.Errorf("deskripsi flat = %q", got[0].Description)
	}
}

func TestDiscoverLaterRootOverrides(t *testing.T) {
	project := t.TempDir()
	base := t.TempDir()
	writeFile(t, filepath.Join(base, DirName, "audit.md"),
		"---\ndescription: generic playbook\n---\n\nGENERIC\n")
	writeFile(t, filepath.Join(project, DirName, "audit.md"),
		"---\ndescription: client-specific playbook\n---\n\nCLIENT\n")

	got := Discover([]string{project, base})
	if len(got) != 1 {
		t.Fatalf("skill = %+v, ingin 1 (nama sama ditimpa)", got)
	}
	if got[0].Description != "client-specific playbook" {
		t.Fatalf("root pertama (proyek) harus menang: %q", got[0].Description)
	}
	if got[0].Dir != project {
		t.Fatalf("Dir = %q, ingin %q", got[0].Dir, project)
	}
}

func TestLoadBodyAndFallbacks(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, DirName, "triage", FileName),
		"---\nName: Triage\ndescription: First pass\n---\n# Heading\n\nBody line.\n")

	s, body, err := Load([]string{root}, "Triage")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if s.Name != "triage" {
		t.Errorf("nama dinormalkan = %q", s.Name)
	}
	if body != "# Heading\n\nBody line." {
		t.Errorf("body = %q (frontmatter harus dibuang)", body)
	}
	if s.Description != "First pass" {
		t.Errorf("deskripsi = %q", s.Description)
	}

	// Tanpa frontmatter: nama dari berkas, deskripsi dari baris pertama.
	writeFile(t, filepath.Join(root, DirName, "plain.md"), "\n# Plain skill\n\ntext\n")
	s, body, err = Load([]string{root}, "plain")
	if err != nil {
		t.Fatalf("Load plain: %v", err)
	}
	if s.Description != "Plain skill" {
		t.Errorf("deskripsi fallback = %q", s.Description)
	}
	if !strings.Contains(body, "text") {
		t.Errorf("body = %q", body)
	}
}

func TestLoadErrors(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, DirName, "empty.md"), "---\nname: empty\n---\n\n")
	writeFile(t, filepath.Join(root, DirName, "ok.md"), "content")

	if _, _, err := Load([]string{root}, "nope"); err == nil || !strings.Contains(err.Error(), "tersedia: empty, ok") {
		t.Errorf("err = %v, ingin daftar nama tersedia", err)
	}
	if _, _, err := Load([]string{root}, "empty"); err == nil {
		t.Error("skill tanpa isi harus error")
	}
	if _, _, err := Load([]string{root}, ""); err == nil {
		t.Error("nama kosong harus error")
	}
	if _, _, err := Load([]string{root}, "../etc/passwd"); err == nil {
		t.Error("nama dengan path harus ditolak")
	}
	if _, _, err := Load(nil, "ok"); err == nil || !strings.Contains(err.Error(), "belum ada skill") {
		t.Errorf("tanpa root: err = %v", err)
	}
}

func TestLoadTruncatesLongBody(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, DirName, "big.md"), strings.Repeat("a", BodyMax+100))
	_, body, err := Load([]string{root}, "big")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !strings.Contains(body, "skill truncated") {
		t.Fatalf("body tidak dipotong (len=%d)", len(body))
	}
}

func TestIndex(t *testing.T) {
	if got := Index(nil); got != "" {
		t.Fatalf("index kosong = %q", got)
	}
	got := Index([]Skill{
		{Name: "audit", Description: "Audit a web app"},
		{Name: "report"},
	})
	if !strings.HasPrefix(got, "SKILLS (") {
		t.Fatalf("index = %q", got)
	}
	if !strings.Contains(got, "- audit: Audit a web app") {
		t.Errorf("index kehilangan deskripsi: %q", got)
	}
	if !strings.Contains(got, "- report") {
		t.Errorf("skill tanpa deskripsi harus tetap tampil: %q", got)
	}
	if strings.HasSuffix(got, "\n") {
		t.Error("index tidak boleh berakhir newline ganda")
	}
}

func TestSplitFrontmatter(t *testing.T) {
	meta, body := splitFrontmatter("---\ndescription: one\n  continued\ntags: a, b\n---\nbody\n")
	if meta["description"] != "one continued" {
		t.Errorf("baris lanjutan = %q", meta["description"])
	}
	if meta["tags"] != "a, b" {
		t.Errorf("tags = %q", meta["tags"])
	}
	if body != "body\n" {
		t.Errorf("body = %q", body)
	}

	// Tanpa frontmatter, teks utuh.
	meta, body = splitFrontmatter("just text")
	if len(meta) != 0 || body != "just text" {
		t.Errorf("tanpa frontmatter: %v / %q", meta, body)
	}
	// Frontmatter tidak ditutup: jangan telan isi.
	_, body = splitFrontmatter("---\nname: x\nno end")
	if !strings.Contains(body, "no end") {
		t.Errorf("body = %q", body)
	}
}
