// Package gateway adalah lapisan wajib antara agent dan tool: validasi
// schema, limit numerik, (Phase 3: scope), dan audit — satu choke point
// (PLAN/01 §4.4, PLAN/07 §2). "LLM proposes, Go disposes."
package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"

	"agent1337/internal/audit"
	"agent1337/internal/registry"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
)

// Result adalah jawaban gateway ke pemanggil (agent loop / dev mode).
type Result struct {
	TaskID string `json:"taskId,omitempty"`
	Status string `json:"status"` // ok | rejected | error
	Error  string `json:"error,omitempty"`
}

// Gateway memvalidasi lalu mengeksekusi tool call.
type Gateway struct {
	db    *store.DB
	audit *audit.Recorder
	tasks *taskmgr.Manager
	log   *slog.Logger
}

func New(db *store.DB, aud *audit.Recorder, tasks *taskmgr.Manager, logger *slog.Logger) *Gateway {
	if logger == nil {
		logger = slog.Default()
	}
	return &Gateway{db: db, audit: aud, tasks: tasks, log: logger}
}

// Execute menjalankan alur validasi lengkap lalu submit task (scanner).
// Utility tool dieksekusi inline di Phase 2.
func (g *Gateway) Execute(ctx context.Context, toolName string, args map[string]any, convID string) Result {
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

	// Audit invokasi sebelum eksekusi (append-only, S5).
	g.record(audit.EventToolInvoke, toolName, "", auditArgs(toolName, clean), audit.OutcomeOk)

	t, err := g.tasks.Submit(tool, clean, convID)
	if err != nil {
		g.log.Error("gateway: submit task", "err", err)
		return Result{Status: "error", Error: "gagal membuat task: " + err.Error()}
	}
	return Result{TaskID: t.ID, Status: "ok"}
}

func (g *Gateway) reject(toolName string, args map[string]any, reason string) {
	g.log.Warn("gateway: tool call rejected", "tool", toolName, "reason", reason)
	g.record(audit.EventToolReject, toolName, "", audit.Detail{
		"args": auditArgs(toolName, args)["args"], "reason": reason,
	}, audit.OutcomeRejected)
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

type auditDetail map[string]any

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
