package tools

// snmp_walk — enumerasi ringkas MIB (M-C, PLAN/10 §2.1, T1602).
//
// Implementasi klien SNMP v2c minimal yang ditulis tangan (BER/ASN.1):
// GETNEXT walk di bawah satu subtree OID. Tidak ada dependensi eksternal;
// hanya v2c (community string) — v3 (USM/engine) sengaja di luar scope
// tool ini. READ-ONLY: walk tidak pernah menulis ke perangkat.
//
// Keamanan: community string adalah rahasia perangkat — TIDAK dimasukkan
// ke log, row, artifact, maupun summary; hanya dihitung sebagai param.

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"agent1337/internal/registry"
)

// Batas walk (PLAN/03 §7 style: semua tool punya cap eksplisit).
const (
	SnmpMaxVarbinds   = 2000            // batas total varbind hasil walk
	SnmpTimeout       = 2 * time.Second // per-packet
	SnmpMaxOidLen     = 128             // sub-identifier per OID
	snmpMaxPacketSize = 65535           // UDP datagram max praktis
)

// OID subtree default: interfaces (1.3.6.1.2.1.2) — data ifTable ringkas.
const snmpDefaultSubtree = "1.3.6.1.2.1.2"

// SnmpWalk membuat tool `snmp_walk`.
func SnmpWalk() *registry.Tool {
	return &registry.Tool{
		Name:      "snmp_walk",
		Version:   "1.0.0",
		Category:  "network",
		Kind:      registry.KindScanner,
		RiskLevel: registry.RiskLow,
		InputKind: registry.InputNetwork,
		MitreID:   "T1602",
		MitreName: "Network Device Scrutation (SNMP enumeration)",
		Description: "Compact SNMP v2c walk of a MIB-2 subtree (default: interfaces). " +
			"Read-only GETNEXT enumeration against the user-defined agent. " +
			"The community string is never logged or stored. " +
			"targets=\"host[:port]\", community via param.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "SNMP agent host[:port] (default port 161), one host"},
			{Name: "community", Type: registry.ParamString, Required: false,
				Default:     "public",
				Description: "SNMP v2c community (kept out of logs/artifacts)"},
			{Name: "subtree", Type: registry.ParamString, Required: false,
				Default:     snmpDefaultSubtree,
				Description: "OID subtree to walk, dotted decimal (default interfaces)"},
			{Name: "timeout_ms", Type: registry.ParamInt, Required: false,
				Default: int64(2000), Min: int64ptr(100), Max: int64ptr(10000),
				Description: "Per-packet timeout in milliseconds"},
		},
		Run: runSnmpWalk,
	}
}

type snmpVarbind struct {
	OID     string `json:"oid"`
	Type    string `json:"type"`
	Value   string `json:"value"`
	Numeral string `json:"numeral,omitempty"` // nilai mentah utk counter/gauge
}

type snmpWalkReport struct {
	Target   string        `json:"target"`
	Subtree  string        `json:"subtree"`
	SysDescr string        `json:"sysDescr,omitempty"` // jika subtree menyentuh system
	Duration string        `json:"duration"`
	Varbinds []snmpVarbind `json:"varbinds"`
	Notes    []string      `json:"notes,omitempty"`
}

func int64ptr(v int64) *int64 { return &v }

