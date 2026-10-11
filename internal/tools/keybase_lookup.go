package tools

// keybase_lookup — OSINT identitas Keybase lewat API publik (tanpa
// autentikasi): dua mode dalam satu tool. Input berbentuk username →
// profil + proof lintas platform (github/twitter/reddit/HN/…) yang
// membuktikan kepemilikan akun; input berbentuk domain → akun-akun
// Keybase yang membuktikan kepemilikan domain tersebut. READ-ONLY.
//
// API selalu membalas HTTP 200; status ada di body: code 0 = OK,
// 205 = NOT_FOUND, 100 = INPUT_ERROR (terverifikasi). Param `fields`
// wajib dipakai — tanpa itu respons membengkak ~100 KB vs ~300 B.
// Base URL adalah var supaya test bisa memakai server in-process.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"agent1337/internal/registry"
)

// keybaseAPIBase URL dasar API Keybase; test mengganti var ini.
var keybaseAPIBase = "https://keybase.io"

// keybaseReadCap batas byte per respons API.
const keybaseReadCap = 512 << 10

// KeybaseLookup mengembalikan definisi tool `keybase_lookup`.
func KeybaseLookup() *registry.Tool {
	return &registry.Tool{
		Name:        "keybase_lookup",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1593.001",
		MitreName:   "Search Open Websites/Domains: Social Media",
		MaxTargets:  16,
		ChainStates: []string{"proof", "account"},
		Description: "Look up Keybase identity data via the public API: for a username, the profile plus cross-platform proofs (GitHub/Twitter/Reddit/HN/…) that link accounts together; for a domain, the Keybase accounts that have proven ownership of it. Proof rows carry the proof URL and account rows are chainable. Read-only; the username/domain is sent to keybase.io.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "Keybase usernames (a-z, 0-9, _; 2-16 chars) or domains (domain mode lists accounts proving ownership); may reference a previous task with task:<task_id>"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000), Min: i64(1000), Max: i64(30000),
				Description: "Per-request timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(2), Min: i64(1), Max: i64(4),
				Description: "Parallel lookups"},
		},
		Run: runKeybaseLookup,
	}
}

type keybaseProof struct {
	ProofType  string `json:"proof_type"`
	Nametag    string `json:"nametag"`
	State      int    `json:"state"`
	ServiceURL string `json:"service_url"`
	ProofURL   string `json:"proof_url"`
	HumanURL   string `json:"human_url"`
}

type keybaseUser struct {
	Basics struct {
		Username string `json:"username"`
		FullName string `json:"full_name"`
		CTime    int64  `json:"ctime"`
	} `json:"basics"`
	Profile struct {
		FullName string `json:"full_name"`
		Bio      string `json:"bio"`
		Location string `json:"location"`
	} `json:"profile"`
	ProofsSummary struct {
		All []keybaseProof `json:"all"`
	} `json:"proofs_summary"`
}

type keybaseResult struct {
	Target   string        `json:"target"`
	Mode     string        `json:"mode"` // username | domain
	User     *keybaseUser  `json:"user,omitempty"`
	Accounts []keybaseUser `json:"accounts,omitempty"`
	State    string        `json:"state"` // profile | accounts | not_found | invalid | error
	Detail   string        `json:"detail,omitempty"`
}

