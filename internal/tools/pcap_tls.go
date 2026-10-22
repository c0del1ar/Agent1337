package tools

// pcap_tls — ekstraksi metadata TLS dari capture OFFLINE.
//
// Batasan yang disengaja: hanya handshake yang utuh dalam SATU segmen TCP
// (satu atau beberapa record berurutan). Tidak ada reassembly, jadi
// ClientHello yang terpecah antar segmen dilewati — bukan dianggap
// malformed. Tidak ada dekripsi; ServerHello tetap plaintext sampai
// EncryptedExtensions, jadi JA3S/versi/cipher terbaca.
//
// Yang dihasilkan:
//   - ClientHello → SNI, JA3 (legacy_version,ciphers,extensions,groups,
//     point_formats; nilai GREASE dibuang)
//   - ServerHello → JA3S, versi ternegosiasi, cipher, ALPN (TLS 1.2)
//
// Semua parser murni (tanpa I/O) supaya bisa diuji dengan vektor dan
// dijalankan dari fuzz target yang sama dengan parser pcap.

import (
	"crypto/md5" //nolint:gosec // JA3S memakai MD5 sesuai spesifikasi publiknya
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"
)

const (
	tlsRecordHandshake = 22
	tlsHandshakeClient = 1
	tlsHandshakeServer = 2
	tlsMaxHandshakeBuf = 1 << 16
)

// captureClientHello field yang dibutuhkan JA3 + SNI.
type captureClientHello struct {
	LegacyVersion uint16
	Ciphers       []uint16
	Extensions    []uint16
	Groups        []uint16
	PointFormats  []uint8
	SNI           string
}

// parseTLSPayload memeriksa payload TCP sebagai record TLS handshake.
// Dipanggil untuk setiap paket TCP; cek awal sangat murah sehingga paket
// non-TLS langsung kembali.
func parseTLSPayload(p []byte, st *pcapStats) {
	if len(p) < 5 || p[0] != tlsRecordHandshake || p[1] != 3 || p[2] > 4 {
		return
	}
	var hsBuf []byte
	for len(p) >= 5 {
		if p[0] != tlsRecordHandshake {
			return
		}
		recLen := int(binary.BigEndian.Uint16(p[3:5]))
		if recLen <= 0 || recLen > 1<<15 {
			st.TLSMalformed++
			return
		}
		if len(p) < 5+recLen {
			return // record terpecah antar segmen — tanpa reassembly
		}
		hsBuf = append(hsBuf, p[5:5+recLen]...)
		p = p[5+recLen:]
		if len(hsBuf) > tlsMaxHandshakeBuf {
			st.TLSMalformed++
			return
		}
		if len(hsBuf) < 4 {
			continue // handshake header belum lengkap — record berikutnya
		}
		msgLen := int(hsBuf[1])<<16 | int(hsBuf[2])<<8 | int(hsBuf[3])
		if msgLen <= 0 || msgLen > tlsMaxHandshakeBuf {
			st.TLSMalformed++
			return
		}
		if len(hsBuf) < 4+msgLen {
			continue // pesan belum lengkap — baca record berikutnya
		}
		switch hsBuf[0] {
		case tlsHandshakeClient:
			if ch, ok := parseCaptureClientHello(hsBuf[4 : 4+msgLen]); ok {
				st.TLSClientHellos++
				st.Protocols["TLS"]++
				st.tlsInc(&st.TLSSNI, sanitizeTLSString(ch.SNI))
				st.tlsInc(&st.TLSJA3, ja3Hash(ch))
				for _, c := range ch.Ciphers {
					if !isGREASE(c) {
						st.tlsInc(&st.TLSCiphers, tlsCipherName(c))
					}
				}
			} else {
				st.TLSMalformed++
			}
		case tlsHandshakeServer:
			if sh, err := parseServerHello(hsBuf[4 : 4+msgLen]); err == nil {
				st.TLSServerHellos++
				st.Protocols["TLS"]++
				st.tlsInc(&st.TLSJA3S, ja3sHash(sh))
				st.tlsInc(&st.TLSVersions, fpVersionName(sh))
				st.tlsInc(&st.TLSCiphers, tlsCipherName(sh.Cipher))
				st.tlsInc(&st.TLSALPN, sanitizeTLSString(serverALPN(sh)))
			} else {
				st.TLSMalformed++
			}
		default:
			// Handshake lain (Certificate, EncryptedExtensions, ...) tidak
			// relevan untuk triage metadata.
		}
		return // hanya pesan handshake pertama per arah
	}
}

// parseCaptureClientHello mem-parse body ClientHello (tanpa header
// handshake). Return false bila struktur tidak konsisten.
func parseCaptureClientHello(b []byte) (captureClientHello, bool) {
	var ch captureClientHello
	if len(b) < 2+32+1 {
		return ch, false
	}
	ch.LegacyVersion = binary.BigEndian.Uint16(b[0:2])
	off := 34 // legacy_version + random

	sidLen := int(b[off])
	off++
	if off+sidLen > len(b) {
		return ch, false
	}
	off += sidLen

	if off+2 > len(b) {
		return ch, false
	}
	csLen := int(binary.BigEndian.Uint16(b[off : off+2]))
	off += 2
	if csLen%2 != 0 || off+csLen > len(b) {
		return ch, false
	}
	for i := 0; i < csLen; i += 2 {
		ch.Ciphers = append(ch.Ciphers, binary.BigEndian.Uint16(b[off+i:off+i+2]))
	}
	off += csLen

	if off+1 > len(b) {
		return ch, false
	}
	compLen := int(b[off])
	off++
	if off+compLen > len(b) {
		return ch, false
	}
	off += compLen

	if off+2 > len(b) {
		return ch, true // ClientHello lama tanpa blok extension
	}
	extTotal := int(binary.BigEndian.Uint16(b[off : off+2]))
	off += 2
	if off+extTotal > len(b) {
		return ch, false
	}
	end := off + extTotal
	for off+4 <= end {
		id := binary.BigEndian.Uint16(b[off : off+2])
		l := int(binary.BigEndian.Uint16(b[off+2 : off+4]))
		off += 4
		if off+l > end {
			return ch, false
		}
		data := b[off : off+l]
		ch.Extensions = append(ch.Extensions, id)
		switch id {
		case 0x0000: // server_name
			if ch.SNI == "" {
				ch.SNI = parseSNIExtension(data)
			}
		case 0x000a: // supported_groups
			ch.Groups = append(ch.Groups, parseU16Vector(data)...)
		case 0x000b: // ec_point_formats
			if len(data) >= 1 && 1+int(data[0]) <= len(data) {
				for _, f := range data[1 : 1+int(data[0])] {
					ch.PointFormats = append(ch.PointFormats, f)
				}
			}
		}
		off += l
	}
	return ch, true
}

