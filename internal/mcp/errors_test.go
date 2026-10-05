package mcp

// Taksonomi error (PLAN/12 slice 4): error Call yang berasal dari
// kegagalan config/transport harus terkategori, dan ModelMessage()-nya
// harus actionable — bukan teks stderr mentah.

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestMCPErrorModelMessages(t *testing.T) {
	cases := []struct {
		name     string
		err      *MCPError
		wantMsg  string // frasa yang wajib ada di ModelMessage
		notInMsg string // teks teknis yang TIDAK boleh bocor ke model
	}{
		{
			name:    "server down",
			err:     &MCPError{Kind: ErrServerDown, Server: "acme", Detail: "exec: not found……stderr noise"},
			wantMsg: "is not running",
		},
		{
			name:    "timeout",
			err:     &MCPError{Kind: ErrTimeout, Server: "acme", Tool: "slow", Detail: "call timeout setelah 30s"},
			wantMsg: "timed out",
		},
		{
			name:    "not allowed",
			err:     &MCPError{Kind: ErrNotAllowed, Server: "acme", Tool: "eval"},
			wantMsg: "does not allow tool",
		},
		{
			name:    "call failed membawa pesan server",
			err:     &MCPError{Kind: ErrCallFailed, Server: "acme", Tool: "echo", Detail: `unknown parameter "textx"`},
			wantMsg: `Server said: unknown parameter "textx"`,
		},
		{
			name:    "server disabled",
			err:     &MCPError{Kind: ErrServerDisabled, Server: "acme"},
			wantMsg: "disabled or not configured",
		},
	}
	for _, tc := range cases {
		msg := tc.err.ModelMessage()
		if !strings.Contains(msg, tc.wantMsg) {
			t.Errorf("%s: ModelMessage = %q, ingin memuat %q", tc.name, msg, tc.wantMsg)
		}
		if tc.notInMsg != "" && strings.Contains(msg, tc.notInMsg) {
			t.Errorf("%s: ModelMessage bocor teks teknis %q", tc.name, tc.notInMsg)
		}
		// Error() selalu teknis: kategori + detail masuk log/audit.
		if !strings.Contains(tc.err.Error(), string(tc.err.Kind)) {
			t.Errorf("%s: Error() = %q, ingin memuat kind %s", tc.name, tc.err.Error(), tc.err.Kind)
		}
	}
}

// Call ke server yang tidak akan pernah hidup harus menghasilkan
// ErrServerDown terkategori — bukan error exec mentah.
func TestCallTypedErrorServerDown(t *testing.T) {
	m := New(testDB(t), nil)
	if err := m.Save(context.Background(), Config{Servers: []ServerConfig{{
		Name: "dead", Command: "/nonexistent-binary-xyz", Enabled: true,
	}}}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	_, _, err := m.Call(context.Background(), "mcp_dead__echo", map[string]any{"text": "x"})
	if err == nil {
		t.Fatal("Call harus gagal untuk binary yang tidak ada")
	}
	var me *MCPError
	if !errors.As(err, &me) {
		t.Fatalf("err = %T (%v), ingin *MCPError", err, err)
	}
	if me.Kind != ErrServerDown {
		t.Errorf("kind = %s, ingin %s", me.Kind, ErrServerDown)
	}
}

func TestCallTypedErrorsConfig(t *testing.T) {
	m := New(testDB(t), nil)
	if err := m.Save(context.Background(), Config{Servers: []ServerConfig{{
		Name: "acme", Command: "cat", Enabled: false, Allowed: []string{"other_tool"},
	}}}); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Server dimatikan user → server_disabled.
	_, _, err := m.Call(context.Background(), "mcp_acme__echo", nil)
	var me *MCPError
	if !errors.As(err, &me) || me.Kind != ErrServerDisabled {
		t.Fatalf("err = %v, ingin server_disabled", err)
	}

	// Server aktif dengan allowlist sempit → tool_not_allowed.
	if err := m.Save(context.Background(), Config{Servers: []ServerConfig{{
		Name: "acme", Command: "cat", Enabled: true, Allowed: []string{"other_tool"},
	}}}); err != nil {
		t.Fatalf("Save 2: %v", err)
	}
	_, _, err = m.Call(context.Background(), "mcp_acme__echo", nil)
	if !errors.As(err, &me) || me.Kind != ErrNotAllowed {
		t.Fatalf("err = %v, ingin tool_not_allowed", err)
	}

	// Nama yang tidak mengikuti pola → bad_tool_name.
	_, _, err = m.Call(context.Background(), "bukan-format-mcp", nil)
	if !errors.As(err, &me) || me.Kind != ErrBadName {
		t.Fatalf("err = %v, ingin bad_tool_name", err)
	}
}
