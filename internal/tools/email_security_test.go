package tools

// Test email_security: server DNS miekg in-process untuk MX/SPF/DMARC/
// DKIM/MTA-STS, unit parser policy (SPF/DMARC), determinisme, dan IPv6.
// Offline penuh.

import (
	"context"
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/miekg/dns"

	"agent1337/internal/registry"
)

// emailTestServer menjawab MX/TXT sesuai peta nama → nilai. Nama tanpa
// data dijawab NXDOMAIN (queryRRStrings → nil).
func emailTestServer(t *testing.T, txts map[string][]string, mx map[string][]string) string {
	t.Helper()
	ln, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	handler := func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(r)
		m.Authoritative = true
		if len(r.Question) > 0 {
			q := r.Question[0]
			name := strings.ToLower(strings.TrimSuffix(q.Name, "."))
			switch q.Qtype {
			case dns.TypeMX:
				if vals, ok := mx[name]; ok {
					for i, v := range vals {
						m.Answer = append(m.Answer, &dns.MX{
							Hdr:        dns.RR_Header{Name: q.Name, Rrtype: dns.TypeMX, Class: dns.ClassINET, Ttl: 300},
							Preference: uint16(10 + i), Mx: dns.Fqdn(v),
						})
					}
				} else {
					m.Rcode = dns.RcodeNameError
				}
			case dns.TypeTXT:
				if vals, ok := txts[name]; ok {
					for _, v := range vals {
						m.Answer = append(m.Answer, &dns.TXT{
							Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeTXT, Class: dns.ClassINET, Ttl: 300},
							Txt: []string{v},
						})
					}
				} else {
					m.Rcode = dns.RcodeNameError
				}
			default:
				m.Rcode = dns.RcodeNameError
			}
		}
		_ = w.WriteMsg(m)
	}
	server := &dns.Server{PacketConn: ln, Handler: dns.HandlerFunc(handler)}
	go server.ActivateAndServe()
	t.Cleanup(func() { server.Shutdown() })
	return ln.LocalAddr().String()
}

