// Command doccheck verifies local relative Markdown and image links in the
// repository without network access. Run from the repository root:
//
//	go run ./cmd/doccheck .
//
// It handles the repository's supported inline and reference-style link
// patterns, plus a guard for malformed bracket-label targets such as
// [label]target.md; it is not a full CommonMark parser.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// inlineLinkRe matches inline Markdown links and images:
//
//	[text](target)
//	[text](target "title")
//	![alt](target)
var inlineLinkRe = regexp.MustCompile(`!?\[([^\]]*)\]\(\s*([^)\s]+)(?:\s+"[^"]*")?\s*\)`)

// refDefRe matches reference-style link definitions:
//
//	[id]: target "optional title"
var refDefRe = regexp.MustCompile(`^\s*\[[^\]]+\]:\s*(\S+)`)

// inlineCodeRe matches single-line inline code spans so link-like examples in
// backticks are not treated as links.
var inlineCodeRe = regexp.MustCompile("`[^`\\n]*`")

// malformedLinkRe detects a bracket label immediately followed by a local
// path-like target without the required "(...)" wrapper, for example
// "[label]target.md". This is a targeted guard, not CommonMark validation.
var malformedLinkRe = regexp.MustCompile(`\[[^\]\n]+\][A-Za-z0-9._~/%#?&=-]+\.(?:md|markdown|png|jpe?g|gif|webp|svg|pdf)(?:[?#][^\s)]*)?`)

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	findings, err := check(root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "doccheck: %v\n", err)
		os.Exit(2)
	}
	for _, f := range findings {
		fmt.Fprintln(os.Stderr, f)
	}
	if len(findings) > 0 {
		os.Exit(1)
	}
}

// check walks root for Markdown files and returns broken local link
// findings. External URLs and fragment-only links are ignored.
func check(root string) ([]string, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	var files []string
	err = filepath.WalkDir(absRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != absRoot && strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			if name == "node_modules" || name == "dist" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(path), ".md") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk %s: %w", root, err)
	}
	sort.Strings(files)
	var findings []string
	for _, file := range files {
		broken, err := checkFile(absRoot, file)
		if err != nil {
			return nil, err
		}
		findings = append(findings, broken...)
	}
	return findings, nil
}

// checkFile checks one Markdown file's local relative links and images.
func checkFile(root, file string) ([]string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", file, err)
	}
	rel, err := filepath.Rel(root, file)
	if err != nil {
		rel = file
	}
	rel = filepath.ToSlash(rel)
	lines := strings.Split(string(data), "\n")
	var broken []string
	inFence := false
	fenceMarker := ""
	for i, raw := range lines {
		lineNo := i + 1
		trimmed := strings.TrimSpace(raw)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			marker := trimmed[:3]
			if !inFence {
				inFence = true
				fenceMarker = marker
			} else if marker == fenceMarker {
				inFence = false
				fenceMarker = ""
			}
			continue
		}
		if inFence {
			continue
		}
		line := inlineCodeRe.ReplaceAllString(raw, "")
		for _, m := range malformedLinkRe.FindAllString(line, -1) {
			broken = append(broken, fmt.Sprintf("%s:%d: malformed local link (missing parentheses): %s", rel, lineNo, m))
		}
		var targets []string
		for _, m := range inlineLinkRe.FindAllStringSubmatch(line, -1) {
			targets = append(targets, m[2])
		}
		if m := refDefRe.FindStringSubmatch(line); len(m) > 1 {
			targets = append(targets, m[1])
		}
		for _, target := range targets {
			target = strings.TrimSpace(target)
			target = strings.Trim(target, "<>")
			if skipTarget(target) {
				continue
			}
			target = stripQueryAndFragment(target)
			if target == "" {
				continue
			}
			if decoded, err := urlPathUnescape(target); err == nil {
				target = decoded
			}
			resolved := filepath.Clean(filepath.Join(filepath.Dir(file), filepath.FromSlash(target)))
			if _, err := os.Stat(resolved); err != nil {
				broken = append(broken, fmt.Sprintf("%s:%d: broken local link: %s", rel, lineNo, target))
			}
		}
	}
	return broken, nil
}

// skipTarget reports whether a link target is external, in-page, or otherwise
// outside the local-relative-link contract.
func skipTarget(target string) bool {
	if target == "" || strings.HasPrefix(target, "#") {
		return true
	}
	lower := strings.ToLower(target)
	for _, prefix := range []string{
		"http://", "https://", "mailto:", "tel:", "data:", "javascript:",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	if strings.HasPrefix(target, "/") {
		return true
	}
	return false
}

func stripQueryAndFragment(target string) string {
	if i := strings.IndexAny(target, "?#"); i >= 0 {
		return target[:i]
	}
	return target
}

// urlPathUnescape decodes %20-style escapes without importing net/url's query
// semantics (a local path must not turn '+' into a space).
func urlPathUnescape(s string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			b.WriteByte(s[i])
			continue
		}
		if i+2 >= len(s) {
			return "", fmt.Errorf("truncated escape")
		}
		hi, ok1 := unhex(s[i+1])
		lo, ok2 := unhex(s[i+2])
		if !ok1 || !ok2 {
			return "", fmt.Errorf("invalid escape")
		}
		b.WriteByte(hi<<4 | lo)
		i += 2
	}
	return b.String(), nil
}

func unhex(c byte) (byte, bool) {
	switch {
	case '0' <= c && c <= '9':
		return c - '0', true
	case 'a' <= c && c <= 'f':
		return c - 'a' + 10, true
	case 'A' <= c && c <= 'F':
		return c - 'A' + 10, true
	default:
		return 0, false
	}
}
