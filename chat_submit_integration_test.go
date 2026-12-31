package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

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
	// ChatSubmit persists the message and starts an asynchronous pump, so
	// returning does NOT mean the turn ran. Establish completion explicitly:
	// wait until the run linked to THIS message reaches a terminal status.
	awaitMessageRunTerminal(t, db, conv.ID, receipt.MessageID)

	// A genuinely LATER turn, sent only after the submitted turn is terminal
	// and therefore part of the conversation's history.
	laterMsg := sendAndAwait(t, rt, db, conv.ID, "Thanks, that is all for now.")
	awaitMessageRunTerminal(t, db, conv.ID, laterMsg)

	// Completion of both runs is established, so every provider request has
	// already landed. Exactly these two turns ran: no trigger, nothing else.
	all := recorder.snapshot()
	if len(all) != 2 {
		t.Fatalf("provider received %d requests, want the submitted turn and the later turn", len(all))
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
	// The image turn must PRECEDE the later turn in provider order, which is
	// what makes "earlier image bytes are not re-sent in a later turn" a
	// meaningful claim.
	for i := range all {
		if &all[i] == submitted && i == 0 {
			break
		}
		if &all[i] == submitted {
			t.Fatalf("the submitted turn ran after the later turn (request %d of %d)", i, len(all))
		}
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
	// ChatSubmit starts an asynchronous pump; establish completion of THIS
	// message's run before reading anything.
	awaitMessageRunTerminal(t, db, conv.ID, receipt.MessageID)
	imageTurn := turnByOwnPrompt(t, recorder, "What is in this image?")
	if imageTurn.images != 1 {
		t.Fatalf("initial send: the image turn carries %d image parts, want 1", imageTurn.images)
	}

	// --- Retry 1: the image CHANGED on disk. The fingerprint recorded when
	// it was included no longer matches. This must be rejected by the real
	// retry path with its specific visible failure and no provider request.
	markRetryable(t, db, receipt.MessageID)
	if err := os.WriteFile(pngPath, []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDRchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	assertRetryRejected(t, ctx, rt, db, conv.ID, receipt.MessageID, recorder,
		"The attached image changed after it was added. Attach the current file in a new message to send it.")

	// --- Retry 2: the image is MISSING. A different, specific failure.
	markRetryable(t, db, receipt.MessageID)
	if err := os.Remove(pngPath); err != nil {
		t.Fatal(err)
	}
	assertRetryRejected(t, ctx, rt, db, conv.ID, receipt.MessageID, recorder,
		"The attached image is no longer available. Attach the file again from its current location.")

	// Across the whole test exactly ONE provider request was ever made: the
	// original image turn. Neither rejected retry reached the provider.
	if n := len(recorder.snapshot()); n != 1 {
		t.Fatalf("provider received %d requests in total, want exactly 1 (the original image turn)", n)
	}
}

// markRetryable puts the message in the state a failed turn leaves it in, so
// RetryMessage accepts it.
func markRetryable(t *testing.T, db *store.DB, messageID string) {
	t.Helper()
	if err := db.SetSubmissionState(context.Background(), messageID, "failed"); err != nil {
		t.Fatal(err)
	}
}

// assertRetryRejected drives the real RetryMessage path and checks the real
// error contract: the retry is not silently skipped (a new system_error row
// appears for THIS message's run with the exact visible text and the
// preparation kind), and no provider request is made. Each retry is checked
// against the row it itself produced, not against any error in the table.
func assertRetryRejected(t *testing.T, ctx context.Context, rt *agent.Runtime, db *store.DB, convID, messageID string, recorder *chatRecorder, wantText string) {
	t.Helper()
	before := len(recorder.snapshot())
	errorsBefore := countSystemErrors(t, db, convID)
	// RetryMessage is synchronous for a rejected preparation: it returns
	// after failTurn has written the row. It refuses with ErrTurnInProgress
	// while the pump still holds the turn lock — the asynchronous pump that
	// ran the image turn can outlive that turn's terminal status. That
	// refusal is a real, documented outcome meaning "not yet", so wait for
	// the retry to be accepted rather than assuming the lock is free.
	if err := retryWhenIdle(ctx, rt, convID, messageID); err != nil {
		t.Fatalf("RetryMessage returned %v for a rejected image; the contract reports it on the transcript instead", err)
	}
	errorsAfter := countSystemErrors(t, db, convID)
	if errorsAfter != errorsBefore+1 {
		t.Fatalf("retry was silently skipped: system_error rows went %d -> %d, want exactly one new row", errorsBefore, errorsAfter)
	}
	row := latestSystemError(t, db, convID)
	if row.Content != wantText {
		t.Fatalf("visible failure = %q, want %q", row.Content, wantText)
	}
	if row.ErrorKind != "preparation" {
		t.Fatalf("visible failure kind = %q, want preparation", row.ErrorKind)
	}
	if row.RunID == "" {
		t.Fatal("visible failure is not linked to a run")
	}
	if got := len(recorder.snapshot()); got != before {
		t.Fatalf("a rejected retry reached the provider (%d new requests)", got-before)
	}
	// The rejected retry left the message retryable again, as a real failure does.
	latest, err := db.ListMessages(ctx, convID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range latest {
		if m.ID == messageID && m.SubmissionState != "failed" {
			t.Fatalf("message state after a rejected retry = %q, want failed so it can be retried again", m.SubmissionState)
		}
	}
}

func countSystemErrors(t *testing.T, db *store.DB, convID string) int {
	t.Helper()
	rows, err := db.ListMessages(context.Background(), convID)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range rows {
		if r.Role == "system_error" {
			n++
		}
	}
	return n
}

func latestSystemError(t *testing.T, db *store.DB, convID string) store.Message {
	t.Helper()
	rows, err := db.ListMessages(context.Background(), convID)
	if err != nil {
		t.Fatal(err)
	}
	for i := len(rows) - 1; i >= 0; i-- {
		if rows[i].Role == "system_error" {
			return rows[i]
		}
	}
	t.Fatal("no system_error row found")
	return store.Message{}
}

// turnByOwnPrompt finds the provider request whose own (last) user message
// starts with prompt. Completion must already be established by the caller.
func turnByOwnPrompt(t *testing.T, recorder *chatRecorder, prompt string) capturedChatRequest {
	t.Helper()
	all := recorder.snapshot()
	for i := range all {
		if strings.HasPrefix(lastUserText(all[i].body), prompt) {
			return all[i]
		}
	}
	t.Fatalf("no provider request has %q as its own prompt among %d requests", prompt, len(all))
	return capturedChatRequest{}
}

// awaitMessageRunTerminal waits, with a bound, until the run linked to
// messageID reaches a terminal status. This is the explicit completion
// signal for a turn started by the asynchronous pump: a locked snapshot of
// the recorder alone does not establish that the turn has run.
func awaitMessageRunTerminal(t *testing.T, db *store.DB, convID, messageID string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		rows, err := db.ListMessages(context.Background(), convID)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range rows {
			if m.ID != messageID {
				continue
			}
			if m.RunID != "" {
				run, err := db.GetRun(context.Background(), m.RunID)
				if err != nil {
					t.Fatal(err)
				}
				if store.RunTerminal(run.Status) {
					return
				}
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("run for message %s did not reach a terminal status within the bound", messageID)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// sendAndAwait sends a turn synchronously and returns the persisted user
// message id. Send may enqueue instead of running when another turn holds
// the lock, so the caller must still await the run.
func sendAndAwait(t *testing.T, rt *agent.Runtime, db *store.DB, convID, text string) string {
	t.Helper()
	if err := rt.Send(context.Background(), convID, text, nil); err != nil {
		t.Fatal(err)
	}
	rows, err := db.ListMessages(context.Background(), convID)
	if err != nil {
		t.Fatal(err)
	}
	for i := len(rows) - 1; i >= 0; i-- {
		if rows[i].Role == "user" && rows[i].Content == text {
			return rows[i].ID
		}
	}
	t.Fatalf("sent message %q not persisted", text)
	return ""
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

// retryWhenIdle calls RetryMessage until it is accepted or the bound
// expires. ErrTurnInProgress is the runtime's own "another turn holds the
// lock" answer and is expected right after an asynchronously pumped turn;
// any other error is returned to the caller.
func retryWhenIdle(ctx context.Context, rt *agent.Runtime, convID, messageID string) error {
	deadline := time.Now().Add(20 * time.Second)
	for {
		err := rt.RetryMessage(ctx, convID, messageID)
		switch {
		case err == nil:
			return nil
		case errors.Is(err, agent.ErrTurnInProgress) && time.Now().Before(deadline):
			time.Sleep(5 * time.Millisecond)
		default:
			return err
		}
	}
}
