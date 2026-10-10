package tools

// Test robtex_intel: freeapi.robtex.com diganti httptest via var robtexBase.
// Kontrak privasi dikunci: alamat privat diklasifikasi offline — tidak boleh
// menyentuh server. Plus mode IP (ipquery + pdns reverse), mode domain
// (pdns forward), IPv6 dengan titik dua mentah di path, degradasi PDNS
// setelah ipquery sukses, cap baris PDNS, determinisme, dan fuzzer parser.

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

// Bentuk asli respons ipquery: "pas" = entri passive-DNS ringkas
// {o: hostname, t: Unix detik NUMBER} — ditemukan saat live smoke (tipe
// string membuat unmarshal gagal), dikunci di sini.
const robtexIPQueryFixture = `{"status":"ok","city":"Sydney","country":"US","as":13335,` +
	`"bgproute":"1.1.1.0/24","asname":"CLOUDFLARENET","asdesc":"Cloudflare, Inc.",` +
	`"whoisdesc":"CLOUDFLARE INC.","routedesc":"Cloudflare, Inc.",` +
	`"pas":[{"o":"one.one.one.one","t":1791638566},{"o":"cloudflare-dns.com","t":1791638566}]}`

const robtexIPQueryGoogleFixture = `{"status":"ok","country":"US","as":15169,"bgproute":"8.8.8.0/24",` +
	`"asname":"GOOGLE","asdesc":"Google LLC","pas":[{"o":"dns.google","t":1791638566}]}`

const robtexIPQueryV6Fixture = `{"status":"ok","country":"US","as":15169,"bgproute":"2001:4860::/32",` +
	`"asname":"GOOGLE","asdesc":"Google LLC","pas":[]}`

const robtexIPQuery45Fixture = `{"status":"ok","country":"DE","as":24940,"bgproute":"45.155.204.0/22",` +
	`"asname":"HETZNER-AS","asdesc":"Hetzner Online GmbH","pas":[]}`

const robtexPDNSReverseFixture = `{"rrname":"cloudflare-dns.com","rrdata":"1.1.1.1","rrtype":"A","time_first":1609459200,"time_last":1717200000,"count":42}` + "\n" +
	`{"rrname":"one.one.one.one","rrdata":"1.1.1.1","rrtype":"A","time_first":1609459200,"time_last":1717200000,"count":7}` + "\n"

const robtexPDNSForwardFixture = `{"rrname":"example.com","rrdata":"93.184.216.34","rrtype":"A","time_first":1609459200,"time_last":1717200000,"count":99}` + "\n" +
	`{"rrname":"example.com","rrdata":"2606:2800:220:1:248:1893:25c8:1946","rrtype":"AAAA","time_first":1609459200,"time_last":1717200000,"count":88}` + "\n"

func withRobtex(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	old := robtexBase
	robtexBase = srv.URL
	t.Cleanup(func() { robtexBase = old })
	return srv
}

