package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestRedactConfigTextAndSanitizedURL(t *testing.T) {
	cfg := ServerConfig{
		Name:      "acme",
		Transport: TransportHTTP,
		URL:       "https://user:url-secret-value@example.com/mcp?token=query-secret&x=1",
		Env:       map[string]string{"API_TOKEN": "env-secret-value"},
		Headers:   map[string]string{"Authorization": "Bearer header-secret-value"},
	}
	text := "failed: env-secret-value Authorization: Bearer header-secret-value Authorization: Bearer other-token-1234"
	out := RedactConfigText(text, cfg)
	for _, secret := range []string{"env-secret-value", "header-secret-value", "other-token-1234"} {
		if strings.Contains(out, secret) {
			t.Fatalf("redacted text still contains %q: %s", secret, out)
		}
	}
	if !strings.Contains(out, "[redacted]") {
		t.Fatalf("expected redaction marker in %q", out)
	}
	if short := RedactConfigText("token abc appeared", ServerConfig{Env: map[string]string{"X": "abc"}}); strings.Contains(short, "abc") {
		t.Fatalf("short secret leaked: %q", short)
	}

	safe := SanitizedURL(cfg.URL)
	for _, secret := range []string{"url-secret-value", "query-secret", "user@"} {
		if strings.Contains(safe, secret) {
			t.Fatalf("SanitizedURL leaked %q in %s", secret, safe)
		}
	}
	if !strings.Contains(safe, "example.com/mcp") {
		t.Fatalf("SanitizedURL removed host/path: %s", safe)
	}
}

func TestConfigRejectsURLWithCredentials(t *testing.T) {
	err := (ServerConfig{
		Name: "acme", Transport: TransportHTTP,
		URL: "https://user:secret-pass@example.com/mcp",
	}).Validate()
	if err == nil {
		t.Fatal("URL userinfo should be rejected")
	}
	if strings.Contains(err.Error(), "secret-pass") {
		t.Fatalf("validation error leaked password: %v", err)
	}
	if err := json.Unmarshal([]byte(`{"name":"acme","transport":"http","url":"https://example.com/mcp"}`), &ServerConfig{}); err != nil {
		t.Fatalf("baseline json: %v", err)
	}
}

func TestManagerStatusAndDiagRedactSecrets(t *testing.T) {
	db := testDB(t)
	m := New(db, nil)
	t.Cleanup(m.Close)
	sc := ServerConfig{
		Name: "acme", Transport: TransportStdio, Command: "echo", Enabled: true,
		Env: map[string]string{"API_TOKEN": "env-secret-999"},
	}
	m.mu.Lock()
	m.cfg = Config{Servers: []ServerConfig{sc}}
	m.errs[sc.Name] = errors.New("probe failed with env-secret-999 and Bearer raw-token-555")
	st := &server{cfg: sc}
	st.stderr = &stderrTail{}
	_, _ = st.stderr.Write([]byte("stderr echoed env-secret-999"))
	m.servers[sc.Name] = st
	m.mu.Unlock()

	for _, status := range m.Status() {
		if strings.Contains(status.Err, "env-secret-999") || strings.Contains(status.Err, "raw-token-555") {
			t.Fatalf("Status leaked secret: %s", status.Err)
		}
	}
	diag, err := m.ServerDiag(sc.Name)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(diag.LastError, "env-secret-999") || strings.Contains(diag.Stderr, "env-secret-999") || strings.Contains(diag.LastError, "raw-token-555") {
		t.Fatalf("ServerDiag leaked secret: %+v", diag)
	}
	if !strings.Contains(diag.LastError, "[redacted]") || !strings.Contains(diag.Stderr, "[redacted]") {
		t.Fatalf("expected redaction markers in diag: %+v", diag)
	}
	// Exercise Test on an unknown server path too (no panic/leak).
	if _, err := m.Test(context.Background(), "missing"); err == nil {
		t.Fatal("unknown server test should error")
	}
}
