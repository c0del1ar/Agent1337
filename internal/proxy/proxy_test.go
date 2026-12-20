package proxy

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

type memRecorder struct {
	mu    sync.Mutex
	flows []Flow
}

func (m *memRecorder) RecordFlow(_ context.Context, f Flow) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.flows = append(m.flows, f)
	return nil
}

func (m *memRecorder) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.flows)
}

func TestCAReuseAndLeaf(t *testing.T) {
	dir := t.TempDir()
	ca, err := LoadOrCreateCA(dir)
	if err != nil {
		t.Fatalf("LoadOrCreateCA: %v", err)
	}
	again, err := LoadOrCreateCA(dir)
	if err != nil {
		t.Fatalf("reload CA: %v", err)
	}
	if !ca.Cert.Equal(again.Cert) {
		t.Error("CA harus stabil setelah reload")
	}
	leaf, err := ca.LeafFor("example.com:443")
	if err != nil {
		t.Fatalf("LeafFor: %v", err)
	}
	if len(leaf.Certificate) == 0 {
		t.Error("leaf kosong")
	}
	bcert, _ := x509.ParseCertificate(leaf.Certificate[0])
	if err := bcert.VerifyHostname("example.com"); err != nil {
		t.Errorf("verify hostname: %v", err)
	}
}

func TestHTTPProxyRecordsAndRewrites(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Reply", "yes")
		_, _ = w.Write([]byte("ok:" + r.URL.Path + ":" + string(body)))
	}))
	defer upstream.Close()

	rec := &memRecorder{}
	srv, err := Start(Options{
		CA:       mustCA(t, t.TempDir()),
		Recorder: rec,
		Rewrites: []RewriteRule{{Match: "/rewrite-test", Replace: "/target"}},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Stop()

	proxyURL, _ := url.Parse("http://" + srv.Addr())
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}
	resp, err := client.Post(upstream.URL+"/rewrite-test", "text/plain", strings.NewReader("hello"))
	if err != nil {
		t.Fatalf("POST via proxy: %v", err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(raw) != "ok:/target:hello" {
		t.Errorf("body = %q, ingin ok:/target:hello", raw)
	}
	if resp.Header.Get("X-Reply") != "yes" {
		t.Errorf("header hilang: %v", resp.Header)
	}
	if rec.count() != 1 {
		t.Fatalf("flow terekam = %d, ingin 1", rec.count())
	}
	f := rec.flows[0]
	if f.Method != "POST" || f.RespStatus != 200 || string(f.ReqBody) != "hello" ||
		!strings.HasSuffix(f.URL, "/target") || f.RespHeaders == nil {
		t.Errorf("flow salah: %+v", f)
	}
}

func TestHTTPSConnectMITMRecordsFlow(t *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"secret":"data"}`))
	}))
	defer upstream.Close()

	ca := mustCA(t, t.TempDir())
	rec := &memRecorder{}
	srv, err := Start(Options{CA: ca, Recorder: rec})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Stop()

	pool := x509.NewCertPool()
	pool.AddCert(ca.Cert)
	proxyURL, _ := url.Parse("http://" + srv.Addr())
	client := &http.Client{Transport: &http.Transport{
		Proxy:           http.ProxyURL(proxyURL),
		TLSClientConfig: &tls.Config{RootCAs: pool},
	}}
	resp, err := client.Get(upstream.URL + "/api?x=1")
	if err != nil {
		t.Fatalf("GET via CONNECT: %v", err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(raw), "secret") {
		t.Errorf("body = %q", raw)
	}
	if rec.count() != 1 {
		t.Fatalf("flow HTTPS terekam = %d, ingin 1", rec.count())
	}
	f := rec.flows[0]
	if f.Scheme != "https" || f.RespStatus != 200 || !strings.Contains(f.URL, "/api?x=1") ||
		!strings.Contains(string(f.RespBody), "secret") || f.Host == "" {
		t.Errorf("flow HTTPS salah: %+v", f)
	}
}

func TestScopeDenyBlocksForward(t *testing.T) {
	hit := false
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = true
		_, _ = w.Write([]byte("nope"))
	}))
	defer upstream.Close()
	rec := &memRecorder{}
	srv, err := Start(Options{
		CA: mustCA(t, t.TempDir()), Recorder: rec,
		Allow: func(method, target string) error { return errTestDeny },
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Stop()
	proxyURL, _ := url.Parse("http://" + srv.Addr())
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}
	resp, err := client.Get(upstream.URL)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, ingin 403", resp.StatusCode)
	}
	if hit {
		t.Error("upstream tidak boleh menerima request di luar scope")
	}
	if rec.count() != 1 || rec.flows[0].RespStatus != 403 {
		t.Errorf("penolakan harus terekam: %+v", rec.flows)
	}
}

var errTestDeny = errors.New("deny")

func mustCA(t *testing.T, dir string) *CA {
	t.Helper()
	ca, err := LoadOrCreateCA(dir)
	if err != nil {
		t.Fatalf("CA: %v", err)
	}
	return ca
}

func TestReplayAndHAR(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-A", "1")
		_, _ = w.Write([]byte("status:" + r.Method))
	}))
	defer upstream.Close()

	res := Replay(context.Background(), ReplayRequest{
		Method: "GET", URL: upstream.URL, Headers: map[string][]string{"X-Test": {"v"}},
	})
	if res.Err != "" || res.Status != 200 || string(res.Body) != "status:GET" {
		t.Fatalf("replay: %+v body=%q", res, res.Body)
	}
	if res.Headers["X-A"][0] != "1" {
		t.Errorf("headers replay = %v", res.Headers)
	}

	b, err := ExportHAR([]HARFlow{{
		Method: "POST", URL: "https://x.test/a", ReqHeaders: map[string][]string{"A": {"b"}},
		ReqBody: "q=1", RespStatus: 201, RespBody: "done", DurationMS: 12, StartedAt: 1700000000,
		RespHeaders: map[string][]string{"Content-Type": {"text/plain"}},
	}})
	if err != nil {
		t.Fatalf("ExportHAR: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("HAR bukan JSON: %v", err)
	}
	entries := doc["log"].(map[string]any)["entries"].([]any)
	if len(entries) != 1 {
		t.Errorf("entries = %d", len(entries))
	}
	if BodyHash(nil) != "" || len(BodyHash([]byte("x"))) != 64 {
		t.Error("BodyHash salah")
	}
}
