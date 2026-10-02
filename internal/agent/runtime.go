package agent

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"

	"github.com/oklog/ulid/v2"

	"agent1337/internal/gateway"
	"agent1337/internal/llm"
	"agent1337/internal/registry"
	"agent1337/internal/store"
)

// Emitter mengirim event chat ke UI (bridge mengimplementasikan via
// Wails EventsEmit).
type Emitter interface {
	Emit(event string, payload any)
}

// ClientFunc menyediakan client LLM dari settings terkini (base URL,
// key, model bisa berubah tanpa restart).
type ClientFunc func(ctx context.Context) (*llm.Client, error)

// Runtime menjalankan giliran percakapan (agent loop, PLAN/02 §2).
type Runtime struct {
	gw     *gateway.Gateway
	db     *store.DB
	log    *slog.Logger
	client ClientFunc
	emit   Emitter
	turnMu sync.Mutex // satu giliran aktif global di MVP
}

// New membuat runtime.
func New(gw *gateway.Gateway, db *store.DB, client ClientFunc, emit Emitter, logger *slog.Logger) *Runtime {
	if logger == nil {
		logger = slog.Default()
	}
	return &Runtime{gw: gw, db: db, client: client, emit: emit, log: logger}
}

// SetEmitter memasang emitter event (dipanggil bridge saat Wails startup).
func (r *Runtime) SetEmitter(e Emitter) { r.emit = e }

var ErrTurnInProgress = errors.New("agent: giliran lain sedang berjalan")

// payload event chat.
type deltaPayload struct {
	ConvID string `json:"convId"`
	MsgID  string `json:"msgId"`
	Delta  string `json:"delta"`
}

type toolPayload struct {
	ConvID string         `json:"convId"`
	MsgID  string         `json:"msgId"`
	Tool   string         `json:"tool"`
	Args   map[string]any `json:"args,omitempty"`
	TaskID string         `json:"taskId,omitempty"`
	Status string         `json:"status,omitempty"`
}

type donePayload struct {
	ConvID string `json:"convId"`
	MsgID  string `json:"msgId,omitempty"`
	Reason string `json:"reason"` // complete|error|iteration_cap
	Error  string `json:"error,omitempty"`
}

// Send menjalankan satu giliran: simpan pesan user → loop LLM/tool →
// simpan jawaban → event chat:done. Method kembali segera setelah
// giliran selesai; UI mengikuti lewat event. Kegagalan LLM tidak
// membatalkan task yang sudah jalan (prinsip 6 PLAN/00 §7).
func (r *Runtime) Send(ctx context.Context, convID, text string, attachmentIDs []string) error {
	if !r.turnMu.TryLock() {
		return ErrTurnInProgress
	}
	defer r.turnMu.Unlock()

	// 1. Simpan pesan user.
	attachments, err := r.db.GetAttachments(ctx, attachmentIDs)
	if err != nil {
		return err
	}
	userMsg := store.Message{
		ConversationID: convID,
		Role:           "user",
		Content:        text,
		Attachments:    attachmentIDs,
	}
	if err := r.db.InsertMessage(ctx, userMsg); err != nil {
		return err
	}
	title := text
	if len(title) > 60 {
		title = title[:60]
	}
	_ = r.db.TouchConversation(ctx, convID, title)

	// 2. Konteks.
	tools := registry.All()
	msgs, err := BuildContext(r.db, convID, text, attachments, tools)
	if err != nil {
		return err
	}

	client, err := r.client(ctx)
	if err != nil {
		r.failTurn(ctx, convID, "", err.Error())
		return nil
	}

	msgID := "m_" + ulid.Make().String()
	var (
		content     string
		toolCalls   []store.ToolCallRecord
		toolResults []store.ToolResultRecord
	)

	// 3. Loop dengan iteration cap 8 (R4); 1 tool call per langkah.
	for i := 0; i < MaxIterations; i++ {
		result, err := client.StreamChat(ctx, llm.Request{
			Model:    "", // client cfg
			Messages: msgs,
			Tools:    ToolDefinitions(tools),
		}, func(e llm.StreamEvent) error {
			if e.Type == "delta" && e.Content != "" {
				r.emit.Emit("chat:delta", deltaPayload{ConvID: convID, MsgID: msgID, Delta: e.Content})
			}
			return nil
		})
		if err != nil {
			r.persistPartial(ctx, convID, msgID, content, toolCalls, toolResults)
			r.failTurn(ctx, convID, msgID, err.Error())
			return nil
		}
		content = result.Content

		if result.FinishReason != "tool_calls" || len(result.ToolCalls) == 0 {
			break // jawaban final
		}

		// Eksekusi berurutan; MVP maks 1 call per langkah — kalau model
		// mengirim lebih, sisanya dijawab dengan pesan error ringan.
		call := result.ToolCalls[0]
		args, argErr := call.Function.Args()
		record := store.ToolCallRecord{ID: call.ID, Name: call.Function.Name, Args: args}
		toolCalls = append(toolCalls, record)
		msgs = append(msgs, llm.Message{
			Role:      llm.RoleAssistant,
			Content:   result.Content,
			ToolCalls: []llm.ToolCall{call},
		})

		tr := store.ToolResultRecord{ID: call.ID}
		if argErr != nil {
			tr = r.rejectTool(call.ID, "argumen tool tidak valid JSON", convID, msgID, call.Function.Name, nil)
		} else {
			r.emit.Emit("chat:tool", toolPayload{ConvID: convID, MsgID: msgID, Tool: call.Function.Name, Args: args})
			res := r.gw.Execute(ctx, call.Function.Name, args, convID, attachments)
			tr.ID = call.ID
			tr.Status = res.Status
			tr.TaskID = res.TaskID
			tr.Error = res.Error
			if res.TaskID != "" {
				// Tunggu task terminal → summary (UI melihat progres
				// langsung dari task manager, tidak lewat LLM).
				summary, arts, waitErr := r.gw.TaskSummary(ctx, res.TaskID)
				if waitErr == nil {
					tr.Summary = marshalJSON(summary)
					tr.Artifacts = arts
					r.emit.Emit("chat:tool", toolPayload{ConvID: convID, MsgID: msgID, Tool: call.Function.Name, TaskID: res.TaskID, Status: summary.Status})
				} else {
					tr.Error = "menunggu task: " + waitErr.Error()
				}
			} else if res.Summary != nil {
				tr.Summary = marshalJSON(res.Summary)
				tr.Artifacts = artifactsFromRefs(res.Artifacts)
			}
		}
		toolResults = append(toolResults, tr)
		msgs = append(msgs, llm.Message{
			Role:       llm.RoleTool,
			ToolCallID: call.ID,
			Content:    toolResultPayload(tr),
		})

		if len(result.ToolCalls) > 1 {
			// MVP: paralel tool call = 1; beri tahu model sisanya dilewati.
			msgs = append(msgs, llm.Message{
				Role:    llm.RoleUser,
				Content: "Only one tool call per turn is supported; extra tool calls were ignored. Continue with the first tool's result.",
			})
		}
		// Lanjut loop: model membaca summary dan merespons/men-chain.
	}

	// 4. Persist jawaban (satu baris assistant berisi semua tool call +
	// hasil + konten final) lalu selesaikan giliran.
	final := store.Message{
		ID:             msgID,
		ConversationID: convID,
		Role:           "assistant",
		Content:        content,
		ToolCalls:      toolCalls,
		ToolResults:    toolResults,
	}
	if err := r.db.InsertMessage(ctx, final); err != nil {
		r.log.Error("agent: persist assistant message", "err", err)
	}
	_ = r.db.TouchConversation(ctx, convID, "")
	r.emit.Emit("chat:done", donePayload{ConvID: convID, MsgID: msgID, Reason: "complete"})
	return nil
}

