package tools

// pcap_summary — ringkasan file capture jaringan (M-E, PLAN/10 §2.4).
// READ-ONLY: baca file, tulis ringkasan. Tidak ada re-injection.
//
// Format didukung: classic pcap (magic a1b2c3d4 / d4c3b2a1) dan pcapng
// (baca EPB + linktype dari SHB/IDB pertama). Link layer: Ethernet (1);
// link lain → error jujur. Layer yang di-parse: IPv4/IPv6/ARP, TCP/UDP/
// ICMP, DNS query (UDP/53), HTTP request line (TCP/80), dan TLS handshake
// dalam satu segmen TCP (ClientHello → SNI/JA3, ServerHello → JA3S/versi/
// cipher/ALPN). Tanpa reassembly dan tanpa dekripsi.
//
// Output: hosts, protocol distribution, top talkers, DNS queries, HTTP
// requests, TLS metadata — bahan triage cepat, bukan pengganti Wireshark.

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"agent1337/internal/registry"
)

// PcapSummary membuat tool `pcap_summary`.
func PcapSummary() *registry.Tool {
	return &registry.Tool{
		Name:        "pcap_summary",
		Version:     "1.1.0",
		Category:    "analysis",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Summarize a network capture (classic pcap or pcapng, Ethernet link): host list, protocol distribution, top talkers, DNS queries, HTTP requests, and TLS metadata (SNI, JA3 client fingerprints, JA3S server fingerprints, negotiated version/cipher/ALPN) from single-segment handshakes. Read-only triage — not a full protocol analyzer.",
		Params: []registry.Param{
			{Name: "sample", Type: registry.ParamFile, Required: true,
				Description: "Capture file, \"att:<attachment_id>\""},
			{Name: "max_packets", Type: registry.ParamInt, Default: int64(50_000),
				Min: i64(100), Max: i64(500_000),
				Description: "Packet cap (default 50k)"},
		},
		Run: runPcapSummary,
	}
}

type pcapStats struct {
	Hosts      map[string]int64 `json:"-"` // ip → packet count
	Protocols  map[string]int64 `json:"-"`
	Talkers    map[string]int64 `json:"-"` // "a -> b" → bytes
	DNSQueries map[string]int64 `json:"-"`
	HTTPReqs   map[string]int64 `json:"-"` // "host path" → count
	ARP        int64            `json:"-"`

	// TLS: hanya handshake utuh dalam SATU segmen TCP (tanpa reassembly).
	// Map diinisialisasi lazy supaya struct literal lama di test/fuzz tetap
	// valid; tlsInc menangani map nil.
	TLSClientHellos int64            `json:"-"`
	TLSServerHellos int64            `json:"-"`
	TLSMalformed    int64            `json:"-"`
	TLSSNI          map[string]int64 `json:"-"`
	TLSJA3          map[string]int64 `json:"-"`
	TLSJA3S         map[string]int64 `json:"-"`
	TLSVersions     map[string]int64 `json:"-"`
	TLSCiphers      map[string]int64 `json:"-"`
	TLSALPN         map[string]int64 `json:"-"`
	TLSCapped       bool             `json:"-"`
}

// tlsMaxDistinct membatasi jumlah nilai unik yang disimpan per kategori
// TLS. Capture 50k paket bisa memuat puluhan ribu JA3 berbeda; tanpa cap,
// memori artifact membengkak tanpa manfaat triage.
const tlsMaxDistinct = 256

// tlsInc menaikkan hitungan key; map dibuat lazy dan key baru diabaikan
// setelah cap tercapai (hitungan key lama tetap jalan). Tanpa cap, file
// capture besar bisa menghabiskan memori.
func (st *pcapStats) tlsInc(m *map[string]int64, key string) {
	if key == "" {
		return
	}
	if *m == nil {
		*m = map[string]int64{}
	}
	if _, ok := (*m)[key]; !ok && len(*m) >= tlsMaxDistinct {
		st.TLSCapped = true
		return
	}
	(*m)[key]++
}

