// Package llm adalah client provider LLM OpenAI-compatible: streaming
// SSE, function calling native, retry eksponensial untuk error sementara.
// Package ini tidak tahu apa pun tentang tool aplikasi — hanya
// mem-parse tool call JSON (PLAN/01 §3 aturan dependensi).
package llm

import (
	"encoding/json"
	"fmt"
)

// Role konstanta protokol.
const (
	RoleSystem    = "system"
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"
)

// Message adalah pesan protokol chat completion.
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

// ToolCall adalah permintaan tool dari model.
type ToolCall struct {
	ID       string   `json:"id"`
	Type     string   `json:"type"`
	Function Function `json:"function"`
}

// Function berisi nama + argumen (string JSON).
type Function struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// Args mem-parse argumen menjadi map.
func (f Function) Args() (map[string]any, error) {
	var m map[string]any
	if f.Arguments == "" {
		return m, nil
	}
	if err := json.Unmarshal([]byte(f.Arguments), &m); err != nil {
		return nil, fmt.Errorf("llm: invalid tool arguments: %w", err)
	}
	return m, nil
}

// ToolDefinition adalah manifest tool untuk function calling.
type ToolDefinition struct {
	Type     string           `json:"type"` // "function"
	Function ToolFunctionSpec `json:"function"`
}

// ToolFunctionSpec spesifikasi fungsi (JSON Schema).
type ToolFunctionSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// Request adalah payload chat completion.
type Request struct {
	Model    string           `json:"model"`
	Messages []Message        `json:"messages"`
	Tools    []ToolDefinition `json:"tools,omitempty"`
	Stream   bool             `json:"stream"`
}

// StreamEvent adalah kejadian streaming yang diterima pemanggil.
type StreamEvent struct {
	Type         string // "delta" | "finish" | "done"
	Content      string // fragmen teks (Type=delta)
	FinishReason string // "tool_calls" | "stop" | "" (Type=finish)
}

// ErrAuth menandakan 401/403 — tidak di-retry, arahkan ke Settings.
type ErrAuth struct {
	Status int
	Body   string
}

func (e *ErrAuth) Error() string {
	return fmt.Sprintf("llm: auth gagal (HTTP %d) — periksa API key/endpoint di Settings", e.Status)
}

// ErrStatus error HTTP lain yang tidak di-retry (400/404/422/…).
// Body disertakan di pesan — tanpa itu user hanya melihat "HTTP 400"
// padahal provider menjelaskan penyebabnya di body.
type ErrStatus struct {
	Status int
	Body   string
}

func (e *ErrStatus) Error() string {
	msg := fmt.Sprintf("llm: HTTP %d dari provider", e.Status)
	if e.Body != "" {
		msg += " · " + e.Body
	}
	return msg
}

// assistantAccumulator mengakumulasi delta tool_calls lintas chunk:
// OpenAI-style mengirim id/name di chunk pertama lalu fragmentasi
// function.arguments di chunk berikutnya, di-index.
type assistantAccumulator struct {
	content   string
	toolCalls map[int]*ToolCall
	finish    string
}

func newAccumulator() *assistantAccumulator {
	return &assistantAccumulator{toolCalls: map[int]*ToolCall{}}
}

func (a *assistantAccumulator) addDelta(delta streamDelta) {
	a.content += delta.Content
	for _, tc := range delta.ToolCalls {
		cur, ok := a.toolCalls[tc.Index]
		if !ok {
			cur = &ToolCall{ID: tc.ID, Type: tc.Type}
			a.toolCalls[tc.Index] = cur
		}
		if tc.ID != "" {
			cur.ID = tc.ID
		}
		if tc.Type != "" {
			cur.Type = tc.Type
		}
		if tc.Function.Name != "" {
			cur.Function.Name += tc.Function.Name
		}
		cur.Function.Arguments += tc.Function.Arguments
	}
}

// ToolCalls mengembalikan tool call terurut index.
func (a *assistantAccumulator) orderedToolCalls() []ToolCall {
	out := make([]ToolCall, 0, len(a.toolCalls))
	for i := 0; i < len(a.toolCalls); i++ {
		if tc, ok := a.toolCalls[i]; ok {
			out = append(out, *tc)
		}
	}
	return out
}

// streamDelta bentuk SSE chunk provider (subset yang dipakai).
type streamDelta struct {
	Content   string `json:"content"`
	ToolCalls []struct {
		Index    int    `json:"index"`
		ID       string `json:"id"`
		Type     string `json:"type"`
		Function struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		} `json:"function"`
	} `json:"tool_calls,omitempty"`
}

func (d *streamDelta) toToolCalls() []toolCallDelta {
	out := make([]toolCallDelta, 0, len(d.ToolCalls))
	for _, tc := range d.ToolCalls {
		out = append(out, toolCallDelta{
			Index: tc.Index, ID: tc.ID, Type: tc.Type,
			Name: tc.Function.Name, Arguments: tc.Function.Arguments,
		})
	}
	return out
}

type toolCallDelta struct {
	Index     int
	ID, Type  string
	Name      string
	Arguments string
}
