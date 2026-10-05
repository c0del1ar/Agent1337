package mcp

// Resources & prompts (PLAN/12 slice 6): listing ter-cache per sesi,
// read lewat HTTP asli, prompt dirender dengan argumen. Server yang
// TIDAK punya capability resources/prompts harus tetap aman (daftar
// kosong, bukan error).

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// newHTTPFullServer: echo tool + satu resource + satu prompt dengan
// argumen wajib — satu-satunya fixture yang menutup ketiga primitive.
func newHTTPFullServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := mcp.NewServer(&mcp.Implementation{Name: "full-http", Version: "1.0.0"}, nil)
	srv.AddTool(&mcp.Tool{
		Name: "echo", Description: "mengembalikan pesan",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"message":{"type":"string"}}}`),
	}, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args struct {
			Message string `json:"message"`
		}
		if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
			return nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: args.Message}}}, nil
	})
	srv.AddResource(&mcp.Resource{
		URI: "doc://notes", Name: "notes", Title: "Notes",
		Description: "catatan server", MIMEType: "text/plain",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
			URI: req.Params.URI, MIMEType: "text/plain", Text: "RESOURCE CONTENT",
		}}}, nil
	})
	srv.AddPrompt(&mcp.Prompt{
		Name:        "greet",
		Description: "menyapa",
		Arguments:   []*mcp.PromptArgument{{Name: "name", Description: "nama", Required: true}},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		name := req.Params.Arguments["name"]
		return &mcp.GetPromptResult{Messages: []*mcp.PromptMessage{
			{Role: "user", Content: &mcp.TextContent{Text: "Say hello to " + name + "."}},
			{Role: "assistant", Content: &mcp.TextContent{Text: "Will do."}},
		}}, nil
	})
	ts := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return srv
	}, nil))
	t.Cleanup(ts.Close)
	return ts
}

func TestResourcesAndPromptsListedAndUsed(t *testing.T) {
	ts := newHTTPFullServer(t)
	m := New(testDB(t), nil)
	t.Cleanup(m.Close)

	if err := m.Save(context.Background(), Config{Servers: []ServerConfig{{
		Name: "full", Transport: TransportHTTP, URL: ts.URL, Enabled: true,
	}}}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := m.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	// Listing ter-cache setelah refresh, urut.
	rs := m.Resources()
	if len(rs) != 1 || rs[0].URI != "doc://notes" || rs[0].Server != "full" || rs[0].MIMEType != "text/plain" {
		t.Fatalf("resources = %+v, ingin satu doc://notes dari full", rs)
	}
	ps := m.Prompts()
	if len(ps) != 1 || ps[0].Name != "greet" || len(ps[0].Arguments) != 1 || !ps[0].Arguments[0].Required {
		t.Fatalf("prompts = %+v, ingin greet dengan argumen wajib", ps)
	}

	// ReadResource: isi mentah + mime.
	data, mime, err := m.ReadResource(context.Background(), "full", "doc://notes")
	if err != nil || string(data) != "RESOURCE CONTENT" || mime != "text/plain" {
		t.Fatalf("ReadResource = %q/%q/%v, ingin RESOURCE CONTENT/text/plain/nil", data, mime, err)
	}

	// GetPrompt: pesan user dirender apa adanya; pesan assistant dari
	// template diberi label eksplisit.
	text, err := m.GetPrompt(context.Background(), "full", "greet", map[string]string{"name": "arya"})
	if err != nil {
		t.Fatalf("GetPrompt: %v", err)
	}
	if !strings.Contains(text, "Say hello to arya.") {
		t.Errorf("teks user hilang: %q", text)
	}
	if !strings.Contains(text, "[assistant — part of the prompt template") {
		t.Errorf("pesan assistant template harus diberi label: %q", text)
	}

	// Server tanpa capability: daftar kosong, bukan error. Server HTTP
	// kedua hanya punya tool (bukan resource/prompt).
	echoOnly := newHTTPEchoServer(t)
	if err := m.Save(context.Background(), Config{Servers: []ServerConfig{
		{Name: "full", Transport: TransportHTTP, URL: ts.URL, Enabled: true},
		{Name: "bare", Transport: TransportHTTP, URL: echoOnly.URL, Enabled: true},
	}}); err != nil {
		t.Fatalf("Save 2: %v", err)
	}
	if err := m.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh 2: %v", err)
	}
	for _, r := range m.Resources() {
		if r.Server == "bare" {
			t.Errorf("server tanpa capability tidak boleh menyumbang resource: %+v", r)
		}
	}
	if len(m.Resources()) != 1 {
		t.Errorf("resources = %d, tetap ingin 1 (dari full)", len(m.Resources()))
	}
}

func TestReadResourceTypedErrors(t *testing.T) {
	ts := newHTTPFullServer(t)
	m := New(testDB(t), nil)
	t.Cleanup(m.Close)
	if err := m.Save(context.Background(), Config{Servers: []ServerConfig{{
		Name: "full", Transport: TransportHTTP, URL: ts.URL, Enabled: true,
	}}}); err != nil {
		t.Fatal(err)
	}

	// Server tidak dikonfigurasi → server_disabled.
	_, _, err := m.ReadResource(context.Background(), "nope", "doc://x")
	var me *MCPError
	if err == nil || !errors.As(err, &me) || me.Kind != ErrServerDisabled {
		t.Fatalf("err = %v, ingin server_disabled", err)
	}

	// URI yang tidak ada di server → tool_failed terkategori.
	if err := m.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, _, err = m.ReadResource(context.Background(), "full", "doc://missing")
	if err == nil || !errors.As(err, &me) || me.Kind != ErrCallFailed {
		t.Fatalf("err = %v, ingin tool_failed", err)
	}
}
