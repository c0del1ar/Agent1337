package tools

// vuln_fingerprint — cocokkan banner/versi layanan terhadap basis CVE
// lokal embedded (M-C, PLAN/10 §2.2: T1592). READ-ONLY: tidak ada koneksi
// keluar — input-nya TEKS banner yang sudah diamati (mis. dari
// service_banner / http_probe / ssh_audit), output-nya KANDIDAT
// kerentanan untuk diverifikasi manual.
//
// Kejujuran (PLAN/10 §5): basis ini kecil, bertanggal, dan versi
// basis-nya TAMPIL di output — hasil "vulnerable" di sini berarti
// "versi cocok dengan rentang CVE", bukan bukti eksploitasi.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"agent1337/internal/registry"
)

// CVEBaseVersion adalah tanggal rilis basis embedded (dibaca oleh PLAN/10
// §5 "dated database releases + show the version in reports").
const CVEBaseVersion = "embedded-base-2026-10"

// cveEntry satu entri basis: pola produk → rentang versi rentan.
type cveEntry struct {
	CVE      string
	Product  string
	Severity string // critical|high|medium|low
	Summary  string
	// VersionRE mengekstrak nomor versi dari banner (grup pertama).
	VersionRE *regexp.Regexp
	// Introduced/Fixed: rentang [introduced, fixed) semantik per-komponen.
	Introduced []int
	Fixed      []int
}

// vulnBase adalah basis embedded — sengaja kompak dan verifiable, bukan
// tiruan NVD. Entri dipilih yang polanya bisa dicocokkan from banner saja.
var vulnBase = []cveEntry{
	{
		CVE: "CVE-2023-38408", Product: "OpenSSH", Severity: "critical",
		Summary:    "ssh-agent RCE via forwardet agent (Pkcs11) — <= 9.3p2",
		VersionRE:  regexp.MustCompile(`OpenSSH_(\d+)\.(\d+)p?(\d*)`),
		Introduced: []int{8, 0, 0}, Fixed: []int{9, 3, 3},
	},
	{
		CVE: "CVE-2023-48795", Product: "OpenSSH", Severity: "high",
		Summary:    "Terrapin: prefix truncation pada protokol tersembunyi — < 9.6p1 (perlu mitigasi sisi klien/server)",
		VersionRE:  regexp.MustCompile(`OpenSSH_(\d+)\.(\d+)p?(\d*)`),
		Introduced: []int{8, 2, 0}, Fixed: []int{9, 6, 0},
	},
	{
		CVE: "CVE-2021-41773", Product: "Apache httpd", Severity: "critical",
		Summary:    "Path traversal + RCE via mod_cgi — 2.4.49/2.4.50",
		VersionRE:  regexp.MustCompile(`Apache/(\d+)\.(\d+)\.(\d+)`),
		Introduced: []int{2, 4, 49}, Fixed: []int{2, 4, 51},
	},
	{
		CVE: "CVE-2021-23017", Product: "nginx", Severity: "high",
		Summary:    "1-byte memory overwrite di DNS resolver — < 1.21.0 (resolver aktif)",
		VersionRE:  regexp.MustCompile(`nginx/(\d+)\.(\d+)\.(\d+)`),
		Introduced: []int{1, 13, 0}, Fixed: []int{1, 21, 0},
	},
	{
		CVE: "CVE-2015-1635", Product: "IIS", Severity: "high",
		Summary:    "HTTP.sys RCE (EternalBlue-era request smuggling family) — 7.5/8.0/8.5",
		VersionRE:  regexp.MustCompile(`Microsoft-IIS/(\d+)\.(\d+)`),
		Introduced: []int{7, 5, 0}, Fixed: []int{10, 0, 0},
	},
	{
		CVE: "CVE-2018-15473", Product: "OpenSSH", Severity: "medium",
		Summary:    "User enumeration lewat respons auth pada versi < 7.7",
		VersionRE:  regexp.MustCompile(`OpenSSH_(\d+)\.(\d+)p?(\d*)`),
		Introduced: []int{2, 3, 0}, Fixed: []int{7, 7, 0},
	},
	{
		CVE: "CVE-2011-3192", Product: "Apache httpd", Severity: "high",
		Summary:    "Range header DoS (Apache Killer) — < 2.2.20 / < 2.4.0",
		VersionRE:  regexp.MustCompile(`Apache/(\d+)\.(\d+)\.(\d+)`),
		Introduced: []int{1, 3, 13}, Fixed: []int{2, 2, 20},
	},
	{
		CVE: "CVE-2022-22965", Product: "Spring", Severity: "critical",
		Summary:    "Spring4Shell RCE (JDK9+, Tomcat WAR) — 5.2.x/5.3.x",
		VersionRE:  regexp.MustCompile(`(?:Spring|spring)(?: Framework)?/(\d+)\.(\d+)\.(\d+)`),
		Introduced: []int{5, 2, 0}, Fixed: []int{5, 3, 18},
	},
	{
		CVE: "CVE-2014-0160", Product: "OpenSSL", Severity: "high",
		Summary:    "Heartbleed: kebocoran memori via TLS heartbeat — 1.0.1-1.0.1f",
		VersionRE:  regexp.MustCompile(`OpenSSL/(\d+)\.(\d+)\.(\d+)(\w*)`),
		Introduced: []int{1, 0, 1}, Fixed: []int{1, 0, 2},
	},
}

