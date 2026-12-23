// Package gooslint enforces Agent1337's Go filename constraint policy.
//
// Go treats *_GOOS.go, *_GOARCH.go and *_GOOS_GOARCH.go as implicit build
// constraints. That is useful for platform-specific implementation files,
// but a test file that accidentally carries such a suffix is silently
// skipped on every other OS. An explicit //go:build line does not cancel
// the implicit filename constraint — both constraints are ANDed.
//
// Policy enforced here:
//   - Non-test implementation files may use an implicit platform suffix
//     (that is the intended spelling for OS-specific implementations).
//     If they also carry //go:build, it must be at least as specific as
//     the filename suffix.
//   - Test files carrying an implicit platform suffix must declare an
//     explicit //go:build constraint that is compatible with (and not
//     broader than) the suffix, so the platform restriction is intentional.
//   - Test files with no platform suffix and an explicit //go:build are
//     allowed: neutral filename + explicit tag is the preferred spelling
//     for platform-specific tests.
//   - Ambiguous platform-like test suffixes (unix, macos, win, …) or
//     multiple platform tokens (linux_windows) are rejected: Go either
//     ignores the name or honors only the last suffix, silently changing
//     which platforms see the tests.
package gooslint

import (
	"fmt"
	"go/build/constraint"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Finding is one lint violation.
type Finding struct {
	Path    string
	Line    int
	Message string
}

func (f Finding) String() string {
	if f.Line > 0 {
		return fmt.Sprintf("%s:%d: %s", f.Path, f.Line, f.Message)
	}
	return fmt.Sprintf("%s: %s", f.Path, f.Message)
}

// Mirrors Go's internal/syslist KnownOS (Go 1.27). Keep in sync when Go
// adds a target; these are the exact tokens Go recognizes in filenames.
var knownOS = map[string]bool{
	"aix":       true,
	"android":   true,
	"darwin":    true,
	"dragonfly": true,
	"freebsd":   true,
	"hurd":      true,
	"illumos":   true,
	"ios":       true,
	"js":        true,
	"linux":     true,
	"nacl":      true,
	"netbsd":    true,
	"openbsd":   true,
	"plan9":     true,
	"solaris":   true,
	"wasip1":    true,
	"windows":   true,
	"zos":       true,
}

var knownArch = map[string]bool{
	"386":         true,
	"amd64":       true,
	"amd64p32":    true,
	"arm":         true,
	"armbe":       true,
	"arm64":       true,
	"arm64be":     true,
	"loong64":     true,
	"mips":        true,
	"mipsle":      true,
	"mips64":      true,
	"mips64le":    true,
	"mips64p32":   true,
	"mips64p32le": true,
	"ppc":         true,
	"ppc64":       true,
	"ppc64le":     true,
	"riscv":       true,
	"riscv64":     true,
	"s390":        true,
	"s390x":       true,
	"sparc":       true,
	"sparc64":     true,
	"wasm":        true,
}

// UnixOS is the set of GOOS values matched by the "unix" build tag.
var unixOS = map[string]bool{
	"aix":       true,
	"android":   true,
	"darwin":    true,
	"dragonfly": true,
	"freebsd":   true,
	"hurd":      true,
	"illumos":   true,
	"ios":       true,
	"linux":     true,
	"netbsd":    true,
	"openbsd":   true,
	"solaris":   true,
}

// ambiguousPlatformTokens look platform-specific but are not Go GOOS
// values, so Go does not enforce them in filenames.
var ambiguousPlatformTokens = map[string]bool{
	"unix":  true,
	"macos": true,
	"mac":   true,
	"win":   true,
	"posix": true,
}

type platformSuffix struct {
	has  bool
	os   string
	arch string
	// tailTokens are underscore-separated tokens after the first '_',
	// with _test.go already stripped (mirrors go/build.goodOSArchFile).
	tailTokens []string
}

func parsePlatformSuffix(stem string) platformSuffix {
	// go/build ignores everything before the first underscore; a file
	// named windows.go or alice_windows.go differs here: only the latter
	// has a recognized suffix.
	i := strings.Index(stem, "_")
	if i < 0 {
		return platformSuffix{}
	}
	tail := strings.Split(stem[i:], "_")
	if len(tail) > 0 && tail[0] == "" {
		tail = tail[1:]
	}
	out := platformSuffix{tailTokens: tail}
	n := len(tail)
	if n >= 2 && knownOS[tail[n-2]] && knownArch[tail[n-1]] {
		out.has, out.os, out.arch = true, tail[n-2], tail[n-1]
		return out
	}
	if n >= 1 && (knownOS[tail[n-1]] || knownArch[tail[n-1]]) {
		out.has = true
		if knownOS[tail[n-1]] {
			out.os = tail[n-1]
		} else {
			out.arch = tail[n-1]
		}
	}
	return out
}

// explicitConstraint returns the //go:build expression found before the
// package clause, plus its line number.
func explicitConstraint(src []byte) (constraint.Expr, int, bool, error) {
	lines := strings.Split(string(src), "\n")
	var expr constraint.Expr
	foundLine := 0
	for idx, raw := range lines {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if strings.HasPrefix(line, "package ") || strings.HasPrefix(line, "package\t") {
			break
		}
		if strings.HasPrefix(line, "//go:build") {
			if expr != nil {
				return nil, idx + 1, true, fmt.Errorf("multiple //go:build lines")
			}
			parsed, err := constraint.Parse(line)
			if err != nil {
				return nil, idx + 1, true, fmt.Errorf("invalid //go:build constraint: %w", err)
			}
			expr = parsed
			foundLine = idx + 1
		}
	}
	return expr, foundLine, expr != nil, nil
}

func goosMatchesTag(goos, tag string) bool {
	if goos == tag {
		return true
	}
	return (goos == "android" && tag == "linux") ||
		(goos == "illumos" && tag == "solaris") ||
		(goos == "ios" && tag == "darwin")
}

func suffixAllows(s platformSuffix, goos, goarch string) bool {
	if s.os != "" && !goosMatchesTag(goos, s.os) {
		return false
	}
	if s.arch != "" && s.arch != goarch {
		return false
	}
	return true
}

// evalExpr evaluates expr for a platform. Unknown custom tags are tried
// both false and true so the result is an over-approximation of the
// platforms the explicit constraint can permit (avoiding false positives
// for combinations with optional build tags while still catching genuinely
// broader OS constraints).
func evalExpr(expr constraint.Expr, goos, goarch string) bool {
	eval := func(unknown bool) bool {
		return expr.Eval(func(tag string) bool {
			if knownOS[tag] {
				return goosMatchesTag(goos, tag)
			}
			if knownArch[tag] {
				return goarch == tag
			}
			switch tag {
			case "unix":
				return unixOS[goos]
			case "gc", "cgo":
				return true
			default:
				if strings.HasPrefix(tag, "go1.") || strings.HasPrefix(tag, "goexperiment.") {
					return true
				}
				return unknown
			}
		})
	}
	return eval(false) || eval(true)
}

func lintFile(path string, src []byte) []Finding {
	name := filepath.Base(path)
	if !strings.HasSuffix(name, ".go") {
		return nil
	}
	isTest := strings.HasSuffix(name, "_test.go")
	stem := strings.TrimSuffix(name, ".go")
	if isTest {
		stem = strings.TrimSuffix(stem, "_test")
	}
	suffix := parsePlatformSuffix(stem)
	expr, tagLine, hasTag, tagErr := explicitConstraint(src)

	var out []Finding
	add := func(msg string) {
		line := 1
		if tagLine > 0 {
			line = tagLine
		}
		out = append(out, Finding{Path: filepath.ToSlash(path), Line: line, Message: msg})
	}

	if tagErr != nil {
		add(tagErr.Error())
		// Continue with other checks where possible.
		expr, hasTag = nil, false
	}

	if isTest {
		// Multiple platform tokens / ambiguous platform-like suffixes are
		// only errors on test files; implementation helper naming such as
		// privesc_linux_unix.go or hardening_windows_windows.go is allowed.
		if suffix.has {
			prior := suffix.tailTokens[:len(suffix.tailTokens)-suffixTokenCount(suffix)]
			for _, tok := range prior {
				if knownOS[tok] || knownArch[tok] || ambiguousPlatformTokens[tok] {
					add(fmt.Sprintf("test filename %q contains multiple platform tokens; Go honors only the final suffix %q, silently excluding tests on other OSes", name, suffixTokenText(suffix)))
					break
				}
			}
		}
		if !suffix.has && len(suffix.tailTokens) > 0 {
			last := suffix.tailTokens[len(suffix.tailTokens)-1]
			if ambiguousPlatformTokens[last] && !hasTag {
				add(fmt.Sprintf("test filename %q ends in %q, which is not a Go GOOS suffix and creates no implicit constraint; add an explicit //go:build tag or use a neutral filename", name, last))
			}
		}
		if suffix.has {
			if !hasTag {
				add(fmt.Sprintf("test filename %q silently restricts builds via implicit GOOS/GOARCH suffix %q without an explicit //go:build constraint; use a neutral filename with //go:build, or declare the matching constraint explicitly", name, suffixTokenText(suffix)))
				return out
			}
			if expr != nil {
				explicitAny := false
				broader := false
				for goos := range knownOS {
					for arch := range knownArch {
						if !evalExpr(expr, goos, arch) {
							continue
						}
						explicitAny = true
						if !suffixAllows(suffix, goos, arch) {
							broader = true
						}
					}
				}
				if !explicitAny {
					add(fmt.Sprintf("explicit //go:build constraint on %q excludes every platform", name))
				} else if broader {
					add(fmt.Sprintf("explicit //go:build constraint on %q is broader than implicit filename suffix %q; an explicit build tag does not cancel the implicit GOOS/GOARCH constraint", name, suffixTokenText(suffix)))
				}
			}
			return out
		}
		return out
	}

	// Implementation file: implicit suffix is legitimate. An optional
	// explicit tag must not widen the set of platforms beyond the suffix.
	if suffix.has && hasTag && expr != nil {
		explicitAny := false
		broader := false
		for goos := range knownOS {
			for arch := range knownArch {
				if !evalExpr(expr, goos, arch) {
					continue
				}
				explicitAny = true
				if !suffixAllows(suffix, goos, arch) {
					broader = true
				}
			}
		}
		if !explicitAny {
			add(fmt.Sprintf("explicit //go:build constraint on %q excludes every platform", name))
		} else if broader {
			add(fmt.Sprintf("explicit //go:build constraint on %q is broader than implicit filename suffix %q; an explicit build tag does not cancel the implicit GOOS/GOARCH constraint", name, suffixTokenText(suffix)))
		}
	}
	return out
}

func suffixTokenCount(s platformSuffix) int {
	if s.os != "" && s.arch != "" {
		return 2
	}
	if s.os != "" || s.arch != "" {
		return 1
	}
	return 0
}

func suffixTokenText(s platformSuffix) string {
	switch {
	case s.os != "" && s.arch != "":
		return s.os + "_" + s.arch
	case s.os != "":
		return s.os
	case s.arch != "":
		return s.arch
	default:
		return ""
	}
}

// Lint scans root (a repository directory, or a single file) and returns
// deterministic, sorted findings. Directories Go tooling ignores
// (testdata, vendor, node_modules, hidden/underscore dirs) are skipped.
func Lint(root string) ([]Finding, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		src, err := os.ReadFile(root)
		if err != nil {
			return nil, err
		}
		return lintFile(root, src), nil
	}

	var findings []Finding
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if path == root {
				return nil
			}
			name := d.Name()
			if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") ||
				name == "testdata" || name == "vendor" || name == "node_modules" ||
				name == "frontend" || name == "build" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		findings = append(findings, lintFile(path, src)...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].Path != findings[j].Path {
			return findings[i].Path < findings[j].Path
		}
		if findings[i].Line != findings[j].Line {
			return findings[i].Line < findings[j].Line
		}
		return findings[i].Message < findings[j].Message
	})
	return findings, nil
}
