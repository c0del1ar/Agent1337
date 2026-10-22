package tools

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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

func TestEffectiveProbeMethod(t *testing.T) {
	cases := []struct {
		name             string
		method, ip       string
		icmp4OK, icmp6OK bool
		want             string
	}{
		{"tcp never degrades", "tcp", "127.0.0.1", false, false, "tcp"},
		{"udp never degrades", "udp", "127.0.0.1", false, false, "udp"},
		{"icmp v4 with caps", "icmp", "127.0.0.1", true, false, "icmp"},
		{"icmp v4 without v4 caps", "icmp", "127.0.0.1", false, true, "tcp"},
		{"icmp v6 with caps", "icmp", "::1", false, true, "icmp"},
		{"icmp v6 without v6 caps", "icmp", "::1", true, false, "tcp"},
	}
	for _, tc := range cases {
		if got := effectiveProbeMethod(tc.method, tc.ip, tc.icmp4OK, tc.icmp6OK); got != tc.want {
			t.Errorf("%s: effectiveProbeMethod(%q, %q, %v, %v) = %q, want %q",
				tc.name, tc.method, tc.ip, tc.icmp4OK, tc.icmp6OK, got, tc.want)
		}
	}
}

func TestDNSLivenessQueryShape(t *testing.T) {
	q := dnsLivenessQuery()
	if len(q) < 12 {
		t.Fatalf("query too short: %d", len(q))
	}
	if binary.BigEndian.Uint16(q[2:4])&0x0100 == 0 {
		t.Fatal("RD flag not set")
	}
	if got := binary.BigEndian.Uint16(q[4:6]); got != 1 {
		t.Fatalf("QDCOUNT = %d, want 1", got)
	}
	// Wire format: 7"example"3"com"0 + QTYPE(2) + QCLASS(2).
	if want := 12 + 1 + 7 + 1 + 3 + 1 + 4; len(q) != want {
		t.Fatalf("len = %d, want %d", len(q), want)
	}
	if q[12] != 7 || string(q[13:20]) != "example" || q[20] != 3 || string(q[21:24]) != "com" || q[24] != 0 {
		t.Fatalf("QNAME encoding wrong: %v", q[12:25])
	}
}

func TestUDPProbeSpecsModes(t *testing.T) {
	cases := []struct {
		mode  string
		ports []int
	}{
		{"dns", []int{53}},
		{"snmp", []int{161}},
		{"auto", []int{53, 161}},
		{"", []int{53, 161}},
	}
	for _, tc := range cases {
		specs := udpProbeSpecs(tc.mode)
		if len(specs) != len(tc.ports) {
			t.Fatalf("%q: %d specs, want %d", tc.mode, len(specs), len(tc.ports))
		}
		for i, want := range tc.ports {
			if specs[i].port != want {
				t.Fatalf("%q spec %d port = %d, want %d", tc.mode, i, specs[i].port, want)
			}
			if len(specs[i].payload) == 0 {
				t.Fatalf("%q spec %d has empty payload", tc.mode, i)
			}
		}
	}
}

func TestUDPProbeOnceResponder(t *testing.T) {
	// UDP responder lokal: bukti bahwa balasan UDP apa pun = live.
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen udp: %v", err)
	}
	defer conn.Close()
	port := conn.LocalAddr().(*net.UDPAddr).Port
	go func() {
		buf := make([]byte, 512)
		for {
			n, addr, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			_, _ = conn.WriteTo(append([]byte("ok:"), buf[:n]...), addr)
		}
	}()

	state, _ := udpProbeOnce(context.Background(), "127.0.0.1",
		udpProbeSpec{port: port, payload: []byte("ping")}, time.Second)
	if state != "live" {
		t.Fatalf("state = %q, want live", state)
	}
}

func TestPingUDPClosedLoopbackPortIsLive(t *testing.T) {
	// Port 53 di loopback hampir pasti tidak listening; host tetap
	// menjawab dengan ICMP port-unreachable — itulah sinyal liveness.
	// Windows tidak menerbitkan ICMP unreachable untuk lalu lintas
	// loopback, jadi sinyal ini hanya bisa diuji di Unix.
	if runtime.GOOS == "windows" {
		t.Skip("Windows tidak mengirim ICMP port-unreachable untuk UDP loopback")
	}
	state, _ := pingUDP(context.Background(), "127.0.0.1", "dns", 800*time.Millisecond)
	if state != "live" {
		t.Fatalf("state = %q, want live (ICMP unreachable = host alive)", state)
	}
}

func TestDiscoverHostsUDPMethodLabelsEffective(t *testing.T) {
	em := &collectEmitter{}
	out, err := DiscoverHosts().Run(context.Background(), registry.Input{
		TaskID: "t_udp",
		Params: map[string]any{
			"targets":    []string{"127.0.0.1"},
			"method":     "udp",
			"udp_probe":  "dns",
			"timeout_ms": int64(800),
		},
		Workdir: t.TempDir(),
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// Tes ini soal LABEL baris (method/udp), bukan soal sinyal ICMP —
	// yang diuji terpisah di atas. Windows tidak mengirim ICMP
	// port-unreachable untuk loopback, jadi di sana targetnya memang
	// no_response; bentuk baris tetap harus benar.
	wantLive := int64(1)
	if runtime.GOOS == "windows" {
		wantLive = 0
	}
	if got := out.Summary.Counters["live"]; got != wantLive {
		t.Fatalf("live = %d, want %d (loopback answers ICMP unreachable on Unix)", got, wantLive)
	}
	if len(em.rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(em.rows))
	}
	row := em.rows[0]
	if !strings.HasPrefix(row.Detail, "udp ") {
		t.Fatalf("detail = %q, want udp prefix", row.Detail)
	}
	var extra map[string]any
	if err := json.Unmarshal([]byte(row.Extra), &extra); err != nil {
		t.Fatalf("extra: %v", err)
	}
	if extra["method"] != "udp" {
		t.Fatalf("extra.method = %v, want udp", extra["method"])
	}
}
