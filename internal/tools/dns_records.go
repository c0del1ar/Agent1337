package tools

// dns_records — rincian record per tipe untuk satu set domain/IP (OSINT
// DNS). READ-ONLY: query DNS murni, tanpa perubahan pada target.
//
// Melengkapi dns_enum (yang mencari SUBDOMAIN dari wordlist): tool ini
// menjawab "record apa yang dimiliki nama ini" — A/AAAA/CNAME/MX/NS/TXT
// (+SOA/CAA di mode all), atau PTR untuk target IP. Baris `resolved`
// (A/AAAA) bisa dirantai ke tool host/URL berikutnya.

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
	"golang.org/x/sync/errgroup"

	"agent1337/internal/registry"
)

// dnsRecordsCommonTypes tipe yang dicek di mode "common".
var dnsRecordsCommonTypes = []uint16{
	dns.TypeA, dns.TypeAAAA, dns.TypeCNAME, dns.TypeMX, dns.TypeNS, dns.TypeTXT,
}

// dnsRecordsAllTypes tambahan untuk mode "all".
var dnsRecordsAllTypes = []uint16{
	dns.TypeSOA, dns.TypeCAA,
}

// DNSRecords mengembalikan definisi tool `dns_records`.
func DNSRecords() *registry.Tool {
	return &registry.Tool{
		Name:        "dns_records",
		Version:     "1.0.0",
		Category:    "discovery",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1590.002",
		MitreName:   "Gather Victim Network Information: DNS",
		MaxTargets:  64,
		ChainStates: []string{"resolved"},
		Description: "Full DNS record breakdown per name: A, AAAA, CNAME, MX, NS, TXT (and SOA/CAA in 'all' mode); PTR for IP targets. Complements dns_enum (subdomain brute force) with what each name actually resolves to.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "Domains or IPs to resolve; may reference a previous task with task:<task_id>"},
			{Name: "types", Type: registry.ParamEnum, Enum: []string{"common", "all"}, Default: "common",
				Description: "Record set: common (A/AAAA/CNAME/MX/NS/TXT) or all (+SOA/CAA)"},
			{Name: "resolver", Type: registry.ParamString,
				Description: "Optional DNS server IP:port; default: system resolver (from /etc/resolv.conf)"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(3000), Min: i64(200), Max: i64(15000),
				Description: "Per-query timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(8), Min: i64(1), Max: i64(64),
				Description: "Parallel names"},
		},
		Run: runDNSRecords,
	}
}

type dnsRecordRow struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Value string `json:"value"`
	TTL   uint32 `json:"ttl,omitempty"`
}

type dnsNameResult struct {
	Target string          `json:"target"`
	Kind   string          `json:"kind"` // name | ip
	Rows   []dnsRecordRow  `json:"rows,omitempty"`
	Errors []string        `json:"errors,omitempty"`
	Extra  map[string]bool `json:"-"` // resolved (punya A/AAAA), no_record
}

