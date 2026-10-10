package tools

// blocklist_check — cek IP terhadap daftar blokir publik yang diunduh
// ke mesin ini: Tor exit, Spamhaus DROP + DROPv6, IPsum, dan Feodo C2.
// READ-ONLY + PASIF dengan jaminan privasi LEBIH KUAT dari tool pasif
// lain: daftar yang diunduh, bukan IP target yang dikirim — IP target
// TIDAK PERNAH meninggalkan mesin, pencocokan 100% lokal.
//
// Alamat privat/loopback/link-local tidak dicocokkan (daftar publik
// hanya berisi alamat internet). "clean" bukan jaminan aman: daftar
// bisa lag/kedaluwarsa — lihat tanggal daftar di artifact.

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"agent1337/internal/registry"
)

// URL daftar blokir; test mengganti var ini.
var (
	blocklistTorURL    = "https://check.torproject.org/torbulkexitlist"
	blocklistDropURL   = "https://www.spamhaus.org/drop/drop.txt"
	blocklistDropV6URL = "https://www.spamhaus.org/drop/dropv6.txt"
	blocklistIPsumBase = "https://raw.githubusercontent.com/stamparm/ipsum/master/levels"
	blocklistFeodoURL  = "https://feodotracker.abuse.ch/downloads/ipblocklist.csv"
)

// blocklistReadCap batas byte per daftar (IPsum level rendah bisa ~1MB+).
const blocklistReadCap = 8 << 20

// blocklistSourceNames nama sumber yang dikenal.
var blocklistSourceNames = []string{"tor", "drop", "dropv6", "ipsum", "feodo"}

// BlocklistCheck mengembalikan definisi tool `blocklist_check`.
func BlocklistCheck() *registry.Tool {
	return &registry.Tool{
		Name:        "blocklist_check",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1596.005",
		MitreName:   "Search Open Technical Databases: Scan Databases",
		MaxTargets:  32,
		ChainStates: []string{"listed"},
		Description: "Check IPs against public blocklists downloaded to this machine: Tor exit nodes, Spamhaus DROP + DROPv6 (hijacked netblocks), IPsum (aggregated blocklists), and Feodo Tracker C2 IPs. The target IPs never leave the machine — only the lists are fetched; matching is fully local. Private/loopback IPs are classified offline. 'clean' is not a guarantee: lists can lag. Listed IPs chain via task:<task_id>.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "IP addresses to check against the blocklists; may reference a previous task with task:<task_id>"},
			{Name: "sources", Type: registry.ParamString, Default: "tor,drop,dropv6,ipsum,feodo",
				Description: "Comma-separated lists to use: tor, drop, dropv6, ipsum, feodo"},
			{Name: "ipsum_min_level", Type: registry.ParamInt, Default: int64(3), Min: i64(1), Max: i64(8),
				Description: "IPsum level: number of source lists an IP must appear in (1..8)"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(15000), Min: i64(1000), Max: i64(60000),
				Description: "HTTP timeout per list download in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(3), Min: i64(1), Max: i64(5),
				Description: "Parallel list downloads"},
		},
		Run: runBlocklistCheck,
	}
}

type blocklistResult struct {
	Target      string   `json:"target"`
	State       string   `json:"state"` // listed|clean|private|invalid|error
	Hits        []string `json:"hits,omitempty"`
	Detail      string   `json:"detail,omitempty"`
	RateLimited bool     `json:"rate_limited,omitempty"`
}

type blocklistListInfo struct {
	Source     string `json:"source"`
	Entries    int    `json:"entries"`
	LastUpdate string `json:"last_update,omitempty"`
	Error      string `json:"error,omitempty"`
}

type blocklistArtifact struct {
	Lists   []blocklistListInfo `json:"lists"`
	Results []blocklistResult   `json:"results"`
}

// blocklistCIDR satu entri CIDR dari DROP/DROPv6 dengan nomor SBL.
type blocklistCIDR struct {
	Net *net.IPNet
	SBL string
}

// blocklistSets hasil parse semua daftar.
type blocklistSets struct {
	tor    map[string]bool
	drop   []blocklistCIDR
	dropv6 []blocklistCIDR
	ipsum  map[string]bool
	feodo  map[string]string // ip → nama malware
}

