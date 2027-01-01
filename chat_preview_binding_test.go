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
	preview, err := app.ChatPreview(first.ID, "att:"+info.ID)
	if err != nil || preview.Text != info.Excerpt || preview.Format != "markdown" {
		t.Fatalf("preview: %+v, %v", preview, err)
	}
	if _, err := app.ChatPreview(second.ID, "att:"+info.ID); err == nil {
		t.Fatal("attachment was readable from another conversation")
	}
	if err := db.SetSetting(ctx, gateway.SettingPathDeny, mustSettingJSON(t, path)); err != nil {
		t.Fatal(err)
	}
	for _, reference := range []string{"att:" + info.ID, info.ID} {
		if _, err := app.ChatPreview(first.ID, reference); err == nil || err.Error() != "this file cannot be previewed" {
			t.Fatalf("protected attachment %q: expected the preview policy error, got %v", reference, err)
		}
	}
	if err := app.validateChatInputs(ctx, &submission); err == nil {
		t.Fatal("protected file was accepted for model context")
	}
}

func TestChatProjectTextAttachments(t *testing.T) {
	root := t.TempDir()
	db, err := store.Open(filepath.Join(root, "app.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	app := &App{ctx: ctx, workspace: root, db: db}
	conversation, err := db.CreateConversation(ctx, "Project documents", "")
	if err != nil {
		t.Fatal(err)
	}

	prefix := strings.Repeat("a", maxChatExcerpt-1)
	for _, tc := range []struct {
		name          string
		content       string
		excerpt       string
		truncated     bool
		previewFormat string
	}{
		{"README", prefix + "é\n", prefix, true, "text"},
		{"License", "Example license text.\n", "Example license text.\n", false, "text"},
		{"Makefile", "# Example project build\n", "# Example project build\n", false, "text"},
		{"NOTICE", "Invalid text: \x00\n", "", false, "unsupported"},
		{".env", "WORKSHOP_DAY=Tuesday\n", "", false, "unsupported"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(root, tc.name)
			if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}
			kind, err := classifyAttachment(path)
			if err != nil {
				t.Fatal(err)
			}
			attachment, err := app.registerAttachment(path, kind)
			if err != nil {
				t.Fatal(err)
			}
			if attachment.Excerpt != tc.excerpt || attachment.ExcerptTruncated != tc.truncated {
				t.Fatalf("excerpt length = %d, truncated = %t; want %d, %t",
					len(attachment.Excerpt), attachment.ExcerptTruncated, len(tc.excerpt), tc.truncated)
			}
			submission := agent.Submission{AttachmentIDs: []string{attachment.ID}}
			if tc.excerpt != "" {
				submission.Inputs = []store.MessageInput{{
					ID: attachment.ID, Kind: "excerpt", Text: attachment.Excerpt, Truncated: attachment.ExcerptTruncated,
				}}
			}
			if err := app.validateChatInputs(ctx, &submission); err != nil {
				t.Fatal(err)
			}
			if tc.excerpt == "" && submission.Inputs[0].Kind != "reference" {
				t.Fatalf("unsupported attachment was included: %+v", submission.Inputs)
			}
			if err := db.InsertMessage(ctx, store.Message{ConversationID: conversation.ID, Role: "user",
				Attachments: submission.AttachmentIDs, Inputs: submission.Inputs}); err != nil {
				t.Fatal(err)
			}
			preview, err := app.ChatPreview(conversation.ID, "att:"+attachment.ID)
			if err != nil || preview.Format != tc.previewFormat {
				t.Fatalf("preview format = %q, err = %v; want %q", preview.Format, err, tc.previewFormat)
			}
			if tc.previewFormat == "text" && (preview.Text != tc.content || preview.Truncated) {
				t.Fatal("preview did not show the complete document")
			}
		})
	}

	folder := filepath.Join(t.TempDir(), "README")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	attachment, err := app.registerAttachment(folder, "folder")
	if err != nil {
		t.Fatal(err)
	}
	input := agent.Submission{AttachmentIDs: []string{attachment.ID}, Inputs: []store.MessageInput{{
		ID: attachment.ID, Kind: "excerpt", Text: "This is a directory.",
	}}}
	if err := app.validateChatInputs(ctx, &input); err == nil {
		t.Fatal("a directory named README was accepted as a text excerpt")
	}
}