// robtexFixtureHandler melayani semua endpoint fixture.
func robtexFixtureHandler(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/ipquery/1.1.1.1":
		fmt.Fprint(w, robtexIPQueryFixture)
	case "/pdns/reverse/1.1.1.1":
		fmt.Fprint(w, robtexPDNSReverseFixture)
	case "/ipquery/8.8.8.8":
		fmt.Fprint(w, robtexIPQueryGoogleFixture)
	case "/pdns/reverse/8.8.8.8":
		fmt.Fprint(w, "[]\n")
	case "/ipquery/198.51.100.7":
		fmt.Fprint(w, `{"status":"ok","act":[]}`)
	case "/pdns/reverse/198.51.100.7":
		fmt.Fprint(w, "[]\n")
	case "/ipquery/2001:4860:4860::8888":
		fmt.Fprint(w, robtexIPQueryV6Fixture)
	case "/pdns/reverse/2001:4860:4860::8888":
		fmt.Fprint(w, "[]\n")
	case "/ipquery/203.0.113.9":
		w.WriteHeader(http.StatusTooManyRequests)
	case "/ipquery/45.155.205.233":
		fmt.Fprint(w, robtexIPQuery45Fixture)
	case "/pdns/reverse/45.155.205.233":
		w.WriteHeader(http.StatusInternalServerError)
	case "/pdns/forward/example.com":
		fmt.Fprint(w, robtexPDNSForwardFixture)
	case "/pdns/forward/noexist.example":
		fmt.Fprint(w, "[]\n")
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func TestRobtexIntelRun(t *testing.T) {
	var hits atomic.Int64
	var mu sync.Mutex
	var paths []string
	withRobtex(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		mu.Lock()
		paths = append(paths, r.URL.RequestURI())
		mu.Unlock()
		robtexFixtureHandler(w, r)
	})

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := RobtexIntel().Run(context.Background(), registry.Input{
		TaskID: "t_rb", Workdir: workdir,
		Params: map[string]any{
			"targets": []string{"1.1.1.1", "8.8.8.8", "198.51.100.7", "2001:4860:4860::8888",
				"203.0.113.9", "45.155.205.233", "example.com", "noexist.example",
				"10.0.0.1", "bukan ip"},
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	c := out.Summary.Counters
	if c["targets"] != 10 || c["ips"] != 7 || c["domains"] != 3 || c["asns"] != 4 ||
		c["pdns_records"] != 4 || c["none"] != 2 || c["private"] != 1 || c["invalid"] != 1 ||
		c["errors"] != 1 || c["rate_limited"] != 1 {
		t.Fatalf("counters = %v", c)
	}
	if c["truncated"] != 0 {
		t.Fatalf("truncated = %d, ingin 0 (tidak ada cap tercapai)", c["truncated"])
	}

	// Rows deterministik (target terurut; baris PDNS menyusul baris induknya).
	var rows []string
	for _, r := range em.rows {
		rows = append(rows, r.Target+"|"+r.State)
	}
	want := []string{
		"1.1.1.1|as",
		"cloudflare-dns.com|pdns",
		"one.one.one.one|pdns",
		"10.0.0.1|private",
		"198.51.100.7|none",
		"2001:4860:4860::8888|as",
		"203.0.113.9|error",
		"45.155.205.233|as",
		"8.8.8.8|as",
		"bukan ip|invalid",
		"example.com|pdns",
		"93.184.216.34|pdns",
		"2606:2800:220:1:248:1893:25c8:1946|pdns",
		"noexist.example|none",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows = %v, ingin %v", rows, want)
	}

	detail := func(target string) string {
		for _, r := range em.rows {
			if r.Target == target {
				return r.Detail
			}
		}
		return ""
	}
	if d := detail("1.1.1.1"); !strings.Contains(d, "AS13335") || !strings.Contains(d, "CLOUDFLARENET") ||
		!strings.Contains(d, "route 1.1.1.0/24") || !strings.Contains(d, "2 host di pas") ||
		!strings.Contains(d, "2 host di PDNS") {
		t.Errorf("detail AS = %q", d)
	}
	if d := detail("45.155.205.233"); !strings.Contains(d, "HETZNER-AS") || !strings.Contains(d, "PDNS gagal") {
		t.Errorf("detail AS dengan PDNS gagal = %q", d)
	}
	if d := detail("cloudflare-dns.com"); !strings.Contains(d, "A cloudflare-dns.com ↔ 1.1.1.1") ||
		!strings.Contains(d, "pertama 2021-01-01") || !strings.Contains(d, "terakhir 2024-06-01") ||
		!strings.Contains(d, "x42") {
		t.Errorf("detail pdns reverse = %q", d)
	}
	if d := detail("example.com"); !strings.Contains(d, "2 record passive-DNS") || !strings.Contains(d, "(A 1, AAAA 1)") {
		t.Errorf("detail pdns forward = %q", d)
	}
	if d := detail("198.51.100.7"); !strings.Contains(d, "tidak ada data AS/BGP") {
		t.Errorf("detail none = %q", d)
	}
	if d := detail("noexist.example"); !strings.Contains(d, "tidak ada riwayat passive-DNS") {
		t.Errorf("detail none domain = %q", d)
	}
	if d := detail("10.0.0.1"); !strings.Contains(d, "privat") {
		t.Errorf("detail private = %q", d)
	}

	// IPv6: titik dua MENTAH di path (perilaku nyata freeapi.robtex.com).
	mu.Lock()
	joined := strings.Join(paths, "\n")
	mu.Unlock()
	if !strings.Contains(joined, "/ipquery/2001:4860:4860::8888") ||
		!strings.Contains(joined, "/pdns/reverse/2001:4860:4860::8888") {
		t.Errorf("path IPv6 tidak mentah: %s", joined)
	}

	// Privat/invalid tidak menyentuh server; total request = 13.
	if n := hits.Load(); n != 13 {
		t.Fatalf("hits = %d, ingin 13", n)
	}
	for _, p := range strings.Split(joined, "\n") {
		if strings.Contains(p, "10.0.0.1") || strings.Contains(p, "bukan") {
			t.Errorf("target offline bocor ke request %q", p)
		}
	}

	raw, err := os.ReadFile(filepath.Join(workdir, "robtex_intel.json"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	for _, wantJSON := range []string{"CLOUDFLARENET", "cloudflare-dns.com", "93.184.216.34", `"state": "pdns"`} {
		if !strings.Contains(string(raw), wantJSON) {
			t.Errorf("artifact tidak memuat %q", wantJSON)
		}
	}
}

func TestRobtexPrivateNeverLeavesMachine(t *testing.T) {
	var hits atomic.Int64
	withRobtex(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "jangan sampai kesini", http.StatusInternalServerError)
	})

	em := &collectEmitter{}
	out, err := RobtexIntel().Run(context.Background(), registry.Input{
		TaskID: "t_rb_priv", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets": []string{"10.0.0.1", "192.168.1.10", "127.0.0.1", "::1", "fe80::1",
				"fd00::1", "169.254.10.10", "0.0.0.0"},
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("server dihit %d kali — alamat privat bocor ke layanan", n)
	}
	if out.Summary.Counters["private"] != 8 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}
	for _, r := range em.rows {
		if r.State != "private" {
			t.Errorf("row %s state %q, ingin private", r.Target, r.State)
		}
	}
}

func TestRobtexIPv6Loopback(t *testing.T) {
	// Listener IPv6 nyata untuk membuktikan client HTTP menangani [::1].
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("listener IPv6 loopback tidak tersedia: %v", err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, robtexIPQueryFixture)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })

	old := robtexBase
	robtexBase = "http://" + ln.Addr().String()
	t.Cleanup(func() { robtexBase = old })

	em := &collectEmitter{}
	out, err := RobtexIntel().Run(context.Background(), registry.Input{
		TaskID: "t_rb_v6", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"1.1.1.1"}, "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["asns"] != 1 {
		t.Fatalf("asns = %d via [::1]", out.Summary.Counters["asns"])
	}
}

