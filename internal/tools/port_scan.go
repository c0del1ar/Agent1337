package tools

import (
	"bufio"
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
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"agent1337/internal/registry"
)

// PortScan mengembalikan definisi tool S2 `port_scan`.
func PortScan() *registry.Tool {
	return &registry.Tool{
		Name:        "port_scan",
		Version:     "1.0.0",
		Category:    "service",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1046",
		ChainStates: []string{"open"},
		MitreName:   "Network Service Discovery",
		Description: "Scan TCP ports on a list of hosts (connect scan). Use discover_hosts first to find live hosts.",
		MaxTargets:  512,
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "Hosts/CIDR to scan; may also reference a previous task with task:<task_id>"},
			{Name: "ports", Type: registry.ParamString, Default: "top1000",
				Description: "Port spec: top100, top1000, full, range like 1-1024, or comma list like 22,80,443"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(1500), Min: i64(100), Max: i64(10000),
				Description: "Per-connection timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(runtime.NumCPU() * 2), Min: i64(1), Max: i64(1024),
				Description: "Parallel connections"},
		},
		Run: runPortScan,
	}
}

// ParsePortSpec mengubah spec port menjadi daftar port terurut unik.
// Didukung: "top100", "top1000", "full", "N-M", dan daftar "22,80,443"
// (bisa dicampur: "top100,8080,9000-9010").
func ParsePortSpec(spec string) ([]int, error) {
	spec = strings.ToLower(strings.TrimSpace(spec))
	if spec == "" {
		spec = "top1000"
	}
	seen := make(map[int]bool)
	var ports []int
	add := func(p int) {
		if p >= 1 && p <= 65535 && !seen[p] {
			seen[p] = true
			ports = append(ports, p)
		}
	}
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		switch {
		case part == "":
			continue
		case part == "top100":
			for _, p := range topPorts[:100] {
				add(p)
			}
		case part == "top1000":
			for _, p := range topPorts {
				add(p)
			}
		case part == "full":
			for p := 1; p <= 65535; p++ {
				add(p)
			}
		case strings.Contains(part, "-"):
			bounds := strings.SplitN(part, "-", 2)
			lo, err1 := strconv.Atoi(strings.TrimSpace(bounds[0]))
			hi, err2 := strconv.Atoi(strings.TrimSpace(bounds[1]))
			if err1 != nil || err2 != nil || lo < 1 || hi > 65535 || lo > hi {
				return nil, fmt.Errorf("port spec: range tidak valid %q", part)
			}
			if hi-lo+1 > 65535 {
				return nil, fmt.Errorf("port spec: range terlalu besar %q", part)
			}
			for p := lo; p <= hi; p++ {
				add(p)
			}
		default:
			p, err := strconv.Atoi(part)
			if err != nil || p < 1 || p > 65535 {
				return nil, fmt.Errorf("port spec: port tidak valid %q", part)
			}
			add(p)
		}
	}
	if len(ports) == 0 {
		return nil, fmt.Errorf("port spec: tidak ada port valid")
	}
	sort.Ints(ports)
	return ports, nil
}

func runPortScan(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, _ := in.Params["targets"].([]string)
	ports, err := ParsePortSpec(strParam(in.Params, "ports", "top1000"))
	if err != nil {
		return registry.Output{}, err
	}
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 1500)) * time.Millisecond
	conc := int(intParam(in.Params, "concurrency", int64(runtime.NumCPU()*2)))
	// mode "syn" (T4): butuh raw socket → MVP selalu degrade ke connect.
	if strParam(in.Params, "mode", "connect") == "syn" {
		ev.Log("warn", "syn scan needs raw socket privileges; degraded to connect scan")
	}

	total := int64(len(targets)) * int64(len(ports))
	ev.Progress(0, total)

	var done, open, closed, errs atomic.Int64
	var mu sync.Mutex
	openRows := make([]portResult, 0, 64)

	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)

	for _, ip := range targets {
		for _, port := range ports {
			if ctx.Err() != nil {
				break
			}
			ip, port := ip, port
			g.Go(func() error {
				defer func() {
					d := done.Add(1)
					ev.Progress(d, total)
				}()
				start := time.Now()
				state := scanTCP(ctx, ip, port, timeout)
				if ctx.Err() != nil {
					return nil
				}
				elapsed := time.Since(start).Milliseconds()
				switch state {
				case "open":
					open.Add(1)
				case "closed":
					closed.Add(1)
				default:
					errs.Add(1)
				}
				ev.Counter(state, 1)

				if state == "open" {
					res := portResult{IP: ip, Port: port, State: state, Service: serviceFor(port)}
					ev.Row(registry.Row{
						Target: ip, Port: int64(port), State: state,
						Detail: res.Service, DurMS: elapsed,
						Extra: extraJSON(map[string]any{"service": res.Service}),
					})
					mu.Lock()
					openRows = append(openRows, res)
					mu.Unlock()
				} else if state == "error" {
					ev.Row(registry.Row{
						Target: ip, Port: int64(port), State: state, Detail: "connection error",
					})
				}
				return nil
			})
		}
	}
	runErr := g.Wait()

	refs, artErr := writePortScanArtifacts(in.Workdir, openRows)
	if artErr != nil {
		ev.Log("error", "failed writing artifacts: "+artErr.Error())
		return registry.Output{}, artErr
	}

	counters := map[string]int64{
		"hosts":      int64(len(targets)),
		"ports_each": int64(len(ports)),
		"open_ports": open.Load(),
		"closed":     closed.Load(),
		"errors":     errs.Load(),
	}
	var samples []string
	for _, r := range openRows {
		if len(samples) >= 20 {
			break
		}
		samples = append(samples, fmt.Sprintf("%s %s", net.JoinHostPort(r.IP, strconv.Itoa(r.Port)), r.Service))
	}
	ev.Log("info", fmt.Sprintf("port scan finished: %d open of %d probes", open.Load(), total))
	return registry.Output{
		Summary:   registry.SummarySpec{Tool: "port_scan", Counters: counters, Samples: samples},
		Artifacts: refs,
	}, runErr
}

