package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"agent1337/internal/registry"
	"agent1337/internal/store"
	"agent1337/internal/testutil"
)

func TestRunContractBindingsReadOnly(t *testing.T) {
	app := newWorkspaceTestApp(t)
	project, err := app.WorkspaceCreate("Run List")
	if err != nil {
		t.Fatal(err)
	}
	run, err := app.db.InsertRun(app.ctx, store.Run{
		ProjectID: project.ID, Trigger: store.RunTriggerPlaybook,
		PlaybookID: "pb_1", Status: store.RunStatusPlanning,
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := app.RunList(project.ID, 10)
	if err != nil || len(list) != 1 || list[0].ID != run.ID {
		t.Fatalf("RunList = %+v/%v", list, err)
	}
	got, err := app.RunGet(run.ID)
	if err != nil || got.ID != run.ID {
		t.Fatalf("RunGet = %+v/%v", got, err)
	}
	if _, err := app.RunList("ws_missing", 10); err == nil {
		t.Error("RunList accepted unregistered project")
	}
	if _, err := app.RunGet(""); err == nil {
		t.Error("RunGet accepted empty id")
	}
}

func TestRunSearchAndDetailProjectScopedWithoutSensitiveParams(t *testing.T) {
	app := newWorkspaceTestApp(t)
	ctx := app.ctx
	projectA, err := app.WorkspaceCreate("Run Project A")
	if err != nil {
		t.Fatal(err)
	}
	projectB, err := app.WorkspaceCreate("Run Project B")
	if err != nil {
		t.Fatal(err)
	}
	convA, err := app.db.CreateConversation(ctx, "Alpha recon chat", projectA.ID)
	if err != nil {
		t.Fatal(err)
	}
	convB, err := app.db.CreateConversation(ctx, "Beta recon chat", projectB.ID)
	if err != nil {
		t.Fatal(err)
	}
	parent, err := app.db.InsertRun(ctx, store.Run{
		ConversationID: convA.ID, ProjectID: projectA.ID,
		Trigger: store.RunTriggerUserMessage, Status: store.RunStatusCompleted,
	})
	if err != nil {
		t.Fatal(err)
	}
	child, err := app.db.InsertRun(ctx, store.Run{
		ConversationID: convA.ID, ProjectID: projectA.ID,
		Trigger: store.RunTriggerGateResume, ParentRunID: parent.ID,
		ResumedTaskID: "t_gate_resume", Status: store.RunStatusExecuting, PendingGateCount: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	otherRun, err := app.db.InsertRun(ctx, store.Run{
		ConversationID: convB.ID, ProjectID: projectB.ID,
		Trigger: store.RunTriggerPlaybook, PlaybookID: "pb_b", Status: store.RunStatusFailed, ErrorKind: "step_failed",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.db.CreateTask(ctx, store.Task{
		ID: "t_detail", ConversationID: &convA.ID, RunID: child.ID,
		Tool: "shell_run", ToolVersion: "1.0.0", Status: "pending_confirmation",
		Params: `{"command":"SECRET_PARAM_VALUE"}`, Workdir: "/tmp/SECRET_WORKDIR",
		CreatedAt: 100, GateLevel: "high", GateReason: "needs approval", GateSubject: "safe subject",
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.db.InsertAgent(ctx, store.Agent{
		ID: "ag_detail", ConversationID: convA.ID, RunID: child.ID,
		Role: store.AgentRoleOrchestrator, Objective: "orchestrator",
		Status: store.AgentStatusRunning, CreatedAt: 100,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.db.AppendRunEvent(ctx, store.RunEvent{RunID: child.ID, Kind: "created", Label: "Run created"}); err != nil {
		t.Fatal(err)
	}

	if _, err := app.RunSearch(RunFilter{ProjectID: "ws_missing"}); err == nil {
		t.Fatal("RunSearch accepted unregistered project")
	}
	listA, err := app.RunSearch(RunFilter{ProjectID: projectA.ID})
	if err != nil || len(listA) != 2 {
		t.Fatalf("RunSearch project A = %+v/%v", listA, err)
	}
	for _, r := range listA {
		if r.ProjectID != projectA.ID || r.ProjectName != projectA.Name {
			t.Errorf("project A leak/wrong label: %+v", r)
		}
	}
	listB, err := app.RunSearch(RunFilter{ProjectID: projectB.ID})
	if err != nil || len(listB) != 1 || listB[0].ID != otherRun.ID {
		t.Fatalf("RunSearch project B = %+v/%v", listB, err)
	}
	byTrigger, err := app.RunSearch(RunFilter{ProjectID: projectA.ID, Trigger: store.RunTriggerGateResume})
	if err != nil || len(byTrigger) != 1 || byTrigger[0].ID != child.ID {
		t.Fatalf("RunSearch trigger = %+v/%v", byTrigger, err)
	}
	byQuery, err := app.RunSearch(RunFilter{Query: "alpha recon"})
	if err != nil || len(byQuery) != 2 {
		t.Fatalf("RunSearch query title = %+v/%v", byQuery, err)
	}
	if _, err := app.RunSearch(RunFilter{Status: "queued"}); err == nil {
		t.Fatal("RunSearch accepted queued status")
	}

	if _, err := app.RunDetail(projectA.ID, ""); err == nil {
		t.Fatal("RunDetail accepted empty id")
	}
	if _, err := app.RunDetail("ws_missing", child.ID); err == nil {
		t.Fatal("RunDetail accepted unregistered project")
	}
	if _, err := app.RunDetail(projectB.ID, child.ID); err == nil {
		t.Fatal("RunDetail leaked a Run across projects")
	}
	detail, err := app.RunDetail(projectA.ID, child.ID)
	if err != nil {
		t.Fatalf("RunDetail: %v", err)
	}
	if detail.Run.ID != child.ID || detail.ProjectName != projectA.Name ||
		detail.ConversationTitle != "Alpha recon chat" ||
		detail.Parent == nil || detail.Parent.ID != parent.ID ||
		detail.TaskCount != 1 || detail.ActiveTaskCount != 1 ||
		detail.AgentCount != 1 || detail.ActiveAgentCount != 1 ||
		len(detail.Tasks) != 1 || len(detail.Agents) != 1 ||
		len(detail.Gates) != 1 || len(detail.Events) != 1 {
		t.Fatalf("detail = %+v", detail)
	}
	if detail.Gates[0].TaskID != "t_detail" || detail.Gates[0].Level != "high" || detail.Gates[0].Decision != "" {
		t.Fatalf("gate = %+v", detail.Gates[0])
	}
	raw, _ := json.Marshal(detail)
	if strings.Contains(string(raw), "SECRET_PARAM_VALUE") || strings.Contains(string(raw), "SECRET_WORKDIR") {
		t.Fatalf("RunDetail automatically exposed task params/workdir: %s", raw)
	}
	// Parent detail exposes the continuation child link.
	parentDetail, err := app.RunDetail(projectA.ID, parent.ID)
	if err != nil || len(parentDetail.Children) != 1 || parentDetail.Children[0].ID != child.ID {
		t.Fatalf("parent detail children = %+v/%v", parentDetail, err)
	}
}

func TestTaskRetryCreatesLinkedRunAndNormalizesStoredParams(t *testing.T) {
	app := newWorkspaceTestApp(t)
	registerAllToolsOnce()
	ctx := app.ctx
	project, err := app.WorkspaceCreate("Task Retry Project")
	if err != nil {
		t.Fatal(err)
	}
	conv, err := app.db.CreateConversation(ctx, "retry chat", project.ID)
	if err != nil {
		t.Fatal(err)
	}
	parentRun, err := app.db.InsertRun(ctx, store.Run{
		ConversationID: conv.ID, ProjectID: project.ID,
		Trigger: store.RunTriggerUserMessage, Status: store.RunStatusCompleted,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.db.CreateTask(ctx, store.Task{
		ID: "t_parent_retry", ConversationID: &conv.ID, RunID: parentRun.ID,
		Tool: "discover_hosts", ToolVersion: "1.1.0", Status: "completed",
		Params:  `{"targets":["127.0.0.1"],"method":"tcp","timeout_ms":250,"concurrency":2,"diff":"stale"}`,
		Workdir: "/tmp/parent", CreatedAt: 100,
	}); err != nil {
		t.Fatal(err)
	}
	res, err := app.TaskRetry("t_parent_retry")
	if err != nil {
		t.Fatalf("TaskRetry: %v", err)
	}
	if res.Status != "ok" || res.TaskID == "" || res.TaskID == "t_parent_retry" {
		t.Fatalf("TaskRetry result = %+v", res)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		row, gerr := app.db.GetTask(ctx, res.TaskID)
		if gerr == nil && (row.Status == "completed" || row.Status == "completed_with_errors") {
			break
		}
		if gerr == nil && row.Status == "failed" {
			reason := ""
			if row.FailReason != nil {
				reason = *row.FailReason
			}
			t.Fatalf("retried task failed: %s", reason)
		}
		time.Sleep(20 * time.Millisecond)
	}
	var child store.Run
	deadlineRun := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadlineRun) {
		runs, _ := app.db.ListRunsByConversation(ctx, conv.ID, 10)
		for _, r := range runs {
			if r.Trigger == store.RunTriggerRetry {
				child = r
			}
		}
		if child.ID != "" && child.Status == store.RunStatusCompleted {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if child.ID == "" {
		t.Fatal("TaskRetry did not create a retry Run")
	}
	if child.ParentRunID != parentRun.ID || child.ProjectID != project.ID ||
		child.Status != store.RunStatusCompleted || child.ConversationID != conv.ID {
		t.Fatalf("retry child Run = %+v", child)
	}
	newTask, err := app.db.GetTask(ctx, res.TaskID)
	if err != nil || newTask.RunID != child.ID || newTask.ConversationID == nil || *newTask.ConversationID != conv.ID {
		t.Fatalf("retried task links = %+v/%v", newTask, err)
	}
	oldTask, _ := app.db.GetTask(ctx, "t_parent_retry")
	if oldTask.RunID != parentRun.ID {
		t.Fatalf("source task RunID changed: %q", oldTask.RunID)
	}
}

func TestTaskRetryPauseResumeKeepsRunLifecycleAligned(t *testing.T) {
	app := newWorkspaceTestApp(t)
	ctx := app.ctx
	project, err := app.WorkspaceCreate("Retry Pause Project")
	if err != nil {
		t.Fatal(err)
	}
	conv, err := app.db.CreateConversation(ctx, "retry pause", project.ID)
	if err != nil {
		t.Fatal(err)
	}
	parentRun, err := app.db.InsertRun(ctx, store.Run{
		ConversationID: conv.ID, ProjectID: project.ID,
		Trigger: store.RunTriggerUserMessage, Status: store.RunStatusCompleted,
	})
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	toolName := fmt.Sprintf("retry_pause_probe_%d", time.Now().UnixNano())
	registry.Register(&registry.Tool{
		Name: toolName, Version: "1.0.0", Kind: registry.KindScanner, Params: []registry.Param{},
		Run: func(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
			for i := int64(0); ; i++ {
				ev.Progress(i, 1000)
				select {
				case <-ctx.Done():
					return registry.Output{}, ctx.Err()
				case <-release:
					return registry.Output{Summary: registry.SummarySpec{Status: "ok"}}, nil
				case <-time.After(15 * time.Millisecond):
				}
			}
		},
	})
	if err := app.db.CreateTask(ctx, store.Task{
		ID: "t_pause_source", ConversationID: &conv.ID, RunID: parentRun.ID,
		Tool: toolName, ToolVersion: "1.0.0", Status: "completed", Params: "{}",
		Workdir: "/tmp/pause_source", CreatedAt: 100,
	}); err != nil {
		t.Fatal(err)
	}
	res, err := app.TaskRetry("t_pause_source")
	if err != nil || res.Status != "ok" || res.TaskID == "" {
		t.Fatalf("TaskRetry = %+v/%v", res, err)
	}
	var retryRun store.Run
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		rows, _ := app.db.ListRunsByConversation(ctx, conv.ID, 10)
		for _, r := range rows {
			if r.Trigger == store.RunTriggerRetry {
				retryRun = r
			}
		}
		if retryRun.ID != "" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if retryRun.ID == "" || retryRun.ParentRunID != parentRun.ID {
		t.Fatalf("retry run not created with parent: %+v", retryRun)
	}
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		row, _ := app.db.GetTask(ctx, res.TaskID)
		if row.Status == "running" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if err := app.TaskPause(res.TaskID); err != nil {
		t.Fatalf("TaskPause: %v", err)
	}
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		run, _ := app.db.GetRun(ctx, retryRun.ID)
		if run.Status == store.RunStatusPaused {
			retryRun = run
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if retryRun.Status != store.RunStatusPaused {
		t.Fatalf("retry run after task pause = %s, want paused", retryRun.Status)
	}
	// A pause takes effect at the next progress callback. Releasing the
	// probe earlier can let it complete between callbacks, before Resume.
	if err := app.TaskResume(res.TaskID); err != nil {
		t.Fatalf("TaskResume: %v", err)
	}
	resumed, err := app.db.GetRun(ctx, retryRun.ID)
	if err != nil || resumed.Status != store.RunStatusExecuting {
		t.Fatalf("retry run after resume = %+v/%v, want executing", resumed, err)
	}
	unblock()
	testutil.WaitTerminal(t, app.db, res.TaskID)
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		run, _ := app.db.GetRun(ctx, retryRun.ID)
		if run.Status == store.RunStatusCompleted {
			if run.ID != retryRun.ID || run.PendingGateCount != 0 {
				t.Fatalf("final retry run = %+v", run)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	run, _ := app.db.GetRun(ctx, retryRun.ID)
	t.Fatalf("retry run did not complete after pause/resume: %+v", run)
}
