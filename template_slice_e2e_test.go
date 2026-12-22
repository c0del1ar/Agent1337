package main

// Slice completion (ticket #70): bukti tingkat e2e untuk dua kriteria —
// laporan proyek memuat temuan template_scan, dan tool baru menjalankan
// sebagai langkah playbook lewat gateway.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agent1337/internal/store"
)

// e2eAuditHasEvent membaca jejak JSONL audit workspace e2e (pola sama
// dengan auditHasEvent di package gateway).
func e2eAuditHasEvent(t *testing.T, workspace, event, tool string) bool {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(workspace, "audit", "audit-*.jsonl"))
	if err != nil || len(files) == 0 {
		t.Fatalf("file audit tidak ditemukan di %s: %v", workspace, err)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("baca %s: %v", f, err)
		}
		for _, line := range strings.Split(string(raw), "\n") {
			var rec struct {
				Event string `json:"event"`
				Tool  string `json:"tool"`
			}
			if json.Unmarshal([]byte(line), &rec) == nil && rec.Event == event && rec.Tool == tool {
				return true
			}
		}
	}
	return false
}

func TestTemplateScanFindingInProjectReport(t *testing.T) {
	app, db, _, _, _ := newE2EApp(t)

	projRoot := t.TempDir()
	entry, err := app.workspaceAddPath(projRoot)
	if err != nil {
		t.Fatalf("workspaceAddPath: %v", err)
	}
	conv, err := app.ConversationCreate(entry.ID)
	if err != nil {
		t.Fatalf("ConversationCreate: %v", err)
	}

	// Task template_scan selesai (workdir kosong cukup — yang dibuktikan
	// adalah temuan di ledger, bukan rows).
	now := time.Now().Unix()
	if err := db.CreateTask(context.Background(), store.Task{
		ID: "t_ts_report", ConversationID: &conv.ID,
		Tool: "template_scan", ToolVersion: "0.1.0", Status: "completed",
		Params: `{"targets":["example.com"]}`, Workdir: t.TempDir(),
		CreatedAt: now, FinishedAt: &now,
	}); err != nil {
		t.Fatal(err)
	}

	// Temuan yang di-auto-file template_scan (jalur #69) masuk ledger
	// proyek — laporan WAJIB menampilkannya (inti deliverable bug bounty).
	finding := store.Finding{
		ProjectID: entry.ID, ConversationID: conv.ID,
		Title: "[sqli-login] SQL Injection", Severity: "high",
		VRTID:      "server_side_injection.sql_injection",
		Asset:      "http://example.com/login",
		BodyMD:     "Template scan match.",
		SourceTool: "template_scan",
	}
	if _, err := db.InsertFinding(context.Background(), finding); err != nil {
		t.Fatalf("InsertFinding: %v", err)
	}

	dst, err := app.ProjectExportReport(entry.ID)
	if err != nil {
		t.Fatalf("ProjectExportReport: %v", err)
	}
	html, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("baca laporan: %v", err)
	}
	h := string(html)
	for _, want := range []string{
		"[sqli-login] SQL Injection",
		"server_side_injection.sql_injection",
		"template_scan",
		"example.com/login",
	} {
		if !strings.Contains(h, want) {
			t.Errorf("laporan proyek harus memuat %q", want)
		}
	}
}

func TestPlaybookRunsNewUtilitySteps(t *testing.T) {
	app, _, _, _, e2eWorkspace := newE2EApp(t)
	ctx := context.Background()

	// Langkah dari tool baru wave ini — encode_chain + payload_craft
	// tidak bisa: payload_craft kelas offensive (parkir menunggu approval
	// di luar cakupan runner playbook); encode_chain + wordlist_info
	// benign dan membuktikan komposibilitas manifest-driven.
	pb, err := app.PlaybookSave(Playbook{
		Name: "utility wave steps",
		Steps: []PlaybookStep{
			{Tool: "encode_chain", Params: map[string]any{"input": "a b", "ops": "url,base64"}},
			{Tool: "wordlist_info", Params: map[string]any{}},
		},
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	project, err := app.WorkspaceCreate("Playbook Wave")
	if err != nil {
		t.Fatal(err)
	}
	conv, err := app.db.CreateConversation(ctx, "playbook wave", project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.PlaybookRun(pb.ID, project.ID, conv.ID); err != nil {
		t.Fatalf("run: %v", err)
	}
	app.playbookRunsWait()

	// Jejak audit e2e ada di workspace yang dibuat newE2EApp.
	if !e2eAuditHasEvent(t, e2eWorkspace, "tool.invoke", "encode_chain") {
		t.Error("langkah encode_chain harus terinvoke lewat gateway")
	}
	if !e2eAuditHasEvent(t, e2eWorkspace, "tool.invoke", "wordlist_info") {
		t.Error("langkah wordlist_info harus terinvoke lewat gateway")
	}
}
