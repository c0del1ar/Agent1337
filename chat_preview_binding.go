package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"agent1337/internal/agent"
	"agent1337/internal/gateway"
	"agent1337/internal/store"
)

const (
	maxChatExcerpt      = 8 << 10
	maxChatExcerpts     = 24 << 10
	maxChatPreviewText  = 256 << 10
	maxChatPreviewImage = 5 << 20
)

type ChatFilePreview struct {
	Name         string `json:"name"`
	Text         string `json:"text,omitempty"`
	Image        string `json:"image,omitempty"`
	Format       string `json:"format"`
	Truncated    bool   `json:"truncated,omitempty"`
	SizeBytes    int64  `json:"sizeBytes"`
	ExternalOpen bool   `json:"externalOpen,omitempty"`
}

func supportsChatTextFilename(path string) bool {
	name := strings.ToLower(filepath.Base(path))
	switch name {
	case "readme", "license", "licence", "copying", "notice", "changelog", "authors", "contributors",
		"makefile", "gnumakefile", "dockerfile", "containerfile":
		return true
	}
	switch filepath.Ext(name) {
	case ".txt", ".md", ".markdown", ".log", ".csv", ".tsv", ".json", ".yaml", ".yml", ".toml", ".ini", ".xml",
		".go", ".py", ".rs", ".js", ".jsx", ".ts", ".tsx", ".css", ".sql", ".java", ".c", ".h", ".cpp":
		return true
	default:
		return false
	}
}

func chatTextPrefix(data []byte, limit int) ([]byte, bool) {
	if len(data) <= limit {
		return data, false
	}
	end := limit
	for end > 0 && !utf8.RuneStart(data[end]) {
		end--
	}
	return data[:end], true
}

func (a *App) validateChatInputs(ctx context.Context, input *agent.Submission) error {
	byID := make(map[string]store.Attachment, len(input.AttachmentIDs))
	for _, id := range input.AttachmentIDs {
		if _, duplicate := byID[id]; duplicate {
			return fmt.Errorf("an attachment was included more than once")
		}
		attachment, err := a.db.GetAttachment(ctx, id)
		if err != nil {
			return fmt.Errorf("an attachment is no longer available")
		}
		if gateway.DeniedPath(ctx, a.db, attachment.Path) != "" {
			return fmt.Errorf("an attachment is protected in Security & Privacy")
		}
		byID[id] = attachment
	}
	seen := make(map[string]bool, len(input.Inputs))
	total := 0
	for i := range input.Inputs {
		value := &input.Inputs[i]
		if value.ID == "" || seen[value.ID] {
			return fmt.Errorf("an input was included more than once")
		}
		seen[value.ID] = true
		if value.Kind == "paste" {
			if _, collides := byID[value.ID]; collides || strings.TrimSpace(value.Text) == "" {
				return fmt.Errorf("the pasted input is invalid")
			}
			value.Name = "Pasted text"
			continue
		}
		attachment, ok := byID[value.ID]
		if !ok {
			return fmt.Errorf("an input does not match an attached file")
		}
		value.Name = attachment.Filename
		switch value.Kind {
		case "reference":
			value.Text, value.Truncated = "", false
		case "image":
			if attachment.Kind != "image" || attachment.SHA256 == "" {
				return fmt.Errorf("the attachment does not contain a supported image")
			}
			value.Text, value.Truncated = "", false
		case "excerpt":
			if attachment.Kind == "folder" || !supportsChatTextFilename(attachment.Path) ||
				!looksLikeText([]byte(value.Text)) || len(value.Text) > maxChatExcerpt {
				return fmt.Errorf("the attachment excerpt is invalid or too large")
			}
			total += len(value.Text)
		default:
			return fmt.Errorf("the attachment could not be included")
		}
	}
	if total > maxChatExcerpts {
		return fmt.Errorf("the selected text excerpts exceed 24 KiB")
	}
	for _, id := range input.AttachmentIDs {
		if !seen[id] {
			input.Inputs = append(input.Inputs, store.MessageInput{ID: id, Name: byID[id].Filename, Kind: "reference"})
		}
	}
	return nil
}

func (a *App) readChatText(path string, limit int) (string, bool, error) {
	preview, err := a.readChatFile(filepath.Dir(path), path, limit)
	if err != nil || preview.Format == "unsupported" || preview.Format == "image" {
		return "", false, fmt.Errorf("the file cannot be read as text")
	}
	return preview.Text, preview.Truncated, nil
}