func runKeybaseLookup(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, _ := in.Params["targets"].([]string)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 10000)) * time.Millisecond
	conc := int(intParam(in.Params, "concurrency", 2))

	client := &http.Client{Timeout: timeout}

	total := int64(len(targets))
	ev.Progress(0, total)

	var mu sync.Mutex
	results := make([]keybaseResult, 0, len(targets))
	done := int64(0)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, raw := range targets {
		t := strings.TrimSpace(raw)
		g.Go(func() error {
			res := fetchKeybaseLookup(gctx, client, t)
			mu.Lock()
			results = append(results, res)
			done++
			ev.Progress(done, total)
			mu.Unlock()
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return registry.Output{}, err
	}
	if err := ctx.Err(); err != nil {
		return registry.Output{}, fmt.Errorf("dibatalkan")
	}

	// Emisi deterministik setelah semua worker selesai.
	sort.Slice(results, func(i, j int) bool { return results[i].Target < results[j].Target })
	counts := map[string]int64{}
	proofCount := int64(0)
	for _, res := range results {
		counts[res.State]++
		switch res.State {
		case "profile":
			u := res.User
			detail := fmt.Sprintf("%d proofs", len(u.ProofsSummary.All))
			name := keybaseFullName(u)
			if name != "" {
				detail = name + " — " + detail
			}
			ev.Row(registry.Row{Target: res.Target, State: "profile",
				Detail: sanitizeDetail(detail), Extra: marshalAny(res)})
			for _, p := range u.ProofsSummary.All {
				proofCount++
				state := "invalid"
				if p.State == 1 {
					state = "valid"
				}
				ev.Row(registry.Row{Target: p.ProofURL, State: "proof",
					Detail: fmt.Sprintf("%s %s — %s", p.ProofType, p.Nametag, state)})
			}
		case "accounts":
			ev.Row(registry.Row{Target: res.Target, State: "accounts",
				Detail: fmt.Sprintf("%d akun membuktikan kepemilikan domain ini", len(res.Accounts))})
			for _, acc := range res.Accounts {
				proofCount += int64(len(acc.ProofsSummary.All))
				detail := fmt.Sprintf("%d proofs", len(acc.ProofsSummary.All))
				if name := keybaseFullName(&acc); name != "" {
					detail = name + " — " + detail
				}
				ev.Row(registry.Row{Target: acc.Basics.Username, State: "account",
					Detail: sanitizeDetail(detail), Extra: marshalAny(acc)})
			}
		case "not_found":
			ev.Row(registry.Row{Target: res.Target, State: "not_found", Detail: sanitizeDetail(res.Detail)})
		case "invalid":
			ev.Row(registry.Row{Target: res.Target, State: "invalid", Detail: sanitizeDetail(res.Detail)})
		default:
			ev.Row(registry.Row{Target: res.Target, State: "error", Detail: sanitizeDetail(res.Detail)})
		}
	}
	for _, c := range []struct {
		key string
		n   int64
	}{
		{"targets", int64(len(targets))},
		{"profiles", counts["profile"]},
		{"domains", counts["accounts"]},
		{"proofs", proofCount},
		{"not_found", counts["not_found"]},
		{"invalid", counts["invalid"]},
		{"errors", counts["error"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writeKeybaseArtifact(in.Workdir, results); err != nil {
		ev.Log("error", "failed writing artifact: "+err.Error())
		return registry.Output{}, err
	}

	samples := make([]string, 0, 20)
	for _, res := range results {
		if len(samples) >= 20 {
			break
		}
		switch res.State {
		case "profile":
			u := res.User
			s := res.Target + " proofs=" + itoa(len(u.ProofsSummary.All))
			if name := keybaseFullName(u); name != "" {
				s += " name=" + truncateFor(name, 40)
			}
			samples = append(samples, s)
		case "accounts":
			s := res.Target + " → " + itoa(len(res.Accounts)) + " akun:"
			for i, acc := range res.Accounts {
				if i >= 3 {
					s += " …"
					break
				}
				s += " " + acc.Basics.Username
			}
			samples = append(samples, s)
		case "error":
			samples = append(samples, res.Target+" error: "+truncateFor(res.Detail, 80))
		default:
			samples = append(samples, res.Target+" → "+res.State)
		}
	}
	ev.Log("info", fmt.Sprintf("keybase lookup finished: %d profiles, %d domain, %d not_found, %d error",
		counts["profile"], counts["accounts"], counts["not_found"], counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "keybase_lookup",
			Counters: map[string]int64{
				"targets": int64(len(targets)), "profiles": counts["profile"],
				"domains": counts["accounts"], "proofs": proofCount,
				"not_found": counts["not_found"], "invalid": counts["invalid"],
				"errors": counts["error"],
			},
			Samples: samples,
			Notes: []string{
				"read-only: API publik Keybase tanpa autentikasi; username/domain dikirim ke keybase.io (pihak ketiga)",
				"proof state 1 = terverifikasi; baris proof chainable lewat URL proof-nya",
				"mode domain = akun Keybase yang membuktikan kepemilikan domain (bisa 0..N akun)",
				"input alamat IP diklasifikasi offline dan tidak pernah dikirim",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "keybase_lookup.json", Kind: "json"}},
	}, nil
}

// keybaseFullName memilih nama tampilan: profile.full_name dulu, lalu
// basics.full_name. Murni.
func keybaseFullName(u *keybaseUser) string {
	if u.Profile.FullName != "" {
		return u.Profile.FullName
	}
	return u.Basics.FullName
}

// keybaseUsernameValid memvalidasi bentuk username Keybase: 2-16 karakter
// a-z/0-9/_ (case-insensitive). Hiphen, titik, dan karakter lain DITOLAK
// (terverifikasi: keduanya INPUT_ERROR di API). Murni supaya bisa
// di-fuzz.
func keybaseUsernameValid(s string) bool {
	if len(s) < 2 || len(s) > 16 {
		return false
	}
	for _, r := range s {
		if !(r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			return false
		}
	}
	return true
}

// keybaseDomainValid memvalidasi bentuk domain untuk mode domain. Murni.
func keybaseDomainValid(s string) bool {
	if s == "" || len(s) > 253 || !strings.Contains(s, ".") {
		return false
	}
	for _, label := range strings.Split(s, ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, r := range label {
			if !(r == '-' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
				return false
			}
		}
	}
	return true
}

// classifyKeybaseTarget menentukan mode dari bentuk input: "username" |
// "domain" | "invalid". IP literal selalu invalid (offline — tidak
// pernah dikirim ke layanan pihak ketiga). Murni supaya bisa di-fuzz.
func classifyKeybaseTarget(raw string) (string, string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "invalid", ""
	}
	if net.ParseIP(s) != nil {
		return "invalid", "alamat IP bukan username/domain"
	}
	if strings.Contains(s, ".") {
		if keybaseDomainValid(s) {
			return "domain", strings.ToLower(s)
		}
		return "invalid", "bentuk domain tidak valid"
	}
	if keybaseUsernameValid(s) {
		return "username", strings.ToLower(s)
	}
	return "invalid", "username Keybase 2-16 karakter (a-z, 0-9, _)"
}

// classifyKeybaseStatus menerjemahkan status.code body API: 0=OK,
// 205=NOT_FOUND, 100=INPUT_ERROR, lain=error. Murni.
func classifyKeybaseStatus(code int) string {
	switch code {
	case 0:
		return "ok"
	case 205:
		return "not_found"
	case 100:
		return "invalid"
	default:
		return "error"
	}
}

// parseKeybaseThem mengambil field `them` dari respons lookup: object
// (mode username), array (mode domain), atau null (tidak ada). Murni
// supaya bisa di-fuzz.
func parseKeybaseThem(raw json.RawMessage) (users []keybaseUser, found bool) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, false
	}
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal(raw, &users); err != nil {
			return nil, false
		}
		return users, len(users) > 0
	}
	var u keybaseUser
	if err := json.Unmarshal(raw, &u); err != nil {
		return nil, false
	}
	if u.Basics.Username == "" {
		return nil, false
	}
	return []keybaseUser{u}, true
}

