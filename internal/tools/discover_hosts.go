// Package tools berisi implementasi scanner tool. Tool hanya tahu ctx,
// input terstruktur, dan Emitter — tidak tahu Wails, LLM, atau SQLite
// (PLAN/03-TOOLS.md §2).
package tools

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"agent1337/internal/registry"
)

// DiscoverHosts mengembalikan definisi tool S1 `discover_hosts`.
func DiscoverHosts() *registry.Tool {
	return &registry.Tool{
		Name:        "discover_hosts",
		Version:     "1.1.0",
		Category:    "discovery",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1018",
		ChainStates: []string{"live"},
		MitreName:   "Remote System Discovery",
		Description: "Find live hosts in a subnet or IP list via ping sweep: ICMP (TCP fallback without privileges), TCP connect, or UDP probes (DNS :53 / SNMP :161). Any UDP response — including ICMP port-unreachable — proves the host is live.",
		MaxTargets:  4096,
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "Subnet (CIDR), IP, or comma/newline separated list of them"},
			{Name: "method", Type: registry.ParamEnum, Enum: []string{"icmp", "tcp", "udp"}, Default: "icmp",
				Description: "Probe method; icmp degrades to tcp without privileges"},
			{Name: "udp_probe", Type: registry.ParamEnum, Enum: []string{"auto", "dns", "snmp"}, Default: "auto",
				Description: "UDP probe payload when method=udp: auto tries DNS :53 then SNMP :161, or pin one"},
			{Name: "probe_port", Type: registry.ParamInt, Default: int64(44345), Min: i64(1), Max: i64(65535),
				Description: "TCP port used for tcp ping"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(1000), Min: i64(100), Max: i64(10000),
				Description: "Per-host probe timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(runtime.NumCPU() * 2), Min: i64(1), Max: i64(512),
				Description: "Parallel probes"},
		},
		Run: runDiscoverHosts,
	}
}

func i64(v int64) *int64 { return &v }

func runDiscoverHosts(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, _ := in.Params["targets"].([]string)
	method := strParam(in.Params, "method", "icmp")
	udpProbe := strParam(in.Params, "udp_probe", "auto")
	probePort := int(intParam(in.Params, "probe_port", 44345))
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 1000)) * time.Millisecond
	conc := int(intParam(in.Params, "concurrency", int64(runtime.NumCPU()*2)))

	// Perilaku privilege (PLAN/03 S1): tanpa capability raw socket,
	// ICMP degrade ke TCP ping — dicatat di task log, bukan silent.
	// Kapabilitas ICMP PER KELUARGA (PLAN/08 post-MVP full IPv6):
	// host bisa punya icmp4 tanpa icmp6 — target v6 tetap di-ping ICMP
	// kalau socket v6 ada, dan sebaliknya.
	icmp4OK, icmp6OK := icmpCaps()
	if method == "icmp" && !icmp4OK && !icmp6OK {
		ev.Log("warn", "icmp unavailable without privileges; degraded to tcp ping")
		method = "tcp"
	}
	if method == "udp" {
		ev.Log("info", fmt.Sprintf("udp probe mode: %s (a closed port still proves liveness via ICMP unreachable)", udpProbe))
	}

	total := int64(len(targets))
	ev.Progress(0, total)

	var done, live, noResp, errs atomic.Int64
	var mu sync.Mutex
	rows := make([]hostResult, 0, len(targets))

	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)

	for _, ip := range targets {
		if ctx.Err() != nil {
			break
		}
		g.Go(func() error {
			defer func() {
				d := done.Add(1)
				ev.Progress(d, total)
			}()

			// Metode efektif per target: keluarga alamat menentukan
			// socket ICMP mana yang dipakai; tanpa kapabilitas keluarga
			// itu, target didegrade ke TCP ping satu per satu.
			effective := effectiveProbeMethod(method, ip, icmp4OK, icmp6OK)

			start := time.Now()
			var state string
			var rtt int64
			switch effective {
			case "icmp":
				state, rtt = pingICMP(ctx, ip, timeout)
			case "udp":
				state, rtt = pingUDP(ctx, ip, udpProbe, timeout)
			default:
				state, rtt = pingTCP(ctx, ip, probePort, timeout)
			}
			if ctx.Err() != nil {
				return nil // dibatalkan: jangan polusi hasil
			}

			elapsed := time.Since(start).Milliseconds()
			switch state {
			case "live":
				live.Add(1)
			case "no_response":
				noResp.Add(1)
			default:
				errs.Add(1)
			}
			ev.Counter(state, 1)

			// effective, bukan method: pada host yang didegrade per
			// keluarga, label harus mencerminkan probe yang benar-benar
			// dikirim (Extra sudah melaporkannya; Detail kini konsisten).
			extra, _ := json.Marshal(map[string]any{"rtt_ms": rtt, "method": effective})
			ev.Row(registry.Row{
				Target: ip, State: state,
				Detail: fmt.Sprintf("%s rtt_ms=%d", effective, rtt),
				Extra:  string(extra), DurMS: elapsed,
			})

			mu.Lock()
			rows = append(rows, hostResult{IP: ip, State: state, RTTMS: rtt, Method: effective})
			mu.Unlock()
			return nil
		})
	}
	runErr := g.Wait()

	// Artifact: live-hosts.txt (input tool lain) + live-hosts.jsonl.
	refs, artErr := writeDiscoverArtifacts(in.Workdir, rows)
	if artErr != nil {
		ev.Log("error", "failed writing artifacts: "+artErr.Error())
		return registry.Output{}, artErr
	}

	counters := map[string]int64{
		"targets":     total,
		"live":        live.Load(),
		"no_response": noResp.Load(),
		"errors":      errs.Load(),
	}
	var samples []string
	for _, r := range rows {
		if r.State == "live" && len(samples) < 20 {
			samples = append(samples, r.IP)
		}
	}

	ev.Log("info", fmt.Sprintf("discovery finished: %d live of %d targets", live.Load(), total))
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "discover_hosts", Counters: counters, Samples: samples,
		},
		Artifacts: refs,
	}, runErr
}

