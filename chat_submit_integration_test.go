package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"agent1337/internal/agent"
	"agent1337/internal/audit"
	"agent1337/internal/gateway"
	"agent1337/internal/llm"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
)

// capturedChatRequest adalah payload yang BENAR-BENAR diterima provider.
type capturedChatRequest struct {
	body     string
	images   int
	authKind string
}

// chatRecorder merekam setiap permintaan chat yang diterima loopback provider.
type chatRecorder struct {
	mu       sync.Mutex
	requests []capturedChatRequest
}

func (r *chatRecorder) server(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		raw, _ := io.ReadAll(req.Body)
		var decoded struct {
			Messages []struct {
				Content any    `json:"content"`
				Role    string `json:"role"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(raw, &decoded)
		images := 0
		for _, m := range decoded.Messages {
			parts, ok := m.Content.([]any)
			if !ok {
				continue
			}
			for _, p := range parts {
				if part, ok := p.(map[string]any); ok {
					if typ, _ := part["type"].(string); typ == "image_url" {
						images++
					}
				}
			}
		}
		kind := "bearer"
		if req.Header.Get("x-api-key") != "" {
			kind = "x-api-key"
		}
		r.mu.Lock()
		r.requests = append(r.requests, capturedChatRequest{body: string(raw), images: images, authKind: kind})
		r.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Done.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv
}

// snapshot returns a copy of every recorded request. The handler appends
// from its own goroutine, so every read must go through the lock.
func (r *chatRecorder) snapshot() []capturedChatRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]capturedChatRequest(nil), r.requests...)
}

// composerDisclosure meniru label yang dibuat Composer dari AttachmentInfo
// dan pilihan Include text / Send image (yang menentukan Kind pada input).
// Ini adalah "tampilan" yang harus sepakat dengan payload provider.
func composerDisclosure(info *AttachmentInfo, includeText, sendImage bool) string {
	switch {
	case info.Kind == "image":
		if sendImage {
			return "Image included"
		}
		return "Reference only"
	case includeText && info.Excerpt != "":
		if info.ExcerptTruncated {
			return "Excerpt included"
		}
		return "Full text included"
	default:
		return "Reference only"
	}
}

// TestComposerDisclosureMatchesProviderPayloadAndReopenedReceipt: bukti
// integrasi untuk jalur submit nyata. Lampiran didaftarkan lewat
// registerAttachment, divalidasi dan dipersist lewat ChatSubmit (kontrak
// Composer → backend), dikirim ke loopback provider, lalu percakapan
// dibuka ulang lewat ConversationGet. Tiga tampilan harus sepakat:
// label disclosure, payload yang diterima provider, dan tanda terima tersimpan.
func TestComposerDisclosureMatchesProviderPayloadAndReopenedReceipt(t *testing.T) {
	root := t.TempDir()
	db, err := store.Open(filepath.Join(root, "app.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	aud, err := audit.Open(root, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	tasks := taskmgr.New(db, root, nil)
	t.Cleanup(tasks.Stop)
	gw := gateway.New(db, aud, tasks, nil)
	gw.SetContext(gateway.ContextProvider{WorkspacePath: root})
	if err := db.SetSetting(ctx, gateway.SettingToolDeny, `".*"`); err != nil {
		t.Fatal(err)
	}

	recorder := &chatRecorder{}
	provider := recorder.server(t)
	rt := agent.New(gw, db, func(context.Context) (*llm.Client, error) {
		return llm.New(llm.Config{BaseURL: provider.URL, Model: "test"}), nil
	}, nil, nil)
	app := &App{ctx: ctx, workspace: root, db: db, agent: rt, gateway: gw}

	conv, err := db.CreateConversation(ctx, "Workshop notes", "")
	if err != nil {
		t.Fatal(err)
	}

	// Three harmless documents: a text file (excerpt), a reference-only text
	// file, and a synthetic PNG.
	const decision = "CONFIRMED: the workshop ships on Friday."
	notesPath := filepath.Join(root, "notes.md")
	if err := os.WriteFile(notesPath, []byte("# Notes\n"+decision+"\nLater line that is not in the excerpt.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	refPath := filepath.Join(root, "outline.md")
	if err := os.WriteFile(refPath, []byte("REFERENCE-ONLY-CONTENT must never be sent as included text.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	pngPath := filepath.Join(root, "figure.png")
	if err := os.WriteFile(pngPath, []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDRtest"), 0600); err != nil {
		t.Fatal(err)
	}

	notes, err := app.registerAttachment(notesPath, "sample")
	if err != nil {
		t.Fatal(err)
	}
	outline, err := app.registerAttachment(refPath, "sample")
	if err != nil {
		t.Fatal(err)
	}
	figure, err := app.registerAttachment(pngPath, "image")
	if err != nil {
		t.Fatal(err)
	}

	// The Composer disclosure, as the user sees it before Send.
	want := map[string]string{
		notes.Filename:   composerDisclosure(notes, true, false),    // Include text on
		outline.Filename: composerDisclosure(outline, false, false), // Include text off
		figure.Filename:  composerDisclosure(figure, false, true),   // Send image on
	}
	if want[notes.Filename] != "Full text included" || want[outline.Filename] != "Reference only" || want[figure.Filename] != "Image included" {
		t.Fatalf("fixture labels = %v", want)
	}

	// The submission the Composer builds from those choices. ChatSubmit is
	// the Composer's real contract: it validates the inputs against the
	// registered attachments and persists the message with its receipts.
	submission := agent.Submission{
		ID: "stable-submission", ConversationID: conv.ID, Text: "Use the attached notes and the figure.",
		AttachmentIDs: []string{notes.ID, outline.ID, figure.ID},
		Inputs: []store.MessageInput{
			{ID: notes.ID, Kind: "excerpt", Text: notes.Excerpt},
			{ID: figure.ID, Kind: "image"},
		},
	}
	receipt, err := app.ChatSubmit(submission)
	if err != nil {
		t.Fatalf("ChatSubmit: %v", err)
	}
	// The queued turn runs the way the app runs it: the next Send drains
	// the queue AFTER its own turn, so this trigger runs first and the
	// submitted turn second.
	if err := rt.Send(ctx, conv.ID, "Trigger: please go ahead.", nil); err != nil {
		t.Fatal(err)
	}
	// A genuinely LATER turn, sent after the image turn has completed and
	// is part of the conversation's history.
	if err := rt.Send(ctx, conv.ID, "Thanks, that is all for now.", nil); err != nil {
		t.Fatal(err)
	}
	all := recorder.snapshot()
	if len(all) != 3 {
		t.Fatalf("provider received %d requests, want trigger, submitted and later", len(all))
	}
	// Identify each turn by its OWN user message — the last user message in
	// the request. Earlier turns' text also appears in later requests as
	// history, so a plain substring search would mislabel them.
	var submitted, later *capturedChatRequest
	// The context builder appends attachment announcements after the prompt,
	// so match the turn's own text as a prefix of its last user message.
	for i := range all {
		own := lastUserText(all[i].body)
		switch {
		case strings.HasPrefix(own, "Use the attached notes and the figure."):
			submitted = &all[i]
		case strings.HasPrefix(own, "Thanks, that is all for now."):
			later = &all[i]
		}
	}
	if submitted == nil || later == nil {
		t.Fatalf("could not identify the submitted and later turns among %d requests", len(all))
	}
	first := *submitted

	// 1. Included excerpt: the exact approved text is in the provider body.
	if !strings.Contains(first.body, decision) {
		t.Fatal("approved excerpt text was missing from the provider payload")
	}
	// 2. Reference-only: introduced by filename only; its CONTENT is never
	//    transmitted as included text.
	if !strings.Contains(first.body, "outline.md") {
		t.Fatal("reference-only file was not introduced by filename")
	}
	if strings.Contains(first.body, "REFERENCE-ONLY-CONTENT") {
		t.Fatal("reference-only content was transmitted as included text")
	}
	// 3. Explicitly selected image: sent as exactly one image part, in the
	//    turn that included it — and in NO other request. Every request is
	//    checked, so an image re-sent into a later turn's history is caught.
	var total int
	for i, r := range all {
		total += r.images
		if r.body == first.body && r.images != 1 {
			t.Fatalf("the Send image turn carries %d image parts, want 1", r.images)
		}
		if r.body != first.body && r.images != 0 {
			t.Fatalf("request %d carries %d image parts: earlier image bytes were re-sent outside the turn that selected Send image", i, r.images)
		}
	}
	if total != 1 {
		t.Fatalf("image bytes appeared %d times across all requests, want exactly 1", total)
	}
	if strings.Contains(later.body, "REFERENCE-ONLY-CONTENT") {
		t.Fatal("reference-only content leaked in the later message")
	}

	// 4. Reopen the conversation: the saved receipts agree with the disclosure.
	detail, err := app.ConversationGet(conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	var user *store.Message
	for i := range detail.Messages {
		if detail.Messages[i].ID == receipt.MessageID {
			user = &detail.Messages[i]
		}
	}
	if user == nil {
		t.Fatalf("submitted message %s not found on reopen", receipt.MessageID)
	}
	kinds := map[string]string{}
	for _, in := range user.Inputs {
		kinds[in.Name] = in.Kind
	}
	if kinds[notes.Filename] != "excerpt" || kinds[figure.Filename] != "image" {
		t.Fatalf("reopened input kinds = %v, want notes=excerpt figure=image", kinds)
	}
	if k, ok := kinds[outline.Filename]; ok && k != "reference" {
		t.Fatalf("reference-only file reopened as %q", k)
	}
	receiptNames := map[string]bool{}
	for _, r := range detail.AttachmentReceipts {
		receiptNames[r.Name] = true
	}
	for _, name := range []string{notes.Filename, outline.Filename, figure.Filename} {
		if !receiptNames[name] {
			t.Fatalf("attachment receipt for %s missing on reopen (have %v)", name, receiptNames)
		}
	}

}

// TestChangedOrMissingImageIsRejectedOnRetry: gambar yang berubah atau
// hilang setelah disertakan ditolak saat pesan yang sama dicoba ulang
// lewat jalur retry nyata (RetryMessage → sendLocked → context). Tidak ada
// bytes gambar yang dikirim ke provider.
func TestChangedOrMissingImageIsRejectedOnRetry(t *testing.T) {
	root := t.TempDir()
	db, err := store.Open(filepath.Join(root, "app.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	aud, err := audit.Open(root, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	tasks := taskmgr.New(db, root, nil)
	t.Cleanup(tasks.Stop)
	gw := gateway.New(db, aud, tasks, nil)
	gw.SetContext(gateway.ContextProvider{WorkspacePath: root})
	if err := db.SetSetting(ctx, gateway.SettingToolDeny, `".*"`); err != nil {
		t.Fatal(err)
	}
	recorder := &chatRecorder{}
	provider := recorder.server(t)
	rt := agent.New(gw, db, func(context.Context) (*llm.Client, error) {
		return llm.New(llm.Config{BaseURL: provider.URL, Model: "test"}), nil
	}, nil, nil)
	app := &App{ctx: ctx, workspace: root, db: db, agent: rt, gateway: gw}
	conv, err := db.CreateConversation(ctx, "Image check", "")
	if err != nil {
		t.Fatal(err)
	}
	pngPath := filepath.Join(root, "shot.png")
	if err := os.WriteFile(pngPath, []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDRtest"), 0600); err != nil {
		t.Fatal(err)
	}
	figure, err := app.registerAttachment(pngPath, "image")
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := app.ChatSubmit(agent.Submission{
		ID: "img", ConversationID: conv.ID, Text: "What is in this image?",
		AttachmentIDs: []string{figure.ID},
		Inputs:        []store.MessageInput{{ID: figure.ID, Kind: "image"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Run the queued turn through the app's own pump trigger.
	if err := rt.Send(ctx, conv.ID, "go", nil); err != nil {
		t.Fatal(err)
	}
	// The image turn is the request carrying the submission text.
	all := recorder.snapshot()
	var imageTurn *capturedChatRequest
	for i := range all {
		if strings.Contains(all[i].body, "What is in this image") {
			imageTurn = &all[i]
		}
	}
	if imageTurn == nil || imageTurn.images != 1 {
		t.Fatalf("initial send: image turn not found or carries %d image parts; want 1", func() int {
			if imageTurn == nil {
				return -1
			}
			return imageTurn.images
		}())
	}
	// Mark the message retryable, as a failed turn would leave it.
	if err := db.SetSubmissionState(ctx, receipt.MessageID, "failed"); err != nil {
		t.Fatal(err)
	}

	// Change the image on disk, then retry the SAME message. The fingerprint
	// recorded when the image was included no longer matches.
	if err := os.WriteFile(pngPath, []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDRchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	before := len(recorder.snapshot())
	_ = rt.RetryMessage(ctx, conv.ID, receipt.MessageID)
	if got := len(recorder.snapshot()); got != before {
		t.Fatalf("a changed image was re-sent on retry (%d new requests)", got-before)
	}

	// Remove the image entirely, then retry again.
	if err := os.Remove(pngPath); err != nil {
		t.Fatal(err)
	}
	if err := db.SetSubmissionState(ctx, receipt.MessageID, "failed"); err != nil {
		t.Fatal(err)
	}
	before = len(recorder.snapshot())
	_ = rt.RetryMessage(ctx, conv.ID, receipt.MessageID)
	if got := len(recorder.snapshot()); got != before {
		t.Fatalf("a missing image was re-sent on retry (%d new requests)", got-before)
	}
	// The retry left a visible, recoverable failure rather than a silent no-op.
	rows, err := db.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	var sawError bool
	for _, r := range rows {
		if r.Role == "system_error" {
			sawError = true
		}
	}
	if !sawError {
		t.Fatal("changed/missing image retry produced no visible failure")
	}
}

// lastUserText returns the content of the LAST user message in a captured
// request body — the turn's own prompt, independent of history.
func lastUserText(body string) string {
	var decoded struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	_ = json.Unmarshal([]byte(body), &decoded)
	for i := len(decoded.Messages) - 1; i >= 0; i-- {
		if decoded.Messages[i].Role != "user" {
			continue
		}
		var text string
		if json.Unmarshal(decoded.Messages[i].Content, &text) == nil {
			return text
		}
		// A content array (text + image parts): take the text part.
		var parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(decoded.Messages[i].Content, &parts) == nil {
			for _, p := range parts {
				if p.Type == "text" {
					return p.Text
				}
			}
		}
		return ""
	}
	return ""
}
