package tools

// tls_fingerprint — fingerprint sisi SERVER gaya JA3S (Q2b: kedalaman
// validasi native non-destruktif). tls_inspect menjawab "sertifikat ini
// apa"; tool ini menjawab "stack TLS ini apa": JA3S = MD5 dari
// legacy_version,cipher,extensions pada ServerHello — hash yang sama
// dengan database JA3S eksternal, sehingga server bisa diidentifikasi
// (nginx/OpenSSL/Akamai/F5/... lewat pola ekstensi + cipher).
//
// Kenapa ClientHello/ServerHello dirakit manual: crypto/tls tidak
// mengekspos daftar extension ServerHello, dan JA3S tanpa extension =
// bukan JA3S. Jadi tool ini mengirim ClientHello minimal yang VALID
// (SNI, groups, sigalgs, ALPN, supported_versions, key_share x25519),
// membaca ServerHello PERTAMA (masih plaintext di TLS 1.3), lalu
// menutup koneksi — tidak ada handshake penuh, tidak ada data aplikasi.
//
// NON-DESTRUKTIF: satu koneksi TCP per target:port, satu ClientHello,
// baca satu ServerHello, tutup. Tidak ada payload serangan.

import (
	"context"
	"crypto/ecdh"
	"crypto/md5" //nolint:gosec // JA3S = MD5, spesifikasi publiknya; bukan kripto keamanan
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"agent1337/internal/registry"
)

// Batas keras tls_fingerprint.
const (
	tlsFPMaxTargets = 256
	tlsFPMaxBody    = 64 * 1024 // total byte handshake yang dibaca
	tlsFPMaxRecords = 8
)

// hrrRandom adalah ClientHello.random khusus HelloRetryRequest
// (RFC 8446 §4.1.4) — ServerHello dengan random ini = retry, bukan
// ServerHello final.
var hrrRandom = []byte{
	0xCF, 0x21, 0xAD, 0x74, 0xE5, 0x9A, 0x61, 0x11, 0xBE, 0x1D, 0x8C, 0x02,
	0x1E, 0x65, 0xB8, 0x91, 0xC2, 0xA2, 0x11, 0x16, 0x7A, 0xBB, 0x8C, 0x5E,
	0x07, 0x9E, 0x09, 0xE2, 0xC8, 0xA8, 0x33, 0x9C,
}

// TLSFingerprint membuat tool `tls_fingerprint`.
func TLSFingerprint() *registry.Tool {
	return &registry.Tool{
		Name:        "tls_fingerprint",
		Version:     "1.0.0",
		Category:    "service",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MaxTargets:  tlsFPMaxTargets,
		MitreID:     "T1590.004",
		MitreName:   "Network Security Configuration",
		Description: "JA3S-style TLS server fingerprint on user-defined targets: send a minimal ClientHello, read the first ServerHello (plaintext even on TLS 1.3), and compute the JA3S hash (MD5 of legacy_version,cipher,extensions) plus selected version, cipher, ALPN (TLS1.2 only — encrypted in 1.3), and the raw extension list. One TCP connection per target:port; no full handshake, no application data.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "Hosts to fingerprint; may reference a previous task with task:<task_id>"},
			{Name: "ports", Type: registry.ParamString, Default: "443",
				Description: "Comma-separated TLS ports (max 8)"},
			{Name: "version", Type: registry.ParamEnum, Default: "auto", Enum: []string{"auto", "1.2", "1.3"},
				Description: "TLS versions to offer: auto (1.3+1.2), 1.2 only, or 1.3 only"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(5000), Min: i64(500), Max: i64(30000),
				Description: "Per-connection timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(runtime.NumCPU() * 2), Min: i64(1), Max: i64(128),
				Description: "Parallel fingerprint connections"},
		},
		Run: runTLSFingerprint,
	}
}

// tlsFPExt satu extension ServerHello untuk output.
type tlsFPExt struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Len  int    `json:"len"`
}

