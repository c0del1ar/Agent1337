package tools

import (
	"context"
	"encoding/binary"
	"net"
	"testing"
	"time"
)

// fakeSMB2Server membaca satu NEGOTIATE dan membalas dengan NEGOTIATE Response
// yang setiap field-nya dikontrol penuh, sesuai MS-SMB2 §2.2.3.
type smb2Response struct {
	dialect   uint16 // DialectRevision
	security  uint16 // SecurityMode
	capabilit uint32 // Capabilities
	guid      [16]byte
}

func serveFakeSMB2(t *testing.T, resp smb2Response) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { ln.Close() })

	done := make(chan struct{})
	t.Cleanup(func() { <-done })

	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

		// Request: NBSS(4) + header(64) + body(36) + 5 dialek(10) = 114.
		req := make([]byte, 114)
		if _, err := readFull(conn, req); err != nil {
			return
		}

		body := make([]byte, 72)
		binary.LittleEndian.PutUint16(body[0:], 65) // StructureSize
		binary.LittleEndian.PutUint16(body[2:], resp.security)
		binary.LittleEndian.PutUint16(body[4:], resp.dialect)
		binary.LittleEndian.PutUint16(body[6:], 0) // NegotiateContextCount
		copy(body[8:24], resp.guid[:])
		binary.LittleEndian.PutUint32(body[24:], resp.capabilit)

		hdr := make([]byte, 64)
		binary.LittleEndian.PutUint32(hdr[0:], 0xFE534D42) // ProtocolId
		hdr[4] = 64                                        // StructureSize
		hdr[6] = 0                                         // NEGOTIATE
		binary.LittleEndian.PutUint32(hdr[20:], 1)         // MessageID

		msg := append(append(append([]byte{}, hdr...), body...), make([]byte, 0)...)
		nbss := make([]byte, 4)
		binary.BigEndian.PutUint32(nbss, uint32(len(msg)))
		_, _ = conn.Write(append(nbss, msg...))
	}()

	return ln.Addr().(*net.TCPAddr).Port
}

// readFull = io.ReadFull tanpa import io di file test.
func readFull(c net.Conn, b []byte) (int, error) {
	got := 0
	for got < len(b) {
		n, err := c.Read(b[got:])
		got += n
		if err != nil {
			return got, err
		}
	}
	return got, nil
}

// TestSmbNegotiateProbeParsesResponseFields adalah regression test untuk
// offset parse di smbNegotiateProbe. Server mengirim nilai yang sangat
// berbeda per field supaya field yang salah offset akan terlihat.
func TestSmbNegotiateProbeParsesResponseFields(t *testing.T) {
	guid := [16]byte{0xDE, 0xAD, 0xBE, 0xEF, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0x11}
	cases := []struct {
		name        string
		resp        smb2Response
		wantDialect string
		wantSigning bool
		wantEncrypt bool
	}{
		{
			// DialectRevision 0x0311 (3.1.1), SecurityMode 0 (no signing),
			// Capabilities 0. GUID bytes are 0xDEADBEEF — high bit set, so
			// if caps were read from the GUID, encryption would come out true.
			name:        "3.1.1 tanpa signing tanpa encryption",
			resp:        smb2Response{dialect: 0x0311, security: 0x0000, capabilit: 0x00000000, guid: guid},
			wantDialect: "3.1.1", wantSigning: false, wantEncrypt: false,
		},
		{
			name:        "3.0.2 signing wajib tanpa encryption",
			resp:        smb2Response{dialect: 0x0302, security: 0x0002, capabilit: 0x00000000, guid: guid},
			wantDialect: "3.0.2", wantSigning: true, wantEncrypt: false,
		},
		{
			name:        "2.0.2 dengan encryption capability",
			resp:        smb2Response{dialect: 0x0202, security: 0x0000, capabilit: 0x00000001, guid: guid},
			wantDialect: "2.0.2", wantSigning: false, wantEncrypt: true,
		},
		{
			name:        "dialect tidak dikenal tetap hex",
			resp:        smb2Response{dialect: 0x0999, security: 0x0003, capabilit: 0x00000001, guid: guid},
			wantDialect: "0x0999", wantSigning: true, wantEncrypt: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := serveFakeSMB2(t, tc.resp)
			probe, err := smbNegotiateProbe(context.Background(), "127.0.0.1", port, 5*time.Second)
			if err != nil {
				t.Fatalf("smbNegotiateProbe: %v", err)
			}
			if probe.Dialect != tc.wantDialect {
				t.Errorf("Dialect = %q, ingin %q", probe.Dialect, tc.wantDialect)
			}
			if probe.Signing != tc.wantSigning {
				t.Errorf("Signing = %v, ingin %v", probe.Signing, tc.wantSigning)
			}
			if probe.Encryption != tc.wantEncrypt {
				t.Errorf("Encryption = %v, ingin %v", probe.Encryption, tc.wantEncrypt)
			}
		})
	}
}

// TestSmbNegotiateProbeRejectsNonSMB2 memastikan guard protocol-id bekerja:
// port yang bukan SMB harus ditolak, bukan di-parse jadi angka acak.
func TestSmbNegotiateProbeRejectsNonSMB2(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		buf := make([]byte, 114)
		_, _ = readFull(conn, buf)
		// 140 byte junk: valid NBS length, wrong protocol id.
		junk := make([]byte, 140)
		_, _ = conn.Write(junk)
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	if _, err := smbNegotiateProbe(context.Background(), "127.0.0.1", port, 5*time.Second); err == nil {
		t.Error("smbNegotiateProbe menerima balasan non-SMB2")
	}
}

// TestSmbNegotiateProbeConnectFailure: port tertutup harus error, bukan panic.
func TestSmbNegotiateProbeConnectFailure(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close() // port bebas sekarang → connection refused

	if _, err := smbNegotiateProbe(context.Background(), "127.0.0.1", port, 2*time.Second); err == nil {
		t.Error("smbNegotiateProbe tidak error saat connect gagal")
	}
}

// TestSmbDialectName menutupi seluruh tabel plus fallback.
func TestSmbDialectName(t *testing.T) {
	cases := map[uint16]string{
		0x0200: "SMB 1.0 (via 2.0.2 probe? dokumen SMB1)",
		0x0202: "2.0.2",
		0x0210: "2.1",
		0x0300: "3.0",
		0x0302: "3.0.2",
		0x0311: "3.1.1",
		0x0FFF: "0x0fff",
		0x0000: "0x0000",
	}
	for d, want := range cases {
		if got := smbDialectName(d); got != want {
			t.Errorf("smbDialectName(0x%04x) = %q, ingin %q", d, got, want)
		}
	}
	// Semua dialek yang di-offer harus punya nama (tidak jatuh ke hex).
	for _, d := range []uint16{0x0202, 0x0210, 0x0300, 0x0302, 0x0311} {
		if got := smbDialectName(d); got == "" || len(got) > 4 && got[0] == '0' && got[1] == 'x' {
			t.Errorf("dialek yang di-offer 0x%04x kembali ke hex: %q", d, got)
		}
	}
}
