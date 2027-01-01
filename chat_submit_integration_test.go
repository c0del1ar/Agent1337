package main

import (
	"context"
	"encoding/hex"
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

// composerSubmissionCase adalah satu pilihan Composer dari fixture BERSAMA
// yang juga dibaca ComposerSubmission.test.tsx (frontend). Data konkret —
// teks, jumlah byte, flag truncated — dipakai kedua sisi, bukan hanya regex
// label.
type composerSubmissionCase struct {
	Filename      string   `json:"filename"`
	FileText      string   `json:"fileText"`
	ApprovedText  string   `json:"approvedText"`
	FileBytes     int      `json:"fileBytes"`
	SizeBytes     int      `json:"sizeBytes"`
	Truncated     bool     `json:"truncated"`
	ExpectedKind  string   `json:"expectedKind"`
	ImageParts    *int     `json:"imageParts"`
	MustNotAppear []string `json:"mustNotAppear"`
}

// composerSubmissionImage is the shared image identity: the same bytes Go
// writes to disk and the same size both frontend tests render.
type composerSubmissionImage struct {
	Filename  string `json:"filename"`
	SizeBytes int    `json:"sizeBytes"`
	BytesHex  string `json:"bytesHex"`
}

type composerSubmissionFixture struct {
	MaxExcerptBytes int                               `json:"maxExcerptBytes"`
	Image           composerSubmissionImage           `json:"image"`
	Cases           map[string]composerSubmissionCase `json:"cases"`
}

// loadComposerSubmission memuat kontrak pengiriman yang SAMA dengan yang
// dibuktikan ComposerSubmission.test.tsx: komponen Composer asli di-render,
// checkbox asli diklik, dan payload chatSubmit ditangkap di batas Wails. Go
// mengirim byte yang sama dan mencocokkan teks yang DIDEKODE persis.
func loadComposerSubmission(t *testing.T) composerSubmissionFixture {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("frontend", "src", "test", "testdata", "composer_submission.json"))
	if err != nil {
		t.Fatalf("composer submission fixture: %v — it is pinned to the real Composer by ComposerSubmission.test.tsx", err)
	}
	var f composerSubmissionFixture
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	if f.MaxExcerptBytes != maxChatExcerpt {
		t.Fatalf("fixture maxExcerptBytes=%d does not match the backend's maxChatExcerpt=%d", f.MaxExcerptBytes, maxChatExcerpt)
	}
	imageBytes, err := hex.DecodeString(f.Image.BytesHex)
	if err != nil || len(imageBytes) != f.Image.SizeBytes {
		t.Fatalf("fixture image bytesHex decodes to %d bytes (err=%v), want %d", len(imageBytes), err, f.Image.SizeBytes)
	}
	for _, k := range []string{"full_text_on", "excerpt_on", "text_off", "image_on", "image_off"} {
		c, ok := f.Cases[k]
		if !ok {
			t.Fatalf("fixture lacks %q (have %v)", k, f.Cases)
		}
		if c.SizeBytes <= 0 {
			t.Fatalf("fixture %q lacks sizeBytes", k)
		}
		if strings.HasSuffix(c.Filename, ".png") && (c.Filename != f.Image.Filename || c.SizeBytes != f.Image.SizeBytes) {
			t.Fatalf("image case %q inconsistent with fixture image %q (%d bytes)", k, f.Image.Filename, f.Image.SizeBytes)
		}
	}
	return f
}

// chatHarness bundles the real app wiring the integration tests share: a
// temporary workspace, store, audit log, task manager, gateway, loopback
// provider, runtime and the App bridge. Every field is the real object;
// nothing is stubbed except the provider endpoint (a local loopback).
type chatHarness struct {
	root     string
	ctx      context.Context
	db       *store.DB
	gw       *gateway.Gateway
	rt       *agent.Runtime
	app      *App
	recorder *chatRecorder
}

// newChatHarness sets all of that up in a fresh temporary workspace.
func newChatHarness(t *testing.T) *chatHarness {
	t.Helper()
	return newChatHarnessAt(t, t.TempDir())
}

