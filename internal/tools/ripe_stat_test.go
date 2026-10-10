package tools

// Test ripe_stat: API stat.ripe.net diganti httptest via var ripeStatBase.
// ASN → baris asn + baris prefix (CIDR chainable, urut, cap 100); IP →
// baris prefix dengan Target = CIDR penutup. parseASN murni diuji langsung;
// fuzzer menutup ketiga parser envelope.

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
	"testing"

	"agent1337/internal/registry"
)

// ripeASOverviewFixture bentuk asli data as-overview.
const ripeASOverviewFixture = `{"status":"ok","status_code":200,"data":{` +
	`"type":"asn","resource":"AS13335","holder":"CLOUDFLARENET, US",` +
	`"announced":true,"block":{"resource":"AS13335","desc":"Cloudflare, Inc.","name":"CLOUDFLARENET"}}}`

const ripeAnnouncedPrefixesFixture = `{"status":"ok","status_code":200,"data":{"resource":"AS13335","prefixes":[` +
	`{"prefix":"104.16.0.0/13","timelines":[]},` +
	`{"prefix":"1.1.1.0/24","timelines":[]},` +
	`{"prefix":"2606:4700::/32","timelines":[]},` +
	`{"prefix":"","timelines":[]}]}}`

const ripePrefixOverviewFixture = `{"status":"ok","status_code":200,"data":{` +
	`"resource":"8.8.8.0/24","announced":true,"is_less_specific":false,` +
	`"related_prefixes":["8.8.8.0/24","8.8.0.0/16"],` +
	`"asns":[{"asn":15169,"holder":"GOOGLE, US"}],` +
	`"block":{"resource":"8.8.8.0/24","desc":"Google LLC","name":"GOOGLE"}}}`

// ripeUnknownFixture respons untuk resource tak dikenal (holder kosong).
const ripeUnknownFixture = `{"status":"ok","status_code":200,"data":{` +
	`"type":"asn","resource":"AS999999","holder":"","announced":false,"block":{}}}`

func withRipeStat(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	old := ripeStatBase
	ripeStatBase = srv.URL
	t.Cleanup(func() { ripeStatBase = old })
	return srv
}

