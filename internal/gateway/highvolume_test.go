package gateway

import (
	"context"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"agent1337/internal/audit"
	"agent1337/internal/registry"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
)

// TestHighVolumeExpansion menguji ekspansi hostlist besar (4096 IP) —
// risiko "volume event membeku webview" (PLAN/08 §4) dimulai dari sini:
// validasi + scope untuk /20 harus selesai cepat dan benar.
func TestHighVolumeExpansion(t *testing.T) {
	hosts, err := ParseHostlist("10.10.0.0/20", 4096) // 4094 usable
	if err != nil {
		t.Fatalf("ParseHostlist /20: %v", err)
	}
	if len(hosts) != 4094 {
		t.Fatalf("hosts = %d, want 4094", len(hosts))
	}
}

func TestHighVolumeScopeCheckPerformance(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()
	aud, _ := audit.Open(dir, db, nil)
	m := taskmgr.New(db, dir, nil)
	m.SetSink(nopSink{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.Start(ctx)
	defer m.Stop()

	registerDiscoverHosts()
	g := New(db, aud, m, nil)
	g.SetContext(ContextProvider{ScopeList: func() []string {
		return []string{"10.0.0.0/8", "192.168.0.0/16", "172.16.0.0/12", "127.0.0.0/8"}
	}})

	// Ukur fase validasi+scope (bottleneck yang kita jaga), tanpa
	// men-submit task nyata: 4094 dial ke jaringan tak dikenal bukan
	// objek test ini dan membuat suite lambat/bergantung OS.
	tool, _ := registry.Get("discover_hosts")
	clean, err := ValidateParams(tool, map[string]any{
		"targets": "10.200.0.0/20", "method": "tcp", "timeout_ms": 100,
		"concurrency": int64(512),
	})
	if err != nil {
		t.Fatalf("ValidateParams: %v", err)
	}
	start := time.Now()
	if err := g.finalizeTargets(ctx, tool, clean); err != nil {
		t.Fatalf("finalizeTargets: %v", err)
	}
	elapsed := time.Since(start)
	hosts, _ := clean["targets"].([]string)
	if len(hosts) != 4094 {
		t.Fatalf("hosts = %d, want 4094", len(hosts))
	}
	if elapsed > 2*time.Second {
		t.Fatalf("validasi+scope 4094 host terlalu lambat: %v", elapsed)
	}
	t.Logf("4094 host validated (parse+scope) in %v", elapsed)
}

// TestEventVolumeContract memverifikasi kontrak batching task manager
// pada volume tinggi: ribuan baris hasil tidak menghasilkan ribuan event
// (PLAN/01 §7, PLAN/04 §5).
func TestEventVolumeContract(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()
	aud, _ := audit.Open(dir, db, nil)

	sink := &countingSink{}
	m := taskmgr.New(db, dir, nil)
	m.SetSink(sink)
	m.Recover()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.Start(ctx)
	defer m.Stop()

	registerDiscoverHosts()
	g := New(db, aud, m, nil)
	g.SetContext(ContextProvider{ScopeList: func() []string { return []string{"127.0.0.0/8"} }})

	// Server dummy menerima koneksi (semua live) → menghasilkan banyak row.
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port

	res := g.Execute(context.Background(), "discover_hosts", map[string]any{
		"targets": "127.0.0.0/26", // 62 host
		"method":  "tcp", "probe_port": port, "timeout_ms": 200, "concurrency": int64(64),
	}, "", nil)
	if res.Status != "ok" {
		t.Fatalf("Execute = %+v", res)
	}

	deadline := time.After(5 * time.Second)
	for {
		row, _ := db.GetTask(context.Background(), res.TaskID)
		if row.Status == "completed" || row.Status == "completed_with_errors" || row.Status == "failed" {
			break
		}
		select {
		case <-deadline:
			t.Fatal("timeout")
		case <-time.After(20 * time.Millisecond):
		}
	}
	time.Sleep(300 * time.Millisecond) // izinkan batch terakhir flush

	// Kontrak: baris hasil ditulis penuh, tapi event progress/log jauh
	// lebih sedikit dari jumlah baris.
	rows, _ := db.CountResults(context.Background(), res.TaskID, "")
	if rows < 50 {
		t.Fatalf("rows = %d, want ~62", rows)
	}
	if got := sink.count("task:progress"); got > 6 {
		t.Fatalf("task:progress = %d, want ≤6 (batch 200ms)", got)
	}
	if got := sink.count("task:log"); got > 6 {
		t.Fatalf("task:log = %d, want ≤6 (batch 200ms)", got)
	}
	t.Logf("rows=%d progress_events=%d log_events=%d", rows, sink.count("task:progress"), sink.count("task:log"))
}

type countingSink struct {
	mu     sync.Mutex
	counts map[string]int
}

func (s *countingSink) Emit(event string, payload any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.counts == nil {
		s.counts = map[string]int{}
	}
	s.counts[event]++
}

func (s *countingSink) count(event string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.counts[event]
}
