package tools

// smb_rpc — detail share SMB lewat MSRPC (DCE/RPC di atas named pipe
// `srvsvc` pada IPC$).
//
// go-smb2 hanya mengekspos ListSharenames(); tipe, komentar, path,
// current uses, flag, dan security descriptor butuh NetrShareEnum
// (opnum 15) + NetrShareGetInfo (opnum 16). Keduanya ditulis tangan di
// sini karena pustaka tidak mengekspos ioctl pipe.
//
// Transport: pipe `srvsvc` dibuka lewat go-smb2, lalu tiap PDU dikirim
// dengan WRITE/READ pada offset 0 (named pipe mengabaikan offset).
//
// Layout NDR srvsvc yang dipakai di sini adalah field-order: referent
// struct ditulis inline, referent string/array didefer ke akhir, dan
// ErrorCode berada setelah seluruh data defer. Layout ini diverifikasi
// byte-per-byte terhadap encoder impacket (lihat smb_rpc_test.go).
//
// READ-ONLY: hanya bind + enum + getinfo; tidak ada operasi tulis.

import (
	"encoding/binary"
	"fmt"
	"io"
	"strings"
	"unicode/utf16"

	"github.com/hirochachacha/go-smb2"
)

const (
	rpcVersion      = 5
	rpcVersionMinor = 0

	rpcTypeRequest  = 0
	rpcTypeResponse = 2
	rpcTypeFault    = 3
	rpcTypeBind     = 11
	rpcTypeBindAck  = 12

	rpcFlagFirst     = 0x01
	rpcFlagLast      = 0x02
	rpcFlagFirstLast = rpcFlagFirst | rpcFlagLast
	rpcDataRepLE     = 0x10
	rpcMaxFrag       = 4280
	// rpcMaxPDU adalah batas atas SATU fragmen (frag length = uint16).
	// rpcMaxStub adalah batas stub hasil penyambungan, dipotong 24 byte
	// header supaya penulisan ulang frag length tidak overflow.
	rpcMaxPDU  = 0xffff
	rpcMaxStub = rpcMaxPDU - 24

	srvsvcOpShareEnum    = 15
	srvsvcOpShareGetInfo = 16

	srvsvcLevelEnum     = 1
	srvsvcLevelInfo2    = 2
	srvsvcLevelInfo502  = 502
	srvsvcLevelInfo1005 = 1005

	// smbMaxShares membatasi entri yang di-decode dari satu respons.
	smbMaxShares = 256
	// smbMaxShareDetail membatasi share yang di-query detailnya per host.
	smbMaxShareDetail = 64
	smbMaxACEs        = 64
	smbMaxSD          = 64 << 10
	smbMaxNDRString   = 4096
)

var (
	srvsvcUUID = [16]byte{0xc8, 0x4f, 0x32, 0x4b, 0x70, 0x16, 0xd3, 0x01, 0x12, 0x78, 0x5a, 0x47, 0xbf, 0x6e, 0xe1, 0x88}
	ndrUUID    = [16]byte{0x04, 0x5d, 0x88, 0x8a, 0xeb, 0x1c, 0xc9, 0x11, 0x9f, 0xe8, 0x08, 0x00, 0x2b, 0x10, 0x48, 0x60}
)

// rpcTransport mengirim satu PDU dan mengembalikan satu PDU utuh.
type rpcTransport interface {
	transceive(pdu []byte) ([]byte, error)
}

// smbPipeTransport mengadaptasi *smb2.File (named pipe) ke rpcTransport.
type smbPipeTransport struct {
	f *smb2.File
}

// transceive mengirim request lalu merakit balasan menjadi SATU PDU
// sintetis. Bind kita mengiklankan fragmen 4280 byte, jadi respons besar
// (mis. enum dengan banyak share) datang sebagai beberapa PDU dengan
// flag FIRST tanpa LAST; stub-nya disambung di sini supaya decoder di
// atasnya tidak perlu tahu soal fragmentasi.
func (t *smbPipeTransport) transceive(pdu []byte) ([]byte, error) {
	if _, err := t.f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	if _, err := t.f.Write(pdu); err != nil {
		return nil, fmt.Errorf("tulis pipe srvsvc: %w", err)
	}
	return assembleFragments(t.readPDU)
}

