package main

// Phase 4 integration boundary checks: toggling a configured MCP server and
// replacing a credential both round-trip through the existing backend save
// path, keep stored secrets intact/preserved appropriately, and never expose
// raw credential values in the masked settings view returned to the UI.

import (
	"encoding/json"
	"strings"
	"testing"

	"agent1337/internal/mcp"
)

func TestMCPSettingsToggleAndCredentialReplacementPreserveSecrets(t *testing.T) {
	app := newWorkspaceTestApp(t)
	app.mcp = mcp.New(app.db, nil)
	t.Cleanup(app.mcp.Close)

	const oldRemote = "Bearer old-remote-secret-111"
	const oldLocal = "local-secret-222"
	view, err := app.MCPSettingsSave([]mcp.ServerConfig{
		{
			Name: "remote", Transport: "http", URL: "http://127.0.0.1:1/mcp",
			Headers: map[string]string{"Authorization": oldRemote}, Enabled: true,
		},
		{
			Name: "local", Transport: "stdio", Command: "/bin/true",
			Env: map[string]string{"API_TOKEN": oldLocal}, Enabled: true,
		},
	})
	if err != nil {
		t.Fatalf("initial save: %v", err)
	}
	payload, _ := json.Marshal(view)
	if strings.Contains(string(payload), "old-remote-secret-111") || strings.Contains(string(payload), "local-secret-222") {
		t.Fatalf("masked settings view leaked a credential: %s", payload)
	}

	// Toggle local server off using the masked UI round-trip; the stored
	// local env secret and remote header must both survive unchanged.
	servers := append([]mcp.ServerConfig(nil), view.Servers...)
	for i := range servers {
		if servers[i].Name == "local" {
			servers[i].Enabled = false
		}
	}
	view, err = app.MCPSettingsSave(servers)
	if err != nil {
		t.Fatalf("toggle save: %v", err)
	}
	foundLocal := false
	for _, st := range view.Status {
		if st.Name == "local" {
			foundLocal = true
			if st.Enabled {
				t.Errorf("local server still enabled in status: %+v", st)
			}
		}
	}
	if !foundLocal {
		t.Fatalf("local server missing from status: %+v", view.Status)
	}
	raw, ok, err := app.db.GetSetting(app.ctx, mcp.SettingMCP)
	if err != nil || !ok {
		t.Fatalf("GetSetting: ok=%v err=%v", ok, err)
	}
	if !strings.Contains(raw, oldRemote) || !strings.Contains(raw, oldLocal) {
		t.Fatalf("toggle lost stored secrets: %s", raw)
	}

	// Explicit credential replacement: send a new header value; backend
	// stores it while leaving the still-masked local env secret intact.
	const newRemote = "Bearer new-remote-secret-333"
	servers = append([]mcp.ServerConfig(nil), view.Servers...)
	for i := range servers {
		if servers[i].Name == "remote" {
			servers[i].Headers = map[string]string{"Authorization": newRemote}
		}
	}
	view, err = app.MCPSettingsSave(servers)
	if err != nil {
		t.Fatalf("credential update save: %v", err)
	}
	payload, _ = json.Marshal(view)
	if strings.Contains(string(payload), "new-remote-secret-333") || strings.Contains(string(payload), "local-secret-222") {
		t.Fatalf("updated masked view leaked a credential: %s", payload)
	}
	raw, ok, err = app.db.GetSetting(app.ctx, mcp.SettingMCP)
	if err != nil || !ok {
		t.Fatalf("GetSetting after update: ok=%v err=%v", ok, err)
	}
	if !strings.Contains(raw, newRemote) {
		t.Fatalf("new credential was not stored: %s", raw)
	}
	if !strings.Contains(raw, oldLocal) {
		t.Fatalf("credential replacement lost unrelated local secret: %s", raw)
	}
	if strings.Contains(raw, oldRemote) {
		t.Fatalf("old credential still present after replacement: %s", raw)
	}
}
