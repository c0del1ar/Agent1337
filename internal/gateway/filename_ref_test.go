package gateway

// Filename-first attachment references: model menyebut file dengan nama
// yang user pakai (mis. "flag.png"), bukan ID opak. Resolusinya tetap
// himpunan tertutup — hanya lampiran giliran ini.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/store"
)

func TestResolveSampleRefByFilename(t *testing.T) {
	g, _ := newBareGateway(t)
	ws := g.context.WorkspacePath

	bin := filepath.Join(ws, "flag.png")
	if err := os.WriteFile(bin, []byte("PNGDATA"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	att := store.Attachment{ID: "a_flag", Filename: "flag.png", Path: bin, CreatedAt: 10}

	// Nama file persis → path absolut file yang sama.
	got, err := g.resolveSampleRef(context.Background(), "flag.png", []store.Attachment{att})
	if err != nil {
		t.Fatalf("resolve by filename: %v", err)
	}
	want, _ := filepath.Abs(bin)
	if got != want {
		t.Errorf("resolve = %q, mau %q", got, want)
	}

	// att:<id> tetap sah (alias).
	got, err = g.resolveSampleRef(context.Background(), "att:a_flag", []store.Attachment{att})
	if err != nil || got != want {
		t.Errorf("resolve att: = %q, %v", got, err)
	}

	// Nama lain → ditolak dengan pesan yang menyebut nama yang dicari.
	if _, err := g.resolveSampleRef(context.Background(), "nope.bin", []store.Attachment{att}); err == nil ||
		!strings.Contains(err.Error(), "nope.bin") {
		t.Errorf("nama asing: err = %v, ingin penolakan bernama", err)
	}

	// Path sembarang tetap ditolak (himpunan tertutup).
	if _, err := g.resolveSampleRef(context.Background(), "../secrets.txt", []store.Attachment{att}); err == nil {
		t.Error("path traversal diterima")
	}
}

func TestResolveSampleRefFilenameCollisionTakesLatest(t *testing.T) {
	g, _ := newBareGateway(t)
	ws := g.context.WorkspacePath

	oldPath := filepath.Join(ws, "v1.bin")
	newPath := filepath.Join(ws, "v2.bin")
	for p, c := range map[string]string{oldPath: "OLD", newPath: "NEW"} {
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	atts := []store.Attachment{
		{ID: "a_old", Filename: "same.bin", Path: oldPath, CreatedAt: 5},
		{ID: "a_new", Filename: "same.bin", Path: newPath, CreatedAt: 9},
	}
	got, err := g.resolveSampleRef(context.Background(), "same.bin", atts)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	want, _ := filepath.Abs(newPath)
	if got != want {
		t.Errorf("collision resolve = %q, mau yang terbaru %q", got, want)
	}
}

func TestResolveSampleRefFolderRelative(t *testing.T) {
	g, _ := newBareGateway(t)
	dir := t.TempDir()

	sub := filepath.Join(dir, "chal", "src")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	main := filepath.Join(sub, "main.c")
	if err := os.WriteFile(main, []byte("int main(){}"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	folder := store.Attachment{ID: "a_chal", Filename: "chal", Path: filepath.Join(dir, "chal"), Kind: "folder", CreatedAt: 1}

	// "folder/rel-path" → file di dalam folder terdaftar.
	got, err := g.resolveSampleRef(context.Background(), "chal/src/main.c", []store.Attachment{folder})
	if err != nil {
		t.Fatalf("folder-relative: %v", err)
	}
	if got != main {
		t.Errorf("resolve = %q, mau %q", got, main)
	}

	// Traversal keluar folder ditolak.
	if _, err := g.resolveSampleRef(context.Background(), "chal/../../etc/passwd", []store.Attachment{folder}); err == nil ||
		!strings.Contains(err.Error(), "keluar dari folder") {
		t.Errorf("traversal: err = %v, ingin penolakan", err)
	}

	// Nama folder yang tidak terdaftar ditolak.
	if _, err := g.resolveSampleRef(context.Background(), "other/x.txt", []store.Attachment{folder}); err == nil ||
		!strings.Contains(err.Error(), "tidak ada lampiran") {
		t.Errorf("folder asing: err = %v, ingin penolakan", err)
	}

	// A symlink inside the attached folder must not escape the folder.
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(dir, "chal", "escape.txt")); err == nil {
		if _, err := g.resolveSampleRef(context.Background(), "chal/escape.txt", []store.Attachment{folder}); err == nil ||
			!strings.Contains(err.Error(), "keluar dari folder") {
			t.Errorf("folder symlink escape: err = %v, want keluar dari folder", err)
		}
	}
}

func TestExpandAttRefsByFilename(t *testing.T) {
	g, _ := newBareGateway(t)
	ws := g.context.WorkspacePath

	list := filepath.Join(ws, "targets.txt")
	if err := os.WriteFile(list, []byte("10.0.0.1\n10.0.0.2\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	att := store.Attachment{ID: "a_t", Filename: "targets.txt", Path: list, Kind: "targets", CreatedAt: 1}

	// Token nama file di hostlist diperluas jadi isi file.
	got, err := g.expandAttRefs(context.Background(), "", "targets.txt", []store.Attachment{att})
	if err != nil {
		t.Fatalf("expand by filename: %v", err)
	}
	if got != "10.0.0.1,10.0.0.2" {
		t.Errorf("expand = %q", got)
	}

	// Whole-token: hostname yang kebetulan mengandung nama file utuh
	// sebagai substring TIDAK boleh ikut terganti.
	got, err = g.expandAttRefs(context.Background(), "", "flag.png.evil.com, 1.2.3.4", []store.Attachment{
		{ID: "a_f", Filename: "flag.png", Path: filepath.Join(ws, "flag.png"), CreatedAt: 1},
	})
	if err != nil {
		t.Fatalf("expand substring-safe: %v", err)
	}
	if got != "flag.png.evil.com, 1.2.3.4" {
		t.Errorf("substring korup: %q", got)
	}

	// Tanpa referensi → kembali apa adanya.
	got, err = g.expandAttRefs(context.Background(), "", "1.2.3.4, example.com", []store.Attachment{att})
	if err != nil || got != "1.2.3.4, example.com" {
		t.Errorf("passthrough = %q, %v", got, err)
	}
}
