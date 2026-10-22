package agent

// Path yang diketik user di chat ikut diperkenalkan ke model sebagai
// referensi yang sudah sah — tanpa ini model cenderung menolak dengan
// "path lokal tidak bisa dijangkau" dan meminta user melampirkan file.
// Sumbernya HANYA teks pesan user, bukan output tool.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildContextAnnouncesUserTypedPath(t *testing.T) {
	_, db, _ := newCompactionRuntime(t, "")
	ctx := context.Background()
	conv, _ := db.CreateConversation(ctx, "paths", "")

	dir := t.TempDir()
	file := filepath.Join(dir, "vuln.txt")
	if err := os.WriteFile(file, []byte("10.0.0.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	msgs, err := BuildContext(ctx, db, conv.ID,
		"hey, can u find 10 laravel sites from '"+file+"'?", nil, nil)
	if err != nil {
		t.Fatalf("BuildContext: %v", err)
	}
	last := msgs[len(msgs)-1]
	if !strings.Contains(last.Content, "already authorized for your file tools") {
		t.Fatalf("konteks tidak menyebut otorisasi path: %s", last.Content)
	}
	if !strings.Contains(last.Content, file) {
		t.Errorf("path yang diketik user tidak muncul di konteks: %s", last.Content)
	}
}

func TestBuildContextDoesNotAnnounceGhostPath(t *testing.T) {
	_, db, _ := newCompactionRuntime(t, "")
	ctx := context.Background()
	conv, _ := db.CreateConversation(ctx, "paths", "")

	ghost := filepath.Join(t.TempDir(), "missing.txt")
	msgs, err := BuildContext(ctx, db, conv.ID, "baca "+ghost, nil, nil)
	if err != nil {
		t.Fatalf("BuildContext: %v", err)
	}
	if strings.Contains(msgs[len(msgs)-1].Content, "already authorized") {
		t.Error("path yang tidak ada di disk diumumkan sebagai otorisasi")
	}
}
