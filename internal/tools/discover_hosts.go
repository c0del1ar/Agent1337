// Package tools berisi implementasi scanner tool. Tool hanya tahu ctx,
// input terstruktur, dan Emitter — tidak tahu Wails, LLM, atau SQLite
// (PLAN/03-TOOLS.md §2).
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"agent1337/internal/registry"
)

// DiscoverHosts mengembalikan definisi tool S1 `discover_hosts`.
func DiscoverHosts() *registry.Tool {
	return &registry.Tool{
		Name:        "discover_hosts",
		Version:     "1.0.0",
		Category:    "discovery",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1018",
		ChainStates: []string{"live"},
		MitreName:   "Remote System Discovery",
		Description: "Find live hosts in a subnet or IP list via ping sweep (ICMP with TCP fallback).",
		MaxTargets:  4096,
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "Subnet (CIDR), IP, or comma/newline separated list of them"},
			{Name: "method", Type: registry.ParamEnum, Enum: []string{"icmp", "tcp", "udp"}, Default: "icmp",
				Description: "Probe method; icmp degrades to tcp without privileges"},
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
		ev.Log("warn", "udp ping not supported in this version; degraded to tcp ping")
		method = "tcp"
	}
	useICMP := method == "icmp"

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
			effective := method
			if useICMP {
				fam6 := isIPv6(ip)
				if (fam6 && !icmp6OK) || (!fam6 && !icmp4OK) {
					effective = "tcp"
				}
			}

			start := time.Now()
			var state string
			var rtt int64
			switch effective {
			case "icmp":
				state, rtt = pingICMP(ctx, ip, timeout)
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

			extra, _ := json.Marshal(map[string]any{"rtt_ms": rtt, "method": effective})
			ev.Row(registry.Row{
				Target: ip, State: state,
				Detail: fmt.Sprintf("%s rtt_ms=%d", method, rtt),
				Extra:  string(extra), DurMS: elapsed,
			})

			mu.Lock()
			rows = append(rows, hostResult{IP: ip, State: state, RTTMS: rtt, Method: method})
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
	if errors.Is(err, syscall.ECONNREFUSED) {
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
