package main

// Playbook (PLAN/08 post-MVP): validasi CRUD, substitusi slot {{N}},
// dan satu run chained 2 langkah lewat gateway + taskmgr sungguhan.

import (
	"context"
	"strings"
	"testing"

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

	conv, err := app.db.CreateConversation(ctx, "playbook run", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.PlaybookRun(pb.ID, conv.ID); err != nil {
		t.Fatalf("run: %v", err)
	}
	app.playbookRunsWait()

	tasks, err := app.db.ListTasksByConversation(ctx, conv.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 2 {
		t.Fatalf("task di percakapan = %d, ingin 2", len(tasks))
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
	pb, err := app.PlaybookSave(Playbook{
		Name:  "solo",
		Steps: []PlaybookStep{{Tool: "list_results"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.PlaybookRun(pb.ID, "c_tidak_ada"); err == nil {
		t.Error("percakapan fiktif diterima")
	}
	_ = store.Task{}
}
