package main

import (
	"context"
	"os"
	"strings"
	"testing"

	"agent1337/internal/store"
)

// Conversationless Playbook Run tasks belong to the Run's project. TaskList
// and TaskGet must expose that effective ownership so project activity and
// Operations project filters do not drop them. Conversation-only tasks keep
// the conversation workspace fallback.
func TestTaskDTOProjectAssociationFromRunAndConversation(t *testing.T) {
	app := newWorkspaceTestApp(t)
	registerAllToolsOnce()
	ctx := context.Background()

	project, err := app.WorkspaceCreate("Task Project")
	if err != nil {
		t.Fatalf("WorkspaceCreate: %v", err)
	}
	pb, err := app.PlaybookSave(Playbook{
		Name: "conversationless run",
		Steps: []PlaybookStep{{Tool: "discover_hosts", Params: map[string]any{
			"targets": "127.0.0.1/30", "timeout_ms": 300, "concurrency": 4,
		}}},
	})
	if err != nil {
		t.Fatalf("PlaybookSave: %v", err)
	}
	view, err := app.PlaybookRun(pb.ID, project.ID, "")
	if err != nil {
		t.Fatalf("PlaybookRun: %v", err)
	}
	app.playbookRunsWait()

	rows, err := app.db.ListTasksByRun(ctx, view.RunID, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("run tasks = %+v/%v", rows, err)
	}
	runTaskID := rows[0].ID
	if rows[0].ConversationID != nil {
		t.Fatalf("expected conversationless task, got %v", *rows[0].ConversationID)
	}
	got, err := app.TaskGet(runTaskID)
	if err != nil {
		t.Fatalf("TaskGet(run task): %v", err)
	}
	if got.ProjectID != project.ID {
		t.Fatalf("TaskGet projectId = %q, want %q", got.ProjectID, project.ID)
	}
	list, err := app.TaskList()
	if err != nil {
		t.Fatalf("TaskList: %v", err)
	}
	found := false
	for _, item := range list {
		if item.ID == runTaskID {
			found = true
			if item.ProjectID != project.ID {
				t.Fatalf("TaskList projectId = %q, want %q", item.ProjectID, project.ID)
			}
		}
	}
	if !found {
		t.Fatalf("TaskList missing run task %s", runTaskID)
	}
	// Evidence refs must resolve conversationless project Run tasks too, and
	// must not leak them into another project.
	ev, err := app.EvidenceResolve(project.ID, []string{"task:" + runTaskID})
	if err != nil || len(ev) != 1 || !ev[0].Found || ev[0].TaskID != runTaskID || ev[0].Summary == "" {
		t.Fatalf("project evidence for conversationless run task = %+v/%v", ev, err)
	}
	other, err := app.WorkspaceCreate("Other Task Project")
	if err != nil {
		t.Fatal(err)
	}
	evOther, err := app.EvidenceResolve(other.ID, []string{"task:" + runTaskID})
	if err != nil || len(evOther) != 1 || evOther[0].Found {
		t.Fatalf("cross-project evidence leaked conversationless run task = %+v/%v", evOther, err)
	}
	// Project report must include conversationless Run tasks and count them.
	reportPath, err := app.ProjectExportReport(project.ID)
	if err != nil {
		t.Fatalf("ProjectExportReport: %v", err)
	}
	reportRaw, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	reportHTML := string(reportRaw)
	if !strings.Contains(reportHTML, runTaskID) || !strings.Contains(reportHTML, "Discover Hosts") ||
		!strings.Contains(reportHTML, "1 runs") || !strings.Contains(reportHTML, "0 chats") {
		t.Fatalf("project report omitted conversationless run task/model: %s", reportHTML[:min(1200, len(reportHTML))])
	}

	// Conversation-only fallback (no Run link) resolves through the
	// conversation workspace.
	conv, err := app.db.CreateConversation(ctx, "project chat", project.ID)
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	convTask := store.Task{
		ID: "t_conv_project", ConversationID: &conv.ID,
		Tool: "discover_hosts", ToolVersion: "1.0.0", Status: "completed",
		Params: "{}", Workdir: t.TempDir(), CreatedAt: 1,
	}
	if err := app.db.CreateTask(ctx, convTask); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	gotConv, err := app.TaskGet(convTask.ID)
	if err != nil {
		t.Fatalf("TaskGet(conv task): %v", err)
	}
	if gotConv.ProjectID != project.ID {
		t.Fatalf("conversation fallback projectId = %q, want %q", gotConv.ProjectID, project.ID)
	}
}