func runBlocklistCheck(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, _ := in.Params["targets"].([]string)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 15000)) * time.Millisecond
	concurrency := int(intParam(in.Params, "concurrency", 3))
	if concurrency < 1 {
		concurrency = 1
	}
	ipsumLevel := int(intParam(in.Params, "ipsum_min_level", 3))

	sourcesRaw := strParam(in.Params, "sources", "tor,drop,dropv6,ipsum,feodo")
	sources := splitCommaList(sourcesRaw)
	if len(sources) == 0 {
		return registry.Output{}, fmt.Errorf("sources kosong")
	}
	known := map[string]bool{}
	for _, s := range blocklistSourceNames {
		known[s] = true
	}
	requested := map[string]bool{}
	for _, s := range sources {
		s = strings.ToLower(strings.TrimSpace(s))
		if !known[s] {
			return registry.Output{}, fmt.Errorf("sumber tidak dikenal: %q (pilihan: %s)", s, strings.Join(blocklistSourceNames, ", "))
		}
		requested[s] = true
	}

	client := &http.Client{Timeout: timeout}

	// Unduh + parse semua daftar paralel.
	type listFetch struct {
		source string
		sets   *blocklistSets
		info   blocklistListInfo
	}
	fetches := make([]listFetch, 0, len(requested))
	for _, s := range blocklistSourceNames {
		if requested[s] {
			fetches = append(fetches, listFetch{source: s})
		}
	}
	totalFetches := int64(len(fetches))
	ev.Progress(0, totalFetches)

	sets := &blocklistSets{
		tor:   map[string]bool{},
		ipsum: map[string]bool{},
		feodo: map[string]string{},
	}
	var rateLimited atomic.Bool
	doneFetch := atomic.Int64{}
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(concurrency)
	for i := range fetches {
		i := i
		g.Go(func() error {
			if err := gctx.Err(); err != nil {
				return nil
			}
			f := &fetches[i]
			info, err := fetchBlocklist(gctx, client, f.source, ipsumLevel, sets)
			if err != nil {
				f.info = blocklistListInfo{Source: f.source, Error: err.Error()}
				if strings.Contains(err.Error(), "HTTP 429") {
					rateLimited.Store(true)
				}
			} else {
				f.info = info
			}
			ev.Progress(doneFetch.Add(1), totalFetches)
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return registry.Output{}, err
	}
	if err := ctx.Err(); err != nil {
		return registry.Output{}, fmt.Errorf("dibatalkan")
	}

	lists := make([]blocklistListInfo, 0, len(fetches))
	loaded := 0
	listErrors := 0
	for _, f := range fetches {
		lists = append(lists, f.info)
		if f.info.Error != "" {
			listErrors++
		} else {
			loaded++
		}
	}
	sort.Slice(lists, func(i, j int) bool { return lists[i].Source < lists[j].Source })

	if loaded == 0 {
		return registry.Output{}, fmt.Errorf("semua daftar gagal diunduh — tidak ada yang bisa dicek")
	}

	// Cocokkan tiap target secara LOKAL — tidak ada request per target.
	results := make([]blocklistResult, 0, len(targets))
	for _, raw := range targets {
		t := strings.TrimSpace(raw)
		res := blocklistResult{Target: t}
		ip := net.ParseIP(t)
		switch {
		case ip == nil:
			res.State = "invalid"
			res.Detail = "bukan alamat IP"
		case ipGeoIsBogon(ip):
			res.State = "private"
			res.Detail = "alamat privat/loopback/link-local — tidak relevan untuk daftar publik"
		default:
			hits := matchBlocklists(sets, ip)
			if len(hits) == 0 {
				res.State = "clean"
				res.Detail = fmt.Sprintf("tidak ada di %d list yang dicek", loaded)
			} else {
				res.State = "listed"
				res.Hits = hits
				res.Detail = strings.Join(hits, "; ")
			}
		}
		results = append(results, res)
	}

	// Deterministik: urut target.
	sort.Slice(results, func(i, j int) bool { return results[i].Target < results[j].Target })

	counts := map[string]int64{}
	for _, res := range results {
		counts[res.State]++
		ev.Row(registry.Row{Target: res.Target, State: res.State, Detail: sanitizeDetail(res.Detail), Extra: marshalAny(res)})
	}

	for _, c := range []struct {
		key string
		n   int64
	}{
		{"targets", int64(len(targets))},
		{"listed", counts["listed"]},
		{"clean", counts["clean"]},
		{"private", counts["private"]},
		{"invalid", counts["invalid"]},
		{"errors", counts["error"]},
		{"lists_loaded", int64(loaded)},
		{"list_errors", int64(listErrors)},
		{"rate_limited", boolCount(rateLimited.Load())},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writeBlocklistArtifact(in.Workdir, lists, results); err != nil {
		ev.Log("error", "failed writing artifact: "+err.Error())
		return registry.Output{}, err
	}

	samples := make([]string, 0, 20)
	for _, res := range results {
		if len(samples) >= 20 {
			break
		}
		switch res.State {
		case "listed":
			samples = append(samples, res.Target+" → "+truncateFor(strings.Join(res.Hits, "; "), 120))
		case "clean":
			samples = append(samples, res.Target+" → clean ("+itoa(loaded)+" list)")
		case "private":
			samples = append(samples, res.Target+" → privat/loopback")
		default:
			samples = append(samples, res.Target+" → "+res.State+": "+truncateFor(res.Detail, 100))
		}
	}

	notes := []string{
		"read-only + pasif: HANYA daftar yang diunduh — IP target tidak pernah dikirim ke layanan mana pun, pencocokan 100% lokal",
		"'clean' bukan jaminan aman: daftar blokir bisa lag/kedaluwarsa (tanggal daftar tercatat di artifact blocklist_check.json)",
		"alamat privat/loopback/link-local tidak dicocokkan — daftar publik hanya berisi alamat internet",
	}
	for _, l := range lists {
		if l.Error != "" {
			notes = append(notes, "daftar "+l.Source+" gagal: "+l.Error)
		}
	}

	summary := registry.SummarySpec{
		Tool: "blocklist_check",
		Counters: map[string]int64{
			"targets": int64(len(targets)), "listed": counts["listed"],
			"clean": counts["clean"], "private": counts["private"],
			"invalid": counts["invalid"], "errors": counts["error"],
			"lists_loaded": int64(loaded), "list_errors": int64(listErrors),
			"rate_limited": boolCount(rateLimited.Load()),
		},
		Samples: samples,
		Notes:   notes,
	}
	ev.Log("info", fmt.Sprintf("blocklist_check finished: %d listed, %d clean, %d/%d list dimuat",
		counts["listed"], counts["clean"], loaded, len(fetches)))

	return registry.Output{
		Summary:   summary,
		Artifacts: []registry.ArtifactRef{{Name: "blocklist_check.json", Kind: "json"}},
	}, nil
}

// fetchBlocklist mengunduh + parse satu daftar. Menulis ke sets (satu
// goroutine per sumber, aman).
func fetchBlocklist(ctx context.Context, client *http.Client, source string, ipsumLevel int, sets *blocklistSets) (blocklistListInfo, error) {
	url := ""
	switch source {
	case "tor":
		url = blocklistTorURL
	case "drop":
		url = blocklistDropURL
	case "dropv6":
		url = blocklistDropV6URL
	case "ipsum":
		url = blocklistIPsumBase + "/" + itoa(ipsumLevel) + ".txt"
	case "feodo":
		url = blocklistFeodoURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return blocklistListInfo{}, err
	}
	req.Header.Set("User-Agent", "Agent1337-blocklist_check/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return blocklistListInfo{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return blocklistListInfo{}, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, blocklistReadCap))
	if err != nil {
		return blocklistListInfo{}, err
	}

	info := blocklistListInfo{Source: source, LastUpdate: blocklistLastUpdate(body)}
	switch source {
	case "tor":
		sets.tor = parseTorList(body)
		info.Entries = len(sets.tor)
	case "drop":
		sets.drop = parseSpamhausDrop(body)
		info.Entries = len(sets.drop)
	case "dropv6":
		sets.dropv6 = parseSpamhausDrop(body)
		info.Entries = len(sets.dropv6)
	case "ipsum":
		sets.ipsum = parseIPsum(body)
		info.Entries = len(sets.ipsum)
	case "feodo":
		sets.feodo = parseFeodoCSV(body)
		info.Entries = len(sets.feodo)
	}
	return info, nil
}

// parseTorList baris IP polos (satu per baris), komentar '#' dan baris
// kosong dilewati. Murni supaya bisa di-fuzz.
func parseTorList(body []byte) map[string]bool {
	out := map[string]bool{}
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if ip := net.ParseIP(line); ip != nil {
			out[ip.String()] = true
		}
	}
	return out
}

// parseSpamhausDrop format "<cidr> ; SBL<num>" (DROP + DROPv6), komentar
// ';' dilewati. Murni supaya bisa di-fuzz.
func parseSpamhausDrop(body []byte) []blocklistCIDR {
	var out []blocklistCIDR
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, ";") {
			continue
		}
		parts := strings.SplitN(line, ";", 2)
		cidr := strings.TrimSpace(parts[0])
		if cidr == "" {
			continue
		}
		_, ipnet, err := net.ParseCIDR(cidr)
		if err != nil {
			continue
		}
		sbl := ""
		if len(parts) == 2 {
			sbl = strings.TrimSpace(parts[1])
		}
		out = append(out, blocklistCIDR{Net: ipnet, SBL: sbl})
	}
	return out
}

