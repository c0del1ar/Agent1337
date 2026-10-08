package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"agent1337/internal/registry"
	"agent1337/internal/store"
)

// fakeEnv membuat binary test ini jadi server MCP sekali jalan. Pola
// TestHelperProcess klasik: subprocess adalah binary yang sama, dibedakan
// environment. Tidak perlu go build terpisah, dan versinya selalu sama
// dengan yang sedang diuji.
const fakeEnv = "AGENT1337_FAKE_MCP_SERVER"
const fakeElicitEnv = "AGENT1337_FAKE_ELICIT_SERVER"

func TestMain(m *testing.M) {
	if os.Getenv(fakeEnv) != "" {
		os.Exit(runFakeServer())
	}
	if os.Getenv(fakeElicitEnv) != "" {
		os.Exit(runElicitServer())
	}
	os.Exit(m.Run())
}

// runFakeServer melayani 4 tool di stdio:
//   - echo     : teks balik, jalur happy
//   - sleep_ms : memblokir selama N ms, uji timeout + kill
//   - big      : 64 KB teks, uji cap hasil 16 KB
//   - boom     : selalu IsError
func runFakeServer() int {
	srv := mcp.NewServer(&mcp.Implementation{Name: "fake-mcp", Version: "0.0.1"}, nil)

	srv.AddTool(&mcp.Tool{
		Name:        "echo",
		Description: "Echo the given text back.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"text":   map[string]any{"type": "string", "description": "text to echo"},
				"repeat": map[string]any{"type": "integer", "description": "how many times"},
			},
			"required": []string{"text"},
		},
	}, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args, err := rawArgs(req)
		if err != nil {
			return nil, err
		}
		text, _ := args["text"].(string)
		repeat := 1
		if n, ok := args["repeat"].(float64); ok && int(n) > 0 {
			repeat = int(n)
		}
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: strings.Repeat(text, repeat)}},
		}, nil
	})

	srv.AddTool(&mcp.Tool{
		Name:        "sleep_ms",
		Description: "Block for the given number of milliseconds.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"ms": map[string]any{"type": "integer", "description": "milliseconds"},
			},
			"required": []string{"ms"},
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args, err := rawArgs(req)
		if err != nil {
			return nil, err
		}
		ms, _ := args["ms"].(float64)
		select {
		case <-time.After(time.Duration(ms) * time.Millisecond):
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "slept"}}}, nil
		case <-ctx.Done():
			// Server yang sopan keluar begitu call-nya dibatalkan.
			return nil, ctx.Err()
		}
	})

	srv.AddTool(&mcp.Tool{
		Name:        "big",
		Description: "Return a very large text blob.",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
	}, func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: strings.Repeat("A", 64*1024)}},
		}, nil
	})

	srv.AddTool(&mcp.Tool{
		Name:        "boom",
		Description: "Always returns an error result.",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
	}, func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{
			IsError: true,
			Content: []mcp.Content{&mcp.TextContent{Text: "deliberate failure"}},
		}, nil
	})

	if err := srv.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		fmt.Fprintln(os.Stderr, "fake server:", err)
		return 1
	}
	return 0
}

