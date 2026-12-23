package main

// Playbook (PLAN/08 post-MVP): validasi CRUD, substitusi slot {{N}},
// dan satu run chained 2 langkah lewat gateway + taskmgr sungguhan.

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"agent1337/internal/programs"
	"agent1337/internal/registry"
	"agent1337/internal/store"
)

func TestPlaybookSaveValidation(t *testing.T) {
	app := newWorkspaceTestApp(t)
	registerAllToolsOnce() // PlaybookSave memvalidasi tool ke registry

	// Nama kosong.
	if _, err := app.PlaybookSave(Playbook{Name: " "}); err == nil {
		t.Error("nama kosong diterima")
	}
	// Tanpa langkah.
	if _, err := app.PlaybookSave(Playbook{Name: "x"}); err == nil {
		t.Error("playbook tanpa langkah diterima")
	}
	// Tool tidak dikenal.
	if _, err := app.PlaybookSave(Playbook{Name: "x", Steps: []PlaybookStep{
		{Tool: "bukan_tool"},
	}}); err == nil {
		t.Error("tool tidak dikenal diterima")
	}
	// Slot menunjuk langkah yang belum jalan.
	if _, err := app.PlaybookSave(Playbook{Name: "x", Steps: []PlaybookStep{
		{Tool: "discover_hosts", Params: map[string]any{"targets": "{{2}}"}},
		{Tool: "port_scan"},
	}}); err == nil {
		t.Error("slot mundur diterima")
	}

	// Sah: simpan + duplikat nama (case-insensitive) ditolak.
	pb, err := app.PlaybookSave(Playbook{Name: "Chain A", Steps: []PlaybookStep{
		{Tool: "discover_hosts", Params: map[string]any{"targets": "127.0.0.1/30"}},
	}})
	if err != nil {
		t.Fatalf("save sah: %v", err)
	}
	if _, err := app.PlaybookSave(Playbook{Name: "chain a", Steps: pb.Steps}); err == nil {
		t.Error("nama duplikat diterima")
	}
	// Update dengan ID sama diterima.
	if _, err := app.PlaybookSave(pb); err != nil {
		t.Fatalf("update diri sendiri: %v", err)
	}
	// Delete.
	if err := app.PlaybookDelete(pb.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if list, _ := app.PlaybookList(); len(list) != 0 {
		t.Fatalf("list = %d, ingin 0", len(list))
	}
}

func TestSubstituteSlots(t *testing.T) {
	tasks := map[int]string{1: "t_aaa"}
	got, err := substituteSlots(map[string]any{
		"targets": "{{1}}",
		"note":    "step {{1}} done",
		"ports":   float64(80),
	}, tasks)
	if err != nil {
		t.Fatalf("substituteSlots: %v", err)
	}
	if got["targets"] != "task:t_aaa" || got["note"] != "step task:t_aaa done" {
		t.Fatalf("hasil = %v", got)
	}
	if _, ok := got["ports"].(float64); !ok {
		t.Errorf("param non-string harus ikut tanpa diubah: %v", got["ports"])
	}
	// Slot yang belum berjalan → error jelas.
	if _, err := substituteSlots(map[string]any{"targets": "{{2}}"}, tasks); err == nil {
		t.Error("slot belum berjalan diterima")
	}
}

// Run chained 2 langkah sungguhan: discover_hosts loopback → port_scan
// yang memakai hasil langkah 1 via slot {{1}}. Menutup jalur produksi
// penuh: gateway.Execute (validasi+audit) → taskmgr worker → chaining.
func TestPlaybookRunChainedSteps(t *testing.T) {
	app := newWorkspaceTestApp(t)
	registerAllToolsOnce()
	ctx := context.Background()

	pb, err := app.PlaybookSave(Playbook{
		Name: "loopback chain",
		Steps: []PlaybookStep{
			{Tool: "discover_hosts", Params: map[string]any{"targets": "127.0.0.1/30"}},
			{Tool: "port_scan", Params: map[string]any{
				"targets": "{{1}}", "ports": "1-100", "timeout_ms": 300, "concurrency": 8,
			}},
		},
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}

	project, err := app.WorkspaceCreate("Playbook Project")
	if err != nil {
		t.Fatal(err)
	}
	conv, err := app.db.CreateConversation(ctx, "playbook run", project.ID)
	if err != nil {
		t.Fatal(err)
	}
	view, err := app.PlaybookRun(pb.ID, project.ID, conv.ID)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	app.playbookRunsWait()

	runs, err := app.db.ListRunsByConversation(ctx, conv.ID, 10)
	if err != nil || len(runs) != 1 {
		t.Fatalf("playbook runs = %+v/%v", runs, err)
	}
	run := runs[0]
	if run.ID != view.RunID || run.Trigger != store.RunTriggerPlaybook ||
		run.PlaybookID != pb.ID || run.ProjectID != project.ID ||
		run.Status != store.RunStatusCompleted || run.ConversationID != conv.ID {
		t.Fatalf("playbook run = %+v (view %+v)", run, view)
	}

	tasks, err := app.db.ListTasksByConversation(ctx, conv.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 2 {
		t.Fatalf("task di percakapan = %d, ingin 2", len(tasks))
	}
	for _, tk := range tasks {
		if tk.RunID != run.ID {
			t.Errorf("task %s run_id = %q, want %q", tk.ID, tk.RunID, run.ID)
		}
	}
	var second store.Task
	for _, tk := range tasks {
		if tk.Tool == "port_scan" {
			second = tk
			break
		}
	}
	if second.ID == "" {
		t.Fatal("task port_scan tidak ada di percakapan")
	}
	if second.Status != "completed" && second.Status != "completed_with_errors" {
		reason := ""
		if second.FailReason != nil {
			reason = *second.FailReason
		}
		t.Fatalf("task port_scan status = %s (fail=%s)", second.Status, reason)
	}
	// Slot {{1}} diganti "task:<id>" lalu diekspansi gateway menjadi
	// host hasil discover_hosts — params snapshot menyimpan target
	// ekspansi (bukti chaining bekerja sampai ke tool).
	if !strings.Contains(second.Params, "127.0.0.1") {
		t.Errorf("params = %s, ingin memuat host hasil langkah 1", second.Params)
	}

	// Jejak audit run + langkah-langkahnya.
	var n int
	if err := app.db.QueryRow(`SELECT count(*) FROM audit WHERE event = ?`, "playbook.run").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("audit playbook.run = %d, ingin 1", n)
	}
	if err := app.db.QueryRow(`SELECT count(*) FROM audit WHERE event = ? AND tool = ?`,
		"tool.invoke", "port_scan").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("audit tool.invoke port_scan = %d, ingin 1", n)
	}
}

// Run playbook dalam percakapan yang tidak ada ditolak.
func TestPlaybookRunUnknownConversation(t *testing.T) {
	app := newWorkspaceTestApp(t)
	project, err := app.WorkspaceCreate("Playbook Unknown Conv")
	if err != nil {
		t.Fatal(err)
	}
	pb, err := app.PlaybookSave(Playbook{
		Name:  "solo",
		Steps: []PlaybookStep{{Tool: "list_results"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.PlaybookRun(pb.ID, project.ID, "c_tidak_ada"); err == nil {
		t.Error("percakapan fiktif diterima")
	}
	_ = store.Task{}
}

func TestPlaybookRunRequiresProjectAndSupportsNoConversation(t *testing.T) {
	app := newWorkspaceTestApp(t)
	registerAllToolsOnce()
	ctx := context.Background()
	project, err := app.WorkspaceCreate("Playbook No Conv")
	if err != nil {
		t.Fatal(err)
	}
	other, err := app.WorkspaceCreate("Playbook Other")
	if err != nil {
		t.Fatal(err)
	}
	pb, err := app.PlaybookSave(Playbook{
		Name: "no conversation step",
		Steps: []PlaybookStep{
			{Tool: "discover_hosts", Params: map[string]any{
				"targets": "127.0.0.1/30", "timeout_ms": 300, "concurrency": 4,
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.PlaybookRun(pb.ID, "", ""); err == nil {
		t.Fatal("playbook Run accepted empty project")
	}
	if _, err := app.PlaybookRun(pb.ID, "ws_missing", ""); err == nil {
		t.Fatal("playbook Run accepted unregistered project")
	}
	otherConv, err := app.db.CreateConversation(ctx, "other chat", other.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.PlaybookRun(pb.ID, project.ID, otherConv.ID); err == nil {
		t.Fatal("playbook Run accepted conversation from another project")
	}

	convsBefore, _ := app.db.ListConversations(ctx, 50)
	if len(convsBefore) != 1 {
		t.Fatalf("unexpected conversations before run: %d", len(convsBefore))
	}
	view, err := app.PlaybookRun(pb.ID, project.ID, "")
	if err != nil {
		t.Fatalf("PlaybookRun no conv: %v", err)
	}
	app.playbookRunsWait()
	if view.RunID == "" || view.ProjectID != project.ID || view.ConvID != "" {
		t.Fatalf("view = %+v", view)
	}
	run, err := app.db.GetRun(ctx, view.RunID)
	if err != nil || run.ConversationID != "" || run.ProjectID != project.ID ||
		run.Trigger != store.RunTriggerPlaybook || run.Status != store.RunStatusCompleted {
		t.Fatalf("no-conv run = %+v/%v", run, err)
	}
	convsAfter, _ := app.db.ListConversations(ctx, 50)
	if len(convsAfter) != len(convsBefore) {
		t.Fatalf("playbook without conversation fabricated a conversation: %d -> %d", len(convsBefore), len(convsAfter))
	}
	tasks, err := app.db.ListTasksByRun(ctx, run.ID, 10)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("no-conv run tasks = %+v/%v", tasks, err)
	}
	task := tasks[0]
	if task.ConversationID != nil || task.RunID != run.ID {
		t.Fatalf("no-conv task links = conversation %v run %q", task.ConversationID, task.RunID)
	}
	if !strings.HasPrefix(task.Workdir, project.Path) {
		t.Fatalf("no-conv task workdir %q not inside project %q", task.Workdir, project.Path)
	}
}

func TestPlaybookNoConversationEnforcesProjectScope(t *testing.T) {
	app := newWorkspaceTestApp(t)
	registerAllToolsOnce()
	ctx := context.Background()
	project, err := app.WorkspaceCreate("Playbook Scope")
	if err != nil {
		t.Fatal(err)
	}
	if err := programs.Save(ctx, app.db, project.ID, programs.ScopeConfig{
		BugHunting: programs.BugHuntingOn,
		Entries: []programs.ScopeEntry{
			{Kind: programs.KindDomain, Value: "example.com"},
		},
	}); err != nil {
		t.Fatalf("programs.Save: %v", err)
	}
	pb, err := app.PlaybookSave(Playbook{
		Name: "scope blocked",
		Steps: []PlaybookStep{
			{Tool: "port_scan", Params: map[string]any{
				"targets": "scanme.nmap.org", "ports": "1-10", "timeout_ms": 100, "concurrency": 1,
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	view, err := app.PlaybookRun(pb.ID, project.ID, "")
	if err != nil {
		t.Fatalf("PlaybookRun: %v", err)
	}
	app.playbookRunsWait()
	run, err := app.db.GetRun(ctx, view.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != store.RunStatusFailed {
		t.Fatalf("scope-blocked playbook run status = %s, want failed (run=%+v)", run.Status, run)
	}
	tasks, _ := app.db.ListTasksByRun(ctx, run.ID, 10)
	if len(tasks) != 0 {
		t.Fatalf("scope-blocked playbook created tasks: %+v", tasks)
	}
	var n int
	if err := app.db.QueryRow(`SELECT COUNT(*) FROM audit WHERE event = ?`, "scope.block").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatal("scope guard did not record scope.block for no-conversation playbook")
	}
}

func TestPlaybookRunTransitionsExecutingAfterGateApproval(t *testing.T) {
	app := newWorkspaceTestApp(t)
	registerAllToolsOnce()
	ctx := context.Background()
	project, err := app.WorkspaceCreate("Playbook Gate")
	if err != nil {
		t.Fatal(err)
	}
	releaseCh := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseCh) }) }
	t.Cleanup(release)
	toolName := fmt.Sprintf("playbook_gate_probe_%d", time.Now().UnixNano())
	registry.Register(&registry.Tool{
		Name: toolName, Version: "1.0.0", Kind: registry.KindScanner, RiskLevel: registry.RiskHigh,
		Params: []registry.Param{},
		Run: func(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
			ev.Log("info", "gated step running")
			select {
			case <-releaseCh:
				return registry.Output{Summary: registry.SummarySpec{Status: "ok"}}, nil
			case <-ctx.Done():
				return registry.Output{}, ctx.Err()
			}
		},
	})
	pb, err := app.PlaybookSave(Playbook{
		Name:  "gated playbook",
		Steps: []PlaybookStep{{Tool: toolName, Params: map[string]any{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	view, err := app.PlaybookRun(pb.ID, project.ID, "")
	if err != nil {
		t.Fatalf("PlaybookRun: %v", err)
	}
	var taskRow store.Task
	var run store.Run
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		rows, _ := app.db.ListTasksByRun(ctx, view.RunID, 10)
		run, _ = app.db.GetRun(ctx, view.RunID)
		if len(rows) == 1 && rows[0].Status == "pending_confirmation" &&
			run.Status == store.RunStatusWaitingApproval && run.PendingGateCount == 1 {
			taskRow = rows[0]
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if taskRow.ID == "" {
		t.Fatal("gated playbook task did not park with run in waiting_approval")
	}
	if run.Status != store.RunStatusWaitingApproval || run.PendingGateCount != 1 {
		t.Fatalf("playbook run waiting state = %+v", run)
	}
	if err := app.TaskApprove(taskRow.ID); err != nil {
		t.Fatalf("TaskApprove: %v", err)
	}
	// While the approved task is still running, the Playbook Run must be
	// executing, not stuck in waiting_approval.
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		run, _ = app.db.GetRun(ctx, view.RunID)
		if run.Status == store.RunStatusExecuting {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if run.Status != store.RunStatusExecuting {
		t.Fatalf("playbook run status after approval while task running = %s, want executing", run.Status)
	}
	row, _ := app.db.GetTask(ctx, taskRow.ID)
	if row.Status != "running" {
		t.Fatalf("approved task status = %s, want running during release wait", row.Status)
	}
	release()
	app.playbookRunsWait()
	run, _ = app.db.GetRun(ctx, view.RunID)
	if run.Status != store.RunStatusCompleted || run.PendingGateCount != 0 {
		t.Fatalf("playbook run final = %+v, want completed/0", run)
	}
}
