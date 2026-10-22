package gateway

// Prefiks mention "@" (picker composer): user mengetik "@flag.png" di
// chat dan model bisa menyalinnya apa adanya. Gateway melepas prefiks di
// choke point resolusi — himpunan tertutup tetap sama, tidak ada
// kemampuan baru.

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"agent1337/internal/store"
)

func TestResolveSampleRefMentionPrefix(t *testing.T) {
	g, _ := newBareGateway(t)
	ws := g.context.WorkspacePath

	bin := filepath.Join(ws, "flag.png")
	if err := os.WriteFile(bin, []byte("PNGDATA"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	att := store.Attachment{ID: "a_flag", Filename: "flag.png", Path: bin, CreatedAt: 10}

	// "@nama" menunjuk attachment yang sama dengan "nama".
	got, err := g.resolveSampleRef(context.Background(), "@flag.png", []store.Attachment{att})
	if err != nil {
		t.Fatalf("resolve @filename: %v", err)
	}
	want, _ := filepath.Abs(bin)
	if got != want {
		t.Errorf("resolve @ = %q, mau %q", got, want)
	}

	// "@att:<id>" juga diterima (model menyalin bentuk penuh).
	got, err = g.resolveSampleRef(context.Background(), "@att:a_flag", []store.Attachment{att})
	if err != nil || got != want {
		t.Errorf("resolve @att: = %q, %v", got, err)
	}

	// Nama asing tetap ditolak meski berprefiks @.
	if _, err := g.resolveSampleRef(context.Background(), "@nope.bin", []store.Attachment{att}); err == nil {
		t.Error("nama asing berprefiks @ diterima")
	}

	// "@" sendirian = referensi kosong.
	if _, err := g.resolveSampleRef(context.Background(), "@", []store.Attachment{att}); err == nil {
		t.Error("'@' sendirian diterima")
	}
}

func TestResolveSampleRefMentionFolderRelative(t *testing.T) {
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

	got, err := g.resolveSampleRef(context.Background(), "@chal/src/main.c", []store.Attachment{folder})
	if err != nil {
		t.Fatalf("mention folder-relative: %v", err)
	}
	if got != main {
		t.Errorf("resolve = %q, mau %q", got, main)
	}

	// Traversal lewat mention tetap ditolak.
	if _, err := g.resolveSampleRef(context.Background(), "@chal/../../etc/passwd", []store.Attachment{folder}); err == nil {
		t.Error("traversal lewat @ diterima")
	}
}

func TestExpandAttRefsMentionPrefix(t *testing.T) {
	g, _ := newBareGateway(t)
	ws := g.context.WorkspacePath

	list := filepath.Join(ws, "targets.txt")
	if err := os.WriteFile(list, []byte("10.0.0.1\n10.0.0.2\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	att := store.Attachment{ID: "a_t", Filename: "targets.txt", Path: list, Kind: "targets", CreatedAt: 1}

	// "@targets.txt" di hostlist → isi file (whole-token, prefiks ikut).
	got, err := g.expandAttRefs(context.Background(), "", "@targets.txt", []store.Attachment{att})
	if err != nil {
		t.Fatalf("expand @filename: %v", err)
	}
	if got != "10.0.0.1,10.0.0.2" {
		t.Errorf("expand @ = %q", got)
	}

	// Token yang cuma MENGANDUNG nama file (atau @ di tengah) tidak
	// boleh ikut terganti.
	got, err = g.expandAttRefs(context.Background(), "", "user@targets.txt.example.com, 1.2.3.4", []store.Attachment{att})
	if err != nil {
		t.Fatalf("expand substring-safe: %v", err)
	}
	if got != "user@targets.txt.example.com, 1.2.3.4" {
		t.Errorf("substring korup: %q", got)
	}
}
