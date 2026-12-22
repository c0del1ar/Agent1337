package main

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

// TestProjectExportStix: proyek dengan satu task ioc_extract (artifact
// iocs.json nyata) + temuan blocklist_check → bundle STIX 2.1 berisi
// indicator dengan pattern yang benar, tersimpan di <proyek>/Reports/.
func TestProjectExportStix(t *testing.T) {
	app, db, _, _, _ := newE2EApp(t)

	// Proyek nyata lewat workspaceAddPath supaya folder Reports/ dibuat
	// oleh jalur produksi.
	projRoot := t.TempDir()
	entry, err := app.workspaceAddPath(projRoot)
	if err != nil {
		t.Fatalf("workspaceAddPath: %v", err)
	}
	conv, err := app.ConversationCreate(entry.ID)
	if err != nil {
		t.Fatalf("ConversationCreate: %v", err)
	}

	// Task ioc_extract dengan workdir + iocs.json yang sudah final.
	now := time.Now().Unix()
	workdir := t.TempDir()
	iocs := map[string]any{
		"file": "sample.log", "uniqueTotal": 5,
		"iocs": map[string]any{
			"sha256":  []string{strings.Repeat("ab", 32)},
			"ips":     []string{"203.0.113.7", "2001:db8::1"},
			"domains": []string{"evil.example.com"},
			"urls":    []string{"https://evil.example.com/payload"},
			"emails":  []string{"attacker@evil.example.com"},
		},
	}
	raw, _ := json.Marshal(iocs)
	if err := os.WriteFile(filepath.Join(workdir, "iocs.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateTask(context.Background(), store.Task{
		ID: "t_stix_ioc", ConversationID: &conv.ID,
		Tool: "ioc_extract", ToolVersion: "1.0.0", Status: "completed",
		Params: `{"sample":"att:x"}`, Workdir: workdir,
		CreatedAt: now, FinishedAt: &now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertArtifact(context.Background(), store.Artifact{
		ID: "f_stix_1", TaskID: "t_stix_ioc", Name: "iocs.json",
		Path: filepath.Join(workdir, "iocs.json"), Kind: "json", CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	// Task blocklist_check dengan satu baris "listed" (IPv4).
	if err := db.CreateTask(context.Background(), store.Task{
		ID: "t_stix_bl", ConversationID: &conv.ID,
		Tool: "blocklist_check", ToolVersion: "1.0.0", Status: "completed",
		Params: `{"targets":["198.51.100.9"]}`, Workdir: t.TempDir(),
		CreatedAt: now, FinishedAt: &now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertResults(context.Background(), "t_stix_bl", []store.ResultRow{
		{Seq: 1, Target: "198.51.100.9", State: "listed", Detail: "Spamhaus DROP"},
		{Seq: 2, Target: "192.0.2.1", State: "clean", Detail: ""},
	}); err != nil {
		t.Fatal(err)
	}

	path, err := app.ProjectExportStix(entry.ID)
	if err != nil {
		t.Fatalf("ProjectExportStix: %v", err)
	}
	if !strings.HasPrefix(filepath.Base(path), sanitizeReportName(entry.Name)) {
		t.Errorf("nama file %q tidak memakai nama proyek", filepath.Base(path))
	}
	if filepath.Dir(path) != filepath.Join(entry.Path, "Reports") {
		t.Errorf("dir = %q, ingin <proyek>/Reports", filepath.Dir(path))
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read bundle: %v", err)
	}
	var doc struct {
		Type    string `json:"type"`
		Objects []struct {
			Type    string `json:"type"`
			Pattern string `json:"pattern"`
		} `json:"objects"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("bundle bukan JSON valid: %v", err)
	}
	if doc.Type != "bundle" {
		t.Fatalf("type = %q, ingin bundle", doc.Type)
	}
	patterns := map[string]bool{}
	for _, o := range doc.Objects {
		if o.Type == "indicator" {
			patterns[o.Pattern] = true
		}
	}
	wants := []string{
		"[ipv4-addr:value = '203.0.113.7']",
		"[ipv6-addr:value = '2001:db8::1']",
		"[domain-name:value = 'evil.example.com']",
		"[url:value = 'https://evil.example.com/payload']",
		"[email-addr:value = 'attacker@evil.example.com']",
		"[file:hashes.'SHA-256' = '" + strings.Repeat("ab", 32) + "']",
		"[ipv4-addr:value = '198.51.100.9']",
	}
	for _, w := range wants {
		if !patterns[w] {
			t.Errorf("bundle tidak memuat pattern %s", w)
		}
	}
	// Baris "clean" tidak boleh jadi indicator.
	if patterns["[ipv4-addr:value = '192.0.2.1']"] {
		t.Error("baris state clean ikut ter-export — hanya temuan yang boleh")
	}
}

// Proyek tanpa IOC: error yang menjelaskan, bukan bundle kosong diam-diam.
func TestProjectExportStixNoIOCs(t *testing.T) {
	app, _, _, _, _ := newE2EApp(t)
	entry, err := app.workspaceAddPath(t.TempDir())
	if err != nil {
		t.Fatalf("workspaceAddPath: %v", err)
	}
	if _, err := app.ProjectExportStix(entry.ID); err == nil {
		t.Fatal("ProjectExportStix tanpa IOC = nil, ingin error")
	}
}

// Proyek tidak dikenal: error, bukan panic.
func TestProjectExportStixUnknownProject(t *testing.T) {
	app, _, _, _, _ := newE2EApp(t)
	if _, err := app.ProjectExportStix("ws_hantu"); err == nil {
		t.Fatal("ProjectExportStix(proyek hantu) = nil, ingin error")
	}
}

// Conversationless project Runs (Playbook runs) contribute IOC indicators to
// the same project STIX export as conversation-bound tasks.
func TestProjectExportStixIncludesConversationlessRunTasks(t *testing.T) {
	app, db, _, _, _ := newE2EApp(t)
	projRoot := t.TempDir()
	entry, err := app.workspaceAddPath(projRoot)
	if err != nil {
		t.Fatal(err)
	}
	run, err := db.InsertRun(context.Background(), store.Run{
		ProjectID: entry.ID, Trigger: store.RunTriggerPlaybook,
		Status: store.RunStatusCompleted,
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	workdir := t.TempDir()
	raw, _ := json.Marshal(map[string]any{
		"iocs": map[string]any{"domains": []string{"run-only.evil.example"}},
	})
	if err := os.WriteFile(filepath.Join(workdir, "iocs.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateTask(context.Background(), store.Task{
		ID: "t_stix_run", RunID: run.ID, Tool: "ioc_extract",
		ToolVersion: "1.0.0", Status: "completed", Params: `{}`,
		Workdir: workdir, CreatedAt: now, FinishedAt: &now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertArtifact(context.Background(), store.Artifact{
		ID: "f_stix_run_1", TaskID: "t_stix_run", Name: "iocs.json",
		Path: filepath.Join(workdir, "iocs.json"), Kind: "json", CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	path, err := app.ProjectExportStix(entry.ID)
	if err != nil {
		t.Fatalf("ProjectExportStix: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "[domain-name:value = 'run-only.evil.example']") {
		t.Fatalf("STIX bundle omitted conversationless run IOC: %s", data)
	}
}