func runDNSRecords(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, _ := in.Params["targets"].([]string)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	mode := strParam(in.Params, "types", "common")
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 3000)) * time.Millisecond
	conc := int(intParam(in.Params, "concurrency", 8))

	client := new(dns.Client)
	client.Timeout = timeout
	server, err := dnsRecordsServer(strParam(in.Params, "resolver", ""))
	if err != nil {
		return registry.Output{}, err
	}

	types := dnsRecordsCommonTypes
	if mode == "all" {
		types = append(append([]uint16{}, dnsRecordsCommonTypes...), dnsRecordsAllTypes...)
	}

	total := int64(len(targets))
	ev.Progress(0, total)

	var mu sync.Mutex
	results := make([]dnsNameResult, 0, len(targets))
	done := int64(0)

	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, target := range targets {
		target := target
		g.Go(func() error {
			res := resolveNameRecords(gctx, client, server, target, types, timeout, conc)
			mu.Lock()
			results = append(results, res)
			done++
			ev.Progress(done, total)
			mu.Unlock()
			return nil
		})
	}
	runErr := g.Wait()
	if runErr != nil {
		return registry.Output{}, runErr
	}
	if err := ctx.Err(); err != nil {
		return registry.Output{}, fmt.Errorf("dibatalkan")
	}

	// Emisi baris SETELAH semua worker selesai: urutan deterministik
	// (target, tipe, value) — bukan urutan penyelesaian goroutine.
	sort.Slice(results, func(i, j int) bool { return results[i].Target < results[j].Target })
	var counters struct{ records, resolved, errors int64 }
	var rows []dnsRecordRow
	for _, res := range results {
		rows = append(rows, res.Rows...)
		counters.records += int64(len(res.Rows))
		counters.errors += int64(len(res.Errors))
		if res.Extra["resolved"] {
			counters.resolved++
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Name != rows[j].Name {
			return rows[i].Name < rows[j].Name
		}
		if rows[i].Type != rows[j].Type {
			return rows[i].Type < rows[j].Type
		}
		return rows[i].Value < rows[j].Value
	})

	for _, res := range results {
		state := "no_record"
		detail := "tidak ada record pada tipe yang dicek"
		switch {
		case res.Extra["resolved"]:
			state = "resolved"
			var vals []string
			for _, r := range res.Rows {
				if r.Type == "A" || r.Type == "AAAA" {
					vals = append(vals, r.Value)
				}
			}
			detail = "A/AAAA: " + strings.Join(vals, ",")
		case len(res.Rows) > 0:
			state = "record"
			typesSeen := map[string]bool{}
			var tl []string
			for _, r := range res.Rows {
				if !typesSeen[r.Type] {
					typesSeen[r.Type] = true
					tl = append(tl, r.Type)
				}
			}
			sort.Strings(tl)
			detail = "tipe: " + strings.Join(tl, ",")
		case len(res.Errors) > 0:
			state = "error"
			detail = sanitizeDetail(res.Errors[0])
		}
		ev.Row(registry.Row{Target: res.Target, State: state, Detail: detail, Extra: marshalAny(res)})
	}

	// Counter urutan tetap; hanya bukan nol (kecuali records selalu).
	for _, c := range []struct {
		key string
		n   int64
	}{
		{"records", counters.records},
		{"resolved_hosts", counters.resolved},
		{"errors", counters.errors},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	refs, artErr := writeDNSRecordsArtifacts(in.Workdir, rows)
	if artErr != nil {
		ev.Log("error", "failed writing artifacts: "+artErr.Error())
		return registry.Output{}, artErr
	}

	samples := make([]string, 0, 20)
	for _, r := range rows {
		if len(samples) >= 20 {
			break
		}
		samples = append(samples, fmt.Sprintf("%s %s %s", r.Name, r.Type, truncateFor(r.Value, 120)))
	}
	ev.Log("info", fmt.Sprintf("dns records finished: %d records, %d resolved names, %d errors",
		counters.records, counters.resolved, counters.errors))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "dns_records",
			Counters: map[string]int64{
				"records": counters.records, "resolved_hosts": counters.resolved, "errors": counters.errors,
			},
			Samples: samples,
			Notes: []string{
				"read-only: query DNS murni",
				fmt.Sprintf("set tipe: %s", mode),
			},
		},
		Artifacts: refs,
	}, nil
}

// dnsRecordsServer menentukan server DNS untuk query: param eksplisit,
// atau server pertama /etc/resolv.conf (fallback 127.0.0.1:53).
func dnsRecordsServer(resolver string) (string, error) {
	if resolver != "" {
		return normalizeHostPort(resolver, "53"), nil
	}
	if cfg, err := dns.ClientConfigFromFile("/etc/resolv.conf"); err == nil && len(cfg.Servers) > 0 {
		return net.JoinHostPort(cfg.Servers[0], cfg.Port), nil
	}
	return "127.0.0.1:53", nil
}

// resolveNameRecords menjalankan semua query untuk satu target.
//
// typeConc membatasi query tipe yang berjalan bersamaan untuk SATU target.
// Sebelumnya angka ini hardcoded 8 — artinya batas konkurensi user (dan
// Smart Agent) hanya berlaku antar-target, sementara tiap target tetap
// menembak 8 query sekaligus; dengan 2 target paralel itu 16 koneksi.
func resolveNameRecords(ctx context.Context, client *dns.Client, server, target string, types []uint16, timeout time.Duration, typeConc int) dnsNameResult {
	res := dnsNameResult{Target: target, Kind: "name", Extra: map[string]bool{}}
	fqdn := dns.Fqdn(target)

	if ip := net.ParseIP(target); ip != nil {
		res.Kind = "ip"
		rev, err := dns.ReverseAddr(target)
		if err != nil {
			res.Errors = append(res.Errors, "bentuk IP tidak dikenal: "+err.Error())
			return res
		}
		m := new(dns.Msg)
		m.SetQuestion(rev, dns.TypePTR)
		r, _, err := client.ExchangeContext(ctx, m, server)
		if err != nil {
			res.Errors = append(res.Errors, "PTR: "+err.Error())
			return res
		}
		if r.Rcode != dns.RcodeSuccess {
			return res
		}
		for _, rr := range r.Answer {
			if ptr, ok := rr.(*dns.PTR); ok {
				res.Rows = append(res.Rows, dnsRecordRow{Name: target, Type: "PTR", Value: strings.TrimSuffix(ptr.Ptr, "."), TTL: ptr.Hdr.Ttl})
			}
		}
		return res
	}

	var mu sync.Mutex
	g, gctx := errgroup.WithContext(ctx)
	if typeConc < 1 {
		typeConc = 1
	}
	if typeConc > 8 {
		typeConc = 8
	}
	g.SetLimit(typeConc)
	for _, qtype := range types {
		qtype := qtype
		g.Go(func() error {
			m := new(dns.Msg)
			m.SetQuestion(fqdn, qtype)
			r, _, err := client.ExchangeContext(gctx, m, server)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				res.Errors = append(res.Errors, dns.TypeToString[qtype]+": "+sanitizeDetail(err.Error()))
				return nil
			}
			if r.Rcode == dns.RcodeNameError || r.Rcode == dns.RcodeRefused || r.Rcode == dns.RcodeServerFailure {
				return nil // NXDOMAIN/SERVFAIL per tipe = tidak ada record
			}
			for _, rr := range r.Answer {
				if row, ok := dnsRecordFromRR(rr); ok {
					res.Rows = append(res.Rows, row)
				}
			}
			return nil
		})
	}
	_ = g.Wait()

	// CNAME chase: bila hanya CNAME yang ada, ikuti targetnya sekali
	// supaya "resolved" menangkap IP di balik alias.
	hasAddr := false
	for _, r := range res.Rows {
		if r.Type == "A" || r.Type == "AAAA" {
			hasAddr = true
		}
	}
	if !hasAddr {
		for _, r := range res.Rows {
			if r.Type == "CNAME" {
				cm := new(dns.Msg)
				cm.SetQuestion(dns.Fqdn(r.Value), dns.TypeA)
				if cr, _, err := client.ExchangeContext(ctx, cm, server); err == nil && cr.Rcode == dns.RcodeSuccess {
					for _, rr := range cr.Answer {
						if row, ok := dnsRecordFromRR(rr); ok && (row.Type == "A" || row.Type == "AAAA") {
							row.Name = target // atribusi ke nama yang ditanyakan
							res.Rows = append(res.Rows, row)
							hasAddr = true
						}
					}
				}
				break
			}
		}
	}

	sort.Slice(res.Rows, func(i, j int) bool {
		if res.Rows[i].Type != res.Rows[j].Type {
			return res.Rows[i].Type < res.Rows[j].Type
		}
		return res.Rows[i].Value < res.Rows[j].Value
	})
	sort.Strings(res.Errors)
	for _, r := range res.Rows {
		if r.Type == "A" || r.Type == "AAAA" {
			res.Extra["resolved"] = true
		}
	}
	if len(res.Rows) == 0 && len(res.Errors) == 0 {
		res.Extra["no_record"] = true
	}
	return res
}

