package tools

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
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

// ServiceBanner mengembalikan definisi tool S6 `service_banner`.
func ServiceBanner() *registry.Tool {
	return &registry.Tool{
		Name:        "service_banner",
		Version:     "1.0.0",
		Category:    "service",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1592.002",
		ChainStates: []string{"banner"},
		MitreName:   "Software Discovery",
		Description: "Grab TCP service banners (SSH, FTP, SMTP, Redis, …) to identify software and versions. Use after port_scan on open ports.",
		MaxTargets:  512,
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "Hosts to grab banners from; may reference a previous task with task:<task_id>"},
			{Name: "ports", Type: registry.ParamString, Default: "22,21,25,110,143,3306,6379,8080",
				Description: "Comma-separated ports known to speak a protocol"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(3000), Min: i64(200), Max: i64(15000),
				Description: "Per-connection timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(runtime.NumCPU() * 2), Min: i64(1), Max: i64(256),
				Description: "Parallel connections"},
		},
		Run: runServiceBanner,
	}
}

type bannerResult struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Service  string `json:"service,omitempty"`
	Version  string `json:"version,omitempty"`
	Banner   string `json:"banner,omitempty"`
	Protocol string `json:"protocol,omitempty"`
	Error    string `json:"error,omitempty"`
}

func runServiceBanner(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, _ := in.Params["targets"].([]string)
	ports := parsePortList(strParam(in.Params, "ports", defaultBannerPorts), 32)
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 3000)) * time.Millisecond
	conc := int(intParam(in.Params, "concurrency", int64(runtime.NumCPU()*2)))

	total := int64(len(targets)) * int64(len(ports))
	ev.Progress(0, total)

	var done, grabbed, errs atomic.Int64
	var mu sync.Mutex
	rows := make([]bannerResult, 0, len(targets))

	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, h := range targets {
		for _, p := range ports {
			if ctx.Err() != nil {
				break
			}
			h, p := h, p
			g.Go(func() error {
				defer func() {
					d := done.Add(1)
					ev.Progress(d, total)
				}()
				res := grabBanner(ctx, h, p, timeout)
				if ctx.Err() != nil {
					return nil
				}
				if res.Error != "" {
					errs.Add(1)
					ev.Counter("errors", 1)
					ev.Row(registry.Row{Target: h, Port: int64(p), State: "error", Detail: sanitizeDetail(res.Error)})
					return nil
				}
				grabbed.Add(1)
				ev.Counter("grabbed", 1)
				ev.Row(registry.Row{
					Target: h, Port: int64(p), State: "banner",
					Detail: fmt.Sprintf("%s %s", res.Service, res.Version),
					Extra:  marshalAny(res),
				})
				mu.Lock()
				rows = append(rows, res)
				mu.Unlock()
				return nil
			})
		}
	}
	runErr := g.Wait()

	refs, artErr := writeBannerArtifacts(in.Workdir, rows)
	if artErr != nil {
		ev.Log("error", "failed writing artifacts: "+artErr.Error())
		return registry.Output{}, artErr
	}

	counters := map[string]int64{
		"probes":  total,
		"grabbed": grabbed.Load(),
		"errors":  errs.Load(),
	}
	samples := make([]string, 0, 20)
	for _, r := range rows {
		if len(samples) >= 20 {
			break
		}
		samples = append(samples, fmt.Sprintf("%s %s %s", net.JoinHostPort(r.Host, strconv.Itoa(r.Port)), r.Service, r.Version))
	}
	ev.Log("info", fmt.Sprintf("banner grab finished: %d grabbed of %d probes", grabbed.Load(), total))
	return registry.Output{
		Summary:   registry.SummarySpec{Tool: "service_banner", Counters: counters, Samples: samples},
		Artifacts: refs,
	}, runErr
}

const defaultBannerPorts = "22,21,25,110,143,3306,6379,8080"