// newChatHarnessAt is newChatHarness for a caller-chosen root (for example
// one whose path contains characters json.Marshal escapes).
func newChatHarnessAt(t *testing.T, root string) *chatHarness {
	t.Helper()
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
	return &chatHarness{root: root, ctx: ctx, db: db, gw: gw, rt: rt, app: app, recorder: recorder}
}

// TestComposerDisclosureMatchesProviderPayloadAndReopenedReceipt: bukti
// integrasi untuk jalur submit nyata, untuk SETIAP pilihan Composer. Data
// konkret (teks yang disetujui, byte, flag truncated, jumlah image part)
// berasal dari fixture BERSAMA dengan ComposerSubmission.test.tsx, yang
// menjalankan Composer asli sampai batas Wails. Lampiran didaftarkan lewat
// registerAttachment, divalidasi dan dipersist lewat ChatSubmit, dikirim ke
// loopback provider, lalu percakapan dibuka ulang lewat ConversationGet.
// Teks yang diterima provider dicocokkan PERSIS dengan teks yang disetujui —
// bukan sekadar potongan.
func TestComposerDisclosureMatchesProviderPayloadAndReopenedReceipt(t *testing.T) {
	fixture := loadComposerSubmission(t)
	imageBytes, err := hex.DecodeString(fixture.Image.BytesHex)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"full_text_on", "excerpt_on", "text_off", "image_on", "image_off"} {
		c := fixture.Cases[name]
		t.Run(name, func(t *testing.T) {
			h := newChatHarness(t)
			root, ctx, db, app, recorder := h.root, h.ctx, h.db, h.app, h.recorder
			conv, err := db.CreateConversation(ctx, "Composer "+name, "")
			if err != nil {
				t.Fatal(err)
			}

			// The fixture's file on disk — the same bytes the frontend test uses.
			path := filepath.Join(root, c.Filename)
			fileBody := c.FileText
			if strings.HasSuffix(c.Filename, ".png") {
				fileBody = string(imageBytes)
			}
			if err := os.WriteFile(path, []byte(fileBody), 0600); err != nil {
				t.Fatal(err)
			}
			kind := "sample"
			if strings.HasSuffix(c.Filename, ".png") {
				kind = "image"
			}
			att, err := app.registerAttachment(path, kind)
			if err != nil {
				t.Fatalf("register %s: %v", c.Filename, err)
			}
			if att.SizeBytes != int64(c.SizeBytes) {
				t.Fatalf("%s registered size=%d, fixture sizeBytes=%d", c.Filename, att.SizeBytes, c.SizeBytes)
			}

			// Build the submission EXACTLY as the real Composer does (see
			// Composer.tsx inputs useMemo): an excerpt with its text and the
			// truncated flag always present; an explicit reference; an image.
			var inputs []store.MessageInput
			switch c.ExpectedKind {
			case "excerpt":
				// The backend's own excerpt must match the fixture's approved text.
				if att.ExcerptTruncated != c.Truncated {
					t.Fatalf("%s: backend ExcerptTruncated=%t, fixture truncated=%t", c.Filename, att.ExcerptTruncated, c.Truncated)
				}
				if att.Excerpt != c.FileText[:min(len(c.FileText), fixture.MaxExcerptBytes)] {
					t.Fatalf("%s: backend excerpt differs from the fixture's first %d bytes", c.Filename, fixture.MaxExcerptBytes)
				}
				inputs = []store.MessageInput{{
					ID: att.ID, Name: c.Filename, Kind: "excerpt",
					Text: att.Excerpt, Truncated: c.Truncated,
				}}
			case "reference":
				// Include text off / Send image off: the real Composer sends an
				// explicit reference input, not an omitted one.
				inputs = []store.MessageInput{{ID: att.ID, Name: c.Filename, Kind: "reference"}}
			case "image":
				inputs = []store.MessageInput{{ID: att.ID, Name: c.Filename, Kind: "image"}}
			default:
				t.Fatalf("unknown expectedKind %q", c.ExpectedKind)
			}
			const userText = "Use the attached file."
			receipt, err := app.ChatSubmit(agent.Submission{
				ID: "stable-submission", ConversationID: conv.ID, Text: userText,
				AttachmentIDs: []string{att.ID}, Inputs: inputs,
			})
			if err != nil {
				t.Fatalf("ChatSubmit: %v", err)
			}
			awaitMessageRunTerminal(t, db, conv.ID, receipt.MessageID)

			// 1. The DECODED provider request agrees with the approved text
			//    exactly — not a fragment, not "some line".
			all := recorder.snapshot()
			if len(all) != 1 {
				t.Fatalf("provider received %d requests, want 1", len(all))
			}
			req := decodeRequest(t, all[0])
			decoded := req.text()
			wantImages := 0
			if c.ImageParts != nil {
				wantImages = *c.ImageParts
			}
			if req.images != wantImages {
				t.Fatalf("provider received %d image parts, want %d", req.images, wantImages)
			}
			for _, bad := range c.MustNotAppear {
				if strings.Contains(decoded, bad) {
					t.Fatalf("%s was present in the decoded provider request; it must not be sent", bad)
				}
			}
			if c.ExpectedKind == "excerpt" {
				// The exact approved block, with its byte count, appears once.
				block := fmt.Sprintf("User-provided excerpt from %q (%d bytes):\n%s", c.Filename, len(c.ApprovedText), c.ApprovedText)
				if c.ApprovedText == "" {
					// fixture may omit approvedText for the truncated case; derive it
					block = fmt.Sprintf("User-provided excerpt from %q (%d bytes):\n%s", c.Filename, fixture.MaxExcerptBytes, c.FileText[:fixture.MaxExcerptBytes])
				}
				if strings.Count(decoded, block) != 1 {
					t.Fatalf("decoded request does not contain the exact approved excerpt block (count=%d)", strings.Count(decoded, block))
				}
				if c.ApprovedText != "" && !strings.Contains(decoded, c.ApprovedText) {
					t.Fatal("approved text missing from decoded provider request")
				}
			} else {
				if !strings.Contains(decoded, c.Filename) {
					t.Fatalf("%s was not named in the decoded provider request", c.Filename)
				}
			}

			// 2. The reopened conversation agrees with the choice: same kind,
			//    same exact text, same truncated flag, same visible receipt.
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
			var reopened *store.MessageInput
			for i := range user.Inputs {
				if user.Inputs[i].ID == att.ID {
					reopened = &user.Inputs[i]
				}
			}
			if reopened == nil {
				t.Fatalf("no reopened input for %s", c.Filename)
			}
			if reopened.ID != att.ID {
				t.Fatalf("reopened input id=%q, want attachment id %q", reopened.ID, att.ID)
			}
			if reopened.Kind != c.ExpectedKind {
				t.Fatalf("reopened kind=%q, want %q", reopened.Kind, c.ExpectedKind)
			}
			if reopened.Name != c.Filename {
				t.Fatalf("reopened name=%q, want %q", reopened.Name, c.Filename)
			}
			if c.ExpectedKind == "excerpt" {
				want := c.ApprovedText
				if want == "" {
					want = c.FileText[:fixture.MaxExcerptBytes]
				}
				if reopened.Text != want {
					t.Fatalf("reopened input text differs from the approved excerpt (%d vs %d bytes)", len(reopened.Text), len(want))
				}
				if reopened.Truncated != c.Truncated {
					t.Fatalf("reopened truncated=%t, want %t", reopened.Truncated, c.Truncated)
				}
			} else if reopened.Text != "" {
				t.Fatalf("reopened %s input carried text (%d bytes); it must carry none", c.ExpectedKind, len(reopened.Text))
			}
			var receiptRow *store.AttachmentReceipt
			for i := range detail.AttachmentReceipts {
				if detail.AttachmentReceipts[i].ID == att.ID {
					receiptRow = &detail.AttachmentReceipts[i]
				}
			}
			if receiptRow == nil {
				t.Fatalf("attachment receipt for %s (%s) missing on reopen", c.Filename, att.ID)
			}
			if receiptRow.Name != c.Filename {
				t.Fatalf("attachment receipt name=%q, want %q", receiptRow.Name, c.Filename)
			}
			if receiptRow.SizeBytes != int64(c.SizeBytes) {
				t.Fatalf("attachment receipt size=%d, want %d", receiptRow.SizeBytes, c.SizeBytes)
			}
		})
	}
}

