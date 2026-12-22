package main

// Mention picker binding: himpunan kandidat = himpunan tertutup
// attachment percakapan (yang sama di-resolve gateway) + ekspansi folder
// satu level per panggilan. Deny list difilter di sini supaya picker
// tidak pernah menawarkan path yang akan ditolak saat giliran berjalan.

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"agent1337/internal/gateway"
	"agent1337/internal/store"
)

func TestConversationMentionsTopLevel(t *testing.T) {
	app := newWorkspaceTestApp(t)
	ctx := context.Background()

	conv, err := app.ConversationCreate("")
	if err != nil {
		t.Fatalf("ConversationCreate: %v", err)
	}

	// Dua attachment: satu file biasa, satu folder dengan isi.
	wsDir := t.TempDir()
	filePath := filepath.Join(wsDir, "targets.txt")
	if err := os.WriteFile(filePath, []byte("10.0.0.1\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	chalDir := filepath.Join(wsDir, "chal")
	if err := os.MkdirAll(filepath.Join(chalDir, "src"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(chalDir, "README.md"), []byte("# chal\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	atts := []store.Attachment{
		{ID: "a_file", Filename: "targets.txt", Path: filePath, Kind: "targets", CreatedAt: 1},
		{ID: "a_chal", Filename: "chal", Path: chalDir, Kind: "folder", CreatedAt: 2},
	}
	for _, a := range atts {
		if err := app.db.InsertAttachment(ctx, a); err != nil {
			t.Fatalf("InsertAttachment: %v", err)
		}
	}
	// Pesan user merujuk kedua attachment — inilah yang membuatnya
	// masuk himpunan percakapan.
	if err := app.db.InsertMessage(ctx, store.Message{
		ConversationID: conv.ID, Role: "user", Content: "pakai lampiran ini",
		Attachments: []string{"a_file", "a_chal"},
	}); err != nil {
		t.Fatalf("InsertMessage: %v", err)
	}

	got, err := app.ConversationMentions(conv.ID, "", nil)
	if err != nil {
		t.Fatalf("ConversationMentions: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("mentions = %+v, ingin 2 entri", got)
	}
	// Folder dulu (urut), lalu file.
	if got[0].Ref != "chal" || !got[0].Dir || got[0].Kind != "folder" {
		t.Errorf("entri[0] = %+v, ingin folder chal", got[0])
	}
	if got[1].Ref != "targets.txt" || got[1].Dir || got[1].Kind != "targets" {
		t.Errorf("entri[1] = %+v, ingin targets.txt", got[1])
	}

	// Percakapan tanpa attachment → daftar kosong, bukan error.
	other, err := app.ConversationCreate("")
	if err != nil {
		t.Fatalf("ConversationCreate kedua: %v", err)
	}
	empty, err := app.ConversationMentions(other.ID, "", nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("mentions percakapan kosong = %+v/%v", empty, err)
	}
}

func TestConversationMentionsStagedAttachments(t *testing.T) {
	app := newWorkspaceTestApp(t)
	ctx := context.Background()

	conv, err := app.ConversationCreate("")
	if err != nil {
		t.Fatalf("ConversationCreate: %v", err)
	}

	// Attachment staged (dipegang composer, belum pernah terkirim) tetap
	// muncul — himpunan yang sama dengan giliran yang akan dikirim.
	dir := t.TempDir()
	filePath := filepath.Join(dir, "staged.bin")
	if err := os.WriteFile(filePath, []byte("X"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := app.db.InsertAttachment(ctx, store.Attachment{
		ID: "a_staged", Filename: "staged.bin", Path: filePath, Kind: "sample", CreatedAt: 1,
	}); err != nil {
		t.Fatalf("InsertAttachment: %v", err)
	}

	got, err := app.ConversationMentions(conv.ID, "", []string{"a_staged"})
	if err != nil {
		t.Fatalf("staged: %v", err)
	}
	if len(got) != 1 || got[0].Ref != "staged.bin" {
		t.Fatalf("staged = %+v, ingin staged.bin", got)
	}

	// Tanpa staged (giliran belum dipegang) → tidak ada.
	none, err := app.ConversationMentions(conv.ID, "", nil)
	if err != nil || len(none) != 0 {
		t.Fatalf("tanpa staged = %+v/%v", none, err)
	}
}

func TestConversationMentionsFolderExpansion(t *testing.T) {
	app := newWorkspaceTestApp(t)
	ctx := context.Background()

	conv, err := app.ConversationCreate("")
	if err != nil {
		t.Fatalf("ConversationCreate: %v", err)
	}
	chalDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(chalDir, "src"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(chalDir, "README.md"), []byte("# chal\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.WriteFile(filepath.Join(chalDir, "src", "main.c"), []byte("int main(){}\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	folder := store.Attachment{ID: "a_chal", Filename: "chal", Path: chalDir, Kind: "folder", CreatedAt: 1}
	if err := app.db.InsertAttachment(ctx, folder); err != nil {
		t.Fatalf("InsertAttachment: %v", err)
	}
	if err := app.db.InsertMessage(ctx, store.Message{
		ConversationID: conv.ID, Role: "user", Content: "chal", Attachments: []string{"a_chal"},
	}); err != nil {
		t.Fatalf("InsertMessage: %v", err)
	}

	// Level 1: isi folder langsung.
	got, err := app.ConversationMentions(conv.ID, "chal", nil)
	if err != nil {
		t.Fatalf("level 1: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("level 1 = %+v, ingin 2 entri", got)
	}
	if got[0].Ref != "chal/src" || !got[0].Dir {
		t.Errorf("entri[0] = %+v, ingin folder chal/src", got[0])
	}
	if got[1].Ref != "chal/README.md" || got[1].Dir {
		t.Errorf("entri[1] = %+v, ingin file chal/README.md", got[1])
	}

	// Level 2: isi subfolder (lazy).
	sub, err := app.ConversationMentions(conv.ID, "chal/src", nil)
	if err != nil {
		t.Fatalf("level 2: %v", err)
	}
	if len(sub) != 1 || sub[0].Ref != "chal/src/main.c" || sub[0].Dir {
		t.Fatalf("level 2 = %+v, ingin chal/src/main.c", sub)
	}

	// Ref file (bukan folder) ditolak sebagai root ekspansi.
	if _, err := app.ConversationMentions(conv.ID, "chal/README.md", nil); err == nil {
		t.Error("ekspansi atas file diterima")
	}
	// Traversal ditolak.
	if _, err := app.ConversationMentions(conv.ID, "chal/../..", nil); err == nil {
		t.Error("traversal diterima")
	}
	// Folder asing ditolak.
	if _, err := app.ConversationMentions(conv.ID, "other", nil); err == nil {
		t.Error("folder asing diterima")
	}
}

func TestConversationMentionsDenyFilter(t *testing.T) {
	app := newWorkspaceTestApp(t)
	ctx := context.Background()

	conv, err := app.ConversationCreate("")
	if err != nil {
		t.Fatalf("ConversationCreate: %v", err)
	}
	chalDir := t.TempDir()
	secretDir := filepath.Join(chalDir, "secrets")
	if err := os.MkdirAll(secretDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(secretDir, "flag.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.WriteFile(filepath.Join(chalDir, "ok.txt"), []byte("ok\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	folder := store.Attachment{ID: "a_chal", Filename: "chal", Path: chalDir, Kind: "folder", CreatedAt: 1}
	if err := app.db.InsertAttachment(ctx, folder); err != nil {
		t.Fatalf("InsertAttachment: %v", err)
	}
	if err := app.db.InsertMessage(ctx, store.Message{
		ConversationID: conv.ID, Role: "user", Content: "chal", Attachments: []string{"a_chal"},
	}); err != nil {
		t.Fatalf("InsertMessage: %v", err)
	}

	// Tanpa deny list: kedua entri tampil.
	got, err := app.ConversationMentions(conv.ID, "chal", nil)
	if err != nil || len(got) != 2 {
		t.Fatalf("tanpa deny = %+v/%v, ingin 2 entri", got, err)
	}

	// Dengan deny list menyasar subfolder: entri dilarang hilang.
	if err := app.db.SetSetting(ctx, gateway.SettingPathDeny, marshalSetting(secretDir)); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	got, err = app.ConversationMentions(conv.ID, "chal", nil)
	if err != nil {
		t.Fatalf("dengan deny: %v", err)
	}
	if len(got) != 1 || got[0].Ref != "chal/ok.txt" {
		t.Fatalf("dengan deny = %+v, ingin hanya chal/ok.txt", got)
	}

	// Ekspansi ATAS folder yang dilarang juga ditolak (root di wilayah
	// terlarang), bukan mengembalikan isinya.
	if _, err := app.ConversationMentions(conv.ID, "chal/secrets", nil); err == nil {
		t.Error("ekspansi folder terlarang diterima")
	}

	// Filter juga berlaku di level atas: attachment eksplisit yang
	// berada di dalam wilayah terlarang tidak ditawarkan picker —
	// konsisten dengan penolakan gateway saat resolve.
	if err := app.db.InsertAttachment(ctx, store.Attachment{
		ID: "a_secret", Filename: "rahasia.txt", Path: filepath.Join(secretDir, "flag.txt"), Kind: "sample", CreatedAt: 3,
	}); err != nil {
		t.Fatalf("InsertAttachment kedua: %v", err)
	}
	if err := app.db.InsertMessage(ctx, store.Message{
		ConversationID: conv.ID, Role: "user", Content: "rahasia", Attachments: []string{"a_secret"},
	}); err != nil {
		t.Fatalf("InsertMessage kedua: %v", err)
	}
	top, err := app.ConversationMentions(conv.ID, "", nil)
	if err != nil {
		t.Fatalf("level atas dengan deny: %v", err)
	}
	for _, m := range top {
		if m.Ref == "rahasia.txt" {
			t.Errorf("attachment terlarang masih ditawarkan: %+v", top)
		}
	}
}
func TestConversationMentionsFolderRejectsSymlinkEscape(t *testing.T) {
	app := newWorkspaceTestApp(t)
	ctx := context.Background()
	conv, err := app.ConversationCreate("")
	if err != nil {
		t.Fatal(err)
	}
	chalDir := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(chalDir, "escape")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := os.WriteFile(filepath.Join(chalDir, "ok.txt"), []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.db.InsertAttachment(ctx, store.Attachment{
		ID: "a_chal", Filename: "chal", Path: chalDir, Kind: "folder", CreatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.db.InsertMessage(ctx, store.Message{
		ConversationID: conv.ID, Role: "user", Content: "chal", Attachments: []string{"a_chal"},
	}); err != nil {
		t.Fatal(err)
	}
	list, err := app.ConversationMentions(conv.ID, "chal", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Ref != "chal/ok.txt" {
		t.Fatalf("mentions = %+v, symlink escape must not be offered", list)
	}
	if _, err := app.ConversationMentions(conv.ID, "chal/escape", nil); err == nil {
		t.Fatal("mention folder expansion followed symlink outside attached folder")
	}
}