// assembleFragments menyambung PDU lanjutan sampai flag LAST muncul.
func assembleFragments(read func() ([]byte, error)) ([]byte, error) {
	first, err := read()
	if err != nil {
		return nil, err
	}
	if first[3]&rpcFlagLast != 0 {
		return first, nil
	}
	callID := binary.LittleEndian.Uint32(first[12:16])
	stub := append([]byte(nil), first[24:]...)
	for {
		next, err := read()
		if err != nil {
			return nil, err
		}
		if binary.LittleEndian.Uint32(next[12:16]) != callID {
			return nil, fmt.Errorf("call id fragmen RPC tidak cocok")
		}
		if len(stub)+len(next)-24 > rpcMaxStub {
			return nil, fmt.Errorf("stub RPC melebihi %d byte", rpcMaxStub)
		}
		stub = append(stub, next[24:]...)
		if next[3]&rpcFlagLast != 0 {
			break
		}
	}
	out := append([]byte(nil), first[:24]...)
	out[3] |= rpcFlagLast
	binary.LittleEndian.PutUint16(out[8:], uint16(24+len(stub)))
	binary.LittleEndian.PutUint32(out[16:], uint32(len(stub)))
	return append(out, stub...), nil
}

func (t *smbPipeTransport) readPDU() ([]byte, error) {
	hdr, err := t.readFull(16)
	if err != nil {
		return nil, fmt.Errorf("baca pipe srvsvc: %w", err)
	}
	frag := int(binary.LittleEndian.Uint16(hdr[8:10]))
	if frag < 24 || frag > rpcMaxPDU {
		return nil, fmt.Errorf("panjang PDU RPC tidak masuk akal: %d", frag)
	}
	rest, err := t.readFull(frag - 16)
	if err != nil {
		return nil, fmt.Errorf("baca pipe srvsvc: %w", err)
	}
	return append(hdr, rest...), nil
}

// readFull membaca n byte. Seek(0) dilakukan sebelum SETIAP Read karena
// SMB2 mensyaratkan Offset=0 untuk operasi named pipe.
func (t *smbPipeTransport) readFull(n int) ([]byte, error) {
	buf := make([]byte, n)
	got := 0
	for got < n {
		if _, err := t.f.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		m, err := t.f.Read(buf[got:])
		got += m
		if err != nil {
			if got == n {
				break
			}
			return nil, err
		}
		if m == 0 {
			return nil, io.ErrUnexpectedEOF
		}
	}
	return buf, nil
}

// smbRPC adalah klien srvsvc minimal: satu bind lalu panggilan berurutan.
type smbRPC struct {
	tr     rpcTransport
	server string
	callID uint32
}

func (r *smbRPC) bind() error {
	r.callID++
	resp, err := r.tr.transceive(encodeBindPDU(r.callID))
	if err != nil {
		return fmt.Errorf("bind srvsvc: %w", err)
	}
	return parseBindAck(resp, r.callID)
}

func (r *smbRPC) call(opnum uint16, stub []byte) ([]byte, error) {
	if len(stub) > rpcMaxStub {
		return nil, fmt.Errorf("stub RPC terlalu besar: %d byte", len(stub))
	}
	r.callID++
	resp, err := r.tr.transceive(encodeRequestPDU(opnum, r.callID, stub))
	if err != nil {
		return nil, err
	}
	if len(resp) < 24 {
		return nil, fmt.Errorf("respons RPC terlalu pendek: %d byte", len(resp))
	}
	if resp[0] != rpcVersion || resp[1] != rpcVersionMinor {
		return nil, fmt.Errorf("versi RPC tidak dikenal: %d.%d", resp[0], resp[1])
	}
	if resp[2] == rpcTypeFault {
		if len(resp) >= 36 {
			return nil, fmt.Errorf("srvsvc fault status 0x%08x", binary.LittleEndian.Uint32(resp[32:]))
		}
		return nil, fmt.Errorf("srvsvc fault tanpa status")
	}
	if resp[2] != rpcTypeResponse {
		return nil, fmt.Errorf("tipe PDU tidak dikenal: %d", resp[2])
	}
	if got := binary.LittleEndian.Uint32(resp[12:16]); got != r.callID {
		return nil, fmt.Errorf("call id RPC tidak cocok: %d != %d", got, r.callID)
	}
	frag := int(binary.LittleEndian.Uint16(resp[8:10]))
	if frag < 24 || frag > len(resp) {
		return nil, fmt.Errorf("frag length RPC tidak valid: %d (buffer %d)", frag, len(resp))
	}
	if resp[3]&rpcFlagFirstLast != rpcFlagFirstLast {
		return nil, fmt.Errorf("respons RPC terfragmentasi (flag 0x%02x)", resp[3])
	}
	return resp[24:frag], nil
}

