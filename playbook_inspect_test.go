package main

import (
	"context"
	"strings"
	"testing"

	"agent1337/internal/registry"
	"agent1337/internal/store"
)

func TestPlaybookInspectAndValidate(t *testing.T) {
	registerAllToolsOnce()
	app := newWorkspaceTestApp(t)

	pb, err := app.PlaybookSave(Playbook{
		Name:        "Inspect me",
		Description: "Two-step workflow",
		Steps: []PlaybookStep{
			{Tool: "discover_hosts", Params: map[string]any{"targets": "127.0.0.1/30"}},
			{Tool: "port_scan", Params: map[string]any{"targets": "{{1}}"}},
		},
	})
	if err != nil {
		t.Fatalf("PlaybookSave: %v", err)
	}

	insp, err := app.PlaybookInspect(pb.ID)
	if err != nil {
		t.Fatalf("PlaybookInspect: %v", err)
	}
	if !insp.Valid || !insp.Available || !insp.Ready {
		t.Fatalf("inspection = %+v, want valid/available/ready", insp)
	}
	if len(insp.Steps) != 2 || insp.Steps[0].Tool != "discover_hosts" || insp.Steps[0].RiskLevel != string(registry.RiskMedium) {
		t.Fatalf("steps = %+v", insp.Steps)
	}
	if len(insp.Inputs) == 0 || insp.Inputs[0].Name != "targets" || !insp.Inputs[0].Required || insp.Inputs[0].Value != "127.0.0.1/30" {
		t.Fatalf("inputs = %+v", insp.Inputs)
	}
	if len(insp.Steps[0].Fields) < 4 {
		t.Errorf("expected all registry fields for discover_hosts, got %+v", insp.Steps[0].Fields)
	}
	if insp.Steps[1].Params["targets"] != "{{1}}" {
		t.Errorf("chained value lost: %+v", insp.Steps[1].Params)
	}
	foundSlot := false
	for _, f := range insp.Steps[1].Fields {
		if f.Name == "targets" && f.UsesSlot && len(f.UsesSlotRefs) == 1 && f.UsesSlotRefs[0] == 1 {
			foundSlot = true
		}
		if f.Name == "ports" && f.Default != "top1000" {
			t.Errorf("ports default = %v, want top1000", f.Default)
		}
	}
	if !foundSlot {
		t.Errorf("slot metadata not exposed: %+v", insp.Steps[1].Fields)
	}
	if insp.Steps[0].Availability == nil || !insp.Steps[0].Availability.Available {
		t.Errorf("native tool should be available: %+v", insp.Steps[0].Availability)
	}

	// Validate without saving: missing required param uses gateway contract.
	cand := Playbook{
		Name:  "Missing input",
		Steps: []PlaybookStep{{Tool: "port_scan", Params: map[string]any{}}},
	}
	val, err := app.PlaybookValidate(cand)
	if err != nil {
		t.Fatalf("PlaybookValidate: %v", err)
	}
	if val.Valid || val.Ready || len(val.Errors) == 0 || !strings.Contains(strings.Join(val.Errors, ";"), `parameter wajib "targets" hilang`) {
		t.Fatalf("missing param validation = %+v", val)
	}
	if len(val.Inputs) == 0 || !val.Inputs[0].Missing {
		t.Errorf("required missing input should be flagged: %+v", val.Inputs)
	}

	// Unknown tool and forward slots are rejected without execution.
	bad := Playbook{
		Name: "Bad",
		Steps: []PlaybookStep{
			{Tool: "port_scan", Params: map[string]any{"targets": "{{2}}"}},
			{Tool: "no_such_tool"},
		},
	}
	badInsp, err := app.PlaybookValidate(bad)
	if err != nil {
		t.Fatal(err)
	}
	if badInsp.Valid {
		t.Fatalf("bad candidate should be invalid: %+v", badInsp)
	}
	joined := strings.Join(badInsp.Errors, "\n")
	if !strings.Contains(joined, "belum berjalan") || !strings.Contains(joined, "tidak dikenal") {
		t.Errorf("errors = %v", badInsp.Errors)
	}

	// Validation and inspection never save or execute anything.
	if list, _ := app.PlaybookList(); len(list) != 1 {
		t.Errorf("playbooks = %d, want 1 (validation must not save)", len(list))
	}
	tasks, _ := app.db.ListTasks(context.Background(), 20)
	if len(tasks) != 0 {
		t.Errorf("inspection created tasks: %+v", tasks)
	}
	if _, err := app.PlaybookInspect("pb_missing"); err == nil {
		t.Error("inspect accepted unknown playbook id")
	}
}

func TestPlaybookInspectBinaryDependencyAvailability(t *testing.T) {
	registerAllToolsOnce()
	app := newWorkspaceTestApp(t)
	t.Setenv("PATH", t.TempDir())

	pb, err := app.PlaybookSave(Playbook{
		Name: "Template scan workflow",
		Steps: []PlaybookStep{
			{Tool: "template_scan", Params: map[string]any{"targets": "example.com"}},
		},
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	insp, err := app.PlaybookInspect(pb.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !insp.Valid {
		t.Errorf("schema should be valid: %+v", insp.Errors)
	}
	if insp.Available || insp.Ready {
		t.Errorf("missing nuclei should make workflow unavailable: %+v", insp)
	}
	if len(insp.Dependencies) != 1 || insp.Dependencies[0].Name != "nuclei" || insp.Dependencies[0].Satisfied {
		t.Errorf("dependencies = %+v", insp.Dependencies)
	}
	if !insp.Offensive {
		t.Errorf("offensive flag not propagated: %+v", insp)
	}
}

func TestPlaybookRunRevalidatesParamsThroughGateway(t *testing.T) {
	registerAllToolsOnce()
	app := newWorkspaceTestApp(t)
	project, err := app.WorkspaceCreate("Playbook Invalid Params")
	if err != nil {
		t.Fatal(err)
	}
	pb, err := app.PlaybookSave(Playbook{
		Name:  "Invalid input chain",
		Steps: []PlaybookStep{{Tool: "port_scan", Params: map[string]any{
			// PlaybookSave is structural only; missing required targets must
			// be rejected by gateway validation at execution time.
		}}},
	})
	if err != nil {
		t.Fatalf("structural save should succeed: %v", err)
	}
	view, err := app.PlaybookRun(pb.ID, project.ID, "")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	app.playbookRunsWait()
	run, err := app.db.GetRun(context.Background(), view.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != store.RunStatusFailed {
		t.Fatalf("run status = %s, want failed after gateway param rejection", run.Status)
	}
	tasks, _ := app.db.ListTasks(context.Background(), 20)
	if len(tasks) != 0 {
		t.Fatalf("gateway-rejected invalid step created tasks: %+v", tasks)
	}
	if run.ConversationID != "" {
		t.Fatalf("project-scoped Run fabricated conversation %q", run.ConversationID)
	}
}
