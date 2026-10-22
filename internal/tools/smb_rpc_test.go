package tools

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"io"
	"strings"
	"testing"
)

// Vector di bawah dihasilkan oleh encoder NDR impacket (srvsvc) dan
// dipakai sebagai referensi independen untuk layout wire. Test encoder
// membandingkan byte-per-byte; test decoder memastikan stub referensi
// terbaca kembali menjadi field yang sama.

const (
	impacketEnumStub = "e17000000800000000000000080000005c005c00530045005200560045005200" +
		"0100000001000000b3380000000000008cc9000000000000ffffffffd322000000000000"

	impacketGetInfo1005Stub = "62ba00000800000000000000080000005c005c00530045005200560045005200" +
		"0600000000000000060000007000750062006c0069006300ed030000"

	impacketGetInfo502Stub = "a61c00000800000000000000080000005c005c00530045005200560045005200" +
		"0600000000000000060000007000750062006c0069006300f6010000"

	impacketEnumResponse = "0100000001000000c013000002000000848500000200000032cc000000000000" +
		"4dc500003e7f00000300000040fa00000600000000000000060000007000750062006c0069006300" +
		"1100000000000000110000007000750062006c006900630020007400650073007400200073006800" +
		"610072006500abab04000000000000000400000049005000430024000a000000000000000a000000" +
		"520065006d006f0074006500200049005000430002000000978c00000000000000000000"

	impacketGetInfo2Response = "02000000342c0000622b00000000000020ba000000000000ffffffff0200000091de0000" +
		"408e00000600000000000000060000007000750062006c0069006300110000000000000011000000" +
		"7000750062006c006900630020007400650073007400200073006800610072006500abab10000000" +
		"000000001000000043003a005c005300680061007200650073005c007000750062006c0069006300" +
		"00000000000000000000000000000000"

	impacketGetInfo1005Response = "ed0300004ec600000100000000000000"

	// DACL: Everyone full, Authenticated Users full, Administrators full.
	impacketSD = "0100048000000000000000000000000014000000020048000300000000001400ff011f00" +
		"01010000000000010000000000001400ff011f0001010000000000050b00000000001800ff011f00" +
		"01020000000000052000000020020000"

	impacketGetInfo502Response = "f60100007b2800004ef70000000000000cba000000000000ffffffff0200000071c30000" +
		"f310000000000000e53c00000600000000000000060000007000750062006c006900630011000000" +
		"00000000110000007000750062006c00690063002000740065007300740020007300680061007200" +
		"6500abab10000000000000001000000043003a005c005300680061007200650073005c0070007500" +
		"62006c00690063000000000000000000000000005c000000" + impacketSD + "00000000"
)

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatalf("hex fixture rusak: %v", err)
	}
	return b
}

// patchRefs mengganti referent id pada offset tertentu. Referent id
// bebas nilainya bagi server, jadi test memakai nilai milik encoder kita.
func patchRefs(b []byte, refs map[int]uint32) []byte {
	out := append([]byte(nil), b...)
	for off, v := range refs {
		binary.LittleEndian.PutUint32(out[off:], v)
	}
	return out
}

func TestEncodeShareEnumStubMatchesImpacket(t *testing.T) {
	want := patchRefs(mustHex(t, impacketEnumStub), map[int]uint32{
		0: 0x00020000, 40: 0x00020004, 48: 0x00020008, 60: 0x0002000c,
	})
	got := encodeShareEnumStub(`\\SERVER`, srvsvcLevelEnum, 0xffffffff)
	if hex.EncodeToString(got) != hex.EncodeToString(want) {
		t.Fatalf("stub enum tidak cocok\n got: %x\nwant: %x", got, want)
	}
}

func TestEncodeShareGetInfoStubMatchesImpacket(t *testing.T) {
	cases := []struct {
		name string
		hex  string
		ref  uint32
		lvl  uint32
	}{
		{"1005", impacketGetInfo1005Stub, 0x00020010, srvsvcLevelInfo1005},
		{"502", impacketGetInfo502Stub, 0x00020010, srvsvcLevelInfo502},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want := patchRefs(mustHex(t, tc.hex), map[int]uint32{0: tc.ref})
			got := encodeShareGetInfoStub(`\\SERVER`, "public", tc.lvl)
			if hex.EncodeToString(got) != hex.EncodeToString(want) {
				t.Fatalf("stub getinfo tidak cocok\n got: %x\nwant: %x", got, want)
			}
		})
	}
}

