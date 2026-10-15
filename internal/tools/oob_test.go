package tools

// Test pendengar OOB (T7b): primitif paling sensitif di tranche T6–T7.
// Yang dikunci: mencatat koneksi + kecocokan canary, TIDAK PERNAH menulis
// byte (klien melihat EOF), port dilepas saat Close, tutup saat ctx
// dibatalkan, batas 16 koneksi, aman terhadap hit bersamaan (-race), dan
// penolakan alamat non-IP / unspecified.

import (
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// oobWaitFor menunggu kondisi terpenuhi (handler mencatat secara async).
func oobWaitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timeout menunggu %s", what)
}

// oobDial kirim payload lalu baca — mengembalikan byte yang diterima
// server (harus 0 / EOF) + error baca.
func oobDial(t *testing.T, addr, payload string) (int, error) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatalf("dial %s: %v", addr, err)
	}
	defer conn.Close()
	if payload != "" {
		if _, err := conn.Write([]byte(payload)); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 64)
	return conn.Read(buf)
}

func TestOOBListenerRecordsConnectAndCanary(t *testing.T) {
	canary := "zz" + exploitToken() + "zz"
	l, err := newOOBListener(context.Background(), "127.0.0.1:0", canary)
	if err != nil {
		t.Fatalf("newOOBListener: %v", err)
	}
	defer l.Close()

	payload := "0\x02\x01\x04cn=" + canary + ",dc=x\x30\x84"
	n, err := oobDial(t, l.Addr(), payload)
	if n != 0 || err != io.EOF {
		t.Fatalf("server mengirim %d byte (err=%v), ingin 0 byte + EOF — listener tidak boleh menulis apa pun", n, err)
	}

	oobWaitFor(t, "hit tercatat", func() bool { return l.HitCount() == 1 })
	hits := l.Hits()
	if !hits[0].CanaryMatch {
		t.Errorf("CanaryMatch = false, ingin true (canary ada di byte pertama)")
	}
	if !strings.Contains(hits[0].FirstBytes, canary) {
		t.Errorf("FirstBytes %q tidak memuat canary", hits[0].FirstBytes)
	}
	if hits[0].RemoteAddr == "" {
		t.Error("RemoteAddr kosong")
	}
	if hits[0].Time.IsZero() {
		t.Error("Time kosong")
	}
	if l.CanaryHits() != 1 {
		t.Errorf("CanaryHits = %d, ingin 1", l.CanaryHits())
	}
}

func TestOOBListenerConnectOnlyNoCanary(t *testing.T) {
	// Port scanner / koneksi connect-only: tercatat sebagai observasi,
	// CanaryMatch=false — tidak pernah lolos sebagai konfirmasi.
	canary := "zz" + exploitToken() + "zz"
	l, err := newOOBListener(context.Background(), "127.0.0.1:0", canary)
	if err != nil {
		t.Fatalf("newOOBListener: %v", err)
	}
	defer l.Close()

	conn, err := net.DialTimeout("tcp", l.Addr(), 2*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	_ = conn.Close()

	oobWaitFor(t, "hit connect-only", func() bool { return l.HitCount() == 1 })
	if l.CanaryHits() != 0 {
		t.Errorf("CanaryHits = %d, ingin 0 (tanpa payload)", l.CanaryHits())
	}
	if l.Hits()[0].CanaryMatch {
		t.Error("connect-only dianggap cocok canary")
	}
}

func TestOOBListenerFirstBytesSanitizedAndBounded(t *testing.T) {
	l, err := newOOBListener(context.Background(), "127.0.0.1:0", "nope")
	if err != nil {
		t.Fatalf("newOOBListener: %v", err)
	}
	defer l.Close()

	// Payload biner + panjang: first-bytes harus printable dan <= 128.
	binary := make([]byte, 0, 600)
	for i := 0; i < 600; i++ {
		binary = append(binary, byte(i%256))
	}
	_, _ = oobDial(t, l.Addr(), string(binary))
	oobWaitFor(t, "hit biner", func() bool { return l.HitCount() == 1 })
	fb := l.Hits()[0].FirstBytes
	if len(fb) > oobFirstBytes {
		t.Errorf("FirstBytes %d byte, ingin <= %d", len(fb), oobFirstBytes)
	}
	for _, b := range []byte(fb) {
		if b < 0x20 || b >= 0x7f {
			t.Fatalf("byte non-printable 0x%02x lolos sanitasi", b)
		}
	}
}

func TestOOBListenerCloseReleasesPort(t *testing.T) {
	l, err := newOOBListener(context.Background(), "127.0.0.1:0", "x")
	if err != nil {
		t.Fatalf("newOOBListener: %v", err)
	}
	addr := l.Addr()
	l.Close()
	l.Wait()

	// Port harus bisa di-bind ulang.
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("port tidak dilepas setelah Close: %v", err)
	}
	_ = ln.Close()
	// Close idempoten.
	l.Close()
}

func TestOOBListenerCtxCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	l, err := newOOBListener(ctx, "127.0.0.1:0", "x")
	if err != nil {
		t.Fatalf("newOOBListener: %v", err)
	}
	addr := l.Addr()
	cancel()
	l.Wait() // accept loop keluar karena ctx

	// Listener mati: bind ulang berhasil.
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("listener masih hidup setelah ctx cancel: %v", err)
	}
	_ = ln.Close()
}

func TestOOBListenerConcurrentHitsRaceClean(t *testing.T) {
	// 32 dial bersamaan; batas keras 16 tercatat — race detector yang
	// menilai kebersihan mutex/lifecycle.
	l, err := newOOBListener(context.Background(), "127.0.0.1:0", "zzdeadbeefzz")
	if err != nil {
		t.Fatalf("newOOBListener: %v", err)
	}
	defer l.Close()
	addr := l.Addr()

	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
			if err != nil {
				return // listener sudah tutup saat penuh — sah
			}
			defer conn.Close()
			_, _ = conn.Write([]byte(fmt.Sprintf("hit-%d zzdeadbeefzz", i)))
		}(i)
	}
	wg.Wait()
	l.Wait()

	if n := l.HitCount(); n < 1 || n > oobMaxHits {
		t.Fatalf("HitCount = %d, ingin 1..%d (batas keras)", n, oobMaxHits)
	}
}

func TestOOBListenerHitBound(t *testing.T) {
	// 20 koneksi berurutan: setelah hit ke-16 listener tutup; hit
	// selanjutnya tidak bertambah.
	l, err := newOOBListener(context.Background(), "127.0.0.1:0", "x")
	if err != nil {
		t.Fatalf("newOOBListener: %v", err)
	}
	defer l.Close()
	addr := l.Addr()

	for i := 0; i < 20; i++ {
		conn, err := net.DialTimeout("tcp", addr, 500*time.Millisecond)
		if err != nil {
			break // listener tutup karena penuh — berhenti normal
		}
		_, _ = conn.Write([]byte("x"))
		_ = conn.Close()
	}
	oobWaitFor(t, "batas hit tercapai", func() bool { return l.HitCount() >= oobMaxHits })
	if n := l.HitCount(); n != oobMaxHits {
		t.Fatalf("HitCount = %d, ingin tepat %d (bounded)", n, oobMaxHits)
	}
}

func TestOOBListenerRejectsBadAddr(t *testing.T) {
	for _, tc := range []struct{ name, addr, want string }{
		{"hostname", "example.com:1389", "IP literal"},
		{"unspecified-v4", "0.0.0.0:1389", "unspecified"},
		{"unspecified-v6", "[::]:1389", "unspecified"},
		{"tanpa-port", "127.0.0.1", "tidak valid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := newOOBListener(context.Background(), tc.addr, "x")
			if err == nil {
				t.Fatalf("addr %q diterima, ingin ditolak", tc.addr)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q tidak memuat %q", err, tc.want)
			}
		})
	}
}

func TestOOBListenerIPv6(t *testing.T) {
	l, err := newOOBListener(context.Background(), "[::1]:0", "zzcafe1234zz")
	if err != nil {
		t.Skipf("listener IPv6 loopback tidak tersedia: %v", err)
	}
	defer l.Close()
	if _, err := oobDial(t, l.Addr(), "bind zzcafe1234zz"); err != nil && err != io.EOF {
		t.Fatalf("dial IPv6: %v", err)
	}
	oobWaitFor(t, "hit IPv6", func() bool { return l.CanaryHits() == 1 })
}
