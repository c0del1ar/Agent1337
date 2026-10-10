package tools

// Test cert_transparency: httptest menggantikan crt.sh via var crtShBase,
// jadi seluruh alur (JSON valid, kosong, 404, 500, JSON rusak, oversize)
// diuji offline. Plus kasus IPv6 loopback.

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

// withCrtSh menjalankan handler lokal sebagai pengganti crt.sh.
func withCrtSh(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	old := crtShBase
	crtShBase = srv.URL
	t.Cleanup(func() { crtShBase = old })
	return srv
}

func TestCertTransparencyParsesNames(t *testing.T) {
	var gotQuery string
	withCrtSh(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		fmt.Fprint(w, `[
			{"common_name":"www.example.com","name_value":"www.example.com\napi.example.com","id":1},
			{"common_name":"*.example.com","name_value":"*.example.com\nmail.example.com","id":2},
			{"common_name":"other.test","name_value":"evil.other.test","id":3}
		]`)
	})

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := CertTransparency().Run(context.Background(), registry.Input{
		TaskID: "t_ct", Workdir: workdir,
		Params: map[string]any{"targets": []string{"example.com"}, "timeout_ms": int64(5000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// Query harus berbentuk q=%25.example.com (wildcard subdomain).
	if !strings.Contains(gotQuery, "q=%25.example.com") || !strings.Contains(gotQuery, "output=json") {
		t.Errorf("query = %q", gotQuery)
	}
	if out.Summary.Counters["subdomains"] != 1 {
		t.Fatalf("subdomains = %d, ingin 1", out.Summary.Counters["subdomains"])
	}
	if len(em.rows) != 1 || em.rows[0].State != "subdomain" {
		t.Fatalf("rows = %+v", em.rows)
	}
	// Nama dari domain lain difilter; wildcard tidak masuk daftar nama.
	extra := em.rows[0].Extra
	for _, want := range []string{"api.example.com", "mail.example.com", "www.example.com"} {
		if !strings.Contains(extra, want) {
			t.Errorf("Extra tidak memuat %q: %s", want, extra)
		}
	}
	if strings.Contains(extra, "evil.other.test") {
		t.Errorf("nama domain lain lolos filter: %s", extra)
	}
	if strings.Contains(extra, `"*.example.com"`) {
		t.Errorf("wildcard masuk daftar nama: %s", extra)
	}
	// Artifact: txt berisi nama, jsonl berisi record lengkap.
	raw, err := os.ReadFile(filepath.Join(workdir, "ct-subdomains.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "api.example.com") {
		t.Errorf("ct-subdomains.txt = %q", raw)
	}
}

func TestCertTransparencyEmptyAndNotFound(t *testing.T) {
	withCrtSh(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.RawQuery, "none.example") {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `[]`)
	})

	em := &collectEmitter{}
	out, err := CertTransparency().Run(context.Background(), registry.Input{
		TaskID: "t_ct2", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"empty.example", "none.example"}, "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["none"] != 2 {
		t.Fatalf("none = %d, ingin 2 (JSON kosong + 404)", out.Summary.Counters["none"])
	}
	if out.Summary.Counters["errors"] != 0 {
		t.Fatalf("errors = %d, ingin 0", out.Summary.Counters["errors"])
	}
}

func TestCertTransparencyErrors(t *testing.T) {
	withCrtSh(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.RawQuery, "broken.example"):
			fmt.Fprint(w, `{not json`)
		case strings.Contains(r.URL.RawQuery, "down.example"):
			w.WriteHeader(http.StatusInternalServerError)
		default:
			fmt.Fprint(w, `[]`)
		}
	})

	em := &collectEmitter{}
	out, err := CertTransparency().Run(context.Background(), registry.Input{
		TaskID: "t_ct3", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"broken.example", "down.example"}, "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["errors"] != 2 {
		t.Fatalf("errors = %d, ingin 2 (JSON rusak + HTTP 500)", out.Summary.Counters["errors"])
	}
	if len(em.rows) != 2 || em.rows[0].State != "error" || em.rows[1].State != "error" {
		t.Fatalf("rows = %+v", em.rows)
	}
}

func TestCertTransparencyIPv6Loopback(t *testing.T) {
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("listener IPv6 loopback tidak tersedia: %v", err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"common_name":"v6.example.com","name_value":"v6.example.com","id":9}]`)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })

	old := crtShBase
	crtShBase = "http://" + ln.Addr().String()
	t.Cleanup(func() { crtShBase = old })

	em := &collectEmitter{}
	out, err := CertTransparency().Run(context.Background(), registry.Input{
		TaskID: "t_ct_v6", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"example.com"}, "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["subdomains"] != 1 {
		t.Fatalf("subdomains = %d via [::1]", out.Summary.Counters["subdomains"])
	}
}

// ---- parser unit (murni) ----

func TestParseCrtShResponse(t *testing.T) {
	body := []byte(`[
		{"common_name":"a.example.com","name_value":"a.example.com\nb.example.com\nb.example.com","id":1},
		{"common_name":"*.example.com","name_value":"*.example.com","id":2},
		{"common_name":"x.other.org","name_value":"x.other.org","id":3},
		{"common_name":"","name_value":"deep.sub.example.com","id":4}
	]`)
	names, wildcards, total, err := parseCrtShResponse(body, "example.com")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if total != 4 {
		t.Fatalf("total = %d", total)
	}
	if wildcards != 2 {
		t.Fatalf("wildcards = %d, ingin 2", wildcards)
	}
	want := []string{"a.example.com", "b.example.com", "deep.sub.example.com"}
	if len(names) != len(want) {
		t.Fatalf("names = %v, ingin %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("names = %v, ingin %v", names, want)
		}
	}
}

func TestParseCrtShResponseRejectsInvalid(t *testing.T) {
	if _, _, _, err := parseCrtShResponse([]byte(`{"a":1}`), "x.com"); err == nil {
		t.Fatal("objek JSON harus ditolak (bukan array)")
	}
	if _, _, _, err := parseCrtShResponse([]byte(`oops`), "x.com"); err == nil {
		t.Fatal("JSON rusak harus error")
	}
	// Array kosong bukan error.
	if names, _, _, err := parseCrtShResponse([]byte(`[]`), "x.com"); err != nil || len(names) != 0 {
		t.Fatalf("array kosong: %v %v", names, err)
	}
}

func TestCertTransparencyDeterminism(t *testing.T) {
	withCrtSh(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[
			{"common_name":"z.example.com","name_value":"z.example.com\nm.example.com","id":1},
			{"common_name":"a.example.com","name_value":"a.example.com","id":2}
		]`)
	})
	run := func() string {
		em := &collectEmitter{}
		_, err := CertTransparency().Run(context.Background(), registry.Input{
			TaskID: "t_det", Workdir: t.TempDir(),
			Params: map[string]any{"targets": []string{"example.com"}, "timeout_ms": int64(3000)},
		}, em)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		var b strings.Builder
		for _, r := range em.rows {
			fmt.Fprintf(&b, "%s|%s|%s\n", r.Target, r.State, r.Detail)
		}
		return b.String()
	}
	if a, b := run(), run(); a != b {
		t.Fatalf("dua run berbeda:\n%s\nvs\n%s", a, b)
	}
}