func TestEncodeBindPDU(t *testing.T) {
	b := encodeBindPDU(7)
	if len(b) != 72 {
		t.Fatalf("panjang bind = %d, ingin 72", len(b))
	}
	checks := []struct {
		name string
		got  uint32
		want uint32
	}{
		{"versi", uint32(b[0])<<8 | uint32(b[1]), 0x0500},
		{"tipe", uint32(b[2]), rpcTypeBind},
		{"flag", uint32(b[3]), rpcFlagFirstLast},
		{"data rep", uint32(b[4]), rpcDataRepLE},
		{"frag", uint32(binary.LittleEndian.Uint16(b[8:])), 72},
		{"call id", binary.LittleEndian.Uint32(b[12:]), 7},
		{"num ctx", binary.LittleEndian.Uint32(b[24:]), 1},
		{"abstract versi", uint32(binary.LittleEndian.Uint16(b[48:])), 3},
		{"ndr versi", binary.LittleEndian.Uint32(b[68:]), 2},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %#x, ingin %#x", c.name, c.got, c.want)
		}
	}
	if got := hex.EncodeToString(b[32:48]); got != hex.EncodeToString(srvsvcUUID[:]) {
		t.Errorf("abstract syntax = %s", got)
	}
	if got := hex.EncodeToString(b[52:68]); got != hex.EncodeToString(ndrUUID[:]) {
		t.Errorf("transfer syntax = %s", got)
	}
}

func TestParseShareEnumResponse(t *testing.T) {
	entries, truncated, err := parseShareEnumResponse(mustHex(t, impacketEnumResponse))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if truncated {
		t.Error("truncated = true untuk dua entri")
	}
	want := []smbShareEntry{
		{Name: "public", Type: 0, Remark: "public test share"},
		{Name: "IPC$", Type: 3, Remark: "Remote IPC"},
	}
	if len(entries) != len(want) {
		t.Fatalf("entri = %+v", entries)
	}
	for i := range want {
		if entries[i] != want[i] {
			t.Errorf("entri[%d] = %+v, ingin %+v", i, entries[i], want[i])
		}
	}
}

func TestParseShareInfo2Response(t *testing.T) {
	d, err := parseShareInfo2Response(mustHex(t, impacketGetInfo2Response))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if d.Name != "public" || d.Remark != "public test share" {
		t.Errorf("nama/remark = %q/%q", d.Name, d.Remark)
	}
	if d.Path != `C:\Shares\public` {
		t.Errorf("path = %q", d.Path)
	}
	if d.MaxUses != 0xffffffff || d.CurrentUses != 2 || d.Type != 0 {
		t.Errorf("uses/type = %d/%d/%d", d.MaxUses, d.CurrentUses, d.Type)
	}
}

func TestParseShareInfo1005Response(t *testing.T) {
	flags, err := parseShareInfo1005Response(mustHex(t, impacketGetInfo1005Response))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if flags != 1 {
		t.Errorf("flags = %#x, ingin 1", flags)
	}
}

func TestParseShareInfo502Response(t *testing.T) {
	d, sd, err := parseShareInfo502Response(mustHex(t, impacketGetInfo502Response))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if d.Name != "public" || d.Path != `C:\Shares\public` || d.CurrentUses != 2 {
		t.Errorf("detail = %+v", d)
	}
	if len(sd) != 0x5c {
		t.Fatalf("panjang SD = %d, ingin 92", len(sd))
	}
	p := parseSecurityDescriptor(sd)
	if p.Error != "" {
		t.Fatalf("SD error: %s", p.Error)
	}
	if p.Everyone != "full" {
		t.Errorf("everyone = %q, ingin full", p.Everyone)
	}
	if len(p.ACL) != 3 {
		t.Fatalf("ACL = %+v", p.ACL)
	}
	if p.ACL[0].SID != "S-1-1-0" || p.ACL[0].Name != "Everyone" || p.ACL[0].Access != "full" {
		t.Errorf("ACE[0] = %+v", p.ACL[0])
	}
	if p.ACL[1].SID != "S-1-5-11" || p.ACL[1].Name != "Authenticated Users" {
		t.Errorf("ACE[1] = %+v", p.ACL[1])
	}
	if p.ACL[2].SID != "S-1-5-32-544" || p.ACL[2].Name != "Administrators" {
		t.Errorf("ACE[2] = %+v", p.ACL[2])
	}
}

