package llm

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Keep the agent's message history protocol-neutral. Messages has a top-level
// system prompt and represents tool results as blocks in the next user turn.
type anthropicMessage struct {
	Role    string           `json:"role"`
	Content []map[string]any `json:"content"`
}

func marshalAnthropic(req Request) ([]byte, error) {
	var system []string
	var messages []anthropicMessage
	for _, m := range req.Messages {
		role := m.Role
		var blocks []map[string]any
		switch role {
		case RoleSystem:
			system = append(system, m.Content)
			continue
		case RoleTool:
			role = RoleUser
			blocks = append(blocks, map[string]any{"type": "tool_result", "tool_use_id": m.ToolCallID, "content": m.Content})
		case RoleUser, RoleAssistant:
			if m.Content != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": m.Content})
			}
			for _, img := range m.Images {
				media, data, ok := strings.Cut(img, ";base64,")
				if !ok || !strings.HasPrefix(media, "data:image/") || data == "" {
					return nil, errors.New("invalid image data URI")
				}
				blocks = append(blocks, map[string]any{"type": "image", "source": map[string]string{
					"type": "base64", "media_type": strings.TrimPrefix(media, "data:"), "data": data,
				}})
			}
			for _, tc := range m.ToolCalls {
				input := strings.TrimSpace(tc.Function.Arguments)
				if input == "" {
					input = "{}"
				}
				if !validToolInput(input) {
					return nil, errors.New("invalid tool input in message history")
				}
				blocks = append(blocks, map[string]any{"type": "tool_use", "id": tc.ID, "name": tc.Function.Name, "input": json.RawMessage(input)})
			}
		default:
			return nil, errors.New("unsupported message role")
		}
		if len(blocks) == 0 {
			continue
		}
		n := len(messages)
		if n > 0 && messages[n-1].Role == role {
			messages[n-1].Content = append(messages[n-1].Content, blocks...)
		} else {
			messages = append(messages, anthropicMessage{Role: role, Content: blocks})
		}
	}
	body := map[string]any{"model": req.Model, "stream": true, "max_tokens": 4096, "messages": messages}
	if len(system) > 0 {
		body["system"] = strings.Join(system, "\n\n")
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, tool := range req.Tools {
			f := tool.Function
			schema := f.Parameters
			if schema == nil {
				schema = map[string]any{"type": "object"}
			}
			tools = append(tools, map[string]any{"name": f.Name, "description": f.Description, "input_schema": schema})
		}
		body["tools"] = tools
	}
	return json.Marshal(body)
}

func validToolInput(input string) bool {
	return strings.HasPrefix(input, "{") && json.Valid([]byte(input))
}

type anthropicEvent struct {
	Type  string
	Index int
	Block struct {
		Type, Text, Thinking, ID, Name string
		Input                          json.RawMessage
	} `json:"content_block"`
	Delta struct {
		Type, Text, Thinking string
		PartialJSON          string `json:"partial_json"`
		StopReason           string `json:"stop_reason"`
	}
}

// Only release tool calls after all blocks close and the server explicitly
// finishes with tool_use. A truncated stream may preserve text, never actions.
func readAnthropicSSE(r io.Reader, emit func(StreamEvent) error) (*StreamResult, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	result := &StreamResult{}
	var calls []ToolCall
	var block string
	var index int
	var started bool
	var call ToolCall
	var partial strings.Builder
	invalid := errors.New("llm: invalid Anthropic stream")
	for sc.Scan() {
		data, ok := strings.CutPrefix(sc.Text(), "data:")
		if !ok {
			continue
		}
		var e anthropicEvent
		if json.Unmarshal([]byte(data), &e) != nil {
			return result, invalid
		}
		var text, thinking string
		switch e.Type {
		case "error":
			return result, errors.New("llm: Anthropic endpoint reported a streaming error")
		case "message_start":
			if started {
				return result, invalid
			}
			started = true
		case "content_block_start":
			if !started || block != "" || e.Index != index || result.FinishReason != "" {
				return result, invalid
			}
			b := e.Block
			block = b.Type
			switch block {
			case "text":
				text = b.Text
			case "thinking":
				thinking = b.Thinking
			case "tool_use":
				if b.ID == "" || b.Name == "" {
					return result, invalid
				}
				partial.Reset()
				call = ToolCall{ID: b.ID, Type: "function", Function: Function{Name: b.Name, Arguments: string(b.Input)}}
			}
		case "content_block_delta":
			if block == "" || e.Index != index {
				return result, invalid
			}
			switch e.Delta.Type {
			case "text_delta":
				if block != "text" {
					return result, invalid
				}
				text = e.Delta.Text
			case "thinking_delta":
				if block != "thinking" {
					return result, invalid
				}
				thinking = e.Delta.Thinking
			case "input_json_delta":
				if block != "tool_use" {
					return result, invalid
				}
				partial.WriteString(e.Delta.PartialJSON)
			default:
				if block == "tool_use" {
					return result, invalid
				}
			}
		case "content_block_stop":
			if block == "" || e.Index != index {
				return result, invalid
			}
			if block == "tool_use" {
				if partial.Len() > 0 {
					call.Function.Arguments = strings.TrimSpace(partial.String())
				}
				if !validToolInput(call.Function.Arguments) {
					return result, invalid
				}
				calls = append(calls, call)
			}
			index++
			block = ""
		case "message_delta":
			if !started || block != "" || result.FinishReason != "" {
				return result, invalid
			}
			switch e.Delta.StopReason {
			case "end_turn", "stop_sequence":
				result.FinishReason = "stop"
			case "refusal":
				result.FinishReason = "refusal"
			case "max_tokens", "model_context_window_exceeded":
				result.FinishReason = "length"
			case "tool_use":
				if len(calls) == 0 {
					return result, invalid
				}
				result.FinishReason = "tool_calls"
			case "":
			default:
				return result, invalid
			}
		case "message_stop":
			if result.FinishReason == "" || block != "" {
				return result, invalid
			}
			if err := emit(StreamEvent{Type: "finish", FinishReason: result.FinishReason}); err != nil {
				return nil, err
			}
			if result.FinishReason == "tool_calls" {
				result.ToolCalls = calls
			}
			return result, nil
		}
		if text != "" {
			result.Content += text
			if err := emit(StreamEvent{Type: "delta", Content: text}); err != nil {
				return nil, err
			}
		}
		if thinking != "" {
			result.Reasoning += thinking
			if err := emit(StreamEvent{Type: "reasoning", Content: thinking}); err != nil {
				return nil, err
			}
		}
	}
	if err := sc.Err(); err != nil {
		return result, fmt.Errorf("llm: Anthropic stream read: %w", err)
	}
	return result, errors.New("llm: incomplete Anthropic stream")
}
