package agent

// Vision (PLAN/13 §5 #4): attachment bergambar masuk konteks sebagai
// part image_url pada pesan user giliran ini. Pemutaran ulang riwayat
// TIDAK mengirim ulang gambarnya — image turn-scoped; giliran berikutnya
// hanya melihat teks.

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/llm"
	"agent1337/internal/providerapi"
	"agent1337/internal/store"
)

// tinyPNG secukupnya untuk test — byte header PNG sah, tidak pernah
// didekode di sini (hanya di-encode base64).
var tinyPNG = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDRtest")

func writeTestImage(t *testing.T, name string) store.Attachment {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, tinyPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	return store.Attachment{
		ID: "a_test", Filename: name, Path: path,
		SHA256: "x", SizeBytes: int64(len(tinyPNG)), Kind: "image",
	}
}

func TestBuildContextImageAttachmentBecomesImagePart(t *testing.T) {
	_, db, _ := newCompactionRuntime(t, "")
	ctx := context.Background()
	conv, _ := db.CreateConversation(ctx, "vision", "")
	att := writeTestImage(t, "shot.png")

	msgs, err := BuildContext(context.Background(), db, conv.ID, "what is this?", []store.Attachment{att}, nil)
	if err != nil {
		t.Fatalf("BuildContext: %v", err)
	}
	last := msgs[len(msgs)-1]
	if last.Role != "user" {
		t.Fatalf("pesan terakhir role = %s, ingin user", last.Role)
	}
	if len(last.Images) != 1 || !strings.HasPrefix(last.Images[0], "data:image/png;base64,") {
		t.Fatalf("images = %v, ingin satu data URI png", last.Images)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(last.Images[0], "data:image/png;base64,"))
	if err != nil || string(raw) != string(tinyPNG) {
		t.Errorf("data URI tidak memuat isi file utuh: %v", err)
	}
	if !strings.Contains(last.Content, `attached image "shot.png"`) {
		t.Errorf("teks tidak menyebut gambar: %s", last.Content)
	}
}

func TestBuildContextImageErrorsOnUnsupportedFormat(t *testing.T) {
	_, db, _ := newCompactionRuntime(t, "")
	ctx := context.Background()
	conv, _ := db.CreateConversation(ctx, "vision-bad", "")
	att := writeTestImage(t, "shot.bmp") // ekstensi tidak didukung

	if _, err := BuildContext(context.Background(), db, conv.ID, "x", []store.Attachment{att}, nil); err == nil {
		t.Fatal("BuildContext harus gagal untuk format gambar yang tidak didukung")
	}
}

