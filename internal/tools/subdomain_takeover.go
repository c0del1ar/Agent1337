package tools

// subdomain_takeover — deteksi kandidat subdomain takeover: CNAME yang
// menunjuk ke layanan pihak ketiga yang sudah tidak meng-host apa pun
// (dangling). READ-ONLY: resolusi DNS + GET/HEAD ke host kanonik layanan;
// tidak ada klaim resource, tidak ada perubahan.
//
// PENTING: hasil hanya KANDIDAT. Konfirmasi takeover sungguhan butuh
// verifikasi manual (mis. apakah resource benar-benar bisa diklaim) —
// notes menyatakan itu secara eksplisit.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
	"golang.org/x/sync/errgroup"

	"agent1337/internal/registry"
)

// takeoverService satu fingerprint layanan yang bisa di-takeover.
type takeoverService struct {
	Name     string
	Suffixes []string // akhiran CNAME target
	// Markers: frasa di body respons yang menandakan resource hilang.
	Markers []string
	// ProbeURL: jika true, probe http://<cname-target> langsung.
	ProbeURL bool
}

// takeoverServices fingerprint layanan umum (pola can-i-take-over-xyz).
var takeoverServices = []takeoverService{
	{Name: "github-pages", Suffixes: []string{"github.io"}, ProbeURL: true,
		Markers: []string{"there isn't a github pages site here", "for root urls (like http://example.com), you must provide an index.html file"}},
	{Name: "heroku", Suffixes: []string{"herokuapp.com", "herokudns.com"}, ProbeURL: true,
		Markers: []string{"no such app", "heroku | no such app"}},
	{Name: "netlify", Suffixes: []string{"netlify.app", "netlify.com"}, ProbeURL: true,
		Markers: []string{"not found - request id"}},
	{Name: "vercel", Suffixes: []string{"vercel.app", "now.sh"}, ProbeURL: true,
		Markers: []string{"the deployment could not be found", "deployment not found"}},
	{Name: "s3", Suffixes: []string{"s3.amazonaws.com", "s3-website"}, ProbeURL: true,
		Markers: []string{"nosuchbucket", "the specified bucket does not exist"}},
	{Name: "azure", Suffixes: []string{"azurewebsites.net", "cloudapp.azure.com", "azurestaticapps.net", "blob.core.windows.net"}, ProbeURL: true,
		Markers: []string{"404 web site not found", "web app not found"}},
	{Name: "fastly", Suffixes: []string{"fastly.net"}, ProbeURL: true,
		Markers: []string{"fastly error: unknown domain"}},
	{Name: "pantheon", Suffixes: []string{"pantheonsite.io"}, ProbeURL: true,
		Markers: []string{"the gods are wise", "404 unknown site"}},
	{Name: "surge", Suffixes: []string{"surge.sh"}, ProbeURL: true,
		Markers: []string{"project not found"}},
	{Name: "bitbucket", Suffixes: []string{"bitbucket.io"}, ProbeURL: true,
		Markers: []string{"repository not found"}},
	{Name: "shopify", Suffixes: []string{"myshopify.com"}, ProbeURL: true,
		Markers: []string{"sorry, this shop is currently unavailable"}},
	{Name: "wordpress", Suffixes: []string{"wordpress.com"}, ProbeURL: true,
		Markers: []string{"do you want to register"}},
	{Name: "ghost", Suffixes: []string{"ghost.io"}, ProbeURL: true,
		Markers: []string{"domain is not configured"}},
	{Name: "flyio", Suffixes: []string{"fly.dev"}, ProbeURL: true,
		Markers: []string{"404 not found"}},
	{Name: "readthedocs", Suffixes: []string{"readthedocs.io"}, ProbeURL: true,
		Markers: []string{"unknown domain"}},
}

// takeoverBodyCap batas byte body probe.
const takeoverBodyCap = 64 << 10

