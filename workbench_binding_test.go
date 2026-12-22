package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/store"
)

func TestWorkbenchProjectFilesContainmentAndPreviews(t *testing.T) {
	app := newWorkspaceTestApp(t)
	ctx := context.Background()
	project, err := app.WorkspaceCreate("Workbench Files")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(project.Path, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project.Path, "notes.txt"), []byte("hello workbench\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project.Path, "docs", "readme.md"), []byte("# Docs\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	large := bytes.Repeat([]byte("a"), workbenchMaxTextBytes+1024)
	if err := os.WriteFile(filepath.Join(project.Path, "large.txt"), large, 0o644); err != nil {
		t.Fatal(err)
	}
	bin := make([]byte, 5000)
	for i := range bin {
		bin[i] = byte(i % 251)
	}
	bin[0] = 0
	if err := os.WriteFile(filepath.Join(project.Path, "data.bin"), bin, 0o644); err != nil {
		t.Fatal(err)
	}
	// Valid 1x1 PNG so MIME/header validation accepts it.
	pngData, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project.Path, "image.png"), pngData, 0o644); err != nil {
		t.Fatal(err)
	}
	// A file with a PNG extension but invalid content must fall back to a
	// bounded binary preview instead of being sent as an image data URL.
	if err := os.WriteFile(filepath.Join(project.Path, "bad.png"), []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 'x'}, 0o644); err != nil {
		t.Fatal(err)
	}

	// Symlink pointing outside must never be listed or readable.
	outsideDir := t.TempDir()
	outsideSecret := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideSecret, []byte("outside secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	symlinkCreated := os.Symlink(outsideSecret, filepath.Join(project.Path, "escape.txt")) == nil

	list, err := app.WorkbenchFiles(project.ID, "")
	if err != nil {
		t.Fatalf("WorkbenchFiles root: %v", err)
	}
	if list.Path != "" || list.ProjectID != project.ID || len(list.Entries) == 0 {
		t.Fatalf("root listing = %+v", list)
	}
	seen := map[string]WorkbenchFileEntry{}
	for _, e := range list.Entries {
		seen[e.Name] = e
		if e.Name == workbenchInternalMarker || e.Name == workbenchInternalDir {
			t.Errorf("internal metadata leaked in listing: %+v", e)
		}
		if e.Name == "escape.txt" {
			t.Errorf("symlink entry leaked in listing: %+v", e)
		}
	}
	if e, ok := seen["notes.txt"]; !ok || e.IsDir || e.Path != "notes.txt" || e.SizeBytes != int64(len("hello workbench\n")) {
		t.Errorf("notes.txt entry = %+v ok=%v", e, ok)
	}
	if e, ok := seen["docs"]; !ok || !e.IsDir || e.Path != "docs" {
		t.Errorf("docs entry = %+v ok=%v", e, ok)
	}
	sub, err := app.WorkbenchFiles(project.ID, "docs")
	if err != nil {
		t.Fatal(err)
	}
	if sub.Path != "docs" || len(sub.Entries) != 1 || sub.Entries[0].Path != "docs/readme.md" {
		t.Errorf("sub listing = %+v", sub)
	}

	// Traversal, absolute paths, and internal metadata are rejected.
	for _, bad := range []string{
		"../", "docs/../../", "../secret.txt", "docs/../notes.txt", outsideSecret,
		"..\\secret.txt", "C:\\Windows\\win.ini", "\\\\server\\share\\x",
		"notes.txt:ads", workbenchInternalMarker, ".AGENT1337-PROJECT.JSON",
		".agent1337\\x", "bad\x00name",
	} {
		if _, err := app.WorkbenchFiles(project.ID, bad); err == nil && bad != workbenchInternalMarker {
			t.Errorf("WorkbenchFiles accepted unsafe path %q", bad)
		}
		if _, err := app.WorkbenchFilePreview(project.ID, bad); err == nil {
			t.Errorf("WorkbenchFilePreview accepted unsafe path %q", bad)
		}
	}
	if symlinkCreated {
		if _, err := app.WorkbenchFilePreview(project.ID, "escape.txt"); err == nil {
			t.Error("WorkbenchFilePreview followed symlink outside project")
		}
	}

	text, err := app.WorkbenchFilePreview(project.ID, "notes.txt")
	if err != nil {
		t.Fatal(err)
	}
	if text.Kind != "text" || text.Content != "hello workbench\n" || text.Path != "notes.txt" || text.Truncated {
		t.Errorf("text preview = %+v", text)
	}

	trunc, err := app.WorkbenchFilePreview(project.ID, "large.txt")
	if err != nil {
		t.Fatal(err)
	}
	if trunc.Kind != "text" || !trunc.Truncated || len(trunc.Content) != workbenchMaxTextBytes || trunc.Message == "" {
		t.Errorf("large preview boundedness = kind=%s truncated=%v len=%d msg=%q", trunc.Kind, trunc.Truncated, len(trunc.Content), trunc.Message)
	}

	img, err := app.WorkbenchFilePreview(project.ID, "image.png")
	if err != nil {
		t.Fatal(err)
	}
	if img.Kind != "image" || !strings.HasPrefix(img.DataURL, "data:image/png;base64,") {
		t.Errorf("image preview = kind=%s dataURL=%q", img.Kind, img.DataURL)
	}
	badPng, err := app.WorkbenchFilePreview(project.ID, "bad.png")
	if err != nil {
		t.Fatal(err)
	}
	if badPng.Kind != "binary" || badPng.DataURL != "" || len(badPng.Hex) == 0 {
		t.Errorf("invalid png preview = %+v, want bounded binary fallback", badPng)
	}

	hexed, err := app.WorkbenchFilePreview(project.ID, "data.bin")
	if err != nil {
		t.Fatal(err)
	}
	if hexed.Kind != "binary" || !hexed.Truncated || len(hexed.Hex) == 0 || len(hexed.Hex) > workbenchHexPreviewBytes/16 {
		t.Errorf("binary preview = kind=%s truncated=%v rows=%d", hexed.Kind, hexed.Truncated, len(hexed.Hex))
	}

	// HTML/SVG/Markdown are returned only as inert text previews, never as
	// executable content or active image MIME data.
	for name, content := range map[string]string{
		"page.html":  "<html><script>alert(1)</script></html>",
		"vector.svg": `<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"></svg>`,
		"readme.md":  "# Heading\n\n**bold**",
	} {
		if err := os.WriteFile(filepath.Join(project.Path, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		pv, err := app.WorkbenchFilePreview(project.ID, name)
		if err != nil {
			t.Fatalf("preview %s: %v", name, err)
		}
		if pv.Kind != "text" || pv.Content != content || pv.DataURL != "" {
			t.Errorf("%s preview must be inert text: %+v", name, pv)
		}
	}

	// No tool tasks, Runs, messages, or conversations were created by reads.
	if tasks, _ := app.db.ListTasks(ctx, 20); len(tasks) != 0 {
		t.Errorf("Workbench reads created tasks: %+v", tasks)
	}
}

func TestWorkbenchTaskArtifactsProvenanceAndCrossProjectIsolation(t *testing.T) {
	app := newWorkspaceTestApp(t)
	ctx := context.Background()
	projectA, err := app.WorkspaceCreate("Workbench A")
	if err != nil {
		t.Fatal(err)
	}
	projectB, err := app.WorkspaceCreate("Workbench B")
	if err != nil {
		t.Fatal(err)
	}
	convA, err := app.db.CreateConversation(ctx, "A chat", projectA.ID)
	if err != nil {
		t.Fatal(err)
	}
	runA, err := app.db.InsertRun(ctx, store.Run{
		ConversationID: convA.ID,
		ProjectID:      projectA.ID,
		Trigger:        store.RunTriggerPlaybook,
		Status:         store.RunStatusCompleted,
	})
	if err != nil {
		t.Fatal(err)
	}
	taskID := "t_wb_a"
	params := `{"targets":"127.0.0.1"}`
	if err := app.db.CreateTask(ctx, store.Task{
		ID:             taskID,
		ConversationID: &convA.ID,
		RunID:          runA.ID,
		Tool:           "port_scan",
		ToolVersion:    "1.0.0",
		Status:         "completed",
		Params:         params,
		Workdir:        projectA.Path,
		CreatedAt:      100,
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.db.InsertResults(ctx, taskID, []store.ResultRow{
		{Seq: 1, Target: "127.0.0.1", Port: 80, State: "open", Detail: "http"},
		{Seq: 2, Target: "10.0.0.1", State: "closed"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.db.InsertLogs(ctx, taskID, []store.LogRow{
		{Seq: 1, TS: 1, Level: "info", Msg: "one"},
		{Seq: 2, TS: 2, Level: "info", Msg: "two"},
		{Seq: 3, TS: 3, Level: "warn", Msg: "three"},
	}); err != nil {
		t.Fatal(err)
	}
	outFile := filepath.Join(projectA.Path, "Results", "output.txt")
	if err := os.WriteFile(outFile, []byte("artifact output\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.db.InsertArtifact(ctx, store.Artifact{
		ID: "f_wb_in", TaskID: taskID, Name: "output.txt", Path: outFile,
		Kind: "text", SizeBytes: 16, CreatedAt: 101,
	}); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("outside artifact"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.db.InsertArtifact(ctx, store.Artifact{
		ID: "f_wb_out", TaskID: taskID, Name: "outside.txt", Path: outside,
		Kind: "text", SizeBytes: 16, CreatedAt: 102,
	}); err != nil {
		t.Fatal(err)
	}

	tasks, err := app.WorkbenchTasks(projectA.ID, 20)
	if err != nil || len(tasks) != 1 || tasks[0].ID != taskID || tasks[0].RunID != runA.ID {
		t.Fatalf("WorkbenchTasks A = %+v err=%v", tasks, err)
	}
	detail, err := app.WorkbenchTask(projectA.ID, taskID)
	if err != nil {
		t.Fatalf("WorkbenchTask: %v", err)
	}
	if detail.Tool != "port_scan" || detail.ProjectID != projectA.ID || detail.Params["targets"] != "127.0.0.1" {
		t.Errorf("task context = %+v", detail)
	}
	logs, err := app.WorkbenchTaskLogs(projectA.ID, taskID, 2)
	if err != nil || len(logs) != 2 || logs[0].Seq != 2 || logs[1].Seq != 3 {
		t.Errorf("bounded logs = %+v err=%v", logs, err)
	}
	page, err := app.WorkbenchTaskResults(projectA.ID, taskID, "open", "", "seq", "asc", 0, 10)
	if err != nil || page.Total != 1 || len(page.Rows) != 1 || page.Rows[0].Port != 80 {
		t.Errorf("filtered results = %+v err=%v", page, err)
	}
	search, err := app.WorkbenchTaskResults(projectA.ID, taskID, "", "10.0.0.1", "seq", "asc", 0, 10)
	if err != nil || search.Total != 1 || search.Rows[0].Target != "10.0.0.1" {
		t.Errorf("search results = %+v err=%v", search, err)
	}

	arts, err := app.WorkbenchArtifacts(projectA.ID, 50)
	if err != nil {
		t.Fatalf("WorkbenchArtifacts: %v", err)
	}
	byID := map[string]WorkbenchArtifact{}
	for _, a := range arts {
		byID[a.ID] = a
	}
	in, ok := byID["f_wb_in"]
	if !ok || !in.Readable || in.Path != "Results/output.txt" || in.TaskID != taskID || in.RunID != runA.ID || in.ConversationID != convA.ID || in.Tool != "port_scan" {
		t.Errorf("in-project artifact = %+v", in)
	}
	out, ok := byID["f_wb_out"]
	if !ok || out.Readable || out.Path != "" || out.Unavailable == "" {
		t.Errorf("outside artifact = %+v", out)
	}
	taskArts, err := app.WorkbenchTaskArtifacts(projectA.ID, taskID)
	if err != nil || len(taskArts) != 2 {
		t.Fatalf("task artifacts = %+v err=%v", taskArts, err)
	}

	preview, err := app.WorkbenchArtifactPreview(projectA.ID, "f_wb_in")
	if err != nil || preview.Kind != "text" || preview.Content != "artifact output\n" {
		t.Errorf("artifact preview = %+v err=%v", preview, err)
	}
	// Workbench reads never inject file/output content into conversation or
	// model context: no messages are created or modified.
	var messageCount int
	if err := app.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE conversation_id = ?`, convA.ID).Scan(&messageCount); err != nil {
		t.Fatal(err)
	}
	if messageCount != 0 {
		t.Errorf("workbench reads created %d conversation messages; want 0", messageCount)
	}
	if _, err := app.WorkbenchArtifactPreview(projectA.ID, "f_wb_out"); err == nil {
		t.Error("artifact preview allowed path outside project")
	}

	// Cross-project access is rejected at every Workbench boundary.
	if _, err := app.WorkbenchTask(projectB.ID, taskID); err == nil {
		t.Error("WorkbenchTask allowed cross-project task")
	}
	if _, err := app.WorkbenchTaskLogs(projectB.ID, taskID, 10); err == nil {
		t.Error("WorkbenchTaskLogs allowed cross-project task")
	}
	if _, err := app.WorkbenchTaskResults(projectB.ID, taskID, "", "", "seq", "asc", 0, 10); err == nil {
		t.Error("WorkbenchTaskResults allowed cross-project task")
	}
	if _, err := app.WorkbenchTaskArtifacts(projectB.ID, taskID); err == nil {
		t.Error("WorkbenchTaskArtifacts allowed cross-project task")
	}
	if _, err := app.WorkbenchArtifactPreview(projectB.ID, "f_wb_in"); err == nil {
		t.Error("WorkbenchArtifactPreview allowed cross-project artifact")
	}
	if listB, err := app.WorkbenchArtifacts(projectB.ID, 50); err != nil || len(listB) != 0 {
		t.Errorf("project B artifacts leaked: %+v err=%v", listB, err)
	}
	if tasksB, err := app.WorkbenchTasks(projectB.ID, 20); err != nil || len(tasksB) != 0 {
		t.Errorf("project B tasks leaked: %+v err=%v", tasksB, err)
	}
	if _, err := app.WorkbenchFiles(projectB.ID, "../"+filepath.Base(projectA.Path)); err == nil {
		t.Error("WorkbenchFiles allowed traversal into sibling project")
	}

	// A task without project provenance is not readable from any project.
	convGeneral, _ := app.db.CreateConversation(ctx, "General", "")
	unowned := "t_wb_general"
	if err := app.db.CreateTask(ctx, store.Task{
		ID: unowned, ConversationID: &convGeneral.ID, Tool: "port_scan", ToolVersion: "1.0.0",
		Status: "completed", Params: "{}", Workdir: app.workspace, CreatedAt: 200,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.WorkbenchTask(projectA.ID, unowned); err == nil {
		t.Error("WorkbenchTask allowed task without project provenance")
	}
}

func TestWorkbenchConcurrentSymlinkSwapCannotEscapeProject(t *testing.T) {
	app := newWorkspaceTestApp(t)
	project, err := app.WorkspaceCreate("Workbench Race")
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside-secret.txt")
	const secret = "OUTSIDE-SECRET-CONTENT"
	if err := os.WriteFile(outside, []byte(secret), 0o644); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(project.Path, "race.txt")
	if err := os.WriteFile(target, []byte("inside-safe"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(project.Path, "swap-link.tmp")); err != nil {
		t.Skipf("symlink unavailable on this platform: %v", err)
	}
	if err := os.WriteFile(filepath.Join(project.Path, "swap-file.tmp"), []byte("inside-safe"), 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	stop := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			_ = os.Rename(filepath.Join(project.Path, "swap-link.tmp"), target)
			_ = os.Rename(filepath.Join(project.Path, "swap-file.tmp"), target)
		}
	}()
	for i := 0; i < 150; i++ {
		pv, err := app.WorkbenchFilePreview(project.ID, "race.txt")
		if err == nil && strings.Contains(pv.Content, secret) {
			close(stop)
			<-done
			t.Fatalf("preview followed concurrently swapped symlink outside project")
		}
	}
	close(stop)
	<-done
}

func TestWorkbenchArtifactSymlinkEscapeRejected(t *testing.T) {
	app := newWorkspaceTestApp(t)
	ctx := context.Background()
	project, err := app.WorkspaceCreate("Workbench Symlink")
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(project.Path, "Results", "link.txt")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink unavailable on this platform: %v", err)
	}
	conv, _ := app.db.CreateConversation(ctx, "chat", project.ID)
	taskID := "t_wb_link"
	if err := app.db.CreateTask(ctx, store.Task{
		ID: taskID, ConversationID: &conv.ID, Tool: "port_scan", ToolVersion: "1.0.0",
		Status: "completed", Params: "{}", Workdir: project.Path, CreatedAt: 300,
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.db.InsertArtifact(ctx, store.Artifact{
		ID: "f_wb_link", TaskID: taskID, Name: "link.txt", Path: link,
		Kind: "text", SizeBytes: 6, CreatedAt: 301,
	}); err != nil {
		t.Fatal(err)
	}
	arts, err := app.WorkbenchArtifacts(project.ID, 10)
	if err != nil || len(arts) != 1 || arts[0].Readable || arts[0].Path != "" {
		t.Errorf("symlink artifact should be unreadable: %+v err=%v", arts, err)
	}
	if _, err := app.WorkbenchArtifactPreview(project.ID, "f_wb_link"); err == nil {
		t.Error("artifact preview followed symlink outside project")
	}
}