// parseIPsum format "ip" per baris (level file) — toleran juga format
// "ip\tskor" (ipsum.txt utama): ambil kolom pertama. Murni.
func parseIPsum(body []byte) map[string]bool {
	out := map[string]bool{}
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if ip := net.ParseIP(fields[0]); ip != nil {
			out[ip.String()] = true
		}
	}
	return out
}

// parseFeodoCSV parse CSV Feodo Tracker: kolom dst_ip + malware (header
// dicari; fallback indeks 1/5). Komentar '#' dilewati. Murni.
func parseFeodoCSV(body []byte) map[string]string {
	out := map[string]string{}
	r := csv.NewReader(strings.NewReader(string(body)))
	r.Comment = '#'
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	ipIdx, malIdx := -1, -1
	for {
		rec, err := r.Read()
		if err != nil {
			break
		}
		if len(rec) == 0 {
			continue
		}
		if ipIdx < 0 {
			// Header? cari nama kolom.
			for i, c := range rec {
				switch strings.ToLower(strings.TrimSpace(c)) {
				case "dst_ip":
					ipIdx = i
				case "malware":
					malIdx = i
				}
			}
			if ipIdx >= 0 {
				continue // baris header
			}
			// Tanpa header dikenali: pakai indeks default (1, 5).
			ipIdx, malIdx = 1, 5
		}
		if ipIdx >= len(rec) {
			continue
		}
		ip := net.ParseIP(strings.TrimSpace(rec[ipIdx]))
		if ip == nil {
			continue
		}
		mal := "unknown"
		if malIdx >= 0 && malIdx < len(rec) && strings.TrimSpace(rec[malIdx]) != "" {
			mal = strings.TrimSpace(rec[malIdx])
		}
		out[ip.String()] = mal
	}
	return out
}

