package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckFileLinks(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "docs", "img"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "img", "shot.png"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	doc := "# Test\n\n" +
		"![ok](img/shot.png)\n" +
		"[external](https://example.com/missing.md)\n" +
		"[anchor](#section)\n" +
		"`[ignored](missing-inline-code.md)`\n" +
		"```md\n" +
		"[ignored](missing-fenced.md)\n" +
		"```\n" +
		"[broken](missing.md)\n" +
		"![broken image](img/missing.png)\n"
	path := filepath.Join(root, "docs", "README.md")
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	broken, err := checkFile(root, path)
	if err != nil {
		t.Fatal(err)
	}
	if len(broken) != 2 {
		t.Fatalf("got %d findings: %v", len(broken), broken)
	}
	if !strings.Contains(broken[0], "missing.md") || !strings.Contains(broken[1], "img/missing.png") {
		t.Fatalf("unexpected findings: %v", broken)
	}
}

func TestCheckFindsBrokenLocalLink(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("[ok](other.md)\n[bad](nope.md)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "other.md"), []byte("# Other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	findings, err := check(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || !strings.Contains(findings[0], "nope.md") {
		t.Fatalf("unexpected findings: %v", findings)
	}
}
