package tools

// ssh_audit — audit algoritma server SSH dari SATU koneksi (M-C,
// PLAN/10 §2.2: T1592). READ-ONLY terhadap protokol: kita hanya
// bertukar versi + KEXINIT, tidak pernah menyelesaikan handshake, tidak
// pernah otentikasi.
//
// Cara kerja (teknik ssh_audit klasik): kirim versi + SSH_MSG_KEXINIT
// minimal, lalu baca KEXINIT balasan server yang memuat SEMUA daftar
// algoritma yang ditawarkannya (kex, hostkey, cipher, mac) — satu koneksi,
// bukan probing per-algoritma (§0: bukan flooding).
//
// Rating: deprecated/weak menurut rekomendasi publik (RFC 9142, InfoSec
// SSH hardening guides); daftar rating embedded + bertanggal.

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"agent1337/internal/registry"
)

// sshHostkeyAlgosSSH dkk.: rating server-side. Bidang kunci milik server.
type sshAlgoRating struct {
	Algo   string `json:"algo"`
	Rating string `json:"rating"` // strong | ok | weak | deprecated
}

// sshVersionsServerSide: rating versi server SSH.
const sshAuditRatingsDate = "ratings-2026-10"

var sshWeakKex = map[string]string{
	"diffie-hellman-group1-sha1":         "deprecated",
	"diffie-hellman-group14-sha1":        "weak",
	"diffie-hellman-group-exchange-sha1": "deprecated",
	"diffie-hellman-group-sha1":          "deprecated",
	"arcfour256":                         "deprecated",
	"arcfour128":                         "deprecated",
	"ecdh-sha2-nistp256":                 "weak",
	"ecdh-sha2-nistp384":                 "weak",
	"ecdh-sha2-nistp521":                 "weak",
}

var sshStrongKex = map[string]string{
	"curve25519-sha256":                      "strong",
	"curve25519-sha256@libssh.org":           "strong",
	"sntrup761x25519-sha512@openssh.com":     "strong",
	"sntrup761x25519-openssh.com@libssh.org": "strong",
	"diffie-hellman-group-exchange-sha256":   "ok",
	"diffie-hellman-group16-sha512":          "strong",
	"diffie-hellman-group18-sha512":          "strong",
	"diffie-hellman-group14-sha256":          "strong",
}

var sshWeakCiphers = map[string]string{
	"3des-cbc": "deprecated", "aes128-cbc": "weak", "aes192-cbc": "weak",
	"aes256-cbc": "weak", "arcfour": "deprecated", "arcfour128": "deprecated",
	"arcfour256": "deprecated", "blowfish-cbc": "deprecated", "cast128-cbc": "deprecated",
	"rijndael-cbc@lysator.liu.se": "deprecated",
}

var sshStrongCiphers = map[string]string{
	"chacha20-poly1305@openssh.com": "strong",
	"aes256-gcm@openssh.com":        "strong",
	"aes128-gcm@openssh.com":        "strong",
	"aes256-ctr":                    "strong",
	"aes192-ctr":                    "strong",
	"aes128-ctr":                    "strong",
}

var sshWeakMac = map[string]string{
	"hmac-sha1": "weak", "hmac-sha1-96": "deprecated",
	"hmac-md5": "deprecated", "hmac-md5-96": "deprecated",
	"hmac-ripemd160": "deprecated", "umac-64@openssh.com": "weak",
	"hmac-sha1-etm@openssh.com": "weak",
}

var sshStrongMac = map[string]string{
	"hmac-sha2-256-etm@openssh.com": "strong",
	"hmac-sha2-512-etm@openssh.com": "strong",
	"hmac-sha2-256":                 "ok",
	"hmac-sha2-512":                 "ok",
	"umac-128-etm@openssh.com":      "strong",
	"umac-128@openssh.com":          "ok",
}

var sshWeakHostkey = map[string]string{
	"ssh-rsa": "weak", // SHA-1 signature
	"ssh-dss": "deprecated",
}

