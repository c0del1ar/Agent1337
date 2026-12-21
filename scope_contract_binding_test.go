package main

import (
	"testing"

	"agent1337/internal/programs"
)

func TestAuthorizedScopeStatusSeparatesDefinitionAndEnforcement(t *testing.T) {
	app := newWorkspaceTestApp(t)
	project, err := app.WorkspaceCreate("Scope Project")
	if err != nil {
		t.Fatal(err)
	}
	entries := []programs.ScopeEntry{
		{ID: "s1", Kind: programs.KindDomain, Value: "example.com"},
		{ID: "s2", Kind: programs.KindWildcardDomain, Value: "*.example.com"},
		{ID: "s3", Kind: programs.KindDomain, Value: "admin.example.com", Excluded: true},
	}
	if _, err := app.ScopeSave(project.ID, programs.ScopeConfig{
		Platform: "hackerone", Handle: "acme", Name: "Acme", Entries: entries,
	}); err != nil {
		t.Fatalf("ScopeSave: %v", err)
	}

	status, err := app.AuthorizedScopeStatus(project.ID)
	if err != nil {
		t.Fatalf("AuthorizedScopeStatus: %v", err)
	}
	if !status.Definition.Configured || !status.Definition.Loaded ||
		status.Definition.Included != 2 || status.Definition.Excluded != 1 ||
		status.Definition.Handle != "acme" {
		t.Fatalf("definition = %+v", status.Definition)
	}
	if status.Enforcement.ModeEnabled || status.Enforcement.Active ||
		status.Enforcement.Reason != "mode_off" {
		t.Fatalf("enforcement = %+v, want mode_off and inactive", status.Enforcement)
	}

	// Enable Bug Hunting mode globally: definition is unchanged, enforcement
	// becomes active because scope entries are loaded.
	if err := app.db.SetSetting(app.ctx, programs.SettingBugHunting, "true"); err != nil {
		t.Fatal(err)
	}
	status, err = app.AuthorizedScopeStatus(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !status.Enforcement.ModeEnabled || !status.Enforcement.Active ||
		status.Enforcement.Reason != "active" {
		t.Fatalf("enforcement = %+v, want active", status.Enforcement)
	}
	if status.Definition.Included != 2 || status.Definition.Excluded != 1 {
		t.Fatalf("definition changed with enforcement: %+v", status.Definition)
	}
	// Existing posture binding remains backward compatible.
	legacy, err := app.BugHuntingStatus(project.ID)
	if err != nil || !legacy.Enabled || !legacy.ScopeLoaded || !legacy.GuardActive {
		t.Fatalf("BugHuntingStatus = %+v/%v", legacy, err)
	}
}

func TestAuthorizedScopeStatusNoScope(t *testing.T) {
	app := newWorkspaceTestApp(t)
	project, err := app.WorkspaceCreate("Empty Scope")
	if err != nil {
		t.Fatal(err)
	}
	if err := app.db.SetSetting(app.ctx, programs.SettingBugHunting, "true"); err != nil {
		t.Fatal(err)
	}
	status, err := app.AuthorizedScopeStatus(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if status.Definition.Loaded || status.Enforcement.Active ||
		status.Enforcement.Reason != "no_scope" || !status.Enforcement.ModeEnabled {
		t.Fatalf("status = %+v, want mode enabled but no_scope/inactive", status)
	}
}

func TestScopeEvaluateUsesBackendMatcher(t *testing.T) {
	app := newWorkspaceTestApp(t)
	project, err := app.WorkspaceCreate("Evaluate")
	if err != nil {
		t.Fatal(err)
	}
	// Before scope: no_scope, even if the target looks authorized.
	res, err := app.ScopeEvaluate(project.ID, []string{"example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if res.ScopeLoaded || len(res.Targets) != 1 || res.Targets[0].Status != "no_scope" {
		t.Fatalf("no-scope result = %+v", res)
	}

	if _, err := app.ScopeSave(project.ID, programs.ScopeConfig{Entries: []programs.ScopeEntry{
		{ID: "in", Kind: programs.KindDomain, Value: "example.com"},
		{ID: "wild", Kind: programs.KindWildcardDomain, Value: "*.example.com"},
		{ID: "out", Kind: programs.KindDomain, Value: "admin.example.com", Excluded: true},
	}}); err != nil {
		t.Fatal(err)
	}
	res, err = app.ScopeEvaluate(project.ID, []string{
		"example.com", "api.example.com", "admin.example.com", "other.test", "",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"in_scope", "in_scope", "excluded", "out_of_scope", "out_of_scope"}
	if !res.ScopeLoaded || len(res.Targets) != len(want) {
		t.Fatalf("result = %+v", res)
	}
	for i, w := range want {
		if res.Targets[i].Status != w {
			t.Errorf("target %d (%q) = %q, want %q", i, res.Targets[i].Target, res.Targets[i].Status, w)
		}
	}
	if res.Targets[2].InScope || !res.Targets[2].Excluded {
		t.Errorf("excluded target flags = %+v", res.Targets[2])
	}

	if _, err := app.ScopeEvaluate("", []string{"example.com"}); err == nil {
		t.Error("ScopeEvaluate accepted empty project id")
	}
	if _, err := app.ScopeEvaluate("ws_missing", []string{"example.com"}); err == nil {
		t.Error("ScopeEvaluate accepted unregistered project")
	}
}