func runPcapSummary(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	path, _ := in.Params["sample"].(string)
	if path == "" {
		return registry.Output{}, fmt.Errorf("sample kosong — isi param sample dengan att:<id>")
	}
	maxPackets := int(intParam(in.Params, "max_packets", 50_000))

	f, err := os.Open(path)
	if err != nil {
		return registry.Output{}, fmt.Errorf("buka sampel: %w", err)
	}
	defer f.Close()
	name := filepath.Base(path)
	ev.Log("info", "pcap triage: "+name)

	// Deteksi format dari magic, lalu parse dari awal stream.
	st := &pcapStats{
		Hosts: map[string]int64{}, Protocols: map[string]int64{},
		Talkers: map[string]int64{}, DNSQueries: map[string]int64{}, HTTPReqs: map[string]int64{},
	}
	packets, dropped, err := summarizePcap(ctx, f, maxPackets, st, ev)
	if err != nil {
		return registry.Output{}, err
	}

	// Top list.
	topHosts := topN(st.Hosts, 20)
	topTalkers := topN(st.Talkers, 10)
	topDNS := topN(st.DNSQueries, 20)
	topHTTP := topN(st.HTTPReqs, 20)
	topSNI := topN(st.TLSSNI, 20)
	topJA3 := topN(st.TLSJA3, 20)
	topJA3S := topN(st.TLSJA3S, 20)
	topVersions := topN(st.TLSVersions, 10)
	topCiphers := topN(st.TLSCiphers, 20)
	topALPN := topN(st.TLSALPN, 10)

	if b, err := json.MarshalIndent(map[string]any{
		"file": name, "packets": packets, "truncatedPackets": dropped,
		"hosts": topHosts, "protocols": st.Protocols, "topTalkers": topTalkers,
		"dnsQueries": topDNS, "httpRequests": topHTTP,
		"tls": map[string]any{
			"clientHellos": st.TLSClientHellos,
			"serverHellos": st.TLSServerHellos,
			"malformed":    st.TLSMalformed,
			"capped":       st.TLSCapped,
			"sni":          topSNI,
			"ja3":          topJA3,
			"ja3s":         topJA3S,
			"versions":     topVersions,
			"ciphers":      topCiphers,
			"alpn":         topALPN,
		},
	}, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "pcap_summary.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	ev.Counter("packets", int64(packets))
	ev.Counter("hosts", int64(len(st.Hosts)))
	ev.Counter("tls_client_hellos", st.TLSClientHellos)
	ev.Counter("tls_server_hellos", st.TLSServerHellos)

	for _, kv := range topN(st.Protocols, 8) {
		ev.Row(registry.Row{Target: kv.K, State: "protocol", Detail: fmt.Sprintf("%d paket", int64(kv.V))})
	}
	for _, kv := range topTalkers {
		ev.Row(registry.Row{Target: kv.K, State: "talker", Detail: fmt.Sprintf("%d bytes", int64(kv.V))})
	}
	for _, kv := range topDNS {
		ev.Row(registry.Row{Target: kv.K, State: "dns_query", Detail: fmt.Sprintf("x%d", int64(kv.V))})
	}
	for _, kv := range topHTTP {
		ev.Row(registry.Row{Target: kv.K, State: "http_request", Detail: fmt.Sprintf("x%d", int64(kv.V))})
	}
	for _, kv := range topSNI {
		ev.Row(registry.Row{Target: kv.K, State: "tls_sni", Detail: fmt.Sprintf("x%d", int64(kv.V))})
	}
	for _, kv := range topJA3 {
		ev.Row(registry.Row{Target: kv.K, State: "tls_ja3", Detail: fmt.Sprintf("client x%d", int64(kv.V))})
	}
	for _, kv := range topJA3S {
		ev.Row(registry.Row{Target: kv.K, State: "tls_ja3s", Detail: fmt.Sprintf("server x%d", int64(kv.V))})
	}

	notes := []string{
		"read-only: capture dibaca, tidak ada paket yang di-inject/replay",
		"TLS: hanya handshake utuh dalam satu segmen TCP (tanpa reassembly); tidak ada dekripsi",
		"JA3 = MD5(versi,cipher,extension,group,point_format ClientHello) dengan GREASE dibuang; JA3S = MD5(versi,cipher,extension ServerHello)",
	}
	if st.TLSCapped {
		notes = append(notes, fmt.Sprintf("nilai unik TLS dibatasi %d per kategori — hitungan key baru diabaikan setelah cap", tlsMaxDistinct))
	}
	if dropped > 0 {
		notes = append(notes, fmt.Sprintf("%d paket melewati cap %d — naikkan max_packets bila perlu", dropped, maxPackets))
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "pcap_summary", Status: "ok",
			Counters: map[string]int64{
				"packets": int64(packets), "hosts": int64(len(st.Hosts)),
				"tls_client_hellos": st.TLSClientHellos, "tls_server_hellos": st.TLSServerHellos,
			},
			Samples: append(topSamples(topHosts, topTalkers), topTLSSamples(topSNI, topJA3, topJA3S)...),
			Notes:   notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "pcap_summary.json", Kind: "json"}},
	}, nil
}