type hostResult struct {
	IP     string `json:"ip"`
	State  string `json:"state"`
	RTTMS  int64  `json:"rtt_ms"`
	Method string `json:"method"`
}

// isIPv6 melapor apakah string alamat adalah IP keluarga v6.
func isIPv6(s string) bool {
	ip := net.ParseIP(s)
	return ip != nil && ip.To4() == nil
}

func writeDiscoverArtifacts(workdir string, rows []hostResult) ([]registry.ArtifactRef, error) {
	sort.Slice(rows, func(i, j int) bool { return rows[i].IP < rows[j].IP })

	txtPath := filepath.Join(workdir, "live-hosts.txt")
	jsonlPath := filepath.Join(workdir, "live-hosts.jsonl")

	var txt []byte
	live := int64(0)
	for _, r := range rows {
		if r.State == "live" {
			txt = append(txt, []byte(r.IP+"\n")...)
			live++
		}
	}
	if err := os.WriteFile(txtPath, txt, 0o644); err != nil {
		return nil, err
	}

	jsonl, err := os.Create(jsonlPath)
	if err != nil {
		return nil, err
	}
	defer jsonl.Close()
	enc := json.NewEncoder(jsonl)
	for _, r := range rows {
		if err := enc.Encode(r); err != nil {
			return nil, err
		}
	}

	infoTxt, _ := os.Stat(txtPath)
	infoJSON, _ := os.Stat(jsonlPath)
	return []registry.ArtifactRef{
		{Name: "live-hosts.txt", Kind: "text", Entries: live, SizeBytes: fileSize(infoTxt)},
		{Name: "live-hosts.jsonl", Kind: "jsonl", Entries: int64(len(rows)), SizeBytes: fileSize(infoJSON)},
	}, nil
}

func fileSize(fi os.FileInfo) int64 {
	if fi == nil {
		return 0
	}
	return fi.Size()
}

// effectiveProbeMethod menurunkan metode probe yang benar-benar dipakai
// untuk satu target. ICMP butuh socket per keluarga alamat: host bisa
// punya icmp4 tanpa icmp6 dan sebaliknya, jadi target yang keluarganya
// tidak punya socket didegrade ke TCP satu per satu. UDP tidak butuh
// privilege sehingga tidak pernah didegrade.
func effectiveProbeMethod(method, ip string, icmp4OK, icmp6OK bool) string {
	if method != "icmp" {
		return method
	}
	fam6 := isIPv6(ip)
	if (fam6 && !icmp6OK) || (!fam6 && !icmp4OK) {
		return "tcp"
	}
	return "icmp"
}

// udpProbeSpec adalah satu payload probe UDP untuk membuktikan host
// hidup. Isi payload tidak perlu valid bagi target: host hidup yang
// port-nya tertutup tetap menjawab ICMP port-unreachable (yang di
// connected socket muncul sebagai ECONNREFUSED/ECONNRESET). Payload
// nyata hanya dipakai agar layanan yang memang terbuka ikut menjawab.
type udpProbeSpec struct {
	port    int
	payload []byte
}

