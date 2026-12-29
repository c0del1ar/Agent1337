package agent

import (
	"context"
	"errors"
	"strings"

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
