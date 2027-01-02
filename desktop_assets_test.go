//go:build production

package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProductionDesktopServesEmbeddedIndexWithCSP(t *testing.T) {
	t.Setenv("FRONTEND_DEVSERVER_URL", "http://127.0.0.1:1")
	want, err := assets.ReadFile("frontend/dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	opts := desktopAssets()
	r := httptest.NewRecorder()
	opts.Middleware(opts.Handler).ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/", nil))
	if r.Code != http.StatusOK || !bytes.Equal(r.Body.Bytes(), want) {
		t.Fatalf("expected embedded index, status=%d bytes=%d", r.Code, r.Body.Len())
	}
	policy := r.Header().Get("Content-Security-Policy")
	directives := make(map[string]bool)
	for _, rule := range strings.Split(policy, ";") {
		directives[strings.TrimSpace(rule)] = true
	}
	for _, rule := range []string{"default-src 'self'", "script-src 'self'", "connect-src 'self'", "object-src 'none'", "frame-ancestors 'none'", "frame-src 'none'", "form-action 'none'", "base-uri 'none'"} {
		if !directives[rule] {
			t.Errorf("missing or relaxed directive %q in %q", rule, policy)
		}
	}
	if r.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("missing nosniff header")
	}
}
