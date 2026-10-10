package tools

// email_osint — OSINT identitas dari alamat email: validasi bentuk,
// provider heuristik (gmail/outlook/… vs domain kustom), keberadaan akun
// Gravatar (hash MD5 — alamat tidak pernah dikirim ke pihak ketiga), dan
// record MX domain. READ-ONLY + PASIF: tidak ada email yang dikirim.
//
// Hasil yang bisa dirantai: domain kustom yang ditemukan dari alamat
// (state "custom_domain") — domain itu bisa masuk ke dns_records,
// whois_lookup, cert_transparency, email_security, subdomain_takeover.
//
// Pemeriksaan breach publik (HIBP dll.) sengaja TIDAK dilakukan: butuh
// API key berbayar dan mengirim alamat penuh pihak ketiga.

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
	"golang.org/x/sync/errgroup"

	"agent1337/internal/registry"
)

// emailOSINTGravatarBase URL dasar Gravatar; test mengganti var ini.
var emailOSINTGravatarBase = "https://gravatar.com"

// emailOSINTBodyCap batas byte respons avatar check.
const emailOSINTBodyCap = 4 << 10

// emailAddrPattern bentuk alamat yang bisa diproses (defensif; validasi
// penuh RFC 5322 sengaja tidak dicoba — itu bukan tujuan tool ini).
var emailAddrPattern = regexp.MustCompile(`^[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}$`)

// emailProviderDomains pemetaan domain consumer umum → provider.
var emailProviderDomains = map[string]string{
	"gmail.com":      "google",
	"googlemail.com": "google",
	"outlook.com":    "microsoft",
	"hotmail.com":    "microsoft",
	"live.com":       "microsoft",
	"msn.com":        "microsoft",
	"yahoo.com":      "yahoo",
	"ymail.com":      "yahoo",
	"icloud.com":     "apple",
	"me.com":         "apple",
	"mac.com":        "apple",
	"proton.me":      "proton",
	"protonmail.com": "proton",
	"pm.me":          "proton",
	"gmx.com":        "gmx",
	"gmx.de":         "gmx",
	"mail.com":       "mail.com",
	"zoho.com":       "zoho",
	"aol.com":        "aol",
	"tutanota.com":   "tuta",
	"tuta.io":        "tuta",
	"yandex.com":     "yandex",
	"yandex.ru":      "yandex",
	"qq.com":         "tencent",
	"163.com":        "netease",
	"126.com":        "netease",
}

// EmailOSINT mengembalikan definisi tool `email_osint`.
func EmailOSINT() *registry.Tool {
	return &registry.Tool{
		Name:        "email_osint",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1589.002",
		MitreName:   "Gather Victim Identity Information: Email Addresses",
		MaxTargets:  32,
		ChainStates: []string{"custom_domain"},
		Description: "Profile email addresses passively: syntax check, provider heuristic (consumer vs custom domain), Gravatar account presence (only the MD5 hash leaves the machine), and MX records of the domain. Custom domains found in the addresses are emitted as chainable rows. No email is ever sent; the full address is never sent to any third party.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamString, Required: true,
				Description: "Email addresses to profile, comma/newline separated (max 32)"},
			{Name: "resolver", Type: registry.ParamString,
				Description: "Optional DNS server IP:port; default: system resolver"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(5000), Min: i64(500), Max: i64(15000),
				Description: "Per-query timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(4), Min: i64(1), Max: i64(16),
				Description: "Parallel addresses"},
		},
		Run: runEmailOSINT,
	}
}

type emailOSINTResult struct {
	Email       string   `json:"email"`
	Valid       bool     `json:"valid"`
	Local       string   `json:"local,omitempty"`
	Domain      string   `json:"domain,omitempty"`
	Provider    string   `json:"provider,omitempty"` // consumer provider atau "custom"
	MX          []string `json:"mx,omitempty"`
	Gravatar    bool     `json:"gravatar"`
	GravatarURL string   `json:"gravatar_url,omitempty"`
	State       string   `json:"state"` // profile | invalid | error
	Detail      string   `json:"detail,omitempty"`
}

