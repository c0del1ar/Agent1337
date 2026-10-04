package tools

// Pengujian snmp_walk (PLAN/10 §2.1): BER round-trip, walk berantai
// GETNEXT terhadap agent UDP palsu, keluar-subtree, noSuchName, dan
// jaminan community string tidak pernah muncul di artifact.

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"agent1337/internal/registry"
)

// ---- BER unit: self-consistency encoder ↔ decoder ----

func TestBuildGetNextRoundTrip(t *testing.T) {
	oid := []uint64{1, 3, 6, 1, 2, 1, 2, 2, 1, 1, 12345} // sub-id > 127 → multi-byte
	pkt := buildGetNextRequest("pub-secret", 0x01020304, oid)

	// Decoder mengharapkan GetResponse (A2); untuk memverifikasi
	// request kita baca manual: SEQ → version, community, PDU A1.
	msgBody, err := berExpect(pkt, 0x30)
	if err != nil {
		t.Fatalf("outer SEQUENCE: %v", err)
	}
	ver, rest, err := berNextTLV(msgBody)
	if err != nil || ver.content[0] != 0x01 {
		t.Fatalf("version: %v", err)
	}
	commTLV, rest, err := berNextTLV(rest)
	if err != nil || string(commTLV.content) != "pub-secret" {
		t.Fatalf("community: %v", err)
	}
	pduTLV, _, err := berNextTLV(rest)
	if err != nil || pduTLV.tag != 0xA1 {
		t.Fatalf("PDU tag: %v", err)
	}
	// reqID
	idTLV, body, err := berNextTLV(pduTLV.content)
	if err != nil {
		t.Fatalf("reqid: %v", err)
	}
	got := uint32(0)
	for _, b := range idTLV.content {
		got = got<<8 | uint32(b)
	}
	if got != 0x01020304 {
		t.Errorf("reqID = %#x, ingin %#x", got, 0x01020304)
	}
	// Lewati error-status + error-index, lalu varbind list.
	_, body, err = berNextTLV(body)
	if err != nil {
		t.Fatalf("error-status: %v", err)
	}
	_, body, err = berNextTLV(body)
	if err != nil {
		t.Fatalf("error-index: %v", err)
	}
	listTLV, _, err := berNextTLV(body)
	if err != nil {
		t.Fatalf("varbind list: %v", err)
	}
	vbTLV, _, err := berNextTLV(listTLV.content)
	if err != nil {
		t.Fatalf("varbind: %v", err)
	}
	oidTLV, _, err := berNextTLV(vbTLV.content)
	if err != nil {
		t.Fatalf("oid tlv: %v", err)
	}
	if gotOID := decodeOIDSubIDs(oidTLV.content); gotOID == nil || oidString(gotOID) != oidString(oid) {
		t.Errorf("OID round-trip gagal: %v", gotOID)
	}
}

func TestParseOIDValidasi(t *testing.T) {
	if _, err := ParseOID("1.3.6.1.2.1.2"); err != nil {
		t.Errorf("OID valid ditolak: %v", err)
	}
	if _, err := ParseOID("5.1.2"); err == nil {
		t.Error("sub-id pertama > 2 harus ditolak")
	}
	if _, err := ParseOID("1.99.2"); err == nil {
		t.Error("sub-id kedua > 40 harus ditolak")
	}
	if _, err := ParseOID("1.3.a"); err == nil {
		t.Error("sub-id non-angka harus ditolak")
	}
	// 1024 dalam base-128: 0x88 (continuation) + 0x00.
	if got := decodeOIDSubIDs([]byte{0x2b, 0x06, 0x01, 0x88, 0x00}); oidString(got) != "1.3.6.1.1024" {
		t.Errorf("multi-byte sub-id decode = %v", got)
	}
}

// ---- Fake SNMP agent ----

type fakeAgent struct {
	conn net.PacketConn
	// values dibaca read-only oleh goroutine serve; requests di-mu karena
	// ditulis serve dan dibaca test (race detector).
	mu       sync.Mutex
	requests []string
	values   []snmpVarbind
	noSuch   bool
}

func startFakeAgent(t *testing.T, chain []string, vbs []snmpVarbind, noSuch bool) *fakeAgent {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen udp: %v", err)
	}
	a := &fakeAgent{conn: conn, values: vbs, noSuch: noSuch}
	go a.serve()
	t.Cleanup(func() { conn.Close() })
	return a
}

func (a *fakeAgent) serve() {
	buf := make([]byte, 4096)
	for {
		n, from, err := a.conn.ReadFrom(buf)
		if err != nil {
			return
		}
		a.handle(buf[:n], from)
	}
}

func (a *fakeAgent) requestCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.requests)
}

func (a *fakeAgent) handle(pkt []byte, from net.Addr) {
	// Parse request secukupnya: SEQ → version, community, PDU(A1) → reqID.
	msgBody, err := berExpect(pkt, 0x30)
	if err != nil {
		return
	}
	_, rest, err := berNextTLV(msgBody)
	if err != nil {
		return
	}
	commTLV, rest, err := berNextTLV(rest)
	if err != nil {
		return
	}
	a.mu.Lock()
	a.requests = append(a.requests, string(commTLV.content))
	i := len(a.requests) - 1
	a.mu.Unlock()
	pduTLV, _, err := berNextTLV(rest)
	if err != nil || pduTLV.tag != 0xA1 {
		return
	}
	idTLV, _, err := berNextTLV(pduTLV.content)
	if err != nil {
		return
	}

	// Susun jawaban berikutnya: varbind values[i], lalu satu varbind di
	// luar subtree untuk menghentikan walk.
	switch {
	case a.noSuch:
		a.sendResponse(idTLV.content, nil, snmpErrNoSuchName, from)
		return
	case i < len(a.values):
		vb := a.values[i]
		a.sendResponse(idTLV.content, &vb, 0, from)
	case i == len(a.values):
		stop := snmpVarbind{OID: "1.3.6.1.4.1.999999", Type: "NULL"}
		a.sendResponse(idTLV.content, &stop, 0, from)
	default:
		return
	}
}

