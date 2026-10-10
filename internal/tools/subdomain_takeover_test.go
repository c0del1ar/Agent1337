package tools

// Test subdomain_takeover: server DNS miekg in-process untuk rantai CNAME,
// probe HTTP diganti via var takeoverProbe (target CNAME adalah nama
// layanan, bukan alamat server lokal), jadi seluruh alur offline.

import (
	"context"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/miekg/dns"

	"agent1337/internal/registry"
)

// withTakeoverProbe mengganti probe HTTP dengan fungsi deterministik.
// probe(canonicalHost) → (marker, connected).
func withTakeoverProbe(t *testing.T, probe func(host string) (string, bool)) {
	t.Helper()
	old := takeoverProbe
	takeoverProbe = func(_ context.Context, _ *http.Client, host string, _ []string) (string, bool) {
		return probe(host)
	}
	t.Cleanup(func() { takeoverProbe = old })
}

// takeoverDNSServer mengangkat server UDP yang menjawab CNAME dari peta
// (nama fqdn lowercase) dan A/AAAA dari aRecords; sisanya NXDOMAIN.
func takeoverDNSServer(t *testing.T, cnames map[string]string, aRecords map[string]bool) string {
	t.Helper()
	handler := func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(r)
		m.Authoritative = true
		if len(r.Question) > 0 {
			q := r.Question[0]
			name := strings.ToLower(q.Name)
			switch q.Qtype {
			case dns.TypeCNAME:
				if target, ok := cnames[name]; ok {
					m.Answer = append(m.Answer, &dns.CNAME{
						Hdr:    dns.RR_Header{Name: q.Name, Rrtype: dns.TypeCNAME, Class: dns.ClassINET, Ttl: 60},
						Target: dns.Fqdn(target),
					})
				} else {
					m.Rcode = dns.RcodeNameError
				}
			case dns.TypeA, dns.TypeAAAA:
				if aRecords[strings.TrimSuffix(name, ".")] {
					m.Answer = append(m.Answer, &dns.A{
						Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60},
						A:   net.ParseIP("192.0.2.1"),
					})
				} else {
					m.Rcode = dns.RcodeNameError
				}
			}
		}
		_ = w.WriteMsg(m)
	}
	ln, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	server := &dns.Server{PacketConn: ln, Handler: dns.HandlerFunc(handler)}
	go server.ActivateAndServe()
	t.Cleanup(func() { server.Shutdown() })
	return ln.LocalAddr().String()
}

