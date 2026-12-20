// Package proxy adalah MITM HTTP(S) proxy lokal untuk merekam lalu lintas
// yang melewatinya ke tabel traffic_flows (migrasi 0012), dengan CA TLS
// per proyek yang dibuat sekali saat pertama dipakai.
package proxy

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// CA adalah otoritas sertifikat proyek untuk intercept HTTPS.
type CA struct {
	Cert *x509.Certificate
	Key  *ecdsa.PrivateKey
	dir  string

	mu    sync.Mutex
	cache map[string]*tls.Certificate
}

// LoadOrCreateCA memuat ca.crt/ca.key dari dir, atau membuat pasangan
// baru bila belum ada. ca.key selalu 0600.
func LoadOrCreateCA(dir string) (*CA, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("proxy: mkdir ca: %w", err)
	}
	certPath := filepath.Join(dir, "ca.crt")
	keyPath := filepath.Join(dir, "ca.key")
	if certPEM, err := os.ReadFile(certPath); err == nil {
		if keyPEM, err2 := os.ReadFile(keyPath); err2 == nil {
			cert, err3 := parseCertPEM(certPEM)
			key, err4 := parseKeyPEM(keyPEM)
			if err3 == nil && err4 == nil {
				return &CA{Cert: cert, Key: key, dir: dir, cache: map[string]*tls.Certificate{}}, nil
			}
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("proxy: generate ca key: %w", err)
	}
	serial, err := randSerial()
	if err != nil {
		return nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "Agent1337 Proxy CA", Organization: []string{"Agent1337"}},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().AddDate(5, 0, 0),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, fmt.Errorf("proxy: create ca cert: %w", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		return nil, fmt.Errorf("proxy: write ca key: %w", err)
	}
	if err := os.WriteFile(certPath, certPEM, 0o644); err != nil {
		return nil, fmt.Errorf("proxy: write ca cert: %w", err)
	}
	return &CA{Cert: cert, Key: key, dir: dir, cache: map[string]*tls.Certificate{}}, nil
}

// CertPath lokasi ca.crt (yang perlu dipercaya/import user).
func (c *CA) CertPath() string { return filepath.Join(c.dir, "ca.crt") }

// TLSConfigFor membuat sertifikat daun untuk host (cached) dan
// mengembalikan tls.Config server dengan SNI selector.
func (c *CA) TLSConfigFor(host string) (*tls.Config, error) {
	cert, err := c.LeafFor(host)
	if err != nil {
		return nil, err
	}
	return &tls.Config{Certificates: []tls.Certificate{*cert}, MinVersion: tls.VersionTLS12}, nil
}

// LeafFor menandatangani (dan meng-cache) leaf cert untuk host.
func (c *CA) LeafFor(host string) (*tls.Certificate, error) {
	hostOnly := host
	if h, _, err := net.SplitHostPort(host); err == nil {
		hostOnly = h
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if cert, ok := c.cache[hostOnly]; ok {
		return cert, nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := randSerial()
	if err != nil {
		return nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: hostOnly},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().AddDate(1, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if ip := net.ParseIP(hostOnly); ip != nil {
		tmpl.IPAddresses = []net.IP{ip}
	} else {
		tmpl.DNSNames = []string{hostOnly}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, c.Cert, &key.PublicKey, c.Key)
	if err != nil {
		return nil, fmt.Errorf("proxy: sign leaf for %s: %w", hostOnly, err)
	}
	tlsCert := &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	c.cache[hostOnly] = tlsCert
	return tlsCert, nil
}

func parseCertPEM(b []byte) (*x509.Certificate, error) {
	blk, _ := pem.Decode(b)
	if blk == nil {
		return nil, fmt.Errorf("proxy: invalid ca cert pem")
	}
	return x509.ParseCertificate(blk.Bytes)
}

func parseKeyPEM(b []byte) (*ecdsa.PrivateKey, error) {
	blk, _ := pem.Decode(b)
	if blk == nil {
		return nil, fmt.Errorf("proxy: invalid ca key pem")
	}
	return x509.ParseECPrivateKey(blk.Bytes)
}

func randSerial() (*big.Int, error) {
	n, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, fmt.Errorf("proxy: serial: %w", err)
	}
	return n, nil
}