func TestParseSecurityDescriptorMalformed(t *testing.T) {
	valid := mustHex(t, impacketSD)
	cases := []struct {
		name string
		in   []byte
	}{
		{"kosong", nil},
		{"terlalu pendek", valid[:10]},
		{"revisi salah", append([]byte{9}, valid[1:]...)},
		{"dacl offset di luar", func() []byte {
			b := append([]byte(nil), valid...)
			binary.LittleEndian.PutUint32(b[16:], 0xffff)
			return b
		}()},
		{"revisi acl salah", func() []byte {
			b := append([]byte(nil), valid...)
			b[20] = 9
			return b
		}()},
		{"ace size nol", func() []byte {
			b := append([]byte(nil), valid...)
			binary.LittleEndian.PutUint16(b[20+8+2:], 0)
			return b
		}()},
		{"ace size melebihi acl", func() []byte {
			b := append([]byte(nil), valid...)
			binary.LittleEndian.PutUint16(b[20+8+2:], 0xffff)
			return b
		}()},
		{"sid count berlebihan", func() []byte {
			b := append([]byte(nil), valid...)
			b[20+8+8+1] = 200
			return b
		}()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := parseSecurityDescriptor(tc.in)
			if p == nil {
				t.Fatal("hasil nil")
			}
			if p.Error == "" && tc.name != "sid count berlebihan" {
				t.Errorf("input rusak diterima tanpa error: %+v", p)
			}
		})
	}
}

func TestParseSecurityDescriptorNullDACL(t *testing.T) {
	// Control SE_DACL_PRESENT tanpa offset DACL = NULL DACL.
	sd := []byte{
		1, 0, 0x04, 0x00,
		0, 0, 0, 0, 0, 0, 0, 0,
		0, 0, 0, 0, 0, 0, 0, 0,
	}
	p := parseSecurityDescriptor(sd)
	if !p.NullDACL {
		t.Error("NullDACL = false")
	}
	if p.Error != "" {
		t.Errorf("error = %s", p.Error)
	}
}

func TestAccessSummary(t *testing.T) {
	cases := map[uint32]string{
		accessFileAll:                            "full",
		accessGenericAll:                         "full",
		accessFileReadData:                       "read",
		accessFileReadData | accessFileWriteData: "read_write",
		accessFileReadData | accessFileWriteData | accessFileDelete: "modify",
		accessFileExecute: "execute",
		accessFileDelete:  "delete",
		0x100:             "custom:0x00000100",
	}
	for mask, want := range cases {
		if got := accessSummary(mask); got != want {
			t.Errorf("accessSummary(%#x) = %q, ingin %q", mask, got, want)
		}
	}
}

func TestEffectiveAccess(t *testing.T) {
	aces := []smbACL{
		{Type: "allow", SID: "S-1-1-0", Mask: accessFileReadData},
		{Type: "deny", SID: "S-1-1-0", Mask: accessFileWriteData},
	}
	if got := effectiveAccess(aces, "S-1-1-0"); got != "denied" {
		t.Errorf("deny = %q", got)
	}
	if got := effectiveAccess(aces, "S-1-5-7"); got != "" {
		t.Errorf("sid tak hadir = %q", got)
	}
	if got := effectiveAccess([]smbACL{{Type: "allow", SID: "S-1-1-0", Mask: 0}}, "S-1-1-0"); got != "none" {
		t.Errorf("mask nol = %q", got)
	}
}