func TestSubdomainTakeoverCandidate(t *testing.T) {
	// blog.example.test → CNAME → example.github.io → marker GitHub Pages.
	addr := takeoverDNSServer(t, map[string]string{
		"blog.example.test.": "example.github.io.",
	}, nil)
	withTakeoverProbe(t, func(host string) (string, bool) {
		if host != "example.github.io" {
			t.Fatalf("probe host = %q", host)
		}
		return "there isn't a github pages site here", true
	})

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := SubdomainTakeover().Run(context.Background(), registry.Input{
		TaskID: "t_take", Workdir: workdir,
		Params: map[string]any{
			"targets":     []string{"blog.example.test"},
			"resolver":    addr,
			"timeout_ms":  int64(2000),
			"concurrency": int64(2),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["candidates"] != 1 {
		t.Fatalf("candidates = %d, ingin 1: %v", out.Summary.Counters["candidates"], out.Summary.Counters)
	}
	if len(em.rows) != 1 || em.rows[0].State != "candidate" {
		t.Fatalf("rows = %+v", em.rows)
	}
	if !strings.Contains(em.rows[0].Detail, "github-pages") {
		t.Errorf("detail = %q", em.rows[0].Detail)
	}
	var sawCandidateNote bool
	for _, n := range out.Summary.Notes {
		if strings.Contains(n, "KANDIDAT") {
			sawCandidateNote = true
		}
	}
	if !sawCandidateNote {
		t.Errorf("notes harus menegaskan kandidat: %v", out.Summary.Notes)
	}
}

func TestSubdomainTakeoverDangling(t *testing.T) {
	// CNAME ke layanan dikenal, probe tidak connect, host kanonik tidak
	// resolve → dangling (bukan candidate).
	addr := takeoverDNSServer(t, map[string]string{
		"old.example.test.": "gone.herokuapp.com.",
	}, nil)
	withTakeoverProbe(t, func(host string) (string, bool) {
		return "", false // HTTP tidak menjawab
	})

	em := &collectEmitter{}
	out, err := SubdomainTakeover().Run(context.Background(), registry.Input{
		TaskID: "t_take2", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    []string{"old.example.test"},
			"resolver":   addr,
			"timeout_ms": int64(2000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["dangling"] != 1 {
		t.Fatalf("dangling = %d, ingin 1", out.Summary.Counters["dangling"])
	}
	if len(em.rows) != 1 || em.rows[0].State != "dangling" {
		t.Fatalf("rows = %+v", em.rows)
	}
}

func TestSubdomainTakeoverSafeAndNodata(t *testing.T) {
	addr := takeoverDNSServer(t, map[string]string{
		"live.example.test.":  "ok.herokuapp.com.",          // probe connect, no marker → safe
		"plain.example.test.": "other.unknown-svc.example.", // bukan layanan dikenal → safe
	}, map[string]bool{"ok.herokuapp.com": true})
	withTakeoverProbe(t, func(host string) (string, bool) {
		return "", true // konten tersaji, tanpa marker
	})

	em := &collectEmitter{}
	out, err := SubdomainTakeover().Run(context.Background(), registry.Input{
		TaskID: "t_take3", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    []string{"live.example.test", "plain.example.test", "void.example.test"},
			"resolver":   addr,
			"timeout_ms": int64(2000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["safe"] != 2 {
		t.Fatalf("safe = %d, ingin 2: %v", out.Summary.Counters["safe"], out.Summary.Counters)
	}
	if out.Summary.Counters["nodata"] != 1 {
		t.Fatalf("nodata = %d, ingin 1 (void tanpa CNAME)", out.Summary.Counters["nodata"])
	}
	byTarget := map[string]string{}
	for _, r := range em.rows {
		byTarget[r.Target] = r.State
	}
	if byTarget["live.example.test"] != "safe" || byTarget["plain.example.test"] != "safe" || byTarget["void.example.test"] != "nodata" {
		t.Fatalf("rows = %+v", em.rows)
	}
}

func TestSubdomainTakeoverErrorAndDeterminism(t *testing.T) {
	addr := takeoverDNSServer(t, map[string]string{
		"b.example.test.": "b.github.io.",
		"a.example.test.": "a.github.io.",
	}, nil)
	withTakeoverProbe(t, func(host string) (string, bool) {
		if strings.HasPrefix(host, "a.") {
			return "there isn't a github pages site here", true
		}
		return "", true
	})

	// Resolver mati → error row, bukan fatal.
	closed := findClosedLoopbackPort(t)
	em := &collectEmitter{}
	out, err := SubdomainTakeover().Run(context.Background(), registry.Input{
		TaskID: "t_take4", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    []string{"a.example.test", "b.example.test"},
			"resolver":   "127.0.0.1:" + itoa(closed),
			"timeout_ms": int64(400),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["errors"] != 2 {
		t.Fatalf("errors = %d, ingin 2", out.Summary.Counters["errors"])
	}

	// Determinisme dengan resolver hidup.
	run := func() []string {
		em := &collectEmitter{}
		_, err := SubdomainTakeover().Run(context.Background(), registry.Input{
			TaskID: "t_det", Workdir: t.TempDir(),
			Params: map[string]any{
				"targets":     []string{"b.example.test", "a.example.test"},
				"resolver":    addr,
				"timeout_ms":  int64(2000),
				"concurrency": int64(2),
			},
		}, em)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		var got []string
		for _, r := range em.rows {
			got = append(got, r.Target+"|"+r.State+"|"+r.Detail)
		}
		return got
	}
	x, y := run(), run()
	if strings.Join(x, "\n") != strings.Join(y, "\n") {
		t.Fatalf("dua run berbeda:\n%v\nvs\n%v", x, y)
	}
	if len(x) != 2 || !strings.HasPrefix(x[0], "a.example.test|candidate") || !strings.HasPrefix(x[1], "b.example.test|safe") {
		t.Fatalf("rows = %v", x)
	}
}

// ---- pure ----

func TestResolveCNAMEChainLoopGuard(t *testing.T) {
	// a → b → a: loop harus berhenti tanpa hang.
	addr := takeoverDNSServer(t, map[string]string{
		"a.example.test.": "b.example.test.",
		"b.example.test.": "a.example.test.",
	}, nil)
	client := new(dns.Client)
	chain, err := resolveCNAMEChain(context.Background(), client, addr, "a.example.test")
	if err != nil {
		t.Fatalf("resolveCNAMEChain: %v", err)
	}
	if len(chain) > 2 {
		t.Fatalf("chain = %v, loop guard gagal", chain)
	}
}

// FuzzTakeoverServiceSuffixMatch: CNAME acak → fingerprint tidak panic.
func FuzzTakeoverServiceSuffixMatch(f *testing.F) {
	f.Add("example.github.io")
	f.Add("x.herokuapp.com")
	f.Add("")
	f.Add(".")
	f.Add(strings.Repeat("a", 300) + ".s3.amazonaws.com")

	f.Fuzz(func(t *testing.T, final string) {
		final = strings.ToLower(strings.TrimSuffix(final, "."))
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
	})
}
