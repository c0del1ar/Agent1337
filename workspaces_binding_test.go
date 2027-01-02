package main

// Registri proyek multi-workspace (PLAN/08 post-MVP): tambah/hapus,
// validasi pencegahan bersarang, routing percakapan → folder proyek,
// dan jejak auditnya.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/agent"
	"agent1337/internal/audit"
	"agent1337/internal/gateway"
	"agent1337/internal/llm"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
)

func newWorkspaceTestApp(t *testing.T) *App {
	t.Helper()
	return newWorkspaceTestAppWithHost(t, nil)
}

func newWorkspaceTestAppWithHost(t *testing.T, host desktopHost) *App {
	t.Helper()
	workspace := t.TempDir()
	db, err := store.Open(filepath.Join(workspace, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	aud, err := audit.Open(workspace, db, nil)
	if err != nil {
		t.Fatalf("audit.Open: %v", err)
	}
	// Manifest tool harus terdaftar supaya report bisa memetakan
	// MITRE/category dari task sintetis.
	registerAllToolsOnce()
	tasks := taskmgr.New(db, workspace, nil)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	// Worker pool hidup supaya task dari PlaybookRun benar-benar jalan.
	tasks.Start(ctx)
	gw := gateway.New(db, aud, tasks, nil)
	app := NewApp(Deps{
		desktop:   host,
		DB:        db,
		Audit:     aud,
		Workspace: workspace,
		Tasks:     tasks,
		Gateway:   gw,
		Agent: agent.New(gw, db,
			func(context.Context) (*llm.Client, error) { return nil, errors.New("no provider") },
			nil, nil),
	})
	app.startup(ctx)
	t.Cleanup(tasks.Stop)
	return app
}

func TestWorkspaceAddRemoveRoundTrip(t *testing.T) {
	app := newWorkspaceTestApp(t)

	projectRoot := filepath.Join(t.TempDir(), "projects", "clientA")
	entry, err := app.workspaceAddPath(projectRoot)
	if err != nil {
		t.Fatalf("workspaceAddPath: %v", err)
	}
	if entry.Name != "clientA" || entry.Path != projectRoot {
		t.Fatalf("entry = %+v, ingin clientA di %s", entry, projectRoot)
	}
	// Layout folder proyek dibuat — audit/Attachments/Results/logs.
	for _, dir := range []string{"audit", "Attachments", "Results", "logs"} {
		if st, err := os.Stat(filepath.Join(projectRoot, dir)); err != nil || !st.IsDir() {
			t.Errorf("folder %s tidak dibuat: %v", dir, err)
		}
	}

	list, err := app.WorkspaceList()
	if err != nil || len(list) != 1 || list[0].ID != entry.ID {
		t.Fatalf("WorkspaceList = %+v/%v, ingin satu entry", list, err)
	}

	// Hapus dari registri: folder + isinya tidak disentuh.
	if err := app.WorkspaceRemove(entry.ID); err != nil {
		t.Fatalf("WorkspaceRemove: %v", err)
	}
	if list, _ := app.WorkspaceList(); len(list) != 0 {
		t.Fatalf("setelah remove list = %+v, ingin kosong", list)
	}
	if _, err := os.Stat(filepath.Join(projectRoot, "Results")); err != nil {
		t.Errorf("folder proyek tidak boleh ikut terhapus: %v", err)
	}

	// Jejak audit add + remove.
	for _, ev := range []audit.Event{audit.EventWorkspaceAdd, audit.EventWorkspaceRemove} {
		rows, err := app.db.Query("SELECT count(*) FROM audit WHERE event = ?", string(ev))
		if err != nil {
			t.Fatal(err)
		}
		var n int
		rows.Next()
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		rows.Close()
		if n != 1 {
			t.Errorf("audit %s = %d baris, ingin 1", ev, n)
		}
	}
}

func TestWorkspaceAddRejectsBadPaths(t *testing.T) {
	app := newWorkspaceTestApp(t)

	// Workspace utama sendiri.
	if _, err := app.workspaceAddPath(app.workspace); err == nil {
		t.Error("workspace utama diterima, ingin ditolak")
	}
	// Di dalam workspace utama.
	if _, err := app.workspaceAddPath(filepath.Join(app.workspace, "nested")); err == nil {
		t.Error("proyek di dalam workspace utama diterima, ingin ditolak")
	}

	// Proyek pertama sah, lalu nested terhadapnya ditolak.
	outer := filepath.Join(t.TempDir(), "clientA")
	if _, err := app.workspaceAddPath(outer); err != nil {
		t.Fatalf("proyek luar: %v", err)
	}
	if _, err := app.workspaceAddPath(filepath.Join(outer, "inner")); err == nil {
		t.Error("proyek bersarang diterima, ingin ditolak")
	}
	if _, err := app.workspaceAddPath(outer); err == nil {
		t.Error("proyek duplikat diterima, ingin ditolak")
	}
	if list, _ := app.WorkspaceList(); len(list) != 1 {
		t.Fatalf("list = %d proyek, ingin 1 (yang ditolak jangan ikut)", len(list))
	}
}

func TestWorkspaceForConversationRouting(t *testing.T) {
	app := newWorkspaceTestApp(t)

	entry, err := app.workspaceAddPath(filepath.Join(t.TempDir(), "clientA"))
	if err != nil {
		t.Fatal(err)
	}
	proj, err := app.db.CreateConversation(context.Background(), "", entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	general, err := app.db.CreateConversation(context.Background(), "", "")
	if err != nil {
		t.Fatal(err)
	}

	ws, ok := app.workspaceForConversation(proj.ID)
	if !ok || ws != entry.Path {
		t.Fatalf("project conv → %q/%v, ingin %q", ws, ok, entry.Path)
	}
	if ws, ok := app.workspaceForConversation(general.ID); ok || ws != "" {
		t.Fatalf("general conv → %q/%v, ingin tanpa proyek", ws, ok)
	}
	if ws, ok := app.workspaceForConversation(""); ok || ws != "" {
		t.Fatalf("conv kosong → %q/%v, ingin tanpa proyek", ws, ok)
	}

	// Proyek dilepas → resolver tidak lagi mengarah ke folder itu.
	if err := app.WorkspaceRemove(entry.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := app.workspaceForConversation(proj.ID); ok {
		t.Error("proyek sudah dilepas tapi masih resolve")
	}

	// ConversationCreate menolak workspaceID yang tidak dikenal.
	if _, err := app.ConversationCreate("ws_tidak_ada"); err == nil {
		t.Error("ConversationCreate menerima proyek fiktif")
	}
}

func TestProjectExportReport(t *testing.T) {
	app := newWorkspaceTestApp(t)
	ctx := context.Background()

	entry, err := app.workspaceAddPath(filepath.Join(t.TempDir(), "clientA"))
	if err != nil {
		t.Fatal(err)
	}
	convA, err := app.db.CreateConversation(ctx, "External scan", entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	convB, err := app.db.CreateConversation(ctx, "", entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Percakapan umum TIDAK boleh masuk laporan proyek.
	if _, err := app.db.CreateConversation(ctx, "general", ""); err != nil {
		t.Fatal(err)
	}

	convID := convA.ID
	taskA := store.Task{ID: "t_proj_1", ConversationID: &convID, Tool: "discover_hosts",
		ToolVersion: "1.0.0", Status: "completed", CreatedAt: 1000,
		Workdir: filepath.Join(entry.Path, "Results", "t_proj_1")}
	if err := app.db.CreateTask(ctx, taskA); err != nil {
		t.Fatal(err)
	}
	convID2 := convB.ID
	taskB := store.Task{ID: "t_proj_2", ConversationID: &convID2, Tool: "port_scan",
		ToolVersion: "1.0.0", Status: "completed", CreatedAt: 2000,
		Workdir: filepath.Join(entry.Path, "Results", "t_proj_2")}
	if err := app.db.CreateTask(ctx, taskB); err != nil {
		t.Fatal(err)
	}

	path, err := app.ProjectExportReport(entry.ID)
	if err != nil {
		t.Fatalf("ProjectExportReport: %v", err)
	}
	if !strings.HasPrefix(path, filepath.Join(entry.Path, "Reports")) || !strings.HasSuffix(path, ".html") {
		t.Fatalf("path = %s, ingin di <proyek>/Reports/*.html", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	for _, want := range []string{
		"Project: clientA", "2 chats", "2 tasks",
		"External scan", "Untitled chat", "Discover Hosts", "Port Scan",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("laporan proyek tidak memuat %q", want)
		}
	}
	if strings.Contains(doc, ">general<") {
		t.Error("percakapan umum bocor ke laporan proyek")
	}

	// Proyek fiktif ditolak.
	if _, err := app.ProjectExportReport("ws_tidak_ada"); err == nil {
		t.Error("proyek fiktif diterima")
	}
}