func runEmailOSINT(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	raw, _ := in.Params["targets"].(string)
	targets := splitCommaList(raw)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	if len(targets) > 32 {
		targets = targets[:32]
	}
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 5000)) * time.Millisecond
	conc := int(intParam(in.Params, "concurrency", 4))

	dnsClient := new(dns.Client)
	dnsClient.Timeout = timeout
	server, err := dnsRecordsServer(strParam(in.Params, "resolver", ""))
	if err != nil {
		return registry.Output{}, err
	}
	httpClient := &http.Client{Timeout: timeout}

	total := int64(len(targets))
	ev.Progress(0, total)

	var mu sync.Mutex
	results := make([]emailOSINTResult, 0, len(targets))
	done := int64(0)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, raw := range targets {
		email := strings.TrimSpace(raw)
		g.Go(func() error {
			res := profileEmail(gctx, httpClient, dnsClient, server, email)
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
	sort.Slice(results, func(i, j int) bool { return results[i].Email < results[j].Email })

	counts := map[string]int64{}
	customDomains := map[string]bool{}
	for _, res := range results {
		counts[res.State]++
		if res.Gravatar {
			counts["gravatar"]++
		}
		if res.Valid && res.Provider == "custom" && res.Domain != "" {
			customDomains[res.Domain] = true
		}

		detail := res.Detail
		if detail == "" {
			switch res.State {
			case "profile":
				detail = fmt.Sprintf("domain=%s provider=%s mx=%d", res.Domain, res.Provider, len(res.MX))
				if res.Gravatar {
					detail += " gravatar=ada"
				}
			case "invalid":
				detail = "bentuk alamat tidak valid"
			}
		}
		ev.Row(registry.Row{Target: res.Email, State: res.State, Detail: sanitizeDetail(detail), Extra: marshalAny(res)})
	}
	// Baris domain kustom (chainable): satu per domain unik, terurut.
	domains := make([]string, 0, len(customDomains))
	for d := range customDomains {
		domains = append(domains, d)
	}
	sort.Strings(domains)
	for _, d := range domains {
		ev.Row(registry.Row{Target: d, State: "custom_domain",
			Detail: "domain kustom dari alamat email — bisa dirantai ke dns_records/whois_lookup/email_security"})
	}

	for _, c := range []struct {
		key string
		n   int64
	}{
		{"emails", int64(len(targets))},
		{"profiles", counts["profile"]},
		{"custom_domains", int64(len(domains))},
		{"gravatar", counts["gravatar"]},
		{"invalid", counts["invalid"]},
		{"errors", counts["error"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writeEmailOSINTArtifact(in.Workdir, results); err != nil {
		ev.Log("error", "failed writing artifact: "+err.Error())
		return registry.Output{}, err
	}

	samples := make([]string, 0, 20)
	for _, res := range results {
		if len(samples) >= 20 {
			break
		}
		switch res.State {
		case "profile":
			s := fmt.Sprintf("%s domain=%s provider=%s mx=%d", res.Email, res.Domain, res.Provider, len(res.MX))
			if res.Gravatar {
				s += " gravatar=yes"
			}
			samples = append(samples, s)
		case "error":
			samples = append(samples, res.Email+" error: "+truncateFor(res.Detail, 80))
		default:
			samples = append(samples, res.Email+" invalid")
		}
	}
	ev.Log("info", fmt.Sprintf("email osint finished: %d profiles, %d custom domains, %d gravatar, %d invalid, %d error",
		counts["profile"], len(domains), counts["gravatar"], counts["invalid"], counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "email_osint",
			Counters: map[string]int64{
				"emails": int64(len(targets)), "profiles": counts["profile"],
				"custom_domains": int64(len(domains)), "gravatar": counts["gravatar"],
				"invalid": counts["invalid"], "errors": counts["error"],
			},
			Samples: samples,
			Notes: []string{
				"PASIF: tidak ada email dikirim; pihak ketiga (gravatar) hanya menerima HASH MD5, bukan alamat",
				"MX ada ≠ mailbox ada: catch-all dan mailbox penuh tidak terdeteksi dari luar",
				"domain kustom muncul sebagai baris chainable state custom_domain",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "email_osint.json", Kind: "json"}},
	}, nil
}

// profileEmail menjalankan seluruh pemeriksaan untuk satu alamat.
func profileEmail(ctx context.Context, httpClient *http.Client, dnsClient *dns.Client, server, email string) emailOSINTResult {
	res := emailOSINTResult{Email: email}
	if !emailAddrPattern.MatchString(email) || strings.Count(email, "@") != 1 {
		res.State = "invalid"
		return res
	}
	res.Valid = true
	at := strings.LastIndex(email, "@")
	res.Local, res.Domain = email[:at], strings.ToLower(email[at+1:])

	// Provider heuristik.
	if p, ok := emailProviderDomains[res.Domain]; ok {
		res.Provider = p
	} else {
		res.Provider = "custom"
	}

	// MX domain.
	mx, err := queryRRStrings(ctx, dnsClient, server, dns.Fqdn(res.Domain), dns.TypeMX)
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail("MX: " + err.Error())
		return res
	}
	res.MX = mx

	// Gravatar: hanya hash MD5 yang keluar dari mesin ini.
	res.Gravatar, res.GravatarURL = checkGravatar(ctx, httpClient, email)

	res.State = "profile"
	if len(mx) == 0 {
		res.Detail = "tidak ada MX — domain tidak menerima email (atau MX implisit)"
	}
	return res
}

// checkGravatar memeriksa keberadaan avatar untuk hash MD5 alamat.
// Return (ada, url). Error jaringan dianggap "tidak diketahui" (false).
func checkGravatar(ctx context.Context, client *http.Client, email string) (bool, string) {
	sum := md5.Sum([]byte(strings.ToLower(strings.TrimSpace(email))))
	hash := hex.EncodeToString(sum[:])
	u := emailOSINTGravatarBase + "/avatar/" + hash + "?d=404"
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, u, nil)
	if err != nil {
		return false, ""
	}
	req.Header.Set("User-Agent", "Agent1337-email_osint/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return false, ""
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, emailOSINTBodyCap))
	if resp.StatusCode == http.StatusOK {
		return true, emailOSINTGravatarBase + "/" + hash
	}
	return false, ""
}

func writeEmailOSINTArtifact(workdir string, results []emailOSINTResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/email_osint.json", append(b, '\n'), 0o644)
}
