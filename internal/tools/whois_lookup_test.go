package tools

// Test whois_lookup: server WHOIS in-process (TCP/43) dengan rantai
// referral IANA → registry → registrar, kasus availability, error, dan
// determinisme. Semua offline — tidak ada query ke internet.

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"agent1337/internal/registry"
)

// whoisTestServer satu server WHOIS tiruan: query → respons.
func whoisTestServer(t *testing.T, responses map[string]string) (addr string, hits *int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	var mu sync.Mutex
	var count int32
	hits = &count
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				buf := make([]byte, 512)
				n, _ := c.Read(buf)
				query := strings.TrimSpace(string(buf[:n]))
				mu.Lock()
				count++
				resp, ok := responses[strings.ToLower(query)]
				mu.Unlock()
				if !ok {
					resp = "% no match for \"" + query + "\"\r\n"
				}
				fmt.Fprint(c, resp)
			}(conn)
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return ln.Addr().String(), hits
}

// whoisChain membangun tiga server yang saling merujuk seperti IANA →
// registry → registrar, lalu mengarahkan whoisIANAServer ke yang pertama.
func whoisChain(t *testing.T) (ianaAddr, regAddr, registrarAddr string) {
	t.Helper()
	registrarAddr, _ = whoisTestServer(t, map[string]string{
		"example.com": "Domain Name: EXAMPLE.COM\r\nRegistrar: Example Registrar Inc.\r\nCreation Date: 1995-08-14T04:00:00Z\r\nRegistry Expiry Date: 2027-08-13T04:00:00Z\r\nDomain Status: clientTransferProhibited\r\nName Server: A.IANA-SERVERS.NET\r\nName Server: B.IANA-SERVERS.NET\r\nDNSSEC: signedDelegation\r\n",
	})
	regAddr, _ = whoisTestServer(t, map[string]string{
		"example.com": "Domain Name: EXAMPLE.COM\r\nRegistrar WHOIS Server: " + registrarAddr + "\r\nName Server: NS1.EXAMPLE.COM\r\n",
	})
	ianaAddr, _ = whoisTestServer(t, map[string]string{
		"com": "refer: " + regAddr + "\r\n",
	})

	old := whoisIANAServer
	whoisIANAServer = ianaAddr
	t.Cleanup(func() { whoisIANAServer = old })
	return ianaAddr, regAddr, registrarAddr
}