func TestBuildContextHistoryDoesNotResendImages(t *testing.T) {
	_, db, _ := newCompactionRuntime(t, "")
	ctx := context.Background()
	conv, _ := db.CreateConversation(ctx, "vision-replay", "")
	att := writeTestImage(t, "shot.png")

	// Giliran 1: gambar terkirim. Persist seperti sendLocked.
	msg := store.Message{
		ID: "m_vision1", ConversationID: conv.ID, Role: "user",
		Content: "what is this?", Attachments: []string{att.ID},
	}
	if err := db.InsertMessage(ctx, msg); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertAttachment(ctx, att); err != nil {
		t.Fatal(err)
	}
	msgs, err := BuildContext(context.Background(), db, conv.ID, "what is this?", []store.Attachment{att}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs[len(msgs)-1].Images) != 1 {
		t.Fatal("giliran ini harus membawa gambar")
	}

	// Giliran 2 tanpa attachment baru: riwayat diputar ulang sebagai teks,
	// tidak ada part image yang dikirim ulang.
	msgs2, err := BuildContext(context.Background(), db, conv.ID, "summarize the plan", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i, m := range msgs2 {
		if len(m.Images) > 0 {
			t.Errorf("pesan[%d] membawa gambar saat pemutaran ulang riwayat — image harus turn-scoped", i)
		}
	}
}

func TestApprovedImageRejectsChangedContentDuringRetry(t *testing.T) {
	rt, db, _ := newCompactionRuntime(t, "")
	ctx := t.Context()
	conversation, err := db.CreateConversation(ctx, "Diagram notes", "")
	if err != nil {
		t.Fatal(err)
	}
	image := writeTestImage(t, "diagram.png")
	image.SHA256 = fmt.Sprintf("%x", sha256.Sum256(tinyPNG))
	message := store.Message{
		ID: "image-message", ConversationID: conversation.ID, Role: "user", Content: "Describe the diagram",
		SubmissionID: "approved-image", Attachments: []string{image.ID},
		Inputs: []store.MessageInput{{ID: image.ID, Name: image.Filename, Kind: "image"}},
	}
	if err := db.InsertMessage(ctx, message); err != nil {
		t.Fatal(err)
	}
	attached := []store.Attachment{image}
	budget := llm.ChatInputBudget(0)
	msgs, _, err := rt.prepareChatContext(ctx, rt.testSummaryClient(), conversation.ID, message.Content, attached, message.ID, budget, false)
	if err != nil || len(msgs) == 0 || len(msgs[len(msgs)-1].Images) != 1 {
		t.Fatalf("approved image was not prepared: %v", err)
	}
	if err := os.WriteFile(image.Path, []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDRedit"), 0o644); err != nil {
		t.Fatal(err)
	}
	msgs, _, err = rt.prepareChatContext(ctx, rt.testSummaryClient(), conversation.ID, message.Content, attached, message.ID, budget, false)
	if !errors.Is(err, errChatImageChanged) || len(msgs) != 0 {
		t.Fatalf("retry accepted modified image content: %v", err)
	}
	if err := os.Remove(image.Path); err != nil {
		t.Fatal(err)
	}
	msgs, _, err = rt.prepareChatContext(ctx, rt.testSummaryClient(), conversation.ID, message.Content, attached, message.ID, budget, false)
	if !errors.Is(err, errChatImageUnavailable) || len(msgs) != 0 {
		t.Fatalf("retry accepted a missing image: %v", err)
	}
}

func TestRetryBlocksAnImageWhenTheSelectedModelRejectsIt(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("the provider received a request for an unsupported image")
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()
	rt, db, events := newTestRuntimeWithLLM(t, server.URL)
	rt.client = func(context.Context) (*llm.Client, error) {
		return llm.New(llm.Config{
			BaseURL: server.URL, Model: "text-only", ImageInput: providerapi.ImageUnsupported,
		}), nil
	}
	ctx := t.Context()
	conversation, err := db.CreateConversation(ctx, "Diagram notes", "")
	if err != nil {
		t.Fatal(err)
	}
	image := writeTestImage(t, "diagram.png")
	image.SHA256 = fmt.Sprintf("%x", sha256.Sum256(tinyPNG))
	if err := db.InsertAttachment(ctx, image); err != nil {
		t.Fatal(err)
	}
	message := store.Message{
		ID: "image-message", ConversationID: conversation.ID, Role: "user", Content: "Describe the diagram",
		SubmissionID: "approved-image", SubmissionState: "failed", Attachments: []string{image.ID},
		Inputs: []store.MessageInput{{ID: image.ID, Name: image.Filename, Kind: "image"}},
	}
	if err := db.InsertMessage(ctx, message); err != nil {
		t.Fatal(err)
	}
	if err := rt.RetryMessage(ctx, conversation.ID, message.ID); err != nil {
		t.Fatal(err)
	}
	if reasons := doneReasons(events); len(reasons) != 1 || reasons[0] != "error" {
		t.Fatalf("unexpected terminal reasons: %v", reasons)
	}
	rows, err := db.ListMessages(ctx, conversation.ID)
	if err != nil || len(rows) != 2 || !strings.Contains(rows[1].Content, "does not accept images") {
		t.Fatalf("image rejection was not stored: %+v, %v", rows, err)
	}
}