// tlsFPResult hasil fingerprint satu host:port.
type tlsFPResult struct {
	Host          string     `json:"host"`
	Port          int        `json:"port"`
	JA3S          string     `json:"ja3s,omitempty"`
	JA3SString    string     `json:"ja3s_string,omitempty"`
	Version       string     `json:"version,omitempty"`
	LegacyVersion int        `json:"legacy_version,omitempty"`
	Cipher        string     `json:"cipher,omitempty"`
	CipherID      int        `json:"cipher_id,omitempty"`
	ALPN          string     `json:"alpn,omitempty"`
	HRR           bool       `json:"hrr,omitempty"`
	Extensions    []tlsFPExt `json:"extensions,omitempty"`
	Error         string     `json:"error,omitempty"`
}

func runTLSFingerprint(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, _ := in.Params["targets"].([]string)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	if len(targets) > tlsFPMaxTargets {
		targets = targets[:tlsFPMaxTargets]
		ev.Log("warn", fmt.Sprintf("targets dipotong pada %d", tlsFPMaxTargets))
	}
	ports := parsePortList(strParam(in.Params, "ports", "443"), 8)
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 5000)) * time.Millisecond
	conc := int(intParam(in.Params, "concurrency", int64(runtime.NumCPU()*2)))

	vers, err := fpVersions(strParam(in.Params, "version", "auto"))
	if err != nil {
		return registry.Output{}, err
	}

	total := int64(len(targets)) * int64(len(ports))
	ev.Progress(0, total)

	var done, errs, hrr, tls13 atomic.Int64
	var mu sync.Mutex
	rows := make([]tlsFPResult, 0, len(targets))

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
				res := fingerprintTLS(ctx, h, p, vers, timeout)
				if ctx.Err() != nil {
					return nil
				}
				mu.Lock()
				rows = append(rows, res)
				mu.Unlock()
				if res.Error != "" {
					errs.Add(1)
					ev.Counter("errors", 1)
					ev.Row(registry.Row{Target: h, Port: int64(p), State: "error",
						Detail: sanitizeDetail(res.Error)})
					return nil
				}
				if res.HRR {
					hrr.Add(1)
				}
				if strings.HasPrefix(res.Version, "TLS1.3") {
					tls13.Add(1)
				}
				ev.Counter("fingerprinted", 1)
				ev.Row(registry.Row{
					Target: h, Port: int64(p), State: "fingerprinted",
					Detail: fmt.Sprintf("ja3s=%s %s/%s", res.JA3S, res.Version, res.Cipher),
					Extra:  marshalAny(res),
				})
				return nil
			})
		}
	}
	runErr := g.Wait()

	refs, artErr := writeTLSFPArtifacts(in.Workdir, rows)
	if artErr != nil {
		ev.Log("error", "failed writing artifacts: "+artErr.Error())
		return registry.Output{}, artErr
	}

	counters := map[string]int64{
		"fingerprinted": done.Load() - errs.Load(),
		"tls13":         tls13.Load(),
		"hrr":           hrr.Load(),
		"errors":        errs.Load(),
	}
	samples := make([]string, 0, 20)
	for _, r := range rows {
		if len(samples) >= 20 || r.Error != "" {
			continue
		}
		samples = append(samples, fmt.Sprintf("%s ja3s=%s %s/%s alpn=%s",
			net.JoinHostPort(r.Host, itoa(r.Port)), r.JA3S, r.Version, r.Cipher, r.ALPN))
	}
	ev.Log("info", fmt.Sprintf("tls fingerprint finished: %d fingerprinted, %d tls13, %d errors",
		counters["fingerprinted"], counters["tls13"], counters["errors"]))
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "tls_fingerprint", Counters: counters, Samples: samples,
			Notes: []string{
				"JA3S = MD5(legacy_version,cipher,extensions ServerHello) — fingerprint SISI SERVER; hash cocok dengan database JA3S eksternal",
				"satu koneksi TCP + ClientHello minimal per target:port, baca ServerHello pertama, tutup — tanpa handshake penuh / data aplikasi",
				"versi ternegosiasi bisa berbeda dari yang ditawarkan (mis. server hanya punya 1.2) — lihat kolom version",
				"ALPN hanya terlihat pada TLS 1.2; di TLS 1.3 ia ada di EncryptedExtensions (terenkripsi) — tanpa handshake penuh tidak terbaca",
			},
		},
		Artifacts: refs,
	}, runErr
}