func (r *smbRPC) shareEnum(server string, level uint32) ([]smbShareEntry, bool, error) {
	out, err := r.call(srvsvcOpShareEnum, encodeShareEnumStub(server, level, 0xffffffff))
	if err != nil {
		return nil, false, err
	}
	return parseShareEnumResponse(out)
}

func (r *smbRPC) shareInfo2(name string) (*smbShareInfo, error) {
	out, err := r.call(srvsvcOpShareGetInfo, encodeShareGetInfoStub(r.serverName(), name, srvsvcLevelInfo2))
	if err != nil {
		return nil, err
	}
	return parseShareInfo2Response(out)
}

func (r *smbRPC) shareInfo502(name string) (*smbShareInfo, []byte, error) {
	out, err := r.call(srvsvcOpShareGetInfo, encodeShareGetInfoStub(r.serverName(), name, srvsvcLevelInfo502))
	if err != nil {
		return nil, nil, err
	}
	return parseShareInfo502Response(out)
}

func (r *smbRPC) shareInfo1005(name string) (uint32, error) {
	out, err := r.call(srvsvcOpShareGetInfo, encodeShareGetInfoStub(r.serverName(), name, srvsvcLevelInfo1005))
	if err != nil {
		return 0, err
	}
	return parseShareInfo1005Response(out)
}

// serverName dipakai NetrShareGetInfo; enum memakai nama yang sama.
func (r *smbRPC) serverName() string {
	if r.server == "" {
		return `\\*`
	}
	return r.server
}

// ------------------------------------------------------------------ encoding

func encodeBindPDU(callID uint32) []byte {
	b := make([]byte, 72)
	b[0] = rpcVersion
	b[1] = rpcVersionMinor
	b[2] = rpcTypeBind
	b[3] = rpcFlagFirstLast
	b[4] = rpcDataRepLE
	binary.LittleEndian.PutUint16(b[8:], 72)
	binary.LittleEndian.PutUint32(b[12:], callID)
	binary.LittleEndian.PutUint16(b[16:], rpcMaxFrag)
	binary.LittleEndian.PutUint16(b[18:], rpcMaxFrag)
	binary.LittleEndian.PutUint32(b[20:], 0) // assoc group
	binary.LittleEndian.PutUint32(b[24:], 1) // satu context item
	binary.LittleEndian.PutUint16(b[28:], 0) // context id
	binary.LittleEndian.PutUint16(b[30:], 1) // satu transfer syntax
	copy(b[32:48], srvsvcUUID[:])
	binary.LittleEndian.PutUint16(b[48:], 3) // srvsvc versi mayor
	binary.LittleEndian.PutUint16(b[50:], 0)
	copy(b[52:68], ndrUUID[:])
	binary.LittleEndian.PutUint32(b[68:], 2) // NDR32
	return b
}

func parseBindAck(pdu []byte, wantCallID uint32) error {
	if len(pdu) < 26 {
		return fmt.Errorf("bind ack terlalu pendek: %d byte", len(pdu))
	}
	if pdu[0] != rpcVersion || pdu[1] != rpcVersionMinor {
		return fmt.Errorf("versi bind ack tidak dikenal: %d.%d", pdu[0], pdu[1])
	}
	if pdu[2] != rpcTypeBindAck {
		return fmt.Errorf("bukan bind ack (tipe %d)", pdu[2])
	}
	if got := binary.LittleEndian.Uint32(pdu[12:16]); got != wantCallID {
		return fmt.Errorf("call id bind ack tidak cocok: %d != %d", got, wantCallID)
	}
	frag := int(binary.LittleEndian.Uint16(pdu[8:10]))
	if frag < 26 || frag > len(pdu) {
		return fmt.Errorf("frag length bind ack tidak valid: %d", frag)
	}
	secLen := int(binary.LittleEndian.Uint16(pdu[24:26]))
	// Padding port string mengikuti batas 4 byte dari AWAL PDU, bukan
	// dari panjang string: 26+secLen lalu dibulatkan. Memakai
	// 26+align4(secLen) salah 2 byte ketika 26+secLen sudah kelipatan 4
	// (mis. "SERVER\x00" → 33 → 36, bukan 34).
	off := align4(26 + secLen)
	if off+4 > frag {
		return fmt.Errorf("bind ack terpotong sebelum hasil context")
	}
	n := int(pdu[off])
	off += 4
	if n < 1 || off+4 > frag {
		return fmt.Errorf("bind ack tanpa hasil context")
	}
	result := binary.LittleEndian.Uint16(pdu[off:])
	reason := binary.LittleEndian.Uint16(pdu[off+2:])
	if result != 0 {
		return fmt.Errorf("srvsvc bind ditolak (result %d, reason %d)", result, reason)
	}
	return nil
}