func runSnmpWalk(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	// targets sudah di-expand gateway menjadi []string (finalizeTargets).
	targets, _ := in.Params["targets"].([]string)
	if len(targets) != 1 {
		return registry.Output{}, fmt.Errorf("snmp_walk menerima tepat satu host, dapat %d", len(targets))
	}
	host := targets[0]
	port := "161"
	if h, p, ok := strings.Cut(host, ":"); ok {
		host, port = h, p
	}
	community, _ := in.Params["community"].(string)
	if community == "" {
		community = "public"
	}
	subtree, _ := in.Params["subtree"].(string)
	if subtree == "" {
		subtree = snmpDefaultSubtree
	}
	base, err := ParseOID(subtree)
	if err != nil {
		return registry.Output{}, fmt.Errorf("subtree tidak valid: %w", err)
	}
	timeoutMS := int64(2000)
	if v, ok := in.Params["timeout_ms"].(int64); ok && v > 0 {
		timeoutMS = v
	}

	addr := net.JoinHostPort(host, port)
	ev.Log("info", "snmp_walk v2c GETNEXT "+subtree+" @ "+addr)
	started := time.Now()

	// UDP client dengan deadline per-packet; ctx membatasi total.
	conn, err := net.DialTimeout("udp", addr, SnmpTimeout)
	if err != nil {
		return registry.Output{}, fmt.Errorf("koneksi UDP: %w", err)
	}
	defer conn.Close()

	var (
		vbs    []snmpVarbind
		last   = base
		trunc  bool
		noSuch bool
	)
	for i := 0; i < SnmpMaxVarbinds; i++ {
		if ctx.Err() != nil {
			return registry.Output{}, ctx.Err()
		}
		resp, err := snmpGetNext(conn, community, last, time.Duration(timeoutMS)*time.Millisecond)
		if err != nil {
			return registry.Output{}, fmt.Errorf("GETNEXT %s: %w", oidString(last), err)
		}
		if resp.errIndex == snmpErrNoSuchName {
			noSuch = true
			break // subtree tidak ada di agent ini — bukan error fatal
		}
		if resp.oid == nil || !oidHasPrefix(resp.oid, base) {
			break // keluar subtree — walk selesai
		}
		oidStr := oidString(resp.oid)
		vbs = append(vbs, snmpVarbind{
			OID: oidStr, Type: resp.typ, Value: resp.value, Numeral: resp.numeral,
		})
		last = resp.oid
	}
	if len(vbs) >= SnmpMaxVarbinds {
		trunc = true
	}

	// sysDescr kalau kebetulan dalam subtree (system) — berguna di summary.
	sysDescr := ""
	for _, vb := range vbs {
		if strings.HasSuffix(vb.OID, ".1.3.6.1.2.1.1.1.0") || vb.OID == "1.3.6.1.2.1.1.1.0" {
			sysDescr = vb.Value
		}
	}

	rep := snmpWalkReport{
		Target: addr, Subtree: subtree, SysDescr: sysDescr,
		Duration: time.Since(started).Round(time.Millisecond).String(),
		Varbinds: vbs,
	}
	notes := []string{
		"read-only: hanya GETNEXT, tidak ada SET",
		"community string tidak direkam di log maupun artifact",
	}
	if noSuch {
		notes = append(notes, "agent menjawab noSuchName untuk subtree — coba subtree lain (mis. 1.3.6.1.2.1.1)")
	}
	if trunc {
		notes = append(notes, fmt.Sprintf("hasil dipotong pada %d varbind", SnmpMaxVarbinds))
	}
	rep.Notes = notes

	if b, err := json.MarshalIndent(rep, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "snmp_walk.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	ev.Counter("varbinds", int64(len(vbs)))
	ev.Counter("oids_unique", int64(len(uniqueOIDPrefixes(vbs))))

	ev.Row(registry.Row{Target: addr, State: "walked",
		Detail: fmt.Sprintf("subtree=%s varbinds=%d dur=%s", subtree, len(vbs), rep.Duration)})
	for _, vb := range vbs {
		detail := vb.Value
		if detail == "" && vb.Numeral != "" {
			detail = vb.Numeral
		}
		ev.Row(registry.Row{Target: addr, Port: snmpPortOf(vb.OID), State: "varbind",
			Detail: vb.OID + " = " + detail})
	}
	if noSuch {
		ev.Row(registry.Row{Target: addr, State: "no_such_name",
			Detail: "subtree " + subtree + " tidak tersedia di agent"})
	}

	sample := fmt.Sprintf("%s: %d varbind di bawah %s", addr, len(vbs), subtree)
	if sysDescr != "" {
		sample += " — sysDescr: " + sysDescr
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "snmp_walk", Status: "ok",
			Counters: map[string]int64{"varbinds": int64(len(vbs))},
			Samples:  []string{sample},
			Notes:    notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "snmp_walk.json", Kind: "jsonl"}},
	}, nil
}

// snmpPortOf mengekstrak nomor interface/last sub-OID untuk kolom port row
// (0 bila tidak relevan) — kolom Port di UI results.
func snmpPortOf(oid string) int64 {
	i := strings.LastIndex(oid, ".")
	if i < 0 || i == len(oid)-1 {
		return 0
	}
	n := int64(0)
	for _, c := range oid[i+1:] {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int64(c-'0')
		if n > 65535 {
			return 0
		}
	}
	return n
}

func uniqueOIDPrefixes(vbs []snmpVarbind) []string {
	seen := map[string]bool{}
	var out []string
	for _, vb := range vbs {
		parts := strings.Split(vb.OID, ".")
		if len(parts) >= 8 {
			key := strings.Join(parts[:8], ".")
			if !seen[key] {
				seen[key] = true
				out = append(out, key)
			}
		}
	}
	sort.Strings(out)
	return out
}