func TestEmailSecurityFullPass(t *testing.T) {
	addr := emailTestServer(t,
		map[string][]string{
			"example.test":                   {"v=spf1 include:_spf.example.test -all"},
			"_dmarc.example.test":            {"v=DMARC1; p=reject; rua=mailto:dmarc@example.test"},
			"google._domainkey.example.test": {"v=DKIM1; k=rsa; p=MIIB..."},
			"_mta-sts.example.test":          {"v=STSv1; id=20240101"},
		},
		map[string][]string{"example.test": {"mail.example.test", "mail2.example.test"}})

	em := &collectEmitter{}
	out, err := EmailSecurity().Run(context.Background(), registry.Input{
		TaskID: "t_email", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    []string{"example.test"},
			"resolver":   addr,
			"timeout_ms": int64(2000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["fail"] != 0 {
		t.Fatalf("fail = %d, ingin 0: %v", out.Summary.Counters["fail"], em.rows)
	}
	// MX/SPF/DMARC/DKIM/MTA-STS = 5 pass.
	if out.Summary.Counters["pass"] != 5 {
		t.Fatalf("pass = %d, ingin 5: %+v", out.Summary.Counters["pass"], em.rows)
	}
	if len(em.rows) != 5 {
		t.Fatalf("rows = %d, ingin 5", len(em.rows))
	}
	// Urutan check tetap: MX, SPF, DMARC, DKIM, MTA-STS.
	wantFragments := []string{"record MX", "SPF", "p=reject", "selector aktif", "STSv1"}
	for i, want := range wantFragments {
		if !strings.Contains(em.rows[i].Detail, want) {
			t.Errorf("row[%d].Detail = %q, ingin memuat %q", i, em.rows[i].Detail, want)
		}
		if em.rows[i].State != "pass" {
			t.Errorf("row[%d].State = %q, ingin pass", i, em.rows[i].State)
		}
	}
}

func TestEmailSecurityFailingDomain(t *testing.T) {
	// Domain tanpa apa-apa: MX fail, SPF fail, DMARC fail, DKIM warn,
	// MTA-STS warn.
	addr := emailTestServer(t, map[string][]string{}, map[string][]string{})

	em := &collectEmitter{}
	out, err := EmailSecurity().Run(context.Background(), registry.Input{
		TaskID: "t_email2", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    []string{"bare.test"},
			"resolver":   addr,
			"timeout_ms": int64(2000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["fail"] != 3 {
		t.Fatalf("fail = %d, ingin 3 (MX/SPF/DMARC): %+v", out.Summary.Counters["fail"], em.rows)
	}
	if out.Summary.Counters["warn"] != 2 {
		t.Fatalf("warn = %d, ingin 2 (DKIM/MTA-STS): %+v", out.Summary.Counters["warn"], em.rows)
	}
	// Setiap baris fail harus memuat remediasi yang bisa ditindaklanjuti.
	for _, r := range em.rows {
		if r.State == "fail" && len(r.Detail) < 20 {
			t.Errorf("detail fail terlalu pendek: %+v", r)
		}
	}
}

func TestEmailSecurityWeakPolicies(t *testing.T) {
	addr := emailTestServer(t,
		map[string][]string{
			"weak.test":        {"v=spf1 +all"},
			"_dmarc.weak.test": {"v=DMARC1; p=none"},
		},
		map[string][]string{"weak.test": {"mail.weak.test"}})

	em := &collectEmitter{}
	out, err := EmailSecurity().Run(context.Background(), registry.Input{
		TaskID: "t_email3", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    []string{"weak.test"},
			"resolver":   addr,
			"timeout_ms": int64(2000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// SPF +all = fail; DMARC p=none = warn.
	if out.Summary.Counters["fail"] != 1 {
		t.Fatalf("fail = %d, ingin 1 (+all): %+v", out.Summary.Counters["fail"], em.rows)
	}
	if out.Summary.Counters["warn"] != 3 {
		t.Fatalf("warn = %d, ingin 3 (p=none, DKIM, MTA-STS): %+v", out.Summary.Counters["warn"], em.rows)
	}
}

func TestEmailSecurityIPv6Loopback(t *testing.T) {
	ln, err := net.ListenPacket("udp6", "[::1]:0")
	if err != nil {
		t.Skipf("listener IPv6 loopback tidak tersedia: %v", err)
	}
	handler := func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(r)
		m.Authoritative = true
		if len(r.Question) > 0 && r.Question[0].Qtype == dns.TypeMX && strings.EqualFold(r.Question[0].Name, "v6.test.") {
			m.Answer = append(m.Answer, &dns.MX{
				Hdr:        dns.RR_Header{Name: r.Question[0].Name, Rrtype: dns.TypeMX, Class: dns.ClassINET, Ttl: 60},
				Preference: 10, Mx: "mail.v6.test.",
			})
		} else {
			m.Rcode = dns.RcodeNameError
		}
		_ = w.WriteMsg(m)
	}
	server := &dns.Server{PacketConn: ln, Handler: dns.HandlerFunc(handler)}
	go server.ActivateAndServe()
	t.Cleanup(func() { server.Shutdown() })

	em := &collectEmitter{}
	if _, err := EmailSecurity().Run(context.Background(), registry.Input{
		TaskID: "t_email_v6", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    []string{"v6.test"},
			"resolver":   ln.LocalAddr().String(),
			"timeout_ms": int64(2000),
		},
	}, em); err != nil {
		t.Fatalf("Run: %v", err)
	}
	// MX pass terlihat; sisanya fail/warn — yang penting alur via [::1] jalan.
	var mxPass bool
	for _, r := range em.rows {
		if r.State == "pass" && strings.Contains(r.Detail, "mail.v6.test") {
			mxPass = true
		}
	}
	if !mxPass {
		t.Fatalf("MX pass via [::1] tidak terlihat: %+v", em.rows)
	}
}

func TestEmailSecurityDeterminism(t *testing.T) {
	addr := emailTestServer(t,
		map[string][]string{"det.test": {"v=spf1 -all"}, "_dmarc.det.test": {"v=DMARC1; p=quarantine"}},
		map[string][]string{"det.test": {"m.det.test"}})
	run := func() string {
		em := &collectEmitter{}
		_, err := EmailSecurity().Run(context.Background(), registry.Input{
			TaskID: "t_det", Workdir: t.TempDir(),
			Params: map[string]any{
				"targets":     []string{"det.test", "bare.test"},
				"resolver":    addr,
				"timeout_ms":  int64(2000),
				"concurrency": int64(4),
			},
		}, em)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		var b strings.Builder
		for _, r := range em.rows {
			fmt.Fprintf(&b, "%s|%s|%s\n", r.Target, r.State, r.Detail)
		}
		return b.String()
	}
	if a, b := run(), run(); a != b {
		t.Fatalf("dua run berbeda:\n%s\nvs\n%s", a, b)
	}
}

// ---- unit parser policy ----

func TestSPFFinding(t *testing.T) {
	cases := []struct {
		spf  string
		want string
	}{
		{"", "fail"},
		{"v=spf1 include:x.com +all", "fail"},
		{"v=spf1 ~all", "warn"},
		{"v=spf1 ?all", "warn"},
		{"v=spf1 include:x.com -all", "pass"},
		{"v=spf1 include:x.com all", "fail"}, // "all" polos = "+all"
		{"v=spf1 include:x.com", "warn"},     // tanpa all eksplisit
	}
	for _, c := range cases {
		if got := spfFinding(c.spf).State; got != c.want {
			t.Errorf("spfFinding(%q) = %q, ingin %q", c.spf, got, c.want)
		}
	}
}

func TestDMARCFinding(t *testing.T) {
	cases := []struct {
		dmarc string
		want  string
	}{
		{"", "fail"},
		{"v=DMARC1; p=reject", "pass"},
		{"v=DMARC1; p=quarantine; rua=mailto:x", "warn"},
		{"v=DMARC1; p=none", "warn"},
		{"v=DMARC1; sp=reject", "warn"}, // tanpa p= → warn, bukan pass
		{"v=DMARC1; p=REJECT", "pass"},  // case-insensitive
	}
	for _, c := range cases {
		if got := dmarcFinding(c.dmarc).State; got != c.want {
			t.Errorf("dmarcFinding(%q) = %q, ingin %q", c.dmarc, got, c.want)
		}
	}
}

func TestSPFHasAllMechanism(t *testing.T) {
	if !spfHasAllMechanism("v=spf1 include:x -all", "-all") {
		t.Error("-all tidak terdeteksi")
	}
	if spfHasAllMechanism("v=spf1 include:all -all", "+all") {
		t.Error("include:all salah dianggap +all")
	}
	if !spfHasAllMechanism("v=spf1 +all", "+all") {
		t.Error("+all tidak terdeteksi")
	}
	if spfHasAllMechanism("v=spf1 -all", "+all") {
		t.Error("-all salah dianggap +all")
	}
}

func TestFindTXTByPrefix(t *testing.T) {
	txts := []string{"some-verification=abc", "V=SPF1 include:x -all", "other"}
	if got := findTXTByPrefix(txts, "v=spf1"); !strings.HasPrefix(got, "V=SPF1") {
		t.Errorf("findTXTByPrefix = %q", got)
	}
	if got := findTXTByPrefix(txts, "v=dmarc1"); got != "" {
		t.Errorf("prefix tak ada = %q", got)
	}
}

func TestDmarcPolicy(t *testing.T) {
	if got := dmarcPolicy("v=DMARC1; p=reject; rua=x"); got != "reject" {
		t.Errorf("dmarcPolicy = %q", got)
	}
	if got := dmarcPolicy("v=DMARC1; sp=none"); got != "" {
		t.Errorf("dmarcPolicy tanpa p= = %q", got)
	}
}

// FuzzSpfPolicy: string policy acak → classifier tidak panic dan hanya
// mengembalikan state yang dikenal.
func FuzzSpfPolicy(f *testing.F) {
	f.Add("v=spf1 include:_spf.google.com -all")
	f.Add("v=spf1 +all")
	f.Add("v=DMARC1; p=reject")
	f.Add("")
	f.Add("v=spf1 ~all v=DMARC1; p=none")

	f.Fuzz(func(t *testing.T, s string) {
		switch st := spfFinding(s).State; st {
		case "pass", "fail", "warn", "skip":
		default:
			t.Errorf("spfFinding state tak dikenal: %q", st)
		}
		switch st := dmarcFinding(s).State; st {
		case "pass", "fail", "warn", "skip":
		default:
			t.Errorf("dmarcFinding state tak dikenal: %q", st)
		}
		_ = dmarcPolicy(s)
	})
}