// grabBanner: baca banner pasif; untuk protokol yang butuh dorongan
// (SMTP/HTTP) kirim satu baris permintaan ringan. Semua data jaringan
// dibersihkan sebelum masuk row (PLAN/02 §7).
func grabBanner(ctx context.Context, host string, port int, timeout time.Duration) bannerResult {
	res := bannerResult{Host: host, Port: port, Service: serviceFor(port)}
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, itoa(port)))
	if err != nil {
		res.Error = "connect: " + sanitizeDetail(err.Error())
		return res
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	// Untuk HTTP, kirim request HEAD agar server membalas.
	if port == 80 || port == 8080 || port == 8000 || port == 8008 {
		_, _ = conn.Write([]byte("HEAD / HTTP/1.0\r\n\r\n"))
		res.Protocol = "http"
	} else if port == 25 || port == 587 {
		res.Protocol = "smtp"
	} else if port == 21 {
		res.Protocol = "ftp"
	} else if port == 22 {
		res.Protocol = "ssh"
	}

	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 16*1024), 64*1024)
	var lines []string
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r\n")
		if strings.TrimSpace(line) == "" {
			break
		}
		lines = append(lines, line)
		if len(lines) >= 8 {
			break
		}
	}
	if len(lines) == 0 {
		res.Error = "tidak ada banner (port tertutup atau bukan layanan teks)"
		return res
	}
	res.Banner = sanitizeDetail(strings.Join(lines, " | "))
	res.Service, res.Version = identifyService(res.Banner, port)
	return res
}

var (
	sshRe     = regexp.MustCompile(`SSH-([0-9.]+)-(.+)`)
	ftpRe     = regexp.MustCompile(`^220[ -](.+)$`)
	smtpRe    = regexp.MustCompile(`^220[ -](.+)$`)
	httpSrvRe = regexp.MustCompile(`(?i)^Server:\s*(.+)$`)
)

// identifyService mengekstrak nama+versi dari banner (tanda statis).
func identifyService(banner string, port int) (service, version string) {
	if m := sshRe.FindStringSubmatch(banner); m != nil {
		return "ssh", m[1] + " " + strings.TrimSpace(m[2])
	}
	if m := httpSrvRe.FindStringSubmatch(banner); m != nil {
		return "http", strings.TrimSpace(m[1])
	}
	if m := ftpRe.FindStringSubmatch(banner); m != nil && port == 21 {
		return "ftp", strings.TrimSpace(m[1])
	}
	if m := smtpRe.FindStringSubmatch(banner); m != nil && (port == 25 || port == 587) {
		return "smtp", strings.TrimSpace(m[1])
	}
	if port == 6379 && strings.Contains(banner, "redis_version") {
		if v := regexp.MustCompile(`redis_version:([0-9.]+)`).FindStringSubmatch(banner); v != nil {
			return "redis", v[1]
		}
		return "redis", ""
	}
	// Fallback: nama generik dari port + potongan banner.
	return serviceFor(port), ""
}

func writeBannerArtifacts(workdir string, rows []bannerResult) ([]registry.ArtifactRef, error) {
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Host != rows[j].Host {
			return rows[i].Host < rows[j].Host
		}
		return rows[i].Port < rows[j].Port
	})
	var txt strings.Builder
	for _, r := range rows {
		fmt.Fprintf(&txt, "%s:%d %s %s | %s\n", r.Host, r.Port, r.Service, r.Version, r.Banner)
	}
	txtPath := filepath.Join(workdir, "banners.txt")
	if err := os.WriteFile(txtPath, []byte(txt.String()), 0o644); err != nil {
		return nil, err
	}
	jsonlPath := filepath.Join(workdir, "banners.jsonl")
	if err := writeJSONL(jsonlPath, rows); err != nil {
		return nil, err
	}
	infoTxt, _ := os.Stat(txtPath)
	infoJSON, _ := os.Stat(jsonlPath)
	return []registry.ArtifactRef{
		{Name: "banners.txt", Kind: "text", Entries: int64(len(rows)), SizeBytes: fileSize(infoTxt)},
		{Name: "banners.jsonl", Kind: "jsonl", Entries: int64(len(rows)), SizeBytes: fileSize(infoJSON)},
	}, nil
}
