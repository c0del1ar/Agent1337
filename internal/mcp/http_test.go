package mcp

// Transport streamable-HTTP (PLAN/12 slice 5). Server-nya adalah handler
// resmi SDK di dalam proses test (httptest) — jalur klien yang diuji
// persis jalur produksi: connect, tools/list, tools/call, close.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"agent1337/internal/registry"
)

// newHTTPEchoServer menjalankan MCP server referensi di dalam test:
// satu tool "echo" yang mengembalikan pesannya apa adanya.
func newHTTPEchoServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := mcp.NewServer(&mcp.Implementation{Name: "echo-http", Version: "1.0.0"}, nil)
	srv.AddTool(&mcp.Tool{
		Name:        "echo",
		Description: "mengembalikan pesan",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"message":{"type":"string"}}}`),
	}, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args struct {
			Message string `json:"message"`
		}
		if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
			return nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{
			&mcp.TextContent{Text: args.Message},
		}}, nil
	})
	ts := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return srv
	}, nil))
	t.Cleanup(ts.Close)
	return ts
}

func TestHTTPTransportRefreshAndCall(t *testing.T) {
	ts := newHTTPEchoServer(t)
	m := New(testDB(t), nil)
	t.Cleanup(m.Close)

	if err := m.Save(context.Background(), Config{Servers: []ServerConfig{{
		Name: "httpecho", Transport: TransportHTTP, URL: ts.URL, Enabled: true,
	}}}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := m.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if st := m.Status(); len(st) != 1 || st[0].Err != "" {
		t.Fatalf("status = %+v, ingin server hidup tanpa error", st)
	}

	// Manifest: nama + deskripsi provenance sama seperti stdio.
	tools := m.Tools()
	if len(tools) != 1 || tools[0].Name != "mcp_httpecho__echo" {
		t.Fatalf("tools = %v, ingin mcp_httpecho__echo", toolNames(tools))
	}
	if !strings.Contains(tools[0].Description, "untrusted third-party") {
		t.Errorf("deskripsi provenance hilang: %q", tools[0].Description)
	}

	// tools/call lewat HTTP.
	sum, _, err := m.Call(context.Background(), "mcp_httpecho__echo",
		map[string]any{"message": "hello http"})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if sum == nil || sum.Status != "ok" || len(sum.Samples) == 0 ||
		!strings.Contains(strings.Join(sum.Samples, "\n"), "hello http") {
		t.Fatalf("Call(echo) = %+v, ingin samples berisi pesan", sum)
	}

	// Jalur Test (tombol Settings): handshake terpisah, sesi ditutup.
	tested, err := m.Test(context.Background(), "httpecho")
	if err != nil || len(tested) != 1 {
		t.Fatalf("Test = %v/%d tools, ingin sukses 1 tool", err, len(tested))
	}
}

// Server HTTP yang mati = server_down terkategori di Status, dan server
// lain tidak menawarkan tool dari server mati.
func TestHTTPTransportDownIsServerDown(t *testing.T) {
	m := New(testDB(t), nil)
	t.Cleanup(m.Close)

	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	deadURL := dead.URL
	dead.Close() // port sudah tidak ada yang melayani

	if err := m.Save(context.Background(), Config{Servers: []ServerConfig{
		{Name: "gone", Transport: TransportHTTP, URL: deadURL, Enabled: true},
	}}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := m.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh tidak boleh gagal total: %v", err)
	}
	st := m.Status()
	if len(st) != 1 || st[0].Err == "" {
		t.Fatalf("status = %+v, ingin error server_down tercatat", st)
	}
	_, _, err := m.Call(context.Background(), "mcp_gone__echo", nil)
	var me *MCPError
	if err == nil || !errors.As(err, &me) || me.Kind != ErrServerDown {
		t.Fatalf("err = %v, ingin server_down", err)
	}
	if tools := m.Tools(); len(tools) != 0 {
		t.Errorf("server mati tidak boleh menawarkan tool: %v", toolNames(tools))
	}
}

// Config http divalidasi tegas: URL wajib http(s), command/args ditolak,
// stdio menolak URL.
func TestHTTPConfigValidation(t *testing.T) {
	cases := []struct {
		name string
		cfg  ServerConfig
		want string
	}{
		{"http tanpa url", ServerConfig{Name: "a", Transport: TransportHTTP}, "url"},
		{"http url aneh", ServerConfig{Name: "a", Transport: TransportHTTP, URL: "ftp://x"}, "url"},
		{"http dengan command", ServerConfig{Name: "a", Transport: TransportHTTP, URL: "http://x", Command: "npx"}, "command/args"},
		{"stdio dengan url", ServerConfig{Name: "a", Command: "npx", URL: "http://x"}, "url"},
	}
	for _, tc := range cases {
		err := tc.cfg.Validate()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: Validate = %v, ingin error memuat %q", tc.name, err, tc.want)
		}
	}
	// stdio polos (kolom transport kosong) tetap sah.
	if err := (ServerConfig{Name: "a", Command: "npx"}).Validate(); err != nil {
		t.Errorf("stdio polos tidak boleh ditolak: %v", err)
	}
	if err := (ServerConfig{Name: "a", Transport: TransportHTTP, URL: "https://example.com/mcp"}).Validate(); err != nil {
		t.Errorf("http sah ditolak: %v", err)
	}
}

func toolNames(tools []*registry.Tool) []string {
	out := make([]string, 0, len(tools))
	for _, t := range tools {
		out = append(out, t.Name)
	}
	return out
}
