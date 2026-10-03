package tools

// strings_extract — ekstraksi string dari sampel file (M-A vertical,
// PLAN/10 §2.2). READ-ONLY: membaca byte, tidak pernah mengeksekusi.
//
// Bukan hanya `strings` UNIX: output dikelompokkan jadi temuan yang bisa
// dipakai report — URL, IP, domain, path — karena itulah yang paling sering
// menjadi IOC pertama dalam analisis malware/log.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf16"

	"agent1337/internal/registry"
)

// Batas runtime strings_extract.
const (
	stringsMinLenMin = 4
	stringsMinLenMax = 128
	stringsMinLenDef = 6

	// Batas ukuran file dan baris output: sampel raksasa tidak boleh
	// menghabiskan RAM/disk artifact. String yang terpotong tetap lengkap
	// di catatan (count), bukan hilang diam-diam.
	stringsMaxFileBytes = 256 << 20
	stringsMaxLines     = 100_000
	stringsIocMax       = 1000
)

// IOC detector dikompilasi sekali per proses.
var (
	urlRe    = regexp.MustCompile(`(?i)\bhttps?://[^\s"'<>\\]{4,}`)
	ipRe     = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	emailRe  = regexp.MustCompile(`\b[a-z0-9._%+-]+@[a-z0-9.-]+\.[a-z]{2,}\b`)
	pathRe   = regexp.MustCompile(`(?:/[A-Za-z0-9._-]{2,}){2,}|(?:[A-Za-z]:\\(?:[A-Za-z0-9._-]+\\?){1,})`)
	domainRe = regexp.MustCompile(`\b(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}\b`)
)

// StringsExtract membuat tool `strings_extract`.
func StringsExtract() *registry.Tool {
	return &registry.Tool{
		Name:        "strings_extract",
		Version:     "1.0.0",
		Category:    "binary",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Extract printable strings from a file sample (ASCII, optional UTF-16LE) with IOC classification: URLs, IPs, domains, emails, file paths. Read-only; useful before deeper RE. Pass the sample as \"att:<attachment_id>\".",
		Params: []registry.Param{
			{Name: "sample", Type: registry.ParamFile, Required: true,
				Description: "Sample file reference, \"att:<attachment_id>\" from the user's message"},
			{Name: "min_length", Type: registry.ParamInt, Default: int64(stringsMinLenDef),
				Min: i64(stringsMinLenMin), Max: i64(stringsMinLenMax),
				Description: "Minimum string length (default 6)"},
			{Name: "filter", Type: registry.ParamString, Default: "",
				Description: "Optional regex filter (Go syntax); only matching strings are kept"},
			{Name: "unicode", Type: registry.ParamBool, Default: false,
				Description: "Also extract UTF-16LE strings (Windows binaries)"},
		},
		Run: runStringsExtract,
	}
}

// stringsIocs mengelompokkan temuan menarik untuk artifact iocs.json.
type stringsIocs struct {
	URLs    []string `json:"urls,omitempty"`
	IPs     []string `json:"ips,omitempty"`
	Domains []string `json:"domains,omitempty"`
	Emails  []string `json:"emails,omitempty"`
	Paths   []string `json:"paths,omitempty"`
}

