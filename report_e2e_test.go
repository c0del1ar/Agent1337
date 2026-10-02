package main

import (
	"net"
	"os"
	"strings"
	"testing"
)

// TestTaskExportReport: discover → export HTML → pastikan laporan
// memuat data nyata (tool, status, counter, target).
func TestTaskExportReport(t *testing.T) {
	app, db, _, _ := newE2EApp(t)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			c, e := ln.Accept()
			if e != nil {
				return
			}
			c.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port

	res := app.DevRunTool("discover_hosts", map[string]any{
		"targets": "127.0.0.1", "method": "tcp", "probe_port": port, "timeout_ms": 300,
	})
	if res.Status != "ok" {
		t.Fatalf("discover = %+v", res)
	}
	waitTerminal(t, db, res.TaskID)

	path, err := app.TaskExportReport(res.TaskID)
	if err != nil {
		t.Fatalf("TaskExportReport: %v", err)
	}
	if path == "" {
		t.Fatal("path kosong (dialog tidak tersedia di test — wails runtime)")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	htmlStr := string(data)
	for _, want := range []string{"Discover Hosts", "Summary", "Parameters", "Results", "127.0.0.1", "completed"} {
		if !strings.Contains(htmlStr, want) {
			t.Fatalf("laporan tidak memuat %q", want)
		}
	}
}