func TestRipeStatRun(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	withRipeStat(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path+"?"+r.URL.RawQuery)
		mu.Unlock()
		switch {
		case r.URL.Path == "/data/as-overview/data.json" && r.URL.Query().Get("resource") == "AS13335":
			fmt.Fprint(w, ripeASOverviewFixture)
		case r.URL.Path == "/data/announced-prefixes/data.json" && r.URL.Query().Get("resource") == "AS13335":
			fmt.Fprint(w, ripeAnnouncedPrefixesFixture)
		case r.URL.Path == "/data/as-overview/data.json" && r.URL.Query().Get("resource") == "AS999999":
			fmt.Fprint(w, ripeUnknownFixture)
		case r.URL.Path == "/data/announced-prefixes/data.json" && r.URL.Query().Get("resource") == "AS999999":
			fmt.Fprint(w, `{"status":"ok","status_code":200,"data":{"prefixes":[]}}`)
		case r.URL.Path == "/data/prefix-overview/data.json" && r.URL.Query().Get("resource") == "8.8.8.8":
			fmt.Fprint(w, ripePrefixOverviewFixture)
		case r.URL.Path == "/data/prefix-overview/data.json" && r.URL.Query().Get("resource") == "203.0.113.9":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"status":"error","status_code":404,"data":{}}`)
		}
	})

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := RipeStat().Run(context.Background(), registry.Input{
		TaskID: "t_ripe", Workdir: workdir,
		Params: map[string]any{
			"targets":    []string{"AS13335", "13335", "AS999999", "8.8.8.8", "203.0.113.9", "bukan-target"},
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["targets"] != 6 || out.Summary.Counters["asns"] != 2 ||
		out.Summary.Counters["prefixes"] != 1 || out.Summary.Counters["prefix_rows"] != 6 ||
		out.Summary.Counters["unknown"] != 1 || out.Summary.Counters["invalid"] != 1 ||
		out.Summary.Counters["errors"] != 1 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}

	// Rows deterministik: target terurut ASCII ("13335" < "203..." < "8..."
	// < "AS..." < "bukan"), lalu prefix rows tiap baris asn.
	// "13335" dan "AS13335" adalah resource yang sama — dua baris target,
	// masing-masing dengan prefix-nya.
	var rows []string
	for _, r := range em.rows {
		rows = append(rows, r.Target+"|"+r.State)
	}
	want := []string{
		"13335|asn",
		"1.1.1.0/24|prefix",
		"104.16.0.0/13|prefix",
		"2606:4700::/32|prefix",
		"203.0.113.9|error",
		"8.8.8.0/24|prefix",
		"AS13335|asn",
		"1.1.1.0/24|prefix",
		"104.16.0.0/13|prefix",
		"2606:4700::/32|prefix",
		"AS999999|unknown",
		"bukan-target|invalid",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows = %v,\ninigin %v", rows, want)
	}

	// Baris prefix IP: Target = CIDR penutup (chainable), bukan IP input;
	// IP input tetap terlihat di Extra.
	if em.rows[5].Target != "8.8.8.0/24" || em.rows[5].State != "prefix" {
		t.Fatalf("rows[5] = %v", em.rows[5])
	}
	if !strings.Contains(em.rows[5].Extra, `"target":"8.8.8.8"`) {
		t.Errorf("Extra kehilangan IP input: %s", em.rows[5].Extra)
	}
	// Detail baris asn menyebut holder + jumlah prefix.
	if !strings.Contains(em.rows[0].Detail, "CLOUDFLARENET") || !strings.Contains(em.rows[0].Detail, "3 prefix") {
		t.Errorf("detail asn = %q", em.rows[0].Detail)
	}
	// Detail baris prefix IP menyebut holder AS pengumum.
	if !strings.Contains(em.rows[5].Detail, "8.8.8.0/24") || !strings.Contains(em.rows[5].Detail, "GOOGLE") {
		t.Errorf("detail prefix = %q", em.rows[5].Detail)
	}
	raw, err := os.ReadFile(filepath.Join(workdir, "ripe_stat.json"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	for _, wantJSON := range []string{"CLOUDFLARENET", "2606:4700::/32", `"state": "unknown"`} {
		if !strings.Contains(string(raw), wantJSON) {
			t.Errorf("artifact tidak memuat %q", wantJSON)
		}
	}
}

func TestRipeParseASN(t *testing.T) {
	valid := map[string]int64{"AS13335": 13335, "as13335": 13335, "13335": 13335, " AS1 ": 1,
		"4294967295": 4294967295}
	for in, want := range valid {
		got, ok := parseASN(in)
		if !ok || got != want {
			t.Errorf("parseASN(%q) = %d/%v, ingin %d/true", in, got, ok, want)
		}
	}
	invalid := []string{"", "AS", "AS0", "0", "-1", "AS4294967296", "AS12345678901", "1.1.1.1", "AS13335x", "bukan"}
	for _, in := range invalid {
		if got, ok := parseASN(in); ok {
			t.Errorf("parseASN(%q) = %d/true, ingin false", in, got)
		}
	}
}

func TestRipeAnnouncedPrefixesCapAndSort(t *testing.T) {
	// 150 prefix + 1 kosong → cap 100, urut, truncated, total dilaporkan.
	var b strings.Builder
	b.WriteString(`{"prefixes":[`)
	for i := 149; i >= 0; i-- {
		fmt.Fprintf(&b, `{"prefix":"10.%d.0.0/16"},`, i%256)
	}
	b.WriteString(`{"prefix":""}]}`)
	prefixes, total, truncated := parseRipeAnnouncedPrefixes([]byte(b.String()), ripeStatMaxPrefixes)
	if len(prefixes) != ripeStatMaxPrefixes || total != 150 || !truncated {
		t.Fatalf("len=%d total=%d trunc=%v, ingin 100/150/true", len(prefixes), total, truncated)
	}
	if prefixes[0] != "10.0.0.0/16" {
		t.Errorf("prefixes[0] = %s, ingin urut", prefixes[0])
	}
	for i := 1; i < len(prefixes); i++ {
		if prefixes[i-1] > prefixes[i] {
			t.Fatalf("tidak terurut: %s > %s", prefixes[i-1], prefixes[i])
		}
	}
}

func TestRipeStatIPv6Loopback(t *testing.T) {
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("listener IPv6 loopback tidak tersedia: %v", err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "as-overview") {
			fmt.Fprint(w, ripeASOverviewFixture)
			return
		}
		fmt.Fprint(w, ripeAnnouncedPrefixesFixture)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })

	old := ripeStatBase
	ripeStatBase = "http://" + ln.Addr().String()
	t.Cleanup(func() { ripeStatBase = old })

	em := &collectEmitter{}
	out, err := RipeStat().Run(context.Background(), registry.Input{
		TaskID: "t_ripe_v6", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"AS13335"}, "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["asns"] != 1 || out.Summary.Counters["prefix_rows"] != 3 {
		t.Fatalf("counters = %v via [::1]", out.Summary.Counters)
	}
}

func TestRipeStatDeterminism(t *testing.T) {
	withRipeStat(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "as-overview"):
			fmt.Fprint(w, ripeASOverviewFixture)
		case strings.Contains(r.URL.Path, "announced-prefixes"):
			fmt.Fprint(w, ripeAnnouncedPrefixesFixture)
		default:
			fmt.Fprint(w, ripePrefixOverviewFixture)
		}
	})
	run := func(order []string) []string {
		em := &collectEmitter{}
		_, err := RipeStat().Run(context.Background(), registry.Input{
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
	a := run([]string{"AS13335", "8.8.8.8", "AS999999"})
	b := run([]string{"AS999999", "8.8.8.8", "AS13335"})
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatalf("dua run berbeda:\n%v\nvs\n%v", a, b)
	}
}

// FuzzRIPEParse: ketiga parser envelope harus tahan input acak.
func FuzzRIPEParse(f *testing.F) {
	f.Add(ripeASOverviewFixture)
	f.Add(ripeAnnouncedPrefixesFixture)
	f.Add(ripePrefixOverviewFixture)
	f.Add(`{"status":"ok","data":{}}`)
	f.Add(`{"status":"ok","data":`)
	f.Add(`{"prefixes":[{"prefix":"1.1.1.0/24"}]}`)
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		if ov, err := parseRipeASOverview([]byte(s)); err == nil {
			_ = ov.Holder
		}
		if ov, err := parseRipePrefixOverview([]byte(s)); err == nil {
			_ = ov.Resource
		}
		prefixes, total, _ := parseRipeAnnouncedPrefixes([]byte(s), 3)
		if len(prefixes) > 3 {
			t.Fatalf("cap dilanggar: %d", len(prefixes))
		}
		if total < len(prefixes) {
			t.Fatalf("total %d < len %d", total, len(prefixes))
		}
		for i := 1; i < len(prefixes); i++ {
			if prefixes[i-1] > prefixes[i] {
				t.Fatalf("tidak terurut: %s > %s", prefixes[i-1], prefixes[i])
			}
		}
	})
}