func TestRobtexDeterminism(t *testing.T) {
	withRobtex(t, robtexFixtureHandler)
	run := func(order []string) []string {
		em := &collectEmitter{}
		_, err := RobtexIntel().Run(context.Background(), registry.Input{
			TaskID: "t_rb_det", Workdir: t.TempDir(),
			Params: map[string]any{"targets": order, "timeout_ms": int64(3000), "concurrency": int64(4)},
		}, em)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		var got []string
		for _, r := range em.rows {
			got = append(got, r.Target+"|"+r.State+"|"+r.Detail)
		}
		return got
	}
	a := run([]string{"1.1.1.1", "example.com", "8.8.8.8", "noexist.example"})
	b := run([]string{"noexist.example", "8.8.8.8", "example.com", "1.1.1.1"})
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatalf("dua run berbeda:\n%v\nvs\n%v", a, b)
	}
}

func TestRobtexParsers(t *testing.T) {
	// NDJSON: baris rusak/kosong dilewati; record tanpa nama+data dibuang.
	recs := parseRobtexPDNSStream([]byte(robtexPDNSReverseFixture + "\n\n{bukan json\n" + `{"rrname":"","rrdata":""}` + "\n"))
	if len(recs) != 2 || recs[0].RRName != "cloudflare-dns.com" || recs[1].Count != 7 {
		t.Fatalf("parseRobtexPDNSStream = %+v", recs)
	}
	if got := parseRobtexPDNSStream([]byte("")); len(got) != 0 {
		t.Fatalf("stream kosong = %+v", got)
	}

	// Cap: 150 record → 100, truncated; urut (rrname, rrtype, rrdata).
	many := make([]robtexPDNSRec, 0, 150)
	for i := 0; i < 150; i++ {
		many = append(many, robtexPDNSRec{RRName: fmt.Sprintf("h%03d.example", i), RRData: "1.2.3.4", RRType: "A"})
	}
	capped, trunc := robtexCapPDNS(many)
	if len(capped) != robtexRowCap || !trunc {
		t.Fatalf("cap = %d rec, truncated %v", len(capped), trunc)
	}
	if capped[0].RRName != "h000.example" || capped[99].RRName != "h099.example" {
		t.Fatalf("urutan cap = %q .. %q", capped[0].RRName, capped[99].RRName)
	}
	if _, tr := robtexCapPDNS(capped); tr {
		t.Fatal("cap kedua melaporkan truncated")
	}

	// validRobtexDomain.
	for _, ok := range []string{"example.com", "sub.example.co.id", "xn--bcher-kva.example"} {
		if !validRobtexDomain(ok) {
			t.Errorf("domain valid ditolak: %q", ok)
		}
	}
	for _, bad := range []string{"", "bukan ip", "http://x", "user@host", "a/b", "a..b",
		strings.Repeat("a", 64) + ".com", "x:80"} {
		if validRobtexDomain(bad) {
			t.Errorf("domain invalid diterima: %q", bad)
		}
	}

	// robtexDate.
	if robtexDate(0) != "?" || robtexDate(-5) != "?" {
		t.Error("timestamp 0/negatif bukan ?")
	}
	if robtexDate(1609459200) != "2021-01-01" {
		t.Errorf("robtexDate = %q", robtexDate(1609459200))
	}
}