// TestSelectedImageIsSentOnlyInItsOwnTurn: gambar yang dipilih dengan
// Send image dikirim TEPAT di giliran yang memilihnya — dan di tidak ada
// giliran lain. Setiap permintaan provider diperiksa, jadi bytes gambar yang
// dikirim ulang ke riwayat giliran berikutnya akan tertangkap. Ini juga
// membuktikan urutannya: giliran gambar HARUS mendahului giliran berikutnya,
// jika tidak klaim "tidak dikirim ulang" tidak bermakna.
func TestSelectedImageIsSentOnlyInItsOwnTurn(t *testing.T) {
	h := newChatHarness(t)
	root, ctx, db, app, recorder := h.root, h.ctx, h.db, h.app, h.recorder
	conv, err := db.CreateConversation(ctx, "Image turns", "")
	if err != nil {
		t.Fatal(err)
	}
	pngPath := filepath.Join(root, "figure.png")
	if err := os.WriteFile(pngPath, []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDRtest"), 0600); err != nil {
		t.Fatal(err)
	}
	figure, err := app.registerAttachment(pngPath, "image")
	if err != nil {
		t.Fatal(err)
	}

	const ownPrompt = "Use the attached figure."
	receipt, err := app.ChatSubmit(agent.Submission{
		ID: "stable-submission", ConversationID: conv.ID, Text: ownPrompt,
		AttachmentIDs: []string{figure.ID},
		Inputs:        []store.MessageInput{{ID: figure.ID, Kind: "image"}},
	})
	if err != nil {
		t.Fatalf("ChatSubmit: %v", err)
	}
	// ChatSubmit starts an asynchronous pump: returning does NOT mean the turn
	// ran. Establish completion explicitly before sending the next turn.
	awaitMessageRunTerminal(t, db, conv.ID, receipt.MessageID)
	const laterPrompt = "Thanks, that is all for now."
	sendAndAwait(t, h.rt, db, conv.ID, laterPrompt)

	all := recorder.snapshot()
	if len(all) != 2 {
		t.Fatalf("provider received %d requests, want the image turn and the later turn", len(all))
	}
	// Identify each turn by its OWN user message (the last user message in the
	// request). Earlier text also appears in later requests as history, so a
	// plain substring search would mislabel them. The context builder appends
	// attachment announcements after the prompt, hence the prefix match.
	var imageTurn, laterTurn *capturedChatRequest
	imageAt := -1
	for i := range all {
		own := lastUserText(all[i].body)
		switch {
		case strings.HasPrefix(own, ownPrompt):
			imageTurn, imageAt = &all[i], i
		case strings.HasPrefix(own, laterPrompt):
			laterTurn = &all[i]
		}
	}
	if imageTurn == nil || laterTurn == nil {
		t.Fatalf("could not identify both turns among %d requests", len(all))
	}
	// The image turn PRECEDES the later turn: that is what makes "not re-sent
	// later" a real claim.
	if imageAt != 0 {
		t.Fatalf("the image turn ran at position %d, want 0 (before the later turn)", imageAt)
	}
	if imageTurn.images != 1 {
		t.Fatalf("the Send image turn carries %d image parts, want 1", imageTurn.images)
	}
	if laterTurn.images != 0 {
		t.Fatalf("the later turn carries %d image parts: earlier image bytes were re-sent into a later turn's history", laterTurn.images)
	}
	var total int
	for i, r := range all {
		total += r.images
		if i != imageAt && r.images != 0 {
			t.Fatalf("request %d carries %d image parts outside the Send image turn", i, r.images)
		}
	}
	if total != 1 {
		t.Fatalf("image bytes appeared %d times across all requests, want exactly 1", total)
	}
}