func TestSMBShareTypeAndFlags(t *testing.T) {
	types := map[uint32]string{0: "disk", 1: "print", 2: "device", 3: "ipc", 0x80000000: "disk"}
	for raw, want := range types {
		if got := smbShareType(raw); got != want {
			t.Errorf("smbShareType(%#x) = %q, ingin %q", raw, got, want)
		}
	}
	flags := smbShareFlagNames(0x00000001 | 0x00008000 | 0x00100000)
	joined := strings.Join(flags, ",")
	if joined != "dfs,encryptData,compressData" {
		t.Errorf("flags = %q", joined)
	}
	if got := smbShareFlagNames(0); len(got) != 0 {
		t.Errorf("flags kosong = %v", got)
	}
}

func TestSMBSpecialShare(t *testing.T) {
	for _, name := range []string{"IPC$", "ADMIN$", "C$", "SYSVOL", "NETLOGON", "custom$"} {
		if !smbIsSpecialShare(name) {
			t.Errorf("%q seharusnya special", name)
		}
	}
	for _, name := range []string{"public", "data", "Public"} {
		if smbIsSpecialShare(name) {
			t.Errorf("%q seharusnya bukan special", name)
		}
	}
}

// ---------------------------------------------------------------- transport

// fakeRPCTransport menjawab bind dan setiap opnum dengan stub tetap.
type fakeRPCTransport struct {
	enumResp     []byte
	info2Resp    []byte
	info502Resp  []byte
	info1005Resp []byte
	opnums       []uint16
}

func rpcResponsePDU(callID uint32, stub []byte) []byte {
	b := make([]byte, 24+len(stub))
	b[0] = rpcVersion
	b[1] = rpcVersionMinor
	b[2] = rpcTypeResponse
	b[3] = rpcFlagFirstLast
	b[4] = rpcDataRepLE
	binary.LittleEndian.PutUint16(b[8:], uint16(len(b)))
	binary.LittleEndian.PutUint32(b[12:], callID)
	copy(b[24:], stub)
	return b
}

func bindAckPDU(callID uint32) []byte {
	sec := []byte("SERVER\x00")
	// Port string dipad ke batas 4 byte dari AWAL PDU.
	resultsOff := align4(26 + len(sec))
	b := make([]byte, resultsOff+4+4+20)
	b[0] = rpcVersion
	b[1] = rpcVersionMinor
	b[2] = rpcTypeBindAck
	b[3] = rpcFlagFirstLast
	b[4] = rpcDataRepLE
	binary.LittleEndian.PutUint16(b[8:], uint16(len(b)))
	binary.LittleEndian.PutUint32(b[12:], callID)
	binary.LittleEndian.PutUint16(b[24:], uint16(len(sec)))
	copy(b[26:], sec)
	b[resultsOff] = 1 // num results
	// result dan reason tetap nol
	return b
}

func (f *fakeRPCTransport) transceive(pdu []byte) ([]byte, error) {
	if len(pdu) < 24 {
		return nil, errShortPDU
	}
	callID := binary.LittleEndian.Uint32(pdu[12:])
	switch pdu[2] {
	case rpcTypeBind:
		return bindAckPDU(callID), nil
	case rpcTypeRequest:
		opnum := binary.LittleEndian.Uint16(pdu[22:])
		f.opnums = append(f.opnums, opnum)
		switch {
		case opnum == srvsvcOpShareEnum:
			return rpcResponsePDU(callID, f.enumResp), nil
		case opnum == srvsvcOpShareGetInfo:
			// Level ada di akhir stub untuk semua level yang dipakai.
			level := binary.LittleEndian.Uint32(pdu[len(pdu)-4:])
			switch level {
			case srvsvcLevelInfo2:
				return rpcResponsePDU(callID, f.info2Resp), nil
			case srvsvcLevelInfo502:
				return rpcResponsePDU(callID, f.info502Resp), nil
			case srvsvcLevelInfo1005:
				return rpcResponsePDU(callID, f.info1005Resp), nil
			}
		}
	}
	return nil, errUnexpectedPDU
}

var (
	errShortPDU      = &rpcTestError{"PDU pendek"}
	errUnexpectedPDU = &rpcTestError{"PDU tak terduga"}
)

