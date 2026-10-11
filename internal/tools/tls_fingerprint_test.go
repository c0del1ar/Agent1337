package tools

// Test tls_fingerprint: (1) parser ServerHello murni (termasuk HRR +
// input cacat); (2) JA3S end-to-end lewat server palsu yang memutar
// ServerHello rakitan — mengunci FORMAT hash (771,4865,43-51 → md5);
// (3) jalur produksi terhadap server crypto/tls nyata (TLS1.3 + TLS1.2);
// (4) IPv6 loopback; (5) port tertutup → row error; (6) determinisme
// JA3S antar-koneksi; (7) fuzz parser.

import (
	"context"
	"crypto/md5" //nolint:gosec // memverifikasi JA3S test, bukan kripto keamanan
	"crypto/tls"
	"encoding/hex"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

// ---------------------------------------------------------------------------
// parseServerHello — murni
// ---------------------------------------------------------------------------

// craftServerHello merakit body ServerHello (tanpa header handshake).
// tlsTestExt satu extension untuk craftServerHello.
type tlsTestExt struct {
	ID   uint16
	Data []byte
}

func craftServerHello(legacy uint16, random []byte, sid []byte, cipher uint16, exts []tlsTestExt) []byte {
	b := u16(legacy)
	b = append(b, random...)
	b = append(b, byte(len(sid)))
	b = append(b, sid...)
	b = append(b, u16(cipher)...)
	b = append(b, 0) // compression null
	if exts != nil {
		var eb []byte
		for _, e := range exts {
			eb = append(eb, u16(e.ID)...)
			eb = append(eb, u16(uint16(len(e.Data)))...)
			eb = append(eb, e.Data...)
		}
		b = append(b, u16(uint16(len(eb)))...)
		b = append(b, eb...)
	}
	return b
}

func testRandom() []byte {
	r := make([]byte, 32)
	for i := range r {
		r[i] = byte(i + 1)
	}
	return r
}

func TestParseServerHelloMinimal(t *testing.T) {
	body := craftServerHello(0x0303, testRandom(), nil, 0x1301, nil)
	sh, err := parseServerHello(body)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if sh.LegacyVersion != 0x0303 || sh.Cipher != 0x1301 {
		t.Errorf("legacy=%#x cipher=%#x", sh.LegacyVersion, sh.Cipher)
	}
	if sh.HRR {
		t.Error("random biasa dilaporkan HRR")
	}
	if len(sh.Extensions) != 0 {
		t.Errorf("extensions = %v, ingin kosong", sh.Extensions)
	}
}

func TestParseServerHelloExtensions(t *testing.T) {
	exts := []tlsTestExt{
		{0x002b, []byte{0x03, 0x04}},                 // supported_versions TLS1.3
		{0x0033, []byte{0x00, 0x02, 0xab}},           // key_share (isi apa saja)
		{0x0010, []byte{0x00, 0x03, 0x02, 'h', '2'}}, // ALPN h2
	}
	body := craftServerHello(0x0303, testRandom(), []byte("sid123"), 0x1302, exts)
	sh, err := parseServerHello(body)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(sh.Extensions) != 3 {
		t.Fatalf("extensions = %d, ingin 3", len(sh.Extensions))
	}
	if sh.Extensions[0].ID != 0x002b || sh.Extensions[1].ID != 0x0033 || sh.Extensions[2].ID != 0x0010 {
		t.Errorf("urutan/ID extension salah: %+v", sh.Extensions)
	}
	if string(sh.SessionID) != "sid123" {
		t.Errorf("session_id = %q", sh.SessionID)
	}
}

func TestParseServerHelloHRR(t *testing.T) {
	body := craftServerHello(0x0303, hrrRandom, nil, 0x1301, nil)
	sh, err := parseServerHello(body)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !sh.HRR {
		t.Error("random HRR tidak terdeteksi")
	}
}

func TestParseServerHelloMalformed(t *testing.T) {
	valid := craftServerHello(0x0303, testRandom(), []byte("s"), 0x1301, []tlsTestExt{{0x002b, []byte{3, 4}}})
	cases := []struct {
		name string
		b    []byte
	}{
		{"kosong", nil},
		{"terpotong di random", valid[:10]},
		{"terpotong sebelum cipher", valid[:40]},
		{"session_id melampaui", append(u16(0x0303), append(testRandom(), 0xff)...)},
		{"extension melampaui", valid[:len(valid)-1]},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseServerHello(tc.b); err == nil {
				t.Errorf("input %s diterima, ingin error", tc.name)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// JA3S format end-to-end (server palsu memutar ServerHello rakitan)
// ---------------------------------------------------------------------------

// fakeServerHelloServer menerima satu koneksi, membaca ClientHello, dan
// membalas dengan ServerHello rakitan; mengembalikan alamatnya.
func fakeServerHelloServer(t *testing.T, shBody []byte) (string, int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				// Baca ClientHello: header record 5 byte + payload.
				hdr := make([]byte, 5)
				if _, err := io.ReadFull(c, hdr); err != nil {
					return
				}
				if hdr[0] != 0x16 {
					return // bukan handshake
				}
				length := int(hdr[3])<<8 | int(hdr[4])
				if _, err := io.ReadFull(c, make([]byte, length)); err != nil {
					return
				}
				// Balas ServerHello sebagai satu record handshake.
				hs := append([]byte{0x02, byte(len(shBody) >> 16), byte(len(shBody) >> 8), byte(len(shBody))}, shBody...)
				rec := append([]byte{0x16, 0x03, 0x03, byte(len(hs) >> 8), byte(len(hs))}, hs...)
				_, _ = c.Write(rec)
			}(conn)
		}
	}()
	addr := ln.Addr().(*net.TCPAddr)
	return "127.0.0.1", addr.Port
}

func TestTLSFingerprintJA3SFormat(t *testing.T) {
	// legacy=771 (0x0303), cipher=4865 (0x1301), extensions 43 + 51.
	body := craftServerHello(0x0303, testRandom(), nil, 0x1301, []tlsTestExt{
		{0x002b, []byte{0x03, 0x04}}, {0x0033, []byte{0x00, 0x04, 0xab, 0xcd}},
	})
	host, port := fakeServerHelloServer(t, body)

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := TLSFingerprint().Run(context.Background(), registry.Input{
		TaskID: "t_fp", Workdir: workdir,
		Params: map[string]any{
			"targets": []string{host}, "ports": itoa(port),
			"timeout_ms": int64(3000), "concurrency": int64(1),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["fingerprinted"] != 1 {
		t.Fatalf("fingerprinted = %d (rows %v)", out.Summary.Counters["fingerprinted"], em.rows)
	}

	// Format JA3S: "771,4865,43-51"; hash = MD5 dari string itu.
	wantStr := "771,4865,43-51"
	wantSum := md5.Sum([]byte(wantStr)) //nolint:gosec // verifikasi test
	wantHash := hex.EncodeToString(wantSum[:])

	var got string
	for _, r := range em.rows {
		if r.State == "fingerprinted" && strings.Contains(r.Detail, "ja3s="+wantHash) {
			got = r.Detail
		}
	}
	if got == "" {
		t.Fatalf("JA3S %s (%s) tidak ada di rows: %v", wantHash, wantStr, em.rows)
	}
	// Versi dari extension supported_versions.
	if !strings.Contains(got, "TLS1.3") {
		t.Errorf("versi tidak dari supported_versions: %q", got)
	}
	if _, err := os.Stat(filepath.Join(workdir, "tls-fingerprint.jsonl")); err != nil {
		t.Errorf("artifact jsonl: %v", err)
	}
}

// ---------------------------------------------------------------------------
// jalur produksi — server crypto/tls nyata
// ---------------------------------------------------------------------------

func runTLSFP(t *testing.T, params map[string]any) (registry.Output, *collectEmitter) {
	t.Helper()
	em := &collectEmitter{}
	out, err := TLSFingerprint().Run(context.Background(), registry.Input{
		TaskID: "t_fp", Workdir: t.TempDir(), Params: params,
	}, em)
	if err != nil {
		t.Fatalf("tls_fingerprint: %v", err)
	}
	return out, em
}

func TestTLSFingerprintRealServer(t *testing.T) {
	certPEM, keyPEM := selfSignedCertPEM(t, "fp.internal")
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert},
		NextProtos:   []string{"h2", "http/1.1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				// Handshake akan gagal (tool menutup setelah ServerHello)
				// — tidak masalah; yang penting ServerHello terkirim.
				_ = c.(*tls.Conn).Handshake()
				c.Close()
			}(conn)
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port

	out, em := runTLSFP(t, map[string]any{
		"targets": []string{"127.0.0.1"}, "ports": itoa(port),
		"timeout_ms": int64(3000), "concurrency": int64(2),
	})
	if out.Summary.Counters["fingerprinted"] != 1 {
		t.Fatalf("fingerprinted = %d, rows: %v", out.Summary.Counters["fingerprinted"], em.rows)
	}
	var detail string
	for _, r := range em.rows {
		if r.State == "fingerprinted" {
			detail = r.Detail
		}
	}
	// Server Go modern → TLS1.3. ALPN TIDAK terlihat: di TLS 1.3 ALPN
	// ada di EncryptedExtensions (terenkripsi), dan tool ini sengaja
	// berhenti di ServerHello — tanpa handshake penuh.
	if !strings.Contains(detail, "TLS1.3") {
		t.Errorf("detail = %q, ingin TLS1.3", detail)
	}
	if strings.Contains(detail, "alpn=") {
		t.Errorf("detail = %q — ALPN TLS1.3 seharusnya tidak terbaca (terenkripsi)", detail)
	}

	// Determinisme: fingerprint kedua harus JA3S yang sama (config server
	// sama → extension sama).
	out2, em2 := runTLSFP(t, map[string]any{
		"targets": []string{"127.0.0.1"}, "ports": itoa(port),
		"timeout_ms": int64(3000), "concurrency": int64(1),
	})
	_ = out2
	ja3s := func(rows []registry.Row) string {
		for _, r := range rows {
			if r.State == "fingerprinted" {
				for _, f := range strings.Fields(r.Detail) {
					if strings.HasPrefix(f, "ja3s=") {
						return f
					}
				}
			}
		}
		return ""
	}
	a, b := ja3s(em.rows), ja3s(em2.rows)
	if a == "" || a != b {
		t.Errorf("JA3S tidak deterministik: %q vs %q", a, b)
	}
}

func TestTLSFingerprintTLS12OnlyServer(t *testing.T) {
	certPEM, keyPEM := selfSignedCertPEM(t, "fp12.internal")
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
		MaxVersion:   tls.VersionTLS12,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) { _ = c.(*tls.Conn).Handshake(); c.Close() }(conn)
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port

	out, em := runTLSFP(t, map[string]any{
		"targets": []string{"127.0.0.1"}, "ports": itoa(port),
		"timeout_ms": int64(3000), "concurrency": int64(1),
	})
	if out.Summary.Counters["fingerprinted"] != 1 {
		t.Fatalf("fingerprinted = %d, rows: %v", out.Summary.Counters["fingerprinted"], em.rows)
	}
	for _, r := range em.rows {
		if r.State == "fingerprinted" && !strings.Contains(r.Detail, "TLS1.2") {
			t.Errorf("detail = %q, ingin TLS1.2 (server hanya 1.2)", r.Detail)
		}
	}
}

func TestTLSFingerprintIPv6Loopback(t *testing.T) {
	certPEM, keyPEM := selfSignedCertPEM(t, "fp6.internal")
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp6", "[::1]:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Skipf("listener IPv6 loopback tidak tersedia: %v", err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) { _ = c.(*tls.Conn).Handshake(); c.Close() }(conn)
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port

	out, _ := runTLSFP(t, map[string]any{
		"targets": []string{"::1"}, "ports": itoa(port),
		"timeout_ms": int64(3000), "concurrency": int64(1),
	})
	if out.Summary.Counters["fingerprinted"] != 1 {
		t.Fatalf("fingerprinted = %d, ingin 1 untuk ::1", out.Summary.Counters["fingerprinted"])
	}
}

func TestTLSFingerprintPortClosed(t *testing.T) {
	port := findClosedLoopbackPort(t)
	out, em := runTLSFP(t, map[string]any{
		"targets": []string{"127.0.0.1"}, "ports": itoa(port),
		"timeout_ms": int64(1000), "concurrency": int64(1),
	})
	if out.Summary.Counters["errors"] != 1 {
		t.Fatalf("errors = %d, ingin 1 (rows %v)", out.Summary.Counters["errors"], em.rows)
	}
	if len(em.rows) != 1 || em.rows[0].State != "error" {
		t.Errorf("rows = %v, ingin satu error", em.rows)
	}
}

func TestTLSFingerprintPlainHTTPPort(t *testing.T) {
	// Server yang bukan TLS: balasan pertama bukan record TLS → error
	// yang menjelaskan, bukan hang.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = c.Read(make([]byte, 1024))
				_, _ = c.Write([]byte("HTTP/1.1 400 Bad Request\r\nContent-Length: 0\r\n\r\n"))
			}(conn)
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port

	out, em := runTLSFP(t, map[string]any{
		"targets": []string{"127.0.0.1"}, "ports": itoa(port),
		"timeout_ms": int64(2000), "concurrency": int64(1),
	})
	if out.Summary.Counters["errors"] != 1 {
		t.Fatalf("errors = %d, ingin 1 (rows %v)", out.Summary.Counters["errors"], em.rows)
	}
}

func TestFPVersionsParam(t *testing.T) {
	got, err := fpVersions("auto")
	if err != nil || len(got) != 2 || got[0] != 0x0304 {
		t.Errorf("auto = %v (%v)", got, err)
	}
	if got, err := fpVersions("1.2"); err != nil || len(got) != 1 || got[0] != 0x0303 {
		t.Errorf("1.2 = %v (%v)", got, err)
	}
	if got, err := fpVersions("1.3"); err != nil || len(got) != 1 || got[0] != 0x0304 {
		t.Errorf("1.3 = %v (%v)", got, err)
	}
	if _, err := fpVersions("1.1"); err == nil {
		t.Error("1.1 diterima, ingin error")
	}
}

func TestExtNameFallback(t *testing.T) {
	if got := extName(43); got != "supported_versions" {
		t.Errorf("extName(43) = %q", got)
	}
	if got := extName(65000); got != "ext_65000" {
		t.Errorf("extName(65000) = %q", got)
	}
}

// ---------------------------------------------------------------------------
// fuzz
// ---------------------------------------------------------------------------

func FuzzParseServerHello(f *testing.F) {
	f.Add(craftServerHello(0x0303, testRandom(), nil, 0x1301, nil))
	f.Add(craftServerHello(0x0303, hrrRandom, []byte("sid"), 0x1302, []tlsTestExt{{0x002b, []byte{3, 4}}}))
	f.Add([]byte{})
	f.Add(make([]byte, 38))
	f.Add(append(u16(0x0303), make([]byte, 200)...))

	f.Fuzz(func(t *testing.T, b []byte) {
		sh, err := parseServerHello(b)
		if err != nil {
			return // parse error = jalur normal
		}
		// Sukses → hasil deterministik untuk input yang sama (parser
		// murni; cipher 0 dari input nol adalah hasil parse yang jujur,
		// bukan bug — server rusak tetap punya fingerprint).
		sh2, err2 := parseServerHello(b)
		if err2 != nil || sh2.Cipher != sh.Cipher || sh2.LegacyVersion != sh.LegacyVersion ||
			len(sh2.Extensions) != len(sh.Extensions) {
			t.Errorf("parse tidak deterministik untuk input %d byte", len(b))
		}
		// Invarian struktural: panjang extension tidak melebihi input.
		for _, e := range sh.Extensions {
			if len(e.Data) > len(b) {
				t.Errorf("extension %d punya %d byte > input %d", e.ID, len(e.Data), len(b))
			}
		}
	})
}