// fpVersions memetakan param version → daftar versi yang ditawarkan
// (urut preferensi menurun).
func fpVersions(v string) ([]uint16, error) {
	switch strings.TrimSpace(v) {
	case "", "auto":
		return []uint16{0x0304, 0x0303}, nil // TLS1.3, TLS1.2
	case "1.2":
		return []uint16{0x0303}, nil
	case "1.3":
		return []uint16{0x0304}, nil
	}
	return nil, fmt.Errorf("version %q tidak dikenal (auto, 1.2, 1.3)", v)
}

// fingerprintTLS membuka koneksi, mengirim ClientHello, membaca
// ServerHello, dan menghitung JA3S. Semua kegagalan jaringan/parse
// dikembalikan di res.Error (bukan panic).
func fingerprintTLS(ctx context.Context, host string, port int, versions []uint16, timeout time.Duration) tlsFPResult {
	res := tlsFPResult{Host: host, Port: port}
	addr := net.JoinHostPort(host, itoa(port))
	d := &net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		res.Error = "connect: " + sanitizeDetail(err.Error())
		return res
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	// SNI diisi hanya untuk nama (RFC 6066: IP literal dilarang di SNI).
	serverName := ""
	if net.ParseIP(host) == nil {
		serverName = host
	}
	hello, err := buildClientHello(serverName, versions)
	if err != nil {
		res.Error = "clienthello: " + err.Error()
		return res
	}
	if _, err := conn.Write(hello); err != nil {
		res.Error = "write: " + sanitizeDetail(err.Error())
		return res
	}

	sh, err := readServerHello(conn)
	if err != nil {
		res.Error = err.Error()
		return res
	}

	// JA3S: legacy_version,cipher,extensions (urutan diterima, sesuai
	// spesifikasi JA3S).
	var extIDs []string
	for _, e := range sh.Extensions {
		extIDs = append(extIDs, itoa(e.ID))
		res.Extensions = append(res.Extensions, tlsFPExt{ID: e.ID, Name: extName(e.ID), Len: len(e.Data)})
	}
	res.JA3SString = fmt.Sprintf("%d,%d,%s", sh.LegacyVersion, sh.Cipher, strings.Join(extIDs, "-"))
	sum := md5.Sum([]byte(res.JA3SString)) //nolint:gosec // JA3S memakai MD5 sesuai spesifikasi
	res.JA3S = hex.EncodeToString(sum[:])
	res.LegacyVersion = int(sh.LegacyVersion)
	res.CipherID = int(sh.Cipher)
	res.Cipher = tlsCipherName(sh.Cipher)
	res.HRR = sh.HRR
	res.Version = fpVersionName(sh)
	for _, e := range sh.Extensions {
		if e.ID == 0x0010 && len(e.Data) >= 3 { // ALPN
			// Body: 2-byte list len, lalu 1-byte len + protocol.
			n := int(e.Data[2])
			if 3+n <= len(e.Data) {
				res.ALPN = string(e.Data[3 : 3+n])
			}
		}
	}
	return res
}

// fpVersionName menentukan versi ternegosiasi: extension
// supported_versions (43) di ServerHello memuat versi final; fallback
// ke legacy_version.
func fpVersionName(sh *serverHelloMsg) string {
	for _, e := range sh.Extensions {
		if e.ID == 0x002b && len(e.Data) == 2 {
			return tlsVersionName(uint16(e.Data[0])<<8 | uint16(e.Data[1]))
		}
	}
	return tlsVersionName(sh.LegacyVersion)
}

// tlsCipherName nama cipher dari ID; fallback hex (ID GREASE/baru).
func tlsCipherName(id uint16) string {
	name := tls.CipherSuiteName(id)
	if name == "" || strings.HasPrefix(name, "0x") {
		return fmt.Sprintf("0x%04x", id)
	}
	return name
}