// ============ klien SNMP v2c (BER) ============

// snmpResponse hasil decode satu GETNEXT response.
type snmpResponse struct {
	oid      []uint64 // OID varbind pertama (satu varbind per request)
	typ      string
	value    string
	numeral  string
	errIndex int // 0 = ok; 2 = noSuchName
}

const snmpErrNoSuchName = 2

// ParseOID mengubah dotted OID "1.3.6.1.2.1.2" menjadi slice sub-id.
func ParseOID(s string) ([]uint64, error) {
	parts := strings.Split(strings.TrimSpace(s), ".")
	if len(parts) == 0 || len(parts) > SnmpMaxOidLen {
		return nil, fmt.Errorf("OID panjang tidak wajar (%d sub-id)", len(parts))
	}
	out := make([]uint64, 0, len(parts))
	for i, p := range parts {
		if p == "" {
			return nil, fmt.Errorf("sub-id kosong pada posisi %d", i)
		}
		n := uint64(0)
		for _, c := range p {
			if c < '0' || c > '9' {
				return nil, fmt.Errorf("sub-id bukan angka: %q", p)
			}
			n = n*10 + uint64(c-'0')
		}
		if i == 0 && n > 2 {
			return nil, fmt.Errorf("sub-id pertama harus 0-2, dapat %d", n)
		}
		if i == 1 && n > 40 {
			return nil, fmt.Errorf("sub-id kedua harus 0-40, dapat %d", n)
		}
		out = append(out, n)
	}
	return out, nil
}

func oidString(oid []uint64) string {
	parts := make([]string, len(oid))
	for i, v := range oid {
		parts[i] = fmt.Sprintf("%d", v)
	}
	return strings.Join(parts, ".")
}

func oidHasPrefix(oid, prefix []uint64) bool {
	if len(oid) < len(prefix) {
		return false
	}
	for i, p := range prefix {
		if oid[i] != p {
			return false
		}
	}
	return true
}

// berAppendTLV menyusun TLV dasar. length ≥ 128 pakai long-form.
func berAppendTLV(dst []byte, tag byte, content []byte) []byte {
	dst = append(dst, tag)
	if len(content) < 0x80 {
		dst = append(dst, byte(len(content)))
	} else {
		var lenBytes []byte
		for n := len(content); n > 0; n >>= 8 {
			lenBytes = append([]byte{byte(n)}, lenBytes...)
		}
		dst = append(dst, 0x80|byte(len(lenBytes)))
		dst = append(dst, lenBytes...)
	}
	return append(dst, content...)
}

// berAppendOID meng-encode OID (base-128, bit pertama digabung 1+2).
func berAppendOID(dst []byte, oid []uint64) []byte {
	if len(oid) < 2 {
		return dst
	}
	body := berAppendSubIDs(nil, oid)
	return berAppendTLV(dst, 0x06, body)
}

func berAppendSubIDs(dst []byte, oid []uint64) []byte {
	first := oid[0]*40 + oid[1]
	dst = appendSubID(dst, first)
	for _, v := range oid[2:] {
		dst = appendSubID(dst, v)
	}
	return dst
}

func appendSubID(dst []byte, v uint64) []byte {
	if v < 0x80 {
		return append(dst, byte(v))
	}
	var tmp [10]byte
	n := 0
	for ; v > 0; v >>= 7 {
		tmp[n] = byte(v & 0x7f)
		n++
	}
	out := dst
	for i := n - 1; i >= 0; i-- {
		b := tmp[i]
		if i > 0 {
			b |= 0x80
		}
		out = append(out, b)
	}
	return out
}

// snmpGetNext mengirim satu GETNEXT dan mengembalikan varbind pertama.
func snmpGetNext(conn net.Conn, community string, oid []uint64, timeout time.Duration) (*snmpResponse, error) {
	reqID := uint32(time.Now().UnixNano()) & 0x7fffffff
	pkt := buildGetNextRequest(community, reqID, oid)
	_ = conn.SetDeadline(time.Now().Add(timeout))
	if _, err := conn.Write(pkt); err != nil {
		return nil, err
	}
	buf := make([]byte, snmpMaxPacketSize)
	n, err := conn.Read(buf)
	if err != nil {
		return nil, err
	}
	return decodeGetResponse(buf[:n], reqID)
}

