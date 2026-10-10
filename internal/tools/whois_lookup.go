package tools

// whois_lookup — OSINT intel registrasi domain/IP lewat protokol WHOIS
// (TCP/43). READ-ONLY: hanya query + parsing respons; tidak ada perubahan
// pada target.
//
// Alur: query IANA (TLD/IP) → ikuti referral registry (refer:/whois:) →
// ikuti satu referral registrar (Registrar WHOIS Server/ReferralServer).
// Param `server` melewati penemuan referral dan query langsung ke server
// yang diminta (mis. RIR tertentu).

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"agent1337/internal/registry"
)

// whoisReadCap batas byte respons per query — respons WHOIS bisa panjang
// (daftar nameserver/status), sisanya dibuang.
const whoisReadCap = 256 << 10

// whoisIANAServer titik masuk penemuan referral; test mengganti var ini.
var whoisIANAServer = "whois.iana.org:43"

// whoisAvailableMarkers frasa standar registry untuk "tidak terdaftar".
// Dicocokkan lowercase pada seluruh respons.
var whoisAvailableMarkers = []string{
	"no match for",
	"no match found",
	"not found",
	"no entries found",
	"no data found",
	"no object found",
	"domain not found",
	"status: available",
	"status: free",
	"domain is free",
	"is available for registration",
	"is not registered",
	"this query returned 0 objects",
	"no information available",
	"object does not exist",
}

// WhoisLookup mengembalikan definisi tool `whois_lookup`.
func WhoisLookup() *registry.Tool {
	return &registry.Tool{
		Name:        "whois_lookup",
		Version:     "1.0.0",
		Category:    "discovery",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1596.002",
		MitreName:   "Search Open Technical Databases: WHOIS",
		MaxTargets:  32,
		ChainStates: []string{"registered"},
		Description: "WHOIS registration intel for domains and IPs (TCP/43): registrar, creation/expiry dates, statuses, name servers — or the network allocation for IPs. Follows IANA/registry/registrar referrals. Read-only; queries public WHOIS servers for the given target.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "Domains or IPs to look up; may reference a previous task with task:<task_id>"},
			{Name: "server", Type: registry.ParamString,
				Description: "Optional WHOIS server host[:port] to query directly (skips IANA referral discovery)"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000), Min: i64(1000), Max: i64(30000),
				Description: "Total budget per target in milliseconds"},
		},
		Run: runWhoisLookup,
	}
}

type whoisRecord struct {
	Target      string   `json:"target"`
	Kind        string   `json:"kind"` // domain | ip
	Server      string   `json:"server,omitempty"`
	Registrar   string   `json:"registrar,omitempty"`
	Created     string   `json:"created,omitempty"`
	Expiry      string   `json:"expiry,omitempty"`
	Updated     string   `json:"updated,omitempty"`
	Statuses    []string `json:"statuses,omitempty"`
	NameServers []string `json:"name_servers,omitempty"`
	DNSSEC      string   `json:"dnssec,omitempty"`
	NetRange    string   `json:"net_range,omitempty"`
	CIDR        string   `json:"cidr,omitempty"`
	NetName     string   `json:"net_name,omitempty"`
	OrgName     string   `json:"org_name,omitempty"`
	Country     string   `json:"country,omitempty"`
	State       string   `json:"state"` // registered | available | unknown | error
	Detail      string   `json:"detail,omitempty"`
}

func runWhoisLookup(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, _ := in.Params["targets"].([]string)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	explicit := normalizeHostPort(strings.TrimPrefix(strings.TrimSpace(strParam(in.Params, "server", "")), "whois://"), "43")
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 10000)) * time.Millisecond

	total := int64(len(targets))
	ev.Progress(0, total)

	records := make([]whoisRecord, 0, len(targets))
	counts := map[string]int64{}
	for i, target := range targets {
		if err := ctx.Err(); err != nil {
			return registry.Output{}, fmt.Errorf("dibatalkan")
		}
		rec := lookupWhoisTarget(ctx, target, explicit, timeout)
		records = append(records, rec)
		counts[rec.State]++
		ev.Row(registry.Row{
			Target: target, State: rec.State,
			Detail: whoisRowDetail(rec), Extra: marshalAny(rec),
		})
		ev.Progress(int64(i+1), total)
	}

	// Counter dalam urutan tetap (determinisme); hanya yang bukan nol.
	for _, k := range []struct {
		key string
		n   int64
	}{
		{"targets", int64(len(targets))},
		{"registered", counts["registered"]},
		{"available", counts["available"]},
		{"unknown", counts["unknown"]},
		{"errors", counts["error"]},
	} {
		if k.n > 0 {
			ev.Counter(k.key, k.n)
		}
	}

	refs, artErr := writeWhoisArtifacts(in.Workdir, records)
	if artErr != nil {
		ev.Log("error", "failed writing artifacts: "+artErr.Error())
		return registry.Output{}, artErr
	}

	samples := make([]string, 0, 20)
	for _, r := range records {
		if len(samples) >= 20 {
			break
		}
		switch r.State {
		case "registered":
			s := r.Target + " registered"
			if r.Registrar != "" {
				s += " registrar=" + truncateFor(r.Registrar, 60)
			}
			if r.Expiry != "" {
				s += " expires=" + r.Expiry
			}
			samples = append(samples, s)
		case "error":
			samples = append(samples, r.Target+" error: "+truncateFor(r.Detail, 80))
		default:
			samples = append(samples, r.Target+" "+r.State)
		}
	}
	ev.Log("info", fmt.Sprintf("whois finished: %d registered, %d available, %d unknown, %d error",
		counts["registered"], counts["available"], counts["unknown"], counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "whois_lookup",
			Counters: map[string]int64{
				"targets": int64(len(targets)), "registered": counts["registered"],
				"available": counts["available"], "unknown": counts["unknown"],
				"errors": counts["error"],
			},
			Samples: samples,
			Notes: []string{
				"read-only: hanya query WHOIS publik, tanpa perubahan pada target",
				"query mengikuti referral IANA → registry → registrar (maks 2 lompatan)",
			},
		},
		Artifacts: refs,
	}, nil
}

