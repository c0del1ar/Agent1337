package mcp

// Smoke test MELAWAN server MCP referensi ASLI (PLAN/12 "not yet
// verified"). Opt-in via AGENT1337_MCP_SMOKE=1 karena test ini
// mengunduh paket npm @modelcontextprotocol/server-everything dan
// men-spawn node — jalur jaringan yang tidak boleh ikut `go test ./...`
// biasa maupun CI. Jalankan manual:
//
//	AGENT1337_MCP_SMOKE=1 go test -run TestRealReferenceServerSmoke -v ./internal/mcp/
//
// "everything" adalah server referensi resmi SDK TypeScript MCP: stdio
// JSON-RPC, initialize → tools/list → tools/call — jalur yang sama
// persis dengan produksi, dan di sinilah perbedaan detail protokol
// antar-implementasi biasanya baru kelihatan.

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const (
	smokeServerName  = "everything"
	smokeEchoTool    = "mcp_everything__echo"
	smokeTinyImgTool = "mcp_everything__get-tiny-image"
)

func TestRealReferenceServerSmoke(t *testing.T) {
	if os.Getenv("AGENT1337_MCP_SMOKE") != "1" {
		t.Skip("opt-in: set AGENT1337_MCP_SMOKE=1 (mengunduh paket npm & men-spawn node)")
	}
	npx, err := exec.LookPath("npx")
	if err != nil {
		t.Skip("npx tidak ada di PATH")
	}

	m := New(testDB(t), nil)
	t.Cleanup(m.Close)

	cfg := Config{Servers: []ServerConfig{{
		Name:     smokeServerName,
		Command:  npx,
		Args:     []string{"-y", "@modelcontextprotocol/server-everything@latest"},
		Enabled:  true,
		TimeoutS: 120, // unduhan npm pertama bisa lambat
	}}}
	if err := m.Save(context.Background(), cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Waktu aktif mencakup unduhan npm saat pemanggilan pertama.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := m.Refresh(ctx); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if st := m.Status(); len(st) > 0 && st[0].Err != "" {
		t.Fatalf("server referensi gagal connect: %s", st[0].Err)
	}

	// 1. tools/list: manifest harus terisi dan mengandung tool yang
	// dikenal dari server referensi.
	tools := m.Tools()
	if len(tools) == 0 {
		t.Fatal("tools/list kosong dari server referensi")
	}
	var names []string
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	for _, want := range []string{smokeEchoTool, smokeTinyImgTool} {
		found := false
		for _, n := range names {
			if n == want {
				found = true
			}
		}
		if !found {
			t.Errorf("tool %q tidak ada di manifest; yang ada: %v", want, names)
		}
	}

	// 2. tools/call echo: teks yang dikirim harus kembali utuh di Samples.
	echo := map[string]any{"message": "hello smoke"}
	sum, _, err := m.Call(ctx, smokeEchoTool, echo)
	if err != nil {
		t.Fatalf("Call(echo): %v", err)
	}
	if sum == nil || sum.Status != "ok" || len(sum.Samples) == 0 {
		t.Fatalf("Call(echo) = %+v, ingin ok dengan samples", sum)
	}
	if !strings.Contains(strings.Join(sum.Samples, "\n"), "hello smoke") {
		t.Errorf("echo tidak mengembalikan pesan: %v", sum.Samples)
	}

	// 3. tools/call get-tiny-image: jalur ImageContent — summarise
	// menggantinya dengan placeholder, bukan base64 di konteks model.
	sum, _, err = m.Call(ctx, smokeTinyImgTool, map[string]any{})
	if err != nil {
		t.Fatalf("Call(get-tiny-image): %v", err)
	}
	if sum == nil || sum.Status != "ok" {
		t.Fatalf("Call(get-tiny-image) = %+v, ingin ok", sum)
	}
	if !strings.Contains(strings.Join(sum.Samples, "\n"), "[image image/") {
		t.Errorf("content gambar tidak dirender sebagai placeholder: %v", sum.Samples)
	}
}
