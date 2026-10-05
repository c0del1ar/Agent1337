package tools

// ioc_extract — ekstraksi IOC dari file/log (M-E, PLAN/10 §2.4).
// READ-ONLY: regex di atas byte sampel, tidak ada eksekusi.
//
// Lebih lengkap dari strings_extract (yang fokus ke string binary):
// di sini hash (md5/sha1/sha256), URL, IP, domain, email, dan path
// Windows/Unix di-extract + dedup + count — kandidat IOC untuk report.
// Urutan hash panjang-ke-pendek dengan masking supaya hex panjang tidak
// ikut tercatat sebagai md5.

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"agent1337/internal/registry"
)

var (
	iocSHA256Re = regexp.MustCompile(`(?i)\b[a-f0-9]{64}\b`)
	iocSHA1Re   = regexp.MustCompile(`(?i)\b[a-f0-9]{40}\b`)
	iocMD5Re    = regexp.MustCompile(`(?i)\b[a-f0-9]{32}\b`)
	iocPathRe   = regexp.MustCompile(`(?:[A-Za-z]:\\(?:[A-Za-z0-9 ._-]+\\)+[A-Za-z0-9 ._-]+)|(?:/[a-zA-Z0-9._-]+){2,}`)
	// Kandidat IPv6: bentuk lengkap, kompresi "::", dan v4-mapped.
	// Kandidat TIDAK dipakai mentah — divalidasi net.ParseIP di bawah,
	// jadi deretan hex/jam seperti "12:34:56" tidak pernah jadi IOC.
	iocIPv6Re = regexp.MustCompile(`(?i)((?:[0-9A-Fa-f]{1,4}:){7}[0-9A-Fa-f]{1,4}|(?:[0-9A-Fa-f]{1,4}:){1,7}:|(?:[0-9A-Fa-f]{1,4}:){1,6}:[0-9A-Fa-f]{1,4}|(?:[0-9A-Fa-f]{1,4}:){1,5}(?::[0-9A-Fa-f]{1,4}){1,2}|(?:[0-9A-Fa-f]{1,4}:){1,4}(?::[0-9A-Fa-f]{1,4}){1,3}|(?:[0-9A-Fa-f]{1,4}:){1,3}(?::[0-9A-Fa-f]{1,4}){1,4}|(?:[0-9A-Fa-f]{1,4}:){1,2}(?::[0-9A-Fa-f]{1,4}){1,5}|[0-9A-Fa-f]{1,4}:(?::[0-9A-Fa-f]{1,4}){1,6}|::[fF]{4}:(?:\d{1,3}\.){3}\d{1,3}|::1|::)`)
)

// IOCExtract membuat tool `ioc_extract`.
func IOCExtract() *registry.Tool {
	return &registry.Tool{
		Name:        "ioc_extract",
		Version:     "1.0.0",
		Category:    "analysis",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Extract indicators of compromise from a log/file sample: MD5/SHA-1/SHA-256 hashes, URLs, IPs, domains, emails, and file paths — deduplicated with counts and first offsets. Read-only. Pass the sample as \"att:<attachment_id>\".",
		Params: []registry.Param{
			{Name: "sample", Type: registry.ParamFile, Required: true,
				Description: "Log/file sample, \"att:<attachment_id>\""},
			{Name: "max_per_kind", Type: registry.ParamInt, Default: int64(500),
				Min: i64(10), Max: i64(5000),
				Description: "Cap per IOC kind (default 500)"},
		},
		Run: runIOCExtract,
	}
}

type iocSet struct {
	SHA256  []string `json:"sha256,omitempty"`
	SHA1    []string `json:"sha1,omitempty"`
	MD5     []string `json:"md5,omitempty"`
	URLs    []string `json:"urls,omitempty"`
	IPs     []string `json:"ips,omitempty"`
	Domains []string `json:"domains,omitempty"`
	Emails  []string `json:"emails,omitempty"`
	Paths   []string `json:"paths,omitempty"`
}