// takeoverProbe adalah probe HTTP yang dipakai checkTakeover; var supaya
// test bisa menggantinya tanpa jaringan. Default: probeTakeoverMarker.
var takeoverProbe = probeTakeoverMarker

// SubdomainTakeover mengembalikan definisi tool `subdomain_takeover`.
func SubdomainTakeover() *registry.Tool {
	return &registry.Tool{
		Name:        "subdomain_takeover",
		Version:     "1.0.0",
		Category:    "discovery",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1583.001",
		MitreName:   "Acquire Infrastructure: Domains",
		MaxTargets:  64,
		ChainStates: []string{"candidate", "dangling"},
		Description: "Detect dangling-CNAME subdomain takeover candidates: names whose CNAME points at a known service (GitHub Pages, Heroku, S3, Azure, Netlify, Vercel, …) that no longer serves content. Findings are CANDIDATES only — manual confirmation is required before claiming anything. Read-only.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "Subdomains to check; may reference a previous task with task:<task_id>"},
			{Name: "resolver", Type: registry.ParamString,
				Description: "Optional DNS server IP:port; default: system resolver"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(5000), Min: i64(500), Max: i64(15000),
				Description: "Per-query timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(8), Min: i64(1), Max: i64(32),
				Description: "Parallel subdomains"},
		},
		Run: runSubdomainTakeover,
	}
}

type takeoverResult struct {
	Subdomain string   `json:"subdomain"`
	CNAMEs    []string `json:"cnames,omitempty"`
	Service   string   `json:"service,omitempty"`
	Evidence  string   `json:"evidence,omitempty"`
	State     string   `json:"state"` // candidate | dangling | safe | nodata | error
	Detail    string   `json:"detail,omitempty"`
}

