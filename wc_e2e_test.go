package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// findChromiumForTest: cek cepat ketersediaan Chromium untuk skip di CI
// tanpa browser. Logika deteksi produksi ada di internal/tools.
func findChromiumForTest() (string, error) {
	if p := os.Getenv("AGENT1337_CHROMIUM"); p != "" {
		return p, nil
	}
	if _, err := os.Stat("/usr/bin/google-chrome"); err == nil {
		return "/usr/bin/google-chrome", nil
	}
	home, _ := os.UserHomeDir()
	matches, _ := filepath.Glob(filepath.Join(home, ".cache/ms-playwright/*/chrome-linux64/chrome"))
	if len(matches) > 0 {
		return matches[0], nil
	}
	return "", fmt.Errorf("tidak ada Chromium")
}

// TestE2EWebCrawl menjalankan web_crawl lewat jalur produksi penuh
// (bridge → gateway scope → taskmgr → Chromium), memastikan artifact
// report + PNG muncul di tabel artifacts.
func TestE2EWebCrawl(t *testing.T) {
	if _, err := findChromiumForTest(); err != nil {
		t.Skipf("Chromium tidak tersedia: %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><head><title>WC Home</title></head><body><a href="/x">x</a></body></html>`)
	}))
	defer srv.Close()

	app, db, _, _ := newE2EApp(t)
	if _, err := app.ScopeSave([]string{"127.0.0.0/8"}); err != nil {
		t.Fatal(err)
	}
	res := app.DevRunTool("web_crawl", map[string]any{
		"targets": srv.URL + "/", "max_pages": 3, "screenshot": true, "timeout_ms": 15000,
	})
	if res.Status != "ok" {
		t.Fatalf("web_crawl rejected: %+v", res)
	}
	waitTerminal(t, db, res.TaskID)

	arts, _ := app.TaskArtifacts(res.TaskID)
	names := ""
	for _, a := range arts {
		names += a.Name + " "
	}
	t.Logf("artifacts: %s", names)
	if len(arts) < 3 {
		t.Fatalf("artifacts kurang: %v", names)
	}
}