type portResult struct {
	IP      string `json:"ip"`
	Port    int    `json:"port"`
	State   string `json:"state"`
	Service string `json:"service"`
}

func writePortScanArtifacts(workdir string, rows []portResult) ([]registry.ArtifactRef, error) {
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].IP != rows[j].IP {
			return rows[i].IP < rows[j].IP
		}
		return rows[i].Port < rows[j].Port
	})

	txtPath := filepath.Join(workdir, "open-ports.txt")
	jsonlPath := filepath.Join(workdir, "open-ports.jsonl")

	var txt strings.Builder
	for _, r := range rows {
		fmt.Fprintf(&txt, "%s:%d %s\n", r.IP, r.Port, r.Service)
	}
	if err := os.WriteFile(txtPath, []byte(txt.String()), 0o644); err != nil {
		return nil, err
	}
	if err := writeJSONL(jsonlPath, rows); err != nil {
		return nil, err
	}

	infoTxt, _ := os.Stat(txtPath)
	infoJSON, _ := os.Stat(jsonlPath)
	return []registry.ArtifactRef{
		{Name: "open-ports.txt", Kind: "text", Entries: int64(len(rows)), SizeBytes: fileSize(infoTxt)},
		{Name: "open-ports.jsonl", Kind: "jsonl", Entries: int64(len(rows)), SizeBytes: fileSize(infoJSON)},
	}, nil
}

func writeJSONL[T any](path string, rows []T) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	for _, r := range rows {
		if err := enc.Encode(r); err != nil {
			return err
		}
	}
	return w.Flush()
}

// scanTCP: open / closed / error. Refused = port tertutup (beda makna
// dengan discover_hosts: di sini yang ditanya adalah PORT, bukan host).
func scanTCP(ctx context.Context, ip string, port int, timeout time.Duration) string {
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
	if err == nil {
		conn.Close()
		return "open"
	}
	if ctx.Err() != nil {
		return "canceled"
	}
	var nerr net.Error
	if errors.As(err, &nerr) && nerr.Timeout() {
		return "filtered"
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return "closed"
	}
	return "error"
}

// serviceFor tebakan layanan dari nomor port (indikatif, bukan banner).
func serviceFor(port int) string {
	if name, ok := wellKnownPorts[port]; ok {
		return name
	}
	return "unknown"
}

var wellKnownPorts = map[int]string{
	20: "ftp-data", 21: "ftp", 22: "ssh", 23: "telnet", 25: "smtp",
	53: "dns", 67: "dhcp", 80: "http", 110: "pop3", 111: "rpcbind",
	123: "ntp", 135: "msrpc", 139: "netbios-ssn", 143: "imap",
	161: "snmp", 389: "ldap", 443: "https", 445: "smb", 465: "smtps",
	514: "syslog", 587: "smtp-submission", 623: "ipmi", 636: "ldaps",
	993: "imaps", 995: "pop3s", 1080: "socks", 1433: "mssql",
	1521: "oracle", 2049: "nfs", 2181: "zookeeper", 2375: "docker",
	2376: "docker-tls", 3000: "node-dev", 3306: "mysql", 3389: "rdp",
	4444: "metasploit-default", 5432: "postgres", 5555: "adb",
	5601: "kibana", 5900: "vnc", 5984: "couchdb", 6379: "redis",
	6667: "irc", 8000: "http-alt", 8080: "http-proxy", 8081: "http-alt2",
	8443: "https-alt", 8888: "http-alt3", 9000: "sonar/es",
	9092: "kafka", 9200: "elasticsearch", 9300: "elasticsearch-cluster",
	11211: "memcached", 27017: "mongodb", 50000: "db2",
}

func extraJSON(m map[string]any) string {
	b, _ := json.Marshal(m)
	return string(b)
}

// marshalAny untuk payload struct (mis. hasil tls_inspect).
func marshalAny(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
