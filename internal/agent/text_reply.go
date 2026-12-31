package agent

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"agent1337/internal/llm"
)

var errTextReplyEmpty = errors.New("text reply is empty")

var errTextReplyImage = errors.New("text replies cannot include images")

var errTextReplyTool = errors.New("the provider returned a tool call for a text-only reply")

// A /reply request uses the approved text in this submission. It does not
// load the tool manifest, project instructions, skills, or tool history.
func (r *Runtime) prepareTextReply(ctx context.Context, convID, messageID, prompt string, budget int) ([]llm.Message, error) {
	if prompt == "/reply" || strings.TrimSpace(prompt) == "" {
		return nil, errTextReplyEmpty
	}
	rows, err := r.db.ListMessages(ctx, convID)
	if err != nil {
		return nil, err
	}
	for _, message := range rows {
		if message.ID != messageID {
			continue
		}
		for _, input := range message.Inputs {
			if input.Kind == "image" {
				return nil, errTextReplyImage
			}
		}
		prompt = messageBody(prompt, message.Inputs)
		break
	}
	messages := []llm.Message{
		{Role: llm.RoleSystem, Content: "Answer the user's request in text using their message and supplied document excerpts. Do not request tools or claim to have performed actions."},
		{Role: llm.RoleUser, Content: prompt},
	}
	if estimateContextTokens(messages, nil) > budget {
		return nil, errChatInputTooLarge
	}
	return messages, nil
}

// recoverTextReply makes one tool-free request using the same submitted text.
// The first draft stays visible until a complete replacement has arrived.
func (r *Runtime) recoverTextReply(ctx context.Context, client *llm.Client, spec loopSpec, initial []llm.Message, draft string) (string, bool) {
	const maxDraftBytes = 8 << 10
	// A text reply is exactly one system message and the user's submission.
	// Never bring tool results, conversation history, or worker messages into
	// the recovery request.
	if len(initial) != 2 || initial[0].Role != llm.RoleSystem || initial[1].Role != llm.RoleUser {
		return "", false
	}
	if len(draft) > maxDraftBytes {
		end := maxDraftBytes
		for end > 0 && !utf8.RuneStart(draft[end]) {
			end--
		}
		draft = draft[:end]
	}
	recovery := []llm.Message{
		{Role: llm.RoleSystem, Content: initial[0].Content},
		{Role: llm.RoleUser, Content: initial[1].Content},
	}
	if strings.TrimSpace(draft) != "" {
		recovery = append(recovery, llm.Message{Role: llm.RoleAssistant, Content: draft})
	}
	recovery = append(recovery, llm.Message{
		Role:    llm.RoleUser,
		Content: "The first reply did not finish. Write one concise, self-contained answer to my original request using the supplied text.",
	})
	return r.synthesizeTextDraft(ctx, client, spec, recovery)
}

// synthesizeTextDraft makes a single bounded request with no tools or
// dispatcher. A failed or canceled synthesis leaves the original draft intact.
func (r *Runtime) synthesizeTextDraft(ctx context.Context, client *llm.Client, spec loopSpec, messages []llm.Message) (string, bool) {
	const maxResponseBytes = 64 << 10
	if ctx.Err() != nil || estimateContextTokens(messages, nil) > client.InputBudget() {
		return "", false
	}

	if spec.emit && r.emit != nil {
		r.emit.Emit("chat:retry", retryPayload{
			ConvID: spec.convID, MsgID: spec.msgID, Attempt: 1, Max: 1, Kind: "text_recovery",
		})
	}
	recoveryCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var responseBytes int
	result, err := client.StreamChatOnce(recoveryCtx, llm.Request{Messages: messages}, func(event llm.StreamEvent) error {
		responseBytes += len(event.Content)
		if responseBytes > maxResponseBytes {
			return errors.New("text recovery exceeded its response size limit")
		}
		return nil
	})
	if err != nil || recoveryCtx.Err() != nil || result == nil || result.FinishReason != "stop" ||
		len(result.ToolCalls) != 0 || strings.TrimSpace(result.Content) == "" {
		return "", false
	}
	if spec.emit && r.emit != nil {
		r.emit.Emit("chat:reset", resetPayload{ConvID: spec.convID, MsgID: spec.msgID, Replacement: result.Content})
	}
	return result.Content, true
}