var sshStrongHostkey = map[string]string{
	"ssh-ed25519":                      "strong",
	"ssh-ed25519-cert-v01@openssh.com": "strong",
	"rsa-sha2-256":                     "strong",
	"rsa-sha2-512":                     "strong",
	"ecdsa-sha2-nistp256":              "ok",
	"sk-ssh-ed25519@openssh.com":       "strong",
}

// SSHAudit membuat tool `ssh_audit`.
func SSHAudit() *registry.Tool {
	return &registry.Tool{
		Name:        "ssh_audit",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1592",
		MitreName:   "Gather Victim Host Information",
		Description: "Audit an SSH server's offered algorithms with a single connection: software version, KEX, host keys, ciphers, MACs — each rated strong/ok/weak/deprecated. The handshake is never completed and no authentication is attempted. Pass targets as host:port or use the port parameter.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "SSH host(s) to audit"},
			{Name: "port", Type: registry.ParamInt, Default: int64(22),
				Min: i64(1), Max: i64(65535),
				Description: "SSH port (default 22)"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(5000),
				Min: i64(500), Max: i64(30000),
				Description: "Connect timeout per host"},
		},
		Run: runSSHAudit,
	}
}

// sshAuditResult hasil audit satu host.
type sshAuditResult struct {
	Host        string          `json:"host"`
	Version     string          `json:"version,omitempty"`
	Kex         []sshAlgoRating `json:"kex,omitempty"`
	HostKeys    []sshAlgoRating `json:"hostKeys,omitempty"`
	Ciphers     []sshAlgoRating `json:"ciphers,omitempty"`
	MACs        []sshAlgoRating `json:"macs,omitempty"`
	WeakCount   int             `json:"weakCount"`
	StrongCount int             `json:"strongCount"`
	Error       string          `json:"error,omitempty"`
}

func runSSHAudit(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	hosts := targetsParam(in.Params)
	port := int(intParam(in.Params, "port", 22))
	timeoutMS := int(intParam(in.Params, "timeout_ms", 5000))
	if len(hosts) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	if len(hosts) > 64 {
		hosts = hosts[:64]
	}

	results := []sshAuditResult{}
	totalWeak := int64(0)
	for i, host := range hosts {
		if err := ctx.Err(); err != nil {
			return registry.Output{}, fmt.Errorf("dibatalkan")
		}
		ev.Progress(int64(i), int64(len(hosts)))
		res := auditOneSSH(ctx, host, port, time.Duration(timeoutMS)*time.Millisecond)
		results = append(results, res)
		totalWeak += int64(res.WeakCount)
		ev.Counter("weak_algorithms", int64(res.WeakCount))

		state := "clean"
		if res.WeakCount > 0 {
			state = "weak_algorithms"
		}
		if res.Error != "" {
			state = "error"
		}
		detail := res.Error
		if detail == "" {
			detail = fmt.Sprintf("strong=%d weak=%d", res.StrongCount, res.WeakCount)
		}
		ev.Row(registry.Row{Target: host, State: state, Detail: detail})
	}
	ev.Progress(1, 1)

	if b, err := json.MarshalIndent(map[string]any{
		"ratings": sshAuditRatingsDate, "results": results,
	}, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "ssh_audit.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "ssh_audit", Status: "ok",
			Counters: map[string]int64{"hosts": int64(len(hosts)), "weak_algorithms_total": totalWeak},
			Samples:  summarizeSSH(results),
			Notes: []string{
				"handshake TIDAK diselesaikan, tanpa otentikasi — satu koneksi per host",
				"rating: " + sshAuditRatingsDate + " (RFC 9142 & panduan hardening; 'weak' berarti hindari, 'deprecated' berarti cabut)",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "ssh_audit.json", Kind: "json"}},
	}, nil
}