func TestWhoisLookupFollowsReferralChain(t *testing.T) {
	whoisChain(t)

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := WhoisLookup().Run(context.Background(), registry.Input{
		TaskID: "t_whois", Workdir: workdir,
		Params: map[string]any{
			"targets":    []string{"example.com"},
			"timeout_ms": int64(5000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["registered"] != 1 {
		t.Fatalf("registered = %d, ingin 1", out.Summary.Counters["registered"])
	}
	if len(em.rows) != 1 || em.rows[0].State != "registered" {
		t.Fatalf("rows = %+v", em.rows)
	}
	extra := em.rows[0].Extra
	for _, want := range []string{"Example Registrar Inc.", "1995-08-14T04:00:00Z", "clientTransferProhibited", "a.iana-servers.net"} {
		if !strings.Contains(extra, want) {
			t.Errorf("Extra tidak memuat %q: %s", want, extra)
		}
	}
	if _, err := os.Stat(filepath.Join(workdir, "whois.txt")); err != nil {
		t.Errorf("whois.txt: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workdir, "whois.jsonl")); err != nil {
		t.Errorf("whois.jsonl: %v", err)
	}
}

func TestWhoisLookupAvailableAndUnknown(t *testing.T) {
	ianaAddr, _, _ := whoisChain(t)
	_ = ianaAddr

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := WhoisLookup().Run(context.Background(), registry.Input{
		TaskID: "t_whois2", Workdir: workdir,
		Params: map[string]any{
			"targets":    []string{"free-domain.com", "nonexistent-tld-zz"},
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["available"] != 1 {
		t.Fatalf("available = %d, ingin 1", out.Summary.Counters["available"])
	}
	if out.Summary.Counters["unknown"] != 1 {
		t.Fatalf("unknown = %d, ingin 1 (TLD tanpa referral)", out.Summary.Counters["unknown"])
	}
}

func TestWhoisLookupServerError(t *testing.T) {
	// Port tertutup → dial ditolak → row error, bukan gagal task.
	closed := findClosedLoopbackPort(t)
	em := &collectEmitter{}
	out, err := WhoisLookup().Run(context.Background(), registry.Input{
		TaskID: "t_whois3", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    []string{"example.com"},
			"server":     "127.0.0.1:" + itoa(closed),
			"timeout_ms": int64(1000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["errors"] != 1 {
		t.Fatalf("errors = %d, ingin 1 (koneksi ditolak)", out.Summary.Counters["errors"])
	}
	if len(em.rows) != 1 || em.rows[0].State != "error" {
		t.Fatalf("rows = %+v", em.rows)
	}
}

func TestWhoisLookupExplicitServerSkipsIANA(t *testing.T) {
	server, hits := whoisTestServer(t, map[string]string{
		"example.com": "Registrar: Direct Registrar\r\nCreation Date: 2020-01-02\r\n",
	})
	// IANA harus tidak pernah tersentuh saat server eksplisit diisi.
	old := whoisIANAServer
	whoisIANAServer = "127.0.0.1:1" // tidak ada apa pun di sini
	t.Cleanup(func() { whoisIANAServer = old })

	em := &collectEmitter{}
	out, err := WhoisLookup().Run(context.Background(), registry.Input{
		TaskID: "t_whois4", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    []string{"example.com"},
			"server":     "whois://" + server,
			"timeout_ms": int64(2000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["registered"] != 1 {
		t.Fatalf("registered = %d, ingin 1", out.Summary.Counters["registered"])
	}
	if *hits != 1 {
		t.Fatalf("server eksplisit dihit %d kali, ingin 1", *hits)
	}
}

func TestWhoisLookupIPv6Loopback(t *testing.T) {
	// Server WHOIS di [::1] — memastikan normalizeHostPort/dial IPv6 jalan.
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("listener IPv6 loopback tidak tersedia: %v", err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				buf := make([]byte, 256)
				n, _ := c.Read(buf)
				_ = n
				fmt.Fprint(c, "Registrar: V6 Registrar\r\nCreation Date: 2021-03-04\r\n")
			}(c)
		}
	}()
	t.Cleanup(func() { ln.Close() })

	em := &collectEmitter{}
	out, err := WhoisLookup().Run(context.Background(), registry.Input{
		TaskID: "t_whois_v6", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    []string{"example.com"},
			"server":     "[::1]:" + itoa(ln.Addr().(*net.TCPAddr).Port),
			"timeout_ms": int64(2000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["registered"] != 1 {
		t.Fatalf("registered = %d, ingin 1 via [::1]", out.Summary.Counters["registered"])
	}
}

// ---- parser unit (murni) ----

func TestParseWhoisResponseFields(t *testing.T) {
	resp := "Domain Name: EXAMPLE.COM\r\n" +
		"Registrar: NameCheap, Inc.\r\n" +
		"Creation Date: 2000-01-01T00:00:00Z\r\n" +
		"Registry Expiry Date: 2030-01-01T00:00:00Z\r\n" +
		"Updated Date: 2024-06-01T00:00:00Z\r\n" +
		"Domain Status: ok https://icann.org/epp#ok\r\n" +
		"Domain Status: clientHold\r\n" +
		"Name Server: NS1.EXAMPLE.COM\r\n" +
		"Name Server: NS2.EXAMPLE.COM.\r\n" +
		"DNSSEC: unsigned\r\n" +
		"% comment line\r\n"
	f, state := parseWhoisResponse(resp)
	if state != "registered" {
		t.Fatalf("state = %q", state)
	}
	if f.Registrar != "NameCheap, Inc." || f.Created != "2000-01-01T00:00:00Z" || f.Expiry != "2030-01-01T00:00:00Z" || f.Updated != "2024-06-01T00:00:00Z" {
		t.Fatalf("field = %+v", f)
	}
	// EPP URL harus dibuang, status unik, nama server lowercase tanpa titik.
	if len(f.Statuses) != 2 || f.Statuses[0] != "clientHold" || f.Statuses[1] != "ok" {
		t.Fatalf("statuses = %v", f.Statuses)
	}
	if len(f.NameServers) != 2 || f.NameServers[0] != "ns1.example.com" || f.NameServers[1] != "ns2.example.com" {
		t.Fatalf("nameservers = %v", f.NameServers)
	}
	if f.DNSSEC != "unsigned" {
		t.Fatalf("dnssec = %q", f.DNSSEC)
	}
}

func TestParseWhoisResponseAvailability(t *testing.T) {
	for _, resp := range []string{
		"No match for \"free.com\"\r\n",
		"NOT FOUND\r\n",
		"Domain not found: free.com\r\n",
		"Status: free\r\n",
		"domain is free\r\n",
		"This query returned 0 objects\r\n",
	} {
		if _, state := parseWhoisResponse(resp); state != "available" {
			t.Errorf("parse(%q).state = %q, ingin available", resp, state)
		}
	}
	// Respons kosong/tanpa field = unknown, bukan registered.
	if _, state := parseWhoisResponse("hello\r\n"); state != "unknown" {
		t.Errorf("respons sampah = %q, ingin unknown", state)
	}
}

func TestParseWhoisIPAllocation(t *testing.T) {
	resp := "NetRange:       203.0.113.0 - 203.0.113.255\r\n" +
		"CIDR:           203.0.113.0/24\r\n" +
		"NetName:        EXAMPLE-NET\r\n" +
		"OrgName:        Example Org LLC\r\n" +
		"Country:        US\r\n"
	f, state := parseWhoisResponse(resp)
	if state != "registered" {
		t.Fatalf("state = %q", state)
	}
	if f.NetRange != "203.0.113.0 - 203.0.113.255" || f.CIDR != "203.0.113.0/24" ||
		f.NetName != "EXAMPLE-NET" || f.OrgName != "Example Org LLC" || f.Country != "US" {
		t.Fatalf("fields = %+v", f)
	}
}

func TestWhoisDeterminism(t *testing.T) {
	whoisChain(t)
	run := func() []string {
		em := &collectEmitter{}
		_, err := WhoisLookup().Run(context.Background(), registry.Input{
			TaskID: "t_det", Workdir: t.TempDir(),
			Params: map[string]any{"targets": []string{"example.com", "free-domain.com"}, "timeout_ms": int64(3000)},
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
		t.Fatalf("dua run berbeda:\n%v\nvs\n%v", a, b)
	}
}

func TestWhoisHelpers(t *testing.T) {
	if got := normalizeWhoisServer("whois://whois.example.net"); got != "whois.example.net:43" {
		t.Errorf("normalizeWhoisServer = %q", got)
	}
	if got := normalizeWhoisServer("rwhois://whois.example.net:4321"); got != "whois.example.net:4321" {
		t.Errorf("normalizeWhoisServer rwhois = %q", got)
	}
	if got := normalizeHostPort("2001:db8::1", "43"); got != "[2001:db8::1]:43" {
		t.Errorf("normalizeHostPort v6 = %q", got)
	}
	if got := lastLabel("www.example.co.uk."); got != "uk" {
		t.Errorf("lastLabel = %q", got)
	}
	if got := whoisLineValue("Refer: whois.verisign-grs.com\r\n", "refer", "whois"); got != "whois.verisign-grs.com" {
		t.Errorf("whoisLineValue = %q", got)
	}
}

// FuzzWhoisResponse: respons WHOIS acak → parser tidak boleh panic dan
// state harus salah satu dari yang dikenal.
func FuzzWhoisResponse(f *testing.F) {
	f.Add("Domain Name: EXAMPLE.COM\r\nRegistrar: X\r\nCreation Date: 2000-01-01\r\n")
	f.Add("No match for \"x.com\"\r\n")
	f.Add("NetRange: 10.0.0.0 - 10.0.0.255\r\nCIDR: 10.0.0.0/24\r\n")
	f.Add("")
	f.Add("%%\r\n:\r\n")

	f.Fuzz(func(t *testing.T, resp string) {
		fields, state := parseWhoisResponse(resp)
		switch state {
		case "registered", "available", "unknown":
		default:
			t.Errorf("state tak dikenal: %q", state)
		}
		if len(fields.Statuses) > 8 || len(fields.NameServers) > 8 {
			t.Errorf("batas field terlampaui: %d/%d", len(fields.Statuses), len(fields.NameServers))
		}
	})
}
