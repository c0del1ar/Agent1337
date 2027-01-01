package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"agent1337/internal/gateway"
	"agent1337/internal/llm"
	"agent1337/internal/store"
)

func TestParallelChatSubmissionAndScopedStop(t *testing.T) {
	for _, test := range []struct {
		name, secondProject string
	}{
		{"same project", "Labs"},
		{"different project", "Other"},
		{"standalone", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			firstStarted := make(chan struct{})
			firstStopped := make(chan struct{})
			secondStarted := make(chan struct{})
			secondRelease := make(chan struct{})
			nextStarted := make(chan struct{})
			thirdStarted := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				var input llm.Request
				if err := json.NewDecoder(req.Body).Decode(&input); err != nil {
					t.Error(err)
					return
				}
				switch input.Messages[len(input.Messages)-1].Content {
				case "message from Labs":
					close(firstStarted)
					<-req.Context().Done()
					close(firstStopped)
				case "message from second chat":
					for _, msg := range input.Messages {
						if msg.Content == "message from Labs" || msg.Content == "follow-up in Labs" {
							t.Errorf("first chat content leaked into the second request: %q", msg.Content)
						}
					}
					close(secondStarted)
					select {
					case <-secondRelease:
						writeTextReplyFixture(w, "second chat complete", "stop")
					case <-req.Context().Done():
						t.Error("stopping first chat also canceled second chat")
					}
				case "waiting third chat":
					close(thirdStarted)
					writeTextReplyFixture(w, "third chat complete", "stop")
				case "follow-up in Labs":
					select {
					case <-thirdStarted:
					default:
						t.Error("A2 overtook a different waiting conversation")
					}
					close(nextStarted)
					writeTextReplyFixture(w, "follow-up complete", "stop")
				default:
					t.Errorf("unexpected request: %q", input.Messages[len(input.Messages)-1].Content)
					writeTextReplyFixture(w, "unexpected", "stop")
				}
			}))
			t.Cleanup(server.Close)
			rt, db, emit := newTestRuntimeWithLLM(t, server.URL)
			t.Cleanup(rt.Shutdown)
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			if err := db.SetSetting(ctx, gateway.SettingToolDeny, `".*"`); err != nil {
				t.Fatal(err)
			}
			a := mustChatForScheduler(t, db, "A", "Labs")
			b := mustChatForScheduler(t, db, "B", test.secondProject)
			c := mustChatForScheduler(t, db, "C", "")
			submit := func(id, convID, text string) {
				t.Helper()
				if _, err := rt.Submit(ctx, Submission{ID: id, ConversationID: convID, Text: text}); err != nil {
					t.Fatal(err)
				}
			}
			wait := func(signal <-chan struct{}, label string) {
				t.Helper()
				select {
				case <-signal:
				case <-ctx.Done():
					t.Fatalf("never observed %s", label)
				}
			}
			submit("a1", a.ID, "message from Labs")
			wait(firstStarted, "first request")
			submit("a2", a.ID, "follow-up in Labs")
			submit("b1", b.ID, "message from second chat")
			wait(secondStarted, "independent second request")
			if q := rt.Queue(); len(q) != 1 || q[0].ConvID != a.ID || q[0].Position != 1 {
				t.Fatalf("only A2 should wait: %+v", q)
			}
			select {
			case <-nextStarted:
				t.Fatal("A2 started while A1 was still active")
			default:
			}
			submit("c1", c.ID, "waiting third chat")
			select {
			case <-thirdStarted:
				t.Fatal("C exceeded the two-chat limit")
			default:
			}
			active := rt.ActiveChatTurn(a.ID)
			if active == nil || rt.ActiveChatTurn(b.ID) == nil {
				t.Fatal("expected both chats to own active Runs")
			}
			var stopErr error
			if test.secondProject == "" {
				stopErr = rt.StopTurn(ctx, a.ID)
			} else {
				stopErr = rt.StopRun(ctx, a.ID, active.RunID)
			}
			if stopErr != nil {
				t.Fatal(stopErr)
			}
			wait(firstStopped, "first request cancellation")
			wait(nextStarted, "follow-up request")
			close(secondRelease)
			waitForDone(t, emit, 4, "parallel turns did not settle")
			messages, err := db.ListMessages(ctx, b.ID)
			if err != nil || len(messages) != 2 || messages[1].Content != "second chat complete" {
				t.Fatalf("second chat history: %+v, %v", messages, err)
			}
		})
	}
}