// blocklistLastUpdate memindai baris komentar awal untuk tanggal update
// daftar (Spamhaus "Last-Modified:", IPsum "Last update:", Feodo
// "Last updated:"). Murni supaya bisa di-fuzz.
func blocklistLastUpdate(body []byte) string {
	re := regexp.MustCompile(`(?i)^[#;]\s*last[- ]?(?:modified|updat(?:e|ed)):?\s*(.+?)\s*$`)
	lines := strings.Split(string(body), "\n")
	for i, line := range lines {
		if i > 30 {
			break
		}
		if m := re.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			return truncateFor(m[1], 60)
		}
	}
	return ""
}

// matchBlocklists mencocokkan satu IP ke semua set yang dimuat, lokal.
// Deterministik: urutan sumber tetap. Murni supaya bisa di-fuzz (IP
// sudah tervalidasi).
func matchBlocklists(sets *blocklistSets, ip net.IP) []string {
	var hits []string
	if sets.tor[ip.String()] {
		hits = append(hits, "tor-exit")
	}
	for _, e := range sets.drop {
		if e.Net.Contains(ip) {
			hits = append(hits, "spamhaus-drop("+orUnknown(e.SBL)+")")
			break
		}
	}
	for _, e := range sets.dropv6 {
		if e.Net.Contains(ip) {
			hits = append(hits, "spamhaus-dropv6("+orUnknown(e.SBL)+")")
			break
		}
	}
	if sets.ipsum[ip.String()] {
		hits = append(hits, "ipsum")
	}
	if mal, ok := sets.feodo[ip.String()]; ok {
		hits = append(hits, "feodo("+mal+")")
	}
	return hits
}

func orUnknown(s string) string {
	if s == "" {
		return "?"
	}
	return s
}

func writeBlocklistArtifact(workdir string, lists []blocklistListInfo, results []blocklistResult) error {
	b, err := json.MarshalIndent(blocklistArtifact{Lists: lists, Results: results}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/blocklist_check.json", append(b, '\n'), 0o644)
}