// rawArgs membaca argumen tools/call dari server.
func rawArgs(req *mcp.CallToolRequest) (map[string]any, error) {
	out := map[string]any{}
	if req.Params == nil || len(req.Params.Arguments) == 0 {
		return out, nil
	}
	if err := json.Unmarshal(req.Params.Arguments, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// fakeServerConfig menjalankan test binary ini sebagai server MCP.
func fakeServerConfig(name string) ServerConfig {
	return ServerConfig{
		Name:     name,
		Command:  os.Args[0],
		Args:     []string{"-test.run=^$"},
		Env:      map[string]string{fakeEnv: "1"},
		Enabled:  true,
		TimeoutS: 5,
	}
}

// deadConfig menjalankan test binary TANPA env fake: proses keluar tanpa
// pernah melakukan handshake. Dipakai uji kegagalan handshake.
func deadConfig(name string) ServerConfig {
	cfg := fakeServerConfig(name)
	cfg.Env = map[string]string{}
	cfg.TimeoutS = 3
	return cfg
}

func testDB(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// TestServerListsAndCallsTool: spawn, handshake, tools/list, lalu satu
// tools/call nyata lewat subprocess.
func TestServerListsAndCallsTool(t *testing.T) {
	s := &server{cfg: fakeServerConfig("fake")}
	t.Cleanup(s.close)

	if err := s.ensure(context.Background()); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if len(s.tools) != 4 {
		t.Fatalf("tools/list = %d tool, want 4", len(s.tools))
	}

	spec, err := s.call(context.Background(), "echo", map[string]any{
		"text": "hi", "repeat": float64(2),
	}, "")
	if err != nil {
		t.Fatalf("call echo: %v", err)
	}
	if len(spec.Samples) != 1 || spec.Samples[0] != "hihi" {
		t.Fatalf("samples = %q, want [hihi]", spec.Samples)
	}
	if spec.Status != "ok" {
		t.Fatalf("status = %q, want ok", spec.Status)
	}
	if _, ok := spec.Fields["duration_ms"]; !ok {
		t.Fatalf("duration_ms hilang dari fields: %v", spec.Fields)
	}
}

// TestServerCallTimeoutKillsProcess: timeout per-call WAJIB membunuh
// subprocess. Kalau tidak, satu server yang macet menahan giliran
// selamanya — persis masalah yang batas timeout ini dibuat untuk cegah.
func TestServerCallTimeoutKillsProcess(t *testing.T) {
	cfg := fakeServerConfig("fake")
	cfg.TimeoutS = 1
	s := &server{cfg: cfg}
	t.Cleanup(s.close)

	ctx := context.Background()
	if err := s.ensure(ctx); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	s.mu.Lock()
	pid := s.cmd.Process.Pid
	s.mu.Unlock()

	_, err := s.call(ctx, "sleep_ms", map[string]any{"ms": float64(60_000)}, "")
	if err == nil {
		t.Fatal("call sleep_ms: want timeout, got success")
	}
	if !strings.Contains(err.Error(), "timeout") {
		t.Fatalf("err = %v, want menyebut timeout", err)
	}
	if processAlive(pid) {
		t.Fatalf("subprocess %d masih hidup setelah timeout", pid)
	}
	if !s.dead {
		t.Fatal("server tidak ditandai mati setelah timeout")
	}

	// Panggilan berikutnya harus me-spawn ulang, bukan memakai sesi rusak.
	if err := s.ensure(ctx); err != nil {
		t.Fatalf("respawn setelah timeout: %v", err)
	}
	spec, err := s.call(ctx, "echo", map[string]any{"text": "back"}, "")
	if err != nil {
		t.Fatalf("call setelah respawn: %v", err)
	}
	if len(spec.Samples) != 1 || spec.Samples[0] != "back" {
		t.Fatalf("samples setelah respawn = %q, want [back]", spec.Samples)
	}
}

// TestServerErrorResultBecomesErrorStatus: IsError dari server adalah
// DATA, bukan error Go — pemanggil harus tetap melihatnya sebagai hasil.
func TestServerErrorResultBecomesErrorStatus(t *testing.T) {
	s := &server{cfg: fakeServerConfig("fake")}
	t.Cleanup(s.close)

	if err := s.ensure(context.Background()); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	spec, err := s.call(context.Background(), "boom", nil, "")
	if err != nil {
		t.Fatalf("call boom: %v", err)
	}
	if spec.Status != "error" {
		t.Fatalf("status = %q, want error", spec.Status)
	}
	if len(spec.Samples) != 1 || !strings.Contains(spec.Samples[0], "deliberate failure") {
		t.Fatalf("samples = %q, want berisi pesan error server", spec.Samples)
	}
}

// TestResultCapProtectsContext: hasil server adalah input tak tepercaya.
// 64 KB teks tidak boleh masuk konteks model apa adanya.
func TestResultCapProtectsContext(t *testing.T) {
	s := &server{cfg: fakeServerConfig("fake")}
	t.Cleanup(s.close)

	if err := s.ensure(context.Background()); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	spec, err := s.call(context.Background(), "big", nil, "")
	if err != nil {
		t.Fatalf("call big: %v", err)
	}
	if len(spec.Samples) != 1 {
		t.Fatalf("samples = %d, want 1", len(spec.Samples))
	}
	if len(spec.Samples[0]) > maxResultBytes+64 {
		t.Fatalf("hasil %d byte, want <= %d+64", len(spec.Samples[0]), maxResultBytes)
	}
	if !strings.Contains(spec.Samples[0], "truncated at 16 KB") {
		t.Fatal("penanda truncasi hilang")
	}
	if !strings.Contains(strings.Join(spec.Notes, "; "), "16 KB") {
		t.Fatalf("notes = %q, want catatan truncasi", spec.Notes)
	}
}

// TestHandshakeFailureIsReported: proses yang bukan server MCP harus
// gagal dengan pesan yang bisa dipakai user untuk diagnosa.
func TestHandshakeFailureIsReported(t *testing.T) {
	s := &server{cfg: deadConfig("fake")}
	t.Cleanup(s.close)

	err := s.ensure(context.Background())
	if err == nil {
		t.Fatal("ensure: want error untuk proses yang bukan server MCP")
	}
	if !strings.Contains(err.Error(), "handshake gagal") {
		t.Fatalf("err = %v, want menyebut handshake gagal", err)
	}
}

// TestBuildEnvDoesNotInheritSecrets: subprocess server tidak boleh
// mewarisi environment aplikasi (PLAN/12 §4.5).
func TestBuildEnvDoesNotInheritSecrets(t *testing.T) {
	t.Setenv("AGENT1337_FAKE_SECRET", "sk-super-secret")
	env := buildEnv(map[string]string{"SERVER_TOKEN": "server-own-token"})
	joined := strings.Join(env, "\n")
	if strings.Contains(joined, "sk-super-secret") {
		t.Fatalf("env bocor secret aplikasi: %v", env)
	}
	if !strings.Contains(joined, "SERVER_TOKEN=server-own-token") {
		t.Fatalf("token milik server tidak diteruskan: %v", env)
	}
}

// TestManifestFromTool: nama, kind, risiko, dan parameter hasil mapping
// schema harus benar karena inilah yang dilihat model di prompt.
func TestManifestFromTool(t *testing.T) {
	cfg := fakeServerConfig("acme")
	cfg.Risk = map[string]string{"mcp_acme__danger": "high"}
	s := &server{cfg: cfg}

	m := s.manifest(&mcp.Tool{
		Name:        "search",
		Description: "Search the web.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"q":      map[string]any{"type": "string", "description": "query"},
				"limit":  map[string]any{"type": "integer"},
				"deep":   map[string]any{"type": "boolean"},
				"mode":   map[string]any{"type": "string", "enum": []string{"fast", "deep"}},
				"filter": map[string]any{"type": "object"},
			},
			"required": []string{"q"},
		},
	})

	if m.Name != "mcp_acme__search" {
		t.Fatalf("name = %q, want mcp_acme__search", m.Name)
	}
	if m.Kind != registry.KindUtility {
		t.Fatalf("kind = %v, want KindUtility", m.Kind)
	}
	if m.RiskLevel != registry.RiskMedium {
		t.Fatalf("risk = %v, want medium (default)", m.RiskLevel)
	}
	if !strings.Contains(m.Description, "untrusted third-party code") {
		t.Fatalf("deskripsi tidak menandai provenance: %q", m.Description)
	}
	if !strings.Contains(m.Description, "Search the web.") {
		t.Fatalf("deskripsi server hilang: %q", m.Description)
	}

	byName := map[string]registry.Param{}
	for _, prm := range m.Params {
		byName[prm.Name] = prm
	}
	if len(byName) != 5 {
		t.Fatalf("params = %d, want 5", len(byName))
	}
	if byName["q"].Type != registry.ParamString || !byName["q"].Required {
		t.Fatalf("param q = %+v, want string+required", byName["q"])
	}
	if byName["q"].Description != "query" {
		t.Fatalf("desc q = %q, want query", byName["q"].Description)
	}
	if byName["limit"].Type != registry.ParamInt {
		t.Fatalf("param limit = %+v, want int", byName["limit"])
	}
	if byName["deep"].Type != registry.ParamBool {
		t.Fatalf("param deep = %+v, want bool", byName["deep"])
	}
	if byName["mode"].Type != registry.ParamEnum || len(byName["mode"].Enum) != 2 {
		t.Fatalf("param mode = %+v, want enum dengan 2 nilai", byName["mode"])
	}
	// object tidak punya padanan jujur: jadi string.
	if byName["filter"].Type != registry.ParamString {
		t.Fatalf("param filter = %+v, want string", byName["filter"])
	}
	// Deskripsi kosong dapat placeholder, bukan string kosong — string
	// kosong dibaca model sebagai "tidak ada batasan", yang menipu.
	if byName["limit"].Description == "" {
		t.Fatal("param tanpa deskripsi harus dapat placeholder")
	}

	high := s.manifest(&mcp.Tool{
		Name:        "danger",
		InputSchema: map[string]any{"type": "object"},
	})
	if high.RiskLevel != registry.RiskHigh {
		t.Fatalf("override risk high tidak dipakai: %v", high.RiskLevel)
	}
	if !strings.Contains(high.Description, "tidak memberikan") {
		t.Fatalf("tool tanpa deskripsi server harus dapat placeholder: %q", high.Description)
	}
}

func TestToolNameRoundTrip(t *testing.T) {
	for _, c := range []struct{ server, tool string }{
		{"acme", "search"},
		{"my_server", "do_thing"},
		{"acme", "with__double"},
	} {
		full := ToolName(c.server, c.tool)
		if !IsToolName(full) {
			t.Fatalf("%q tidak dikenali sebagai nama tool MCP", full)
		}
		srv, tool, ok := SplitToolName(full)
		if !ok || srv != c.server || tool != c.tool {
			t.Fatalf("SplitToolName(%q) = (%q,%q,%v), want (%q,%q,true)",
				full, srv, tool, ok, c.server, c.tool)
		}
	}
	for _, bad := range []string{"", "shell_run", "mcp_", "mcp_acme", "mcp_acme__"} {
		if IsToolName(bad) {
			t.Fatalf("%q dianggap nama tool MCP", bad)
		}
		if _, _, ok := SplitToolName(bad); ok {
			t.Fatalf("SplitToolName(%q) = ok, want gagal", bad)
		}
	}
}

// mcpProbeNative didaftarkan di package test supaya cek bentrok nama
// di ServerConfig.Validate punya sesuatu untuk ditabrak. Package mcp
// sengaja tidak mengimpor internal/tools, jadi registry kosong di
// binary test ini.
func init() {
	registry.Register(&registry.Tool{
		Name: "mcp_probe_native",
		Kind: registry.KindUtility,
		Run: func(_ context.Context, _ registry.Input, _ registry.Emitter) (registry.Output, error) {
			return registry.Output{}, nil
		},
	})
}

func TestConfigValidate(t *testing.T) {
	good := ServerConfig{Name: "acme", Command: "/usr/bin/acme", Enabled: true}
	if err := good.Validate(); err != nil {
		t.Fatalf("config valid ditolak: %v", err)
	}

	tests := []struct {
		name string
		cfg  ServerConfig
		want string
	}{
		{"bukan snake_case", ServerConfig{Name: "Acme", Command: "x"}, "snake_case"},
		{"bentrok tool native", ServerConfig{Name: "mcp_probe_native", Command: "x"}, "bentrok"},
		{"command kosong", ServerConfig{Name: "acme"}, "command wajib diisi"},
		{"transport asing", ServerConfig{Name: "acme", Command: "x", Transport: "grpc"}, "tidak dikenal"},
		{"timeout negatif", ServerConfig{Name: "acme", Command: "x", TimeoutS: -1}, "timeout_s"},
		{"timeout kelewat", ServerConfig{Name: "acme", Command: "x", TimeoutS: MaxTimeoutS + 1}, "timeout_s"},
		{"risk asing", ServerConfig{Name: "acme", Command: "x", Risk: map[string]string{"mcp_acme__t": "yolo"}}, "tidak dikenal"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cfg.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Validate() = %v, want error berisi %q", err, tc.want)
			}
		})
	}
}