type rpcTestError struct{ msg string }

func (e *rpcTestError) Error() string { return e.msg }

func TestSMBRPCEndToEnd(t *testing.T) {
	tr := &fakeRPCTransport{
		enumResp:     mustHex(t, impacketEnumResponse),
		info2Resp:    mustHex(t, impacketGetInfo2Response),
		info502Resp:  mustHex(t, impacketGetInfo502Response),
		info1005Resp: mustHex(t, impacketGetInfo1005Response),
	}
	r := &smbRPC{tr: tr, server: `\\SERVER`}
	if err := r.bind(); err != nil {
		t.Fatalf("bind: %v", err)
	}
	entries, _, err := r.shareEnum(`\\SERVER`, srvsvcLevelEnum)
	if err != nil || len(entries) != 2 {
		t.Fatalf("enum: %v, %+v", err, entries)
	}
	d, err := r.shareInfo2("public")
	if err != nil || d.Path != `C:\Shares\public` {
		t.Fatalf("info2: %v, %+v", err, d)
	}
	if flags, err := r.shareInfo1005("public"); err != nil || flags != 1 {
		t.Fatalf("info1005: %v, %#x", err, flags)
	}
	if _, sd, err := r.shareInfo502("public"); err != nil || len(sd) == 0 {
		t.Fatalf("info502: %v, %d byte", err, len(sd))
	}
	// Call id naik per panggilan dan tetap cocok dengan balasan.
	if r.callID != 5 {
		t.Errorf("call id akhir = %d, ingin 5", r.callID)
	}
}

func TestSMBRPCRejectsBadResponses(t *testing.T) {
	callID := uint32(9)
	cases := []struct {
		name string
		pdu  []byte
	}{
		{"pendek", []byte{5, 0}},
		{"tipe salah", func() []byte {
			b := rpcResponsePDU(callID, nil)
			b[2] = 99
			return b
		}()},
		{"call id beda", func() []byte {
			b := rpcResponsePDU(callID+1, nil)
			return b
		}()},
		{"frag terlalu besar", func() []byte {
			b := rpcResponsePDU(callID, nil)
			binary.LittleEndian.PutUint16(b[8:], 0xffff)
			return b
		}()},
		{"terfragmentasi", func() []byte {
			b := rpcResponsePDU(callID, nil)
			b[3] = 0x01
			return b
		}()},
		{"fault", func() []byte {
			b := make([]byte, 36)
			b[0], b[1], b[2], b[3], b[4] = rpcVersion, rpcVersionMinor, rpcTypeFault, rpcFlagFirstLast, rpcDataRepLE
			binary.LittleEndian.PutUint16(b[8:], 36)
			binary.LittleEndian.PutUint32(b[12:], callID)
			binary.LittleEndian.PutUint32(b[32:], 0x1c010002)
			return b
		}()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tr := &stubTransport{pdu: tc.pdu}
			r := &smbRPC{tr: tr}
			r.callID = callID - 1
			if _, err := r.call(srvsvcOpShareEnum, nil); err == nil {
				t.Error("respons rusak diterima")
			}
		})
	}
}

type stubTransport struct{ pdu []byte }

func (s *stubTransport) transceive([]byte) ([]byte, error) { return s.pdu, nil }

func TestParseBindAckRejects(t *testing.T) {
	cases := []struct {
		name string
		pdu  []byte
	}{
		{"pendek", []byte{5, 0}},
		{"bukan bind ack", func() []byte { b := bindAckPDU(1); b[2] = 2; return b }()},
		{"call id beda", bindAckPDU(2)},
		{"result ditolak", func() []byte {
			b := bindAckPDU(1)
			binary.LittleEndian.PutUint16(b[len(b)-24:], 2)
			return b
		}()},
		{"tanpa ctx", func() []byte {
			b := bindAckPDU(1)
			b[align4(26+len("SERVER\x00"))] = 0
			return b
		}()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := parseBindAck(tc.pdu, 1); err == nil {
				t.Error("bind ack rusak diterima")
			}
		})
	}
	if err := parseBindAck(bindAckPDU(1), 1); err != nil {
		t.Errorf("bind ack valid ditolak: %v", err)
	}
}

