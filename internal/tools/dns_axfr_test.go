package tools

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/miekg/dns"

	"agent1337/internal/registry"
)

// axfrServer lokal: mengizinkan AXFR untuk zona "lab.internal" saja.
func axfrServer(t *testing.T) (port int) {
	t.Helper()
	zone := "lab.internal."
	records := map[string][]dns.RR{}
	var all []dns.RR
	add := func(rr dns.RR) {
		all = append(all, rr)
		records[rr.Header().Name] = append(records[rr.Header().Name], rr)
	}
	add(&dns.SOA{Hdr: dns.RR_Header{Name: zone, Rrtype: dns.TypeSOA, Class: dns.ClassINET, Ttl: 3600},
		Ns: "ns1.lab.internal.", Mbox: "admin.lab.internal.",
		Serial: 1, Refresh: 1, Retry: 1, Expire: 1, Minttl: 1})
	add(&dns.NS{Hdr: dns.RR_Header{Name: zone, Rrtype: dns.TypeNS, Class: dns.ClassINET, Ttl: 3600},
		Ns: "ns1.lab.internal."})
	add(&dns.A{Hdr: dns.RR_Header{Name: "web.lab.internal.", Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 300},
		A: net.ParseIP("10.0.0.10")})
	add(&dns.A{Hdr: dns.RR_Header{Name: "db.lab.internal.", Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 300},
		A: net.ParseIP("10.0.0.20")})

	handler := func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		if r.Question[0].Name != zone || !(r.Question[0].Qtype == dns.TypeAXFR) {
			m.SetRcode(r, dns.RcodeRefused)
			w.WriteMsg(m)
			return
		}
		// Satu pesan memuat seluruh zona (SOA di awal & akhir).
		m.SetAxfr(zone)
		m.Id = r.Id
		m.Answer = append(m.Answer, all...)
		m.Answer = append(m.Answer, all[0]) // SOA penutup
		w.WriteMsg(m)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().(*net.TCPAddr)

	// Serve pakai listener yang SUDAH bound — tanpa race startup.
	server := &dns.Server{Listener: ln, Net: "tcp", Handler: dns.HandlerFunc(handler)}
	go server.ActivateAndServe()
	t.Cleanup(func() { server.Shutdown() })
	return addr.Port
}

func TestDNSAXFRSuccess(t *testing.T) {
	port := axfrServer(t)

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := DNSAXFR().Run(context.Background(), registry.Input{
		TaskID: "t_axfr",
		Params: map[string]any{
			"domain":     "lab.internal",
			"resolver":   "127.0.0.1:" + itoa(port),
			"timeout_ms": int64(5000),
		},
		Workdir: workdir,
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["transferred"] != 1 {
		t.Fatalf("transferred = %d", out.Summary.Counters["transferred"])
	}
	if out.Summary.Counters["records"] < 3 {
		t.Fatalf("records = %d", out.Summary.Counters["records"])
	}
	if _, err := os.Stat(filepath.Join(workdir, "axfr-zone.txt")); err != nil {
		t.Fatalf("axfr-zone.txt: %v", err)
	}
}

func TestDNSAXFRRejected(t *testing.T) {
	// Server tanpa AXFR (refused).
	port := axfrServer(t)
	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := DNSAXFR().Run(context.Background(), registry.Input{
		TaskID: "t_axfr2",
		Params: map[string]any{
			"domain":     "other.zone",
			"resolver":   "127.0.0.1:" + itoa(port),
			"timeout_ms": int64(3000),
		},
		Workdir: workdir,
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["transferred"] != 0 {
		t.Fatalf("transferred = %d, want 0 (zona lain harus ditolak)", out.Summary.Counters["transferred"])
	}
}