// FuzzRobtexParse: parser NDJSON, cap, validator domain, dan tanggal harus
// tahan input acak.
func FuzzRobtexParse(f *testing.F) {
	f.Add(robtexPDNSReverseFixture)
	f.Add(robtexPDNSForwardFixture)
	f.Add("[]")
	f.Add(`{"rrname":"a.com","rrdata":"1.2.3.4","rrtype":"A","time_first":1,"time_last":2,"count":3}`)
	f.Add(`{"rrname":"a.com","rrdata":`)
	f.Add("")
	f.Add("contoh.com")
	f.Add("bukan domain!")
	f.Fuzz(func(t *testing.T, s string) {
		recs := parseRobtexPDNSStream([]byte(s))
		for _, r := range recs {
			if r.RRName == "" && r.RRData == "" {
				t.Errorf("record kosong lolos: %+v", r)
			}
		}
		capped, _ := robtexCapPDNS(recs)
		if len(capped) > robtexRowCap {
			t.Errorf("cap gagal: %d > %d", len(capped), robtexRowCap)
		}
		if validRobtexDomain(s) {
			if len(s) > 253 || strings.ContainsAny(s, " /?@\t:#") {
				t.Errorf("domain lolos dengan karakter/panjang terlarang: %q", s)
			}
		}
		if d := robtexDate(int64(len(s))); len(s) == 0 && d != "?" {
			t.Errorf("robtexDate(0) = %q", d)
		}
	})
}
