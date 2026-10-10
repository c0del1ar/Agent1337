package tools

// Test email_osint: MX via server DNS miekg in-process, Gravatar via
// httptest (var emailOSINTGravatarBase), jadi seluruh alur offline.

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/miekg/dns"

	"agent1337/internal/registry"
)

// withGravatar menjalankan server lokal sebagai pengganti gravatar.com.
// avatarHandler dipanggil dengan hash MD5; return true = avatar ada.
func withGravatar(t *testing.T, avatarExists func(hash string) bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hash := strings.TrimPrefix(r.URL.Path, "/avatar/")
		if avatarExists(hash) {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	old := emailOSINTGravatarBase
	emailOSINTGravatarBase = srv.URL
	t.Cleanup(func() { emailOSINTGravatarBase = old })
	return srv
}

// emailMXServer menjawab MX untuk domain yang didaftarkan.
func emailMXServer(t *testing.T, mxByDomain map[string][]string) string {
	t.Helper()
	answers := map[string][]dns.RR{}
	for domain, hosts := range mxByDomain {
		for i, h := range hosts {
			answers[domain+".|MX"] = append(answers[domain+".|MX"], &dns.MX{
				Hdr:        dns.RR_Header{Name: dns.Fqdn(domain), Rrtype: dns.TypeMX, Class: dns.ClassINET, Ttl: 300},
				Preference: uint16(10 + i), Mx: dns.Fqdn(h),
			})
		}
	}
	return dnsRecordsTestServer(t, "udp4", "127.0.0.1:0", answers)
}

func TestEmailOSINTCustomDomainProfile(t *testing.T) {
	mxAddr := emailMXServer(t, map[string][]string{
		"acme-corp.test": {"mail.acme-corp.test", "mail2.acme-corp.test"},
	})
	// Gravatar: hanya hash MD5 yang diterima; server tahu hash-nya.
	want := md5.Sum([]byte("alice@acme-corp.test"))
	wantHash := hex.EncodeToString(want[:])
	withGravatar(t, func(hash string) bool { return hash == wantHash })

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := EmailOSINT().Run(context.Background(), registry.Input{
		TaskID: "t_email", Workdir: workdir,
		Params: map[string]any{
			"targets":    "alice@acme-corp.test, bob@gmail.com",
			"resolver":   mxAddr,
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["profiles"] != 2 {
		t.Fatalf("profiles = %d, ingin 2: %v", out.Summary.Counters["profiles"], out.Summary.Counters)
	}
	if out.Summary.Counters["custom_domains"] != 1 {
		t.Fatalf("custom_domains = %d, ingin 1 (gmail bukan custom)", out.Summary.Counters["custom_domains"])
	}
	if out.Summary.Counters["gravatar"] != 1 {
		t.Fatalf("gravatar = %d, ingin 1", out.Summary.Counters["gravatar"])
	}

	// Baris: alice (profile, gravatar), bob (profile gmail), + 1 custom_domain.
	var rows []string
	for _, r := range em.rows {
		rows = append(rows, r.Target+"|"+r.State)
	}
	wantRows := []string{
		"alice@acme-corp.test|profile",
		"bob@gmail.com|profile",
		"acme-corp.test|custom_domain",
	}
	if strings.Join(rows, "\n") != strings.Join(wantRows, "\n") {
		t.Fatalf("rows = %v, ingin %v", rows, wantRows)
	}
	extra := em.rows[0].Extra
	if !strings.Contains(extra, `"provider":"custom"`) || !strings.Contains(extra, `"gravatar":true`) {
		t.Errorf("Extra alice = %s", extra)
	}
	if !strings.Contains(em.rows[1].Extra, `"provider":"google"`) {
		t.Errorf("Extra bob = %s", em.rows[1].Extra)
	}
	// Artifact JSON.
	raw, err := os.ReadFile(filepath.Join(workdir, "email_osint.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "mail.acme-corp.test") {
		t.Errorf("email_osint.json tidak memuat MX: %s", raw)
	}
}

func TestEmailOSINTInvalidSyntax(t *testing.T) {
	mxAddr := emailMXServer(t, nil)
	withGravatar(t, func(string) bool { return false })

	em := &collectEmitter{}
	out, err := EmailOSINT().Run(context.Background(), registry.Input{
		TaskID: "t_email2", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    "bukan-email, a@b, x@y.test",
			"resolver":   mxAddr,
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["invalid"] != 2 {
		t.Fatalf("invalid = %d, ingin 2 (bukan-email, a@b)", out.Summary.Counters["invalid"])
	}
	if out.Summary.Counters["profiles"] != 1 {
		t.Fatalf("profiles = %d, ingin 1 (x@y.test valid bentuk)", out.Summary.Counters["profiles"])
	}
	// x@y.test: tidak ada MX → tetap profile dengan detail "tidak ada MX".
	var sawNoMX bool
	for _, r := range em.rows {
		if r.State == "profile" && strings.Contains(r.Detail, "tidak ada MX") {
			sawNoMX = true
		}
	}
	if !sawNoMX {
		t.Errorf("detail tanpa MX tidak terlihat: %+v", em.rows)
	}
}

func TestEmailOSINTResolverError(t *testing.T) {
	// Resolver mati → MX error → state error, bukan fatal.
	closed := findClosedLoopbackPort(t)
	withGravatar(t, func(string) bool { return false })

	em := &collectEmitter{}
	out, err := EmailOSINT().Run(context.Background(), registry.Input{
		TaskID: "t_email3", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    "alice@example.test",
			"resolver":   "127.0.0.1:" + itoa(closed),
			"timeout_ms": int64(400),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["errors"] != 1 {
		t.Fatalf("errors = %d, ingin 1", out.Summary.Counters["errors"])
	}
	if len(em.rows) != 1 || em.rows[0].State != "error" {
		t.Fatalf("rows = %+v", em.rows)
	}
}

func TestEmailOSINTDeterminism(t *testing.T) {
	mxAddr := emailMXServer(t, map[string][]string{"a.test": {"mx.a.test"}})
	withGravatar(t, func(string) bool { return false })

	run := func() []string {
		em := &collectEmitter{}
		_, err := EmailOSINT().Run(context.Background(), registry.Input{
			TaskID: "t_det", Workdir: t.TempDir(),
			Params: map[string]any{
				"targets":     "b@a.test, a@a.test, c@a.test",
				"resolver":    mxAddr,
				"timeout_ms":  int64(3000),
				"concurrency": int64(3),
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
		t.Fatalf("dua run berbeda:\n%v\nvs\n%v", a, b)
	}
	// Terurut naik: a@, b@, c@, lalu baris domain unik.
	if len(a) != 4 || !strings.HasPrefix(a[0], "a@a.test|profile") || !strings.HasPrefix(a[3], "a.test|custom_domain") {
		t.Fatalf("rows = %v", a)
	}
}

func TestEmailOSINTGravatarOnlyHashLeaves(t *testing.T) {
	// Server mencatat path yang diterima — pastikan alamat penuh TIDAK
	// pernah muncul, hanya hash MD5.
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path + "?" + r.URL.RawQuery
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	old := emailOSINTGravatarBase
	emailOSINTGravatarBase = srv.URL
	t.Cleanup(func() { emailOSINTGravatarBase = old })

	mxAddr := emailMXServer(t, nil)
	em := &collectEmitter{}
	if _, err := EmailOSINT().Run(context.Background(), registry.Input{
		TaskID: "t_email4", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    "secret.person@example.test",
			"resolver":   mxAddr,
			"timeout_ms": int64(3000),
		},
	}, em); err != nil {
		t.Fatalf("Run: %v", err)
	}
	sum := md5.Sum([]byte("secret.person@example.test"))
	wantHash := hex.EncodeToString(sum[:])
	if !strings.Contains(gotPath, "/avatar/"+wantHash) || !strings.Contains(gotPath, "d=404") {
		t.Fatalf("path = %q, ingin hash MD5 %s", gotPath, wantHash)
	}
	if strings.Contains(gotPath, "secret.person") || strings.Contains(gotPath, "example.test") {
		t.Fatalf("alamat penuh bocor ke pihak ketiga: %q", gotPath)
	}
}

func TestEmailAddrPattern(t *testing.T) {
	valid := []string{"a@b.co", "first.last+tag@sub.domain.org", "x_y%z@example.com"}
	invalid := []string{"", "a@b", "@b.com", "a@.com", "a b@c.com", "a@@b.com"}
	for _, s := range valid {
		if !emailAddrPattern.MatchString(s) {
			t.Errorf("valid %q ditolak", s)
		}
	}
	for _, s := range invalid {
		if emailAddrPattern.MatchString(s) {
			t.Errorf("invalid %q diterima", s)
		}
	}
}

var _ = net.JoinHostPort // keep net import used if helper moves

// FuzzEmailSyntax: pola alamat acak → regex tidak panic, hasil boolean.
func FuzzEmailSyntax(f *testing.F) {
	f.Add("a@b.co")
	f.Add("first.last+tag@sub.domain.org")
	f.Add("")
	f.Add("a@b@c")
	f.Add("ü@例え.jp")

	f.Fuzz(func(t *testing.T, s string) {
		_ = emailAddrPattern.MatchString(s)
	})
}