// sendResponse mengirim GetResponse generik dengan satu varbind (atau
// kosong bila oid nil).
func (a *fakeAgent) sendResponse(reqID []byte, vb *snmpVarbind, errStatus int, from net.Addr) {
	pdu := []byte{}
	pdu = append(pdu, berAppendTLV(nil, 0x02, reqID)...)
	pdu = append(pdu, berAppendTLV(nil, 0x02, []byte{byte(errStatus)})...)
	pdu = append(pdu, berAppendTLV(nil, 0x02, []byte{0x00})...)
	var list []byte
	if vb != nil {
		list = append(list, berAppendTLV(nil, 0x30, encodeVarbind(*vb))...)
	}
	pdu = append(pdu, berAppendTLV(nil, 0x30, list)...)
	pduA2 := berAppendTLV(nil, 0xA2, pdu)

	var msg []byte
	msg = berAppendTLV(msg, 0x02, []byte{0x01})
	msg = berAppendTLV(msg, 0x04, []byte("public"))
	msg = append(msg, pduA2...)
	a.conn.WriteTo(berAppendTLV(nil, 0x30, msg), from)
}

func encodeVarbind(vb snmpVarbind) []byte {
	oid, _ := ParseOID(vb.OID)
	var body []byte
	body = berAppendOID(body, oid)
	switch vb.Type {
	case "OCTET STRING":
		body = berAppendTLV(body, 0x04, []byte(vb.Value))
	case "INTEGER":
		body = berAppendTLV(body, 0x02, []byte{byte(atoiSmall(vb.Numeral))})
	case "GAUGE32":
		body = berAppendTLV(body, 0x42, []byte{byte(atoiSmall(vb.Numeral)), 0x00})
	case "TIMETICKS":
		body = berAppendTLV(body, 0x43, []byte{0x00, byte(atoiSmall(vb.Numeral))})
	default:
		body = berAppendTLV(body, 0x05, nil)
	}
	return body
}

func atoiSmall(s string) int64 {
	n := int64(0)
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int64(c-'0')
	}
	return n
}

// ---- End-to-end: walk terhadap agent palsu ----

func runSnmp(t *testing.T, params map[string]any) (registry.Output, string) {
	t.Helper()
	dir := t.TempDir()
	out, err := SnmpWalk().Run(testCtx(), registry.Input{Params: params, Workdir: dir}, nopEmitter{})
	if err != nil {
		t.Fatalf("run snmp_walk: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "snmp_walk.json"))
	if err != nil {
		t.Fatalf("artifact hilang: %v", err)
	}
	return out, string(raw)
}

func TestSnmpWalkChainAndExitOnSubtree(t *testing.T) {
	values := []snmpVarbind{
		{OID: "1.3.6.1.2.1.2.1.0", Type: "INTEGER", Numeral: "2", Value: "2"},
		{OID: "1.3.6.1.2.1.2.2.1.2.1", Type: "OCTET STRING", Value: "eth0"},
		{OID: "1.3.6.1.2.1.2.2.1.5.1", Type: "GAUGE32", Numeral: "1000000000", Value: "1000000000"},
	}
	agent := startFakeAgent(t, nil, values, false)
	addr := agent.conn.LocalAddr().(*net.UDPAddr).String()

	out, raw := runSnmp(t, map[string]any{
		"targets":    []string{addr},
		"community":  "snmp-leak-check",
		"subtree":    "1.3.6.1.2.1.2",
		"timeout_ms": int64(1000),
	})
	if out.Summary.Counters["varbinds"] != 3 {
		t.Errorf("varbinds = %d, ingin 3", out.Summary.Counters["varbinds"])
	}
	var rep snmpWalkReport
	if err := json.Unmarshal([]byte(raw), &rep); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(rep.Varbinds) != 3 || rep.Varbinds[2].OID != "1.3.6.1.2.1.2.2.1.5.1" {
		t.Errorf("varbind terakhir = %+v", rep.Varbinds)
	}
	// Community TIDAK boleh bocor ke artifact.
	if strings.Contains(raw, "snmp-leak-check") {
		t.Error("community string bocor ke artifact")
	}
	if got := agent.requestCount(); got != 4 { // 3 hit + 1 untuk keluar subtree
		t.Errorf("jumlah request = %d, ingin 4", got)
	}
}

func TestSnmpWalkNoSuchName(t *testing.T) {
	agent := startFakeAgent(t, nil, nil, true)
	addr := agent.conn.LocalAddr().(*net.UDPAddr).String()
	out, raw := runSnmp(t, map[string]any{
		"targets":   []string{addr},
		"community": "public",
		"subtree":   "1.3.6.1.2.1.99",
	})
	if out.Summary.Status != "ok" {
		t.Errorf("status = %s, ingin ok (noSuchName bukan error fatal)", out.Summary.Status)
	}
	if !strings.Contains(raw, "noSuchName") {
		t.Error("catatan noSuchName hilang dari artifact")
	}
}