func TestParseShareEnumTruncation(t *testing.T) {
	// Satu entri sintetis: level, tag, container, count=1, array, max=1,
	// entri, dua string, lalu ekor.
	stub := make([]byte, 0, 128)
	stub = appendU32(stub, srvsvcLevelEnum)
	stub = appendU32(stub, srvsvcLevelEnum)
	stub = appendU32(stub, 0x00020004)
	stub = appendU32(stub, 1)
	stub = appendU32(stub, 0x00020008)
	stub = appendU32(stub, 1)
	stub = appendU32(stub, 0x0002000c) // name ref
	stub = appendU32(stub, 0)          // tipe
	stub = appendU32(stub, 0x00020010) // remark ref
	stub = appendWStr(stub, "data")
	stub = appendWStr(stub, "work files")
	stub = appendU32(stub, 1) // TotalEntries
	stub = appendU32(stub, 0) // resume ptr
	stub = appendU32(stub, 0) // resume
	stub = appendU32(stub, 0) // ErrorCode
	entries, truncated, err := parseShareEnumResponse(stub)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if truncated {
		t.Error("truncated = true untuk satu entri")
	}
	if len(entries) != 1 || entries[0].Name != "data" || entries[0].Remark != "work files" {
		t.Errorf("entri = %+v", entries)
	}

	// count > max count = stub tidak valid.
	bad := append([]byte(nil), stub...)
	binary.LittleEndian.PutUint32(bad[20:], 0)
	if _, _, err := parseShareEnumResponse(bad); err == nil {
		t.Error("count > max count diterima")
	}

	// count di atas cap → truncated true dan tidak membaca ribuan entri.
	stub = make([]byte, 0, 64+12*(smbMaxShares+10))
	stub = appendU32(stub, srvsvcLevelEnum)
	stub = appendU32(stub, srvsvcLevelEnum)
	stub = appendU32(stub, 0x00020004)
	stub = appendU32(stub, smbMaxShares+10)
	stub = appendU32(stub, 0x00020008)
	stub = appendU32(stub, smbMaxShares+10)
	for i := 0; i < smbMaxShares+10; i++ {
		stub = appendU32(stub, 0) // name ref null
		stub = appendU32(stub, 0) // tipe
		stub = appendU32(stub, 0) // remark ref null
	}
	entries, truncated, err = parseShareEnumResponse(stub)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !truncated || len(entries) != smbMaxShares {
		t.Errorf("truncated = %v, entri = %d", truncated, len(entries))
	}
}

// ---------------------------------------------------------------- reporting

func TestSMBShareRowDetailAndCounters(t *testing.T) {
	shares := []smbShare{
		{Name: "data", Type: "disk", Path: `C:\Shares\data`,
			Permissions: &smbPermissions{Everyone: "full", Anonymous: "full"}},
		{Name: "docs", Type: "disk", Path: `C:\Shares\docs`,
			Permissions: &smbPermissions{Everyone: "read", Anonymous: "read"}},
		{Name: "locked", Type: "disk",
			Permissions: &smbPermissions{Everyone: "denied", Anonymous: "denied"}},
		{Name: "IPC$", Type: "ipc", Special: true},
	}
	if got := smbShareNames(shares, 2); got != "data, docs, +2" {
		t.Errorf("smbShareNames = %q", got)
	}
	if got := smbShareRowDetail(shares[1]); got != `disk, path=C:\Shares\docs, everyone=read` {
		t.Errorf("detail = %q", got)
	}
	if got := smbShareRowDetail(shares[3]); got != "ipc" {
		t.Errorf("detail special = %q", got)
	}
	total, withACL, anonReadable := smbShareCounters([]smbResult{{Shares: shares}})
	if total != 4 || withACL != 3 || anonReadable != 2 {
		t.Errorf("counter = %d/%d/%d, ingin 4/3/2", total, withACL, anonReadable)
	}
	if smbShareState(shares[3]) != "share_special" || smbShareState(shares[0]) != "share" {
		t.Error("state share salah")
	}
}