func encodeRequestPDU(opnum uint16, callID uint32, stub []byte) []byte {
	b := make([]byte, 24+len(stub))
	b[0] = rpcVersion
	b[1] = rpcVersionMinor
	b[2] = rpcTypeRequest
	b[3] = rpcFlagFirstLast
	b[4] = rpcDataRepLE
	binary.LittleEndian.PutUint16(b[8:], uint16(len(b)))
	binary.LittleEndian.PutUint32(b[12:], callID)
	binary.LittleEndian.PutUint32(b[16:], uint32(len(stub)))
	binary.LittleEndian.PutUint16(b[20:], 0) // context id
	binary.LittleEndian.PutUint16(b[22:], opnum)
	copy(b[24:], stub)
	return b
}

func appendU32(b []byte, v uint32) []byte {
	var t [4]byte
	binary.LittleEndian.PutUint32(t[:], v)
	return append(b, t[:]...)
}

// appendWStr menulis WSTR: max count, offset, actual count, karakter.
// Hitungan memakai code unit UTF-16 TANPA terminator NUL — sama dengan
// encoder impacket dan diterima srvsvc Windows. Decoder tetap memotong
// NUL agar respons dari server yang menyertakannya juga terbaca.
func appendWStr(b []byte, s string) []byte {
	units := utf16.Encode([]rune(s))
	n := uint32(len(units))
	b = appendU32(b, n)
	b = appendU32(b, 0)
	b = appendU32(b, n)
	for _, u := range units {
		b = append(b, byte(u), byte(u>>8))
	}
	return b
}

func appendAlign4(b []byte) []byte {
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}

func encodeShareEnumStub(server string, level, preferred uint32) []byte {
	b := appendU32(nil, 0x00020000) // referent PSRVSVC_HANDLE
	b = appendWStr(b, server)
	b = appendAlign4(b)
	b = appendU32(b, level)
	b = appendU32(b, level)      // tag union SHARE_ENUM_STRUCT
	b = appendU32(b, 0x00020004) // referent container
	b = appendU32(b, 0)          // EntriesRead
	b = appendU32(b, 0x00020008) // referent array
	b = appendU32(b, 0)          // conformant array max count
	b = appendU32(b, preferred)
	b = appendU32(b, 0x0002000c) // referent resume handle
	b = appendU32(b, 0)          // resume handle
	return b
}

func encodeShareGetInfoStub(server, name string, level uint32) []byte {
	b := appendU32(nil, 0x00020010) // referent PSRVSVC_HANDLE
	b = appendWStr(b, server)
	b = appendAlign4(b)
	b = appendWStr(b, name)
	b = appendAlign4(b)
	return appendU32(b, level)
}

// ------------------------------------------------------------------ decoding

// ndrCursor membaca stub NDR. bad menandai input terpotong; semua
// pembacaan berikutnya menjadi no-op agar pemanggil cukup memeriksa
// bad sekali di akhir.
type ndrCursor struct {
	b   []byte
	off int
	bad bool
}

func (c *ndrCursor) u32() uint32 {
	if c.bad || c.off+4 > len(c.b) {
		c.bad = true
		return 0
	}
	v := binary.LittleEndian.Uint32(c.b[c.off:])
	c.off += 4
	return v
}

func (c *ndrCursor) align4() {
	if c.bad {
		return
	}
	c.off = align4(c.off)
	if c.off > len(c.b) {
		c.bad = true
	}
}

