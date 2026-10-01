package tools

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"agent1337/internal/registry"
)

// selfSignedCertPEM menggenerate sertifikat self-signed untuk test.
func selfSignedCertPEM(t *testing.T, cn string) (certPEM, keyPEM []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("key: %v", err)
	}
	tmpl := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: cn},
		Issuer:       pkix.Name{CommonName: cn},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(72 * time.Hour),
		DNSNames:     []string{cn, "localhost"},
		IPAddresses:  nil,
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("cert: %v", err)
	}
	certPEM = pemEncode(der)
	keyPEM = pemEncodeKey(key)
	return certPEM, keyPEM
}

func TestTLSInspectSelfSigned(t *testing.T) {
	certPEM, keyPEM := selfSignedCertPEM(t, "test.internal")
	// parse ulang untuk validasi generator
	if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
		t.Fatalf("generated keypair invalid: %v", err)
	}
	host, port := newTestTLSServer(t, certPEM, keyPEM)

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := TLSInspect().Run(context.Background(), registry.Input{
		TaskID: "t_tls",
		Params: map[string]any{
			"targets":     []string{host},
			"ports":       itoa(port),
			"timeout_ms":  int64(3000),
			"concurrency": int64(4),
		},
		Workdir: workdir,
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if out.Summary.Counters["checked"] != 1 {
		t.Fatalf("checked = %d, counters=%v", out.Summary.Counters["checked"], out.Summary.Counters)
	}
	if out.Summary.Counters["self_signed"] != 1 {
		t.Fatalf("self_signed = %d", out.Summary.Counters["self_signed"])
	}
	// TLS1.3 + ECDSA bukan weak.
	if out.Summary.Counters["weak"] != 0 {
		t.Fatalf("weak = %d, want 0", out.Summary.Counters["weak"])
	}

	if _, err := os.Stat(filepath.Join(workdir, "tls-report.txt")); err != nil {
		t.Fatalf("tls-report.txt: %v", err)
	}
}
