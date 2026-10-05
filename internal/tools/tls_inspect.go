package tools

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"agent1337/internal/registry"
)

// TLSInspect mengembalikan definisi tool S4 `tls_inspect`.
func TLSInspect() *registry.Tool {
	return &registry.Tool{
		Name:        "tls_inspect",
		Version:     "1.0.0",
		Category:    "service",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskLow,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1590.004",
		MitreName:   "Network Security Configuration",
		Description: "Inspect TLS certificates: expiry, SANs, protocol, cipher, self-signed, weak crypto.",
		MaxTargets:  1024,
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "Hosts to inspect; may reference a previous task with task:<task_id>"},
			{Name: "ports", Type: registry.ParamString, Default: "443",
				Description: "Comma-separated TLS ports (max 8)"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(5000), Min: i64(500), Max: i64(30000),
				Description: "Per-connection timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(runtime.NumCPU() * 2), Min: i64(1), Max: i64(256),
				Description: "Parallel inspections"},
		},
		Run: runTLSInspect,
	}
}

type tlsResult struct {
	Host       string   `json:"host"`
	Port       int      `json:"port"`
	SubjectCN  string   `json:"subject_cn,omitempty"`
	Issuer     string   `json:"issuer,omitempty"`
	NotAfter   string   `json:"not_after,omitempty"`
	DaysLeft   int64    `json:"days_left,omitempty"`
	SANs       []string `json:"sans,omitempty"`
	Protocol   string   `json:"protocol,omitempty"`
	Cipher     string   `json:"cipher,omitempty"`
	SelfSigned bool     `json:"self_signed,omitempty"`
	Expired    bool     `json:"expired,omitempty"`
	Weak       bool     `json:"weak,omitempty"`
	Error      string   `json:"error,omitempty"`
}

func runTLSInspect(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, _ := in.Params["targets"].([]string)
	ports := parsePortList(strParam(in.Params, "ports", "443"), 8)
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 5000)) * time.Millisecond
	conc := int(intParam(in.Params, "concurrency", int64(runtime.NumCPU()*2)))

	total := int64(len(targets)) * int64(len(ports))
	ev.Progress(0, total)

	var done, expired, expiring30, selfSigned, weak, errs atomic.Int64
	var mu sync.Mutex
	rows := make([]tlsResult, 0, len(targets))

	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, h := range targets {
		for _, p := range ports {
			if ctx.Err() != nil {
				break
			}
			h, p := h, p
			g.Go(func() error {
				defer func() {
					d := done.Add(1)
					ev.Progress(d, total)
				}()
				res := inspectTLS(ctx, h, p, timeout)
				if ctx.Err() != nil {
					return nil
				}
				mu.Lock()
				rows = append(rows, res)
				mu.Unlock()
				if res.Error != "" {
					errs.Add(1)
					ev.Counter("errors", 1)
					ev.Row(registry.Row{Target: h, Port: int64(p), State: "error", Detail: sanitizeDetail(res.Error)})
					return nil
				}
				if res.Expired {
					expired.Add(1)
				} else if res.DaysLeft <= 30 {
					expiring30.Add(1)
				}
				if res.SelfSigned {
					selfSigned.Add(1)
				}
				if res.Weak {
					weak.Add(1)
				}
				ev.Counter("checked", 1)
				if res.Expired {
					ev.Counter("expired", 1)
				}
				if res.Weak {
					ev.Counter("weak", 1)
				}
				ev.Row(registry.Row{
					Target: h, Port: int64(p), State: "checked",
					Detail: fmt.Sprintf("cn=%s %ddays weak=%v", res.SubjectCN, res.DaysLeft, res.Weak),
					Extra:  tlsExtra(res),
				})
				return nil
			})
		}
	}
	runErr := g.Wait()

	refs, artErr := writeTLSArtifacts(in.Workdir, rows)
	if artErr != nil {
		ev.Log("error", "failed writing artifacts: "+artErr.Error())
		return registry.Output{}, artErr
	}

	counters := map[string]int64{
		"checked":      done.Load() - errs.Load(),
		"expired":      expired.Load(),
		"expiring_30d": expiring30.Load(),
		"self_signed":  selfSigned.Load(),
		"weak":         weak.Load(),
		"errors":       errs.Load(),
	}
	samples := make([]string, 0, 20)
	for _, r := range rows {
		if len(samples) >= 20 || r.Error != "" {
			continue
		}
		samples = append(samples, fmt.Sprintf("%s cn=%s %ddays", net.JoinHostPort(r.Host, strconv.Itoa(r.Port)), r.SubjectCN, r.DaysLeft))
		if len(samples) >= 20 {
			break
		}
	}
	ev.Log("info", fmt.Sprintf("tls inspect finished: %d checked, %d expired, %d weak", counters["checked"], expired.Load(), weak.Load()))
	return registry.Output{
		Summary:   registry.SummarySpec{Tool: "tls_inspect", Counters: counters, Samples: samples},
		Artifacts: refs,
	}, runErr
}

