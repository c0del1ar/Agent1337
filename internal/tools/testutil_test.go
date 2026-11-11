package tools

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net"
	"testing"
)

// findClosedLoopbackPort mencari port loopback yang tidak terpakai
// (untuk test yang butuh koneksi refused).
func findClosedLoopbackPort(t *testing.T) int {
	t.Helper()
	for p := 19000; p < 19100; p++ {
		ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", itoa(p)))
		if err != nil {
			continue
		}
		addr := ln.Addr().(*net.TCPAddr).Port
		ln.Close()
		if addr != p {
			return p
		}
	}
	t.Skip("tidak menemukan port closed di loopback")
	return 0
}

// newTestTLSServer membuat server TLS self-signed untuk test inspeksi.
func newTestTLSServer(t *testing.T, certPEM, keyPEM []byte) (host string, port int) {
	t.Helper()
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatalf("keypair: %v", err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert},
	})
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
			// Handshake + tutup: cukup untuk inspeksi sertifikat.
			tlsConn := conn.(*tls.Conn)
			_ = tlsConn.Handshake()
			conn.Close()
		}
	}()
	addr := ln.Addr().(*net.TCPAddr)
	return "127.0.0.1", addr.Port
}

var _ = context.Background

// jsonUnmarshalExtra helper unmarshal JSON untuk test assertion.
func jsonUnmarshalExtra(raw string, v any) error {
	return json.Unmarshal([]byte(raw), v)
}