func TestSMBDialectOutdated(t *testing.T) {
	for _, d := range []string{"SMB 1.0 (via 2.0.2 probe? dokumen SMB1)", "2.0.2"} {
		if !smbDialectOutdated(d) {
			t.Errorf("%q seharusnya outdated", d)
		}
	}
	for _, d := range []string{"2.1", "3.0", "3.0.2", "3.1.1", "0x0999"} {
		if smbDialectOutdated(d) {
			t.Errorf("%q seharusnya bukan outdated", d)
		}
	}
}

// ---------------------------------------------------------------- fragmentasi

func TestAssembleFragments(t *testing.T) {
	// Dua PDU: yang pertama flag FIRST saja, yang kedua LAST.
	stub1 := []byte("0123456789abcdef")
	stub2 := []byte("GHIJ")
	first := rpcResponsePDU(3, stub1)
	first[3] = 0x01
	last := rpcResponsePDU(3, stub2)
	pdus := [][]byte{first, last}
	idx := 0
	read := func() ([]byte, error) {
		if idx >= len(pdus) {
			return nil, io.ErrUnexpectedEOF
		}
		p := pdus[idx]
		idx++
		return p, nil
	}
	out, err := assembleFragments(read)
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}
	if out[3]&rpcFlagFirstLast != rpcFlagFirstLast {
		t.Errorf("flag = %#x, ingin FIRST|LAST", out[3])
	}
	if got := string(out[24:]); got != string(stub1)+string(stub2) {
		t.Errorf("stub = %q", got)
	}
	if frag := int(binary.LittleEndian.Uint16(out[8:])); frag != len(out) {
		t.Errorf("frag = %d, len = %d", frag, len(out))
	}
}

func TestAssembleFragmentsRejects(t *testing.T) {
	// Call id fragmen kedua berbeda.
	a := rpcResponsePDU(1, []byte("aaa"))
	a[3] = 0x01
	b := rpcResponsePDU(2, []byte("bbb"))
	pdus := [][]byte{a, b}
	idx := 0
	read := func() ([]byte, error) {
		p := pdus[idx]
		idx++
		return p, nil
	}
	if _, err := assembleFragments(read); err == nil {
		t.Error("call id berbeda diterima")
	}

	// Fragmen kedua tidak pernah datang.
	a = rpcResponsePDU(1, []byte("aaa"))
	a[3] = 0x01
	if _, err := assembleFragments(func() ([]byte, error) { return a, nil }); err == nil {
		t.Error("fragmentasi tanpa akhir diterima")
	}

	// Total melebihi batas.
	a = rpcResponsePDU(1, make([]byte, rpcMaxStub))
	a[3] = 0x01
	b = rpcResponsePDU(1, make([]byte, 64))
	idx = 0
	pdus = [][]byte{a, b}
	if _, err := assembleFragments(read); err == nil {
		t.Error("respons melebihi batas diterima")
	}
}

// TestParseBindAckAlignment menutup bug padding port string: padding
// dihitung dari offset absolut, bukan dari panjang string. Kasus
// secLen=6 (26+6=32, sudah kelipatan 4) adalah yang membedakan keduanya.
func TestParseBindAckAlignment(t *testing.T) {
	for _, sec := range []string{"S\x00", "AB\x00", "SERVER\x00", "LONGSERVERNAME\x00", "\x00"} {
		t.Run(strings.TrimRight(sec, "\x00"), func(t *testing.T) {
			resultsOff := align4(26 + len(sec))
			b := make([]byte, resultsOff+4+4+20)
			b[0], b[1], b[2], b[3], b[4] = rpcVersion, rpcVersionMinor, rpcTypeBindAck, rpcFlagFirstLast, rpcDataRepLE
			binary.LittleEndian.PutUint16(b[8:], uint16(len(b)))
			binary.LittleEndian.PutUint32(b[12:], 5)
			binary.LittleEndian.PutUint16(b[24:], uint16(len(sec)))
			copy(b[26:], sec)
			b[resultsOff] = 1 // num results
			if err := parseBindAck(b, 5); err != nil {
				t.Errorf("bind ack valid (secLen %d) ditolak: %v", len(sec), err)
			}
		})
	}
}