func runSubdomainTakeover(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, _ := in.Params["targets"].([]string)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 5000)) * time.Millisecond
	conc := int(intParam(in.Params, "concurrency", 8))

	dnsClient := new(dns.Client)
	dnsClient.Timeout = timeout
	server, err := dnsRecordsServer(strParam(in.Params, "resolver", ""))
	if err != nil {
		return registry.Output{}, err
	}
	httpClient := &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse // jangan ikuti redirect; marker ada di respons asli
		},
	}

	total := int64(len(targets))
	ev.Progress(0, total)

	var mu sync.Mutex
	results := make([]takeoverResult, 0, len(targets))
	done := int64(0)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, raw := range targets {
		sub := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
		g.Go(func() error {
			res := checkTakeover(gctx, httpClient, dnsClient, server, sub)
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

	// Emisi deterministik setelah semua worker selesai.
	sort.Slice(results, func(i, j int) bool { return results[i].Subdomain < results[j].Subdomain })
	counts := map[string]int64{}
	for _, res := range results {
		counts[res.State]++
		switch res.State {
		case "candidate":
			ev.Row(registry.Row{Target: res.Subdomain, State: "candidate",
				Detail: sanitizeDetail(fmt.Sprintf("CNAME → %s (%s): %s", strings.Join(res.CNAMEs, ","), res.Service, res.Evidence)),
				Extra:  marshalAny(res)})
		case "dangling":
			ev.Row(registry.Row{Target: res.Subdomain, State: "dangling",
				Detail: sanitizeDetail(fmt.Sprintf("CNAME → %s tidak me-resolve apa pun (layanan %s)", strings.Join(res.CNAMEs, ","), res.Service)),
				Extra:  marshalAny(res)})
		case "safe", "nodata":
			ev.Row(registry.Row{Target: res.Subdomain, State: res.State, Detail: sanitizeDetail(res.Detail)})
		default:
			ev.Row(registry.Row{Target: res.Subdomain, State: "error", Detail: sanitizeDetail(res.Detail)})
		}
	}
	for _, c := range []struct {
		key string
		n   int64
	}{
		{"subdomains", int64(len(targets))},
		{"candidates", counts["candidate"]},
		{"dangling", counts["dangling"]},
		{"safe", counts["safe"]},
		{"nodata", counts["nodata"]},
		{"errors", counts["error"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writeTakeoverArtifact(in.Workdir, results); err != nil {
		ev.Log("error", "failed writing artifact: "+err.Error())
		return registry.Output{}, err
	}

	samples := make([]string, 0, 20)
	for _, res := range results {
		if len(samples) >= 20 {
			break
		}
		switch res.State {
		case "candidate":
			samples = append(samples, fmt.Sprintf("KANDIDAT %s → %s (%s)", res.Subdomain, strings.Join(res.CNAMEs, ","), res.Service))
		case "dangling":
			samples = append(samples, fmt.Sprintf("dangling %s → %s", res.Subdomain, strings.Join(res.CNAMEs, ",")))
		case "error":
			samples = append(samples, res.Subdomain+" error: "+truncateFor(res.Detail, 80))
		}
	}
	ev.Log("info", fmt.Sprintf("subdomain takeover finished: %d candidates, %d dangling, %d safe",
		counts["candidate"], counts["dangling"], counts["safe"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "subdomain_takeover",
			Counters: map[string]int64{
				"subdomains": int64(len(targets)), "candidates": counts["candidate"],
				"dangling": counts["dangling"], "safe": counts["safe"],
				"nodata": counts["nodata"], "errors": counts["error"],
			},
			Samples: samples,
			Notes: []string{
				"read-only: resolusi DNS + probe HTTP ke host kanonik layanan; tidak ada resource yang diklaim",
				"KANDIDAT saja — konfirmasi takeover sungguhan butuh verifikasi manual resource bisa diklaim",
				"fingerprint dari pola publik can-i-take-over-xyz; layanan/marker bisa berubah",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "subdomain_takeover.json", Kind: "json"}},
	}, nil
}

// checkTakeover menjalankan rantai CNAME → fingerprint → probe.
func checkTakeover(ctx context.Context, httpClient *http.Client, dnsClient *dns.Client, server, sub string) takeoverResult {
	res := takeoverResult{Subdomain: sub}
	if sub == "" {
		res.State = "error"
		res.Detail = "subdomain kosong"
		return res
	}

	cnames, err := resolveCNAMEChain(ctx, dnsClient, server, sub)
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	if len(cnames) == 0 {
		res.State = "nodata"
		res.Detail = "tidak ada CNAME (A/AAAA langsung atau NXDOMAIN)"
		return res
	}
	res.CNAMEs = cnames

	// Fingerprint: cocokkan CNAME terakhir ke daftar layanan.
	final := strings.ToLower(strings.TrimSuffix(cnames[len(cnames)-1], "."))
	var svc *takeoverService
	for i := range takeoverServices {
		for _, suffix := range takeoverServices[i].Suffixes {
			if strings.HasSuffix(final, suffix) {
				svc = &takeoverServices[i]
				break
			}
		}
		if svc != nil {
			break
		}
	}
	if svc == nil {
		res.State = "safe"
		res.Detail = fmt.Sprintf("CNAME → %s (bukan layanan dengan pola takeover dikenal)", final)
		return res
	}
	res.Service = svc.Name

	// Probe HTTP ke host kanonik layanan; marker "resource hilang" = kandidat.
	if svc.ProbeURL {
		marker, connected := takeoverProbe(ctx, httpClient, final, svc.Markers)
		if marker != "" {
			res.State = "candidate"
			res.Evidence = marker
			return res
		}
		if !connected {
			// Probe tidak menjawab sama sekali: bila host kanonik juga
			// tidak resolve, CNAME menggantung tanpa ujung yang hidup.
			ok, err := hostResolves(ctx, dnsClient, server, final)
			switch {
			case err == nil && !ok:
				res.State = "dangling"
				res.Detail = fmt.Sprintf("CNAME → %s tidak me-resolve apa pun (layanan %s)", final, svc.Name)
			case err == nil && ok:
				res.State = "safe"
				res.Detail = fmt.Sprintf("CNAME → %s (%s) resolve; HTTP tidak menjawab (firewall?)", final, svc.Name)
			default:
				res.State = "safe"
				res.Detail = fmt.Sprintf("CNAME → %s (%s) — probe HTTP gagal, status DNS tidak pasti", final, svc.Name)
			}
			return res
		}
		// Layanan menjawab tanpa marker → masih menyajikan konten.
		res.State = "safe"
		res.Detail = fmt.Sprintf("CNAME → %s (%s) masih menyajikan konten", final, svc.Name)
		return res
	}

	// Layanan tanpa probe HTTP: dangling bila host kanonik tidak resolve.
	ok, err := hostResolves(ctx, dnsClient, server, final)
	if err == nil && !ok {
		res.State = "dangling"
		res.Detail = fmt.Sprintf("CNAME → %s tidak me-resolve apa pun (layanan %s)", final, svc.Name)
		return res
	}
	res.State = "safe"
	res.Detail = fmt.Sprintf("CNAME → %s (%s) resolve normal", final, svc.Name)
	return res
}

// hostResolves melaporkan apakah nama punya A/AAAA record. Error hanya
// untuk kegagalan transport DNS (status tak pasti, bukan "tidak ada").
func hostResolves(ctx context.Context, client *dns.Client, server, name string) (bool, error) {
	fqdn := dns.Fqdn(name)
	for _, qtype := range []uint16{dns.TypeA, dns.TypeAAAA} {
		r, _, err := client.ExchangeContext(ctx, dnsQuestion(fqdn, qtype), server)
		if err != nil {
			return false, err
		}
		if r.Rcode == dns.RcodeSuccess && len(r.Answer) > 0 {
			return true, nil
		}
	}
	return false, nil
}

// resolveCNAMEChain mengikuti rantai CNAME (maks 8 lompatan).
func resolveCNAMEChain(ctx context.Context, client *dns.Client, server, name string) ([]string, error) {
	var chain []string
	cur := dns.Fqdn(name)
	for i := 0; i < 8; i++ {
		r, _, err := client.ExchangeContext(ctx, dnsQuestion(cur, dns.TypeCNAME), server)
		if err != nil {
			return chain, err
		}
		if r.Rcode != dns.RcodeSuccess {
			return chain, nil
		}
		var target string
		for _, rr := range r.Answer {
			if c, ok := rr.(*dns.CNAME); ok {
				target = c.Target
				break
			}
		}
		if target == "" {
			return chain, nil
		}
		next := strings.TrimSuffix(target, ".")
		// Loop guard.
		for _, prev := range chain {
			if strings.EqualFold(prev, next) {
				return chain, nil
			}
		}
		chain = append(chain, next)
		cur = dns.Fqdn(next)
	}
	return chain, nil
}

// dnsQuestion membuat pesan pertanyaan.
func dnsQuestion(fqdn string, qtype uint16) *dns.Msg {
	m := new(dns.Msg)
	m.SetQuestion(fqdn, qtype)
	return m
}

// probeTakeoverMarker GET host kanonik dan cari marker "resource hilang".
// Return (marker, connected): marker non-empty berarti kandidat;
// connected=false berarti HTTP tidak menjawab sama sekali.
func probeTakeoverMarker(ctx context.Context, client *http.Client, host string, markers []string) (string, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+host+"/", nil)
	if err != nil {
		return "", false
	}
	req.Header.Set("User-Agent", "Agent1337-subdomain_takeover/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, takeoverBodyCap))
	lower := strings.ToLower(string(body))
	for _, m := range markers {
		if strings.Contains(lower, strings.ToLower(m)) {
			return m, true
		}
	}
	return "", true
}

func writeTakeoverArtifact(workdir string, results []takeoverResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/subdomain_takeover.json", append(b, '\n'), 0o644)
}