// ---------------------------------------------------------------- hello build

// buildClientHello merakit ClientHello minimal yang valid: SNI (opsional),
// supported_groups, ec_point_formats, signature_algorithms, ALPN,
// session_ticket, status_request, supported_versions, key_share x25519,
// extended_master_secret. Cukup untuk memancing ServerHello dari server
// TLS 1.2 maupun 1.3.
func buildClientHello(serverName string, versions []uint16) ([]byte, error) {
	var exts []byte
	addExt := func(id uint16, body []byte) {
		exts = append(exts, u16(id)...)
		exts = append(exts, u16(uint16(len(body)))...)
		exts = append(exts, body...)
	}

	if serverName != "" {
		// server_name_list: 2-byte len, type 0, 2-byte name len, name.
		sni := u16(uint16(len(serverName) + 3))
		sni = append(sni, 0)
		sni = append(sni, u16(uint16(len(serverName)))...)
		sni = append(sni, serverName...)
		addExt(0x0000, sni)
	}

	// supported_groups: x25519, secp256r1.
	groups := []byte{0x00, 0x04, 0x00, 0x1d, 0x00, 0x17}
	addExt(0x000a, groups)
	// ec_point_formats: uncompressed.
	addExt(0x000b, []byte{1, 0})
	// signature_algorithms (wajib di TLS 1.3): ecdsa_p256_sha256,
	// rsa_pss_rsae_sha256, rsa_pkcs1_sha256, ecdsa_p256_sha384, rsa_pss_sha384.
	sigs := []byte{0x00, 0x0a,
		0x04, 0x03, 0x08, 0x04, 0x04, 0x01, 0x05, 0x03, 0x08, 0x05}
	addExt(0x000d, sigs)
	// ALPN: h2, http/1.1.
	alpnList := []byte{2, 'h', '2', 8, 'h', 't', 't', 'p', '/', '1', '.', '1'}
	alpn := u16(uint16(len(alpnList)))
	alpn = append(alpn, alpnList...)
	addExt(0x0010, alpn)
	// session_ticket kosong (memicu echo ticket di sebagian server).
	addExt(0x0023, nil)
	// status_request (OCSP stapling).
	addExt(0x0005, []byte{1, 0, 0, 0, 0})
	// supported_versions: daftar versi yang ditawarkan.
	sv := []byte{byte(len(versions) * 2)}
	for _, v := range versions {
		sv = append(sv, u16(v)...)
	}
	addExt(0x002b, sv)
	// key_share: satu share x25519 (valid, bukan GREASE) supaya server
	// TLS 1.3 menjawab ServerHello final, bukan HelloRetryRequest.
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	pub := key.PublicKey().Bytes()
	ksEntry := u16(0x001d)
	ksEntry = append(ksEntry, u16(uint16(len(pub)))...)
	ksEntry = append(ksEntry, pub...)
	ks := u16(uint16(len(ksEntry)))
	ks = append(ks, ksEntry...)
	addExt(0x0033, ks)
	// extended_master_secret.
	addExt(0x0017, nil)

	var body []byte
	body = append(body, u16(0x0303)...) // legacy_version TLS1.2
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return nil, err
	}
	body = append(body, random...)
	body = append(body, 0) // session_id kosong
	// Cipher suites: TLS 1.3 (1301,1302,1303) + ECDHE AEAD 1.2.
	ciphers := []uint16{0x1301, 0x1302, 0x1303, 0xc02f, 0xc02b, 0xcca8, 0xcca9, 0xc030, 0xc02c}
	body = append(body, u16(uint16(len(ciphers)*2))...)
	for _, c := range ciphers {
		body = append(body, u16(c)...)
	}
	body = append(body, 1, 0) // compression: null
	body = append(body, u16(uint16(len(exts)))...)
	body = append(body, exts...)

	// Handshake header: type 1 + 3-byte length.
	hs := []byte{0x01, byte(len(body) >> 16), byte(len(body) >> 8), byte(len(body))}
	hs = append(hs, body...)
	// Record header: handshake(22), legacy record version 0x0301, len.
	rec := []byte{0x16, 0x03, 0x01, byte(len(hs) >> 8), byte(len(hs))}
	return append(rec, hs...), nil
}

