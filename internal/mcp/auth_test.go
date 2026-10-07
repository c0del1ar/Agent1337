package mcp

// Jalur auth server remote: header kredensial config dikirim pada
// SETIAP request (streamable + SSE), dan 401 dari server menghasilkan
// pesan yang mengarahkan user ke Settings — bukan "connect gagal" polos.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// echoAuthServer: MCP server echo referensi untuk test auth.
func echoAuthServer() *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "echo-auth", Version: "1.0.0"}, nil)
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
	return srv
}

func TestRemoteHeadersSentOnBothTransports(t *testing.T) {
	cases := []struct {
		name      string
		transport string
		handler   func() http.Handler
	}{
		{
			name:      "streamable",
			transport: TransportHTTP,
			handler: func() http.Handler {
				return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
					return echoAuthServer()
				}, nil)
			},
		},
		{
			name:      "sse",
			transport: TransportSSE,
			handler: func() http.Handler {
				return mcp.NewSSEHandler(func(*http.Request) *mcp.Server {
					return echoAuthServer()
				}, nil)
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			gotAuth := ""
			calls := 0
			h := tc.handler() // handler SATU instance: sesi streamable/SSE hidup antar request
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				calls++
				gotAuth = r.Header.Get("Authorization")
				mu.Unlock()
				h.ServeHTTP(w, r)
			}))
			t.Cleanup(ts.Close)

			m := New(testDB(t), nil)
			t.Cleanup(m.Close)
			if err := m.Save(context.Background(), Config{Servers: []ServerConfig{{
				Name: "auth_" + tc.name, Transport: tc.transport, URL: ts.URL,
				Headers: map[string]string{"Authorization": "Bearer sekrit-token"},
				Enabled: true,
			}}}); err != nil {
				t.Fatalf("Save: %v", err)
			}
			if err := m.Refresh(context.Background()); err != nil {
				t.Fatalf("Refresh: %v", err)
			}
			if st := m.Status(); len(st) != 1 || st[0].Err != "" {
				t.Fatalf("status = %+v, ingin connect sukses dengan header", st)
			}
			if _, _, err := m.Call(context.Background(),
				"mcp_auth_"+tc.name+"__echo", map[string]any{"message": "halo"}); err != nil {
				t.Fatalf("Call dengan header: %v", err)
			}
			mu.Lock()
			defer mu.Unlock()
			if calls == 0 {
				t.Fatal("tidak ada request sampai ke server")
			}
			if gotAuth != "Bearer sekrit-token" {
				t.Fatalf("Authorization = %q, ingin token config", gotAuth)
			}
		})
	}
}

// Server remote yang menolak dengan 401 harus menghasilkan pesan yang
// mengarahkan user ke Settings — bukan "connect gagal" polos.
func TestRemoteAuthHintOn401(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(ts.Close)

	m := New(testDB(t), nil)
	t.Cleanup(m.Close)
	if err := m.Save(context.Background(), Config{Servers: []ServerConfig{{
		Name: "locked", Transport: TransportHTTP, URL: ts.URL, Enabled: true,
	}}}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	_ = m.Refresh(context.Background())
	st := m.Status()
	if len(st) != 1 || st[0].Err == "" {
		t.Fatalf("status = %+v, ingin error 401 tercatat", st)
	}
	// SDK merender 401 sebagai "Unauthorized" tanpa nomor status.
	for _, want := range []string{"Unauthorized", "autentikasi", "Settings"} {
		if !strings.Contains(st[0].Err, want) {
			t.Errorf("error 401 tidak memuat petunjuk %q: %s", want, st[0].Err)
		}
	}
}

// Header kredensial tidak valid ditolak di Validate — dan stdio sama
// sekali tidak menerima headers.
func TestHeadersValidation(t *testing.T) {
	if err := (ServerConfig{Name: "a", Transport: TransportHTTP, URL: "http://x",
		Headers: map[string]string{"Authorization": "Bearer x"}}).Validate(); err != nil {
		t.Errorf("header sah ditolak: %v", err)
	}
	if err := (ServerConfig{Name: "a", Transport: TransportHTTP, URL: "http://x",
		Headers: map[string]string{"Bad Key": "v"}}).Validate(); err == nil {
		t.Error("header dengan spasi pada KEY harus ditolak")
	}
	if err := (ServerConfig{Name: "a", Transport: TransportHTTP, URL: "http://x",
		Headers: map[string]string{"X-Empty": ""}}).Validate(); err == nil {
		t.Error("header kosong harus ditolak")
	}
	err := (ServerConfig{Name: "a", Command: "npx",
		Headers: map[string]string{"Authorization": "Bearer x"}}).Validate()
	if err == nil || !strings.Contains(err.Error(), "headers") {
		t.Errorf("stdio + headers = %v, ingin ditolak", err)
	}
}
