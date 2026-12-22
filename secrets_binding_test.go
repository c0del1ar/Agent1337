package main

import (
	"encoding/json"
	"strings"
	"testing"

	"agent1337/internal/mcp"
	"agent1337/internal/programs"
	"agent1337/internal/providerapi"
)

func TestCustomProvidersUIHidesKeysAndPreservesOnSave(t *testing.T) {
	app := newWorkspaceTestApp(t)
	const secret = "sk-custom-super-secret-9999"
	saved, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		Name: "Custom", BaseURL: "https://api.example.com/v1", APIKey: secret,
		Model: "m1",
	}})
	if err != nil {
		t.Fatal(err)
	}
	id := saved.List[0].ID
	if saved.List[0].APIKey == secret || strings.Contains(saved.List[0].APIKey, secret) {
		t.Fatalf("CustomProvidersSave mengembalikan key utuh: %q", saved.List[0].APIKey)
	}
	// JSON hasil binding tidak boleh memuat key utuh.
	b, _ := json.Marshal(saved)
	if strings.Contains(string(b), secret) {
		t.Fatalf("payload JSON memuat key utuh: %s", b)
	}
	list, err := app.CustomProvidersList()
	if err != nil {
		t.Fatal(err)
	}
	if list.List[0].APIKey != maskKey(secret) {
		t.Fatalf("list key tidak tersamar: %q", list.List[0].APIKey)
	}
	// UI menyimpan ulang dengan key tersamar → key tersimpan dipertahankan.
	cp := list.List[0]
	cp.Name = "Custom2"
	if _, err := app.CustomProvidersSave([]providerapi.CustomProvider{cp}); err != nil {
		t.Fatal(err)
	}
	settings, _ := app.db.AllSettings(app.ctx)
	stored, err := providerapi.LoadCustomProviders(settings)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 1 || stored[0].APIKey != secret || stored[0].Name != "Custom2" || stored[0].ID != id {
		t.Fatalf("key tersimpan hilang/berubah: %+v", stored)
	}
}

func TestMCPSettingsHidesEnvHeadersAndPreservesOnSave(t *testing.T) {
	app := newWorkspaceTestApp(t)
	app.mcp = mcp.New(app.db, nil)
	view, err := app.MCPSettingsSave([]mcp.ServerConfig{
		{Name: "remote_one", Transport: "http", URL: "https://mcp.example.com/sse",
			Headers: map[string]string{"Authorization": "Bearer topsecret"}},
		{Name: "local_one", Transport: "stdio", Command: "/bin/true",
			Env: map[string]string{"API_TOKEN": "env-secret-123"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range view.Servers {
		if s.Headers["Authorization"] == "Bearer topsecret" || strings.Contains(s.Headers["Authorization"], "topsecret") {
			t.Fatalf("header bocor: %+v", s.Headers)
		}
		if s.Env["API_TOKEN"] == "env-secret-123" || strings.Contains(s.Env["API_TOKEN"], "env-secret-123") {
			t.Fatalf("env bocor: %+v", s.Env)
		}
	}
	b, _ := json.Marshal(view)
	if strings.Contains(string(b), "topsecret") || strings.Contains(string(b), "env-secret-123") {
		t.Fatalf("JSON view bocor: %s", b)
	}
	// UI menyimpan ulang dengan bentuk tersamar → nilai tersimpan utuh.
	_, err = app.MCPSettingsSave(view.Servers)
	if err != nil {
		t.Fatal(err)
	}
	raw, ok, err := app.db.GetSetting(app.ctx, mcp.SettingMCP)
	if err != nil || !ok {
		t.Fatalf("GetSetting: ok=%v err=%v", ok, err)
	}
	if !strings.Contains(raw, "Bearer topsecret") || !strings.Contains(raw, "env-secret-123") {
		t.Fatalf("nilai tersimpan hilang: %s", raw)
	}
}

func TestAuthProfilesHideValuesAndPreserveCredentialsOnSave(t *testing.T) {
	app := newWorkspaceTestApp(t)
	project, err := app.WorkspaceCreate("Auth Secret Project")
	if err != nil {
		t.Fatal(err)
	}
	const secret = "session=super-secret-cookie-value"
	if err := app.AuthProfilesSave(project.ID, []programs.AuthProfile{
		{Alias: "admin", Kind: programs.AuthKindCookie, Value: secret},
	}); err != nil {
		t.Fatalf("AuthProfilesSave: %v", err)
	}
	got, err := app.AuthProfilesGet(project.ID)
	if err != nil {
		t.Fatalf("AuthProfilesGet: %v", err)
	}
	if len(got) != 1 || got[0].Value != maskKey(secret) || strings.Contains(got[0].Value, "super-secret") {
		t.Fatalf("AuthProfilesGet did not mask value: %+v", got)
	}
	payload, _ := json.Marshal(got)
	if strings.Contains(string(payload), secret) || strings.Contains(string(payload), "super-secret-cookie-value") {
		t.Fatalf("AuthProfilesGet JSON leaked secret: %s", payload)
	}

	// Masked round-trip preserves the stored credential.
	if err := app.AuthProfilesSave(project.ID, got); err != nil {
		t.Fatalf("round-trip save: %v", err)
	}
	stored := programs.LoadAuthProfiles(app.ctx, app.db, project.ID)
	if len(stored) != 1 || stored[0].Value != secret {
		t.Fatalf("masked round-trip lost credential: %+v", stored)
	}

	// Omitted/empty value for an existing alias preserves it as well.
	if err := app.AuthProfilesSave(project.ID, []programs.AuthProfile{
		{Alias: "admin", Kind: programs.AuthKindCookie, Value: ""},
	}); err != nil {
		t.Fatalf("empty-value save: %v", err)
	}
	if n, v, ok := programs.ResolveAuthProfile(app.ctx, app.db, project.ID, "admin"); !ok || n != "Cookie" || v != secret {
		t.Fatalf("empty-value save lost credential: %q %q %v", n, v, ok)
	}

	// Explicit replacement is accepted.
	const replacement = "session=replacement-cookie"
	if err := app.AuthProfilesSave(project.ID, []programs.AuthProfile{
		{Alias: "admin", Kind: programs.AuthKindCookie, Value: replacement},
	}); err != nil {
		t.Fatalf("replacement save: %v", err)
	}
	if _, v, ok := programs.ResolveAuthProfile(app.ctx, app.db, project.ID, "admin"); !ok || v != replacement {
		t.Fatalf("explicit replacement did not persist: %q ok=%v", v, ok)
	}
}