// wstr membaca referent WSTR yang didefer. ref == 0 berarti pointer null
// dan tidak ada data yang dikonsumsi.
func (c *ndrCursor) wstr(ref uint32) string {
	if c.bad || ref == 0 {
		return ""
	}
	start := c.off
	_ = c.u32() // max count
	offset := c.u32()
	actual := c.u32()
	if c.bad {
		return ""
	}
	if offset > smbMaxNDRString || actual > smbMaxNDRString {
		c.bad = true
		return ""
	}
	charStart := start + 12 + int(offset)*2
	charEnd := charStart + int(actual)*2
	if charStart < start+12 || charEnd > len(c.b) {
		c.bad = true
		return ""
	}
	s := utf16leString(c.b[charStart:charEnd])
	c.off = align4(charEnd)
	if c.off > len(c.b) {
		c.bad = true
	}
	return trimUTF16NUL(s)
}

// byteArray membaca conformant array of byte (dipakai security descriptor).
func (c *ndrCursor) byteArray() []byte {
	if c.bad {
		return nil
	}
	n := c.u32()
	if c.bad {
		return nil
	}
	if n > smbMaxSD {
		c.bad = true
		return nil
	}
	start := c.off
	end := start + int(n)
	if end > len(c.b) {
		c.bad = true
		return nil
	}
	out := c.b[start:end]
	c.off = align4(end)
	if c.off > len(c.b) {
		c.bad = true
	}
	return out
}

type smbShareEntry struct {
	Name   string
	Type   uint32
	Remark string
}

type smbShareInfo struct {
	Name        string
	Type        uint32
	Remark      string
	Permissions uint32
	MaxUses     uint32
	CurrentUses uint32
	Path        string
}

// parseShareEnumResponse mendekode NetrShareEnum level 1.
// Layout: level, tag, ptr container, EntriesRead, ptr array, max count,
// entri (nama-ref, tipe, remark-ref), string defer, TotalEntries,
// resume handle, ErrorCode.
func parseShareEnumResponse(stub []byte) ([]smbShareEntry, bool, error) {
	c := &ndrCursor{b: stub}
	level := c.u32()
	_ = c.u32() // tag union; layout ditentukan oleh level
	if c.bad {
		return nil, false, fmt.Errorf("NetrShareEnum: respons terpotong")
	}
	if level != srvsvcLevelEnum {
		return nil, false, fmt.Errorf("NetrShareEnum: level %d tidak didukung", level)
	}
	if c.u32() == 0 {
		return nil, false, fmt.Errorf("NetrShareEnum: pointer container null")
	}
	count := c.u32()
	if c.u32() == 0 { // pointer array null
		if c.bad {
			return nil, false, fmt.Errorf("NetrShareEnum: respons terpotong")
		}
		return nil, false, nil
	}
	maxCount := c.u32()
	if c.bad {
		return nil, false, fmt.Errorf("NetrShareEnum: respons terpotong")
	}
	n := count
	if n > maxCount {
		return nil, false, fmt.Errorf("NetrShareEnum: count %d melebihi max count %d", count, maxCount)
	}
	truncated := false
	if n > smbMaxShares {
		n = smbMaxShares
		truncated = true
	}
	entries := make([]smbShareEntry, n)
	refs := make([]uint32, int(n)*2)
	for i := range entries {
		refs[i*2] = c.u32()
		entries[i].Type = c.u32()
		refs[i*2+1] = c.u32()
	}
	if c.bad {
		return nil, false, fmt.Errorf("NetrShareEnum: entri terpotong")
	}
	for i := range entries {
		entries[i].Name = c.wstr(refs[i*2])
		entries[i].Remark = c.wstr(refs[i*2+1])
	}
	if c.bad {
		return nil, false, fmt.Errorf("NetrShareEnum: string terpotong")
	}
	// Ekor respons (TotalEntries, resume handle, ErrorCode) opsional:
	// respons terpotong di tengah sudah ditolak di atas, sedangkan server
	// yang memotong ekor tetap memberi entri yang valid.
	if len(c.b)-c.off >= 16 {
		_ = c.u32() // TotalEntries
		_ = c.u32() // resume handle pointer
		_ = c.u32() // resume handle
		if status := c.u32(); status != 0 {
			return nil, false, fmt.Errorf("srvsvc status 0x%08x", status)
		}
	}
	return entries, truncated, nil
}