// buildGetNextRequest menyusun SNMPv2c GETNEXT:
// SEQUENCE { INTEGER version(1), OCTET STRING community,
//
//	GetNextRequest-PDU [A1] { INTEGER reqid, INTEGER errstatus(0),
//	INTEGER errindex(0), SEQUENCE { SEQUENCE { OID, NULL } } } }
func buildGetNextRequest(community string, reqID uint32, oid []uint64) []byte {
	reqIDBytes := []byte{byte(reqID >> 24), byte(reqID >> 16), byte(reqID >> 8), byte(reqID)}

	pduBody := []byte{}
	pduBody = berAppendTLV(pduBody, 0x02, reqIDBytes)
	pduBody = berAppendTLV(pduBody, 0x02, []byte{0x00}) // error-status 0
	pduBody = berAppendTLV(pduBody, 0x02, []byte{0x00}) // error-index 0
	vb := berAppendOID(nil, oid)
	vb = berAppendTLV(vb, 0x05, nil)        // NULL value
	vbSeq := berAppendTLV(nil, 0x30, vb)    // VarBind ::= SEQUENCE { OID, value }
	vlist := berAppendTLV(nil, 0x30, vbSeq) // VarBindList ::= SEQUENCE OF VarBind
	pduBody = append(pduBody, vlist...)
	pduA1 := berAppendTLV(nil, 0xA1, pduBody)

	var msg []byte
	msg = berAppendTLV(msg, 0x02, []byte{0x01})      // version = 1 (v2c)
	msg = berAppendTLV(msg, 0x04, []byte(community)) // community
	msg = append(msg, pduA1...)                      // PDU
	return berAppendTLV(nil, 0x30, msg)              // SEQUENCE luar
}

// decodeGetResponse memvalidasi dan men-decode response v2c.
func decodeGetResponse(pkt []byte, wantReqID uint32) (*snmpResponse, error) {
	msgBody, err := berExpect(pkt, 0x30)
	if err != nil {
		return nil, fmt.Errorf("paket bukan SEQUENCE: %w", err)
	}
	// version
	ver, msgBody, err := berNextTLV(msgBody)
	if err != nil || len(ver.content) != 1 || ver.content[0] != 0x01 {
		return nil, fmt.Errorf("bukan SNMPv2c")
	}
	// community
	_, msgBody, err = berNextTLV(msgBody)
	if err != nil {
		return nil, err
	}
	// PDU — GetResponse = [A2] CONTEXT 2
	pduTLV, rest, err := berNextTLV(msgBody)
	if err != nil {
		return nil, err
	}
	_ = rest
	if pduTLV.tag != 0xA2 {
		return nil, fmt.Errorf("PDU bukan GetResponse (tag 0x%02x)", pduTLV.tag)
	}
	body := pduTLV.content
	// reqid
	idTLV, body, err := berNextTLV(body)
	if err != nil || len(idTLV.content) == 0 || len(idTLV.content) > 4 {
		return nil, fmt.Errorf("request-id tidak valid")
	}
	got := uint32(0)
	for _, b := range idTLV.content {
		got = got<<8 | uint32(b)
	}
	if got != wantReqID {
		return nil, fmt.Errorf("request-id tidak cocok")
	}
	// error-status
	errTLV, body, err := berNextTLV(body)
	if err != nil || len(errTLV.content) != 1 {
		return nil, fmt.Errorf("error-status tidak valid")
	}
	// error-index
	_, body, err = berNextTLV(body)
	if err != nil {
		return nil, err
	}
	resp := &snmpResponse{errIndex: int(errTLV.content[0])}
	if resp.errIndex != 0 {
		return resp, nil
	}
	// varbind list → varbind pertama
	listTLV, body, err := berNextTLV(body)
	if err != nil || listTLV.tag != 0x30 {
		return nil, fmt.Errorf("varbind list tidak valid")
	}
	_ = body
	vbTLV, _, err := berNextTLV(listTLV.content)
	if err != nil || vbTLV.tag != 0x30 {
		return nil, fmt.Errorf("varbind tidak valid")
	}
	oidTLV, valBody, err := berNextTLV(vbTLV.content)
	if err != nil || oidTLV.tag != 0x06 {
		return nil, fmt.Errorf("OID varbind tidak valid")
	}
	resp.oid = decodeOIDSubIDs(oidTLV.content)
	if resp.oid == nil {
		return nil, fmt.Errorf("OID tidak ter-decode")
	}
	valTLV, _, err := berNextTLV(valBody)
	if err != nil {
		return nil, err
	}
	resp.typ, resp.value, resp.numeral = decodeSNMPValue(valTLV.tag, valTLV.content)
	return resp, nil
}

