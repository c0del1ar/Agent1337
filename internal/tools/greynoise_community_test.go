package tools

// Test greynoise_community: API api.greynoise.io diganti httptest via var
// greyNoiseBase. Kontrak privasi dikunci: non-IP, alamat privat, dan IPv6
// diklasifikasi OFFLINE — tidak boleh menyentuh server (Community API
// hanya menerima IPv4). Plus determinisme dan fuzzer parser.

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"agent1337/internal/registry"
)

// greyNoiseFixtureScanner bentuk asli respons Community untuk scanner.
const greyNoiseFixtureScanner = `{"ip":"45.155.205.233","noise":true,"riot":false,` +
	`"classification":"malicious","name":"unknown","link":"https://viz.greynoise.io/ip/45.155.205.233",` +
	`"last_seen":"2024-01-15","message":"Success"}`

const greyNoiseFixtureRIOT = `{"ip":"8.8.8.8","noise":false,"riot":true,` +
	`"classification":"benign","name":"Google Public DNS","link":"https://viz.greynoise.io/ip/8.8.8.8",` +
	`"last_seen":"2024-01-16","message":"Success"}`

const greyNoiseFixtureObserved = `{"ip":"93.184.216.34","noise":false,"riot":false,` +
	`"classification":"unknown","name":"","link":"","last_seen":"","message":"Success"}`

func withGreyNoise(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	old := greyNoiseBase
	greyNoiseBase = srv.URL
	t.Cleanup(func() { greyNoiseBase = old })
	return srv
}