func mustChatForScheduler(t *testing.T, db *store.DB, title, project string) store.Conversation {
	t.Helper()
	conv, err := db.CreateConversation(t.Context(), title, project)
	if err != nil {
		t.Fatal(fmt.Errorf("create fixture conversation: %w", err))
	}
	return conv
}

func TestQueuedAttachmentCannotChangeProviderDestination(t *testing.T) {
	srv, rec := mockQueueLLM(t)
	rt, db, emit := newTestRuntimeWithLLM(t, srv.URL)
	t.Cleanup(rt.Shutdown)
	rt.conversationLimit = 0
	conv := mustChatForScheduler(t, db, "Attachments", "")
	receipt, err := rt.Submit(t.Context(), Submission{
		ID: "attach", ConversationID: conv.ID, Text: "Read the notes",
		Inputs: []store.MessageInput{{Kind: "excerpt", Name: "notes.txt", Text: "private text"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	other, otherRec := mockQueueLLM(t)
	rt.client = func(context.Context) (*llm.Client, error) {
		return llm.New(llm.Config{BaseURL: other.URL, Model: "test"}), nil
	}
	rt.queueMu.Lock()
	rt.conversationLimit = 2
	rt.queueMu.Unlock()
	rt.dispatchQueued()
	done := waitForDone(t, emit, 1, "attachment submission did not settle")
	if done.Reason != "error" || done.UserMessageID != receipt.MessageID ||
		!strings.Contains(done.Error, "provider changed") {
		t.Fatalf("expected an explicit retry after provider change: %+v", done)
	}
	if len(otherRec.last()) != 0 || len(rec.last()) != 0 {
		t.Fatal("queued attachment was sent after changing its destination")
	}
}

func TestChatPlaybackIsBoundedAndScopedToTheActiveResponse(t *testing.T) {
	rt, _, emit := newTestRuntimeWithLLM(t, "")
	for _, conv := range []string{"a", "b"} {
		rt.activateTurn(conv, "run-"+conv, "reply-"+conv, func() {})
	}
	for i := 0; i <= maxChatPlaybackEvents; i++ {
		rt.emitLive("chat:delta", streamFragmentPayload{ConvID: "a", MsgID: "reply-a", Delta: "A"})
	}
	rt.emitLive("chat:delta", streamFragmentPayload{ConvID: "b", MsgID: "reply-b", Delta: "B"})
	rt.emitLive("chat:delta", streamFragmentPayload{ConvID: "b", MsgID: "previous-reply", Delta: "late"})
	a := rt.ActiveChatTurn("a")
	b := rt.ActiveChatTurn("b")
	if len(a.Playback) != maxChatPlaybackEvents || a.Playback[0].Sequence != 2 || len(b.Playback) != 1 {
		t.Fatalf("unexpected playback boundaries for chats A and B")
	}
	var last streamFragmentPayload
	if err := json.Unmarshal(b.Playback[0].Payload, &last); err != nil || last.Delta != "B" || last.Sequence != 1 {
		t.Fatalf("wrong B playback event: %+v, %v", last, err)
	}
	if emit.count("chat:delta") != maxChatPlaybackEvents+3 {
		t.Fatal("live delivery was altered by playback retention")
	}
	rt.deactivateTurn("a")
	if rt.ActiveChatTurn("a") != nil || len(rt.ActiveChatTurn("b").Playback) != 1 {
		t.Fatal("completion retained the wrong stream")
	}
}

func TestLegacyStopDoesNotCancelTheNextSlot(t *testing.T) {
	rt, _, _ := newTestRuntimeWithLLM(t, "")
	first, endFirst, err := rt.tryStartTurn(t.Context(), "chat")
	if err != nil {
		t.Fatal(err)
	}
	var next context.Context
	var endNext func()
	var nextErr error
	rt.activateTurn("chat", "run-one", "reply-one", func() {
		// Force the first slot to finish before Stop returns from this
		// callback. The next slot must never become that Stop's target.
		endFirst()
		next, endNext, nextErr = rt.tryStartTurn(t.Context(), "chat")
	})
	t.Cleanup(func() {
		rt.deactivateTurn("chat")
		if endNext != nil {
			endNext()
		}
	})
	if err := rt.StopTurn(t.Context(), "chat"); err != nil {
		t.Fatal(err)
	}
	if first.Err() != context.Canceled || nextErr != nil {
		t.Fatalf("first slot not replaced: first=%v next=%v", first.Err(), nextErr)
	}
	if next.Err() != nil {
		t.Fatalf("Stop also canceled the next slot: %v", next.Err())
	}
}