// decodeOIDSubIDs mem-decode isi OID (base-128) ke sub-id penuh.
func decodeOIDSubIDs(b []byte) []uint64 {
	if len(b) == 0 {
		return nil
	}
	var out []uint64
	first := uint64(b[0])
	out = append(out, first/40, first%40)
	v := uint64(0)
	for _, c := range b[1:] {
		v = v<<7 | uint64(c&0x7f)
		if c&0x80 == 0 {
			out = append(out, v)
			v = 0
		}
	}
	if len(out) > SnmpMaxOidLen {
		return nil
	}
	return out
}

type berTLV struct {
	tag     byte
	content []byte
}

func berExpect(b []byte, tag byte) (content []byte, err error) {
	tlv, _, err := berNextTLV(b)
	if err != nil {
		return nil, err
	}
	if tlv.tag != tag {
		return nil, fmt.Errorf("tag 0x%02x, ingin 0x%02x", tlv.tag, tag)
	}
	return tlv.content, nil
}

// berNextTLV mengambil satu TLV dari depan; long-form length didukung.
func berNextTLV(b []byte) (berTLV, []byte, error) {
	if len(b) < 2 {
		return berTLV{}, nil, fmt.Errorf("buffer terpendek")
	}
	tag := b[0]
	l := int(b[1])
	hdr := 2
	if l&0x80 != 0 {
		nLen := l & 0x7f
		if nLen == 0 || nLen > 4 || len(b) < 2+nLen {
			return berTLV{}, nil, fmt.Errorf("long-form length tidak wajar")
		}
		l = 0
		for _, c := range b[2 : 2+nLen] {
			l = l<<8 | int(c)
		}
		hdr = 2 + nLen
	}
	if l < 0 || l > snmpMaxPacketSize || len(b) < hdr+l {
		return berTLV{}, nil, fmt.Errorf("panjang konten melebihi buffer")
	}
	return berTLV{tag: tag, content: b[hdr : hdr+l]}, b[hdr+l:], nil
}

// decodeSNMPValue mengubah nilai varbind menjadi string terbaca.
func decodeSNMPValue(tag byte, b []byte) (typ, value, numeral string) {
	switch tag {
	case 0x02: // INTEGER
		v := int64(0)
		neg := len(b) > 0 && b[0]&0x80 != 0
		for _, c := range b {
			v = v<<8 | int64(c)
		}
		if neg {
			v -= int64(1) << uint(8*len(b))
		}
		if len(b) > 8 {
			return "INTEGER", fmt.Sprintf("(terpotong, %d byte)", len(b)), ""
		}
		return "INTEGER", fmt.Sprintf("%d", v), fmt.Sprintf("%d", v)
	case 0x04:
		return "OCTET STRING", string(b), ""
	case 0x06:
		oid := decodeOIDSubIDs(b)
		if oid == nil {
			return "OID", "", ""
		}
		return "OID", oidString(oid), ""
	case 0x05:
		return "NULL", "", ""
	case 0x40: // IPADDRESS
		if len(b) == 4 {
			return "IPADDRESS", net.IP(b).String(), ""
		}
		return "IPADDRESS", "", ""
	case 0x41: // COUNTER32
		if len(b) <= 4 {
			v := uint32(0)
			for _, c := range b {
				v = v<<8 | uint32(c)
			}
			return "COUNTER32", fmt.Sprintf("%d", v), fmt.Sprintf("%d", v)
		}
		return "COUNTER32", "", ""
	case 0x42: // GAUGE32
		if len(b) <= 4 {
			v := uint32(0)
			for _, c := range b {
				v = v<<8 | uint32(c)
			}
			return "GAUGE32", fmt.Sprintf("%d", v), fmt.Sprintf("%d", v)
		}
		return "GAUGE32", "", ""
	case 0x43: // TIMETICKS
		if len(b) <= 4 {
			v := uint32(0)
			for _, c := range b {
				v = v<<8 | uint32(c)
			}
			return "TIMETICKS", fmt.Sprintf("%d ms", v), fmt.Sprintf("%d", v)
		}
		return "TIMETICKS", "", ""
	case 0x46: // COUNTER64
		if len(b) <= 8 {
			v := uint64(0)
			for _, c := range b {
				v = v<<8 | uint64(c)
			}
			if v > math.MaxInt64 {
				return "COUNTER64", fmt.Sprintf("%d", v), ""
			}
			return "COUNTER64", fmt.Sprintf("%d", v), fmt.Sprintf("%d", v)
		}
		return "COUNTER64", "", ""
	default:
		return fmt.Sprintf("0x%02x", tag), "", ""
	}
}
