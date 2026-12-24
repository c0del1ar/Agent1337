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

func TestLinkCheckRegressionCases(t *testing.T) {
	cases := []struct {
		name         string
		doc          string
		files        []string
		wantCount    int
		wantContains string
	}{
		{
			name:      "valid relative markdown link passes",
			doc:       "[ok](target.md)\n",
			files:     []string{"target.md"},
			wantCount: 0,
		},
		{
			name:      "valid local image link passes",
			doc:       "![alt](img/pic.png)\n",
			files:     []string{"img/pic.png"},
			wantCount: 0,
		},
		{
			name:         "missing relative link fails",
			doc:          "[bad](missing.md)\n",
			wantCount:    1,
			wantContains: "broken local link: missing.md",
		},
		{
			name:         "missing image fails",
			doc:          "![bad](img/missing.png)\n",
			wantCount:    1,
			wantContains: "broken local link: img/missing.png",
		},
		{
			name:         "malformed bracket label target is reported",
			doc:          " [label]target.md \n",
			files:        []string{"target.md"},
			wantCount:    1,
			wantContains: "malformed local link (missing parentheses): [label]target.md",
		},
		{
			name:         "malformed duplicated link label shape is reported",
			doc:          "- [PHANTOM_PURPLE_V2.md]PHANTOM_PURPLE_V2.md — doc\n",
			files:        []string{"PHANTOM_PURPLE_V2.md"},
			wantCount:    1,
			wantContains: "malformed local link (missing parentheses)",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for _, rel := range tc.files {
				full := filepath.Join(root, filepath.FromSlash(rel))
				if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			docPath := filepath.Join(root, "README.md")
			if err := os.WriteFile(docPath, []byte(tc.doc), 0o644); err != nil {
				t.Fatal(err)
			}
			findings, err := checkFile(root, docPath)
			if err != nil {
				t.Fatal(err)
			}
			if len(findings) != tc.wantCount {
				t.Fatalf("got %d findings: %v", len(findings), findings)
			}
			if tc.wantContains != "" && (len(findings) == 0 || !strings.Contains(findings[0], tc.wantContains)) {
				t.Fatalf("findings %v do not contain %q", findings, tc.wantContains)
			}
		})
	}
}
