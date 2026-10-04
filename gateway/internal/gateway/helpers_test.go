package gateway

// Helper test: HTTP kecil, logger diam, katalog wajib.

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func writeFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o644)
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func postJSON(t *testing.T, url, bearer, body string) *http.Response {
	t.Helper()
	var req *http.Request
	if body == "" {
		req, _ = http.NewRequest(http.MethodPost, url, nil)
	} else {
		req, _ = http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	return res
}

func getJSON(t *testing.T, url, bearer string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("Authorization", "Bearer "+bearer)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	return res
}

func readAll(t *testing.T, res *http.Response) string {
	t.Helper()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(raw)
}

func mustCatalog(t *testing.T) *ModelCatalog {
	t.Helper()
	path := filepath2(t.TempDir(), "models.json")
	if err := writeFile(path, `[
		{"id":"m-default","upstream_id":"up-default","credits_per_1k_in":0.01,"credits_per_1k_out":0.03},
		{"id":"m-cheap","upstream_id":"up-cheap","credits_per_1k_in":0.001,"credits_per_1k_out":0.001}
	]`); err != nil {
		t.Fatalf("models: %v", err)
	}
	c, err := LoadModels(path)
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	return c
}

func filepath2(dir, name string) string {
	return dir + "/" + name
}

var _ = context.Background
var _ = httptest.NewServer
