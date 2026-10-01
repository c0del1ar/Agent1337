// Package gateway adalah lapisan wajib antara agent dan tool: validasi
// schema, limit numerik, (Phase 3: scope), dan audit — satu choke point
// (PLAN/01 §4.4, PLAN/07 §2). "LLM proposes, Go disposes."
package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/oklog/ulid/v2"

	"agent1337/internal/audit"
	"agent1337/internal/registry"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
)

// Result adalah jawaban gateway ke pemanggil (agent loop / dev mode).
type Result struct {
	TaskID    string                 `json:"taskId,omitempty"`
	Status    string                 `json:"status"` // ok | rejected | error
	Error     string                 `json:"error,omitempty"`
	Summary   *registry.SummarySpec  `json:"summary,omitempty"` // utility: langsung
	Artifacts []registry.ArtifactRef `json:"artifacts,omitempty"`
}

// ContextProvider menyediakan data workspace/utility (bridge yang
// memasangnya setelah semua layanan siap).
type ContextProvider struct {
	WorkspacePath string
	DBSizeBytes   func() int64
	ScopeList     func() []string // CIDR yang diizinkan; kosong = deny all
}

// RejectHook dipanggil saat tool call ditolak — bridge memakainya untuk
// memunculkan scope wizard bila penolakan berkaitan dengan scope.
type RejectHook func(reason string)

// Gateway memvalidasi lalu mengeksekusi tool call.
type Gateway struct {
	db       *store.DB
	audit    *audit.Recorder
	tasks    *taskmgr.Manager
	log      *slog.Logger
	context  ContextProvider
	onReject RejectHook
}

func New(db *store.DB, aud *audit.Recorder, tasks *taskmgr.Manager, logger *slog.Logger) *Gateway {
	if logger == nil {
		logger = slog.Default()
	}
	return &Gateway{db: db, audit: aud, tasks: tasks, log: logger}
}

// SetContext memasang context provider.
func (g *Gateway) SetContext(c ContextProvider) { g.context = c }

// SetRejectHook memasang callback penolakan (opsional).
func (g *Gateway) SetRejectHook(h RejectHook) { g.onReject = h }

// Execute menjalankan alur validasi lengkap lalu: scanner → submit task;
// utility → eksekusi inline (sinkron, cepat).
func (g *Gateway) Execute(ctx context.Context, toolName string, args map[string]any, convID string, attachments []store.Attachment) Result {
	tool, ok := registry.Get(toolName)
	if !ok {
		g.reject(toolName, args, "unknown tool")
		return Result{Status: "rejected", Error: fmt.Sprintf("tool %q tidak tersedia", toolName)}
	}

	clean, err := ValidateParams(tool, args)
	if err != nil {
		g.reject(toolName, args, err.Error())
		return Result{Status: "rejected", Error: err.Error()}
	}

	// Ekspansi hostlist final (task:<id> + scope check deny-by-default).
	if err := g.finalizeTargets(ctx, tool, clean); err != nil {
		g.reject(toolName, args, err.Error())
		return Result{Status: "rejected", Error: err.Error()}
	}

	// Audit invokasi sebelum eksekusi (append-only, S5).
	g.record(audit.EventToolInvoke, toolName, "", auditArgs(toolName, clean), audit.OutcomeOk)

	switch tool.Kind {
	case registry.KindUtility:
		return g.executeUtility(ctx, tool, clean, attachments, convID)
	default:
		t, err := g.tasks.Submit(tool, clean, convID)
		if err != nil {
			g.log.Error("gateway: submit task", "err", err)
			return Result{Status: "error", Error: "gagal membuat task: " + err.Error()}
		}
		return Result{TaskID: t.ID, Status: "ok"}
	}
}

// executeUtility menjalankan tool utility inline dengan emitter nop;
// summary langsung dikembalikan untuk konteks model.
func (g *Gateway) executeUtility(ctx context.Context, tool *registry.Tool, clean map[string]any, attachments []store.Attachment, convID string) Result {
	files := make([]registry.AttachmentFile, 0, len(attachments))
	for _, a := range attachments {
		files = append(files, registry.AttachmentFile{ID: a.ID, Filename: a.Filename, Path: a.Path, Entries: a.LineCount})
	}
	in := registry.Input{
		TaskID:      "u_" + ulid.Make().String(),
		Params:      clean,
		Attachments: files,
		Extra:       g.utilityExtra(convID),
	}
	out, err := tool.Run(ctx, in, nopEmitter{})
	if err != nil {
		g.log.Warn("gateway: utility failed", "tool", tool.Name, "err", err)
		return Result{Status: "error", Error: err.Error()}
	}
	return Result{Status: "ok", Summary: &out.Summary, Artifacts: out.Artifacts}
}

type nopEmitter struct{}

