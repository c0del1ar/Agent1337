package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/miekg/dns"

	"agent1337/internal/registry"
)

// DNSAXFR mengembalikan definisi tool `dns_axfr`: percobaan zone transfer
// penuh ke resolver — uji deteksi klasik untuk misconfiguration DNS.
// Read-only, deterministik; keberhasilan AXFR = temuan konfigurasi.
func DNSAXFR() *registry.Tool {
	return &registry.Tool{
		Name:        "dns_axfr",
		Version:     "1.0.0",
		Category:    "discovery",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		Description: "Attempt a DNS zone transfer (AXFR) against a resolver — tests whether the target DNS leaks its full zone. A successful transfer is a high-value misconfiguration finding.",
		MitreID:     "T1590.002",
		MitreName:   "Gather Victim Network Information: DNS",
		Params: []registry.Param{
			{Name: "domain", Type: registry.ParamString, Required: true,
				Description: "Zone to transfer, e.g. example.internal"},
			{Name: "resolver", Type: registry.ParamString,
				Description: "DNS server IP:port (default port 53); default: system resolver"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000), Min: i64(500), Max: i64(60000),
				Description: "Transfer timeout in milliseconds"},
		},
		Run: runDNSAXFR,
	}
}

type axfrRecord struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Value string `json:"value"`
	TTL   uint32 `json:"ttl"`
}

func runDNSAXFR(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	domain := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(
		strParam(in.Params, "domain", ""))), ".")
	if domain == "" {
		return registry.Output{}, fmt.Errorf("domain wajib diisi")
	}
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 10000)) * time.Millisecond

	server := strParam(in.Params, "resolver", "")
	if server != "" && !strings.Contains(server, ":") {
		server += ":53"
	}

	ev.Progress(0, 1)

	tr := &dns.Transfer{
		DialTimeout:  timeout,
		ReadTimeout:  timeout,
		WriteTimeout: timeout,
	}
	msg := new(dns.Msg)
	msg.SetAxfr(dns.Fqdn(domain))

	iter, err := tr.In(msg, server)
	ev.Progress(1, 1)
	if err != nil {
		ev.Counter("rejected", 1)
		ev.Row(registry.Row{Target: domain, State: "rejected",
			Detail: "AXFR ditolak/gagal: " + sanitizeDetail(err.Error())})
		ev.Log("info", "AXFR rejected (detection likely working): "+sanitizeDetail(err.Error()))
		return registry.Output{
			Summary: registry.SummarySpec{
				Tool:     "dns_axfr",
				Counters: map[string]int64{"transferred": 0, "records": 0},
				Notes:    []string{"AXFR ditolak — konfigurasi DNS kemungkinan aman."},
			},
		}, nil
	}

	var rows []axfrRecord
	transferred := true
	var transferErr string
	for en := range iter {
		if en.Error != nil {
			// REFUSED / bukan SOA-first / truncation — transfer tidak
			// terjadi. Ini justru tanda deteksi berjalan.
			transferred = false
			transferErr = sanitizeDetail(en.Error.Error())
			break
		}
		for _, rr := range en.RR {
			rec := axfrRecord{
				Name: strings.TrimSuffix(rr.Header().Name, "."),
				Type: dns.TypeToString[rr.Header().Rrtype],
				TTL:  rr.Header().Ttl,
			}
			switch v := rr.(type) {
			case *dns.A:
				rec.Value = v.A.String()
			case *dns.AAAA:
				rec.Value = v.AAAA.String()
			case *dns.NS:
				rec.Value = strings.TrimSuffix(v.Ns, ".")
			case *dns.CNAME:
				rec.Value = strings.TrimSuffix(v.Target, ".")
			case *dns.MX:
				rec.Value = fmt.Sprintf("%d %s", v.Preference, strings.TrimSuffix(v.Mx, "."))
			case *dns.TXT:
				rec.Value = strings.Join(v.Txt, " ")
			case *dns.SOA:
				rec.Value = fmt.Sprintf("%s %s", strings.TrimSuffix(v.Ns, "."), strings.TrimSuffix(v.Mbox, "."))
			case *dns.PTR:
				rec.Value = strings.TrimSuffix(v.Ptr, ".")
			default:
				rec.Value = rr.String()
			}
			rows = append(rows, rec)
		}
	}
	if !transferred {
		ev.Counter("rejected", 1)
		ev.Row(registry.Row{Target: domain, State: "rejected",
			Detail: "AXFR ditolak/gagal: " + transferErr})
		ev.Log("info", "AXFR rejected (detection likely working): "+transferErr)
		return registry.Output{
			Summary: registry.SummarySpec{
				Tool:     "dns_axfr",
				Counters: map[string]int64{"transferred": 0, "records": 0},
				Notes:    []string{"AXFR ditolak — konfigurasi DNS kemungkinan aman."},
			},
		}, nil
	}

	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })

	refs, artErr := writeAXFRArtifacts(in.Workdir, domain, rows)
	if artErr != nil {
		ev.Log("error", "failed writing artifacts: "+artErr.Error())
		return registry.Output{}, artErr
	}

	for _, r := range rows {
		ev.Row(registry.Row{
			Target: r.Name, State: "record",
			Detail: fmt.Sprintf("%s %s", r.Type, r.Value),
			Extra:  marshalAny(r),
		})
	}
	ev.Counter("records", int64(len(rows)))
	ev.Counter("transferred", 1)
	ev.Log("info", fmt.Sprintf("AXFR SUCCESS: %d record leaked for %s", len(rows), domain))

	samples := make([]string, 0, 20)
	for _, r := range rows {
		if len(samples) >= 20 {
			break
		}
		samples = append(samples, fmt.Sprintf("%s %s %s", r.Name, r.Type, r.Value))
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool:     "dns_axfr",
			Counters: map[string]int64{"transferred": 1, "records": int64(len(rows))},
			Samples:  samples,
			Notes:    []string{"AXFR BERHASIL — seluruh zona bocor; temuan konfigurasi kritis."},
		},
		Artifacts: refs,
	}, nil
}

func writeAXFRArtifacts(workdir, domain string, rows []axfrRecord) ([]registry.ArtifactRef, error) {
	var txt strings.Builder
	fmt.Fprintf(&txt, ";; AXFR of %s\n", domain)
	for _, r := range rows {
		fmt.Fprintf(&txt, "%s %d %s %s\n", r.Name, r.TTL, r.Type, r.Value)
	}
	txtPath := filepath.Join(workdir, "axfr-zone.txt")
	if err := os.WriteFile(txtPath, []byte(txt.String()), 0o644); err != nil {
		return nil, err
	}
	jsonlPath := filepath.Join(workdir, "axfr-zone.jsonl")
	if err := writeJSONL(jsonlPath, rows); err != nil {
		return nil, err
	}
	infoTxt, _ := os.Stat(txtPath)
	infoJSON, _ := os.Stat(jsonlPath)
	return []registry.ArtifactRef{
		{Name: "axfr-zone.txt", Kind: "text", Entries: int64(len(rows)), SizeBytes: fileSize(infoTxt)},
		{Name: "axfr-zone.jsonl", Kind: "jsonl", Entries: int64(len(rows)), SizeBytes: fileSize(infoJSON)},
	}, nil
}
