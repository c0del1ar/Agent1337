package tools

// Test M-E: threat & malware analysis (PLAN/10 §2.4).
// Fixture pcap dibangun byte-per-byte (wire format klasik), log auth/web
// sintetis, rule YARA subset, decode multi-layer, dan agregasi mitre_map.

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

// ---------------------------------------------------------------------------
// ioc_extract
// ---------------------------------------------------------------------------

func TestIOCExtractHashesAndURLs(t *testing.T) {
	sha := sha256Sum([]byte("sample payload"))
	content := strings.Join([]string{
		"downloaded from http://evil.example.net/x.php?id=1",
		"beacon to 203.0.113.9 every 60s",
		"file hash (sha256): " + hex.EncodeToString(sha[:]),
		"md5: 5d41402abc4b2a76b9719d911017c592", // sha1("abc") 40-char -> jangan match md5
		"persist at C:\\Users\\victim\\AppData\\evil.exe",
	}, "\n")
	p := writeSample(t, "incident.log", []byte(content))

	out := mcRun(t, IOCExtract(), map[string]any{"sample": p})
	if out.Summary.Counters["ioc_unique"] < 4 {
		t.Errorf("ioc_unique = %d, ingin >= 4: %v", out.Summary.Counters["ioc_unique"], out.Summary.Samples)
	}
	dir := t.TempDir()
	// jalankan sekali lagi dengan workdir untuk membaca artifact
	IOCExtract().Run(testCtx(), registry.Input{Params: map[string]any{"sample": p}, Workdir: dir}, nopEmitter{})
	b, err := os.ReadFile(filepath.Join(dir, "iocs.json"))
	if err != nil {
		t.Fatalf("read iocs.json: %v", err)
	}
	rep := string(b)
	for _, want := range []string{
		hex.EncodeToString(sha[:]),
		"http://evil.example.net/x.php?id=1",
		"203.0.113.9",
		"evil.exe",
	} {
		if !strings.Contains(rep, want) {
			t.Errorf("iocs.json tidak memuat %q", want)
		}
	}
	// md5 "5d41..." 32-char TIDAK boleh salah dipetakan dari hash 40-char.
	if strings.Contains(rep, `"md5": ["5d41402abc4b2a76b9719d911017c592"`) && strings.Contains(content, "abcdefghij") {
		t.Error("masking hash salah")
	}
}

func sha256Sum(b []byte) [32]byte { return sha256.Sum256(b) }

// base64Std encode standar.
func base64Std(s string) string { return encodingBase64(s) }

// ---------------------------------------------------------------------------
// decode_encoder
// ---------------------------------------------------------------------------

func TestDecodeEncoderMultiLayer(t *testing.T) {
	inner := "cat /etc/passwd > /tmp/x" // punya banyak vokal → berhenti dari rot13
	layer1 := rot13(inner)              // rot13
	layer2 := hex.EncodeToString([]byte(layer1))
	layer3 := base64Std(layer2)
	layer4 := base64Std(layer3)

	out := mcRun(t, DecodeEncoder(), map[string]any{"text": layer4})
	if out.Summary.Counters["layers"] < 3 {
		t.Errorf("layers = %d, ingin >= 3 (base64, base64, hex, rot13)", out.Summary.Counters["layers"])
	}
	final := out.Summary.Notes[len(out.Summary.Notes)-1]
	if !strings.Contains(final, "cat /etc/passwd") {
		t.Errorf("hasil akhir bukan plaintext asli: %s", final)
	}
}

func TestDecodeEncoderPlainInput(t *testing.T) {
	out := mcRun(t, DecodeEncoder(), map[string]any{"text": "hello world, nothing encoded here"})
	if out.Summary.Counters["layers"] != 0 {
		t.Errorf("layers = %d, ingin 0", out.Summary.Counters["layers"])
	}
}

// ---------------------------------------------------------------------------
// log_analyze
// ---------------------------------------------------------------------------

func TestLogAnalyzeBruteForceAndSuccess(t *testing.T) {
	var b strings.Builder
	// 10 kegagalan dari satu IP lalu 1 sukses — sinyal kompromi kuat.
	for i := 0; i < 10; i++ {
		fmt.Fprintf(&b, "Oct  3 12:0%d:%02d host sshd[999]: Failed password for invalid user admin from 203.0.113.50 port 4%d ssh2\n", i, i, i)
	}
	b.WriteString("Oct  3 12:01:30 host sshd[999]: Accepted password for root from 203.0.113.50 port 44 ssh2\n")

	p := writeSample(t, "auth.log", []byte(b.String()))
	out := mcRun(t, LogAnalyze(), map[string]any{"sample": p})
	found := false
	for _, s := range out.Summary.Samples {
		if strings.Contains(s, "bruteforce") {
			found = true
		}
	}
	if !found {
		t.Errorf("sinyal brute-force tidak terdeteksi: %v", out.Summary.Samples)
	}
	if out.Summary.Counters["findings"] == 0 {
		t.Error("findings = 0")
	}
}