// auditOneSSH menjalankan probe satu host.
func auditOneSSH(ctx context.Context, host string, port int, timeout time.Duration) sshAuditResult {
	res := sshAuditResult{Host: host}
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		res.Error = "connect: " + err.Error()
		return res
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	// Version exchange: kirim milik kita dulu, baca versi server.
	if _, err := conn.Write([]byte("SSH-2.0-Agent1337_sshaudit_1.0\r\n")); err != nil {
		res.Error = "write version: " + err.Error()
		return res
	}
	serverVersion, err := readSSHVersionLine(conn)
	if err != nil {
		res.Error = "version exchange: " + err.Error()
		return res
	}
	res.Version = serverVersion

	// KEXINIT minimal → baca daftar lengkap server.
	if err := writeMinimalKexInit(conn); err != nil {
		res.Error = "kexinit write: " + err.Error()
		return res
	}
	serverKex, err := readServerKexInit(conn)
	if err != nil {
		res.Error = "kexinit read: " + err.Error()
		return res
	}

	res.Kex = rateList(serverKex.kexAlgorithms, sshStrongKex, sshWeakKex)
	res.HostKeys = rateList(serverKex.serverHostKeyAlgorithms, sshStrongHostkey, sshWeakHostkey)
	res.Ciphers = rateList(serverKex.encryptionAlgorithmsClientToServer, sshStrongCiphers, sshWeakCiphers)
	res.MACs = rateList(serverKex.macAlgorithmsClientToServer, sshStrongMac, sshWeakMac)
	for _, l := range [][]sshAlgoRating{res.Kex, res.HostKeys, res.Ciphers, res.MACs} {
		for _, a := range l {
			switch a.Rating {
			case "strong":
				res.StrongCount++
			case "weak", "deprecated":
				res.WeakCount++
			}
		}
	}
	return res
}

// readSSHVersionLine membaca baris "SSH-2.0-..." (skip baris pre-banner).
func readSSHVersionLine(conn net.Conn) (string, error) {
	buf := make([]byte, 1)
	var line []byte
	deadlineLine := 8192
	for len(line) < deadlineLine {
		if _, err := conn.Read(buf); err != nil {
			return "", err
		}
		if buf[0] == '\n' {
			s := strings.TrimSuffix(string(line), "\r")
			if strings.HasPrefix(s, "SSH-") {
				return s, nil
			}
			line = line[:0]
			continue
		}
		line = append(line, buf[0])
	}
	return "", fmt.Errorf("versi SSH tidak ditemukan dalam %d byte", deadlineLine)
}

// writeMinimalKexInit mengirim SSH_MSG_KEXINIT dengan tawaran minimal.
func writeMinimalKexInit(conn net.Conn) error {
	payload := []byte{20}                          // SSH_MSG_KEXINIT
	payload = append(payload, make([]byte, 16)...) // cookie
	lists := []string{
		"curve25519-sha256",      // kex_algorithms
		"ssh-ed25519",            // server_host_key_algorithms
		"aes256-gcm@openssh.com", // encryption c2s
		"aes256-gcm@openssh.com", // encryption s2c
		"hmac-sha2-256",          // mac c2s
		"hmac-sha2-256",          // mac s2c
		"none",                   // compression c2s
		"none",                   // compression s2c
		"",                       // languages c2s
		"",                       // languages s2c
	}
	for _, l := range lists {
		payload = append(payload, byte(len(l)>>24), byte(len(l)>>16), byte(len(l)>>8), byte(len(l)))
		payload = append(payload, []byte(l)...)
	}
	payload = append(payload, 0)          // first_kex_packet_follows
	payload = append(payload, 0, 0, 0, 0) // reserved

	// Unencrypted binary packet: len | paddinglen | payload | padding.
	padLen := (8 - (len(payload)+5)%8) % 8
	if padLen < 4 {
		padLen += 8
	}
	pktLen := 1 + len(payload) + padLen
	packet := make([]byte, 4, 4+pktLen)
	binary.BigEndian.PutUint32(packet[:4], uint32(pktLen))
	packet = append(packet, byte(padLen))
	packet = append(packet, payload...)
	packet = append(packet, make([]byte, padLen)...)
	_, err := conn.Write(packet)
	return err
}