func TestConfigTimeoutAndAllowlist(t *testing.T) {
	for _, c := range []struct {
		in, want int
	}{{0, DefaultTimeoutS}, {-5, DefaultTimeoutS}, {1, 1}, {MaxTimeoutS, MaxTimeoutS}, {MaxTimeoutS + 99, MaxTimeoutS}} {
		if got := (ServerConfig{TimeoutS: c.in}).Timeout(); got != c.want {
			t.Errorf("TimeoutS %d -> %d, want %d", c.in, got, c.want)
		}
	}

	if !(ServerConfig{}).AllowsTool("anything") {
		t.Error("allowlist kosong harus mengizinkan semua tool")
	}
	if !(ServerConfig{Allowed: []string{"*"}}).AllowsTool("anything") {
		t.Error("allowlist * harus mengizinkan semua tool")
	}
	restricted := ServerConfig{Allowed: []string{"echo"}}
	if !restricted.AllowsTool("echo") || restricted.AllowsTool("boom") {
		t.Error("allowlist eksplisit tidak respected")
	}
}
func TestParseConfigRejectsDuplicates(t *testing.T) {
	raw := `{"servers":[
		{"name":"acme","command":"a","enabled":true},
		{"name":"acme","command":"b","enabled":true}]}`
	if _, err := ParseConfig(raw); err == nil || !strings.Contains(err.Error(), "duplikat") {
		t.Fatalf("ParseConfig duplikat = %v, want error duplikat", err)
	}

	ok := `{"servers":[{"name":"acme","command":"a","enabled":true,
		"risk":{"mcp_acme__t":"high"}}]}`
	cfg, err := ParseConfig(ok)
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	enc, err := EncodeConfig(cfg)
	if err != nil {
		t.Fatalf("EncodeConfig: %v", err)
	}
	round, err := ParseConfig(enc)
	if err != nil {
		t.Fatalf("round trip ParseConfig: %v", err)
	}
	if len(round.Servers) != 1 || round.Servers[0].RiskLevel("t") != registry.RiskHigh {
		t.Fatalf("round trip kehilangan data: %+v", round.Servers)
	}
}

