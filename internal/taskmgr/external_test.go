package taskmgr

// Jalur eksekusi task non-registry (MCP) yang disetujui lewat gate.
// Sebelum runner eksternal ada, task seperti ini selalu mati di runTask
// dengan "tool not found": registry.Get tidak mengenal mcp_<server>__<tool>,
// padahal manifest-nya hidup di provider gateway. Test ini mengunci
// kontrak itu: approve → runner dipanggil → task completed dengan
// summary dari runner; nama yang tidak ditangani runner tetap jatuh ke
// jalur "tool not found" biasa.

import (
	"context"
	"testing"
	"time"

	"agent1337/internal/registry"
	"agent1337/internal/store"
)

// fakeExternal mencatat pemanggilan dan mengembalikan output tetap.
type fakeExternal struct {
	calls   []string
	convIDs []string
	out     registry.Output
	handled bool
	err     error
}

func (f *fakeExternal) RunExternal(_ context.Context, toolName string, in registry.Input, ev registry.Emitter) (registry.Output, bool, error) {
	f.calls = append(f.calls, toolName)
	f.convIDs = append(f.convIDs, in.ConvID)
	if !f.handled {
		return registry.Output{}, false, nil
	}
	if ev != nil {
		ev.Counter("mcp_calls", 1)
		ev.Log("info", "external run "+toolName)
	}
	return f.out, true, f.err
}

// mcpToolManifest adalah manifest tiruan tool MCP seperti yang dibuat
// gateway dari provider: nama ber-pola mcp_<server>__<tool>, berisiko
// tinggi (memicu gate), dan TIDAK terdaftar di fixed registry.
func mcpToolManifest(name string) *registry.Tool {
	return &registry.Tool{
		Name: name, Version: "1.0.0", Category: "external",
		Kind: registry.KindUtility, RiskLevel: registry.RiskHigh,
		Params: []registry.Param{},
	}
}

// startManager menjalankan manager untuk satu test dan mengembalikan
// helper tunggu-terminal.
func startManager(t *testing.T) (*Manager, *store.DB) {
	t.Helper()
	m, db := newTestManager(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	m.Start(ctx)
	return m, db
}

// waitTerminal menunggu status terminal DI DATABASE — bukan memori.
// Status in-memory di-set di awal finalize, sebelum rename/artifact/DB
// commit; test yang lanjut membaca DB setelah sinyal memori bisa melihat
// "running" (dan cleanup menutup DB di tengah finalize → "database is
// closed"). DB status ditulis paling akhir di finalize, jadi baris
// terminal = seluruh pipeline selesai.
func waitTerminal(t *testing.T, m *Manager, id string) {
	t.Helper()
	db := m.db
	deadline := time.Now().Add(5 * time.Second)
	for {
		row, err := db.GetTask(context.Background(), id)
		if err == nil && Status(row.Status).Terminal() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("task %s tidak terminal dalam 5s", id)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestApprovedExternalTaskRunsThroughRunner(t *testing.T) {
	m, db := startManager(t)

	runner := &fakeExternal{
		handled: true,
		out: registry.Output{Summary: registry.SummarySpec{
			Tool: "mcp_acme__scan", Status: "ok",
			Counters: map[string]int64{"hits": 2},
			Samples:  []string{"mcp result line"},
		}},
	}
	m.SetExternalRunner(runner)

	tool := mcpToolManifest("mcp_acme__scan")
	task, err := m.SubmitPending(tool, map[string]any{"text": "hi"}, "", gateVerdict())
	if err != nil {
		t.Fatalf("SubmitPending: %v", err)
	}
	if err := m.Approve(task.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	waitTerminal(t, m, task.ID)

	row, err := db.GetTask(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if row.Status != string(StatusCompleted) {
		reason := ""
		if row.FailReason != nil {
			reason = *row.FailReason
		}
		t.Fatalf("status = %q (%s), ingin completed", row.Status, reason)
	}
	if len(runner.calls) != 1 || runner.calls[0] != "mcp_acme__scan" {
		t.Fatalf("runner dipanggil %v, ingin sekali dengan nama tool MCP", runner.calls)
	}

	// Counter yang dilaporkan runner lewat Emitter harus sampai ke DB —
	// bukti output mengalir lewat pipeline task yang sama, bukan jalur
	// samping. (finalize menimpa Summary.Counters dengan snapshot emitter,
	// jadi kontraknya: runner melaporkan counter via ev.Counter.)
	counters, err := db.GetCounters(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("GetCounters: %v", err)
	}
	if counters["mcp_calls"] != 1 {
		t.Errorf("counters = %v, ingin mcp_calls=1 dari runner", counters)
	}
}

// Tanpa runner (mis. wiring main.go hilang), task MCP ber-gate harus
// berakhir failed dengan pesan jujur — bukan menggantung selamanya.
func TestApprovedExternalTaskWithoutRunnerFails(t *testing.T) {
	m, db := startManager(t)

	tool := mcpToolManifest("mcp_acme__scan")
	task, err := m.SubmitPending(tool, nil, "", gateVerdict())
	if err != nil {
		t.Fatalf("SubmitPending: %v", err)
	}
	if err := m.Approve(task.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	waitTerminal(t, m, task.ID)

	row, err := db.GetTask(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if row.Status != string(StatusFailed) {
		t.Fatalf("status = %q, ingin failed", row.Status)
	}
	if row.FailReason == nil || *row.FailReason != "tool" {
		t.Errorf("FailReason = %v, ingin tool", row.FailReason)
	}
}

// Runner menolak nama yang tidak ditangani (handled=false): taskmgr
// harus jatuh ke jalur "tool not found" biasa, bukan menganggapnya sukses.
func TestExternalRunnerUnhandledNameFallsBack(t *testing.T) {
	m, db := startManager(t)

	runner := &fakeExternal{handled: false}
	m.SetExternalRunner(runner)

	tool := mcpToolManifest("mcp_acme__scan")
	task, err := m.SubmitPending(tool, nil, "", gateVerdict())
	if err != nil {
		t.Fatalf("SubmitPending: %v", err)
	}
	if err := m.Approve(task.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	waitTerminal(t, m, task.ID)

	row, err := db.GetTask(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if row.Status != string(StatusFailed) {
		t.Fatalf("status = %q, ingin failed (runner tidak menangani)", row.Status)
	}
	if len(runner.calls) != 1 {
		t.Errorf("runner dipanggil %d kali, ingin 1 (handled=false tetap satu percobaan)", len(runner.calls))
	}
}

// Error dari runner mengalir sebagai failed, bukan panic/ghost.
func TestExternalRunnerErrorFinalizesFailed(t *testing.T) {
	m, db := startManager(t)

	runner := &fakeExternal{handled: true, err: context.DeadlineExceeded}
	m.SetExternalRunner(runner)

	tool := mcpToolManifest("mcp_acme__scan")
	task, err := m.SubmitPending(tool, nil, "", gateVerdict())
	if err != nil {
		t.Fatalf("SubmitPending: %v", err)
	}
	if err := m.Approve(task.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	waitTerminal(t, m, task.ID)
	row, err := db.GetTask(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if row.Status != string(StatusFailed) {
		t.Fatalf("status = %q, ingin failed", row.Status)
	}
}
