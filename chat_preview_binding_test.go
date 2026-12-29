package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/agent"
	"agent1337/internal/gateway"
	"agent1337/internal/store"
)

func TestChatPreviewChecksConversationAndProtectedPath(t *testing.T) {
	root := t.TempDir()
	db, err := store.Open(filepath.Join(root, "app.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	app := &App{ctx: ctx, workspace: root, db: db}
	first, err := db.CreateConversation(ctx, "First", "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := db.CreateConversation(ctx, "Second", "")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "notes.md")
	if err := os.WriteFile(path, []byte("# Notes\nExact document text."), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := app.registerAttachment(path, "sample")
	if err != nil || info.Excerpt != "# Notes\nExact document text." {
		t.Fatalf("attachment excerpt: %+v, %v", info, err)
	}
	submission := agent.Submission{AttachmentIDs: []string{info.ID}, Inputs: []store.MessageInput{
		{ID: info.ID, Kind: "excerpt", Text: info.Excerpt},
	}}
	if err := app.validateChatInputs(ctx, &submission); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertMessage(ctx, store.Message{
		ConversationID: first.ID, Role: "user", Content: "My notes", Attachments: submission.AttachmentIDs,
		Inputs: submission.Inputs,
	}); err != nil {
		t.Fatal(err)
	}
	preview, err := app.ChatPreview(first.ID, info.ID)
	if err != nil || preview.Text != info.Excerpt || preview.Format != "markdown" {
		t.Fatalf("preview: %+v, %v", preview, err)
	}
	if _, err := app.ChatPreview(second.ID, info.ID); err == nil {
		t.Fatal("attachment was readable from another conversation")
	}
	if err := db.SetSetting(ctx, gateway.SettingPathDeny, mustSettingJSON(t, path)); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ChatPreview(first.ID, info.ID); err == nil {
		t.Fatal("protected file was readable by preview")
	}
	if err := app.validateChatInputs(ctx, &submission); err == nil {
		t.Fatal("protected file was accepted for model context")
	}
}

func mustSettingJSON(t *testing.T, value string) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

func TestChatTextPrefixKeepsUTF8(t *testing.T) {
	input := []byte(strings.Repeat("a", maxChatExcerpt-1) + "é")
	prefix, truncated := chatTextPrefix(input, maxChatExcerpt)
	if !truncated || len(prefix) != maxChatExcerpt-1 || !looksLikeText(prefix) {
		t.Fatalf("invalid UTF-8 clipping: length=%d truncated=%t", len(prefix), truncated)
	}
}

func TestChatOpenPreviewOnlyLaunchesAnAuthorizedPDF(t *testing.T) {
	root := t.TempDir()
	db, err := store.Open(filepath.Join(root, "app.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	app := &App{ctx: ctx, workspace: root, db: db}
	conv, err := db.CreateConversation(ctx, "Notes", "")
	if err != nil {
		t.Fatal(err)
	}
	other, err := db.CreateConversation(ctx, "Other", "")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "outline.pdf")
	pdf := []byte("%PDF-1.7\n%%EOF\n")
	if err := os.WriteFile(path, pdf, 0600); err != nil {
		t.Fatal(err)
	}
	attachment, err := app.registerAttachment(path, "sample")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.InsertMessage(ctx, store.Message{
		ConversationID: conv.ID, Role: "user", Content: "See the outline", Attachments: []string{attachment.ID},
	}); err != nil {
		t.Fatal(err)
	}
	var launched []string
	launch := func(path string) error {
		launched = append(launched, path)
		return nil
	}
	preview, err := app.ChatPreview(conv.ID, attachment.ID)
	if err != nil || preview.Format != "unsupported" || !preview.ExternalOpen || preview.SizeBytes != int64(len(pdf)) {
		t.Fatalf("unexpected PDF preview: %+v, %v", preview, err)
	}
	if err := app.openRegisteredChatPDF(other.ID, attachment.ID, launch); err == nil {
		t.Fatal("a different conversation could open this PDF")
	}
	if err := app.openRegisteredChatPDF(conv.ID, attachment.ID, launch); err != nil {
		t.Fatal(err)
	}
	expected, err := filepath.EvalSymlinks(path)
	if err != nil || len(launched) != 1 || launched[0] != expected {
		t.Fatalf("unexpected launches: %v, %v", launched, err)
	}
	if err := os.WriteFile(path, []byte("Not a PDF"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := app.openRegisteredChatPDF(conv.ID, attachment.ID, launch); err == nil {
		t.Fatal("a non-PDF with a .pdf extension was opened")
	}
	if err := os.WriteFile(path, pdf, 0600); err != nil {
		t.Fatal(err)
	}
	if err := db.SetSetting(ctx, gateway.SettingPathDeny, mustSettingJSON(t, expected)); err != nil {
		t.Fatal(err)
	}
	if err := app.openRegisteredChatPDF(conv.ID, attachment.ID, launch); err == nil || len(launched) != 1 {
		t.Fatalf("protected PDF was opened: %v, %v", launched, err)
	}
}