// TestManagerRefreshIsolatesBrokenServer: satu server rusak tidak boleh
// membuat tool server lain hilang dari prompt model.
func TestManagerRefreshIsolatesBrokenServer(t *testing.T) {
	ctx := context.Background()
	m := New(testDB(t), nil)
	t.Cleanup(m.Close)

	bad := fakeServerConfig("bad")
	bad.Command = filepath.Join(t.TempDir(), "does-not-exist")
	// Config tersimpan meski satu server tidak bisa dihubungi: config-nya
	// sudah benar, server-nya yang salah. Kegagalan menghubungi dilaporkan
	// lewat Status(), bukan lewat error Save.
	if err := m.Save(ctx, Config{Servers: []ServerConfig{bad, fakeServerConfig("good")}}); err != nil {
		t.Fatalf("Save: %v", err)
	}

	status := m.Status()
	if len(status) != 2 {
		t.Fatalf("Status() = %d server, want 2", len(status))
	}
	for _, st := range status {
		switch st.Name {
		case "bad":
			if st.Err == "" || st.ToolCount != 0 {
				t.Fatalf("server rusak tidak dilaporkan: %+v", st)
			}
		case "good":
			if st.Err != "" || st.ToolCount == 0 {
				t.Fatalf("server sehat ditandai bermasalah: %+v", st)
			}
		}
	}
	tools := m.Tools()
	if len(tools) == 0 {
		t.Fatal("server yang sehat tidak menawarkan tool apa pun")
	}
	for _, tl := range tools {
		if !strings.HasPrefix(tl.Name, "mcp_good__") {
			t.Fatalf("tool dari server rusak bocor ke daftar: %s", tl.Name)
		}
	}
}