// TestChangedOrMissingImageIsRejectedOnRetry: gambar yang berubah atau
// hilang setelah disertakan ditolak saat pesan yang sama dicoba ulang
// lewat jalur retry nyata (RetryMessage → sendLocked → context). Tidak ada
// bytes gambar yang dikirim ke provider.
func TestChangedOrMissingImageIsRejectedOnRetry(t *testing.T) {
	h := newChatHarness(t)
	root, ctx, db, app, recorder, rt := h.root, h.ctx, h.db, h.app, h.recorder, h.rt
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

// sendAndAwait sends a turn, waits until the run linked to that message
// reaches a terminal status, and returns the persisted user message id. Send
// may enqueue instead of running when another turn holds the lock, so the
// wait is what makes the name true; provider requests for the turn have
// landed by the time it returns.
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
			awaitMessageRunTerminal(t, db, convID, rows[i].ID)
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

// decodedRequest is the provider request body after JSON decoding, with
// every message's text content resolved. Raw-body substring checks are not
// portable: Go's json.Marshal HTML-escapes &, < and > as \u00XX and Windows
// paths arrive with doubled backslashes, so a path is only ever compared on
// DECODED text.
type decodedRequest struct {
	raw      string
	messages []decodedMessage
	images   int
}

type decodedMessage struct {
	role    string
	content string // concatenation of every text part
}

// decodeRequest parses a captured body. Text parts of array-form content are
// joined; image parts are counted, not decoded.
func decodeRequest(t *testing.T, c capturedChatRequest) decodedRequest {
	t.Helper()
	var req struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(c.body), &req); err != nil {
		t.Fatalf("provider body is not valid JSON: %v", err)
	}
	out := decodedRequest{raw: c.body, images: c.images}
	for _, m := range req.Messages {
		dm := decodedMessage{role: m.Role}
		var asString string
		if err := json.Unmarshal(m.Content, &asString); err == nil {
			dm.content = asString
		} else {
			var parts []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}
			if err := json.Unmarshal(m.Content, &parts); err != nil {
				t.Fatalf("message content is neither a string nor an array of parts: %v", err)
			}
			for _, p := range parts {
				if p.Type == "text" {
					dm.content += p.Text
				}
			}
		}
		out.messages = append(out.messages, dm)
	}
	return out
}

