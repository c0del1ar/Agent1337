package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"path/filepath"
	"strings"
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
	aud, err := audit.Open(dir, db, nil)
	if err != nil {
		t.Fatalf("audit.Open: %v", err)
	}
	m := taskmgr.New(db, dir, nil)
	m.SetSink(nopSink{})
	m.Recover()
	ctx, cancel := context.WithCancel(context.Background())
	m.Start(ctx)
	// Manager HARUS berhenti sebelum DB ditutup: task yang masih berjalan
	// menulis artifact/counters, dan DB tertutup → error lintas test.
	t.Cleanup(func() {
		cancel()
		m.Stop()
		db.Close()
	})
	return New(db, aud, m, nil)
}

type nopSink struct{}

func (nopSink) Emit(string, any) {}

// registerDiscoverHosts sekali saja — Register panic untuk duplicate.
var registerOnce sync.Once

func registerDiscoverHosts() { registerOnce.Do(func() { registry.Register(tools.DiscoverHosts()) }) }

var portScanOnce sync.Once

func registerPortScan() { portScanOnce.Do(func() { registry.Register(tools.PortScan()) }) }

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
	// ValidateParams tidak lagi mengekspansi hostlist — itu tugas
	// finalizeTargets (task-ref + scope). Bentuk string dipertahankan.
	if clean["targets"] != "10.0.0.0/29" {
		t.Fatalf("targets = %v, want raw string", clean["targets"])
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
	g.SetContext(ContextProvider{ScopeList: func() []string { return []string{"127.0.0.0/8"} }})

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
	g.SetContext(ContextProvider{ScopeList: func() []string { return []string{"10.0.0.0/8"} }})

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

func TestScopeDenyByDefault(t *testing.T) {
	g := newTestGateway(t)
	registerDiscoverHosts()

	// Scope kosong → semua ditolak.
	res := g.Execute(context.Background(), "discover_hosts", map[string]any{
		"targets": "10.0.0.1", "method": "tcp",
	}, "", nil)
	if res.Status != "rejected" || !strings.Contains(res.Error, "scope") {
		t.Fatalf("scope kosong = %+v, want rejected scope", res)
	}

	// Isi scope → di luar scope tetap ditolak, di dalam boleh.
	if _, err := g.db.AddScope(context.Background(), "10.0.0.0/24"); err != nil {
		t.Fatalf("AddScope: %v", err)
	}
	g.SetContext(ContextProvider{ScopeList: func() []string {
		entries, _ := g.db.ListScope(context.Background())
		out := make([]string, 0, len(entries))
		for _, e := range entries {
			out = append(out, e.CIDR)
		}
		return out
	}})

	res = g.Execute(context.Background(), "discover_hosts", map[string]any{
		"targets": "10.0.0.5", "method": "tcp", "timeout_ms": 200,
	}, "", nil)
	if res.Status != "ok" {
		t.Fatalf("in-scope = %+v, want ok", res)
	}

	res = g.Execute(context.Background(), "discover_hosts", map[string]any{
		"targets": "192.168.1.1", "method": "tcp",
	}, "", nil)
	if res.Status != "rejected" || !strings.Contains(res.Error, "192.168.1.1") {
		t.Fatalf("out-of-scope = %+v, want rejected dengan host", res)
	}

	// All-or-nothing: satu host luar membatalkan seluruh call.
	res = g.Execute(context.Background(), "discover_hosts", map[string]any{
		"targets": "10.0.0.1,192.168.1.1", "method": "tcp",
	}, "", nil)
	if res.Status != "rejected" {
		t.Fatalf("campuran = %+v, want rejected", res)
	}
}

func TestChainTaskRef(t *testing.T) {
	g := newTestGateway(t)
	registerDiscoverHosts()
	registerPortScan()

	if _, err := g.db.AddScope(context.Background(), "127.0.0.0/8"); err != nil {
		t.Fatalf("AddScope: %v", err)
	}
	g.SetContext(ContextProvider{ScopeList: func() []string { return []string{"127.0.0.0/8"} }})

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

	// Task 1: discover (127.0.0.1 live via refused/dial).
	first := g.Execute(context.Background(), "discover_hosts", map[string]any{
		"targets": "127.0.0.1", "method": "tcp", "probe_port": port, "timeout_ms": 300,
	}, "", nil)
	if first.Status != "ok" {
		t.Fatalf("task1 = %+v", first)
	}
	// Tunggu selesai.
	deadline := time.After(5 * time.Second)
	for {
		row, _ := g.db.GetTask(context.Background(), first.TaskID)
		if row.Status == "completed" || row.Status == "completed_with_errors" || row.Status == "failed" {
			break
		}
		select {
		case <-deadline:
			t.Fatal("task1 timeout")
		case <-time.After(20 * time.Millisecond):
		}
	}

	// Task 2: chain lewat task:<id>.
	second := g.Execute(context.Background(), "port_scan", map[string]any{
		"targets": "task:" + first.TaskID, "ports": "443", "timeout_ms": 200,
	}, "", nil)
	if second.Status != "ok" {
		t.Fatalf("chain = %+v, want ok", second)
	}
	row, _ := g.db.GetTask(context.Background(), second.TaskID)
	var params map[string]any
	_ = json.Unmarshal([]byte(row.Params), &params)
	targets, _ := params["targets"].([]any)
	if len(targets) != 1 || targets[0] != "127.0.0.1" {
		t.Fatalf("params targets = %v, want [127.0.0.1]", params["targets"])
	}
}

func TestChainTaskRefUnfinished(t *testing.T) {
	g := newTestGateway(t)
	registerPortScan()
	g.SetContext(ContextProvider{ScopeList: func() []string { return []string{"127.0.0.0/8"} }})

	res := g.Execute(context.Background(), "port_scan", map[string]any{
		"targets": "task:t_missing", "ports": "443",
	}, "", nil)
	if res.Status != "rejected" || !strings.Contains(res.Error, "tidak ditemukan") {
		t.Fatalf("ref invalid = %+v", res)
	}
}
