package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"agent1337/internal/store"
)

func TestPrivateConversationCreateAndDeletePurgesFiles(t *testing.T) {
	ws := t.TempDir()
	db, err := store.Open(filepath.Join(ws, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	app := NewApp(Deps{DB: db, Workspace: ws})
	app.ctx = context.Background()

	conv, err := app.ConversationCreatePrivate("")
	if err != nil {
		t.Fatalf("ConversationCreatePrivate: %v", err)
	}
	if !conv.Ephemeral {
		t.Fatal("ConversationCreatePrivate harus ephemeral")
	}
	if err := db.InsertMessage(context.Background(), store.Message{
		ConversationID: conv.ID, Role: "user", Content: "secret",
	}); err != nil {
		t.Fatalf("InsertMessage: %v", err)
	}

	// Workdir task + folder screenshot browser/computer.
	workdir := filepath.Join(ws, "Results", "2026-01-01", "t_priv")
	if err := os.MkdirAll(workdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "out.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(context.Background(), `
		INSERT INTO tasks (id, conversation_id, tool, tool_version, status, params, workdir, created_at)
		VALUES ('t_priv', ?, 'port_scan', '1', 'completed', '{}', ?, 1)`, conv.ID, workdir); err != nil {
		t.Fatalf("insert task: %v", err)
	}
	for _, sub := range []string{"browser", "computer"} {
		dir := filepath.Join(ws, "Attachments", sub, conv.ID)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "shot.png"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := app.ConversationDelete(conv.ID); err != nil {
		t.Fatalf("ConversationDelete: %v", err)
	}
	if _, err := db.GetConversation(context.Background(), conv.ID); err == nil {
		t.Error("conversation private masih ada")
	}
	if msgs, _ := db.ListMessages(context.Background(), conv.ID); len(msgs) != 0 {
		t.Errorf("messages tersisa: %d", len(msgs))
	}
	if _, err := os.Stat(workdir); !os.IsNotExist(err) {
		t.Errorf("workdir masih ada: %v", err)
	}
	for _, sub := range []string{"browser", "computer"} {
		dir := filepath.Join(ws, "Attachments", sub, conv.ID)
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("folder screenshot %s masih ada: %v", sub, err)
		}
	}
}

func TestPurgeStaleEphemeralSessionsOnStartup(t *testing.T) {
	ws := t.TempDir()
	db, err := store.Open(filepath.Join(ws, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	app := NewApp(Deps{DB: db, Workspace: ws})
	app.ctx = context.Background()

	priv, _ := db.CreatePrivateConversation(context.Background(), "stale", "")
	normal, _ := db.CreateConversation(context.Background(), "keep", "")
	app.purgeStaleEphemeralSessions(context.Background())

	if _, err := db.GetConversation(context.Background(), priv.ID); err == nil {
		t.Error("ephemeral lama harus terpurge saat startup")
	}
	if _, err := db.GetConversation(context.Background(), normal.ID); err != nil {
		t.Errorf("percakapan normal ikut hilang: %v", err)
	}
}
