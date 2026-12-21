package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"agent1337/internal/store"
)

func TestTrafficReadContractsProjectScoped(t *testing.T) {
	app := newWorkspaceTestApp(t)
	project, err := app.WorkspaceCreate("Traffic")
	if err != nil {
		t.Fatal(err)
	}
	other, err := app.WorkspaceCreate("Other Traffic")
	if err != nil {
		t.Fatal(err)
	}
	conv, err := app.db.CreateConversation(app.ctx, "capture", project.ID)
	if err != nil {
		t.Fatal(err)
	}
	flow, err := app.db.InsertTrafficFlow(app.ctx, store.TrafficFlow{
		ProjectID: project.ID, ConversationID: conv.ID, Method: "POST",
		URL: "https://example.com/login", Host: "example.com", Scheme: "https",
		ReqHeaders: `{"Authorization":"Bearer secret"}`, ReqBody: "user=a",
		ReqBodySHA256: "reqhash", RespStatus: 200, RespBody: "ok",
		RespBodySHA256: "resphash",
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := app.TrafficList(project.ID, store.TrafficFilter{Limit: 9999})
	if err != nil || len(list) != 1 || list[0].ID != flow.ID {
		t.Fatalf("TrafficList = %+v/%v", list, err)
	}
	if !list[0].HasReqBody || !list[0].HasRespBody || list[0].ReqBodySHA256 != "reqhash" {
		t.Fatalf("summary missing metadata: %+v", list[0])
	}
	full, err := app.TrafficGet(project.ID, flow.ID)
	if err != nil || full.ReqBody != "user=a" || full.RespBody != "ok" {
		t.Fatalf("TrafficGet = %+v/%v", full, err)
	}
	if _, err := app.TrafficGet(other.ID, flow.ID); err == nil {
		t.Error("TrafficGet leaked a flow across projects")
	}
	if _, err := app.TrafficList("ws_missing", store.TrafficFilter{}); err == nil {
		t.Error("TrafficList accepted unregistered project")
	}
	if _, err := app.TrafficGet(project.ID, ""); err == nil {
		t.Error("TrafficGet accepted empty flow id")
	}
}

func TestEvidenceResolveProjectScoped(t *testing.T) {
	app := newWorkspaceTestApp(t)
	project, err := app.WorkspaceCreate("Evidence")
	if err != nil {
		t.Fatal(err)
	}
	other, err := app.WorkspaceCreate("Other Evidence")
	if err != nil {
		t.Fatal(err)
	}
	conv, err := app.db.CreateConversation(app.ctx, "evidence chat", project.ID)
	if err != nil {
		t.Fatal(err)
	}
	convID := conv.ID
	if err := app.db.CreateTask(app.ctx, store.Task{
		ID: "t_ev", ConversationID: &convID, Tool: "discover_hosts",
		ToolVersion: "1.0.0", Status: "completed", CreatedAt: 1,
		Workdir: "/tmp/t_ev",
	}); err != nil {
		t.Fatal(err)
	}
	att := store.Attachment{
		ID: "a_ev", Filename: "shot.png", Path: "/tmp/shot.png",
		SHA256: "abc", SizeBytes: 12, CreatedAt: 1,
	}
	if err := app.db.InsertAttachment(app.ctx, att); err != nil {
		t.Fatal(err)
	}
	if err := app.db.InsertMessage(app.ctx, store.Message{
		ID: "m_ev", ConversationID: conv.ID, Role: "user", Content: "see file",
		Attachments: []string{att.ID}, CreatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	flow, err := app.db.InsertTrafficFlow(app.ctx, store.TrafficFlow{
		ProjectID: project.ID, ConversationID: conv.ID, Method: "GET",
		URL: "https://example.com/a", Host: "example.com", RespStatus: 200,
	})
	if err != nil {
		t.Fatal(err)
	}
	otherConv, err := app.db.CreateConversation(app.ctx, "other chat", other.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.db.InsertMessage(app.ctx, store.Message{
		ID: "m_other", ConversationID: otherConv.ID, Role: "user", Content: "other",
		Attachments: []string{"a_other"}, CreatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}

	refs := []string{
		"task:t_ev", "att:a_ev", "attachment:a_ev", "traffic:" + flow.ID,
		"task:missing", "bogus:x", "task:",
	}
	res, err := app.EvidenceResolve(project.ID, refs)
	if err != nil {
		t.Fatalf("EvidenceResolve: %v", err)
	}
	if len(res) != len(refs) {
		t.Fatalf("result len = %d, want %d", len(res), len(refs))
	}
	for i := 0; i < 4; i++ {
		if !res[i].Found {
			t.Errorf("ref %q not resolved: %+v", refs[i], res[i])
		}
	}
	if res[1].Kind != "attachment" || res[1].ID != "a_ev" {
		t.Errorf("att shorthand = %+v", res[1])
	}
	if res[5].Found || res[5].Kind != "unknown" || res[6].Found {
		t.Errorf("bad refs resolved unexpectedly: %+v %+v", res[5], res[6])
	}
	// Cross-project attachment is not visible in the first project.
	cross, err := app.EvidenceResolve(project.ID, []string{"att:a_other"})
	if err != nil || len(cross) != 1 || cross[0].Found {
		t.Fatalf("cross-project attachment = %+v/%v", cross, err)
	}
}

func TestEvidenceResolveLargeProjectDoesNotUseFixedConversationPage(t *testing.T) {
	app := newWorkspaceTestApp(t)
	project, err := app.WorkspaceCreate("Large Evidence")
	if err != nil {
		t.Fatal(err)
	}
	oldest, err := app.db.CreateConversation(app.ctx, "oldest", project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.db.ExecContext(app.ctx, `UPDATE conversations SET updated_at = 1 WHERE id = ?`, oldest.ID); err != nil {
		t.Fatal(err)
	}
	att := store.Attachment{
		ID: "a_old", Filename: "old.txt", Path: "/tmp/old.txt",
		SHA256: "abc", SizeBytes: 5, CreatedAt: 1,
	}
	if err := app.db.InsertAttachment(app.ctx, att); err != nil {
		t.Fatal(err)
	}
	if err := app.db.InsertMessage(app.ctx, store.Message{
		ID: "m_old", ConversationID: oldest.ID, Role: "user", Content: "old",
		Attachments: []string{att.ID}, CreatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	// More than the old fixed 500-conversation lookup bound.
	for i := 0; i < 510; i++ {
		if _, err := app.db.CreateConversation(app.ctx, "newer", project.ID); err != nil {
			t.Fatal(err)
		}
	}
	res, err := app.EvidenceResolve(project.ID, []string{"att:" + att.ID})
	if err != nil {
		t.Fatalf("EvidenceResolve: %v", err)
	}
	if len(res) != 1 || !res[0].Found || res[0].Kind != "attachment" {
		t.Fatalf("large-project evidence = %+v, want resolved attachment", res)
	}
}

func TestTrafficListAndEvidenceSummariesDoNotLeakSecrets(t *testing.T) {
	app := newWorkspaceTestApp(t)
	project, err := app.WorkspaceCreate("Secrets")
	if err != nil {
		t.Fatal(err)
	}
	conv, err := app.db.CreateConversation(app.ctx, "secrets", project.ID)
	if err != nil {
		t.Fatal(err)
	}
	const secretHeader = "Bearer SUPER_SECRET_TOKEN"
	const secretBody = "password=SUPER_SECRET_BODY"
	flow, err := app.db.InsertTrafficFlow(app.ctx, store.TrafficFlow{
		ProjectID: project.ID, ConversationID: conv.ID, Method: "POST",
		URL: "https://example.com/login", Host: "example.com",
		ReqHeaders: `{"Authorization":"` + secretHeader + `"}`,
		ReqBody:    secretBody, RespBody: secretBody, RespStatus: 200,
	})
	if err != nil {
		t.Fatal(err)
	}
	listJSON, _ := json.Marshal(mustTrafficList(t, app, project.ID))
	if strings.Contains(string(listJSON), "SUPER_SECRET") {
		t.Fatalf("TrafficList leaked request/response content: %s", listJSON)
	}
	evidence, err := app.EvidenceResolve(project.ID, []string{"traffic:" + flow.ID})
	if err != nil {
		t.Fatal(err)
	}
	evJSON, _ := json.Marshal(evidence)
	if strings.Contains(string(evJSON), "SUPER_SECRET") {
		t.Fatalf("EvidenceResolve leaked request/response content: %s", evJSON)
	}
	// Explicit detail call is the deliberate reveal path.
	full, err := app.TrafficGet(project.ID, flow.ID)
	if err != nil || !strings.Contains(full.ReqHeaders, "SUPER_SECRET_TOKEN") ||
		!strings.Contains(full.ReqBody, "SUPER_SECRET_BODY") {
		t.Fatalf("TrafficGet did not return explicit detail: %+v/%v", full, err)
	}
}

func mustTrafficList(t *testing.T, app *App, projectID string) []TrafficSummary {
	t.Helper()
	list, err := app.TrafficList(projectID, store.TrafficFilter{})
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestEvidenceAttachmentPreviewIsProjectScopedAndBounded(t *testing.T) {
	app := newWorkspaceTestApp(t)
	project, err := app.WorkspaceCreate("Attachment Evidence")
	if err != nil {
		t.Fatal(err)
	}
	other, err := app.WorkspaceCreate("Other Attachment")
	if err != nil {
		t.Fatal(err)
	}
	conv, err := app.db.CreateConversation(app.ctx, "evidence", project.ID)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := dir + "/bulk.txt"
	var content strings.Builder
	for i := 0; i < 230; i++ {
		content.WriteString("line-")
		content.WriteString(strings.Repeat("x", 20))
		content.WriteByte('\n')
	}
	if err := os.WriteFile(path, []byte(content.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	att := store.Attachment{
		ID: "att_preview", Filename: "bulk.txt", Path: path, SHA256: "abc",
		SizeBytes: int64(content.Len()), CreatedAt: 1,
	}
	if err := app.db.InsertAttachment(app.ctx, att); err != nil {
		t.Fatal(err)
	}
	if err := app.db.InsertMessage(app.ctx, store.Message{
		ID: "m_att", ConversationID: conv.ID, Role: "user", Content: "attached",
		Attachments: []string{att.ID}, CreatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}

	preview, err := app.EvidenceAttachmentPreview(project.ID, att.ID)
	if err != nil || preview.Filename != "bulk.txt" || len(preview.Lines) != 200 || !preview.Truncated {
		t.Fatalf("preview = len %d truncated=%v err=%v", len(preview.Lines), preview.Truncated, err)
	}
	if _, err := app.EvidenceAttachmentPreview(other.ID, att.ID); err == nil {
		t.Fatal("attachment preview leaked across projects")
	}
	if _, err := app.EvidenceAttachmentPreview(project.ID, "att_missing"); err == nil {
		t.Fatal("preview accepted missing attachment")
	}

	// Evidence metadata now carries provenance fields without content.
	taskConv := conv.ID
	if err := app.db.CreateTask(app.ctx, store.Task{
		ID: "t_meta", ConversationID: &taskConv, Tool: "http_probe", ToolVersion: "1.0.0",
		Status: "completed", CreatedAt: 30, Workdir: "/tmp/t_meta",
	}); err != nil {
		t.Fatal(err)
	}
	res, err := app.EvidenceResolve(project.ID, []string{"task:t_meta", "att:" + att.ID})
	if err != nil || len(res) != 2 {
		t.Fatalf("EvidenceResolve = %+v/%v", res, err)
	}
	if res[0].Origin == "" || res[0].Timestamp != 30 || res[0].TaskID != "t_meta" {
		t.Fatalf("task metadata = %+v", res[0])
	}
	if res[1].Origin == "" || res[1].Timestamp != 1 || res[1].ConversationID != conv.ID {
		t.Fatalf("attachment metadata = %+v", res[1])
	}
}
