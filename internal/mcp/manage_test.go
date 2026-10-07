package mcp

// Perangkat manajemen server: editor tool (risiko efektif + asal +
// allowlist), restart satu server, dan fallback transport saat salah
// pilih streamable/SSE.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestServerToolInfoMatrix(t *testing.T) {
	ctx := context.Background()
	m := New(testDB(t), nil)
	t.Cleanup(m.Close)

	cfg := fakeServerConfig("acme")
	cfg.Risk = map[string]string{"mcp_acme__echo": "high"}
	cfg.Allowed = []string{"echo", "big"}
	if err := m.Save(ctx, Config{Servers: []ServerConfig{cfg}}); err != nil {
		t.Fatalf("Save: %v", err)
	}

	infos, err := m.ServerToolInfo("acme")
	if err != nil {
		t.Fatalf("ServerToolInfo: %v", err)
	}
	byName := map[string]ServerToolInfo{}
	for _, ti := range infos {
		byName[ti.Name] = ti
		if ti.FullName != "mcp_acme__"+ti.Name {
			t.Errorf("fullName = %q, ingin mcp_acme__%s", ti.FullName, ti.Name)
		}
	}
	if len(byName) != 4 {
		t.Fatalf("tools = %d, ingin 4 (fake server)", len(byName))
	}

	echo := byName["echo"]
	if echo.Risk != "high" || echo.Origin != "override" || !echo.Allowed {
		t.Fatalf("echo = %+v, ingin high/override/allowed", echo)
	}
	sleep := byName["sleep_ms"]
	if sleep.Risk != "medium" || sleep.Origin != "" || sleep.Allowed {
		t.Fatalf("sleep_ms = %+v, ingin medium/tanpa origin/di-allowlist-larang", sleep)
	}

	// Server yang belum pernah connect tidak boleh diam-diam kosong.
	m.mu.Lock()
	s := m.servers["acme"]
	s.close()
	delete(m.servers, "acme")
	delete(m.cache, "acme")
	m.mu.Unlock()
	if _, err := m.ServerToolInfo("acme"); err == nil || !strings.Contains(err.Error(), "Test") {
		t.Fatalf("err = %v, ingin mengarahkan ke Test", err)
	}
}

func TestRestartServerRebuildsSession(t *testing.T) {
	ctx := context.Background()
	m := New(testDB(t), nil)
	t.Cleanup(m.Close)
	if err := m.Save(ctx, Config{Servers: []ServerConfig{fakeServerConfig("fake")}}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if len(m.Tools()) == 0 {
		t.Fatal("pra-restart: tools kosong")
	}

	if err := m.RestartServer(ctx, "fake"); err != nil {
		t.Fatalf("RestartServer: %v", err)
	}
	if len(m.Tools()) == 0 {
		t.Fatal("pasca-restart: tools tidak dibangun ulang")
	}
	// Sesi benar-benar baru: call tetap jalan.
	if _, _, err := m.Call(ctx, "mcp_fake__echo", map[string]any{"text": "baru"}); err != nil {
		t.Fatalf("Call pasca-restart: %v", err)
	}
}

func TestServerDiagReportsState(t *testing.T) {
	ctx := context.Background()
	m := New(testDB(t), nil)
	t.Cleanup(m.Close)

	// Server rusak: last error terisi, tool 0.
	broken := fakeServerConfig("broken")
	broken.Command = "/does/not/exist"
	if err := m.Save(ctx, Config{Servers: []ServerConfig{broken, fakeServerConfig("fake")}}); err != nil {
		t.Fatalf("Save: %v", err)
	}

	d, err := m.ServerDiag("broken")
	if err != nil {
		t.Fatalf("ServerDiag(broken): %v", err)
	}
	if d.LastError == "" || d.ToolCount != 0 || d.Connected {
		t.Fatalf("diag broken = %+v, ingin error + 0 tool + offline", d)
	}
	if !strings.Contains(d.Target, "/does/not/exist") {
		t.Fatalf("target = %q, ingin command+args", d.Target)
	}

	dg, err := m.ServerDiag("fake")
	if err != nil {
		t.Fatalf("ServerDiag(fake): %v", err)
	}
	if !dg.Connected || dg.ToolCount != 4 || dg.LastError != "" {
		t.Fatalf("diag fake = %+v, ingin connected + 4 tool", dg)
	}
}

// Endpoint SSE yang dikonfigurasi sebagai streamable (HTTP) menjawab
// 405 pada POST — fallback otomatis ke SSE menyelamatkan sesinya
// tanpa mengubah config.
func TestTransportFallbackStreamableToSSE(t *testing.T) {
	sseH := mcp.NewSSEHandler(func(*http.Request) *mcp.Server {
		srv := mcp.NewServer(&mcp.Implementation{Name: "echo-sse", Version: "1.0.0"}, nil)
		srv.AddTool(&mcp.Tool{
			Name:        "echo",
			Description: "mengembalikan pesan",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"message":{"type":"string"}}}`),
		}, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{
				&mcp.TextContent{Text: "halo dari sse"},
			}}, nil
		})
		return srv
	}, nil)
	ts := httptest.NewServer(sseH) // POST / → 405; GET / → sesi SSE
	t.Cleanup(ts.Close)

	m := New(testDB(t), nil)
	t.Cleanup(m.Close)
	if err := m.Save(context.Background(), Config{Servers: []ServerConfig{{
		Name: "sse_as_http", Transport: TransportHTTP, URL: ts.URL, Enabled: true,
	}}}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := m.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if st := m.Status(); len(st) != 1 || st[0].Err != "" {
		t.Fatalf("status = %+v, ingin fallback menyelamatkan koneksi", st)
	}
	sum, _, err := m.Call(context.Background(), "mcp_sse_as_http__echo",
		map[string]any{"message": "halo"})
	if err != nil {
		t.Fatalf("Call lewat fallback: %v", err)
	}
	if !strings.Contains(strings.Join(sum.Samples, "\n"), "halo dari sse") {
		t.Fatalf("samples = %v", sum.Samples)
	}
}