// lookupWhoisTarget menjalankan satu lookup lengkap (referral + parse).
func lookupWhoisTarget(ctx context.Context, target, explicit string, timeout time.Duration) whoisRecord {
	rec := whoisRecord{Target: target, Kind: "domain"}
	if net.ParseIP(target) != nil {
		rec.Kind = "ip"
	}
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	fail := func(server string, err error) whoisRecord {
		rec.Server = server
		rec.State = "error"
		rec.Detail = sanitizeDetail(err.Error())
		return rec
	}

	var server, resp string
	if explicit != "" {
		server = explicit
		r, err := whoisQuery(tctx, server, target, timeout)
		if err != nil {
			return fail(server, err)
		}
		resp = r
	} else {
		// Penemuan referral: IANA untuk TLD (domain) atau alamat (IP).
		ianaQuery := target
		if rec.Kind == "domain" {
			ianaQuery = lastLabel(target)
		}
		server = whoisIANAServer
		r, err := whoisQuery(tctx, server, ianaQuery, timeout)
		if err != nil {
			return fail(server, err)
		}
		resp = r
		if ref := whoisLineValue(resp, "refer", "whois"); ref != "" {
			server = normalizeWhoisServer(ref)
			r2, err := whoisQuery(tctx, server, target, timeout)
			if err != nil {
				return fail(server, err)
			}
			resp = r2
		} else if rec.Kind == "ip" {
			// IANA tidak selalu memberi referral untuk alamat spesifik —
			// ARIN adalah registry default untuk blok IPv4 dan memberi
			// ReferralServer ke RIR lain.
			server = "whois.arin.net:43"
			r2, err := whoisQuery(tctx, server, target, timeout)
			if err != nil {
				return fail(server, err)
			}
			resp = r2
		} else {
			// Tidak ada referral untuk TLD ini: domain tidak bisa ada.
			rec.Server = server
			rec.State = "unknown"
			rec.Detail = fmt.Sprintf("TLD %q tidak dikenal di IANA (tanpa referral)", ianaQuery)
			return rec
		}
		// Satu lompatan lagi: referral registrar/RIR dari registry.
		if ref := whoisLineValue(resp, "registrar whois server", "referralserver"); ref != "" {
			ns := normalizeWhoisServer(ref)
			if ns != server {
				if r3, err := whoisQuery(tctx, ns, target, timeout); err == nil {
					server = ns
					resp = r3
				}
			}
		}
	}

	rec.Server = server
	fields, state := parseWhoisResponse(resp)
	rec.Registrar, rec.Created, rec.Expiry, rec.Updated = fields.Registrar, fields.Created, fields.Expiry, fields.Updated
	rec.Statuses, rec.NameServers, rec.DNSSEC = fields.Statuses, fields.NameServers, fields.DNSSEC
	rec.NetRange, rec.CIDR, rec.NetName = fields.NetRange, fields.CIDR, fields.NetName
	rec.OrgName, rec.Country = fields.OrgName, fields.Country
	rec.State = state
	if state == "available" && rec.Kind == "domain" && strings.Count(strings.TrimSuffix(target, "."), ".") > 1 {
		rec.Detail = "registry melaporkan nama ini tidak terdaftar — jika ini subdomain, coba domain apex"
	}
	return rec
}