func runIOCExtract(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	path, _ := in.Params["sample"].(string)
	if path == "" {
		return registry.Output{}, fmt.Errorf("sample kosong — isi param sample dengan att:<id>")
	}
	maxPerKind := int(intParam(in.Params, "max_per_kind", 500))

	f, err := os.Open(path)
	if err != nil {
		return registry.Output{}, fmt.Errorf("buka sampel: %w", err)
	}
	defer f.Close()
	name := filepath.Base(path)
	ev.Log("info", "IOC extraction: "+name)

	// Baca seluruh teks (cap 32MB) — regex membutuhkan konteks penuh.
	data := make([]byte, 0, 1<<20)
	buf := make([]byte, 256*1024)
	for len(data) <= 32<<20 {
		n, err := f.Read(buf)
		data = append(data, buf[:n]...)
		if err != nil {
			break
		}
	}
	text := string(data)

	collect := func(re *regexp.Regexp, dst *[]string, lower bool) int {
		seen := map[string]bool{}
		count := 0
		for _, m := range re.FindAllString(text, -1) {
			if lower {
				m = strings.ToLower(m)
			}
			if seen[m] {
				continue
			}
			seen[m] = true
			count++
			if len(*dst) < maxPerKind {
				*dst = append(*dst, m)
			}
		}
		return count
	}

	iocs := iocSet{}
	// Hash: panjang → pendek, dengan masking supaya hex 64-char tidak
	// terhitung juga sebagai sha1/md5.
	sha256s := iocSHA256Re.FindAllString(text, -1)
	masked := text
	for _, s := range sha256s {
		masked = strings.Replace(masked, s, strings.Repeat("x", len(s)), 1)
	}
	sha1s := iocSHA1Re.FindAllString(masked, -1)
	for _, s := range sha1s {
		masked = strings.Replace(masked, s, strings.Repeat("x", len(s)), 1)
	}
	md5s := iocMD5Re.FindAllString(masked, -1)

	iocs.SHA256 = dedupLower(sha256s, maxPerKind)
	iocs.SHA1 = dedupLower(sha1s, maxPerKind)
	iocs.MD5 = dedupLower(md5s, maxPerKind)
	countURL := collect(urlRe, &iocs.URLs, true)
	// IPv6 SEBELUM IPv4: kandidat v6 yang sah ditandai, sisanya (jam,
	// ratio) dibuang — ipRe v4 jalan di teks yang sudah dibersihkan.
	countIPv6 := 0
	{
		var valid []string
		masked6 := text
		for _, cand := range iocIPv6Re.FindAllString(text, -1) {
			ip := net.ParseIP(cand)
			// v4-mapped (::ffff:a.b.c.d) kanoniknya dotted-quad — itu
			// benar secara semantik, jadi To4() TIDAK disaring di sini.
			if ip == nil || !strings.Contains(cand, ":") {
				continue
			}
			valid = append(valid, ip.String()) // bentuk kanonik
			masked6 = strings.Replace(masked6, cand, strings.Repeat("x", len(cand)), 1)
		}
		seen6 := map[string]bool{}
		for _, ip := range valid {
			if seen6[ip] {
				continue
			}
			seen6[ip] = true
			countIPv6++
			if len(iocs.IPs) < maxPerKind {
				iocs.IPs = append(iocs.IPs, ip)
			}
		}
		text = masked6
	}
	countIP := collect(ipRe, &iocs.IPs, false)
	countDom := collect(domainRe, &iocs.Domains, true)
	countMail := collect(emailRe, &iocs.Emails, true)
	countPath := collect(iocPathRe, &iocs.Paths, false)

	total := len(iocs.SHA256) + len(iocs.SHA1) + len(iocs.MD5) + countURL + countIPv6 + countIP + countDom + countMail + countPath
	sort.Strings(iocs.Paths)

	if b, err := json.MarshalIndent(map[string]any{
		"file": name, "uniqueTotal": total, "iocs": iocs,
	}, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "iocs.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	ev.Counter("ioc_unique", int64(total))
	ev.Counter("hashes", int64(len(iocs.SHA256)+len(iocs.SHA1)+len(iocs.MD5)))

	ev.Row(registry.Row{Target: name, State: "iocs", Detail: fmt.Sprintf(
		"sha256=%d sha1=%d md5=%d urls=%d ips=%d domains=%d emails=%d paths=%d",
		len(iocs.SHA256), len(iocs.SHA1), len(iocs.MD5),
		countURL, countIP, countDom, countMail, countPath)})
	for _, h := range firstStrings(iocs.SHA256, 3) {
		ev.Row(registry.Row{Target: h, State: "sha256", Detail: "hash unik"})
	}
	for _, u := range firstStrings(iocs.URLs, 3) {
		ev.Row(registry.Row{Target: u, State: "url", Detail: "IOC URL"})
	}

	notes := []string{"read-only: regex di atas isi sampel; kehadiran IOC bukan kesimpulan kompromi"}
	if total == 0 {
		notes = append(notes, "tidak ada IOC terdeteksi pada sampel ini")
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "ioc_extract", Status: "ok",
			Counters: map[string]int64{"ioc_unique": int64(total)},
			Samples:  append([]string{name}, firstStrings(iocs.URLs, 3)...),
			Notes:    notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "iocs.json", Kind: "json"}},
	}, nil
}

func dedupLower(list []string, cap int) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range list {
		s = strings.ToLower(s)
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
		if len(out) >= cap {
			break
		}
	}
	return out
}