// fetchKeybaseLookup mengambil profil (mode username) atau daftar akun
// pemilik domain (mode domain) untuk satu target.
func fetchKeybaseLookup(ctx context.Context, client *http.Client, raw string) keybaseResult {
	res := keybaseResult{Target: strings.TrimSpace(raw)}
	mode, norm := classifyKeybaseTarget(raw)
	res.Mode = mode
	if mode == "invalid" {
		res.State = "invalid"
		res.Detail = norm
		return res
	}
	res.Target = norm

	u := keybaseAPIBase + "/_/api/1.0/user/lookup.json?fields=basics,profile,proofs_summary&"
	if mode == "domain" {
		u += "domain=" + url.QueryEscape(norm)
	} else {
		u += "username=" + url.QueryEscape(norm)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	req.Header.Set("User-Agent", "Agent1337-keybase_lookup/1.0")
	resp, err := client.Do(req)
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, keybaseReadCap))
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	if resp.StatusCode != http.StatusOK {
		res.State = "error"
		res.Detail = fmt.Sprintf("HTTP %d dari API Keybase", resp.StatusCode)
		return res
	}

	// Body selalu 200; status ada di dalam JSON.
	var doc struct {
		Status struct {
			Code int    `json:"code"`
			Desc string `json:"desc"`
			Name string `json:"name"`
		} `json:"status"`
		Them json.RawMessage `json:"them"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		res.State = "error"
		res.Detail = "JSON tidak valid: " + sanitizeDetail(err.Error())
		return res
	}

	switch classifyKeybaseStatus(doc.Status.Code) {
	case "ok":
		users, found := parseKeybaseThem(doc.Them)
		if !found {
			res.State = "not_found"
			if mode == "domain" {
				res.Detail = "tidak ada akun Keybase yang membuktikan domain ini"
			} else {
				res.Detail = "username Keybase tidak ada"
			}
			return res
		}
		if mode == "domain" {
			if len(users) > 10 {
				users = users[:10]
			}
			res.Accounts = users
			res.State = "accounts"
			return res
		}
		u := users[0]
		res.User = &u
		res.State = "profile"
	case "not_found":
		res.State = "not_found"
		res.Detail = "username Keybase tidak ada"
	case "invalid":
		res.State = "invalid"
		res.Detail = "ditolak API Keybase: " + sanitizeDetail(doc.Status.Desc)
	default:
		res.State = "error"
		res.Detail = fmt.Sprintf("status Keybase %d (%s)", doc.Status.Code, sanitizeDetail(doc.Status.Name))
	}
	return res
}

func writeKeybaseArtifact(workdir string, results []keybaseResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/keybase_lookup.json", append(b, '\n'), 0o644)
}
