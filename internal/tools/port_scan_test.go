package tools

import (
	"context"
	"net"
	"testing"

	"agent1337/internal/registry"
)

func TestParsePortSpec(t *testing.T) {
	ports, err := ParsePortSpec("top100")
	if err != nil || len(ports) != 100 {
		t.Fatalf("top100 = %d ports, err %v", len(ports), err)
	}
	ports, err = ParsePortSpec("1000") // tidak ada di kurasi → tetap valid single port
	if err != nil || len(ports) != 1 || ports[0] != 1000 {
		t.Fatalf("single port = %v, %v", ports, err)
	}
	ports, err = ParsePortSpec("443,80,443,9000-9002")
	if err != nil || len(ports) != 5 {
		t.Fatalf("mix = %v, %v", ports, err)
	}
	if ports[0] != 80 || ports[1] != 443 {
		t.Fatalf("harus terurut: %v", ports)
	}
	if _, err := ParsePortSpec("70000"); err == nil {
		t.Fatal("port > 65535 harus ditolak")
	}
	if _, err := ParsePortSpec("100-50"); err == nil {
		t.Fatal("range terbalik harus ditolak")
	}
	if _, err := ParsePortSpec("0"); err == nil {
		t.Fatal("port 0 harus ditolak")
	}
}

func TestPortScanOpenAndClosed(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()
	openPort := ln.Addr().(*net.TCPAddr).Port

	// Port kedua: cari port yang pasti closed di loopback (refused).
	closedPort := findClosedLoopbackPort(t)

	em := &collectEmitter{}
	out, err := PortScan().Run(context.Background(), registry.Input{
		TaskID: "t_ps",
		Params: map[string]any{
			"targets":     []string{"127.0.0.1"},
			"ports":       "",
			"timeout_ms":  int64(500),
			"concurrency": int64(16),
		},
		Workdir: t.TempDir(),
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// ports kosong → ParsePortSpec dipanggil dengan default "top1000";
	// tapi Run menerima "" → parse default → 1000 port. Cukup cek open.
	if out.Summary.Counters["open_ports"] != 1 {
		t.Fatalf("open_ports = %d, want 1", out.Summary.Counters["open_ports"])
	}
	if em.rows[0].Port != int64(openPort) {
		t.Fatalf("row port = %d, want %d", em.rows[0].Port, openPort)
	}

	// Scan eksplisit dua port: open + closed.
	em2 := &collectEmitter{}
	_, err = PortScan().Run(context.Background(), registry.Input{
		TaskID: "t_ps2",
		Params: map[string]any{
			"targets":     []string{"127.0.0.1"},
			"ports":       fmtPorts(openPort, closedPort),
			"timeout_ms":  int64(500),
			"concurrency": int64(8),
		},
		Workdir: t.TempDir(),
	}, em2)
	if err != nil {
		t.Fatalf("Run2: %v", err)
	}
	if em2.counter["open"] != 1 || em2.counter["closed"] != 1 {
		t.Fatalf("counters = %v", em2.counter)
	}
}
