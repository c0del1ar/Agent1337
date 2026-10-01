package gateway

import (
	"context"
	"strings"
	"sync"
	"testing"

	"agent1337/internal/registry"
)

var urlToolOnce sync.Once

// urlTool tool dummy dengan satu param url.
func urlTool() *registry.Tool {
	urlToolOnce.Do(func() {
		registry.Register(&registry.Tool{
			Name: "url_probe_test", Version: "0.1.0", Kind: registry.KindScanner,
			MaxTargets: 16,
			Params: []registry.Param{
				{Name: "targets", Type: registry.ParamURL, Required: true},
			},
			Run: func(context.Context, registry.Input, registry.Emitter) (registry.Output, error) {
				return registry.Output{}, nil
			},
		})
	})
	t, _ := registry.Get("url_probe_test")
	return t
}

func TestFinalizeURLsSchemeAndHost(t *testing.T) {
	g := newTestGateway(t)
	g.SetContext(ContextProvider{ScopeList: func() []string { return []string{"127.0.0.0/8"} }})
	tool := urlTool()

	// Scheme tidak diizinkan → ditolak sebelum scope.
	for _, bad := range []string{"file:///etc/passwd", "ftp://127.0.0.1/x", "gopher://127.0.0.1/", "javascript:alert(1)"} {
		clean := map[string]any{"targets": bad}
		if err := g.finalizeTargets(context.Background(), tool, clean); err == nil {
			t.Fatalf("%q harus ditolak", bad)
		}
	}
	// URL tanpa host.
	clean := map[string]any{"targets": "http:///path"}
	if err := g.finalizeTargets(context.Background(), tool, clean); err == nil {
		t.Fatal("URL tanpa host harus ditolak")
	}
}

func TestFinalizeURLsScopeEnforced(t *testing.T) {
	g := newTestGateway(t)
	g.SetContext(ContextProvider{ScopeList: func() []string { return []string{"10.10.0.0/24"} }})
	tool := urlTool()

	// Host di luar scope → ditolak.
	clean := map[string]any{"targets": "http://8.8.8.8/admin"}
	if err := g.finalizeTargets(context.Background(), tool, clean); err == nil ||
		!strings.Contains(err.Error(), "scope") {
		t.Fatalf("URL luar scope harus ditolak dengan alasan scope: %v", err)
	}

	// Host di dalam scope → lolos dan hasil final berupa []string.
	clean = map[string]any{"targets": "http://10.10.0.5:8080/a, https://10.10.0.6/b"}
	if err := g.finalizeTargets(context.Background(), tool, clean); err != nil {
		t.Fatalf("URL in-scope: %v", err)
	}
	urls, ok := clean["targets"].([]string)
	if !ok || len(urls) != 2 {
		t.Fatalf("hasil = %#v", clean["targets"])
	}

	// Campuran dalam+luar → ditolak seluruhnya (all-or-nothing).
	clean = map[string]any{"targets": "http://10.10.0.5/a, http://1.1.1.1/b"}
	if err := g.finalizeTargets(context.Background(), tool, clean); err == nil {
		t.Fatal("campuran harus ditolak")
	}
}

// TestURLParamNotBypassed memastikan celah lama (param string lolos scope)
// tidak berlaku untuk ParamURL di alur Execute penuh.
func TestURLParamNotBypassed(t *testing.T) {
	g := newTestGateway(t) // scope kosong
	tool := urlTool()
	_ = tool
	res := g.Execute(context.Background(), "url_probe_test", map[string]any{
		"targets": "http://169.254.169.254/latest/meta-data/",
	}, "", nil)
	if res.Status != "rejected" || !strings.Contains(res.Error, "scope") {
		t.Fatalf("metadata endpoint harus ditolak: %+v", res)
	}
}