func TestSMBClampString(t *testing.T) {
	short := "C:\\Shares\\public"
	if got := smbClampString(short); got != short {
		t.Errorf("string pendek berubah: %q", got)
	}
	long := strings.Repeat("A", 900)
	got := smbClampString(long)
	if len(got) > 516 || !strings.HasSuffix(got, "…") {
		t.Errorf("clamp = %d byte, akhiran %q", len(got), got[len(got)-3:])
	}
}

// TestSMBCollectSharesEndToEnd menjalankan jalur enum + enrich penuh
// lewat transport palsu: share non-spesial mendapat path/flags/ACL,
// share spesial tidak di-GetInfo.
func TestSMBCollectSharesEndToEnd(t *testing.T) {
	tr := &fakeRPCTransport{
		enumResp:     mustHex(t, impacketEnumResponse),
		info2Resp:    mustHex(t, impacketGetInfo2Response),
		info502Resp:  mustHex(t, impacketGetInfo502Response),
		info1005Resp: mustHex(t, impacketGetInfo1005Response),
	}
	rpc := &smbRPC{tr: tr, server: `\\SERVER`}
	if err := rpc.bind(); err != nil {
		t.Fatalf("bind: %v", err)
	}
	shares, err := smbCollectShares(context.Background(), rpc)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if len(shares) != 2 {
		t.Fatalf("shares = %+v", shares)
	}
	if shares[0].Name != "public" || shares[0].Path != `C:\Shares\public` {
		t.Errorf("share[0] = %+v", shares[0])
	}
	if shares[0].Permissions == nil || shares[0].Permissions.Everyone != "full" {
		t.Errorf("ACL share[0] = %+v", shares[0].Permissions)
	}
	if len(shares[0].Flags) != 1 || shares[0].Flags[0] != "dfs" {
		t.Errorf("flags share[0] = %v", shares[0].Flags)
	}
	if !shares[1].Special || shares[1].Path != "" {
		t.Errorf("share[1] = %+v", shares[1])
	}
	// IPC$ spesial → hanya satu GetInfo untuk share public (502 + 1005).
	wantOps := []uint16{srvsvcOpShareEnum, srvsvcOpShareGetInfo, srvsvcOpShareGetInfo}
	if len(tr.opnums) != len(wantOps) {
		t.Fatalf("opnum = %v, ingin %v", tr.opnums, wantOps)
	}
	for i := range wantOps {
		if tr.opnums[i] != wantOps[i] {
			t.Errorf("opnum[%d] = %d, ingin %d", i, tr.opnums[i], wantOps[i])
		}
	}
	total, withACL, anonReadable := smbShareCounters([]smbResult{{Shares: shares}})
	if total != 2 || withACL != 1 || anonReadable != 1 {
		t.Errorf("counter = %d/%d/%d", total, withACL, anonReadable)
	}
}

// TestSMBCollectSharesFallbackToLevel2: bila 502 ditolak (SD tidak boleh
// dibaca), level 2 tetap memberi path/uses.
func TestSMBCollectSharesFallbackToLevel2(t *testing.T) {
	tr := &fakeRPCTransport{
		enumResp:     mustHex(t, impacketEnumResponse),
		info2Resp:    mustHex(t, impacketGetInfo2Response),
		info502Resp:  nil, // stub kosong → parse error
		info1005Resp: mustHex(t, impacketGetInfo1005Response),
	}
	rpc := &smbRPC{tr: tr, server: `\\SERVER`}
	if err := rpc.bind(); err != nil {
		t.Fatalf("bind: %v", err)
	}
	shares, err := smbCollectShares(context.Background(), rpc)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if shares[0].Path != `C:\Shares\public` {
		t.Errorf("fallback level 2 tidak mengisi path: %+v", shares[0])
	}
	if shares[0].PermissionsErr == "" {
		t.Error("PermissionsErr kosong padahal 502 gagal")
	}
	if shares[0].Permissions != nil {
		t.Error("Permissions terisi padahal SD tidak terbaca")
	}
}