// ---------------------------------------------------------------- hello parse

// tlsExt satu extension mentah.
type tlsExt struct {
	ID   int
	Data []byte
}

// serverHelloMsg hasil parse ServerHello (atau HelloRetryRequest).
type serverHelloMsg struct {
	LegacyVersion uint16
	Random        []byte
	SessionID     []byte
	Cipher        uint16
	Compression   byte
	Extensions    []tlsExt
	HRR           bool
}

// readServerHello membaca record-record TLS sampai pesan handshake
// pertama (ServerHello) lengkap. Alert → error yang menjelaskan.
func readServerHello(conn net.Conn) (*serverHelloMsg, error) {
	var hsBuf []byte
	for i := 0; i < tlsFPMaxRecords; i++ {
		var hdr [5]byte
		if _, err := io.ReadFull(conn, hdr[:]); err != nil {
			return nil, fmt.Errorf("read record: %s", sanitizeDetail(err.Error()))
		}
		typ := hdr[0]
		length := int(hdr[3])<<8 | int(hdr[4])
		if length <= 0 || length > 1<<15 {
			return nil, fmt.Errorf("panjang record tidak wajar: %d", length)
		}
		payload := make([]byte, length)
		if _, err := io.ReadFull(conn, payload); err != nil {
			return nil, fmt.Errorf("read payload: %s", sanitizeDetail(err.Error()))
		}
		switch typ {
		case 21: // alert
			return nil, fmt.Errorf("server mengirim alert: %s", alertName(payload))
		case 20: // change_cipher_spec (middlebox compat) — lewati
			continue
		case 22: // handshake
			hsBuf = append(hsBuf, payload...)
			if len(hsBuf) > tlsFPMaxBody {
				return nil, fmt.Errorf("handshake melebihi batas baca")
			}
			msg, err := parseFirstHandshake(hsBuf)
			if err != nil {
				return nil, err
			}
			if msg == nil {
				continue // pesan belum lengkap — baca record berikutnya
			}
			return msg, nil
		default:
			return nil, fmt.Errorf("record type %d tak terduga sebelum ServerHello", typ)
		}
	}
	return nil, fmt.Errorf("ServerHello tidak ditemukan dalam batas record")
}

// parseFirstHandshake mem-parse pesan handshake PERTAMA dari buffer.
// Return (nil, nil) bila pesan belum lengkap; error bila cacat.
func parseFirstHandshake(buf []byte) (*serverHelloMsg, error) {
	if len(buf) < 4 {
		return nil, nil
	}
	typ := buf[0]
	length := int(buf[1])<<16 | int(buf[2])<<8 | int(buf[3])
	if length == 0 || length > tlsFPMaxBody {
		return nil, fmt.Errorf("panjang handshake tidak wajar: %d", length)
	}
	if len(buf) < 4+length {
		return nil, nil // belum lengkap
	}
	if typ != 2 {
		return nil, fmt.Errorf("handshake type %d, ingin ServerHello (2)", typ)
	}
	return parseServerHello(buf[4 : 4+length])
}