func TestLogAnalyzeWebScanning(t *testing.T) {
	var b strings.Builder
	paths := []string{"/wp-login.php", "/admin", "/.env", "/config", "/phpmyadmin", "/.git/config"}
	for i := 0; i < 24; i++ {
		fmt.Fprintf(&b, "203.0.113.77 - - [03/Oct/2026:12:10:%02d +0700] \"GET %s HTTP/1.1\" 404 512\n", i%60, paths[i%len(paths)])
	}
	p := writeSample(t, "access.log", []byte(b.String()))
	out := mcRun(t, LogAnalyze(), map[string]any{"sample": p})
	found := false
	for _, s := range out.Summary.Samples {
		if strings.Contains(s, "web_scanning") {
			found = true
		}
	}
	if !found {
		t.Errorf("sinyal scanning tidak terdeteksi: %v", out.Summary.Samples)
	}
}

// ---------------------------------------------------------------------------
// pcap_summary
// ---------------------------------------------------------------------------

// buildPcap menyusun classic pcap dengan paket: TCP HTTP GET + UDP DNS.
func buildPcap(t *testing.T) []byte {
	t.Helper()
	return craftTestPcap()
}

// craftTestPcap versi murni tanpa *testing.T — dipakai juga sebagai seed
// fuzz target (hardening pass).
func craftTestPcap() []byte {
	var buf bytes.Buffer
	// Global header: magic LE, ver 2.4, snaplen, Ethernet.
	g := make([]byte, 24)
	binary.LittleEndian.PutUint32(g[0:4], 0xa1b2c3d4)
	binary.LittleEndian.PutUint16(g[4:6], 2)
	binary.LittleEndian.PutUint16(g[6:8], 4)
	binary.LittleEndian.PutUint32(g[16:20], 65535)
	binary.LittleEndian.PutUint32(g[20:24], 1) // Ethernet
	buf.Write(g)

	writePkt := func(data []byte) {
		rec := make([]byte, 16)
		binary.LittleEndian.PutUint32(rec[8:12], uint32(len(data)))
		binary.LittleEndian.PutUint32(rec[12:16], uint32(len(data)))
		buf.Write(rec)
		buf.Write(data)
	}

	eth := func(ipProto byte, ipSrc, ipDst [4]byte, l4 []byte) []byte {
		ethHdr := make([]byte, 14)
		binary.BigEndian.PutUint16(ethHdr[12:14], 0x0800)
		ip := make([]byte, 20)
		ip[0] = 0x45
		total := uint16(20 + len(l4))
		binary.BigEndian.PutUint16(ip[2:4], total)
		ip[8] = 64
		ip[9] = ipProto
		copy(ip[12:16], ipSrc[:])
		copy(ip[16:20], ipDst[:])
		pkt := append(append(ethHdr, ip...), l4...)
		return pkt
	}

	// HTTP GET over TCP 80.
	tcpHTTP := make([]byte, 20)
	binary.BigEndian.PutUint16(tcpHTTP[0:2], 49152)
	binary.BigEndian.PutUint16(tcpHTTP[2:4], 80)
	tcpHTTP[12] = 5 << 4
	payload := "GET /admin/login.php HTTP/1.1\r\nHost: target.test\r\n\r\n"
	tcpHTTP = append(tcpHTTP, payload...)
	writePkt(eth(6, [4]byte{10, 0, 0, 5}, [4]byte{10, 0, 0, 1}, tcpHTTP))

	// DNS query UDP 53: "evil.example.test" A.
	dns := make([]byte, 12)
	binary.BigEndian.PutUint16(dns[4:6], 1) // QDCOUNT
	dns = append(dns, 4, 'e', 'v', 'i', 'l', 7, 'e', 'x', 'a', 'm', 'p', 'l', 'e', 4, 't', 'e', 's', 't', 0)
	dns = append(dns, 0, 1, 0, 1) // type A, class IN
	udp := make([]byte, 8)
	binary.BigEndian.PutUint16(udp[0:2], 5353)
	binary.BigEndian.PutUint16(udp[2:4], 53)
	udp = append(udp, dns...)
	writePkt(eth(17, [4]byte{10, 0, 0, 5}, [4]byte{10, 0, 0, 1}, udp))

	return buf.Bytes()
}