func TestChatDraftAttachmentPreviewRequiresPickerScope(t *testing.T) {
	root := t.TempDir()
	db, err := store.Open(filepath.Join(root, "app.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	app := &App{ctx: ctx, workspace: root, db: db}
	owner, err := db.CreatePrivateConversation(ctx, "Workshop", "")
	if err != nil {
		t.Fatal(err)
	}
	other, err := db.CreateConversation(ctx, "Other", "")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "agenda.md")
	if err := os.WriteFile(path, []byte("# Workshop agenda\nReview the draft."), 0o600); err != nil {
		t.Fatal(err)
	}
	registered, err := app.registerAttachment(path, "targets")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.ChatDraftAttachmentPreview(owner.ID, registered.ID); err == nil {
		t.Fatal("a registered file without a draft picker grant could be previewed")
	}
	picked, err := app.registerPickedAttachment(path, "targets", owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.ChatDraftAttachmentPreview(other.ID, picked.ID); err == nil {
		t.Fatal("another conversation could preview this draft attachment")
	}
	if _, err := app.ChatPreview(owner.ID, "att:"+picked.ID); err == nil {
		t.Fatal("the transcript could preview a file that was only in a draft")
	}
	app.ChatReleaseDraftAttachmentPreview(other.ID, picked.ID)
	preview, err := app.ChatDraftAttachmentPreview(owner.ID, picked.ID)
	if err != nil || preview.Format != "markdown" || preview.Text != "# Workshop agenda\nReview the draft." {
		t.Fatalf("draft preview: %+v, %v", preview, err)
	}
	if err := db.SetSetting(ctx, gateway.SettingPathDeny, mustSettingJSON(t, path)); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ChatDraftAttachmentPreview(owner.ID, picked.ID); err == nil {
		t.Fatal("preview could still read the draft file after its path was protected")
	}
	if err := db.SetSetting(ctx, gateway.SettingPathDeny, `[]`); err != nil {
		t.Fatal(err)
	}
	app.ChatReleaseDraftAttachmentPreview(owner.ID, picked.ID)
	if _, err := app.ChatDraftAttachmentPreview(owner.ID, picked.ID); err == nil {
		t.Fatal("the removed draft preview grant was still usable")
	}

	pdf := filepath.Join(root, "outline.pdf")
	if err := os.WriteFile(pdf, []byte("%PDF-1.7\n%%EOF\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	newDraft, err := app.registerPickedAttachment(pdf, "sample", "")
	if err != nil {
		t.Fatal(err)
	}
	preview, err = app.ChatDraftAttachmentPreview("", newDraft.ID)
	if err != nil || preview.Format != "unsupported" || preview.ExternalOpen || preview.SizeBytes == 0 {
		t.Fatalf("new draft PDF preview: %+v, %v", preview, err)
	}
	if _, err := app.ChatDraftAttachmentPreview(owner.ID, newDraft.ID); err == nil {
		t.Fatal("a saved conversation could read an attachment picked in the new draft")
	}
	if err := os.Remove(pdf); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ChatDraftAttachmentPreview("", newDraft.ID); err == nil {
		t.Fatal("a deleted file was still available for preview")
	}
}

func TestPickedReferenceSkipsContentInclusion(t *testing.T) {
	root := t.TempDir()
	db, err := store.Open(filepath.Join(root, "app.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	app := &App{ctx: ctx, workspace: root, db: db}
	text := "Review the workshop outline.\n"
	path := filepath.Join(root, "README")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	attachment, err := app.registerPickedAttachment(path, "reference", "")
	if err != nil || attachment.Kind != "sample" || attachment.Excerpt != "" || attachment.ExcerptTruncated {
		t.Fatalf("reference attachment: %+v, %v", attachment, err)
	}
	preview, err := app.ChatDraftAttachmentPreview("", attachment.ID)
	if err != nil || preview.Text != text {
		t.Fatalf("reference preview: %+v, %v", preview, err)
	}
	submission := agent.Submission{AttachmentIDs: []string{attachment.ID}}
	if err := app.validateChatInputs(ctx, &submission); err != nil {
		t.Fatal(err)
	}
	if len(submission.Inputs) != 1 || submission.Inputs[0].Kind != "reference" || submission.Inputs[0].Text != "" {
		t.Fatalf("reference submission: %+v", submission.Inputs)
	}
	if err := db.SetSetting(ctx, gateway.SettingPathDeny, mustSettingJSON(t, path)); err != nil {
		t.Fatal(err)
	}
	if _, err := app.registerPickedAttachment(path, "reference", ""); err == nil {
		t.Fatal("a protected file was attached by reference")
	}

	image := filepath.Join(root, "large.png")
	file, err := os.Create(image)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(maxImageAttachmentBytes + 1); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := app.registerPickedAttachment(image, "image", ""); err == nil || !strings.Contains(err.Error(), "Attach file as reference") {
		t.Fatalf("expected oversized image recovery, got %v", err)
	}
	attachment, err = app.registerPickedAttachment(image, "reference", "")
	if err != nil || attachment.Kind != "sample" || attachment.SizeBytes != maxImageAttachmentBytes+1 {
		t.Fatalf("oversized image reference: %+v, %v", attachment, err)
	}
}

func TestConversationGetReturnsOnlyAttachmentReceiptMetadata(t *testing.T) {
	root := t.TempDir()
	db, err := store.Open(filepath.Join(root, "app.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	app := &App{ctx: ctx, workspace: root, db: db}
	first, err := db.CreateConversation(ctx, "Workshop", "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := db.CreatePrivateConversation(ctx, "Private workshop", "")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "notes.md")
	if err := os.WriteFile(path, []byte("Workshop notes"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertAttachment(ctx, store.Attachment{
		ID: "notes", Filename: "notes.md", Path: path, Kind: "sample", SizeBytes: 14,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertAttachment(ctx, store.Attachment{
		ID: "private", Filename: "private.md", Path: filepath.Join(root, "private.md"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertMessage(ctx, store.Message{
		ConversationID: first.ID, Role: "user", Content: "Review the workshop notes.",
		Attachments: []string{"notes", "deleted", "notes"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertMessage(ctx, store.Message{
		ConversationID: second.ID, Role: "user", Content: "Review the private notes.",
		Attachments: []string{"private"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO messages (id, conversation_id, role, content, attachments, created_at)
		VALUES ('corrupt_receipt', ?, 'user', '', '{"file":"private"}', 0)`, first.ID); err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	detail, err := app.ConversationGet(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := detail.AttachmentReceipts; len(got) != 1 || got[0] != (store.AttachmentReceipt{
		ID: "notes", Name: "notes.md", SizeBytes: 14,
	}) {
		t.Fatalf("unexpected attachment receipts: %+v", got)
	}
	encoded, err := json.Marshal(detail)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "\"path\"") || strings.Contains(string(encoded), "private.md") {
		t.Fatalf("attachment metadata exposed outside the conversation: %s", encoded)
	}
	if _, err := app.ChatPreview(first.ID, "att:notes"); err == nil {
		t.Fatal("deleted file was still available for preview")
	}
	alias := filepath.Join(root, "other.md")
	if err := os.WriteFile(alias, []byte("Another document"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertAttachment(ctx, store.Attachment{
		ID: "renamed", Filename: "att:deleted", Path: alias, Kind: "sample",
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertMessage(ctx, store.Message{
		ConversationID: first.ID, Role: "user", Attachments: []string{"renamed"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ChatPreview(first.ID, "att:deleted"); err == nil {
		t.Fatal("an attachment filename matched an unavailable attachment ID")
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