func (nopEmitter) Log(string, string)    {}
func (nopEmitter) Counter(string, int64) {}
func (nopEmitter) Progress(int64, int64) {}
func (nopEmitter) Row(registry.Row)      {}

// utilityExtra membangun konteks untuk utility tool.
func (g *Gateway) utilityExtra(convID string) map[string]any {
	scope := "[]"
	if g.context.ScopeList != nil {
		if b, err := json.Marshal(g.context.ScopeList()); err == nil {
			scope = string(b)
		}
	}
	extra := map[string]any{
		"workspace_path": g.context.WorkspacePath,
		"db_size_bytes":  int64(0),
		"scope":          scope,
		"results":        []registry.ConversationResults{},
	}
	if g.context.DBSizeBytes != nil {
		extra["db_size_bytes"] = g.context.DBSizeBytes()
	}
	if convID != "" {
		extra["results"] = g.conversationResults(convID)
	}
	return extra
}

// conversationResults menggabungkan task + counter + artifact milik
// percakapan (maks 50 terakhir) untuk tool list_results.
func (g *Gateway) conversationResults(convID string) []registry.ConversationResults {
	ctx := context.Background()
	tasks, err := g.db.ListTasksByConversation(ctx, convID, 50)
	if err != nil {
		g.log.Error("gateway: list conversation tasks", "err", err)
		return nil
	}
	out := make([]registry.ConversationResults, 0, len(tasks))
	for _, t := range tasks {
		counters, _ := g.db.GetCounters(ctx, t.ID)
		arts, _ := g.db.ListArtifacts(ctx, t.ID)
		refs := make([]registry.ArtifactRef, 0, len(arts))
		for _, a := range arts {
			refs = append(refs, registry.ArtifactRef{Name: a.Name, Kind: a.Kind, Entries: a.Entries, SizeBytes: a.SizeBytes})
		}
		out = append(out, registry.ConversationResults{
			TaskID: t.ID, Tool: t.Tool, Status: t.Status, Counters: counters, Artifacts: refs,
		})
	}
	return out
}

// TaskSummary menunggu task terminal lalu membangun SummarySpec dari DB
// (counters + artifacts). Raw output tidak pernah masuk konteks model (R2).
func (g *Gateway) TaskSummary(ctx context.Context, taskID string) (registry.SummarySpec, []store.Artifact, error) {
	var row store.Task
	for {
		r, err := g.db.GetTask(ctx, taskID)
		if err != nil {
			return registry.SummarySpec{}, nil, err
		}
		row = r
		if taskmgr.Status(row.Status).Terminal() {
			break
		}
		select {
		case <-ctx.Done():
			return registry.SummarySpec{}, nil, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}

	counters, err := g.db.GetCounters(ctx, taskID)
	if err != nil {
		return registry.SummarySpec{}, nil, err
	}
	arts, err := g.db.ListArtifacts(ctx, taskID)
	if err != nil {
		return registry.SummarySpec{}, nil, err
	}
	refs := make([]registry.ArtifactRef, 0, len(arts))
	for _, a := range arts {
		refs = append(refs, registry.ArtifactRef{Name: a.Name, Kind: a.Kind, Entries: a.Entries, SizeBytes: a.SizeBytes})
	}
	return registry.SummarySpec{
		Tool: row.Tool, Status: row.Status, Counters: counters,
	}, arts, nil
}

func (g *Gateway) reject(toolName string, args map[string]any, reason string) {
	g.log.Warn("gateway: tool call rejected", "tool", toolName, "reason", reason)
	g.record(audit.EventToolReject, toolName, "", audit.Detail{
		"args": auditArgs(toolName, args)["args"], "reason": reason,
	}, audit.OutcomeRejected)
	if g.onReject != nil {
		g.onReject(reason)
	}
}

func (g *Gateway) record(event audit.Event, tool, taskID string, detail audit.Detail, outcome string) {
	if err := g.audit.Record(event, tool, taskID, detail, outcome); err != nil {
		// Kegagalan audit tidak menghentikan scan, tapi harus kelihatan.
		g.log.Error("gateway: audit write", "err", err)
	}
}

// auditArgs meredaksi daftar target besar: hanya count + hash yang
// masuk audit (PLAN/07 §5 "target hash bila besar").
func auditArgs(toolName string, args map[string]any) audit.Detail {
	out := make(map[string]any, len(args))
	for k, v := range args {
		if k == "targets" {
			if list, ok := v.([]string); ok {
				out[k] = redactTargets(list)
				continue
			}
		}
		out[k] = v
	}
	return audit.Detail{"args": out}
}

func redactTargets(list []string) map[string]any {
	summary := map[string]any{"count": len(list)}
	if len(list) <= 32 {
		summary["targets"] = list
		return summary
	}
	sum := sha256.Sum256([]byte(fmt.Sprint(list)))
	summary["sha256"] = hex.EncodeToString(sum[:8])
	summary["sample"] = list[:3]
	return summary
}
