package main

import (
	"testing"

	"agent1337/internal/store"
)

func TestRunContractBindingsReadOnly(t *testing.T) {
	app := newWorkspaceTestApp(t)
	project, err := app.WorkspaceCreate("Run List")
	if err != nil {
		t.Fatal(err)
	}
	run, err := app.db.InsertRun(app.ctx, store.Run{
		ProjectID: project.ID, Trigger: store.RunTriggerPlaybook,
		PlaybookID: "pb_1", Status: store.RunStatusPlanning,
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := app.RunList(project.ID, 10)
	if err != nil || len(list) != 1 || list[0].ID != run.ID {
		t.Fatalf("RunList = %+v/%v", list, err)
	}
	got, err := app.RunGet(run.ID)
	if err != nil || got.ID != run.ID {
		t.Fatalf("RunGet = %+v/%v", got, err)
	}
	if _, err := app.RunList("ws_missing", 10); err == nil {
		t.Error("RunList accepted unregistered project")
	}
	if _, err := app.RunGet(""); err == nil {
		t.Error("RunGet accepted empty id")
	}
}
