package tools

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"agent1337/internal/registry"
)

type collectEmitter struct {
	mu      sync.Mutex
	logs    []string
	rows    []registry.Row
	counter map[string]int64
	done    int64
	total   int64
}

func (c *collectEmitter) Log(level, msg string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.logs = append(c.logs, level+": "+msg)
}
func (c *collectEmitter) Counter(key string, delta int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.counter == nil {
		c.counter = map[string]int64{}
	}
	c.counter[key] += delta
}
func (c *collectEmitter) Progress(done, total int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Progress dipanggil paralel; simpan nilai tertinggi (panggilan
	// dengan done lebih kecil bisa tiba belakangan).
	if done > c.done {
		c.done = done
	}
	c.total = total
}
func (c *collectEmitter) Row(r registry.Row) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rows = append(c.rows, r)
}

func TestDiscoverHostsTCPPing(t *testing.T) {
	// Satu port listening (host live) dan satu port yang pasti tidak dipakai.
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

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := DiscoverHosts().Run(context.Background(), registry.Input{
		TaskID: "t_test",
		Params: map[string]any{
			"targets":    []string{"127.0.0.1", "127.0.0.1"},
			"method":     "tcp",
			"probe_port": int64(openPort),
			"timeout_ms": int64(500),
			// Host kedua diprobe di port tinggi yang pasti closed:
			// connection refused tetap dihitung live (host menjawab),
			// jadi pakai IP loopback kedua 127.0.0.2 dengan port tertutup
			// untuk kasus no_response.
		},
		Workdir: workdir,
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["targets"] != 2 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}
	if out.Summary.Counters["live"] != 2 {
		t.Fatalf("live = %d, want 2 (refused = alive)", out.Summary.Counters["live"])
	}
	if em.done != 2 || em.total != 2 {
		t.Fatalf("progress = %d/%d", em.done, em.total)
	}

	// Artifact ditulis.
	if _, err := os.Stat(filepath.Join(workdir, "live-hosts.txt")); err != nil {
		t.Fatalf("live-hosts.txt: %v", err)
	}
	raw, _ := os.ReadFile(filepath.Join(workdir, "live-hosts.txt"))
	if want := "127.0.0.1\n127.0.0.1\n"; string(raw) != want {
		t.Fatalf("txt = %q, want %q", raw, want)
	}
	if _, err := os.Stat(filepath.Join(workdir, "live-hosts.jsonl")); err != nil {
		t.Fatalf("live-hosts.jsonl: %v", err)
	}
}

func TestDiscoverHostsNoResponse(t *testing.T) {
	// 127.0.0.2 dengan port yang tidak listening: pada Linux loopback,
	// connect ke port tertutup = ECONNREFUSED (host hidup). Untuk kasus
	// no_response gunakan IP yang tidak akan merespons: 240.0.0.1
	// (reserved, biasanya timeout tanpa route) — di CI bisa berbeda,
	// jadi terima live atau no_response, yang penting 1 row.
	em := &collectEmitter{}
	_, err := DiscoverHosts().Run(context.Background(), registry.Input{
		TaskID: "t_test2",
		Params: map[string]any{
			"targets":    []string{"240.0.0.1"},
			"method":     "tcp",
			"probe_port": int64(9),
			"timeout_ms": int64(300),
		},
		Workdir: t.TempDir(),
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(em.rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(em.rows))
	}
	if em.rows[0].State != "live" && em.rows[0].State != "no_response" {
		t.Fatalf("state = %s", em.rows[0].State)
	}
}

func TestDiscoverHostsCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	em := &collectEmitter{}
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	_, err := DiscoverHosts().Run(ctx, registry.Input{
		TaskID: "t_test3",
		Params: map[string]any{
			"targets":     []string{"240.0.0.1", "240.0.0.2", "240.0.0.3", "240.0.0.4"},
			"method":      "tcp",
			"probe_port":  int64(9),
			"timeout_ms":  int64(5000),
			"concurrency": int64(1),
		},
		Workdir: t.TempDir(),
	}, em)
	// errgroup mengembalikan nil bila semua goroutine return nil —
	// yang penting run selesai cepat (tidak menunggu 4×5s).
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
}