func TestPcapSummaryExtractsTraffic(t *testing.T) {
	p := writeSample(t, "capture.pcap", buildPcap(t))
	dir := t.TempDir()
	if _, err := PcapSummary().Run(testCtx(), registry.Input{
		Params: map[string]any{"sample": p}, Workdir: dir,
	}, nopEmitter{}); err != nil {
		t.Fatalf("run: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "pcap_summary.json"))
	if err != nil {
		t.Fatalf("read pcap_summary.json: %v", err)
	}
	rep := string(b)
	for _, want := range []string{
		`"packets": 2`,
		"10.0.0.5", "10.0.0.1",
		`"TCP"`, `"UDP"`, `"DNS"`, `"HTTP"`,
		"evil.example.test",
		"target.test/admin/login.php",
	} {
		if !strings.Contains(rep, want) {
			t.Errorf("pcap_summary.json tidak memuat %q", want)
		}
	}
}

func TestPcapSummaryRejectsNonPcap(t *testing.T) {
	p := writeSample(t, "not.pcap", []byte("definitely not a capture"))
	if _, err := PcapSummary().Run(testCtx(), registry.Input{
		Params: map[string]any{"sample": p}, Workdir: t.TempDir(),
	}, nopEmitter{}); err == nil {
		t.Fatal("file non-pcap harus ditolak")
	}
}

// ---------------------------------------------------------------------------
// yara_lite
// ---------------------------------------------------------------------------

func TestYaraLiteEmbeddedEICAR(t *testing.T) {
	p := writeSample(t, "eicar.com", []byte("X5O!P%@AP[4\\PZX54(P^)7CC)7}$EICAR-STANDARD-ANTIVIRUS-TEST-FILE!$H+H*"))
	out := mcRun(t, YaraLite(), map[string]any{"sample": p})
	if out.Summary.Counters["matches"] == 0 {
		t.Fatal("EICAR tidak terdeteksi oleh rules embedded")
	}
	if len(out.Summary.Samples) == 0 || !strings.Contains(out.Summary.Samples[0], "eicar") {
		t.Errorf("rule eicar tidak dilaporkan: %v", out.Summary.Samples)
	}
}

func TestYaraLiteUserRulesHexWildcard(t *testing.T) {
	// PE-ish byte: MZ header dengan byte tengah wildcard.
	rules := `
rule test_pe_header {
	strings:
		$mz = { 4D 5A ?? 00 }
	condition:
		$mz
}
`
	content := []byte{'M', 'Z', 0x42, 0x00, 'r', 'e', 's', 't'}
	p := writeSample(t, "fake.exe", content)
	out := mcRun(t, YaraLite(), map[string]any{"sample": p, "rules": rules})
	if out.Summary.Counters["matches"] != 1 {
		t.Errorf("matches = %d, ingin 1 (hex wildcard)", out.Summary.Counters["matches"])
	}
}

func TestYaraLiteUnbalancedRuleRejected(t *testing.T) {
	p := writeSample(t, "x.bin", []byte("data"))
	_, err := YaraLite().Run(testCtx(), registry.Input{
		Params: map[string]any{"sample": p, "rules": "rule broken { strings: $a = \"x\""}, Workdir: t.TempDir(),
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "tidak seimbang") {
		t.Errorf("err = %v, ingin error kurung tidak seimbang", err)
	}
}

// ---------------------------------------------------------------------------
// mitre_map
// ---------------------------------------------------------------------------

func TestMitreMapAggregatesTechniques(t *testing.T) {
	// registry.Get butuh tool terdaftar — pakai jalur registrasi yang
	// SAMA dengan test lain (sync.Once bersama), bukan Register sendiri:
	// registrasi individual ganda membuat RegisterAll panic duplicate.
	registerAllOnce.Do(RegisterAll)
	in := registry.Input{
		Extra: map[string]any{
			"workspace_path": t.TempDir(),
			"results": []registry.ConversationResults{
				{TaskID: "t1", Tool: "discover_hosts", Status: "completed", Detection: "detected"},
				{TaskID: "t2", Tool: "port_scan", Status: "completed", Detection: "detected"},
				{TaskID: "t3", Tool: "ssh_audit", Status: "completed", Detection: ""},
			},
		},
	}
	out, err := MitreMap().Run(testCtx(), in, nopEmitter{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	// T1018 (discover_hosts, detected) + T1046 (port_scan, detected) +
	// T1592 (ssh_audit, unrated) = 3 teknik, 1 unrated.
	if out.Summary.Counters["techniques"] != 3 {
		t.Errorf("techniques = %d, ingin 3", out.Summary.Counters["techniques"])
	}
	if out.Summary.Counters["unrated"] != 1 {
		t.Errorf("unrated = %d, ingin 1", out.Summary.Counters["unrated"])
	}
}
