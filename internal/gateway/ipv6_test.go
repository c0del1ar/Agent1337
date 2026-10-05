package gateway

// Full IPv6 (PLAN/08 post-MVP): bentuk kanonik, kurung IPv6 di hostlist
// dan di rantai task:<id> → URL.

import (
	"strings"
	"testing"
)

func TestParseHostlistIPv6(t *testing.T) {
	// CIDR /126 → 4 alamat kanonik (IPv6 tidak skip network/broadcast).
	hosts, err := ParseHostlist("2001:db8::/126", 100)
	if err != nil {
		t.Fatalf("CIDR v6: %v", err)
	}
	want := []string{"2001:db8::", "2001:db8::1", "2001:db8::2", "2001:db8::3"}
	if len(hosts) != len(want) {
		t.Fatalf("hosts = %v, ingin %v", hosts, want)
	}
	for i := range want {
		if hosts[i] != want[i] {
			t.Errorf("hosts[%d] = %s, ingin %s", i, hosts[i], want[i])
		}
	}

	// Bentuk penuh dan kompresi dari alamat sama → dedup kanonik.
	hosts, err = ParseHostlist("::1, 0:0:0:0:0:0:0:1, [::1]", 10)
	if err != nil {
		t.Fatalf("dedup: %v", err)
	}
	if len(hosts) != 1 || hosts[0] != "::1" {
		t.Fatalf("hosts = %v, ingin satu ::1", hosts)
	}

	// [v6]:port dibuka ke IP telanjang (port punya param sendiri).
	hosts, err = ParseHostlist("[2001:db8::5]:8443", 10)
	if err != nil || len(hosts) != 1 || hosts[0] != "2001:db8::5" {
		t.Fatalf("hosts = %v/%v, ingin [2001:db8::5]:8443", hosts, err)
	}

	// Kurung tanpa tutup ditolak.
	if _, err := ParseHostlist("[2001:db8::5", 10); err == nil {
		t.Error("kurung rusak diterima")
	}
	// Hostname + v6 campur tetap sah.
	if hosts, err := ParseHostlist("example.com, ::1", 10); err != nil || len(hosts) != 2 {
		t.Fatalf("campur = %v/%v", hosts, err)
	}
}

func TestChainIPv6Forms(t *testing.T) {
	// chainHostToURL: literal v6 dibungkus kurung; v4 tetap polos.
	u, ok := chainHostToURL("::1")
	if !ok || u != "http://[::1]" {
		t.Fatalf("chainHostToURL(::1) = %q/%v, ingin http://[::1]", u, ok)
	}
	u, ok = chainHostToURL("127.0.0.1")
	if !ok || u != "http://127.0.0.1" {
		t.Fatalf("chainHostToURL(v4) = %q/%v", u, ok)
	}
	// chainURLToHost: kurung + port dilepas — hostlist menolak bentuk
	// kurung, dan consumer hostlist punya param port sendiri.
	h, ok := chainURLToHost("http://[::1]:8080/")
	if !ok || h != "::1" {
		t.Fatalf("chainURLToHost(v6 URL) = %q/%v, ingin ::1", h, ok)
	}
	h, ok = chainURLToHost("http://example.com:8080/x")
	if !ok || h != "example.com" {
		t.Fatalf("chainURLToHost(v4 URL) = %q/%v", h, ok)
	}
}

func TestExpandCIDRIPv6TooWide(t *testing.T) {
	if _, err := ParseHostlist("2001:db8::/110", 100); err == nil || !strings.Contains(err.Error(), "terlalu lebar") {
		t.Fatalf("err = %v, ingin penolakan CIDR lebar", err)
	}
}