// text returns every message's decoded content joined with a separator, so a
// check can assert on the whole request without caring where a string sits.
func (r decodedRequest) text() string {
	parts := make([]string, len(r.messages))
	for i, m := range r.messages {
		parts[i] = m.role + "\x00" + m.content
	}
	return strings.Join(parts, "\x01")
}

// TestDecodedRequestRecoversEscapedCharacters: karakter yang di-escape JSON
// oleh encoding/json (Ia memakai escaping HTML default: & < > menjadi
// \u0026 \u003c \u003e) dan backslash path Windows harus pulih persis
// setelah decodeRequest. Karakter ini TIDAK dipakai di nama folder nyata
// karena '<' '>' bukan nama yang sah di Win32; ini contoh JSON in-memory.
func TestDecodedRequestRecoversEscapedCharacters(t *testing.T) {
	original := "--- C:\\work\\temp&root <prod> \"quoted\" ---\n"
	bodyBytes, err := json.Marshal(map[string]any{
		"messages": []map[string]any{{"role": "user", "content": original}},
	})
	if err != nil {
		t.Fatal(err)
	}
	body := string(bodyBytes)
	// json.Marshal HTML-escapes these; the raw body no longer contains the
	// literal characters, which is exactly why comparisons must be decoded.
	if !strings.Contains(body, `\u0026`) || !strings.Contains(body, `\u003c`) || !strings.Contains(body, `\\`) {
		t.Fatalf("fixture did not JSON-escape the characters as expected: %s", body)
	}
	decoded := decodeRequest(t, capturedChatRequest{body: body})
	if got := decoded.messages[0].content; got != original {
		t.Fatalf("decoded content = %q, want %q", got, original)
	}
}