// sshKexInit hasil parse KEXINIT server.
type sshKexInit struct {
	kexAlgorithms                      []string
	serverHostKeyAlgorithms            []string
	encryptionAlgorithmsClientToServer []string
	encryptionAlgorithmsServerToClient []string
	macAlgorithmsClientToServer        []string
	macAlgorithmsServerToClient        []string
}

// readServerKexInit membaca dan mem-parse SSH_MSG_KEXINIT server
// (paket masih terenkripsi-none di fase ini).
func readServerKexInit(conn net.Conn) (*sshKexInit, error) {
	// Baca panjang paket (4 byte) lalu paketnya.
	lenBuf := make([]byte, 4)
	if _, err := ioReadFullSSH(conn, lenBuf); err != nil {
		return nil, err
	}
	pktLen := binary.BigEndian.Uint32(lenBuf)
	if pktLen < 16 || pktLen > 128*1024 {
		return nil, fmt.Errorf("panjang paket tidak masuk akal: %d", pktLen)
	}
	pkt := make([]byte, pktLen)
	if _, err := ioReadFullSSH(conn, pkt); err != nil {
		return nil, err
	}
	// Struktur binary packet: [padding_length(1)][payload][padding].
	// pkt TIDAK termasuk 4-byte panjang, jadi byte pertama = padding_length.
	if len(pkt) < 2 {
		return nil, fmt.Errorf("paket terlalu pendek")
	}
	if pkt[1] != 20 { // SSH_MSG_KEXINIT
		return nil, fmt.Errorf("bukan SSH_MSG_KEXINIT (got %d)", pkt[1])
	}
	payload := pkt[2:]
	// Parse: 16-byte cookie + 10 name-list + first_kex + reserved.
	if len(payload) < 16 {
		return nil, fmt.Errorf("kexinit terlalu pendek")
	}
	payload = payload[16:]
	readNameList := func() ([]string, error) {
		if len(payload) < 4 {
			return nil, fmt.Errorf("namelist terpotong")
		}
		n := binary.BigEndian.Uint32(payload[:4])
		payload = payload[4:]
		if n > uint32(len(payload)) {
			return nil, fmt.Errorf("namelist melebihi payload")
		}
		s := string(payload[:n])
		payload = payload[n:]
		if s == "" {
			return nil, nil
		}
		return strings.Split(s, ","), nil
	}

	out := &sshKexInit{}
	var err error
	if out.kexAlgorithms, err = readNameList(); err != nil {
		return nil, err
	}
	if out.serverHostKeyAlgorithms, err = readNameList(); err != nil {
		return nil, err
	}
	if out.encryptionAlgorithmsClientToServer, err = readNameList(); err != nil {
		return nil, err
	}
	if out.encryptionAlgorithmsServerToClient, err = readNameList(); err != nil {
		return nil, err
	}
	if out.macAlgorithmsClientToServer, err = readNameList(); err != nil {
		return nil, err
	}
	if out.macAlgorithmsServerToClient, err = readNameList(); err != nil {
		return nil, err
	}
	// compression c2s/s2c + languages dilewati.
	return out, nil
}

func ioReadFullSSH(conn net.Conn, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := conn.Read(buf[total:])
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// rateList memberi rating tiap algoritma; unknown → "ok" (tidak dievaluasi).
func rateList(list []string, strong, weak map[string]string) []sshAlgoRating {
	out := make([]sshAlgoRating, 0, len(list))
	for _, a := range list {
		rating := "ok"
		if r, ok := strong[a]; ok {
			rating = r
		} else if r, ok := weak[a]; ok {
			rating = r
		}
		out = append(out, sshAlgoRating{Algo: a, Rating: rating})
	}
	return out
}

func summarizeSSH(results []sshAuditResult) []string {
	out := []string{}
	for _, r := range results {
		if r.Error != "" {
			out = append(out, r.Host+": error ("+r.Error+")")
			continue
		}
		out = append(out, fmt.Sprintf("%s: %s — weak=%d strong=%d", r.Host, r.Version, r.WeakCount, r.StrongCount))
	}
	return out
}