func (a *App) openChatPreviewFile(root, path string) (*os.File, string, os.FileInfo, error) {
	if _, _, err := a.db.GetSetting(a.ctx, gateway.SettingPathDeny); err != nil || gateway.DeniedPath(a.ctx, a.db, path) != "" {
		return nil, "", nil, fmt.Errorf("this file cannot be previewed")
	}
	_, canonical, err := resolveCanonicalInsideRoot(root, path)
	if err != nil || gateway.DeniedPath(a.ctx, a.db, canonical) != "" {
		return nil, "", nil, fmt.Errorf("this file is unavailable or protected")
	}
	f, real, info, err := openCanonicalWorkspaceFile(root, canonical)
	if err != nil || gateway.DeniedPath(a.ctx, a.db, real) != "" {
		if f != nil {
			_ = f.Close()
		}
		return nil, "", nil, fmt.Errorf("this file is unavailable or protected")
	}
	return f, real, info, nil
}

func (a *App) readChatFile(root, path string, limit int) (ChatFilePreview, error) {
	name := filepath.Base(path)
	f, canonical, info, err := a.openChatPreviewFile(root, path)
	if err != nil {
		return ChatFilePreview{}, err
	}
	defer f.Close()
	preview := ChatFilePreview{Name: name, Format: "unsupported", SizeBytes: info.Size()}

	if imageMIMEByExt[strings.ToLower(filepath.Ext(name))] {
		data, err := io.ReadAll(io.LimitReader(f, maxChatPreviewImage+1))
		if err != nil || len(data) > maxChatPreviewImage {
			return ChatFilePreview{}, fmt.Errorf("the image exceeds the preview limit")
		}
		mime := http.DetectContentType(data)
		switch mime {
		case "image/png", "image/jpeg", "image/gif", "image/webp":
			preview.Format = "image"
			preview.Image = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
		}
		return preview, nil
	}

	if supportsChatTextFilename(name) {
		data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
		if err != nil {
			return ChatFilePreview{}, fmt.Errorf("the file could not be read")
		}
		prefix, truncated := chatTextPrefix(data, limit)
		if looksLikeText(prefix) {
			format := "text"
			if ext := strings.ToLower(filepath.Ext(name)); ext == ".md" || ext == ".markdown" {
				format = "markdown"
			}
			preview.Text, preview.Format, preview.Truncated = string(prefix), format, truncated
			return preview, nil
		}
	}
	preview.ExternalOpen = isPreviewPDF(f, canonical)
	return preview, nil
}

func isPreviewPDF(f *os.File, path string) bool {
	if !strings.EqualFold(filepath.Ext(path), ".pdf") {
		return false
	}
	var header [512]byte
	size, err := f.ReadAt(header[:], 0)
	return (err == nil || err == io.EOF) && http.DetectContentType(header[:size]) == "application/pdf"
}

func registeredLink(reference, id, name, path string) bool {
	if reference == id || filepath.Clean(reference) == name {
		return true
	}
	return filepath.IsAbs(reference) && samePath(reference, path)
}

type chatPreviewCandidate struct{ root, path string }

func (a *App) registeredChatPreview(convID, reference string) (chatPreviewCandidate, error) {
	if _, err := a.db.GetConversation(a.ctx, convID); err != nil || reference == "" {
		return chatPreviewCandidate{}, fmt.Errorf("the conversation or file is unavailable")
	}
	var matches []chatPreviewCandidate
	ids, err := a.db.GetConversationAttachmentIDs(a.ctx, convID)
	if err != nil {
		return chatPreviewCandidate{}, fmt.Errorf("attached files could not be loaded")
	}
	if id, exact := strings.CutPrefix(reference, "att:"); exact {
		if slices.Contains(ids, id) {
			item, err := a.db.GetAttachment(a.ctx, id)
			if err == nil && item.Kind != "folder" {
				return chatPreviewCandidate{filepath.Dir(item.Path), item.Path}, nil
			}
		}
		return chatPreviewCandidate{}, fmt.Errorf("the attachment is unavailable")
	}
	for _, id := range ids {
		item, err := a.db.GetAttachment(a.ctx, id)
		if err == nil && item.Kind != "folder" && registeredLink(reference, item.ID, item.Filename, item.Path) {
			matches = append(matches, chatPreviewCandidate{filepath.Dir(item.Path), item.Path})
		}
	}
	artifacts, err := a.db.ListConversationArtifacts(a.ctx, convID)
	if err != nil {
		return chatPreviewCandidate{}, fmt.Errorf("conversation artifacts could not be loaded")
	}
	root := a.workspace
	if projectRoot, hasProject := workspaceRootForConversation(a.ctx, a.db, convID); hasProject {
		root = projectRoot
	}
	for _, item := range artifacts {
		if registeredLink(reference, item.ID, item.Name, item.Path) {
			matches = append(matches, chatPreviewCandidate{root, item.Path})
		}
	}
	if len(matches) != 1 {
		return chatPreviewCandidate{}, fmt.Errorf("the link does not identify a single registered file")
	}
	return matches[0], nil
}