// udpProbeSpecs memilih probe sesuai mode manifest. "auto" mencoba DNS
// :53 lalu SNMP :161 — dua port yang paling sering terbuka di jaringan.
func udpProbeSpecs(mode string) []udpProbeSpec {
	dns := udpProbeSpec{port: 53, payload: dnsLivenessQuery()}
	snmp := udpProbeSpec{
		port: 161,
		payload: buildGetNextRequest("public",
			uint32(time.Now().UnixNano())&0x7fffffff,
			[]uint64{1, 3, 6, 1, 2, 1, 1, 1, 0}), // sysDescr.0
	}
	switch mode {
	case "dns":
		return []udpProbeSpec{dns}
	case "snmp":
		return []udpProbeSpec{snmp}
	default:
		return []udpProbeSpec{dns, snmp}
	}
}

// dnsLivenessQuery menyusun query A standar untuk example.com. Query
// apa pun sah — server DNS hidup menjawab (termasuk NXDOMAIN), dan
// server tanpa layanan DNS tetap membuktikan liveness lewat ICMP.
func dnsLivenessQuery() []byte {
	b := make([]byte, 12, 32)
	binary.BigEndian.PutUint16(b[0:2], uint16(time.Now().UnixNano())) // ID
	binary.BigEndian.PutUint16(b[2:4], 0x0100)                        // RD
	binary.BigEndian.PutUint16(b[4:6], 1)                             // QDCOUNT
	for _, label := range strings.Split("example.com", ".") {
		b = append(b, byte(len(label)))
		b = append(b, label...)
	}
	b = append(b, 0, 0, 1, 0, 1) // root, QTYPE=A, QCLASS=IN
	return b
}

// pingUDP membuktikan liveness lewat UDP. Tiga sinyal dihitung hidup:
// balasan UDP apa pun, ICMP port-unreachable (ECONNREFUSED di Unix,
// WSAECONNRESET di Windows), dan — pada mode auto — salah satu probe
// menjawab. Timeout di semua probe = no_response; error socket di
// semua probe = error (mis. tidak ada route).
func pingUDP(ctx context.Context, ip, mode string, timeout time.Duration) (string, int64) {
	specs := udpProbeSpecs(mode)
	per := timeout / time.Duration(len(specs))
	if per < 50*time.Millisecond {
		per = 50 * time.Millisecond
	}
	start := time.Now()
	sawError := false
	for _, spec := range specs {
		state, rtt := udpProbeOnce(ctx, ip, spec, per)
		switch state {
		case "live", "canceled":
			return state, rtt
		case "error":
			sawError = true
		}
	}
	if sawError {
		return "error", time.Since(start).Milliseconds()
	}
	return "no_response", time.Since(start).Milliseconds()
}

func udpProbeOnce(ctx context.Context, ip string, spec udpProbeSpec, timeout time.Duration) (string, int64) {
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "udp", net.JoinHostPort(ip, strconv.Itoa(spec.port)))
	if err != nil {
		if ctx.Err() != nil {
			return "canceled", 0
		}
		return "error", 0
	}
	defer conn.Close()
	// Batalkan Read yang sedang menunggu bila ctx dibatalkan.
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()

	start := time.Now()
	_ = conn.SetDeadline(time.Now().Add(timeout))
	if _, err := conn.Write(spec.payload); err != nil {
		if ctx.Err() != nil {
			return "canceled", 0
		}
		if isConnRefused(err) || isConnReset(err) {
			return "live", time.Since(start).Milliseconds()
		}
		return "error", 0
	}
	buf := make([]byte, 512)
	if _, err := conn.Read(buf); err != nil {
		if ctx.Err() != nil {
			return "canceled", 0
		}
		var nerr net.Error
		if errors.As(err, &nerr) && nerr.Timeout() {
			return "no_response", time.Since(start).Milliseconds()
		}
		// ICMP port-unreachable: host menjawab → hidup.
		if isConnRefused(err) || isConnReset(err) {
			return "live", time.Since(start).Milliseconds()
		}
		return "no_response", time.Since(start).Milliseconds()
	}
	return "live", time.Since(start).Milliseconds()
}

// pingTCP melakukan TCP ping: connect sukses ATAU connection refused
// berarti host hidup (menjawab RST); timeout/unreachable = no_response.
func pingTCP(ctx context.Context, ip string, port int, timeout time.Duration) (string, int64) {
	start := time.Now()
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
	rtt := time.Since(start).Milliseconds()
	if err == nil {
		conn.Close()
		return "live", rtt
	}
	if ctx.Err() != nil {
		return "canceled", rtt
	}
	var nerr net.Error
	if errors.As(err, &nerr) && nerr.Timeout() {
		return "no_response", rtt
	}
	if isConnRefused(err) {
		return "live", rtt
	}
	return "no_response", rtt
}

func strParam(params map[string]any, key, def string) string {
	if v, ok := params[key].(string); ok && v != "" {
		return v
	}
	return def
}

func intParam(params map[string]any, key string, def int64) int64 {
	switch v := params[key].(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	}
	return def
}