// whoisQuery mengirim satu query WHOIS dan membaca respons (dibatasi cap).
func whoisQuery(ctx context.Context, server, query string, timeout time.Duration) (string, error) {
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", server)
	if err != nil {
		return "", fmt.Errorf("koneksi ke %s: %w", server, err)
	}
	defer conn.Close()
	deadline := time.Now().Add(timeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = conn.SetDeadline(deadline)
	if _, err := io.WriteString(conn, query+"\r\n"); err != nil {
		return "", fmt.Errorf("kirim query: %w", err)
	}
	b, err := io.ReadAll(io.LimitReader(conn, whoisReadCap))
	if err != nil {
		return "", fmt.Errorf("baca respons: %w", err)
	}
	return string(b), nil
}

// whoisFields field terbatas yang diekstrak dari respons WHOIS.
type whoisFields struct {
	Registrar   string
	Created     string
	Expiry      string
	Updated     string
	Statuses    []string
	NameServers []string
	DNSSEC      string
	NetRange    string
	CIDR        string
	NetName     string
	OrgName     string
	Country     string
}

// parseWhoisResponse mengekstrak field + status ketersediaan dari respons
// mentah. Murni (tanpa I/O) supaya bisa di-fuzz.
func parseWhoisResponse(resp string) (whoisFields, string) {
	var f whoisFields
	lower := strings.ToLower(resp)
	for _, m := range whoisAvailableMarkers {
		if strings.Contains(lower, m) {
			return f, "available"
		}
	}

	seenStatus := map[string]bool{}
	seenNS := map[string]bool{}
	for _, line := range strings.Split(resp, "\n") {
		trimmed := strings.TrimSpace(strings.TrimRight(line, "\r"))
		if trimmed == "" || strings.HasPrefix(trimmed, "%") || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key, val, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		val = strings.TrimSpace(val)
		if val == "" {
			continue
		}
		switch key {
		case "registrar", "sponsoring registrar":
			if f.Registrar == "" {
				f.Registrar = val
			}
		case "creation date", "created", "created on", "created date", "registration date",
			"registered on", "registered", "domain registration date", "regdate":
			if f.Created == "" {
				f.Created = val
			}
		case "registry expiry date", "expiry date", "expiration date", "expires", "expiry",
			"paid-till", "renewal date", "registrar registration expiration date":
			if f.Expiry == "" {
				f.Expiry = val
			}
		case "updated date", "last updated", "last modified", "changed", "updated":
			if f.Updated == "" {
				f.Updated = val
			}
		case "domain status", "status", "state":
			for _, st := range strings.Split(val, ",") {
				st = strings.TrimSpace(st)
				if st == "" {
					continue
				}
				if fields := strings.Fields(st); len(fields) > 0 {
					st = fields[0] // buang URL EPP yang menempel
				}
				if !seenStatus[strings.ToLower(st)] && len(f.Statuses) < 8 {
					seenStatus[strings.ToLower(st)] = true
					f.Statuses = append(f.Statuses, st)
				}
			}
		case "name server", "nserver", "nameserver":
			for _, ns := range strings.Split(val, ",") {
				ns = strings.ToLower(strings.TrimSpace(ns))
				if fields := strings.Fields(ns); len(fields) > 0 {
					ns = fields[0]
				}
				ns = strings.TrimSuffix(ns, ".")
				if ns == "" || seenNS[ns] {
					continue
				}
				if len(f.NameServers) < 8 {
					seenNS[ns] = true
					f.NameServers = append(f.NameServers, ns)
				}
			}
		case "dnssec":
			if f.DNSSEC == "" {
				f.DNSSEC = strings.Fields(val)[0]
			}
		case "netrange":
			if f.NetRange == "" {
				f.NetRange = val
			}
		case "cidr":
			if f.CIDR == "" {
				f.CIDR = strings.Fields(val)[0]
			}
		case "netname":
			if f.NetName == "" {
				f.NetName = val
			}
		case "orgname", "org-name", "owner", "descr":
			if f.OrgName == "" {
				f.OrgName = val
			}
		case "country":
			if f.Country == "" {
				f.Country = val
			}
		}
	}
	sort.Strings(f.Statuses)
	sort.Strings(f.NameServers)

	if f.Registrar != "" || f.Created != "" || f.Expiry != "" || f.Updated != "" ||
		len(f.Statuses) > 0 || len(f.NameServers) > 0 || f.DNSSEC != "" ||
		f.NetRange != "" || f.CIDR != "" || f.NetName != "" || f.OrgName != "" || f.Country != "" {
		return f, "registered"
	}
	return f, "unknown"
}

// whoisLineValue mencari nilai key (case-insensitive) pada baris respons.
func whoisLineValue(resp string, keys ...string) string {
	for _, line := range strings.Split(resp, "\n") {
		trimmed := strings.TrimSpace(strings.TrimRight(line, "\r"))
		if trimmed == "" || strings.HasPrefix(trimmed, "%") || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key, val, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		val = strings.TrimSpace(val)
		if val == "" {
			continue
		}
		for _, want := range keys {
			if key == want {
				return val
			}
		}
	}
	return ""
}

// normalizeWhoisServer membentuk host:port untuk dial WHOIS (default 43).
func normalizeWhoisServer(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "whois://")
	s = strings.TrimPrefix(s, "rwhois://")
	return normalizeHostPort(s, "43")
}