// inspectTLS membuka koneksi TLS (tanpa verifikasi chain — kita MEMERIKSA
// sertifikat, bukan memvalidasi kepercayaan) dan mengekstrak detailnya.
func inspectTLS(ctx context.Context, host string, port int, timeout time.Duration) tlsResult {
	res := tlsResult{Host: host, Port: port}
	addr := net.JoinHostPort(host, itoa(port))
	d := &net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		res.Error = "connect: " + sanitizeDetail(err.Error())
		return res
	}
	defer conn.Close()

	tlsConn := tls.Client(conn, &tls.Config{
		InsecureSkipVerify: true, // disengaja: inspeksi, bukan validasi trust
		ServerName:         host,
	})
	tlsCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := tlsConn.HandshakeContext(tlsCtx); err != nil {
		res.Error = "handshake: " + sanitizeDetail(err.Error())
		return res
	}

	state := tlsConn.ConnectionState()
	res.Protocol = tlsVersionName(state.Version)
	res.Cipher = tls.CipherSuiteName(state.CipherSuite)
	res.Weak = isWeakTLS(state.Version, state.CipherSuite)

	certs := state.PeerCertificates
	if len(certs) == 0 {
		res.Error = "tidak ada sertifikat peer"
		return res
	}
	cert := certs[0]
	res.SubjectCN = cert.Subject.CommonName
	res.Issuer = cert.Issuer.CommonName
	res.NotAfter = cert.NotAfter.UTC().Format(time.RFC3339)
	res.DaysLeft = int64(time.Until(cert.NotAfter).Hours() / 24)
	res.Expired = time.Now().After(cert.NotAfter)
	res.SelfSigned = strings.EqualFold(cert.Subject.CommonName, cert.Issuer.CommonName) ||
		cert.Subject.String() == cert.Issuer.String()
	res.SANs = append(res.SANs, cert.DNSNames...)
	for _, ip := range cert.IPAddresses {
		res.SANs = append(res.SANs, ip.String())
	}
	sort.Strings(res.SANs)
	return res
}

// isWeakTLS: protokol < TLS1.2 atau cipher RC4/3DES dianggap lemah.
func isWeakTLS(version uint16, cipher uint16) bool {
	switch version {
	//lint:ignore SA1019 mendeteksi SSLv3 di config server memang tujuan tool
	case tls.VersionSSL30, tls.VersionTLS10, tls.VersionTLS11:
		return true
	}
	// RC4/3DES tidak lagi punya konstanta di crypto/tls modern —
	// deteksi lewat nama cipher suite yang dikembalikan provider.
	name := tls.CipherSuiteName(cipher)
	return strings.Contains(name, "RC4") || strings.Contains(name, "3DES")

}

func tlsVersionName(v uint16) string {
	switch v {
	//lint:ignore SA1019 penamaan versi SSLv3 untuk report
	case tls.VersionSSL30:
		return "SSL3.0"
	case tls.VersionTLS10:
		return "TLS1.0"
	case tls.VersionTLS11:
		return "TLS1.1"
	case tls.VersionTLS12:
		return "TLS1.2"
	case tls.VersionTLS13:
		return "TLS1.3"
	}
	return fmt.Sprintf("0x%04x", v)
}

// tlsExtra menserialisasi hasil inspeksi untuk kolom extra.
func tlsExtra(r tlsResult) string { return marshalAny(r) }

// parsePortList daftar port sederhana (tanpa range), maks limit.
func parsePortList(spec string, limit int) []int {
	ports, err := ParsePortSpec(spec)
	if err != nil || len(ports) == 0 {
		return []int{443}
	}
	if len(ports) > limit {
		ports = ports[:limit]
	}
	return ports
}

func writeTLSArtifacts(workdir string, rows []tlsResult) ([]registry.ArtifactRef, error) {
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Host != rows[j].Host {
			return rows[i].Host < rows[j].Host
		}
		return rows[i].Port < rows[j].Port
	})
	var txt strings.Builder
	for _, r := range rows {
		if r.Error != "" {
			fmt.Fprintf(&txt, "%s:%d ERROR %s\n", r.Host, r.Port, r.Error)
			continue
		}
		fmt.Fprintf(&txt, "%s:%d cn=%s issuer=%s days=%d weak=%v self_signed=%v\n",
			r.Host, r.Port, r.SubjectCN, r.Issuer, r.DaysLeft, r.Weak, r.SelfSigned)
	}
	txtPath := filepath.Join(workdir, "tls-report.txt")
	if err := os.WriteFile(txtPath, []byte(txt.String()), 0o644); err != nil {
		return nil, err
	}
	jsonlPath := filepath.Join(workdir, "tls-report.jsonl")
	if err := writeJSONL(jsonlPath, rows); err != nil {
		return nil, err
	}
	infoTxt, _ := os.Stat(txtPath)
	infoJSON, _ := os.Stat(jsonlPath)
	return []registry.ArtifactRef{
		{Name: "tls-report.txt", Kind: "text", Entries: int64(len(rows)), SizeBytes: fileSize(infoTxt)},
		{Name: "tls-report.jsonl", Kind: "jsonl", Entries: int64(len(rows)), SizeBytes: fileSize(infoJSON)},
	}, nil
}
