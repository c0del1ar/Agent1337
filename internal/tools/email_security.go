package tools

// email_security — postur keamanan email DEFENSIF untuk satu set domain:
// MX, SPF, DMARC, DKIM (selector umum), dan MTA-STS. READ-ONLY: hanya
// query DNS; tidak ada email yang dikirim dan tidak ada payload.
//
// Format baris mengikuti hardening_web: pass/fail/warn/skip dengan teks
// remediasi — kategori "hardening" membuat report merendernya sebagai
// checklist pass/fail otomatis.

import (
	"context"
	"encoding/json"
	"fmt"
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

// emailDKIMSelectors selector DKIM yang umum dipakai penyedia besar.
var emailDKIMSelectors = []string{"default", "google", "selector1", "selector2", "s1", "s2", "k1", "mail"}

// emailSecurityCheck satu butir pemeriksaan; dipisah dari I/O supaya
// urutan dan teksnya stabil.
type emailSecurityCheck struct {
	Target string
	State  string // pass | fail | warn | skip
	Detail string
}

// EmailSecurity mengembalikan definisi tool `email_security`.
func EmailSecurity() *registry.Tool {
	return &registry.Tool{
		Name:        "email_security",
		Version:     "1.0.0",
		Category:    "hardening",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MaxTargets:  16,
		Description: "Defensive email posture check per domain: MX presence, SPF policy (all-mechanism), DMARC policy (p=none/quarantine/reject), DKIM on common selectors, and MTA-STS. Read-only DNS queries; findings come with remediation text.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "Domains to check (apex domains, e.g. example.com)"},
			{Name: "resolver", Type: registry.ParamString,
				Description: "Optional DNS server IP:port; default: system resolver (from /etc/resolv.conf)"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(3000), Min: i64(200), Max: i64(15000),
				Description: "Per-query timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(4), Min: i64(1), Max: i64(16),
				Description: "Parallel domains"},
		},
		Run: runEmailSecurity,
	}
}

type emailDomainResult struct {
	Domain   string               `json:"domain"`
	MX       []string             `json:"mx,omitempty"`
	SPF      string               `json:"spf,omitempty"`
	DMARC    string               `json:"dmarc,omitempty"`
	DKIM     []string             `json:"dkim_selectors,omitempty"`
	MTASTS   string               `json:"mta_sts,omitempty"`
	Findings []emailSecurityCheck `json:"findings"`
	Error    string               `json:"error,omitempty"`
}

