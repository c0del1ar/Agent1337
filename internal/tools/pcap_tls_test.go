package tools

// Test ekstraksi TLS offline: vektor JA3/JA3S yang dihitung manual,
// filter GREASE, record terpecah, dan artifact pcap_summary.

import (
	"bytes"
	"crypto/md5" //nolint:gosec // vektor JA3 memakai MD5
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

// ---- builder handshake ----

func tlsExtBytes(id uint16, body []byte) []byte {
	out := make([]byte, 4, 4+len(body))
	binary.BigEndian.PutUint16(out[0:2], id)
	binary.BigEndian.PutUint16(out[2:4], uint16(len(body)))
	return append(out, body...)
}

func tlsVec16(vals ...uint16) []byte {
	out := make([]byte, 2+2*len(vals))
	binary.BigEndian.PutUint16(out[0:2], uint16(2*len(vals)))
	for i, v := range vals {
		binary.BigEndian.PutUint16(out[2+2*i:4+2*i], v)
	}
	return out
}

// testClientHelloBody: cipher 1301/1302/c02f, extension
// 0-10-11-13-16-43-51-23, group 29/23, point format 0.
func testClientHelloBody(sni string, grease bool) []byte {
	var b []byte
	b = append(b, 0x03, 0x03)          // legacy_version TLS1.2
	b = append(b, make([]byte, 32)...) // random
	b = append(b, 0)                   // session_id kosong
	ciphers := []uint16{0x1301, 0x1302, 0xc02f}
	if grease {
		ciphers = append([]uint16{0x0a0a}, ciphers...)
	}
	b = append(b, tlsVec16(ciphers...)...)
	b = append(b, 1, 0) // compression: null

	var exts []byte
	sniBody := []byte{0, byte(3 + len(sni)), 0, 0, byte(len(sni))}
	sniBody = append(sniBody, sni...)
	exts = append(exts, tlsExtBytes(0x0000, sniBody)...)
	if grease {
		exts = append(exts, tlsExtBytes(0x1a1a, []byte{0})...)
	}
	groups := []uint16{0x001d, 0x0017}
	if grease {
		groups = append([]uint16{0x2a2a}, groups...)
	}
	exts = append(exts, tlsExtBytes(0x000a, tlsVec16(groups...))...)
	exts = append(exts, tlsExtBytes(0x000b, []byte{1, 0})...)
	exts = append(exts, tlsExtBytes(0x000d, tlsVec16(0x0403, 0x0804))...)
	exts = append(exts, tlsExtBytes(0x0010, []byte{0, 3, 2, 'h', '2'})...)
	exts = append(exts, tlsExtBytes(0x002b, []byte{4, 0x03, 0x04, 0x03, 0x03})...)
	exts = append(exts, tlsExtBytes(0x0033, []byte{0, 0})...)
	exts = append(exts, tlsExtBytes(0x0017, nil)...)
	b = append(b, byte(len(exts)>>8), byte(len(exts)))
	b = append(b, exts...)
	return b
}

// testServerHelloBody: TLS1.3 (supported_versions 0304), cipher c02f,
// extension 43-51-16, ALPN h2.
func testServerHelloBody() []byte {
	var b []byte
	b = append(b, 0x03, 0x03)
	b = append(b, make([]byte, 32)...)
	b = append(b, 0)             // session_id kosong
	b = append(b, 0xc0, 0x2f, 0) // cipher + compression

	var exts []byte
	exts = append(exts, tlsExtBytes(0x002b, []byte{0x03, 0x04})...)
	exts = append(exts, tlsExtBytes(0x0033, []byte{0x00, 0x1d, 0x00, 0x02, 0x01, 0x02})...)
	exts = append(exts, tlsExtBytes(0x0010, []byte{0, 3, 2, 'h', '2'})...)
	b = append(b, byte(len(exts)>>8), byte(len(exts)))
	b = append(b, exts...)
	return b
}

// tlsHandshakeRecord membungkus body jadi record handshake + header.
func tlsHandshakeRecord(hsType byte, body []byte) []byte {
	hs := make([]byte, 4, 4+len(body))
	hs[0] = hsType
	hs[1] = byte(len(body) >> 16)
	hs[2] = byte(len(body) >> 8)
	hs[3] = byte(len(body))
	hs = append(hs, body...)
	rec := []byte{0x16, 0x03, 0x01, byte(len(hs) >> 8), byte(len(hs))}
	return append(rec, hs...)
}

// ---- parser tests ----

func TestCaptureClientHelloJA3(t *testing.T) {
	body := testClientHelloBody("example.test", false)
	ch, ok := parseCaptureClientHello(body)
	if !ok {
		t.Fatal("ClientHello valid ditolak")
	}
	if ch.SNI != "example.test" {
		t.Errorf("SNI = %q", ch.SNI)
	}
	if got := ja3String(ch); got != "771,4865-4866-49199,0-10-11-13-16-43-51-23,29-23,0" {
		t.Fatalf("JA3 string = %q", got)
	}
	// MD5 dari string di atas, dihitung di luar test.
	if got := md5Hex(ja3String(ch)); got != "133c044c959beeef5f127f185874957b" {
		t.Errorf("JA3 = %s", got)
	}
}

func TestCaptureClientHelloGREASEFiltered(t *testing.T) {
	plain := testClientHelloBody("example.test", false)
	greased := testClientHelloBody("example.test", true)
	chPlain, ok := parseCaptureClientHello(plain)
	if !ok {
		t.Fatal("ClientHello polos ditolak")
	}
	chGrease, ok := parseCaptureClientHello(greased)
	if !ok {
		t.Fatal("ClientHello GREASE ditolak")
	}
	if ja3String(chGrease) != ja3String(chPlain) {
		t.Errorf("GREASE tidak difilter:\n plain  = %s\n grease = %s",
			ja3String(chPlain), ja3String(chGrease))
	}
}

func TestCaptureServerHelloJA3S(t *testing.T) {
	sh, err := parseServerHello(testServerHelloBody())
	if err != nil {
		t.Fatalf("ServerHello valid ditolak: %v", err)
	}
	if got := fpVersionName(sh); got != "TLS1.3" {
		t.Errorf("versi = %q", got)
	}
	if got := serverALPN(sh); got != "h2" {
		t.Errorf("ALPN = %q", got)
	}
	if got := ja3sHash(sh); got != "357c5dba0ff4cf53c98838cf9ed952d4" {
		t.Errorf("JA3S = %s", got)
	}
	if got := tlsCipherName(sh.Cipher); got != "TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256" {
		t.Errorf("cipher = %q", got)
	}
}

func TestParseTLSPayloadCountsHellos(t *testing.T) {
	st := newStats()
	parseTLSPayload(tlsHandshakeRecord(1, testClientHelloBody("example.test", false)), st)
	parseTLSPayload(tlsHandshakeRecord(2, testServerHelloBody()), st)

	if st.TLSClientHellos != 1 || st.TLSServerHellos != 1 {
		t.Fatalf("hellos = %d/%d", st.TLSClientHellos, st.TLSServerHellos)
	}
	if st.Protocols["TLS"] != 2 {
		t.Errorf("Protocols = %v", st.Protocols)
	}
	if st.TLSSNI["example.test"] != 1 {
		t.Errorf("SNI = %v", st.TLSSNI)
	}
	if st.TLSJA3["133c044c959beeef5f127f185874957b"] != 1 {
		t.Errorf("JA3 = %v", st.TLSJA3)
	}
	if st.TLSJA3S["357c5dba0ff4cf53c98838cf9ed952d4"] != 1 {
		t.Errorf("JA3S = %v", st.TLSJA3S)
	}
	if st.TLSVersions["TLS1.3"] != 1 || st.TLSALPN["h2"] != 1 {
		t.Errorf("versi/alpn = %v / %v", st.TLSVersions, st.TLSALPN)
	}
	if st.TLSMalformed != 0 {
		t.Errorf("malformed = %d", st.TLSMalformed)
	}
}

func TestParseTLSPayloadSplitSegmentSkipped(t *testing.T) {
	rec := tlsHandshakeRecord(1, testClientHelloBody("example.test", false))
	half := rec[:len(rec)/2]
	st := newStats()
	parseTLSPayload(half, st)
	if st.TLSClientHellos != 0 {
		t.Errorf("ClientHello terpecah dihitung: %d", st.TLSClientHellos)
	}
	if st.TLSMalformed != 0 {
		t.Errorf("record terpecah dianggap malformed: %d", st.TLSMalformed)
	}
}

func TestParseTLSPayloadMalformedNoPanic(t *testing.T) {
	cases := [][]byte{
		{0x16, 0x03, 0x01},                                     // header record terpotong
		{0x16, 0x03, 0x01, 0x00, 0x00},                         // panjang record 0
		{0x16, 0x03, 0x01, 0x7f, 0xff},                         // panjang melebihi data
		{0x16, 0x03, 0x01, 0x00, 0x04, 1, 0, 0, 0},             // handshake length 0
		{0x16, 0x03, 0x01, 0x00, 0x08, 1, 0, 0, 4, 0, 0, 0, 0}, // ClientHello body kosong
		append(tlsHandshakeRecord(1, testClientHelloBody("x", false))[:9], 0xff),
	}
	for i, c := range cases {
		st := newStats()
		parseTLSPayload(c, st) // tidak boleh panic
		if st.TLSClientHellos+st.TLSServerHellos > 0 {
			t.Errorf("kasus %d: handshake cacat dihitung (%d/%d)", i, st.TLSClientHellos, st.TLSServerHellos)
		}
	}
}

func TestSanitizeTLSString(t *testing.T) {
	if got := sanitizeTLSString("ok.test"); got != "ok.test" {
		t.Errorf("got %q", got)
	}
	if got := sanitizeTLSString("bad\x00\x1bname"); got != "bad??name" {
		t.Errorf("kontrol tidak dibersihkan: %q", got)
	}
	long := strings.Repeat("a", 400)
	if got := sanitizeTLSString(long); len(got) != 253 {
		t.Errorf("panjang = %d", len(got))
	}
}

func TestIsGREASE(t *testing.T) {
	for _, v := range []uint16{0x0a0a, 0x1a1a, 0x2a2a, 0x3a3a, 0xfafa} {
		if !isGREASE(v) {
			t.Errorf("0x%04x harus GREASE", v)
		}
	}
	for _, v := range []uint16{0x0000, 0x1301, 0xc02f, 0x0a0b} {
		if isGREASE(v) {
			t.Errorf("0x%04x bukan GREASE", v)
		}
	}
}

// ---- artifact test ----

// craftTLSPcap: classic pcap berisi ClientHello + ServerHello.
func craftTLSPcap() []byte {
	var buf bytes.Buffer
	g := make([]byte, 24)
	binary.LittleEndian.PutUint32(g[0:4], 0xa1b2c3d4)
	binary.LittleEndian.PutUint16(g[4:6], 2)
	binary.LittleEndian.PutUint16(g[6:8], 4)
	binary.LittleEndian.PutUint32(g[16:20], 65535)
	binary.LittleEndian.PutUint32(g[20:24], 1)
	buf.Write(g)

	writePkt := func(data []byte) {
		rec := make([]byte, 16)
		binary.LittleEndian.PutUint32(rec[8:12], uint32(len(data)))
		binary.LittleEndian.PutUint32(rec[12:16], uint32(len(data)))
		buf.Write(rec)
		buf.Write(data)
	}
	frame := func(src, dst [4]byte, sport, dport uint16, payload []byte) []byte {
		eth := make([]byte, 14)
		binary.BigEndian.PutUint16(eth[12:14], 0x0800)
		ip := make([]byte, 20)
		ip[0] = 0x45
		binary.BigEndian.PutUint16(ip[2:4], uint16(20+20+len(payload)))
		ip[8] = 64
		ip[9] = 6
		copy(ip[12:16], src[:])
		copy(ip[16:20], dst[:])
		tcp := make([]byte, 20)
		binary.BigEndian.PutUint16(tcp[0:2], sport)
		binary.BigEndian.PutUint16(tcp[2:4], dport)
		tcp[12] = 5 << 4
		tcp = append(tcp, payload...)
		return append(append(eth, ip...), tcp...)
	}

	client, server := [4]byte{10, 0, 0, 5}, [4]byte{10, 0, 0, 9}
	writePkt(frame(client, server, 49152, 443,
		tlsHandshakeRecord(1, testClientHelloBody("example.test", false))))
	writePkt(frame(server, client, 443, 49152,
		tlsHandshakeRecord(2, testServerHelloBody())))
	return buf.Bytes()
}

func TestPcapSummaryTLSArtifact(t *testing.T) {
	p := writeSample(t, "tls.pcap", craftTLSPcap())
	dir := t.TempDir()
	em := &collectEmitter{}
	if _, err := PcapSummary().Run(testCtx(), registry.Input{
		Params: map[string]any{"sample": p}, Workdir: dir,
	}, em); err != nil {
		t.Fatalf("run: %v", err)
	}

	var rep struct {
		TLS struct {
			ClientHellos int64 `json:"clientHellos"`
			ServerHellos int64 `json:"serverHellos"`
			Malformed    int64 `json:"malformed"`
			SNI          []kv  `json:"sni"`
			JA3          []kv  `json:"ja3"`
			JA3S         []kv  `json:"ja3s"`
			Versions     []kv  `json:"versions"`
			ALPN         []kv  `json:"alpn"`
		} `json:"tls"`
	}
	b, err := os.ReadFile(filepath.Join(dir, "pcap_summary.json"))
	if err != nil {
		t.Fatalf("baca artifact: %v", err)
	}
	if err := json.Unmarshal(b, &rep); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if rep.TLS.ClientHellos != 1 || rep.TLS.ServerHellos != 1 || rep.TLS.Malformed != 0 {
		t.Fatalf("tls counts = %+v", rep.TLS)
	}
	if len(rep.TLS.SNI) != 1 || rep.TLS.SNI[0].K != "example.test" {
		t.Errorf("SNI artifact = %+v", rep.TLS.SNI)
	}
	if len(rep.TLS.JA3) != 1 || rep.TLS.JA3[0].K != "133c044c959beeef5f127f185874957b" {
		t.Errorf("JA3 artifact = %+v", rep.TLS.JA3)
	}
	if len(rep.TLS.JA3S) != 1 || rep.TLS.JA3S[0].K != "357c5dba0ff4cf53c98838cf9ed952d4" {
		t.Errorf("JA3S artifact = %+v", rep.TLS.JA3S)
	}
	if len(rep.TLS.Versions) != 1 || rep.TLS.Versions[0].K != "TLS1.3" {
		t.Errorf("versi artifact = %+v", rep.TLS.Versions)
	}
	if len(rep.TLS.ALPN) != 1 || rep.TLS.ALPN[0].K != "h2" {
		t.Errorf("ALPN artifact = %+v", rep.TLS.ALPN)
	}

	states := map[string]int{}
	for _, r := range em.rows {
		states[r.State]++
	}
	for _, want := range []string{"tls_sni", "tls_ja3", "tls_ja3s"} {
		if states[want] != 1 {
			t.Errorf("row %s = %d, rows = %v", want, states[want], em.rows)
		}
	}
}

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s)) //nolint:gosec // vektor JA3 memakai MD5
	return hex.EncodeToString(sum[:])
}
