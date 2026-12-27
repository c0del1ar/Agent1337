package main

// Final Phase 4 credential-confidentiality checks: provider/custom-provider
// errors and audits must redact keys even if an endpoint echoes request
// headers; MCP URL credentials, omitted credentials, and diagnostics are
// handled explicitly.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"agent1337/internal/mcp"
	"agent1337/internal/providerapi"
)

func TestPhase4ProviderErrorsRedactCredentials(t *testing.T) {
	app, logBuf, _ := newLeakTestApp(t)
	const storedKey = "sk-phase4-stored-key-123456"
	const activationKey = "sk-phase4-activation-key-987654"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("upstream saw " + r.Header.Get("Authorization")))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("AGENT1337_API_BASE_URL", srv.URL)

	if err := app.db.ApplySettings(app.ctx, map[string]string{
		settingProviderAPIKey: marshalSetting(storedKey),
		settingProviderModel:  marshalSetting("m1"),
	}, nil); err != nil {
		t.Fatal(err)
	}
	if got := app.ProviderTest(); got.Ok || !strings.Contains(got.Error, "redacted") || strings.Contains(got.Error, storedKey) || strings.Contains(got.Error, "stored-key-123456") {
		t.Fatalf("ProviderTest error not sanitized: %+v", got)
	}
	if _, err := app.ProviderActivate(activationKey); err == nil || strings.Contains(err.Error(), activationKey) || strings.Contains(err.Error(), "activation-key-987654") {
		t.Fatalf("ProviderActivate error not sanitized: %v", err)
	}
	if _, err := app.ProviderModels(); err == nil || strings.Contains(err.Error(), storedKey) {
		t.Fatalf("ProviderModels error not sanitized: %v", err)
	}
	if _, err := app.ProviderBalance(); err == nil || strings.Contains(err.Error(), storedKey) {
		t.Fatalf("ProviderBalance error not sanitized: %v", err)
	}
	// Application log + audit must not contain either credential.
	if strings.Contains(logBuf.String(), storedKey) || strings.Contains(logBuf.String(), activationKey) {
		t.Fatalf("app log leaked provider key: %s", logBuf.String())
	}
	rows, err := app.db.Query(`SELECT detail FROM audit`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var detail string
		if err := rows.Scan(&detail); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(detail, storedKey) || strings.Contains(detail, activationKey) {
			t.Fatalf("audit leaked provider key: %s", detail)
		}
	}
}

func TestPhase4CustomProviderErrorsRedactAndCredentialSemantics(t *testing.T) {
	app, _, _ := newLeakTestApp(t)
	const secret = "sk-custom-phase4-secret-123456"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("echo " + r.Header.Get("Authorization")))
	}))
	t.Cleanup(srv.Close)

	saved, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		Name: "Echo", BaseURL: srv.URL + "/v1", APIKey: secret,
	}})
	if err != nil {
		t.Fatal(err)
	}
	id := saved.List[0].ID
	if strings.Contains(saved.List[0].APIKey, "custom-phase4-secret-123456") {
		t.Fatalf("save returned raw key: %q", saved.List[0].APIKey)
	}
	act, actErr := app.CustomProviderActivate(id, ProviderActivationOptions{})
	if actErr != nil || act.Outcome != "blocked" {
		t.Fatalf("activation should be blocked: outcome=%q err=%v", act.Outcome, actErr)
	}
	if strings.Contains(act.Error, secret) || strings.Contains(act.Error, "custom-phase4-secret-123456") {
		t.Fatalf("activation error not sanitized")
	}
	if _, err := app.CustomProviderModels(id); err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("models error not sanitized: %v", err)
	}
	// Audit must not contain the key after activation failure.
	rows, err := app.db.Query(`SELECT detail FROM audit`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var detail string
		if err := rows.Scan(&detail); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(detail, secret) {
			t.Fatalf("audit leaked custom provider key: %s", detail)
		}
	}

	// URL userinfo in a custom provider is rejected without echoing it.
	if _, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		Name: "BadURL", BaseURL: "https://user:provider-url-secret@example.com/v1", APIKey: "k",
	}}); err == nil || strings.Contains(err.Error(), "provider-url-secret") {
		t.Fatalf("custom provider URL userinfo acceptance/leak: %v", err)
	}

	// Empty/masked credentials preserve; an explicit new value replaces.
	if _, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		ID: id, Name: "Echo renamed", BaseURL: srv.URL + "/v1", APIKey: "", Model: "m1",
	}}); err != nil {
		t.Fatal(err)
	}
	settings, _ := app.db.AllSettings(app.ctx)
	stored, err := providerapi.LoadCustomProviders(settings)
	if err != nil || len(stored) != 1 || stored[0].APIKey != secret || stored[0].Name != "Echo renamed" {
		t.Fatalf("empty/masked credential did not preserve key: %+v err=%v", stored, err)
	}
	const replacement = "sk-custom-phase4-replacement-999"
	if _, err := app.CustomProvidersSave([]providerapi.CustomProvider{{
		ID: id, Name: "Echo renamed", BaseURL: srv.URL + "/v1", APIKey: replacement, Model: "m1",
	}}); err != nil {
		t.Fatal(err)
	}
	settings, _ = app.db.AllSettings(app.ctx)
	stored, _ = providerapi.LoadCustomProviders(settings)
	if len(stored) != 1 || stored[0].APIKey != replacement {
		t.Fatalf("explicit replacement did not update key: %+v", stored)
	}
}

func TestPhase4MCPSettingsURLCredentialsAndOmittedSecrets(t *testing.T) {
	app := newWorkspaceTestApp(t)
	app.mcp = mcp.New(app.db, nil)
	t.Cleanup(app.mcp.Close)

	const headerSecret = "Bearer mcp-header-secret-123456"
	view, err := app.MCPSettingsSave([]mcp.ServerConfig{{
		Name: "remote", Transport: "http", URL: "http://127.0.0.1:1/mcp",
		Headers: map[string]string{"Authorization": headerSecret}, Enabled: false,
	}})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if strings.Contains(mustJSONString(t, view), "mcp-header-secret-123456") {
		t.Fatalf("settings view leaked header secret")
	}

	// Omitted Env/Headers (nil) preserve stored credentials while an
	// explicit replacement updates only the changed field.
	if _, err := app.MCPSettingsSave([]mcp.ServerConfig{{
		Name: "remote", Transport: "http", URL: "http://127.0.0.1:1/mcp", Enabled: false,
	}}); err != nil {
		t.Fatalf("omitted-secret save: %v", err)
	}
	raw, ok, err := app.db.GetSetting(context.Background(), mcp.SettingMCP)
	if err != nil || !ok || !strings.Contains(raw, headerSecret) {
		t.Fatalf("omitted credential did not preserve header: ok=%v err=%v raw=%s", ok, err, raw)
	}

	// URLs embedding credentials are rejected without echoing the password.
	_, err = app.MCPSettingsSave([]mcp.ServerConfig{{
		Name: "bad", Transport: "http", URL: "https://user:url-password-secret@example.com/mcp", Enabled: false,
	}})
	if err == nil || strings.Contains(err.Error(), "url-password-secret") {
		t.Fatalf("URL userinfo acceptance/leak: err=%v", err)
	}
	if view, err = app.MCPSettings(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(mustJSONString(t, view), "mcp-header-secret-123456") || strings.Contains(mustJSONString(t, view), "url-password-secret") {
		t.Fatalf("MCPSettings leaked raw credentials: %s", mustJSONString(t, view))
	}
}

func mustJSONString(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