// VulnFingerprint membuat tool `vuln_fingerprint`.
func VulnFingerprint() *registry.Tool {
	return &registry.Tool{
		Name:        "vuln_fingerprint",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNone,
		ChainStates: []string{"critical", "high", "medium", "low"},
		Description: "Match an observed service banner/version against a small, dated, embedded CVE knowledge base and report CANDIDATE vulnerabilities. Input is banner text (from service_banner, http_probe, ssh_audit results); no network is touched. Always verify candidates manually. Reported CVE IDs chain via task:<task_id> (e.g. into cve_lookup or exploit_intel).",
		Params: []registry.Param{
			{Name: "banner", Type: registry.ParamString, Required: true,
				Description: "Observed banner/version text, e.g. \"OpenSSH_8.2p1 Ubuntu-4ubuntu0.5\" or \"Apache/2.4.49\""},
		},
		Run: runVulnFingerprint,
	}
}

// vulnCandidate satu kandidat kerentanan.
type vulnCandidate struct {
	CVE      string `json:"cve"`
	Product  string `json:"product"`
	Version  string `json:"version"`
	Severity string `json:"severity"`
	Summary  string `json:"summary"`
}

func runVulnFingerprint(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	banner := strings.TrimSpace(strParam(in.Params, "banner", ""))
	if banner == "" {
		return registry.Output{}, fmt.Errorf("banner kosong — kirim teks banner/versi yang sudah diamati")
	}
	if len(banner) > 8192 {
		banner = banner[:8192]
	}
	ev.Log("info", "fingerprint terhadap basis "+CVEBaseVersion)

	var candidates []vulnCandidate
	productsSeen := map[string]string{} // product → matched version
	for _, e := range vulnBase {
		m := e.VersionRE.FindStringSubmatch(banner)
		if m == nil {
			continue
		}
		ver := make([]int, 0, 3)
		for i := 1; i < len(m); i++ {
			if m[i] == "" {
				ver = append(ver, 0)
				continue
			}
			v, err := strconv.Atoi(strings.TrimLeft(m[i], "0"))
			if err != nil {
				v = 0
			}
			ver = append(ver, v)
		}
		// Pad ke 3 komponen.
		for len(ver) < 3 {
			ver = append(ver, 0)
		}
		versionStr := strings.Join(nonEmpty(m[1:], "0"), ".")
		if !versionInRange(ver, e.Introduced, e.Fixed) {
			productsSeen[e.Product] = versionStr
			continue
		}
		candidates = append(candidates, vulnCandidate{
			CVE: e.CVE, Product: e.Product, Version: versionStr,
			Severity: e.Severity, Summary: e.Summary,
		})
		productsSeen[e.Product] = versionStr
	}

	// Severity order untuk rows.
	sortCandidates(candidates)

	if b, err := json.MarshalIndent(map[string]any{
		"base":       CVEBaseVersion,
		"banner":     banner,
		"candidates": candidates,
		"products":   productsSeen,
	}, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "vulns.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	ev.Counter("candidates", int64(len(candidates)))
	for _, c := range candidates {
		ev.Counter("sev_"+c.Severity, 1)
	}

	for _, c := range candidates {
		ev.Row(registry.Row{Target: c.CVE, State: c.Severity,
			Detail: fmt.Sprintf("%s %s — %s", c.Product, c.Version, c.Summary)})
	}

	notes := []string{
		"basis " + CVEBaseVersion + " — KANDIDAT berdasarkan rentang versi, bukan bukti eksploitasi; verifikasi manual",
		"basis embedded sengaja kecil: produk di luar daftar menghasilkan tidak ada kandidat, bukan 'aman'",
	}
	if len(candidates) == 0 {
		notes = append(notes, "tidak ada entri basis yang cocok dengan banner ini")
	}
	samples := make([]string, 0, len(candidates))
	for _, c := range candidates {
		samples = append(samples, c.CVE+" ("+c.Severity+") "+c.Product+" "+c.Version)
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "vuln_fingerprint", Status: "ok",
			Counters: map[string]int64{"candidates": int64(len(candidates))},
			Samples:  samples,
			Notes:    notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "vulns.json", Kind: "json"}},
	}, nil
}

// versionInRange melaporkan introduced <= ver < fixed (per komponen).
func versionInRange(ver, introduced, fixed []int) bool {
	for i := 0; i < 3; i++ {
		if ver[i] > introduced[i] {
			return verLessThan(ver, fixed)
		}
		if ver[i] < introduced[i] {
			return false
		}
	}
	// ver == introduced
	return verLessThan(ver, fixed)
}

func verLessThan(a, b []int) bool {
	for i := 0; i < 3; i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false // a == b → tidak di bawah
}

func sortCandidates(cs []vulnCandidate) {
	weight := map[string]int{"critical": 0, "high": 1, "medium": 2, "low": 3}
	// insertion sort kecil — basisnya kecil.
	for i := 1; i < len(cs); i++ {
		for j := i; j > 0 && weight[cs[j].Severity] < weight[cs[j-1].Severity]; j-- {
			cs[j], cs[j-1] = cs[j-1], cs[j]
		}
	}
}

func nonEmpty(ss []string, def string) []string {
	out := make([]string, 0, len(ss))
	for _, s := range ss {
		if s == "" {
			out = append(out, def)
			continue
		}
		out = append(out, s)
	}
	return out
}
