package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

func skillRoot(t *testing.T, name, content string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, ".skills")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	return root
}

// TestSkillLoadReturnsBody: isi skill dikembalikan sebagai JSON (nama,
// deskripsi, content) tanpa path filesystem.
func TestSkillLoadReturnsBody(t *testing.T) {
	root := skillRoot(t, "web-audit.md", "---\ndescription: Audit a web app\n---\n\nSTEP ONE\nSTEP TWO\n")
	tool := SkillLoad()
	out, err := tool.Run(context.Background(), registry.Input{
		Params: map[string]any{"name": "web-audit"},
		Extra:  map[string]any{"skill_roots": []string{root}},
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Status != "ok" {
		t.Fatalf("status = %q", out.Summary.Status)
	}
	if len(out.Summary.Notes) != 1 {
		t.Fatalf("notes = %v", out.Summary.Notes)
	}
	var payload struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Content     string `json:"content"`
		Path        string `json:"path"`
	}
	if err := json.Unmarshal([]byte(out.Summary.Notes[0]), &payload); err != nil {
		t.Fatalf("notes bukan JSON: %v (%q)", err, out.Summary.Notes[0])
	}
	if payload.Name != "web-audit" || payload.Description != "Audit a web app" {
		t.Errorf("payload = %+v", payload)
	}
	if payload.Content != "STEP ONE\nSTEP TWO" {
		t.Errorf("content = %q", payload.Content)
	}
	if payload.Path != "" {
		t.Error("path filesystem tidak boleh dikirim ke model")
	}
	if out.Summary.Counters["chars"] <= 0 {
		t.Errorf("counter chars = %v", out.Summary.Counters)
	}
}

func TestSkillLoadErrors(t *testing.T) {
	root := skillRoot(t, "ok.md", "body")

	cases := []struct {
		name  string
		param map[string]any
		extra map[string]any
		want  string
	}{
		{"nama kosong", map[string]any{"name": "  "}, map[string]any{"skill_roots": []string{root}}, "name wajib"},
		{"tanpa root", map[string]any{"name": "ok"}, nil, "tidak ada workspace"},
		{"tidak dikenal", map[string]any{"name": "missing"}, map[string]any{"skill_roots": []string{root}}, "tidak ditemukan"},
		{"path traversal", map[string]any{"name": "../../etc/passwd"}, map[string]any{"skill_roots": []string{root}}, "tidak valid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := SkillLoad().Run(context.Background(), registry.Input{
				Params: tc.param, Extra: tc.extra,
			}, nopEmitter{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, ingin memuat %q", err, tc.want)
			}
		})
	}
}

func TestSkillLoadManifest(t *testing.T) {
	tool := SkillLoad()
	if tool.Name != "skill_load" || tool.Kind != registry.KindUtility || tool.RiskLevel != registry.RiskInfo {
		t.Fatalf("manifest = %+v", tool)
	}
	if len(tool.Params) != 1 || tool.Params[0].Name != "name" || !tool.Params[0].Required {
		t.Fatalf("params = %+v", tool.Params)
	}
}