// ChatPreview opens only a registered file owned by the conversation.
func (a *App) ChatPreview(convID, reference string) (ChatFilePreview, error) {
	item, err := a.registeredChatPreview(convID, reference)
	if err != nil {
		return ChatFilePreview{}, err
	}
	return a.readChatFile(item.root, item.path, maxChatPreviewText)
}

// ChatDraftAttachmentPreview reads a file selected with the native attachment
// picker for this draft. An empty conversation ID belongs to the new chat draft.
func (a *App) ChatDraftAttachmentPreview(convID, attachmentID string) (ChatFilePreview, error) {
	if owner, ok := a.draftPreviewOwners.Load(attachmentID); !ok || owner != convID {
		return ChatFilePreview{}, fmt.Errorf("the draft attachment is unavailable")
	}
	if convID != "" {
		if _, err := a.db.GetConversation(a.ctx, convID); err != nil {
			return ChatFilePreview{}, fmt.Errorf("the conversation is unavailable")
		}
	}
	attachment, err := a.db.GetAttachment(a.ctx, attachmentID)
	if err != nil || attachment.Kind == "folder" {
		return ChatFilePreview{}, fmt.Errorf("the draft attachment is unavailable")
	}
	preview, err := a.readChatFile(filepath.Dir(attachment.Path), attachment.Path, maxChatPreviewText)
	preview.ExternalOpen = false
	return preview, err
}

// ChatReleaseDraftAttachmentPreview drops the preview for a file removed
// from the draft. Its attachment record can still be used by the transcript.
func (a *App) ChatReleaseDraftAttachmentPreview(convID, attachmentID string) {
	a.draftPreviewOwners.CompareAndDelete(attachmentID, convID)
}

// ChatOpenPreview opens a registered PDF in the system viewer on explicit request.
func (a *App) ChatOpenPreview(convID, reference string) error {
	return a.openRegisteredChatPDF(convID, reference, openInFileManager)
}

func (a *App) openRegisteredChatPDF(convID, reference string, launch func(string) error) error {
	item, err := a.registeredChatPreview(convID, reference)
	if err != nil {
		return err
	}
	f, canonical, _, err := a.openChatPreviewFile(item.root, item.path)
	if err != nil {
		return err
	}
	defer f.Close()
	if !isPreviewPDF(f, canonical) {
		return fmt.Errorf("only PDF documents can open in the system viewer")
	}
	if err := launch(canonical); err != nil {
		return fmt.Errorf("could not open the PDF in the system viewer")
	}
	return nil
}

// ChatChoosePreview uses the OS picker as the explicit authorization for an
// unregistered file. The proposed model path is never passed to the dialog.
func (a *App) ChatChoosePreview(convID string) (*ChatFilePreview, error) {
	if _, err := a.db.GetConversation(a.ctx, convID); err != nil {
		return nil, fmt.Errorf("the conversation is unavailable")
	}
	chosen, err := wailsruntime.OpenFileDialog(a.ctx, wailsruntime.OpenDialogOptions{Title: "Choose a local file to preview"})
	if err != nil || chosen == "" {
		return nil, err
	}
	if _, err := a.db.GetConversation(a.ctx, convID); err != nil {
		return nil, fmt.Errorf("the conversation is unavailable")
	}
	path, err := filepath.EvalSymlinks(chosen)
	if err != nil || gateway.DeniedPath(a.ctx, a.db, chosen) != "" {
		return nil, fmt.Errorf("the selected file is unavailable or protected")
	}
	preview, err := a.readChatFile(filepath.Dir(path), path, maxChatPreviewText)
	preview.ExternalOpen = false
	return &preview, err
}
