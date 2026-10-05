package tools

// Full IPv6 (PLAN/08 post-MVP): rantai target IPv6 harus jalan ujung ke
// ujung — ICMPv6 discovery, TCP scan, HTTP probe, dan ekstraksi IOC —
// dengan bentuk kanonik yang konsisten. Semua test memakai loopback ::1
// (deterministik, tanpa jaringan luar).

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

// startV6Server mengangkat listener IPv6 loopback di port acak.
func startV6Server(t *testing.T, handler http.Handler) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("listener IPv6 loopback tidak tersedia: %v", err)
	}
	if handler != nil {
		srv := &http.Server{Handler: handler}
		go srv.Serve(l)
		t.Cleanup(func() { srv.Close() })
	}
	t.Cleanup(func() { l.Close() })
	return l
}

func TestPortScanIPv6Target(t *testing.T) {
	l := startV6Server(t, nil)
	_, port, _ := net.SplitHostPort(l.Addr().String())

	out, err := PortScan().Run(context.Background(), registry.Input{
		TaskID: "t_v6_scan", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":     []string{"::1"},
			"ports":       port,
			"timeout_ms":  500,
			"concurrency": 4,
		},
	}, &collectEmitter{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["open_ports"] != 1 {
		t.Fatalf("open_ports = %d, ingin 1 (port listener di ::1)", out.Summary.Counters["open_ports"])
	}
}

func TestHTTPProbeIPv6Target(t *testing.T) {
	l := startV6Server(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "hello v6")
	}))
	addr := l.Addr().String() // "[::1]:port"
	host := strings.Trim(addr, "[]")
	port := host[strings.LastIndex(host, ":")+1:]

	out, err := HTTPProbe().Run(context.Background(), registry.Input{
		TaskID: "t_v6_probe", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    []string{"::1"},
			"ports":      port,
			"timeout_ms": 3000,
		},
	}, &collectEmitter{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["responded"] != 1 {
		t.Fatalf("responded = %d, ingin 1 (HTTP di [::1])", out.Summary.Counters["responded"])
	}
}

func TestDiscoverHostsTCPPingIPv6(t *testing.T) {
	// TCP ping ke port tertutup di loopback = RST cepat = "live".
	out, err := DiscoverHosts().Run(context.Background(), registry.Input{
		TaskID: "t_v6_disc", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    []string{"::1"},
			"method":     "tcp",
			"probe_port": 44345,
			"timeout_ms": 800,
		},
	}, &collectEmitter{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["live"] != 1 {
		t.Fatalf("live = %d, ingin 1 (loopback v6 menjawab RST)", out.Summary.Counters["live"])
	}
}

func TestIOCExtractIPv6(t *testing.T) {
	dir := t.TempDir()
	sample := filepath.Join(dir, "log.txt")
	body := "beacon dari 2001:db8:0:0:0:0:0:1 ke ::1, cadangan ::ffff:192.168.1.5; jam 12:34:56 bukan IP; full 2001:0db8:0000:0000:0000:0000:0000:0001 duplikat bentuk lain.\n"
	if err := os.WriteFile(sample, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	workdir := t.TempDir()
	out, err := IOCExtract().Run(context.Background(), registry.Input{
		TaskID: "t_v6_ioc", Workdir: workdir,
		Params: map[string]any{"sample": sample},
	}, &collectEmitter{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["ioc_unique"] < 3 {
		t.Fatalf("ioc_unique = %d, ingin >= 3", out.Summary.Counters["ioc_unique"])
	}
	raw, err := os.ReadFile(filepath.Join(workdir, "iocs.json"))
	if err != nil {
		t.Fatal(err)
	}
	ips := string(raw)
	if !strings.Contains(ips, "2001:db8::1") {
		t.Errorf("iocs.json tidak memuat bentuk kanonik 2001:db8::1: %s", ips)
	}
	if !strings.Contains(ips, "\"::1\"") {
		t.Errorf("iocs.json tidak memuat ::1: %s", ips)
	}
	// Bentuk full dan kompresi dari alamat sama → kanonik jadi satu.
	if c := strings.Count(ips, "2001:db8::1"); c != 1 {
		t.Errorf("2001:db8::1 muncul %d kali, ingin 1 (dedup kanonik)", c)
	}
	// 12:34:56 bukan IP.
	if strings.Contains(ips, "12:34:56") {
		t.Errorf("jam bocor sebagai IOC: %s", ips)
	}
	// v4-mapped ::ffff:192.168.1.5 kanonik Go-nya 192.168.1.5 — sama
	// host dengan alamat v4, jadi wajar berbentuk dotted-quad.
	if !strings.Contains(ips, "192.168.1.5") {
		t.Errorf("v4-mapped hilang: %s", ips)
	}
}

func TestServiceBannerIPv6(t *testing.T) {
	// Server yang mengirim greeting segera — banner harus ter-grab dari
	// target IPv6.
	l := startV6Server(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	// Ganti handler HTTP dengan raw TCP yang menulis greeting.
	l.Close()
	raw, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("listener IPv6 loopback tidak tersedia: %v", err)
	}
	go func() {
		for {
			conn, err := raw.Accept()
			if err != nil {
				return
			}
			conn.Write([]byte("banner-v6 ready\n"))
			conn.Close()
		}
	}()
	t.Cleanup(func() { raw.Close() })
	_, port, _ := net.SplitHostPort(raw.Addr().String())

	out, err := ServiceBanner().Run(context.Background(), registry.Input{
		TaskID: "t_v6_banner", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    []string{"::1"},
			"ports":      port,
			"timeout_ms": 2000,
		},
	}, &collectEmitter{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["grabbed"] != 1 {
		t.Fatalf("grabbed = %d, ingin 1 (banner dari ::1)", out.Summary.Counters["grabbed"])
	}
}
