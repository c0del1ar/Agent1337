package gateway

// TaskSummary harus membawa SummarySpec LENGKAP dari summary.json —
// dulu hanya counter DB, sehingga Samples (URL yang ditemukan web_fuzz),
// Notes, dan Fields (tail shell) hilang dan tool result ke model kosong.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"agent1337/internal/registry"
	"agent1337/internal/store"
)

func TestTaskSummaryCarriesFullSummaryFromArtifact(t *testing.T) {
	g, db := newBareGateway(t)
	registerChainTools()

	taskID := "t_summary_full"
	if err := db.CreateTask(context.Background(), store.Task{
		ID: taskID, Tool: "web_fuzz", ToolVersion: "1", Status: "completed",
		Params: "{}", Workdir: "/nowhere/t_summary_full.tmp", CreatedAt: 1,
	}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	// summary.json di workdir FINAL sesuai finalizeDir: Dir(workdir)/taskID.
	final := filepath.Join(t.TempDir(), "t_summary_full")
	if err := os.MkdirAll(final, 0o755); err != nil {
		t.Fatal(err)
	}
	want := registry.SummarySpec{
		Tool: "web_fuzz", Status: "completed",
		Samples: []string{"https://target:8443/admin 200 1234"},
		Notes:   []string{"kalibrasi soft-404 aktif"},
		Fields:  map[string]any{"stdout_tail": "TAIL-HERE"},
	}
	raw, _ := json.Marshal(want)
	if err := os.WriteFile(filepath.Join(final, "summary.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	// Row DB menunjuk .tmp (perilaku finalize: rename dilakukan, baris
	// tidak di-update) — readSummaryArtifact harus menemukan final dir.
	if _, err := db.ExecContext(context.Background(),
		`UPDATE tasks SET workdir = ? WHERE id = ?`, final+".tmp", taskID); err != nil {
		t.Fatal(err)
	}

	spec, _, err := g.TaskSummary(context.Background(), taskID)
	if err != nil {
		t.Fatalf("TaskSummary: %v", err)
	}
	if len(spec.Samples) != 1 || spec.Samples[0] != "https://target:8443/admin 200 1234" {
		t.Fatalf("samples = %v — URL temuan hilang dari tool result", spec.Samples)
	}
	if len(spec.Notes) != 1 {
		t.Fatalf("notes = %v", spec.Notes)
	}
	if spec.Fields == nil || spec.Fields["stdout_tail"] != "TAIL-HERE" {
		t.Fatalf("fields = %v", spec.Fields)
	}
	if spec.Tool != "web_fuzz" || spec.Status != "completed" {
		t.Errorf("tool/status = %s/%s, ingin otoritatif dari DB", spec.Tool, spec.Status)
	}
}

func TestTaskSummaryWithoutArtifactFallsBackToCounters(t *testing.T) {
	g, db := newBareGateway(t)
	taskID := "t_summary_legacy"
	if err := db.CreateTask(context.Background(), store.Task{
		ID: taskID, Tool: "port_scan", ToolVersion: "1", Status: "completed",
		Params: "{}", Workdir: "/nowhere/legacy.tmp", CreatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	spec, _, err := g.TaskSummary(context.Background(), taskID)
	if err != nil {
		t.Fatalf("TaskSummary: %v", err)
	}
	if spec.Tool != "port_scan" || spec.Status != "completed" {
		t.Errorf("fallback = %+v", spec)
	}
	if spec.Samples != nil || spec.Fields != nil {
		t.Errorf("fallback tidak boleh mengarang konten: %+v", spec)
	}
}