// parseServerHello mem-parse body ServerHello (tanpa header handshake).
// Dipisah murni supaya bisa di-fuzz.
func parseServerHello(b []byte) (*serverHelloMsg, error) {
	sh := &serverHelloMsg{}
	if len(b) < 2+32+1 {
		return nil, fmt.Errorf("ServerHello terpotong (%d byte)", len(b))
	}
	sh.LegacyVersion = uint16(b[0])<<8 | uint16(b[1])
	sh.Random = append([]byte(nil), b[2:34]...)
	sh.HRR = len(sh.Random) == 32 && bytesEqual(sh.Random, hrrRandom)
	off := 34
	sidLen := int(b[off])
	off++
	if off+sidLen > len(b) {
		return nil, fmt.Errorf("session_id melampaui pesan")
	}
	sh.SessionID = append([]byte(nil), b[off:off+sidLen]...)
	off += sidLen
	if off+3 > len(b) {
		return nil, fmt.Errorf("ServerHello terpotong sebelum cipher")
	}
	sh.Cipher = uint16(b[off])<<8 | uint16(b[off+1])
	sh.Compression = b[off+2]
	off += 3
	if off == len(b) {
		return sh, nil // ServerHello tanpa extension (legal di TLS 1.0/1.1)
	}
	if off+2 > len(b) {
		return nil, fmt.Errorf("ServerHello terpotong di panjang extension")
	}
	extTotal := int(b[off])<<8 | int(b[off+1])
	off += 2
	if off+extTotal > len(b) {
		return nil, fmt.Errorf("blok extension melampaui pesan")
	}
	end := off + extTotal
	for off+4 <= end {
		id := int(b[off])<<8 | int(b[off+1])
		l := int(b[off+2])<<8 | int(b[off+3])
		off += 4
		if off+l > end {
			return nil, fmt.Errorf("extension %d melampaui blok", id)
		}
		sh.Extensions = append(sh.Extensions, tlsExt{ID: id, Data: b[off : off+l]})
		off += l
	}
	return sh, nil
}

// extName nama extension TLS yang lazim; fallback "ext_<id>".
func extName(id int) string {
	if n, ok := tlsExtNames[id]; ok {
		return n
	}
	return "ext_" + itoa(id)
}

var tlsExtNames = map[int]string{
	0:     "server_name",
	1:     "max_fragment_length",
	5:     "status_request",
	10:    "supported_groups",
	11:    "ec_point_formats",
	13:    "signature_algorithms",
	16:    "alpn",
	18:    "signed_certificate_timestamp",
	21:    "padding",
	22:    "encrypt_then_mac",
	23:    "extended_master_secret",
	27:    "compress_certificate",
	28:    "record_size_limit",
	35:    "session_ticket",
	41:    "pre_shared_key",
	42:    "early_data",
	43:    "supported_versions",
	44:    "cookie",
	45:    "psk_key_exchange_modes",
	49:    "post_handshake_auth",
	50:    "signature_algorithms_cert",
	51:    "key_share",
	65281: "renegotiation_info",
}

// alertName deskripsi alert TLS untuk pesan error yang berguna.
func alertName(payload []byte) string {
	if len(payload) < 2 {
		return "alert tidak lengkap"
	}
	desc := payload[1]
	names := map[byte]string{
		40: "handshake_failure", 70: "protocol_version", 71: "insufficient_security",
		80: "internal_error", 112: "unrecognized_name", 47: "illegal_parameter",
	}
	if n, ok := names[desc]; ok {
		return n
	}
	return "description " + itoa(int(desc))
}

// ---------------------------------------------------------------- util

func u16(v uint16) []byte { return []byte{byte(v >> 8), byte(v)} }

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func writeTLSFPArtifacts(workdir string, rows []tlsFPResult) ([]registry.ArtifactRef, error) {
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
		fmt.Fprintf(&txt, "%s:%d ja3s=%s version=%s cipher=%s alpn=%s hrr=%v\n",
			r.Host, r.Port, r.JA3S, r.Version, r.Cipher, r.ALPN, r.HRR)
	}
	txtPath := filepath.Join(workdir, "tls-fingerprint.txt")
	if err := os.WriteFile(txtPath, []byte(txt.String()), 0o644); err != nil {
		return nil, err
	}
	jsonlPath := filepath.Join(workdir, "tls-fingerprint.jsonl")
	if err := writeJSONL(jsonlPath, rows); err != nil {
		return nil, err
	}
	infoTxt, _ := os.Stat(txtPath)
	infoJSON, _ := os.Stat(jsonlPath)
	return []registry.ArtifactRef{
		{Name: "tls-fingerprint.txt", Kind: "text", Entries: int64(len(rows)), SizeBytes: fileSize(infoTxt)},
		{Name: "tls-fingerprint.jsonl", Kind: "jsonl", Entries: int64(len(rows)), SizeBytes: fileSize(infoJSON)},
	}, nil
}