// parseSNIExtension mengambil host_name pertama dari server_name list.
func parseSNIExtension(b []byte) string {
	if len(b) < 2 {
		return ""
	}
	listLen := int(binary.BigEndian.Uint16(b[0:2]))
	if listLen == 0 || 2+listLen > len(b) {
		return ""
	}
	end := 2 + listLen
	off := 2
	for off+3 <= end {
		typ := b[off]
		nameLen := int(binary.BigEndian.Uint16(b[off+1 : off+3]))
		off += 3
		if off+nameLen > end {
			return ""
		}
		if typ == 0 { // host_name
			return string(b[off : off+nameLen])
		}
		off += nameLen
	}
	return ""
}

// parseU16Vector membaca vektor u16 ber-prefix panjang 2 byte.
func parseU16Vector(b []byte) []uint16 {
	if len(b) < 2 {
		return nil
	}
	n := int(binary.BigEndian.Uint16(b[0:2]))
	if n%2 != 0 || 2+n > len(b) {
		return nil
	}
	out := make([]uint16, 0, n/2)
	for i := 0; i < n; i += 2 {
		out = append(out, binary.BigEndian.Uint16(b[2+i:2+i+2]))
	}
	return out
}

// ja3String membentuk string JA3: versi,cipher,extension,group,format.
// Nilai GREASE dibuang dari cipher/extension/group sesuai spesifikasi.
func ja3String(ch captureClientHello) string {
	formats := make([]string, 0, len(ch.PointFormats))
	for _, f := range ch.PointFormats {
		formats = append(formats, itoa(int(f)))
	}
	return fmt.Sprintf("%d,%s,%s,%s,%s",
		ch.LegacyVersion,
		joinU16NoGREASE(ch.Ciphers),
		joinU16NoGREASE(ch.Extensions),
		joinU16NoGREASE(ch.Groups),
		strings.Join(formats, "-"))
}

func joinU16NoGREASE(vals []uint16) string {
	parts := make([]string, 0, len(vals))
	for _, v := range vals {
		if isGREASE(v) {
			continue
		}
		parts = append(parts, itoa(int(v)))
	}
	return strings.Join(parts, "-")
}

// ja3Hash = MD5 dari string JA3. Yang disimpan di artifact adalah hash
// (bukan string mentah) supaya bisa langsung dicocokkan dengan feed
// intel JA3 publik, dan supaya key map tidak membengkak.
func ja3Hash(ch captureClientHello) string {
	sum := md5.Sum([]byte(ja3String(ch))) //nolint:gosec // JA3 memakai MD5 sesuai spesifikasi
	return hex.EncodeToString(sum[:])
}

// isGREASE mengenali nilai GREASE 0x?a?a (RFC 8701) yang wajib
// diabaikan saat menghitung JA3.
func isGREASE(v uint16) bool {
	return v&0x0f0f == 0x0a0a && byte(v>>8) == byte(v)
}

// sanitizeTLSString membatasi panjang dan membersihkan byte non-printable
// dari nama yang berasal dari capture (SNI/ALPN). Tanpa ini, capture
// berbahaya bisa menyuntikkan kontrol karakter ke row UI.
func sanitizeTLSString(s string) string {
	if s == "" {
		return ""
	}
	if len(s) > 253 {
		s = s[:253]
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x20 && c < 0x7f {
			b.WriteByte(c)
		} else {
			b.WriteByte('?')
		}
	}
	return b.String()
}

// ja3sHash menghitung JA3S = MD5(legacy_version,cipher,extensions) dari
// ServerHello. GREASE dibuang sesuai spesifikasi.
func ja3sHash(sh *serverHelloMsg) string {
	exts := make([]string, 0, len(sh.Extensions))
	for _, e := range sh.Extensions {
		if isGREASE(uint16(e.ID)) {
			continue
		}
		exts = append(exts, itoa(e.ID))
	}
	s := fmt.Sprintf("%d,%d,%s", sh.LegacyVersion, sh.Cipher, strings.Join(exts, "-"))
	sum := md5.Sum([]byte(s)) //nolint:gosec // JA3S memakai MD5 sesuai spesifikasi
	return hex.EncodeToString(sum[:])
}

// serverALPN mengambil protokol pertama dari extension ALPN ServerHello.
// TLS 1.3 mengirim ALPN di EncryptedExtensions, jadi biasanya kosong.
func serverALPN(sh *serverHelloMsg) string {
	for _, e := range sh.Extensions {
		if e.ID != 0x0010 || len(e.Data) < 3 {
			continue
		}
		n := int(e.Data[2])
		if 3+n <= len(e.Data) {
			return string(e.Data[3 : 3+n])
		}
	}
	return ""
}