func runEmailSecurity(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, _ := in.Params["targets"].([]string)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 3000)) * time.Millisecond
	conc := int(intParam(in.Params, "concurrency", 4))

	client := new(dns.Client)
	client.Timeout = timeout
	server, err := dnsRecordsServer(strParam(in.Params, "resolver", ""))
	if err != nil {
		return registry.Output{}, err
	}

	total := int64(len(targets))
	ev.Progress(0, total)

	var mu sync.Mutex
	results := make([]emailDomainResult, 0, len(targets))
	done := int64(0)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, target := range targets {
		target := target
		g.Go(func() error {
			res := checkEmailDomain(gctx, client, server, target, timeout)
			mu.Lock()
			results = append(results, res)
			done++
			ev.Progress(done, total)
			mu.Unlock()
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return registry.Output{}, err
	}
	if err := ctx.Err(); err != nil {
		return registry.Output{}, fmt.Errorf("dibatalkan")
	}

	// Emisi deterministik: urutan domain, lalu urutan check tetap.
	sort.Slice(results, func(i, j int) bool { return results[i].Domain < results[j].Domain })
	counts := map[string]int64{}
	for _, res := range results {
		for _, f := range res.Findings {
			counts[f.State]++
			ev.Row(registry.Row{Target: res.Domain, State: f.State, Detail: f.Detail})
		}
		if res.Error != "" {
			counts["errors"]++
		}
	}
	// Counter urutan tetap; hanya bukan nol.
	for _, c := range []struct {
		key string
		n   int64
	}{
		{"domains", int64(len(targets))},
		{"pass", counts["pass"]},
		{"fail", counts["fail"]},
		{"warn", counts["warn"]},
		{"skip", counts["skip"]},
		{"errors", counts["errors"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writeEmailArtifact(in.Workdir, results); err != nil {
		ev.Log("error", "failed writing artifact: "+err.Error())
		return registry.Output{}, err
	}

	samples := make([]string, 0, 20)
	for _, res := range results {
		if len(samples) >= 20 {
			break
		}
		var fails []string
		for _, f := range res.Findings {
			if f.State == "fail" {
				fails = append(fails, f.Target)
			}
		}
		if res.Error != "" {
			samples = append(samples, res.Domain+" error: "+truncateFor(res.Error, 80))
		} else if len(fails) > 0 {
			samples = append(samples, res.Domain+" fail: "+strings.Join(fails, ", "))
		} else {
			samples = append(samples, res.Domain+" ok (semua check lolos)")
		}
	}
	ev.Log("info", fmt.Sprintf("email security finished: %d pass, %d fail, %d warn",
		counts["pass"], counts["fail"], counts["warn"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "email_security",
			Counters: map[string]int64{
				"domains": int64(len(targets)), "pass": counts["pass"], "fail": counts["fail"],
				"warn": counts["warn"], "skip": counts["skip"], "errors": counts["errors"],
			},
			Samples: samples,
			Notes: []string{
				"defensif: hanya query DNS publik (MX/SPF/DMARC/DKIM/MTA-STS), tanpa kirim email",
				"DKIM hanya dicek pada selector umum — ketiadaan bukan bukti DKIM tidak dipakai",
				"SPF/DMARC dinilai dari policy yang terlihat; receiver sungguhan bisa memberi hasil berbeda",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "email_security.json", Kind: "json"}},
	}, nil
}

// checkEmailDomain menjalankan urutan check tetap untuk satu domain.
func checkEmailDomain(ctx context.Context, client *dns.Client, server, domain string, timeout time.Duration) emailDomainResult {
	res := emailDomainResult{Domain: domain}
	apex := dns.Fqdn(domain)

	mx, err := queryRRStrings(ctx, client, server, apex, dns.TypeMX)
	if err != nil {
		res.Error = sanitizeDetail(err.Error())
		return res
	}
	res.MX = mx
	if len(mx) == 0 {
		res.Findings = append(res.Findings, emailSecurityCheck{Target: "MX", State: "fail",
			Detail: "tidak ada record MX — domain tidak bisa menerima email (atau memakai A-record implicit: RFC 5321, tanpa DNSSEC)"})
	} else {
		res.Findings = append(res.Findings, emailSecurityCheck{Target: "MX", State: "pass",
			Detail: fmt.Sprintf("%d record MX: %s", len(mx), strings.Join(mx, ", "))})
	}

	txts, err := queryRRStrings(ctx, client, server, apex, dns.TypeTXT)
	if err != nil {
		res.Error = sanitizeDetail(err.Error())
		return res
	}
	spf := findTXTByPrefix(txts, "v=spf1")
	res.SPF = spf
	res.Findings = append(res.Findings, spfFinding(spf))

	dmarcTXT, err := queryRRStrings(ctx, client, server, dns.Fqdn("_dmarc."+domain), dns.TypeTXT)
	if err != nil {
		res.Error = sanitizeDetail(err.Error())
		return res
	}
	dmarc := findTXTByPrefix(dmarcTXT, "v=dmarc1")
	res.DMARC = dmarc
	res.Findings = append(res.Findings, dmarcFinding(dmarc))

	for _, sel := range emailDKIMSelectors {
		vals, err := queryRRStrings(ctx, client, server, dns.Fqdn(sel+"._domainkey."+domain), dns.TypeTXT)
		if err != nil {
			continue
		}
		if findTXTByPrefix(vals, "v=dkim1") != "" {
			res.DKIM = append(res.DKIM, sel)
		}
	}
	res.Findings = append(res.Findings, dkimFinding(res.DKIM))

	mtaTXT, err := queryRRStrings(ctx, client, server, dns.Fqdn("_mta-sts."+domain), dns.TypeTXT)
	if err != nil {
		res.Error = sanitizeDetail(err.Error())
		return res
	}
	mta := findTXTByPrefix(mtaTXT, "v=stsv1")
	res.MTASTS = mta
	res.Findings = append(res.Findings, mtaStsFinding(mta))
	return res
}

// spfFinding menilai policy SPF.
func spfFinding(spf string) emailSecurityCheck {
	switch {
	case spf == "":
		return emailSecurityCheck{Target: "SPF", State: "fail",
			Detail: "tidak ada TXT v=spf1 — spoofing pengirim mungkin; tambahkan SPF yang menyebut semua pengirim sah"}
	case spfHasAllMechanism(spf, "+all"):
		return emailSecurityCheck{Target: "SPF", State: "fail",
			Detail: "SPF memakai +all — SEMUA pengirim lolos; ganti ke -all setelah semua pengirim sah terdaftar"}
	case spfHasAllMechanism(spf, "?all"):
		return emailSecurityCheck{Target: "SPF", State: "warn",
			Detail: "SPF memakai ?all (neutral) — tidak memberi perlindungan; ganti ke -all"}
	case spfHasAllMechanism(spf, "~all"):
		return emailSecurityCheck{Target: "SPF", State: "warn",
			Detail: "SPF memakai ~all (softfail) — menandai tapi tidak menolak; pertimbangkan -all"}
	case spfHasAllMechanism(spf, "-all"):
		return emailSecurityCheck{Target: "SPF", State: "pass",
			Detail: "SPF memakai -all (hardfail): " + truncateFor(spf, 120)}
	default:
		return emailSecurityCheck{Target: "SPF", State: "warn",
			Detail: "SPF ada tapi tanpa mekanisme all eksplisit: " + truncateFor(spf, 120)}
	}
}

// dmarcFinding menilai policy DMARC.
func dmarcFinding(dmarc string) emailSecurityCheck {
	if dmarc == "" {
		return emailSecurityCheck{Target: "DMARC", State: "fail",
			Detail: "tidak ada TXT _dmarc — tambahkan v=DMARC1; p=reject (atau p=quarantine) + rua untuk laporan"}
	}
	policy := dmarcPolicy(dmarc)
	switch policy {
	case "reject":
		return emailSecurityCheck{Target: "DMARC", State: "pass",
			Detail: "p=reject: " + truncateFor(dmarc, 120)}
	case "quarantine":
		return emailSecurityCheck{Target: "DMARC", State: "warn",
			Detail: "p=quarantine (masuk spam, bukan ditolak); naikkan ke p=reject: " + truncateFor(dmarc, 100)}
	case "none":
		return emailSecurityCheck{Target: "DMARC", State: "warn",
			Detail: "p=none (monitor saja, tidak menolak) — tahap awal yang wajar; targetkan p=reject"}
	default:
		return emailSecurityCheck{Target: "DMARC", State: "warn",
			Detail: "DMARC tanpa policy p= yang dikenali: " + truncateFor(dmarc, 120)}
	}
}

// dkimFinding menyimpulkan hasil probe selector umum.
func dkimFinding(selectors []string) emailSecurityCheck {
	if len(selectors) == 0 {
		return emailSecurityCheck{Target: "DKIM", State: "warn",
			Detail: "tidak ada selector DKIM umum yang ditemukan (bisa memakai selector kustom — verifikasi di penyedia email)"}
	}
	return emailSecurityCheck{Target: "DKIM", State: "pass",
		Detail: "selector aktif: " + strings.Join(selectors, ", ")}
}

// mtaStsFinding menilai kehadiran MTA-STS.
func mtaStsFinding(v string) emailSecurityCheck {
	if v == "" {
		return emailSecurityCheck{Target: "MTA-STS", State: "warn",
			Detail: "tidak ada _mta-sts TXT — transport TLS tidak dipaksa (SMTP opportunistic); pertimbangkan MTA-STS + DANE"}
	}
	return emailSecurityCheck{Target: "MTA-STS", State: "pass", Detail: truncateFor(v, 120)}
}

// spfHasAllMechanism mendeteksi mekanisme "Xall" dengan kualifier
// opsional (mis. "+all", "~all", "-all", "all").
func spfHasAllMechanism(spf, want string) bool {
	for _, f := range strings.Fields(spf) {
		norm := f
		if !strings.HasPrefix(norm, "+") && !strings.HasPrefix(norm, "-") && !strings.HasPrefix(norm, "~") && !strings.HasPrefix(norm, "?") {
			norm = "+" + norm
		}
		if strings.EqualFold(norm, want) {
			return true
		}
	}
	return false
}

// dmarcPolicy mengambil nilai p= dari record DMARC (lowercase).
func dmarcPolicy(dmarc string) string {
	for _, f := range strings.Split(dmarc, ";") {
		f = strings.TrimSpace(f)
		if strings.HasPrefix(strings.ToLower(f), "p=") {
			return strings.ToLower(strings.TrimSpace(f[2:]))
		}
	}
	return ""
}

// findTXTByPrefix mencari TXT record yang dimulai dengan prefix
// (case-insensitive, mis. "v=spf1").
func findTXTByPrefix(txts []string, prefix string) string {
	for _, t := range txts {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(t)), strings.ToLower(prefix)) {
			return strings.TrimSpace(t)
		}
	}
	return ""
}

// queryRRStrings menjalankan satu query dan mengubah jawaban menjadi
// string ringkas (untuk MX: "10 mail.example.com").
func queryRRStrings(ctx context.Context, client *dns.Client, server, fqdn string, qtype uint16) ([]string, error) {
	m := new(dns.Msg)
	m.SetQuestion(fqdn, qtype)
	r, _, err := client.ExchangeContext(ctx, m, server)
	if err != nil {
		return nil, err
	}
	if r.Rcode != dns.RcodeSuccess {
		return nil, nil // NXDOMAIN dsb = tidak ada record
	}
	var out []string
	for _, rr := range r.Answer {
		switch v := rr.(type) {
		case *dns.TXT:
			out = append(out, strings.Join(v.Txt, " "))
		case *dns.MX:
			out = append(out, fmt.Sprintf("%d %s", v.Preference, strings.TrimSuffix(v.Mx, ".")))
		}
	}
	sort.Strings(out)
	return out, nil
}

func writeEmailArtifact(workdir string, results []emailDomainResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(workdir, "email_security.json"), append(b, '\n'), 0o644)
}
