package agent

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"agent1337/internal/store"
)

type unsavedResponse struct {
	message store.Message
	status  string
}

func (r *Runtime) keepUnsavedResponse(message store.Message, status string) {
	r.responseMu.Lock()
	defer r.responseMu.Unlock()
	if r.unsavedResponses == nil {
		r.unsavedResponses = make(map[string]unsavedResponse)
	}
	r.unsavedResponses[message.ID] = unsavedResponse{message: message, status: status}
}

func (r *Runtime) RetryChatResponseSave(ctx context.Context, convID, messageID string) error {
	r.responseMu.Lock()
	defer r.responseMu.Unlock()
	pending, ok := r.unsavedResponses[messageID]
	if !ok || pending.message.ConversationID != convID {
		return fmt.Errorf("the unsaved response is no longer available")
	}
	if err := r.runs.CommitChatResponse(ctx, pending.message, pending.status); err != nil {
		return fmt.Errorf("could not save the response")
	}
	delete(r.unsavedResponses, messageID)
	r.emitDone(donePayload{ConvID: convID, RunID: pending.message.RunID, MsgID: messageID, Reason: pending.message.ResponseState})
	return nil
}

func (r *Runtime) DropUnsavedChatResponses(convID string) {
	r.responseMu.Lock()
	defer r.responseMu.Unlock()
	for id, pending := range r.unsavedResponses {
		if pending.message.ConversationID == convID {
			delete(r.unsavedResponses, id)
		}
	}
}

func (r *Runtime) UnsavedChatResponses(convID string) []store.Message {
	r.responseMu.Lock()
	defer r.responseMu.Unlock()
	var messages []store.Message
	for _, pending := range r.unsavedResponses {
		if pending.message.ConversationID == convID {
			message := pending.message
			message.ResponseState = "unsaved"
			messages = append(messages, message)
		}
	}
	return messages
}

// RetryMessage uses the original conversation-scoped inputs and links the
// retry to that message's last run. A retry never adds a duplicate user row.
func (r *Runtime) RetryMessage(ctx context.Context, convID, messageID string) error {
	ctx, release, err := r.tryStartTurn(ctx, convID)
	if err != nil {
		return err
	}
	defer release()
	messages, err := r.db.ListMessages(ctx, convID)
	if err != nil {
		return err
	}
	index := slices.IndexFunc(messages, func(message store.Message) bool {
		return message.ID == messageID && message.Role == "user"
	})
	if index < 0 {
		return fmt.Errorf("the original message is unavailable")
	}
	message := messages[index]
	if message.SubmissionState != "failed" && message.SubmissionState != "interrupted" {
		return fmt.Errorf("the original message has no recoverable failure")
	}
	if strings.TrimSpace(message.Content) == "" && len(message.Inputs) == 0 {
		return fmt.Errorf("the original message is empty")
	}
	if err := r.db.SetSubmissionState(ctx, message.ID, "started"); err != nil {
		return err
	}
	if err := r.sendLocked(ctx, convID, message.Content, message.Attachments, message.ID, store.RunTriggerRetry, message.RunID); err != nil {
		_ = r.db.SetSubmissionState(context.WithoutCancel(ctx), message.ID, "failed")
		return err
	}
	return nil
}