// TestProviderBoundaryMatchesDocumentedDisclosure: setiap baris tabel
// "Provider boundary" (DESIGN/SECURITY.md §7) diperiksa terhadap body
// permintaan yang BENAR-BENAR dikirim, setelah DIDEKODE. Dokumen tidak boleh
// menyatakan "tidak pernah dikirim" untuk sesuatu yang dikirim, dan tidak
// boleh menyembunyikan sesuatu yang dikirim. Fixture sintetis; tidak ada data
// user. Folder kerja memakai '&' dan spasi — keduanya valid di Win32 dan
// keduanya cukup untuk membuktikan perbandingan path tidak boleh lewat body
// mentah (json.Marshal meng-escape '&' menjadi \u0026). Karakter ter-escape
// lain ('<', '>', '"', backslash) diuji di TestDecodedRequestRecoversEscaped
// Characters tanpa membuat direktori dengan nama yang tidak valid di Windows.
func TestProviderBoundaryMatchesDocumentedDisclosure(t *testing.T) {
	// A root whose path contains characters json.Marshal escapes. Decoding
	// must recover the path exactly; a raw-body search cannot.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	escaped := filepath.Join(root, "temp&root prod area")
	if err := os.Mkdir(escaped, 0700); err != nil {
		t.Fatal(err)
	}
	root = escaped

	h := newChatHarnessAt(t, root)
	ctx, db, app, recorder := h.ctx, h.db, h.app, h.recorder

	// Every file creation is checked: a silently missing file would make a
	// "content was not sent" assertion pass for the wrong reason.
	const instrMarker = "TEAM-RULE-MARKER: always cite evidence."
	write := func(name, body string) string {
		t.Helper()
		p := filepath.Join(root, name)
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		return p
	}
	instrPath := write("AGENTS.md", instrMarker+"\n")
	write("notes.md", "INCLUDED-TEXT-MARKER\n")
	write("secret.md", "REFERENCE-CONTENT-MARKER must stay local.\n")
	write("figure.png", "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDRtest")
	write("hosts.txt", "10.0.0.1\n10.0.0.2\n")
	if err := os.Mkdir(filepath.Join(root, "proj"), 0700); err != nil {
		t.Fatal(err)
	}
	register := func(name, kind string) *AttachmentInfo {
		t.Helper()
		a, err := app.registerAttachment(filepath.Join(root, name), kind)
		if err != nil {
			t.Fatalf("register %s as %s: %v", name, kind, err)
		}
		return a
	}
	notes := register("notes.md", "sample")
	secret := register("secret.md", "sample")
	figure := register("figure.png", "image")
	hosts := register("hosts.txt", "targets")
	proj := register("proj", "folder")

	conv, err := db.CreateConversation(ctx, "Boundary", "")
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := app.ChatSubmit(agent.Submission{
		ID: "stable-submission", ConversationID: conv.ID, Text: "probe",
		AttachmentIDs: []string{notes.ID, secret.ID, figure.ID, hosts.ID, proj.ID},
		// Include text ON for notes only; Send image OFF.
		Inputs: []store.MessageInput{{ID: notes.ID, Kind: "excerpt", Text: notes.Excerpt}},
	})
	if err != nil {
		t.Fatalf("ChatSubmit: %v", err)
	}
	awaitMessageRunTerminal(t, db, conv.ID, receipt.MessageID)

	// Reopen the conversation: the folder submission carries a matching
	// attachment receipt with its ID, name and folder flag.
	detail, err := app.ConversationGet(conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	var folderReceipt *store.AttachmentReceipt
	for i := range detail.AttachmentReceipts {
		if detail.AttachmentReceipts[i].ID == proj.ID {
			folderReceipt = &detail.AttachmentReceipts[i]
		}
	}
	if folderReceipt == nil {
		t.Fatalf("folder receipt %q (%s) missing on reopen (have %v)", proj.Filename, proj.ID, detail.AttachmentReceipts)
	}
	if folderReceipt.Name != proj.Filename || !folderReceipt.Folder {
		t.Fatalf("folder receipt = %+v, want name=%q folder=true", *folderReceipt, proj.Filename)
	}
	var folderInput *store.MessageInput
	for i := range detail.Messages {
		if detail.Messages[i].ID != receipt.MessageID {
			continue
		}
		for j := range detail.Messages[i].Inputs {
			if detail.Messages[i].Inputs[j].ID == proj.ID {
				folderInput = &detail.Messages[i].Inputs[j]
			}
		}
	}
	if folderInput == nil || folderInput.Kind != "reference" || folderInput.Name != proj.Filename {
		t.Fatalf("reopened folder input = %+v, want kind=reference name=%q", folderInput, proj.Filename)
	}

	all := recorder.snapshot()
	if len(all) != 1 {
		t.Fatalf("provider received %d requests, want 1", len(all))
	}
	req := decodeRequest(t, all[0])
	text := req.text()

	// Locate the sections so each assertion is about the RIGHT message, not
	// just "somewhere in the body".
	var instruction, current *decodedMessage
	for i := range req.messages {
		m := &req.messages[i]
		switch {
		case strings.Contains(m.content, "PROJECT INSTRUCTIONS"):
			instruction = m
		case strings.HasPrefix(m.content, "probe"):
			current = m
		}
	}
	if instruction == nil || current == nil {
		t.Fatalf("could not identify the instruction and current-user messages among %d", len(req.messages))
	}

	// Project instructions: content AND the absolute path header are sent.
	// Compare the path the product would canonically use, on decoded text.
	canonicalInstr, err := filepath.EvalSymlinks(instrPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(instruction.content, instrMarker) {
		t.Fatal("project instruction content was not sent (docs say it is)")
	}
	if !strings.Contains(instruction.content, "--- "+canonicalInstr+" ---") {
		t.Fatalf("project instruction ABSOLUTE PATH header was not sent (docs say it is); want %q in %q", canonicalInstr, instruction.content)
	}

	// Text file, Include text on: approved excerpt + filename + size + id.
	if !strings.Contains(current.content, "INCLUDED-TEXT-MARKER") || !strings.Contains(current.content, "notes.md") ||
		!strings.Contains(current.content, "att:"+notes.ID) {
		t.Fatal("Include text on: excerpt/filename/attachment id missing")
	}
	// Text file, Include text off: filename + size + id, NO content.
	if !strings.Contains(current.content, "secret.md") || !strings.Contains(current.content, "att:"+secret.ID) {
		t.Fatal("Include text off: filename/attachment id missing")
	}
	if strings.Contains(text, "REFERENCE-CONTENT-MARKER") {
		t.Fatal("Include text off: file content was sent (docs say never)")
	}
	// Image, Send image off: filename only; no bytes.
	if !strings.Contains(current.content, "figure.png") {
		t.Fatal("Send image off: filename missing")
	}
	if req.images != 0 || strings.Contains(req.raw, "data:image") {
		t.Fatal("Send image off: image bytes were sent (docs say never)")
	}
	// Target list: filename + entry count; contents are NOT sent as text.
	if !strings.Contains(current.content, "hosts.txt") || !strings.Contains(current.content, "(2 entries)") {
		t.Fatal("Target list: filename/entry count missing")
	}
	if strings.Contains(text, "10.0.0.1") {
		t.Fatal("Target list: contents were sent as text (docs say the gateway reads them)")
	}
	// Folder: the exact announcement line, by name only. A bare substring
	// "proj" would also match the word "project" in the instructions.
	const folderLine = `- attached FOLDER "proj" — your file tools work inside it`
	if !strings.Contains(current.content, folderLine) {
		t.Fatalf("Folder: announcement line missing; current message:\n%s", current.content)
	}
	if strings.Contains(current.content, `attached FOLDER "`+proj.Path) {
		t.Fatalf("Folder: announcement carries the absolute path %q", proj.Path)
	}

	// Absolute paths: the ONLY one anywhere in the decoded request is the
	// instruction header. No attachment's canonical path is ever sent, and
	// the workspace root appears exactly once.
	for _, a := range []*AttachmentInfo{notes, secret, figure, hosts, proj} {
		if a.Path != "" && strings.Contains(text, a.Path) {
			t.Fatalf("attachment %s leaked its absolute path %q", a.Filename, a.Path)
		}
	}
	// The folder's path ends at the root's child, so the ROOT itself is a
	// prefix of it; count the root in messages other than the header only.
	for i := range req.messages {
		if &req.messages[i] == instruction {
			continue
		}
		if strings.Contains(req.messages[i].content, root) {
			t.Fatalf("message %d [%s] carries the workspace root outside the instruction header", i, req.messages[i].role)
		}
	}
	if n := strings.Count(instruction.content, root); n != 1 {
		t.Fatalf("the workspace root appears %d times in the instruction header, want exactly 1", n)
	}
	// Decoding really recovered the escaped characters: the raw body cannot
	// contain the literal '&' path, the decoded text does.
	if strings.Contains(req.raw, root) && strings.Contains(root, "&") {
		t.Fatalf("expected json.Marshal to escape '&' in the raw body; raw search would have been misleading")
	}
}
