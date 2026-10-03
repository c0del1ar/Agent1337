package tools

import (
	"context"
	"embed"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"agent1337/internal/registry"
)

//go:embed wordlists/*.txt
var wordlistsFS embed.FS

// DNSEnum mengembalikan definisi tool S5 `dns_enum`.
func DNSEnum() *registry.Tool {
	return &registry.Tool{
		Name:        "dns_enum",
		Version:     "1.0.0",
		Category:    "discovery",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1590.002",
		MitreName:   "Gather Victim DNS Information",
		Description: "Enumerate subdomains of a domain using a built-in wordlist and a configurable resolver.",
		Params: []registry.Param{
			{Name: "domain", Type: registry.ParamString, Required: true,
				Description: "Base domain, e.g. example.internal"},
			{Name: "wordlist", Type: registry.ParamEnum, Enum: []string{"small", "default"}, Default: "default",
				Description: "Built-in wordlist size (no user-supplied files)"},
			{Name: "resolver", Type: registry.ParamString,
				Description: "Optional DNS server IP:port (must be inside scope); default: system resolver"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(3000), Min: i64(200), Max: i64(15000),
				Description: "Per-lookup timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(runtime.NumCPU() * 4), Min: i64(1), Max: i64(512),
				Description: "Parallel lookups"},
		},
		Run: runDNSEnum,
	}
}

type dnsResult struct {
	Name  string   `json:"name"`
	IPs   []string `json:"ips,omitempty"`
	CNAME string   `json:"cname,omitempty"`
	State string   `json:"state"`
}

func runDNSEnum(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	domain := strings.TrimSpace(strParam(in.Params, "domain", ""))
	domain = strings.TrimSuffix(strings.ToLower(domain), ".")
	if domain == "" {
		return registry.Output{}, fmt.Errorf("domain wajib diisi")
	}
	wordlist := strParam(in.Params, "wordlist", "default")
	words, err := loadWordlist(wordlist)
	if err != nil {
		return registry.Output{}, err
	}
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 3000)) * time.Millisecond
	conc := int(intParam(in.Params, "concurrency", int64(runtime.NumCPU()*4)))

	resolver := net.DefaultResolver
	if r := strParam(in.Params, "resolver", ""); r != "" {
		dialer := &net.Dialer{Timeout: timeout}
		resolver = &net.Resolver{
			PreferGo: true,
			Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return dialer.DialContext(ctx, "udp", r)
			},
		}
	}

	total := int64(len(words))
	ev.Progress(0, total)

	var done, found, errs atomic.Int64
	var mu sync.Mutex
	rows := make([]dnsResult, 0, 32)

	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, w := range words {
		if ctx.Err() != nil {
			break
		}
		w := w
		g.Go(func() error {
			defer func() {
				d := done.Add(1)
				ev.Progress(d, total)
			}()
			name := w + "." + domain
			lctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			ips, err := resolver.LookupHost(lctx, name)
			if ctx.Err() != nil {
				return nil
			}
			if err != nil {
				// NXDOMAIN/timeout bukan error task — hanya tidak ditemukan.
				ev.Counter("no_record", 1)
				return nil
			}
			// Saring IP valid + rapikan.
			var clean []string
			seen := map[string]bool{}
			for _, ip := range ips {
				if net.ParseIP(ip) == nil || seen[ip] {
					continue
				}
				seen[ip] = true
				clean = append(clean, ip)
			}
			if len(clean) == 0 {
				ev.Counter("no_record", 1)
				return nil
			}
			sort.Strings(clean)
			res := dnsResult{Name: name, IPs: clean, State: "found"}
			found.Add(1)
			ev.Counter("found", 1)
			ev.Row(registry.Row{
				Target: name, State: "found",
				Detail: strings.Join(clean, ","),
				Extra:  marshalAny(res),
			})
			mu.Lock()
			rows = append(rows, res)
			mu.Unlock()
			return nil
		})
	}
	runErr := g.Wait()

	refs, artErr := writeDNSArtifacts(in.Workdir, rows)
	if artErr != nil {
		ev.Log("error", "failed writing artifacts: "+artErr.Error())
		return registry.Output{}, artErr
	}

	counters := map[string]int64{
		"checked":   done.Load(),
		"found":     found.Load(),
		"no_record": total - found.Load() - errs.Load(),
		"errors":    errs.Load(),
	}
	samples := make([]string, 0, 20)
	for _, r := range rows {
		if len(samples) >= 20 {
			break
		}
		samples = append(samples, r.Name+" → "+strings.Join(r.IPs, ","))
	}
	ev.Log("info", fmt.Sprintf("dns enum finished: %d subdomains found for %s", found.Load(), domain))
	return registry.Output{
		Summary:   registry.SummarySpec{Tool: "dns_enum", Counters: counters, Samples: samples},
		Artifacts: refs,
	}, runErr
}

// loadWordlist membaca wordlist embed (tidak pernah dari disk user).
func loadWordlist(name string) ([]string, error) {
	file := "wordlists/subdomains-default.txt"
	switch name {
	case "small":
		file = "wordlists/subdomains-small.txt"
	case "default", "":
		// default
	default:
		return nil, fmt.Errorf("wordlist %q tidak dikenal", name)
	}
	b, err := wordlistsFS.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("baca wordlist: %w", err)
	}
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("wordlist kosong")
	}
	return out, nil
}

func writeDNSArtifacts(workdir string, rows []dnsResult) ([]registry.ArtifactRef, error) {
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	var txt strings.Builder
	for _, r := range rows {
		fmt.Fprintf(&txt, "%s %s\n", r.Name, strings.Join(r.IPs, ","))
	}
	txtPath := filepath.Join(workdir, "subdomains.txt")
	if err := os.WriteFile(txtPath, []byte(txt.String()), 0o644); err != nil {
		return nil, err
	}
	jsonlPath := filepath.Join(workdir, "subdomains.jsonl")
	if err := writeJSONL(jsonlPath, rows); err != nil {
		return nil, err
	}
	infoTxt, _ := os.Stat(txtPath)
	infoJSON, _ := os.Stat(jsonlPath)
	return []registry.ArtifactRef{
		{Name: "subdomains.txt", Kind: "text", Entries: int64(len(rows)), SizeBytes: fileSize(infoTxt)},
		{Name: "subdomains.jsonl", Kind: "jsonl", Entries: int64(len(rows)), SizeBytes: fileSize(infoJSON)},
	}, nil
}