func runStringsExtract(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	path, _ := in.Params["sample"].(string)
	if path == "" {
		return registry.Output{}, fmt.Errorf("sample kosong — isi param sample dengan att:<id>")
	}
	minLen := int(intParam(in.Params, "min_length", stringsMinLenDef))
	if minLen < stringsMinLenMin || minLen > stringsMinLenMax {
		return registry.Output{}, fmt.Errorf("min_length %d di luar rentang %d-%d", minLen, stringsMinLenMin, stringsMinLenMax)
	}
	wantUnicode, _ := in.Params["unicode"].(bool)
	filterRaw, _ := in.Params["filter"].(string)
	var filter *regexp.Regexp
	if strings.TrimSpace(filterRaw) != "" {
		re, err := regexp.Compile(filterRaw)
		if err != nil {
			return registry.Output{}, fmt.Errorf("filter regex tidak valid: %w", err)
		}
		filter = re
	}

	st, err := os.Stat(path)
	if err != nil {
		return registry.Output{}, fmt.Errorf("buka sampel: %w", err)
	}
	if st.Size() > stringsMaxFileBytes {
		return registry.Output{}, fmt.Errorf("sampel %d MB melebihi batas %d MB", st.Size()>>20, stringsMaxFileBytes>>20)
	}
	f, err := os.Open(path)
	if err != nil {
		return registry.Output{}, fmt.Errorf("buka sampel: %w", err)
	}
	defer f.Close()
	name := filepath.Base(path)
	ev.Log("info", fmt.Sprintf("mengekstrak string dari %s (min_len=%d unicode=%v)", name, minLen, wantUnicode))

	asciiPath := filepath.Join(in.Workdir, "strings.txt")
	out, err := os.Create(asciiPath)
	if err != nil {
		return registry.Output{}, err
	}
	defer out.Close()
	w := bufio.NewWriter(out)

	var (
		total     int64
		dropped   int64
		iocs      stringsIocs
		urlsSeen  = map[string]bool{}
		ipsSeen   = map[string]bool{}
		domsSeen  = map[string]bool{}
		mailsSeen = map[string]bool{}
		pathsSeen = map[string]bool{}
	)

	classify := func(s string) {
		for _, u := range urlRe.FindAllString(s, -1) {
			if len(iocs.URLs) < stringsIocMax && !urlsSeen[u] {
				urlsSeen[u] = true
				iocs.URLs = append(iocs.URLs, u)
			}
		}
		for _, ip := range ipRe.FindAllString(s, -1) {
			if len(iocs.IPs) < stringsIocMax && !ipsSeen[ip] {
				ipsSeen[ip] = true
				iocs.IPs = append(iocs.IPs, ip)
			}
		}
		for _, m := range emailRe.FindAllString(strings.ToLower(s), -1) {
			if len(iocs.Emails) < stringsIocMax && !mailsSeen[m] {
				mailsSeen[m] = true
				iocs.Emails = append(iocs.Emails, m)
			}
		}
		// Path: slash-style ATAU backslash-style (Windows).
		for _, p := range pathRe.FindAllString(s, -1) {
			if len(iocs.Paths) < stringsIocMax && !pathsSeen[p] {
				pathsSeen[p] = true
				iocs.Paths = append(iocs.Paths, p)
			}
		}
		// Domain: hindari duplikat yang sudah tercatat sebagai URL/email.
		for _, d := range domainRe.FindAllString(strings.ToLower(s), -1) {
			if urlsSeen["http://"+d] || urlsSeen["https://"+d] || mailsSeen[""+d] {
				continue
			}
			if len(iocs.Domains) < stringsIocMax && !domsSeen[d] {
				domsSeen[d] = true
				iocs.Domains = append(iocs.Domains, d)
			}
		}
	}

	emit := func(s string) bool {
		s = strings.TrimSpace(s)
		if len(s) < minLen {
			return true
		}
		if filter != nil && !filter.MatchString(s) {
			return true
		}
		total++
		classify(s)
		if total <= stringsMaxLines {
			w.WriteString(s + "\n")
		} else {
			dropped++
		}
		return true
	}

	// ASCII run: byte printable 0x20-0x7e (plus \t) dijaho sebagai satu
	// string; byte lain memutus.
	runStart := -1
	buf := make([]byte, 64*1024)
	var carry []byte
	asciiRun := func(b []byte) {
		for i, c := range b {
			isPrint := (c >= 0x20 && c < 0x7f) || c == '\t'
			if isPrint && runStart < 0 {
				runStart = i
			}
			if !isPrint && runStart >= 0 {
				carry = append(carry, b[runStart:i]...)
				emit(string(carry))
				carry = carry[:0]
				runStart = -1
			}
		}
		if runStart >= 0 {
			carry = append(carry, b[runStart:]...)
			runStart = -1
		}
	}
	var u16carry []byte
	flushU16 := func() {
		if len(u16carry) > 0 {
			emit(utf16ToString(u16carry))
			u16carry = u16carry[:0]
		}
	}
	for {
		n, err := f.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			asciiRun(chunk)
			if wantUnicode {
				u16carry = append(u16carry, chunk...)
				// proses pasangan genap saja; sisanya carry-over
				pairs := len(u16carry) / 2 * 2
				emit(utf16ToString(u16carry[:pairs]))
				rest := u16carry[pairs:]
				u16carry = append([]byte{}, rest...)
			}
			if total%4096 == 0 {
				ev.Progress(0, 0) // tetap hidup; total tidak diketahui
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return registry.Output{}, err
		}
		select {
		case <-ctx.Done():
			return registry.Output{}, fmt.Errorf("dibatalkan")
		default:
		}
	}
	// flush sisa.
	if len(carry) > 0 {
		emit(string(carry))
	}
	if wantUnicode {
		flushU16()
	}
	if err := w.Flush(); err != nil {
		return registry.Output{}, err
	}

	ev.Progress(1, 1)
	iocTotal := len(iocs.URLs) + len(iocs.IPs) + len(iocs.Domains) + len(iocs.Emails) + len(iocs.Paths)
	ev.Counter("strings_total", total)
	ev.Counter("strings_dropped", dropped)
	ev.Counter("ioc_count", int64(iocTotal))

	if b, err := json.MarshalIndent(iocs, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "iocs.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	notes := []string{"read-only: sampel tidak dieksekusi"}
	if dropped > 0 {
		notes = append(notes, fmt.Sprintf("%d string di luar batas %d baris artifact — naikkan min_length atau pakai filter", dropped, stringsMaxLines))
	}
	samples := []string{fmt.Sprintf("%d string (%d IOC)", total, iocTotal)}
	if len(iocs.URLs) > 0 {
		samples = append(samples, "URL contoh: "+firstN(iocs.URLs, 3))
	}
	if len(iocs.IPs) > 0 {
		samples = append(samples, "IP contoh: "+firstN(iocs.IPs, 3))
	}
	if filter != nil {
		notes = append(notes, "filter regex aktif: "+filterRaw)
	}

	rows := []registry.Row{
		{Target: name, State: "strings", Detail: fmt.Sprintf("total=%d dropped=%d", total, dropped)},
	}
	if iocTotal > 0 {
		rows = append(rows, registry.Row{Target: name, State: "ioc",
			Detail: fmt.Sprintf("urls=%d ips=%d domains=%d emails=%d paths=%d",
				len(iocs.URLs), len(iocs.IPs), len(iocs.Domains), len(iocs.Emails), len(iocs.Paths))})
	}

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool:     "strings_extract",
			Status:   "ok",
			Counters: map[string]int64{"strings_total": total, "strings_dropped": dropped, "ioc_count": int64(iocTotal)},
			Samples:  samples,
			Notes:    notes,
		},
		Artifacts: []registry.ArtifactRef{
			{Name: "strings.txt", Kind: "text", Entries: total},
			{Name: "iocs.json", Kind: "json"},
		},
	}, nil
}

// utf16ToString mendekode byte UTF-16LE (bagian yang valid saja).
func utf16ToString(b []byte) string {
	if len(b) < 2 {
		return ""
	}
	u16 := make([]uint16, len(b)/2)
	for i := range u16 {
		u16[i] = uint16(b[i*2]) | uint16(b[i*2+1])<<8
	}
	return strings.TrimSpace(string(utf16.Decode(u16)))
}

func firstN(list []string, n int) string {
	if len(list) > n {
		list = list[:n]
	}
	return strings.Join(list, ", ")
}