// parseShareInfo2Response mendekode NetrShareGetInfo level 2.
func parseShareInfo2Response(stub []byte) (*smbShareInfo, error) {
	c := &ndrCursor{b: stub}
	if tag := c.u32(); tag != srvsvcLevelInfo2 {
		if c.bad {
			return nil, fmt.Errorf("NetrShareGetInfo: respons terpotong")
		}
		return nil, fmt.Errorf("NetrShareGetInfo: level %d, ingin 2", tag)
	}
	if c.u32() == 0 {
		return nil, fmt.Errorf("NetrShareGetInfo: pointer info null")
	}
	d := &smbShareInfo{}
	nameRef := c.u32()
	d.Type = c.u32()
	remarkRef := c.u32()
	d.Permissions = c.u32()
	d.MaxUses = c.u32()
	d.CurrentUses = c.u32()
	pathRef := c.u32()
	passwdRef := c.u32()
	if c.bad {
		return nil, fmt.Errorf("NetrShareGetInfo: respons terpotong")
	}
	d.Name = c.wstr(nameRef)
	d.Remark = c.wstr(remarkRef)
	d.Path = c.wstr(pathRef)
	_ = c.wstr(passwdRef) // password share tidak pernah dilaporkan
	if c.bad {
		return nil, fmt.Errorf("NetrShareGetInfo: string terpotong")
	}
	if status := c.u32(); status != 0 {
		if c.bad {
			return nil, fmt.Errorf("NetrShareGetInfo: respons terpotong")
		}
		return nil, fmt.Errorf("srvsvc status 0x%08x", status)
	}
	return d, nil
}

// parseShareInfo502Response mendekode NetrShareGetInfo level 502
// (detail + security descriptor self-relative).
func parseShareInfo502Response(stub []byte) (*smbShareInfo, []byte, error) {
	c := &ndrCursor{b: stub}
	if tag := c.u32(); tag != srvsvcLevelInfo502 {
		if c.bad {
			return nil, nil, fmt.Errorf("NetrShareGetInfo: respons terpotong")
		}
		return nil, nil, fmt.Errorf("NetrShareGetInfo: level %d, ingin 502", tag)
	}
	if c.u32() == 0 {
		return nil, nil, fmt.Errorf("NetrShareGetInfo: pointer info null")
	}
	d := &smbShareInfo{}
	nameRef := c.u32()
	d.Type = c.u32()
	remarkRef := c.u32()
	d.Permissions = c.u32()
	d.MaxUses = c.u32()
	d.CurrentUses = c.u32()
	pathRef := c.u32()
	passwdRef := c.u32()
	_ = c.u32() // reserved
	sdRef := c.u32()
	if c.bad {
		return nil, nil, fmt.Errorf("NetrShareGetInfo: respons terpotong")
	}
	d.Name = c.wstr(nameRef)
	d.Remark = c.wstr(remarkRef)
	d.Path = c.wstr(pathRef)
	_ = c.wstr(passwdRef)
	if c.bad {
		return nil, nil, fmt.Errorf("NetrShareGetInfo: string terpotong")
	}
	var sd []byte
	if sdRef != 0 {
		sd = c.byteArray()
		if c.bad {
			return nil, nil, fmt.Errorf("NetrShareGetInfo: security descriptor terpotong")
		}
	}
	if status := c.u32(); status != 0 {
		if c.bad {
			return nil, nil, fmt.Errorf("NetrShareGetInfo: respons terpotong")
		}
		return nil, nil, fmt.Errorf("srvsvc status 0x%08x", status)
	}
	return d, sd, nil
}

// parseShareInfo1005Response mendekode NetrShareGetInfo level 1005.
func parseShareInfo1005Response(stub []byte) (uint32, error) {
	c := &ndrCursor{b: stub}
	if tag := c.u32(); tag != srvsvcLevelInfo1005 {
		if c.bad {
			return 0, fmt.Errorf("NetrShareGetInfo: respons terpotong")
		}
		return 0, fmt.Errorf("NetrShareGetInfo: level %d, ingin 1005", tag)
	}
	if c.u32() == 0 {
		return 0, fmt.Errorf("NetrShareGetInfo: pointer info null")
	}
	flags := c.u32()
	if status := c.u32(); status != 0 {
		if c.bad {
			return 0, fmt.Errorf("NetrShareGetInfo: respons terpotong")
		}
		return 0, fmt.Errorf("srvsvc status 0x%08x", status)
	}
	if c.bad {
		return 0, fmt.Errorf("NetrShareGetInfo: respons terpotong")
	}
	return flags, nil
}