// summarizePcap mendeteksi format (classic/pcapng) dari stream lalu
// mem-parse seluruh paket — dipakai tool run DAN fuzz target (satu jalur
// kode berarti properti "tidak boleh panic" diuji pada jalur produksi).
func summarizePcap(ctx context.Context, r io.ReadSeeker, maxPackets int, st *pcapStats, ev registry.Emitter) (int, int, error) {
	magic := make([]byte, 4)
	if _, err := io.ReadFull(r, magic); err != nil {
		return 0, 0, fmt.Errorf("file terlalu pendek")
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return 0, 0, err
	}
	switch {
	case isClassicPcap(magic):
		return parsePcapClassic(ctx, r, maxPackets, st, ev)
	case isPcapng(magic):
		return parsePcapng(ctx, r, maxPackets, st, ev)
	}
	return 0, 0, fmt.Errorf("bukan pcap/pcapng yang dikenali (magic %x)", binary.BigEndian.Uint32(magic))
}

// ---- format detection ----

func isClassicPcap(m []byte) bool {
	return binary.BigEndian.Uint32(m) == 0xa1b2c3d4 || binary.BigEndian.Uint32(m) == 0xd4c3b2a1 ||
		binary.BigEndian.Uint32(m) == 0xa1b23c4d || binary.BigEndian.Uint32(m) == 0x4d3cb2a1
}

func isPcapng(m []byte) bool {
	return binary.BigEndian.Uint32(m) == 0x0a0d0d0a
}

// ---- classic pcap ----

func parsePcapClassic(ctx context.Context, f io.Reader, maxPackets int, st *pcapStats, ev registry.Emitter) (int, int, error) {
	g := make([]byte, 24)
	if _, err := io.ReadFull(f, g); err != nil {
		return 0, 0, fmt.Errorf("global header: %w", err)
	}
	var bo binary.ByteOrder = binary.LittleEndian
	switch binary.BigEndian.Uint32(g[0:4]) {
	case 0xa1b2c3d4, 0xa1b23c4d:
		bo = binary.BigEndian
	case 0xd4c3b2a1, 0x4d3cb2a1:
		bo = binary.LittleEndian
	}
	linkType := bo.Uint32(g[20:24])
	if linkType != 1 {
		return 0, 0, fmt.Errorf("link type %d belum didukung (hanya Ethernet=1)", linkType)
	}

	count, dropped := 0, 0
	for {
		if err := ctx.Err(); err != nil {
			return count, dropped, fmt.Errorf("dibatalkan")
		}
		if count >= maxPackets {
			dropped++
			// tetap konsumsi record header untuk menghitung, tapi berhenti
			// membaca data supaya cepat — cukup break.
			break
		}
		h := make([]byte, 16)
		if _, err := io.ReadFull(f, h); err != nil {
			break // EOF normal
		}
		inclLen := bo.Uint32(h[8:12])
		if inclLen == 0 || inclLen > 262144 {
			return count, dropped, fmt.Errorf("ukuran paket tidak masuk akal: %d", inclLen)
		}
		data := make([]byte, inclLen)
		if _, err := io.ReadFull(f, data); err != nil {
			break
		}
		parseEthernet(data, st)
		count++
		if count%4096 == 0 {
			ev.Progress(0, 0)
		}
	}
	return count, dropped, nil
}

// ---- pcapng (minimal: SHB → IDB(linktype) → EPB) ----