// dnsRecordFromRR mengubah RR jawaban → baris ringkas. Hanya tipe yang
// dikenal yang diambil; tipe lain diabaikan (bukan bagian set yang dicek).
func dnsRecordFromRR(rr dns.RR) (dnsRecordRow, bool) {
	row := dnsRecordRow{Name: strings.TrimSuffix(rr.Header().Name, "."), TTL: rr.Header().Ttl}
	switch v := rr.(type) {
	case *dns.A:
		row.Type, row.Value = "A", v.A.String()
	case *dns.AAAA:
		row.Type, row.Value = "AAAA", v.AAAA.String()
	case *dns.CNAME:
		row.Type, row.Value = "CNAME", strings.TrimSuffix(v.Target, ".")
	case *dns.MX:
		row.Type, row.Value = "MX", fmt.Sprintf("%d %s", v.Preference, strings.TrimSuffix(v.Mx, "."))
	case *dns.NS:
		row.Type, row.Value = "NS", strings.TrimSuffix(v.Ns, ".")
	case *dns.TXT:
		row.Type, row.Value = "TXT", truncateFor(strings.Join(v.Txt, " "), 512)
	case *dns.SOA:
		row.Type, row.Value = "SOA", fmt.Sprintf("%s %s serial=%d", strings.TrimSuffix(v.Ns, "."), strings.TrimSuffix(v.Mbox, "."), v.Serial)
	case *dns.CAA:
		row.Type, row.Value = "CAA", fmt.Sprintf("%d %s %q", v.Flag, v.Tag, v.Value)
	case *dns.PTR:
		row.Type, row.Value = "PTR", strings.TrimSuffix(v.Ptr, ".")
	default:
		return dnsRecordRow{}, false
	}
	return row, true
}

func writeDNSRecordsArtifacts(workdir string, rows []dnsRecordRow) ([]registry.ArtifactRef, error) {
	var txt strings.Builder
	for _, r := range rows {
		fmt.Fprintf(&txt, "%s %s %s\n", r.Name, r.Type, r.Value)
	}
	txtPath := filepath.Join(workdir, "dns-records.txt")
	if err := os.WriteFile(txtPath, []byte(txt.String()), 0o644); err != nil {
		return nil, err
	}
	jsonlPath := filepath.Join(workdir, "dns-records.jsonl")
	if err := writeJSONL(jsonlPath, rows); err != nil {
		return nil, err
	}
	infoTxt, _ := os.Stat(txtPath)
	infoJSON, _ := os.Stat(jsonlPath)
	return []registry.ArtifactRef{
		{Name: "dns-records.txt", Kind: "text", Entries: int64(len(rows)), SizeBytes: fileSize(infoTxt)},
		{Name: "dns-records.jsonl", Kind: "jsonl", Entries: int64(len(rows)), SizeBytes: fileSize(infoJSON)},
	}, nil
}
