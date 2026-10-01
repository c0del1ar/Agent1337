package gateway

import (
	"context"
	"fmt"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"agent1337/internal/audit"
	"agent1337/internal/registry"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
	"agent1337/internal/tools"
)

func newTestGateway(t *testing.T) *Gateway {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	aud, err := audit.Open(dir, db, nil)
	if err != nil {
		t.Fatalf("audit.Open: %v", err)
	}
	m := taskmgr.New(db, dir, nil)
	m.SetSink(nopSink{})
	m.Recover()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	m.Start(ctx)
	return New(db, aud, m, nil)
}

type nopSink struct{}

func (nopSink) Emit(string, any) {}

// registerDiscoverHosts sekali saja — Register panic untuk duplicate.
var registerOnce sync.Once

func registerDiscoverHosts() { registerOnce.Do(func() { registry.Register(tools.DiscoverHosts()) }) }

func TestParseHostlist(t *testing.T) {
	hosts, err := ParseHostlist("192.168.1.0/30, 10.0.0.1\n# comment\n10.0.0.1", 4096)
	if err != nil {
		t.Fatalf("ParseHostlist: %v", err)
	}
	// /30 usable = 2 (skip network+broadcast), dedup 10.0.0.1.
	want := map[string]bool{"192.168.1.1": true, "192.168.1.2": true, "10.0.0.1": true}
	if len(hosts) != len(want) {
		t.Fatalf("hosts = %v, want %v", hosts, want)
	}
	for _, h := range hosts {
		if !want[h] {
			t.Fatalf("host tak diharapkan: %s", h)
		}
	}
}

func TestParseHostlistCaps(t *testing.T) {
	if _, err := ParseHostlist("10.0.0.0/16", 1000); err == nil {
		t.Fatal("ekspansi /16 dengan cap 1000 harus ditolak")
	}
	if _, err := ParseHostlist("10.0.0.0/15", 0); err == nil {
		t.Fatal("/15 harus ditolak (terlalu lebar)")
	}
}

func TestValidateParams(t *testing.T) {
	tool := tools.DiscoverHosts()

	clean, err := ValidateParams(tool, map[string]any{"targets": "10.0.0.0/29"})
	if err != nil {
		t.Fatalf("ValidateParams: %v", err)
	}
	if len(clean["targets"].([]string)) != 6 {
		t.Fatalf("targets = %v, want 6 usable", clean["targets"])
	}
	if clean["method"] != "icmp" {
		t.Fatalf("default method = %v", clean["method"])
	}
	if clean["timeout_ms"] != int64(1000) {
		t.Fatalf("default timeout = %v", clean["timeout_ms"])
	}

	if _, err := ValidateParams(tool, map[string]any{}); err == nil {
		t.Fatal("targets wajib")
	}
	if _, err := ValidateParams(tool, map[string]any{
		"targets": "10.0.0.1", "bogus": 1,
	}); err == nil {
		t.Fatal("param tak dikenal harus ditolak")
	}
	if _, err := ValidateParams(tool, map[string]any{
		"targets": "10.0.0.1", "method": "arp",
	}); err == nil {
		t.Fatal("enum tidak valid harus ditolak")
	}
	if _, err := ValidateParams(tool, map[string]any{
		"targets": "10.0.0.1", "timeout_ms": 99999,
	}); err == nil {
		t.Fatal("timeout di atas max harus ditolak")
	}
	if _, err := ValidateParams(tool, map[string]any{
		"targets": "10.0.0.1", "concurrency": "64",
	}); err != nil {
		t.Fatalf("concurrency sebagai string harus diterima: %v", err)
	}
}

func TestExecuteSubmitsTaskAndAudits(t *testing.T) {
	g := newTestGateway(t)
	registerDiscoverHosts()

	// Server dummy lokal: TCP ping ke sana harus "live".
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

	port := ln.Addr().(*net.TCPAddr).Port
	res := g.Execute(context.Background(), "discover_hosts", map[string]any{
		"targets":    "127.0.0.1",
		"probe_port": port,
		"method":     "tcp",
		"timeout_ms": 500,
	}, "", nil)
	if res.Status != "ok" || res.TaskID == "" {
		t.Fatalf("Execute = %+v", res)
	}

	// Tunggu task selesai, cek hasil live.
	db := g.db
	deadline := time.After(5 * time.Second)
	for {
		task, _ := db.GetTask(context.Background(), res.TaskID)
		if task.Status == "completed" || task.Status == "failed" {
			if task.Status != "completed" {
				t.Fatalf("task status = %s", task.Status)
			}
			break
		}
		select {
		case <-deadline:
			t.Fatalf("timeout menunggu task; status terakhir %s", task.Status)
		case <-time.After(20 * time.Millisecond):
		}
	}
	rows, _ := db.QueryResults(context.Background(), res.TaskID, "", 0, 10)
	if len(rows) != 1 || rows[0].State != "live" {
		t.Fatalf("rows = %+v, want 1 live", rows)
	}

	// Audit: invoke tercatat.
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM audit WHERE event = 'tool.invoke'`).Scan(&n)
	if n != 1 {
		t.Fatalf("audit invoke rows = %d", n)
	}
}

func TestExecuteRejectsInvalid(t *testing.T) {
	g := newTestGateway(t)
	registerDiscoverHosts()

	res := g.Execute(context.Background(), "discover_hosts", map[string]any{}, "", nil)
	if res.Status != "rejected" || res.Error == "" {
		t.Fatalf("Execute = %+v, want rejected", res)
	}
	res = g.Execute(context.Background(), "tidak_ada", map[string]any{}, "", nil)
	if res.Status != "rejected" {
		t.Fatalf("unknown tool = %+v, want rejected", res)
	}
	var n int
	_ = g.db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM audit WHERE event = 'tool.reject'`)).Scan(&n)
	if n != 2 {
		t.Fatalf("audit reject rows = %d, want 2", n)
	}
}