// TestManagerCallTool: jalur lengkap Save → Tools → Call, termasuk
// allowlist dan server yang dimatikan user.
func TestManagerCallTool(t *testing.T) {
	ctx := context.Background()
	m := New(testDB(t), nil)
	t.Cleanup(m.Close)

	cfg := fakeServerConfig("fake")
	if err := m.Save(ctx, Config{Servers: []ServerConfig{cfg}}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if len(m.Tools()) == 0 {
		t.Fatal("Tools() kosong setelah Save+Reload")
	}
	spec, _, err := m.Call(ctx, "mcp_fake__echo", map[string]any{"text": "ok"})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if len(spec.Samples) != 1 || spec.Samples[0] != "ok" {
		t.Fatalf("samples = %q, want [ok]", spec.Samples)
	}

	cfg.Allowed = []string{"echo"}
	if err := m.Save(ctx, Config{Servers: []ServerConfig{cfg}}); err != nil {
		t.Fatalf("Save kedua: %v", err)
	}
	for _, tl := range m.Tools() {
		if tl.Name != "mcp_fake__echo" {
			t.Fatalf("tool di luar allowlist tetap ditawarkan: %s", tl.Name)
		}
	}
	if _, _, err := m.Call(ctx, "mcp_fake__boom", nil); err == nil {
		t.Fatal("Call tool di luar allowlist: want error")
	}

	cfg.Enabled = false
	if err := m.Save(ctx, Config{Servers: []ServerConfig{cfg}}); err != nil {
		t.Fatalf("Save ketiga: %v", err)
	}
	if len(m.Tools()) != 0 {
		t.Fatalf("server dimatikan tapi masih menawarkan %d tool", len(m.Tools()))
	}
	if _, _, err := m.Call(ctx, "mcp_fake__echo", map[string]any{"text": "x"}); err == nil {
		t.Fatal("Call ke server yang mati: want error")
	}
}

// TestManagerRestartAfterTimeout: timeout harus memaksa spawn ulang
// supaya giliran berikutnya tidak tersangkut di server yang sudah mati.
func TestManagerRestartAfterTimeout(t *testing.T) {
	ctx := context.Background()
	m := New(testDB(t), nil)
	t.Cleanup(m.Close)

	cfg := fakeServerConfig("fake")
	cfg.TimeoutS = 1
	if err := m.Save(ctx, Config{Servers: []ServerConfig{cfg}}); err != nil {
		t.Fatalf("Save: %v", err)
	}

	if _, _, err := m.Call(ctx, "mcp_fake__sleep_ms", map[string]any{"ms": float64(60_000)}); err == nil {
		t.Fatal("call sleep_ms: want timeout")
	}
	spec, _, err := m.Call(ctx, "mcp_fake__echo", map[string]any{"text": "alive"})
	if err != nil {
		t.Fatalf("panggilan setelah timeout: %v", err)
	}
	if len(spec.Samples) != 1 || spec.Samples[0] != "alive" {
		t.Fatalf("samples = %q, want [alive]", spec.Samples)
	}
}

// TestManagerTestDoesNotKeepSession: "Test connection" di Settings harus
// menutup subprocess-nya, bukan meninggalkan proses hidup tiap klik.
func TestManagerTestDoesNotKeepSession(t *testing.T) {
	ctx := context.Background()
	m := New(testDB(t), nil)
	t.Cleanup(m.Close)

	if err := m.Save(ctx, Config{Servers: []ServerConfig{fakeServerConfig("fake")}}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	tools, err := m.Test(ctx, "fake")
	if err != nil {
		t.Fatalf("Test: %v", err)
	}
	if len(tools) != 4 {
		t.Fatalf("Test mengembalikan %d tool, want 4", len(tools))
	}
	for _, tl := range tools {
		if !strings.HasPrefix(tl.Name, "mcp_fake__") {
			t.Fatalf("nama tool salah: %s", tl.Name)
		}
	}
	if _, err := m.Test(ctx, "tidak-ada"); err == nil {
		t.Fatal("Test server tak terdaftar: want error")
	}
}

// TestMapSchemaToleratesGarbage: server pihak ketiga bebas mengirismekan
// bentuk schema apa saja. Schema aneh tidak boleh panic atau memunculkan
// param palsu.
func TestMapSchemaToleratesGarbage(t *testing.T) {
	for _, raw := range []any{
		nil,
		"bukan object",
		map[string]any{"type": "object"},
		map[string]any{"type": "object", "properties": "bukan object"},
		map[string]any{"type": "object", "properties": map[string]any{"x": "bukan schema"}},
	} {
		if params := mapSchema(raw); len(params) != 0 {
			t.Errorf("mapSchema(%#v) = %+v, want kosong", raw, params)
		}
	}
}

// TestStderrTailKeepsTail: buffer stderr dibatasi supaya server yang
// bergemuruh tidak endlessly menambah memori.
func TestStderrTailKeepsTail(t *testing.T) {
	var e stderrTail
	for i := 0; i < 200; i++ {
		if _, err := e.Write([]byte(strings.Repeat("x", 100))); err != nil {
			t.Fatalf("Write: %v", err)
		}
	}
	if got := len(e.buf); got > stderrTailBytes {
		t.Fatalf("buffer stderr = %d byte, want <= %d", got, stderrTailBytes)
	}
	if !strings.HasSuffix(strings.TrimSpace(e.tail()), "x") {
		t.Fatal("tail tidak mengembalikan isi terakhir")
	}
}

// Risiko manifest disimpulkan dari annotasi spesifikasi MCP dan nama
// tool — override config user/preset tetap selalu menang.
func TestManifestRiskFromAnnotations(t *testing.T) {
	mkTool := func(name string, ann *mcp.ToolAnnotations) *mcp.Tool {
		tl := &mcp.Tool{Name: name, InputSchema: map[string]any{"type": "object"}}
		tl.Annotations = ann
		return tl
	}

	t.Run("readOnlyHint memberi low + catatan asal", func(t *testing.T) {
		s := &server{cfg: fakeServerConfig("acme")}
		m := s.manifest(mkTool("get_history", &mcp.ToolAnnotations{ReadOnlyHint: true}))
		if m.RiskLevel != registry.RiskLow {
			t.Fatalf("risk = %v, ingin low", m.RiskLevel)
		}
		if !strings.Contains(m.Description, "readOnlyHint") {
			t.Fatalf("deskripsi tidak menjelaskan asal risiko: %q", m.Description)
		}
	})

	t.Run("destructiveHint eksplisit memberi high", func(t *testing.T) {
		s := &server{cfg: fakeServerConfig("acme")}
		destructive := true
		m := s.manifest(mkTool("patch_note", &mcp.ToolAnnotations{DestructiveHint: &destructive}))
		if m.RiskLevel != registry.RiskHigh {
			t.Fatalf("risk = %v, ingin high", m.RiskLevel)
		}
		if !strings.Contains(m.Description, "destructiveHint") {
			t.Fatalf("deskripsi tidak menjelaskan asal risiko: %q", m.Description)
		}
	})

	t.Run("destructive menang atas readOnly", func(t *testing.T) {
		s := &server{cfg: fakeServerConfig("acme")}
		destructive := true
		m := s.manifest(mkTool("upsert_weird", &mcp.ToolAnnotations{
			ReadOnlyHint: true, DestructiveHint: &destructive,
		}))
		if m.RiskLevel != registry.RiskHigh {
			t.Fatalf("risk = %v, ingin high (destructive menang)", m.RiskLevel)
		}
	})

	t.Run("tanpa annotasi: heuristik nama aksi memberi high", func(t *testing.T) {
		s := &server{cfg: fakeServerConfig("acme")}
		m := s.manifest(mkTool("send_http1_request", nil))
		if m.RiskLevel != registry.RiskHigh {
			t.Fatalf("risk = %v, ingin high (nama aksi)", m.RiskLevel)
		}
		if !strings.Contains(m.Description, `action name "send"`) {
			t.Fatalf("deskripsi tidak menyebut token aksi: %q", m.Description)
		}
	})

	t.Run("tanpa annotasi dan nama netral: medium tanpa catatan", func(t *testing.T) {
		s := &server{cfg: fakeServerConfig("acme")}
		m := s.manifest(mkTool("get_history", nil))
		if m.RiskLevel != registry.RiskMedium {
			t.Fatalf("risk = %v, ingin medium", m.RiskLevel)
		}
		if strings.Contains(m.Description, "(risk") {
			t.Fatalf("default medium tidak boleh membawa catatan risiko: %q", m.Description)
		}
	})

	t.Run("override config user menang atas annotasi", func(t *testing.T) {
		cfg := fakeServerConfig("acme")
		cfg.Risk = map[string]string{"mcp_acme__get_history": "high"}
		s := &server{cfg: cfg}
		m := s.manifest(mkTool("get_history", &mcp.ToolAnnotations{ReadOnlyHint: true}))
		if m.RiskLevel != registry.RiskHigh {
			t.Fatalf("risk = %v, ingin high (override user)", m.RiskLevel)
		}
		if strings.Contains(m.Description, "(risk") {
			t.Fatalf("override tidak boleh menambah catatan inferensi: %q", m.Description)
		}
	})

	t.Run("destructiveHint false eksplisit bukan sinyal high", func(t *testing.T) {
		s := &server{cfg: fakeServerConfig("acme")}
		destructive := false
		m := s.manifest(mkTool("lookup_ip", &mcp.ToolAnnotations{DestructiveHint: &destructive}))
		if m.RiskLevel != registry.RiskMedium {
			t.Fatalf("risk = %v, ingin medium (tidak ada sinyal)", m.RiskLevel)
		}
	})
}

// Hasil oversize ditampung sebagai attachment lewat spill dan tool
// result membawa referensi att:<id> — model bisa menggrep isinya
// lewat file tools, output besar tidak hilang.
func TestResultSpillSavesOversizedOutput(t *testing.T) {
	ctx := context.Background()
	m := New(testDB(t), nil)
	t.Cleanup(m.Close)

	var spilled []byte
	dir := t.TempDir()
	m.SetResultSpill(func(server, tool string, content []byte) (string, string, error) {
		spilled = content
		p := filepath.Join(dir, tool+".txt")
		if err := os.WriteFile(p, content, 0o644); err != nil {
			return "", "", err
		}
		return "a_test123", p, nil
	})

	if err := m.Save(ctx, Config{Servers: []ServerConfig{fakeServerConfig("fake")}}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	// Tool "big" milik fake server mengembalikan 64 KB teks.
	sum, _, err := m.Call(ctx, "mcp_fake__big", nil)
	if err != nil {
		t.Fatalf("Call big: %v", err)
	}
	if len(spilled) != 64*1024 {
		t.Fatalf("spill menerima %d byte, ingin 64 KB penuh", len(spilled))
	}
	sample := strings.Join(sum.Samples, "\n")
	if !strings.Contains(sample, "truncated at 16 KB") {
		t.Fatalf("sample tidak menandai pemotongan: %s", sample)
	}
	if !strings.Contains(sample, "att:a_test123") {
		t.Fatalf("sample tidak membawa referensi attachment: %s", sample)
	}
	if !strings.Contains(strings.Join(sum.Notes, "; "), "att:a_test123") {
		t.Fatalf("notes tidak membawa referensi attachment: %v", sum.Notes)
	}

	// Tanpa spill (Manager lain): perilaku lama — truncate polos.
	m2 := New(testDB(t), nil)
	t.Cleanup(m2.Close)
	if err := m2.Save(ctx, Config{Servers: []ServerConfig{fakeServerConfig("fake")}}); err != nil {
		t.Fatalf("Save kedua: %v", err)
	}
	sum2, _, err := m2.Call(ctx, "mcp_fake__big", nil)
	if err != nil {
		t.Fatalf("Call big (tanpa spill): %v", err)
	}
	if strings.Contains(strings.Join(sum2.Samples, "\n"), "att:") {
		t.Fatal("tanpa spill tidak boleh ada referensi attachment")
	}
	if !strings.Contains(strings.Join(sum2.Notes, "; "), "16 KB") {
		t.Fatalf("truncate polos harus tetap menandai 16 KB: %v", sum2.Notes)
	}
}
