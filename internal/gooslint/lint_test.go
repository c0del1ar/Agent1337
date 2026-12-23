package gooslint

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestLintFixtures(t *testing.T) {
	root := filepath.Join("testdata", "cases")
	findings, err := Lint(root)
	if err != nil {
		t.Fatalf("Lint: %v", err)
	}
	byPath := map[string][]string{}
	for _, f := range findings {
		byPath[filepath.ToSlash(f.Path)] = append(byPath[filepath.ToSlash(f.Path)], f.Message)
	}
	cases := []struct {
		name        string
		path        string
		wantFinding bool
		contains    string
	}{
		{
			name:        "test file accidentally named with platform suffix",
			path:        "testdata/cases/accidental_suffix/feature_windows_test.go",
			wantFinding: true,
			contains:    "without an explicit //go:build",
		},
		{
			name:        "shared test improperly constrained by suffix",
			path:        "testdata/cases/improperly_constrained_shared/shared_linux_test.go",
			wantFinding: true,
			contains:    "broader than implicit filename suffix",
		},
		{
			name:        "multiple platform tokens silently exclude one OS",
			path:        "testdata/cases/invalid_multi_platform/feature_linux_windows_test.go",
			wantFinding: true,
			contains:    "multiple platform tokens",
		},
		{
			name:        "neutral test with explicit platform build tag",
			path:        "testdata/cases/valid_platform_test/feature_test.go",
			wantFinding: false,
		},
		{
			name:        "legitimate platform implementation file",
			path:        "testdata/cases/valid_platform_impl/feature_windows.go",
			wantFinding: false,
		},
		{
			name:        "explicit tag matching suffix",
			path:        "testdata/cases/valid_tagged_suffix/feature_linux_test.go",
			wantFinding: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msgs := byPath[filepath.ToSlash(tc.path)]
			if tc.wantFinding && len(msgs) == 0 {
				t.Fatalf("expected finding for %s, got none (all=%v)", tc.path, byPath)
			}
			if !tc.wantFinding && len(msgs) != 0 {
				t.Fatalf("unexpected finding for %s: %v", tc.path, msgs)
			}
			if tc.contains != "" && !strings.Contains(strings.Join(msgs, "; "), tc.contains) {
				t.Fatalf("finding for %s = %v, want substring %q", tc.path, msgs, tc.contains)
			}
		})
	}
}

func TestRepositoryPassesLint(t *testing.T) {
	findings, err := Lint(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("Lint repo: %v", err)
	}
	if len(findings) > 0 {
		for _, f := range findings {
			t.Error(f.String())
		}
	}
}
