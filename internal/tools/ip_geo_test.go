package tools

// Test ip_geo: API ipwho.is diganti httptest via var ipGeoBase; alamat
// privat/loopback dicek offline (tidak boleh menyentuh server), plus kasus
// IPv6 loopback.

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

// withIPGeo menjalankan server lokal sebagai pengganti ipwho.is.
func withIPGeo(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	old := ipGeoBase
	ipGeoBase = srv.URL
	t.Cleanup(func() { ipGeoBase = old })
	return srv
}

func TestIPGeoLocatesPublicIP(t *testing.T) {
	var gotPath string
	withIPGeo(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		fmt.Fprint(w, `{
			"ip":"93.184.216.34","success":true,"type":"IPv4",
			"continent":"North America","country":"United States","country_code":"US",
			"region":"California","city":"Los Angeles","latitude":34.05,"longitude":-118.24,
			"connection":{"asn":15133,"org":"Edgecast Inc.","isp":"Edgecast","domain":"edgecast.com"},
			"timezone":{"id":"America/Los_Angeles"}
		}`)
	})

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := IPGeo().Run(context.Background(), registry.Input{
		TaskID: "t_geo", Workdir: workdir,
		Params: map[string]any{
			"targets":    []string{"93.184.216.34"},
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if gotPath != "/93.184.216.34" {
		t.Errorf("path = %q, ingin /<ip>", gotPath)
	}
	if out.Summary.Counters["located"] != 1 {
		t.Fatalf("located = %d: %v", out.Summary.Counters["located"], out.Summary.Counters)
	}
	if len(em.rows) != 1 || em.rows[0].State != "located" {
		t.Fatalf("rows = %+v", em.rows)
	}
	if !strings.Contains(em.rows[0].Detail, "Los Angeles") || !strings.Contains(em.rows[0].Detail, "ASN15133") {
		t.Errorf("detail = %q", em.rows[0].Detail)
	}
	extra := em.rows[0].Extra
	for _, want := range []string{`"country_code":"US"`, `"asn":15133`, `"org":"Edgecast Inc."`, `"timezone":"America/Los_Angeles"`} {
		if !strings.Contains(extra, want) {
			t.Errorf("Extra tidak memuat %q: %s", want, extra)
		}
	}
	raw, err := os.ReadFile(filepath.Join(workdir, "ip_geo.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "93.184.216.34") {
		t.Errorf("ip_geo.json = %s", raw)
	}
}

func TestIPGeoPrivateNeverLeavesMachine(t *testing.T) {
	// Server mencatat setiap request — alamat privat tidak boleh sampai.
	var hits int
	withIPGeo(t, func(w http.ResponseWriter, r *http.Request) {
		hits++
		http.Error(w, "jangan sampai kesini", http.StatusInternalServerError)
	})

	em := &collectEmitter{}
	out, err := IPGeo().Run(context.Background(), registry.Input{
		TaskID: "t_geo2", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets": []string{"192.168.1.10", "10.0.0.1", "127.0.0.1", "::1", "fe80::1", "169.254.10.10", "0.0.0.0"},
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if hits != 0 {
		t.Fatalf("server dihit %d kali — alamat privat bocor ke layanan", hits)
	}
	if out.Summary.Counters["private"] != 7 {
		t.Fatalf("private = %d, ingin 7: %v", out.Summary.Counters["private"], out.Summary.Counters)
	}
	for _, r := range em.rows {
		if r.State != "private" {
			t.Errorf("row %s state %q, ingin private", r.Target, r.State)
		}
	}
}

func TestIPGeoReservedAndErrors(t *testing.T) {
	withIPGeo(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "reserved"):
			fmt.Fprint(w, `{"ip":"240.0.0.1","success":false,"message":"Reserved range"}`)
		case strings.Contains(r.URL.Path, "notjson"):
			fmt.Fprint(w, `bukan json`)
		case strings.Contains(r.URL.Path, "refused"):
			fmt.Fprint(w, `{"ip":"1.2.3.4","success":false,"message":"Invalid IP address"}`)
		default:
			http.Error(w, "boom", http.StatusInternalServerError)
		}
	})

	em := &collectEmitter{}
	out, err := IPGeo().Run(context.Background(), registry.Input{
		TaskID: "t_geo3", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    []string{"reserved.example", "notjson.example", "refused.example", "down.example"},
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["reserved"] != 1 || out.Summary.Counters["errors"] != 3 {
		t.Fatalf("counters = %v, ingin 1 reserved / 3 error", out.Summary.Counters)
	}
	byTarget := map[string]string{}
	for _, r := range em.rows {
		byTarget[r.Target] = r.State
	}
	if byTarget["reserved.example"] != "reserved" || byTarget["notjson.example"] != "error" ||
		byTarget["refused.example"] != "error" || byTarget["down.example"] != "error" {
		t.Fatalf("rows = %+v", em.rows)
	}
}

func TestIPGeoIPv6Loopback(t *testing.T) {
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("listener IPv6 loopback tidak tersedia: %v", err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"ip":"2001:db8::1","success":true,"type":"IPv6","country":"Testland","country_code":"TL"}`)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })

	old := ipGeoBase
	ipGeoBase = "http://" + ln.Addr().String()
	t.Cleanup(func() { ipGeoBase = old })

	em := &collectEmitter{}
	out, err := IPGeo().Run(context.Background(), registry.Input{
		TaskID: "t_geo_v6", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"2001:db8::1"}, "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["located"] != 1 {
		t.Fatalf("located = %d via [::1]: %v", out.Summary.Counters["located"], out.Summary.Counters)
	}
}

func TestIPGeoDeterminism(t *testing.T) {
	withIPGeo(t, func(w http.ResponseWriter, r *http.Request) {
		ip := strings.TrimPrefix(r.URL.Path, "/")
		fmt.Fprintf(w, `{"ip":%q,"success":true,"type":"IPv4","country":"X","country_code":"X"}`, ip)
	})
	run := func() []string {
		em := &collectEmitter{}
		_, err := IPGeo().Run(context.Background(), registry.Input{
			TaskID: "t_det", Workdir: t.TempDir(),
			Params: map[string]any{
				"targets":     []string{"203.0.113.3", "203.0.113.1", "203.0.113.2"},
				"timeout_ms":  int64(3000),
				"concurrency": int64(3),
			},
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
	a, b := run(), run()
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatalf("dua run berbeda:\n%v\nvs\n%v", a, b)
	}
	if len(a) != 3 || !strings.HasPrefix(a[0], "203.0.113.1|located") {
		t.Fatalf("rows = %v, ingin terurut", a)
	}
}

// ---- pure ----

func TestIPGeoIsBogon(t *testing.T) {
	bogons := []string{"10.0.0.1", "172.16.5.5", "192.168.0.1", "127.0.0.1", "169.254.1.1",
		"::1", "fe80::1", "fc00::1", "ff02::1", "0.0.0.0", "::"}
	for _, s := range bogons {
		if !ipGeoIsBogon(net.ParseIP(s)) {
			t.Errorf("%s harus bogon", s)
		}
	}
	public := []string{"8.8.8.8", "93.184.216.34", "2001:4860:4860::8888", "2606:4700::1111"}
	for _, s := range public {
		if ipGeoIsBogon(net.ParseIP(s)) {
			t.Errorf("%s bukan bogon", s)
		}
	}
}

// FuzzIPGeoBogon: IP acak → klasifikasi tidak panic.
func FuzzIPGeoBogon(f *testing.F) {
	f.Add("10.0.0.1")
	f.Add("8.8.8.8")
	f.Add("::1")
	f.Add("not-an-ip")
	f.Add("")

	f.Fuzz(func(t *testing.T, s string) {
		ip := net.ParseIP(s)
		if ip != nil {
			_ = ipGeoIsBogon(ip)
		}
	})
}
