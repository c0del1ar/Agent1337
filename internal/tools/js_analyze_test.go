package tools

// Tes js_analyze (issue #26): endpoint/host/sourcemap diekstrak dari
// bundle fixture, secret terdeteksi lewat korpus credential_exposed
// dan disamarkan default, mode URL melakukan TEPAT SATU GET.

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"agent1337/internal/registry"
)

const jsFixture = `
var config = { api: "/api/v2/users", admin: "/admin/export/logs" };
fetch("/internal/graphql", {method:"POST"});
loadScript("/static/app.js");
var CDN = "https://cdn.assets.example.net/lib.js";
var B = "https://backend.internal.acme.corp:8443";
// # sourceMappingURL=app.min.js.map
var AWS_KEY = "AKIAIOSFODNN7EXAMPLE";
`

func jsRows(t *testing.T, params map[string]any) []registry.Row {
	t.Helper()
	var rows []registry.Row
	out, err := JSAnalyze().Run(context.Background(), registry.Input{
		Params: params,
	}, rowCollector{&rows})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	_ = out
	return rows
}

func jsHas(rows []registry.Row, state, contains string) bool {
	for _, r := range rows {
		if r.State == state && strings.Contains(r.Detail, contains) {
			return true
		}
	}
	return false
}

func TestJSAnalyzeFileMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.js")
	if err := os.WriteFile(path, []byte(jsFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	rows := jsRows(t, map[string]any{"file": path})

	for _, want := range []struct{ state, val string }{
		{"endpoint", "/api/v2/users"},
		{"endpoint", "/admin/export/logs"},
		{"endpoint", "/internal/graphql"},
		{"host", "backend.internal.acme.corp"},
		{"sourcemap", "app.min.js.map"},
	} {
		if !jsHas(rows, want.state, want.val) {
			t.Errorf("%s %q hilang; rows: %v", want.state, want.val, rows)
		}
	}
	// Aset statis dibuang.
	if jsHas(rows, "endpoint", "/static/app.js") {
		t.Error("aset statis .js tidak boleh jadi endpoint")
	}
	// Secret: provider terlihat, nilai penuh TIDAK (masked default).
	if !jsHas(rows, "secret", "AKIA") && !jsHas(rows, "secret", "AWS") {
		t.Errorf("secret AWS hilang; rows: %v", rows)
	}
	for _, r := range rows {
		if r.State == "secret" && strings.Contains(r.Detail, "AKIAIOSFODNN7EXAMPLE") {
			t.Error("secret penuh bocor ke row — harus masked default")
		}
	}
}

func TestJSAnalyzeURLModeSingleGET(t *testing.T) {
	var gets int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt64(&gets, 1)
		if r.Method != http.MethodGet {
			t.Errorf("metode %s — harus GET tunggal", r.Method)
		}
		fmt.Fprint(w, jsFixture)
	}))
	defer srv.Close()
	rows := jsRows(t, map[string]any{"urls": []string{srv.URL + "/app.js"}, "timeout_ms": int64(3000)})
	if gets != 1 {
		t.Errorf("GET = %d, harus tepat 1 per URL", gets)
	}
	if !jsHas(rows, "endpoint", "/api/v2/users") {
		t.Errorf("endpoint hilang di mode URL; rows: %v", rows)
	}
}

func TestJSAnalyzeRequiresSource(t *testing.T) {
	if _, err := JSAnalyze().Run(context.Background(), registry.Input{Params: map[string]any{}}, rowCollector{nil}); err == nil {
		t.Error("tanpa urls/file harus error")
	}
}
