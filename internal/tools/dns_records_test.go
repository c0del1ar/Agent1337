package tools

// Test dns_records: server DNS miekg in-process (UDP v4 + IPv6 loopback),
// determinisme emisi baris, dan bentuk jawaban per tipe. Offline penuh.

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/miekg/dns"

	"agent1337/internal/registry"
)

// dnsRecordsTestServer mengangkat server UDP yang menjawab dari peta
// (nama|tipe) → RR. Tipe tanpa data dijawab NXDOMAIN.
func dnsRecordsTestServer(t *testing.T, network, addr string, answers map[string][]dns.RR) string {
	t.Helper()
	ln, err := net.ListenPacket(network, addr)
	if err != nil {
		t.Skipf("listen %s %s: %v", network, addr, err)
	}
	handler := func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(r)
		m.Authoritative = true
		if len(r.Question) > 0 {
			q := r.Question[0]
			key := strings.ToLower(q.Name) + "|" + dns.TypeToString[q.Qtype]
			if rrs, ok := answers[key]; ok {
				m.Answer = append(m.Answer, rrs...)
			} else {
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

func TestDNSRecordsAllCommonTypes(t *testing.T) {
	answers := map[string][]dns.RR{
		"www.example.test.|A":     {&dns.A{Hdr: dns.RR_Header{Name: "www.example.test.", Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 300}, A: net.ParseIP("192.0.2.10")}},
		"www.example.test.|AAAA":  {&dns.AAAA{Hdr: dns.RR_Header{Name: "www.example.test.", Rrtype: dns.TypeAAAA, Class: dns.ClassINET, Ttl: 300}, AAAA: net.ParseIP("2001:db8::10")}},
		"www.example.test.|MX":    {&dns.MX{Hdr: dns.RR_Header{Name: "www.example.test.", Rrtype: dns.TypeMX, Class: dns.ClassINET, Ttl: 600}, Preference: 10, Mx: "mail.example.test."}},
		"www.example.test.|NS":    {&dns.NS{Hdr: dns.RR_Header{Name: "www.example.test.", Rrtype: dns.TypeNS, Class: dns.ClassINET, Ttl: 3600}, Ns: "ns1.example.test."}},
		"www.example.test.|TXT":   {&dns.TXT{Hdr: dns.RR_Header{Name: "www.example.test.", Rrtype: dns.TypeTXT, Class: dns.ClassINET, Ttl: 300}, Txt: []string{"v=spf1 -all"}}},
		"www.example.test.|CNAME": {},
		"www.example.test.|SOA":   {&dns.SOA{Hdr: dns.RR_Header{Name: "www.example.test.", Rrtype: dns.TypeSOA, Class: dns.ClassINET, Ttl: 900}, Ns: "ns1.example.test.", Mbox: "admin.example.test.", Serial: 42}},
		"www.example.test.|CAA":   {&dns.CAA{Hdr: dns.RR_Header{Name: "www.example.test.", Rrtype: dns.TypeCAA, Class: dns.ClassINET, Ttl: 300}, Flag: 0, Tag: "issue", Value: "letsencrypt.org"}},
	}
	addr := dnsRecordsTestServer(t, "udp4", "127.0.0.1:0", answers)

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := DNSRecords().Run(context.Background(), registry.Input{
		TaskID: "t_dnsrec", Workdir: workdir,
		Params: map[string]any{
			"targets":    []string{"www.example.test"},
			"types":      "all",
			"resolver":   addr,
			"timeout_ms": int64(2000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["resolved_hosts"] != 1 {
		t.Fatalf("resolved_hosts = %d, ingin 1", out.Summary.Counters["resolved_hosts"])
	}
	// 7 record (semua kecuali CNAME yang kosong).
	if out.Summary.Counters["records"] != 7 {
		t.Fatalf("records = %d, ingin 7: %v", out.Summary.Counters["records"], out.Summary.Samples)
	}
	// Baris target: satu state resolved dengan detail A/AAAA.
	if len(em.rows) != 1 || em.rows[0].State != "resolved" {
		t.Fatalf("rows = %+v", em.rows)
	}
	if !strings.Contains(em.rows[0].Detail, "192.0.2.10") || !strings.Contains(em.rows[0].Detail, "2001:db8::10") {
		t.Errorf("detail = %q", em.rows[0].Detail)
	}
	// Artifact txt memuat semua record, terurut.
	raw, err := os.ReadFile(filepath.Join(workdir, "dns-records.txt"))
	if err != nil {
		t.Fatal(err)
	}
	txt := string(raw)
	for _, want := range []string{"A 192.0.2.10", "AAAA 2001:db8::10", "MX 10 mail.example.test", "NS ns1.example.test", "TXT v=spf1 -all", "SOA ", "CAA 0 issue"} {
		if !strings.Contains(txt, want) {
			t.Errorf("dns-records.txt tidak memuat %q:\n%s", want, txt)
		}
	}
}

func TestDNSRecordsPTRForIP(t *testing.T) {
	answers := map[string][]dns.RR{
		"10.2.0.192.in-addr.arpa.|PTR": {&dns.PTR{Hdr: dns.RR_Header{Name: "10.2.0.192.in-addr.arpa.", Rrtype: dns.TypePTR, Class: dns.ClassINET, Ttl: 900}, Ptr: "host.example.test."}},
	}
	addr := dnsRecordsTestServer(t, "udp4", "127.0.0.1:0", answers)

	em := &collectEmitter{}
	out, err := DNSRecords().Run(context.Background(), registry.Input{
		TaskID: "t_dnsrec_ptr", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    []string{"192.0.2.10"},
			"resolver":   addr,
			"timeout_ms": int64(2000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["records"] != 1 {
		t.Fatalf("records = %d, ingin 1 (PTR)", out.Summary.Counters["records"])
	}
	if len(em.rows) != 1 || em.rows[0].State != "record" {
		t.Fatalf("rows = %+v, IP tanpa A/AAAA harus state record", em.rows)
	}
	if !strings.Contains(em.rows[0].Detail, "PTR") {
		t.Errorf("detail = %q", em.rows[0].Detail)
	}
}

func TestDNSRecordsNoRecordAndError(t *testing.T) {
	addr := dnsRecordsTestServer(t, "udp4", "127.0.0.1:0", map[string][]dns.RR{})

	em := &collectEmitter{}
	out, err := DNSRecords().Run(context.Background(), registry.Input{
		TaskID: "t_dnsrec_empty", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    []string{"nothing.example.test"},
			"resolver":   addr,
			"timeout_ms": int64(2000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(em.rows) != 1 || em.rows[0].State != "no_record" {
		t.Fatalf("rows = %+v, ingin no_record (NXDOMAIN)", em.rows)
	}
	if out.Summary.Counters["errors"] != 0 {
		t.Fatalf("errors = %d, NXDOMAIN bukan error", out.Summary.Counters["errors"])
	}

	// Server mati → error counter + row error, task tetap sukses.
	closed := findClosedLoopbackPort(t)
	em2 := &collectEmitter{}
	out2, err := DNSRecords().Run(context.Background(), registry.Input{
		TaskID: "t_dnsrec_err", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    []string{"x.example.test"},
			"resolver":   "127.0.0.1:" + itoa(closed),
			"timeout_ms": int64(300),
		},
	}, em2)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out2.Summary.Counters["errors"] == 0 {
		t.Fatalf("errors = 0, ingin > 0 saat resolver mati")
	}
	if len(em2.rows) != 1 || em2.rows[0].State != "error" {
		t.Fatalf("rows = %+v", em2.rows)
	}
}

func TestDNSRecordsIPv6Loopback(t *testing.T) {
	answers := map[string][]dns.RR{
		"v6.example.test.|A": {&dns.A{Hdr: dns.RR_Header{Name: "v6.example.test.", Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60}, A: net.ParseIP("198.51.100.7")}},
	}
	addr := dnsRecordsTestServer(t, "udp6", "[::1]:0", answers)
	// addr = "[::1]:port" — resolvernya sudah host:port yang valid.
	em := &collectEmitter{}
	out, err := DNSRecords().Run(context.Background(), registry.Input{
		TaskID: "t_dnsrec_v6", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    []string{"v6.example.test"},
			"resolver":   addr,
			"timeout_ms": int64(2000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["resolved_hosts"] != 1 {
		t.Fatalf("resolved_hosts = %d via resolver [::1]", out.Summary.Counters["resolved_hosts"])
	}
}

func TestDNSRecordsDeterministicOrder(t *testing.T) {
	answers := map[string][]dns.RR{
		"b.example.test.|A": {&dns.A{Hdr: dns.RR_Header{Name: "b.example.test.", Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60}, A: net.ParseIP("192.0.2.2")}},
		"a.example.test.|A": {&dns.A{Hdr: dns.RR_Header{Name: "a.example.test.", Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60}, A: net.ParseIP("192.0.2.1")}},
	}
	addr := dnsRecordsTestServer(t, "udp4", "127.0.0.1:0", answers)

	run := func() []string {
		em := &collectEmitter{}
		_, err := DNSRecords().Run(context.Background(), registry.Input{
			TaskID: "t_det", Workdir: t.TempDir(),
			Params: map[string]any{
				"targets":     []string{"b.example.test", "a.example.test", "a.example.test"},
				"resolver":    addr,
				"timeout_ms":  int64(2000),
				"concurrency": int64(4),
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
	a, b := run(), run()
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatalf("urutan baris tidak deterministik:\n%v\nvs\n%v", a, b)
	}
	// Target terurut naik meski input terbalik dan ada duplikat.
	if len(a) != 3 || !strings.HasPrefix(a[0], "a.example.test|") {
		t.Fatalf("rows = %v", a)
	}
}

func TestDNSRecordFromRR(t *testing.T) {
	cases := []struct {
		in   dns.RR
		typ  string
		val  string
		skip bool
	}{
		{&dns.CNAME{Hdr: dns.RR_Header{Name: "x.", Rrtype: dns.TypeCNAME}, Target: "y.example."}, "CNAME", "y.example", false},
		{&dns.MX{Hdr: dns.RR_Header{Name: "x.", Rrtype: dns.TypeMX}, Preference: 5, Mx: "m.example."}, "MX", "5 m.example", false},
		{&dns.TXT{Hdr: dns.RR_Header{Name: "x.", Rrtype: dns.TypeTXT}, Txt: []string{"a", "b"}}, "TXT", "a b", false},
		{&dns.SOA{Hdr: dns.RR_Header{Name: "x.", Rrtype: dns.TypeSOA}, Ns: "ns.", Mbox: "mb.", Serial: 7}, "SOA", "ns mb serial=7", false},
		{&dns.CAA{Hdr: dns.RR_Header{Name: "x.", Rrtype: dns.TypeCAA}, Flag: 0, Tag: "issue", Value: "ca.example"}, "CAA", `0 issue "ca.example"`, false},
		{&dns.SRV{Hdr: dns.RR_Header{Name: "x.", Rrtype: dns.TypeSRV}}, "", "", true},
	}
	for _, c := range cases {
		row, ok := dnsRecordFromRR(c.in)
		if c.skip {
			if ok {
				t.Errorf("tipe tak didukung malah diambil: %+v", row)
			}
			continue
		}
		if !ok || row.Type != c.typ || row.Value != c.val {
			t.Errorf("dnsRecordFromRR(%v) = %+v ok=%v, ingin %s %q", c.in, row, ok, c.typ, c.val)
		}
	}
}

func TestDNSRecordsServerFallback(t *testing.T) {
	// resolver kosong → sistem (dari /etc/resolv.conf atau 127.0.0.1:53).
	s, err := dnsRecordsServer("")
	if err != nil {
		t.Fatalf("dnsRecordsServer: %v", err)
	}
	if s == "" {
		t.Fatal("server kosong")
	}
	// Bentuk host:port wajib.
	if _, _, err := net.SplitHostPort(s); err != nil {
		t.Fatalf("server %q bukan host:port: %v", s, err)
	}
	// IPv6 telanjang diberi bracket + port default.
	if got, _ := dnsRecordsServer("2001:db8::1"); got != "[2001:db8::1]:53" {
		t.Errorf("dnsRecordsServer(v6) = %q", got)
	}
}

func TestDNSRecordsResolvedChainState(t *testing.T) {
	tool := DNSRecords()
	if len(tool.ChainStates) != 1 || tool.ChainStates[0] != "resolved" {
		t.Fatalf("ChainStates = %v, ingin [resolved]", tool.ChainStates)
	}
	if tool.MaxTargets != 64 {
		t.Fatalf("MaxTargets = %d", tool.MaxTargets)
	}
}
