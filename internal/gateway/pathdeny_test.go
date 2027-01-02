package gateway

// Path deny list (paths.deny): kebijakan user di atas SEMUA mode otonomi —
// tool file tidak pernah bisa resolve path di bawah prefix yang dilarang,
// dan tool traversal (grep/list) tidak boleh membocorkannya dari root yang
// diizinkan.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"agent1337/internal/registry"
	"agent1337/internal/store"
	"agent1337/internal/tools"
)

// settingJSON meng-encode nilai setting dengan benar. Konkatenasi manual
// `"`+path+`"` menghasilkan JSON tidak sah di Windows (backslash: \U
// adalah escape ilegal), unquote gagal, dan deny list tampak tidak
// berfungsi padahal implementasinya benar.
func settingJSON(t *testing.T, v string) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestParseAndMatchPathDeny(t *testing.T) {
	home, _ := os.UserHomeDir()
	dir := t.TempDir()

	pats := ParsePathDenyPatterns("~/private\n" + filepath.Join(dir, "vault") + "\n# komentar\n\n")
	if len(pats) != 2 {
		t.Fatalf("pola = %v, ingin 2 (~/private + vault)", pats)
	}
	if home != "" && !strings.HasPrefix(pats[0], home) {
		t.Errorf("ekspansi ~ = %q, ingin di bawah home %q", pats[0], home)
	}

	g, db := newBareGateway(t)
	if err := db.SetSetting(context.Background(), SettingPathDeny, settingJSON(t, filepath.Join(dir, "vault"))); err != nil {
		t.Fatal(err)
	}
	if reason := DeniedPath(context.Background(), db, filepath.Join(dir, "vault", "key.pem")); reason == "" {
		t.Error("path di bawah prefix terlarang tidak terdeteksi")
	}
	if reason := DeniedPath(context.Background(), db, filepath.Join(dir, "work", "note.txt")); reason != "" {
		t.Errorf("path luar = %q, ingin bebas", reason)
	}
	_ = g
}

func TestPathDenyMatchesAliasAndResolvedPrefix(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	realDir := filepath.Join(root, "real")
	alias := filepath.Join(root, "alias")
	if err := os.MkdirAll(filepath.Join(realDir, "private"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realDir, alias); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("directory symlink unavailable: %v", err)
		}
		t.Fatal(err)
	}
	_, db := newBareGateway(t)
	ctx := t.Context()
	prefixes := traversalDenyPrefixes(filepath.Join(alias, "private"))
	for _, base := range []string{realDir, alias} {
		if !slices.Contains(prefixes, filepath.Join(base, "private")) {
			t.Fatalf("missing traversal prefix for %q in %v", base, prefixes)
		}
	}
	for _, pair := range [][2]string{{alias, realDir}, {realDir, alias}} {
		rule := filepath.Join(pair[0], "private")
		if err := db.SetSetting(ctx, SettingPathDeny, settingJSON(t, rule)); err != nil {
			t.Fatal(err)
		}
		for _, suffix := range []string{"private", "private/new/file.md"} {
			if reason := DeniedPath(ctx, db, filepath.Join(pair[1], suffix)); reason == "" {
				t.Errorf("rule %q missed %q via %q", rule, suffix, pair[1])
			}
		}
		if reason := DeniedPath(ctx, db, filepath.Join(pair[1], "private-copy")); reason != "" {
			t.Errorf("sibling incorrectly denied: %s", reason)
		}
	}
}

func TestPathDenyBlocksFileToolsInFullMode(t *testing.T) {
	registerFSHarnessTools()
	registry.Register(tools.GrepFiles())
	g, db := newBareGateway(t)
	ctx := context.Background()

	// Folder kerja + folder terlarang di bawahnya.
	work := filepath.Join(t.TempDir(), "chal")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	secretDir := filepath.Join(work, "secrets")
	if err := os.MkdirAll(secretDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(secretDir, "key.pem"), []byte("PRIVATE"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "readme.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	folder := store.Attachment{ID: "a_chal", Filename: "chal", Path: work, Kind: "folder", CreatedAt: 1}

	// Kebijakan: secrets/ dilarang.
	if err := db.SetSetting(ctx, SettingPathDeny, settingJSON(t, secretDir)); err != nil {
		t.Fatal(err)
	}

	// FULL ACCESS pun tetap ditolak — deny list tidak bisa dilewati mode.
	if err := db.SetSetting(ctx, "agent.mode", `"full"`); err != nil {
		t.Fatal(err)
	}
	res := g.Execute(ctx, "read_file", map[string]any{
		"file": "chal/secrets/key.pem",
	}, "", []store.Attachment{folder})
	if res.Status != "rejected" || !strings.Contains(res.Error, "dilarang kebijakan deny list") {
		t.Errorf("full mode: status = %s (%s), ingin ditolak deny list", res.Status, res.Error)
	}

	res = g.Execute(ctx, "edit_file", map[string]any{
		"file": "chal/secrets/key.pem", "old_string": "P", "new_string": "Q",
	}, "", []store.Attachment{folder})
	if res.Status != "rejected" {
		t.Errorf("edit pada path terlarang: status = %s, ingin ditolak", res.Status)
	}

	// Path bebas tetap jalan di full mode.
	res = g.Execute(ctx, "read_file", map[string]any{
		"file": "chal/readme.txt",
	}, "", []store.Attachment{folder})
	if res.Status != "ok" {
		t.Errorf("path bebas di full mode: status = %s (%s), ingin ok", res.Status, res.Error)
	}

	// grep_files dari root yang diizinkan TIDAK boleh bocor ke subtree
	// terlarang: secrets/hint.txt berisi "hello" juga, tapi hanya
	// readme.txt yang boleh dilaporkan.
	if err := os.WriteFile(filepath.Join(secretDir, "hint.txt"), []byte("hello secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res = g.Execute(ctx, "grep_files", map[string]any{
		"root": "chal", "pattern": "hello",
	}, "", []store.Attachment{folder})
	if res.Status != "ok" {
		t.Fatalf("grep path bebas: status = %s (%s), ingin ok", res.Status, res.Error)
	}
	if n := res.Summary.Counters["files_with_match"]; n != 1 {
		t.Errorf("files_with_match = %d, ingin 1 (secrets harus terlewati)", n)
	}

	// list_files juga tidak melaporkan entri di bawah prefix terlarang:
	// hanya readme.txt tersisa (key.pem/hint.txt di secrets terlewati).
	res = g.Execute(ctx, "list_files", map[string]any{"root": "chal"}, "", []store.Attachment{folder})
	if res.Status != "ok" {
		t.Fatalf("list_files: status = %s (%s)", res.Status, res.Error)
	}
	if n := res.Summary.Counters["files"]; n != 1 {
		t.Errorf("list files = %d, ingin 1 (secrets harus terlewati)", n)
	}
}