func TestGreyNoiseRun(t *testing.T) {
	var hits atomic.Int64
	withGreyNoise(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/v3/community/45.155.205.233":
			fmt.Fprint(w, greyNoiseFixtureScanner)
		case "/v3/community/8.8.8.8":
			fmt.Fprint(w, greyNoiseFixtureRIOT)
		case "/v3/community/93.184.216.34":
			fmt.Fprint(w, greyNoiseFixtureObserved)
		case "/v3/community/198.51.100.7":
			// "IP not observed scanning the internet" — sinyal negatif.
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"ip":"198.51.100.7","message":"IP not observed scanning the internet."}`)
		case "/v3/community/203.0.113.9":
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := GreyNoiseCommunity().Run(context.Background(), registry.Input{
		TaskID: "t_gn", Workdir: workdir,
		Params: map[string]any{
			"targets": []string{"45.155.205.233", "8.8.8.8", "93.184.216.34", "198.51.100.7",
				"10.0.0.1", "127.0.0.1", "2001:db8::1", "bukan-ip", "203.0.113.9"},
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["ips"] != 9 || out.Summary.Counters["scanners"] != 1 ||
		out.Summary.Counters["riot"] != 1 || out.Summary.Counters["observed"] != 1 ||
		out.Summary.Counters["quiet"] != 1 || out.Summary.Counters["private"] != 2 ||
		out.Summary.Counters["unsupported"] != 1 || out.Summary.Counters["invalid"] != 1 ||
		out.Summary.Counters["errors"] != 1 || out.Summary.Counters["rate_limited"] != 1 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}

	// Rows deterministik (target terurut).
	var rows []string
	for _, r := range em.rows {
		rows = append(rows, r.Target+"|"+r.State)
	}
	want := []string{
		"10.0.0.1|private",
		"127.0.0.1|private",
		"198.51.100.7|quiet",
		"2001:db8::1|unsupported",
		"203.0.113.9|error",
		"45.155.205.233|scanner",
		"8.8.8.8|riot",
		"93.184.216.34|observed",
		"bukan-ip|invalid",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows = %v, ingin %v", rows, want)
	}

	// Hanya IPv4 publik yang menyentuh server: 5 request.
	if n := hits.Load(); n != 5 {
		t.Fatalf("hits = %d, ingin 5 (IPv4 publik saja)", n)
	}

	// Detail baris scanner menyebut klasifikasi + nama.
	if !strings.Contains(em.rows[5].Detail, "malicious") {
		t.Errorf("detail scanner = %q", em.rows[5].Detail)
	}
	if !strings.Contains(em.rows[6].Detail, "Google Public DNS") {
		t.Errorf("detail riot = %q", em.rows[6].Detail)
	}

	raw, err := os.ReadFile(filepath.Join(workdir, "greynoise_ips.json"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	for _, wantJSON := range []string{"45.155.205.233", "Google Public DNS", `"state": "quiet"`} {
		if !strings.Contains(string(raw), wantJSON) {
			t.Errorf("artifact tidak memuat %q", wantJSON)
		}
	}
}

func TestGreyNoiseOfflineInputsNeverLeaveMachine(t *testing.T) {
	// Server mencatat setiap request — input offline tidak boleh sampai.
	var hits atomic.Int64
	withGreyNoise(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "jangan sampai kesini", http.StatusInternalServerError)
	})

	em := &collectEmitter{}
	out, err := GreyNoiseCommunity().Run(context.Background(), registry.Input{
		TaskID: "t_gn2", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets": []string{"192.168.1.10", "10.0.0.1", "127.0.0.1", "::1", "fe80::1",
				"169.254.10.10", "0.0.0.0", "bukan-ip", "example.com", "2001:db8::1", "fd00::1"},
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("server dihit %d kali — input offline bocor ke layanan", n)
	}
	// 8 privat (termasuk ULA fd00::/8) + 2 invalid (non-IP) + 1 unsupported
	// (IPv6 publik 2001:db8::1 — Community hanya IPv4).
	if out.Summary.Counters["private"] != 8 || out.Summary.Counters["invalid"] != 2 ||
		out.Summary.Counters["unsupported"] != 1 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}
	for _, r := range em.rows {
		if r.State != "private" && r.State != "invalid" && r.State != "unsupported" {
			t.Errorf("row %s state %q, ingin private/invalid/unsupported", r.Target, r.State)
		}
	}
}

func TestGreyNoiseStateMapping(t *testing.T) {
	// RIOT menang atas noise (alamat bisa dua-duanya di respons aneh).
	if got := greyNoiseState(greyNoiseResponse{RIOT: true, Noise: true}); got != "riot" {
		t.Errorf("RIOT+noise = %q, ingin riot", got)
	}
	if got := greyNoiseState(greyNoiseResponse{Noise: true}); got != "scanner" {
		t.Errorf("noise = %q, ingin scanner", got)
	}
	if got := greyNoiseState(greyNoiseResponse{}); got != "observed" {
		t.Errorf("kosong = %q, ingin observed", got)
	}
}

func TestGreyNoiseIPv6Loopback(t *testing.T) {
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("listener IPv6 loopback tidak tersedia: %v", err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, greyNoiseFixtureScanner)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })

	old := greyNoiseBase
	greyNoiseBase = "http://" + ln.Addr().String()
	t.Cleanup(func() { greyNoiseBase = old })

	em := &collectEmitter{}
	out, err := GreyNoiseCommunity().Run(context.Background(), registry.Input{
		TaskID: "t_gn_v6", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"45.155.205.233"}, "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["scanners"] != 1 {
		t.Fatalf("scanners = %d via [::1]", out.Summary.Counters["scanners"])
	}
}

func TestGreyNoiseDeterminism(t *testing.T) {
	withGreyNoise(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, greyNoiseFixtureScanner)
	})
	run := func(order []string) []string {
		em := &collectEmitter{}
		_, err := GreyNoiseCommunity().Run(context.Background(), registry.Input{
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
	a := run([]string{"203.0.113.1", "198.51.100.2", "45.155.205.233"})
	b := run([]string{"45.155.205.233", "203.0.113.1", "198.51.100.2"})
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatalf("dua run berbeda:\n%v\nvs\n%v", a, b)
	}
}

// FuzzGreyNoiseParse: parser JSON + pemetaan state harus tahan input acak.
func FuzzGreyNoiseParse(f *testing.F) {
	f.Add(greyNoiseFixtureScanner)
	f.Add(greyNoiseFixtureRIOT)
	f.Add(greyNoiseFixtureObserved)
	f.Add(`{"ip":"1.2.3.4","noise":"true"}`)
	f.Add(`{"ip":"1.2.3.4","noise":`)
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		data, err := parseGreyNoiseResponse([]byte(s))
		if err != nil {
			return
		}
		switch greyNoiseState(data) {
		case "riot", "scanner", "observed":
		default:
			t.Errorf("state tidak dikenal: %q", greyNoiseState(data))
		}
	})
}
