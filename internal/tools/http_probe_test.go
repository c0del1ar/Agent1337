package tools

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"agent1337/internal/registry"
)

func TestHTTPProbeFrameworkFingerprint(t *testing.T) {
	// Server WordPress-ish: body memuat wp-content/.
	wp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", "nginx")
		fmt.Fprint(w, "<html><head><title>My Blog</title></head><body><div id=wp-content></div><script src='/wp-content/themes/x.js'></script></body></html>")
	}))
	defer wp.Close()
	// Server Laravel-ish: cookie XSRF-TOKEN + laravel_session.
	laravel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "XSRF-TOKEN", Value: "x"})
		http.SetCookie(w, &http.Cookie{Name: "laravel_session", Value: "y"})
		fmt.Fprint(w, "<html><title>App</title></html>")
	}))
	defer laravel.Close()

	wpPort := wp.Listener.Addr().(*net.TCPAddr).Port
	laPort := laravel.Listener.Addr().(*net.TCPAddr).Port

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := HTTPProbe().Run(context.Background(), registry.Input{
		TaskID: "t_http",
		Params: map[string]any{
			"targets":    []string{"127.0.0.1"},
			"ports":      fmt.Sprintf("%d,%d", wpPort, laPort),
			"timeout_ms": int64(2000),
		},
		Workdir: workdir,
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	// 4 probe (1 host x 2 port): 2 responded, 2 refused.
	if out.Summary.Counters["responded"] != 2 {
		t.Fatalf("responded = %d, counters=%v", out.Summary.Counters["responded"], out.Summary.Counters)
	}
	if out.Summary.Counters["fw_wordpress"] != 1 || out.Summary.Counters["fw_laravel"] != 1 {
		t.Fatalf("framework counters = %v", out.Summary.Counters)
	}

	if _, err := os.Stat(filepath.Join(workdir, "http-report.txt")); err != nil {
		t.Fatalf("http-report.txt: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workdir, "http-report.jsonl")); err != nil {
		t.Fatalf("http-report.jsonl: %v", err)
	}
}
