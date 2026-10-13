package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"agent1337/internal/agent"
	"agent1337/internal/audit"
	"agent1337/internal/gateway"
	"agent1337/internal/llm"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
)

// TestDevRunToolEndToEnd menguji jalur produksi penuh tanpa GUI:
// DevRunTool → gateway (validasi+audit) → taskmgr (worker, batching,
// artifact) → tool discover_hosts → store. Ini jalur yang sama dengan
// yang dipakai chat di Phase 2 (direct mode dev, E2).
func TestDevRunToolEndToEnd(t *testing.T) {
	workspace := t.TempDir()
	db, err := store.Open(filepath.Join(workspace, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()
	aud, err := audit.Open(workspace, db, nil)
	if err != nil {
		t.Fatalf("audit.Open: %v", err)
	}

	registerAllToolsOnce()
	tasks := taskmgr.New(db, workspace, nil)
	if recovered := tasks.Recover(); len(recovered) != 0 {
		t.Fatalf("unexpected recovery: %v", recovered)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tasks.Start(ctx)

	gw := gateway.New(db, aud, tasks, nil)

	app := NewApp(Deps{
		Logger:    nil,
		DB:        db,
		Audit:     aud,
		Workspace: workspace,
		Tasks:     tasks,
		Gateway:   gw,
		Agent: agent.New(gw, db,
			func(context.Context) (*llm.Client, error) { return nil, errors.New("no provider") },
			nil, nil),
	})
	// Context polos: wailsSink melewati emit, pipeline tetap penuh jalan.
	app.startup(context.Background())

	// Server dummy: TCP ping harus live.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port

	res := app.DevRunTool("discover_hosts", map[string]any{
		"targets":    "127.0.0.1",
		"method":     "tcp",
		"probe_port": port,
		"timeout_ms": 500,
	})
	if res.Status != "ok" || res.TaskID == "" {
		t.Fatalf("DevRunTool = %+v", res)
	}

	// TaskList & TaskGet harus melihat task.
	if list, err := app.TaskList(); err != nil || len(list) != 1 {
		t.Fatalf("TaskList = %v, %v", list, err)
	}

	// Tunggu terminal DI DB, bukan TaskGet (memori): status memori di-set
	// di awal finalize, sedangkan artifact/counter/status DB ditulis di
	// akhir — poll DB menjamin seluruh pipeline selesai sebelum halaman
	// hasil/artifact dibaca.
	deadline := time.After(30 * time.Second)
	for {
		row, err := db.GetTask(context.Background(), res.TaskID)
		if err != nil {
			t.Fatalf("GetTask: %v", err)
		}
		if taskmgr.Status(row.Status).Terminal() {
			if row.Status != string(taskmgr.StatusCompleted) {
				reason := ""
				if row.FailReason != nil {
					reason = *row.FailReason
				}
				t.Fatalf("status = %s (%s)", row.Status, reason)
			}
			break
		}
		select {
		case <-deadline:
			t.Fatalf("timeout; status=%s", row.Status)
		case <-time.After(20 * time.Millisecond):
		}
	}

	page, err := app.TaskResultsPage(res.TaskID, "live", "", "seq", "asc", 0, 10)
	if err != nil {
		t.Fatalf("TaskResultsPage: %v", err)
	}
	if page.Total != 1 || len(page.Rows) != 1 || page.Rows[0].Target != "127.0.0.1" {
		t.Fatalf("results = %+v", page)
	}

	files, err := app.TaskArtifacts(res.TaskID)
	if err != nil || len(files) < 3 {
		t.Fatalf("artifacts = %v, %v", files, err)
	}
	var names []string
	for _, f := range files {
		names = append(names, f.Name)
	}
	for _, want := range []string{"live-hosts.txt", "live-hosts.jsonl", "summary.json", "task.log"} {
		found := false
		for _, n := range names {
			if n == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("artifact %s tidak ada: %v", want, names)
		}
	}

	// Logs via binding.
	logs, err := app.TaskLogTail(res.TaskID, 50)
	if err != nil || len(logs) == 0 {
		t.Fatalf("logs = %v, %v", logs, err)
	}

	// Audit tool.invoke tercatat.
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM audit WHERE event='tool.invoke' AND outcome='ok'`).Scan(&n)
	if n != 1 {
		t.Fatalf("audit invoke = %d, want 1", n)
	}
}

func TestWorkspaceOpenRejectsOutside(t *testing.T) {
	app := &App{workspace: "/tmp/agent1337-ws"}
	if err := app.WorkspaceOpen("/etc/passwd"); err == nil {
		t.Fatal("path luar workspace harus ditolak")
	}
}

// TestEmptyListsMarshalAsEmptyArrays mengunci akar bug blank screen:
// nil slice Go di-serialisasi JSON menjadi null — koleksi apa pun dari
// DB kosong wajib sampai ke frontend sebagai [], bukan null.
func TestEmptyListsMarshalAsEmptyArrays(t *testing.T) {
	workspace := t.TempDir()
	db, err := store.Open(filepath.Join(workspace, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()
	aud, err := audit.Open(workspace, db, nil)
	if err != nil {
		t.Fatalf("audit.Open: %v", err)
	}
	registerAllToolsOnce()
	tasks := taskmgr.New(db, workspace, nil)
	gw := gateway.New(db, aud, tasks, nil)
	agentRT := agent.New(gw, db,
		func(context.Context) (*llm.Client, error) { return nil, errors.New("no provider") },
		nil, nil)
	app := NewApp(Deps{
		DB: db, Audit: aud,
		Workspace: workspace, Tasks: tasks, Gateway: gw, Agent: agentRT,
	})
	app.startup(context.Background())

	conv, err := app.ConversationCreate("")
	if err != nil {
		t.Fatalf("ConversationCreate: %v", err)
	}

	list, _ := app.TaskList()
	if b, _ := json.Marshal(list); string(b) == "null" {
		t.Fatal("TaskList = null, want []")
	}
	convs, _ := app.ConversationList()
	if b, _ := json.Marshal(convs); string(b) == "null" {
		t.Fatal("ConversationList = null, want []")
	}
	detail, err := app.ConversationGet(conv.ID)
	if err != nil {
		t.Fatalf("ConversationGet: %v", err)
	}
	if b, _ := json.Marshal(detail.Messages); string(b) == "null" {
		t.Fatal("Messages = null, want []")
	}
	page, _ := app.TaskResultsPage("t_missing", "", "", "seq", "asc", 0, 10)
	if b, _ := json.Marshal(page.Rows); string(b) == "null" {
		t.Fatal("Rows = null, want []")
	}
	arts, _ := app.TaskArtifacts("t_missing")
	if b, _ := json.Marshal(arts); string(b) == "null" {
		t.Fatal("Artifacts = null, want []")
	}
	logs, _ := app.TaskLogTail("t_missing", 10)
	if b, _ := json.Marshal(logs); string(b) == "null" {
		t.Fatal("Logs = null, want []")
	}
	toolsList := app.ToolList()
	if len(toolsList) == 0 {
		t.Fatal("ToolList kosong")
	}
}

// Tombol attach global: jenis lampiran dideteksi dari isi file —
// gambar (per ekstensi) → vision, teks → target list, biner → sample.
func TestClassifyAttachment(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		return p
	}

	// Gambar: keputusan dari ekstensi (isi tak relevan bagi klasifikasi).
	// PNG byte signature dipakai supaya file juga sah untuk import vision.
	png := write("shot.png", "\x89PNG\r\n\x1a\nrest")
	if k, err := classifyAttachment(png); err != nil || k != "image" {
		t.Errorf("png → %q, %v; mau image", k, err)
	}

	// Teks: daftar target / dump teks ASCII/UTF-8.
	txt := write("targets.txt", "10.0.0.1\n10.0.0.2\nexample.com\n")
	if k, err := classifyAttachment(txt); err != nil || k != "targets" {
		t.Errorf("text → %q, %v; mau targets", k, err)
	}
	utf8File := write("notes.md", "# Judul\n\ncafé ☕ — catatan pengguna\n")
	if k, err := classifyAttachment(utf8File); err != nil || k != "targets" {
		t.Errorf("utf8 → %q, %v; mau targets", k, err)
	}

	// Biner: NUL byte / invalid UTF-8 → sample.
	bin := write("malware.bin", "MZ\x00\x00\x03\x00\x00\x00\xff\xff")
	if k, err := classifyAttachment(bin); err != nil || k != "sample" {
		t.Errorf("binary → %q, %v; mau sample", k, err)
	}

	// File yang tidak bisa dibaca → error, bukan klasifikasi diam-diam.
	if _, err := classifyAttachment(filepath.Join(dir, "missing.bin")); err == nil {
		t.Error("file hilang: ingin error")
	}
}