// ------------------------------------------------------------------ ACL

// smbACL satu ACE yang bisa dibaca manusia.
type smbACL struct {
	Type   string `json:"type"` // allow | deny
	SID    string `json:"sid"`
	Name   string `json:"name,omitempty"`
	Mask   uint32 `json:"mask"`
	Access string `json:"access"`
}

// smbPermissions ringkasan security descriptor share.
type smbPermissions struct {
	Owner     string   `json:"owner,omitempty"`
	Group     string   `json:"group,omitempty"`
	Everyone  string   `json:"everyoneAccess,omitempty"`
	Anonymous string   `json:"anonymousAccess,omitempty"`
	NullDACL  bool     `json:"nullDacl,omitempty"`
	ACL       []smbACL `json:"acl,omitempty"`
	Error     string   `json:"error,omitempty"`
}

const (
	accessGenericRead    = 0x80000000
	accessGenericWrite   = 0x40000000
	accessGenericExecute = 0x20000000
	accessGenericAll     = 0x10000000
	accessFileReadData   = 0x00000001
	accessFileWriteData  = 0x00000002
	accessFileAppendData = 0x00000004
	accessFileExecute    = 0x00000020
	accessFileDelete     = 0x00010000
	accessFileAll        = 0x001F01FF
)

// parseSecurityDescriptor membaca SD self-relative dan mengekstrak
// owner, group, dan DACL. ACE object/audit dilewati, bukan dianggap fatal.
func parseSecurityDescriptor(b []byte) *smbPermissions {
	p := &smbPermissions{}
	if len(b) < 20 {
		p.Error = "security descriptor terlalu pendek"
		return p
	}
	if b[0] != 1 {
		p.Error = fmt.Sprintf("revisi SD %d tidak dikenal", b[0])
		return p
	}
	control := binary.LittleEndian.Uint16(b[2:4])
	ownerOff := binary.LittleEndian.Uint32(b[4:8])
	groupOff := binary.LittleEndian.Uint32(b[8:12])
	daclOff := binary.LittleEndian.Uint32(b[16:20])

	if ownerOff != 0 {
		p.Owner = sidAt(b, int(ownerOff))
	}
	if groupOff != 0 {
		p.Group = sidAt(b, int(groupOff))
	}
	if daclOff == 0 {
		// SE_DACL_PRESENT + offset 0 = NULL DACL (semua orang akses penuh).
		p.NullDACL = control&0x0004 != 0
		return p
	}
	if int(daclOff)+8 > len(b) {
		p.Error = "offset DACL di luar descriptor"
		return p
	}
	dacl := b[daclOff:]
	if dacl[0] != 2 {
		p.Error = fmt.Sprintf("revisi ACL %d tidak dikenal", dacl[0])
		return p
	}
	count := int(binary.LittleEndian.Uint16(dacl[4:6]))
	off := 8
	for i := 0; i < count && i < smbMaxACEs; i++ {
		if off+8 > len(dacl) {
			p.Error = "ACE terpotong"
			break
		}
		aceType := dacl[off]
		aceSize := int(binary.LittleEndian.Uint16(dacl[off+2 : off+4]))
		if aceSize < 8 || off+aceSize > len(dacl) {
			p.Error = "ukuran ACE tidak valid"
			break
		}
		mask := binary.LittleEndian.Uint32(dacl[off+4 : off+8])
		sid, ok := parseSID(dacl[off+8 : off+aceSize])
		if !ok {
			p.Error = "SID ACE tidak valid"
			break
		}
		switch aceType {
		case 0x00, 0x01: // ACCESS_ALLOWED / ACCESS_DENIED
			typ := "allow"
			if aceType == 0x01 {
				typ = "deny"
			}
			p.ACL = append(p.ACL, smbACL{
				Type: typ, SID: sid, Name: wellKnownSID(sid),
				Mask: mask, Access: accessSummary(mask),
			})
		}
		off += aceSize
	}
	p.Everyone = effectiveAccess(p.ACL, "S-1-1-0")
	p.Anonymous = effectiveAccess(p.ACL, "S-1-5-7")
	if p.Anonymous == "" {
		// Tanpa ACE eksplisit, anonymous mengikuti Everyone.
		p.Anonymous = p.Everyone
	}
	return p
}