func parsePcapng(ctx context.Context, f io.Reader, maxPackets int, st *pcapStats, ev registry.Emitter) (int, int, error) {
	count, dropped := 0, 0
	linkType := uint32(0)
	sawIDB := false
	for {
		if err := ctx.Err(); err != nil {
			return count, dropped, fmt.Errorf("dibatalkan")
		}
		h := make([]byte, 8)
		if _, err := io.ReadFull(f, h); err != nil {
			break
		}
		blockLen := binary.LittleEndian.Uint32(h[0:4])
		blockType := binary.LittleEndian.Uint32(h[4:8])
		if blockLen < 12 || blockLen > 32<<20 {
			return count, dropped, fmt.Errorf("panjang block tidak masuk akal: %d", blockLen)
		}
		body := make([]byte, blockLen-12)
		if _, err := io.ReadFull(f, body); err != nil {
			break
		}
		tail := make([]byte, 4)
		if _, err := io.ReadFull(f, tail); err != nil {
			break
		}
		switch blockType {
		case 0x00000001: // IDB
			if !sawIDB && len(body) >= 8 {
				linkType = uint32(binary.LittleEndian.Uint16(body[0:2])) // 2-byte linktype + reserved
				sawIDB = true
			}
		case 0x00000006: // EPB
			if !sawIDB {
				continue
			}
			if count >= maxPackets {
				dropped++
				continue
			}
			if len(body) < 16 {
				continue
			}
			capLen := binary.LittleEndian.Uint32(body[12:16])
			if capLen == 0 || int(capLen) > len(body)-16 {
				continue
			}
			parseEthernet(body[16:16+capLen], st)
			count++
			if count%4096 == 0 {
				ev.Progress(0, 0)
			}
		}
		// SHB/ISB/other: skip.
	}
	if sawIDB && linkType != 1 {
		return count, dropped, fmt.Errorf("link type %d belum didukung (hanya Ethernet=1)", linkType)
	}
	return count, dropped, nil
}

// ---- Ethernet/IP/TCP/UDP parsing ----

func parseEthernet(data []byte, st *pcapStats) {
	if len(data) < 14 {
		return
	}
	ethertype := binary.BigEndian.Uint16(data[12:14])
	offset := 14
	if ethertype == 0x8100 { // 802.1Q VLAN tag
		if len(data) < 18 {
			return
		}
		ethertype = binary.BigEndian.Uint16(data[16:18])
		offset = 18
	}
	payload := data[offset:]
	switch ethertype {
	case 0x0800:
		parseIPv4(payload, st)
	case 0x86dd:
		parseIPv6(payload, st)
	case 0x0806:
		st.Protocols["ARP"]++
	}
}

func parseIPv4(b []byte, st *pcapStats) {
	if len(b) < 20 || b[0]>>4 != 4 {
		return
	}
	ihl := int(b[0]&0x0f) * 4
	if ihl < 20 || len(b) < ihl {
		return
	}
	proto := b[9]
	src := netIP4(b[12:16])
	dst := netIP4(b[16:20])
	st.Hosts[src]++
	st.Hosts[dst]++
	payload := b[ihl:]
	switch proto {
	case 6:
		st.Protocols["TCP"]++
		parseTCP(payload, src, dst, st)
	case 17:
		st.Protocols["UDP"]++
		parseUDP(payload, src, dst, st)
	case 1:
		st.Protocols["ICMP"]++
	default:
		st.Protocols["IP proto "+fmt.Sprint(proto)]++
	}
}

func parseIPv6(b []byte, st *pcapStats) {
	if len(b) < 40 || b[0]>>4 != 6 {
		return
	}
	src := fmt.Sprintf("[%x:%x:%x:%x]", b[8:10], b[10:12], b[12:14], b[14:16])
	dst := fmt.Sprintf("[%x:%x:%x:%x]", b[24:26], b[26:28], b[28:30], b[30:32])
	st.Hosts[src]++
	st.Hosts[dst]++
	next := b[6]
	st.Protocols["IPv6"]++
	if next == 6 || next == 17 {
		_ = next
	}
}

func parseTCP(b []byte, src, dst string, st *pcapStats) {
	if len(b) < 20 {
		return
	}
	sport := binary.BigEndian.Uint16(b[0:2])
	dport := binary.BigEndian.Uint16(b[2:4])
	off := int(b[12]>>4) * 4
	if off < 20 || len(b) < off {
		return
	}
	payload := b[off:]
	key := src + " -> " + dst
	st.Talkers[key] += int64(len(payload))
	// HTTP request: payload mulai dengan method HTTP.
	if (dport == 80 || sport == 80) && len(payload) > 4 {
		line := string(payload)
		for _, method := range []string{"GET ", "POST ", "PUT ", "DELETE ", "HEAD "} {
			if strings.HasPrefix(line, method) {
				host := extractHeaderHost(line)
				path := line[strings.Index(line, " ")+1:]
				if i := strings.Index(path, " "); i > 0 {
					path = path[:i]
				}
				st.Protocols["HTTP"]++
				st.HTTPReqs[host+path]++
				return
			}
		}
	}
	// TLS handshake dalam satu segmen (ClientHello/ServerHello) → SNI/JA3/JA3S.
	// Cek awal murah; paket non-TLS langsung kembali.
	parseTLSPayload(payload, st)
}

