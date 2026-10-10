package tools

// Test shodan_internetdb: API internetdb.shodan.io diganti httptest via
// var internetDBBase. Kontrak privasi dikunci test: non-IP dan alamat
// privat/loopback diklasifikasi OFFLINE — tidak boleh menyentuh server.
// Plus kasus IPv6 loopback, determinisme, dan fuzzer parser.

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"agent1337/internal/registry"
)

// internetDBFixtureFull bentuk asli respons InternetDB (fieldnya "vulns",
// bukan "vulnerabilities").
const internetDBFixtureFull = `{"ip":"93.184.216.34","ports":[80,443,8080],` +
	`"hostnames":["example.com","www.example.com"],` +
	`"cpes":["cpe:/a:igor_sysoev:nginx:1.24.0"],"tags":["cloud"],` +
	`"vulns":["CVE-2023-44487","CVE-2023-44488"]}`

func withInternetDB(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	old := internetDBBase
	internetDBBase = srv.URL
	t.Cleanup(func() { internetDBBase = old })
	return srv
}

func TestShodanInternetDBRun(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	withInternetDB(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/93.184.216.34":
			fmt.Fprint(w, internetDBFixtureFull)
		case "/198.51.100.7":
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"detail":"No information available"}`)
		case "/203.0.113.9":
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"detail":"No information available"}`)
		}
	})

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := ShodanInternetDB().Run(context.Background(), registry.Input{
		TaskID: "t_idb", Workdir: workdir,
		Params: map[string]any{
			"targets":    []string{"93.184.216.34", "198.51.100.7", "10.0.0.1", "192.168.1.1", "bukan-ip", "203.0.113.9"},
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["ips"] != 6 || out.Summary.Counters["hosts"] != 1 ||
		out.Summary.Counters["none"] != 1 || out.Summary.Counters["private"] != 2 ||
		out.Summary.Counters["invalid"] != 1 || out.Summary.Counters["errors"] != 1 ||
		out.Summary.Counters["rate_limited"] != 1 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}

	// Rows deterministik (target terurut); non-IP/privat tidak di-query.
	var rows []string
	for _, r := range em.rows {
		rows = append(rows, r.Target+"|"+r.State)
	}
	want := []string{
		"10.0.0.1|private",
		"192.168.1.1|private",
		"198.51.100.7|none",
		"203.0.113.9|error",
		"93.184.216.34|host",
		"bukan-ip|invalid",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows = %v, ingin %v", rows, want)
	}

	// Hanya IP publik yang menyentuh server.
	if len(paths) != 3 {
		t.Fatalf("paths = %v, ingin 3 request (IP publik saja)", paths)
	}
	for _, p := range paths {
		if p == "/10.0.0.1" || p == "/192.168.1.1" || strings.Contains(p, "bukan-ip") {
			t.Fatalf("input offline bocor ke layanan: %q", p)
		}
	}

	// Detail baris host: jumlah port/hostname/CVE.
	hostRow := em.rows[4]
	if !strings.Contains(hostRow.Detail, "3 port") || !strings.Contains(hostRow.Detail, "2 hostname") ||
		!strings.Contains(hostRow.Detail, "2 CVE") {
		t.Errorf("detail host = %q", hostRow.Detail)
	}
	for _, wantJSON := range []string{`"ports":[80,443,8080]`, `"vulns":["CVE-2023-44487"`, `"tags":["cloud"]`} {
		if !strings.Contains(hostRow.Extra, wantJSON) {
			t.Errorf("Extra tidak memuat %q: %s", wantJSON, hostRow.Extra)
		}
	}

	raw, err := os.ReadFile(filepath.Join(workdir, "internetdb_hosts.json"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	for _, wantJSON := range []string{"93.184.216.34", "CVE-2023-44488", `"state": "private"`} {
		if !strings.Contains(string(raw), wantJSON) {
			t.Errorf("artifact tidak memuat %q", wantJSON)
		}
	}
}

func TestShodanInternetDBPrivateNeverLeavesMachine(t *testing.T) {
	// Server mencatat setiap request — input offline tidak boleh sampai.
	var hits atomic.Int64
	withInternetDB(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "jangan sampai kesini", http.StatusInternalServerError)
	})

	em := &collectEmitter{}
	out, err := ShodanInternetDB().Run(context.Background(), registry.Input{
		TaskID: "t_idb2", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets": []string{"192.168.1.10", "10.0.0.1", "127.0.0.1", "::1", "fe80::1", "169.254.10.10", "0.0.0.0", "bukan-ip", "example.com"},
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("server dihit %d kali — input offline bocor ke layanan", n)
	}
	if out.Summary.Counters["private"] != 7 || out.Summary.Counters["invalid"] != 2 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}
	for _, r := range em.rows {
		if r.State != "private" && r.State != "invalid" {
			t.Errorf("row %s state %q, ingin private/invalid", r.Target, r.State)
		}
	}
}

func TestShodanInternetDBIPv6Loopback(t *testing.T) {
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("listener IPv6 loopback tidak tersedia: %v", err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, internetDBFixtureFull)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })

	old := internetDBBase
	internetDBBase = "http://" + ln.Addr().String()
	t.Cleanup(func() { internetDBBase = old })

	em := &collectEmitter{}
	out, err := ShodanInternetDB().Run(context.Background(), registry.Input{
		TaskID: "t_idb_v6", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"93.184.216.34"}, "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["hosts"] != 1 {
		t.Fatalf("hosts = %d via [::1]", out.Summary.Counters["hosts"])
	}
}

func TestShodanInternetDBDeterminism(t *testing.T) {
	withInternetDB(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, internetDBFixtureFull)
	})
	run := func(order []string) []string {
		em := &collectEmitter{}
		_, err := ShodanInternetDB().Run(context.Background(), registry.Input{
			TaskID: "t_det", Workdir: t.TempDir(),
			Params: map[string]any{"targets": order, "timeout_ms": int64(3000), "concurrency": int64(3)},
		}, em)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		var got []string
		for _, r := range em.rows {
			got = append(got, r.Target+"|"+r.State)
		}
		return got
	}
	a := run([]string{"203.0.113.1", "198.51.100.2", "93.184.216.34"})
	b := run([]string{"93.184.216.34", "203.0.113.1", "198.51.100.2"})
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatalf("dua run berbeda:\n%v\nvs\n%v", a, b)
	}
}

// FuzzInternetDBParse: parser JSON respons harus tahan input acak.
func FuzzInternetDBParse(f *testing.F) {
	f.Add(internetDBFixtureFull)
	f.Add(`{"ip":"1.2.3.4","ports":[],"hostnames":[],"cpes":[],"tags":[],"vulns":[]}`)
	f.Add(`{"detail":"No information available"}`)
	f.Add(`{"ports":"not-an-array"}`)
	f.Add(`{"ip":"1.2.3.4","ports":[80,`)
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		data, err := parseInternetDBResponse([]byte(s))
		if err != nil {
			return
		}
		_ = data.IP
		_ = len(data.Ports) + len(data.Hostnames) + len(data.CPEs) + len(data.Tags) + len(data.Vulns)
	})
}
