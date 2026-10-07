package mcp

// Transport SSE legacy (spec 2024-11-05). Server MCP resmi Burp Suite
// masih berbicara protokol ini — tidak bisa dijangkau streamable-HTTP.
// Server-nya adalah handler SSE resmi SDK di dalam proses test
// (httptest), jadi jalur klien yang diuji persis jalur produksi.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// newSSEEchoServer menjalankan MCP server referensi via transport SSE:
// satu tool "echo" yang mengembalikan pesannya apa adanya.
func newSSEEchoServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := mcp.NewServer(&mcp.Implementation{Name: "echo-sse", Version: "1.0.0"}, nil)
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
	ts := httptest.NewServer(mcp.NewSSEHandler(func(*http.Request) *mcp.Server {
		return srv
	}, nil))
	t.Cleanup(ts.Close)
	return ts
}

func TestSSETransportRefreshAndCall(t *testing.T) {
	ts := newSSEEchoServer(t)
	m := New(testDB(t), nil)
	t.Cleanup(m.Close)

	if err := m.Save(context.Background(), Config{Servers: []ServerConfig{{
		Name: "sse_echo", Transport: TransportSSE, URL: ts.URL, Enabled: true,
	}}}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := m.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if st := m.Status(); len(st) != 1 || st[0].Err != "" {
		t.Fatalf("status = %+v, ingin server hidup tanpa error", st)
	}

	// Manifest: nama + deskripsi provenance sama seperti transport lain.
	tools := m.Tools()
	if len(tools) != 1 || tools[0].Name != "mcp_sse_echo__echo" {
		t.Fatalf("tools = %v, ingin mcp_sse_echo__echo", toolNames(tools))
	}
	if !strings.Contains(tools[0].Description, "untrusted third-party") {
		t.Errorf("deskripsi provenance hilang: %q", tools[0].Description)
	}

	sum, _, err := m.Call(context.Background(), "mcp_sse_echo__echo",
		map[string]any{"message": "hello sse"})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if sum == nil || sum.Status != "ok" || len(sum.Samples) == 0 ||
		!strings.Contains(strings.Join(sum.Samples, "\n"), "hello sse") {
		t.Fatalf("Call(echo) = %+v, ingin samples berisi pesan", sum)
	}

	// Jalur Test (tombol Settings): handshake terpisah, sesi ditutup.
	tested, err := m.Test(context.Background(), "sse_echo")
	if err != nil || len(tested) != 1 {
		t.Fatalf("Test = %v/%d tools, ingin sukses 1 tool", err, len(tested))
	}
}

// Ganti URL pada transport sse berarti target lain: sesi lama harus
// ditutup dan di-spawn ulang, bukan dipakai ulang (sameProcessConfig).
func TestSSEConfigChangeResetsSession(t *testing.T) {
	ts := newSSEEchoServer(t)
	m := New(testDB(t), nil)
	t.Cleanup(m.Close)

	cfg := ServerConfig{Name: "sse_echo", Transport: TransportSSE, URL: ts.URL, Enabled: true}
	if err := m.Save(context.Background(), Config{Servers: []ServerConfig{cfg}}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if _, _, err := m.Call(context.Background(), "mcp_sse_echo__echo",
		map[string]any{"message": "satu"}); err != nil {
		t.Fatalf("Call pertama: %v", err)
	}

	cfg.URL = ts.URL + "/"
	if err := m.Save(context.Background(), Config{Servers: []ServerConfig{cfg}}); err != nil {
		t.Fatalf("Save kedua: %v", err)
	}
	sum, _, err := m.Call(context.Background(), "mcp_sse_echo__echo",
		map[string]any{"message": "dua"})
	if err != nil {
		t.Fatalf("Call setelah URL berubah: %v", err)
	}
	if !strings.Contains(strings.Join(sum.Samples, "\n"), "dua") {
		t.Fatalf("samples = %v, ingin sambungan baru yang menjawab", sum.Samples)
	}
}

func TestSSEConfigValidation(t *testing.T) {
	if err := (ServerConfig{Name: "a", Transport: TransportSSE, URL: "http://127.0.0.1:9876"}).Validate(); err != nil {
		t.Errorf("sse sah ditolak: %v", err)
	}
	err := (ServerConfig{Name: "a", Transport: TransportSSE, Command: "npx", URL: "http://x"}).Validate()
	if err == nil || !strings.Contains(err.Error(), "command/args") {
		t.Errorf("sse dengan command = %v, ingin ditolak", err)
	}
	err = (ServerConfig{Name: "a", Transport: TransportSSE, URL: "notaurl"}).Validate()
	if err == nil || !strings.Contains(err.Error(), "url") {
		t.Errorf("sse url rusak = %v, ingin ditolak", err)
	}
}