// normalizeHostPort menambahkan port default bila bentuknya belum host:port
// (menangani literal IPv6 telanjang).
func normalizeHostPort(s, defPort string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if _, _, err := net.SplitHostPort(s); err == nil {
		return s
	}
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		return s + ":" + defPort
	}
	if strings.Count(s, ":") >= 2 {
		return "[" + s + "]:" + defPort
	}
	return s + ":" + defPort
}

// lastLabel mengembalikan label terakhir (TLD) dari domain.
func lastLabel(s string) string {
	s = strings.TrimSuffix(strings.TrimSpace(s), ".")
	if i := strings.LastIndexByte(s, '.'); i >= 0 {
		return s[i+1:]
	}
	return s
}

// whoisRowDetail meringkas record untuk kolom Detail baris.
func whoisRowDetail(rec whoisRecord) string {
	switch rec.State {
	case "registered":
		var parts []string
		if rec.Kind == "ip" {
			if rec.NetRange != "" {
				parts = append(parts, "net="+rec.NetRange)
			}
			if rec.OrgName != "" {
				parts = append(parts, "org="+truncateFor(rec.OrgName, 40))
			}
			if rec.Country != "" {
				parts = append(parts, "country="+rec.Country)
			}
		} else {
			if rec.Registrar != "" {
				parts = append(parts, "registrar="+truncateFor(rec.Registrar, 50))
			}
			if rec.Expiry != "" {
				parts = append(parts, "expires="+rec.Expiry)
			}
			if len(rec.NameServers) > 0 {
				ns := rec.NameServers
				if len(ns) > 3 {
					ns = ns[:3]
				}
				parts = append(parts, "ns="+strings.Join(ns, ","))
			}
		}
		if len(parts) == 0 {
			return "data registrasi ditemukan"
		}
		return strings.Join(parts, " ")
	case "available":
		if rec.Detail != "" {
			return rec.Detail
		}
		return "tidak terdaftar menurut registry"
	case "unknown":
		if rec.Detail != "" {
			return rec.Detail
		}
		return "respons tidak dikenali (lihat artifact)"
	default:
		return rec.Detail
	}
}

func writeWhoisArtifacts(workdir string, rows []whoisRecord) ([]registry.ArtifactRef, error) {
	sorted := make([]whoisRecord, len(rows))
	copy(sorted, rows)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Target < sorted[j].Target })

	var txt strings.Builder
	for _, r := range sorted {
		fmt.Fprintf(&txt, "== %s [%s]", r.Target, r.State)
		if r.Server != "" {
			fmt.Fprintf(&txt, " server=%s", r.Server)
		}
		txt.WriteString("\n")
		appendKV := func(k, v string) {
			if v != "" {
				fmt.Fprintf(&txt, "%-16s %s\n", k+":", v)
			}
		}
		appendKV("registrar", r.Registrar)
		appendKV("created", r.Created)
		appendKV("expiry", r.Expiry)
		appendKV("updated", r.Updated)
		appendKV("net_range", r.NetRange)
		appendKV("cidr", r.CIDR)
		appendKV("net_name", r.NetName)
		appendKV("org_name", r.OrgName)
		appendKV("country", r.Country)
		appendKV("dnssec", r.DNSSEC)
		if len(r.Statuses) > 0 {
			appendKV("statuses", strings.Join(r.Statuses, ", "))
		}
		if len(r.NameServers) > 0 {
			appendKV("name_servers", strings.Join(r.NameServers, ", "))
		}
		appendKV("detail", r.Detail)
	}
	txtPath := filepath.Join(workdir, "whois.txt")
	if err := os.WriteFile(txtPath, []byte(txt.String()), 0o644); err != nil {
		return nil, err
	}
	jsonlPath := filepath.Join(workdir, "whois.jsonl")
	if err := writeJSONL(jsonlPath, sorted); err != nil {
		return nil, err
	}
	infoTxt, _ := os.Stat(txtPath)
	infoJSON, _ := os.Stat(jsonlPath)
	return []registry.ArtifactRef{
		{Name: "whois.txt", Kind: "text", Entries: int64(len(sorted)), SizeBytes: fileSize(infoTxt)},
		{Name: "whois.jsonl", Kind: "jsonl", Entries: int64(len(sorted)), SizeBytes: fileSize(infoJSON)},
	}, nil
}