// effectiveAccess menggabungkan ACE allow untuk satu SID. Ini ringkasan
// triage, bukan evaluator ACL penuh: urutan deny tidak disimulasikan.
func effectiveAccess(aces []smbACL, sid string) string {
	var allow uint32
	denied := false
	found := false
	for _, a := range aces {
		if a.SID != sid {
			continue
		}
		found = true
		if a.Type == "deny" {
			denied = true
			continue
		}
		allow |= a.Mask
	}
	if !found {
		return ""
	}
	if denied {
		return "denied"
	}
	if allow == 0 {
		return "none"
	}
	return accessSummary(allow)
}

func accessSummary(mask uint32) string {
	if mask&accessGenericAll != 0 || mask&accessFileAll == accessFileAll {
		return "full"
	}
	read := mask&(accessFileReadData|accessGenericRead) != 0
	write := mask&(accessFileWriteData|accessFileAppendData|accessGenericWrite) != 0
	exec := mask&(accessFileExecute|accessGenericExecute) != 0
	del := mask&accessFileDelete != 0
	switch {
	case read && write && del:
		return "modify"
	case read && write:
		return "read_write"
	case read:
		return "read"
	case write:
		return "write"
	case exec:
		return "execute"
	case del:
		return "delete"
	}
	return fmt.Sprintf("custom:0x%08x", mask)
}

func sidAt(b []byte, off int) string {
	if off <= 0 || off >= len(b) {
		return ""
	}
	sid, ok := parseSID(b[off:])
	if !ok {
		return ""
	}
	return sid
}

func parseSID(b []byte) (string, bool) {
	if len(b) < 8 {
		return "", false
	}
	rev := b[0]
	n := int(b[1])
	if rev != 1 || n > 15 {
		return "", false
	}
	need := 8 + n*4
	if len(b) < need {
		return "", false
	}
	var auth uint64
	for i := 0; i < 6; i++ {
		auth = auth<<8 | uint64(b[2+i])
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "S-%d-%d", rev, auth)
	for i := 0; i < n; i++ {
		fmt.Fprintf(&sb, "-%d", binary.LittleEndian.Uint32(b[8+i*4:]))
	}
	return sb.String(), true
}

func wellKnownSID(sid string) string {
	if name, ok := wellKnownSIDs[sid]; ok {
		return name
	}
	return ""
}

var wellKnownSIDs = map[string]string{
	"S-1-0-0":      "Nobody",
	"S-1-1-0":      "Everyone",
	"S-1-2-0":      "Local",
	"S-1-3-0":      "Creator Owner",
	"S-1-3-1":      "Creator Group",
	"S-1-5-1":      "Dialup",
	"S-1-5-2":      "Network",
	"S-1-5-3":      "Batch",
	"S-1-5-4":      "Interactive",
	"S-1-5-6":      "Service",
	"S-1-5-7":      "Anonymous Logon",
	"S-1-5-9":      "Enterprise Domain Controllers",
	"S-1-5-10":     "Self",
	"S-1-5-11":     "Authenticated Users",
	"S-1-5-12":     "Restricted Code",
	"S-1-5-13":     "Terminal Server Users",
	"S-1-5-18":     "Local System",
	"S-1-5-19":     "Local Service",
	"S-1-5-20":     "Network Service",
	"S-1-5-32-544": "Administrators",
	"S-1-5-32-545": "Users",
	"S-1-5-32-546": "Guests",
	"S-1-5-32-547": "Power Users",
	"S-1-5-32-549": "Server Operators",
	"S-1-5-32-550": "Print Operators",
	"S-1-5-32-551": "Backup Operators",
	"S-1-5-32-555": "Remote Desktop Users",
	"S-1-5-32-562": "Distributed COM Users",
	"S-1-5-32-568": "IIS_IUSRS",
	"S-1-5-32-569": "Cryptographic Operators",
	"S-1-5-32-573": "Event Log Readers",
	"S-1-5-32-574": "Certificate Service DCOM Access",
	"S-1-5-32-575": "RDS Remote Access Servers",
	"S-1-5-32-576": "RDS Endpoint Servers",
	"S-1-5-32-577": "RDS Management Servers",
	"S-1-5-32-578": "Hyper-V Administrators",
	"S-1-5-32-579": "Access Control Assistance Operators",
	"S-1-5-32-580": "Remote Management Users",
	"S-1-5-32-582": "Storage Replica Administrators",
}