func parseUDP(b []byte, src, dst string, st *pcapStats) {
	if len(b) < 8 {
		return
	}
	sport := binary.BigEndian.Uint16(b[0:2])
	dport := binary.BigEndian.Uint16(b[2:4])
	payload := b[8:]
	key := src + " -> " + dst
	st.Talkers[key] += int64(len(payload))
	if sport == 53 || dport == 53 {
		st.Protocols["DNS"]++
		if q := parseDNSQuestion(payload); q != "" {
			st.DNSQueries[q]++
		}
		return
	}
	if sport == 67 || dport == 67 {
		st.Protocols["DHCP"]++
		return
	}
	st.Protocols[fmt.Sprintf("UDP/%d", dport)]++
}

// parseDNSQuestion mengambil QNAME dari pesan DNS query pertama.
func parseDNSQuestion(p []byte) string {
	if len(p) < 12 {
		return ""
	}
	qd := binary.BigEndian.Uint16(p[4:6])
	if qd == 0 {
		return ""
	}
	var labels []string
	i := 12
	for i < len(p) {
		l := int(p[i])
		if l == 0 {
			break
		}
		if i+1+l > len(p) || l > 63 {
			return ""
		}
		labels = append(labels, string(p[i+1:i+1+l]))
		i += 1 + l
	}
	if len(labels) == 0 {
		return ""
	}
	return strings.Join(labels, ".")
}

func extractHeaderHost(raw string) string {
	for _, line := range strings.Split(raw, "\r\n") {
		if strings.HasPrefix(strings.ToLower(line), "host:") {
			return strings.TrimSpace(line[5:])
		}
	}
	return "(no host)"
}

func netIP4(b []byte) string {
	return fmt.Sprintf("%d.%d.%d.%d", b[0], b[1], b[2], b[3])
}

// topN mengurutkan map → pasangan key/value terurut value desc.
// Field EKSPOR dengan tag JSON: struct tak diekspor tidak dimarshal —
// hasilnya [] kosong yang terlihat seperti "tidak ada data".
type kv struct {
	K string `json:"k"`
	V int64  `json:"v"`
}

func topN(m map[string]int64, n int) []kv {
	out := make([]kv, 0, len(m))
	for k, v := range m {
		out = append(out, kv{k, v})
	}
	// Tie-break wajib: tanpa itu, entri dengan V sama diurutkan acak dan
	// pemotongan ke n mengambil yang berbeda tiap run — angka utama
	// pcap_summary jadi tidak reproducible pada data yang sama.
	sort.Slice(out, func(i, j int) bool {
		if out[i].V != out[j].V {
			return out[i].V > out[j].V
		}
		return out[i].K < out[j].K
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

func topSamples(hosts, talkers []kv) []string {
	var out []string
	for _, h := range hosts {
		if len(out) >= 5 {
			break
		}
		out = append(out, fmt.Sprintf("host %s (x%d)", h.K, h.V))
	}
	for _, t := range talkers {
		if len(out) >= 8 {
			break
		}
		out = append(out, fmt.Sprintf("talker %s (%d bytes)", t.K, t.V))
	}
	return out
}

// topTLSSamples merangkum SNI/JA3/JA3S teratas. Urutan input sudah
// deterministik (topN), jadi sampel tidak berubah antar run.
func topTLSSamples(sni, ja3, ja3s []kv) []string {
	var out []string
	for _, kv := range sni {
		if len(out) >= 10 {
			return out
		}
		out = append(out, fmt.Sprintf("tls sni %s (x%d)", kv.K, kv.V))
	}
	for _, kv := range ja3 {
		if len(out) >= 13 {
			return out
		}
		out = append(out, fmt.Sprintf("tls ja3 %s (x%d)", kv.K, kv.V))
	}
	for _, kv := range ja3s {
		if len(out) >= 16 {
			return out
		}
		out = append(out, fmt.Sprintf("tls ja3s %s (x%d)", kv.K, kv.V))
	}
	return out
}