// persistPartial menyimpan konten yang sudah mengalir sebelum error,
// agar riwayat tetap utuh untuk giliran berikutnya.
func (r *Runtime) persistPartial(ctx context.Context, convID, msgID, content string, calls []store.ToolCallRecord, results []store.ToolResultRecord) {
	if content == "" && len(calls) == 0 {
		return
	}
	msg := store.Message{
		ID: msgID, ConversationID: convID, Role: "assistant",
		Content: content, ToolCalls: calls, ToolResults: results,
	}
	if err := r.db.InsertMessage(ctx, msg); err != nil {
		r.log.Error("agent: persist partial", "err", err)
	}
}

// failTurn menyimpan pesan error dan memberi tahu UI — tool yang sudah
// jalan tetap berjalan (prinsip "kegagalan LLM tidak membatalkan kerja").
func (r *Runtime) failTurn(ctx context.Context, convID, msgID, errMsg string) {
	msg := store.Message{
		ConversationID: convID,
		Role:           "system_error",
		Content:        "Terjadi kesalahan: " + errMsg,
	}
	if err := r.db.InsertMessage(ctx, msg); err != nil {
		r.log.Error("agent: persist error message", "err", err)
	}
	r.emit.Emit("chat:done", donePayload{ConvID: convID, MsgID: msgID, Reason: "error", Error: errMsg})
}

func (r *Runtime) rejectTool(callID, reason, convID, msgID, tool string, args map[string]any) store.ToolResultRecord {
	r.emit.Emit("chat:tool", toolPayload{ConvID: convID, MsgID: msgID, Tool: tool, Args: args, Status: "rejected"})
	return store.ToolResultRecord{ID: callID, Status: "rejected", Error: reason}
}

func marshalJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage("{}")
	}
	return b
}

// ProviderFromSettings membangun ClientFunc yang membaca settings DB +
// settings DB/env tiap dipanggil (ubah provider tanpa restart aplikasi).
func ProviderFromSettings(db *store.DB, keyFunc func() (string, error), fallbackModel string) ClientFunc {
	return func(ctx context.Context) (*llm.Client, error) {
		settings, err := db.AllSettings(ctx)
		if err != nil {
			return nil, err
		}
		base := unquote(settings["provider.base_url"])
		model := unquote(settings["provider.model"])
		if model == "" {
			model = fallbackModel
		}
		if base == "" {
			return nil, errors.New("provider belum dikonfigurasi — buka Settings dan isi Base URL + Model")
		}
		var key string
		if keyFunc != nil {
			key, _ = keyFunc()
		}
		return llm.New(llm.Config{BaseURL: base, APIKey: key, Model: model}), nil
	}
}

func unquote(s string) string {
	var out string
	if err := json.Unmarshal([]byte(s), &out); err == nil {
		return out
	}
	return s
}

// artifactsFromRefs mengubah referensi ringan → baris artifact (utility).
func artifactsFromRefs(refs []registry.ArtifactRef) []store.Artifact {
	out := make([]store.Artifact, 0, len(refs))
	for _, r := range refs {
		out = append(out, store.Artifact{Name: r.Name, Kind: r.Kind, Entries: r.Entries, SizeBytes: r.SizeBytes})
	}
	return out
}
