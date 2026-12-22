package main

// TaskRetry re-runs one persisted deterministic task through the same
// gateway/taskmgr path as a new Run (trigger=retry, parent_run_id from the
// source task's Run). It is used by the task drawer "Run again" action; the
// gateway remains the sole validation/scope/gate/audit choke point.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"agent1337/internal/gateway"
	"agent1337/internal/registry"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
)

// TaskRetry submits a new execution attempt for taskID.
func (a *App) TaskRetry(taskID string) (gateway.Result, error) {
	if strings.TrimSpace(taskID) == "" {
		return gateway.Result{}, fmt.Errorf("task id is required")
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	row, err := a.db.GetTask(ctx, taskID)
	if err != nil {
		return gateway.Result{}, err
	}
	params := map[string]any{}
	if strings.TrimSpace(row.Params) != "" {
		if err := json.Unmarshal([]byte(row.Params), &params); err != nil {
			return gateway.Result{}, fmt.Errorf("task params tidak bisa dibaca: %w", err)
		}
	}
	// Stored params are the post-validation snapshot: hostlist/url params
	// are arrays after finalizeTargets and approval previews may carry a
	// transient "diff". Normalize back to the model-facing input shape so
	// the gateway re-validates and re-expands normally.
	if tool, ok := registry.Get(row.Tool); ok {
		params = normalizeRetryParams(tool, params)
	}
	convID := derefString(row.ConversationID)
	projectID := ""
	if row.RunID != "" {
		if parentRun, rerr := a.db.GetRun(ctx, row.RunID); rerr == nil {
			projectID = parentRun.ProjectID
		}
	}
	if projectID == "" && convID != "" {
		if conv, cerr := a.db.GetConversation(ctx, convID); cerr == nil {
			projectID = conv.WorkspaceID
		}
	}
	run, err := a.runs.Create(ctx, store.Run{
		ConversationID: convID, ProjectID: projectID,
		Trigger: store.RunTriggerRetry, ParentRunID: row.RunID,
	})
	if err != nil {
		return gateway.Result{}, err
	}
	if _, err := a.runs.Start(ctx, run.ID); err != nil {
		_ = a.runs.Finish(ctx, run.ID, store.RunStatusFailed, "start", map[string]any{"reason": "start"})
		return gateway.Result{}, err
	}
	_, _ = a.runs.AddEvent(ctx, run.ID, "retry.started", "Re-running task: "+row.Tool, row.ID, "", map[string]any{"tool": row.Tool})
	runCtx := gateway.WithRunID(ctx, run.ID)
	if projectID != "" {
		runCtx = gateway.WithProjectID(runCtx, projectID)
	}
	res := a.gateway.Execute(runCtx, row.Tool, params, convID, nil)
	switch res.Status {
	case "pending_confirmation":
		if _, terr := a.runs.Transition(ctx, run.ID, store.RunStatusWaitingApproval, "", map[string]any{"taskId": res.TaskID, "tool": row.Tool}); terr != nil {
			a.logger.Warn("app: task retry waiting transition", "run", run.ID, "err", terr)
		}
		go a.watchRetriedTask(run.ID, res.TaskID, row.Tool)
	case "ok":
		if res.TaskID != "" {
			go a.watchRetriedTask(run.ID, res.TaskID, row.Tool)
		} else {
			_ = a.runs.Finish(ctx, run.ID, store.RunStatusCompleted, "", map[string]any{"tool": row.Tool, "inline": true})
		}
	default:
		_ = a.runs.Finish(ctx, run.ID, store.RunStatusFailed, "gateway_"+res.Status, map[string]any{"tool": row.Tool, "status": res.Status})
	}
	return res, nil
}

func normalizeRetryParams(tool *registry.Tool, in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		if k == "diff" {
			continue
		}
		out[k] = v
	}
	for _, p := range tool.Params {
		v, ok := out[p.Name]
		if !ok {
			continue
		}
		if p.Type != registry.ParamHostlist && p.Type != registry.ParamURL {
			continue
		}
		if s, ok := stringListValue(v); ok {
			out[p.Name] = strings.Join(s, "\n")
		}
	}
	return out
}

func stringListValue(v any) ([]string, bool) {
	switch x := v.(type) {
	case []string:
		return x, true
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out, len(out) == len(x)
	default:
		return nil, false
	}
}

// watchRetriedTask keeps the retry Run's status aligned with its real task
// status. It does not execute or schedule anything; taskmgr owns execution.
func (a *App) watchRetriedTask(runID, taskID, tool string) {
	ctx := context.Background()
	last := ""
	for {
		row, err := a.db.GetTask(ctx, taskID)
		if err != nil {
			_ = a.runs.Finish(ctx, runID, store.RunStatusFailed, "task_lookup", map[string]any{"taskId": taskID, "tool": tool})
			return
		}
		if row.Status != last {
			last = row.Status
			switch row.Status {
			case string(taskmgr.StatusQueued), string(taskmgr.StatusRunning):
				if cur, gerr := a.db.GetRun(ctx, runID); gerr == nil &&
					(cur.Status == store.RunStatusWaitingApproval || cur.Status == store.RunStatusPaused || cur.Status == store.RunStatusPausing) {
					_, _ = a.runs.Transition(ctx, runID, store.RunStatusExecuting, "", nil)
				}
			case string(taskmgr.StatusPaused):
				a.runs.PauseForRun(ctx, runID)
			}
		}
		switch row.Status {
		case string(taskmgr.StatusCompleted), string(taskmgr.StatusCompletedWithErrors):
			_ = a.runs.Finish(ctx, runID, store.RunStatusCompleted, "", map[string]any{"taskId": taskID, "tool": tool})
			return
		case string(taskmgr.StatusFailed):
			_ = a.runs.Finish(ctx, runID, store.RunStatusFailed, "task_failed", map[string]any{"taskId": taskID, "tool": tool})
			return
		case string(taskmgr.StatusCanceled):
			_ = a.runs.Finish(ctx, runID, store.RunStatusCanceled, "task_canceled", map[string]any{"taskId": taskID, "tool": tool})
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
}
