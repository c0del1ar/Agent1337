package tools

// pgp_keyserver — OSINT kunci PGP publik untuk sebuah alamat email lewat
// keys.openpgp.org (tanpa autentikasi): fingerprint, algoritma, ukuran,
// tanggal dibuat/kedaluwarsa, dan UID yang terverifikasi. READ-ONLY.
//
// keys.openpgp.org hanya mengindeks kunci yang UID-nya sudah
// diverifikasi lewat email — cakupan memang lebih rendah dari keyserver
// lain, tapi datanya bersih. Format machine-readable (options=mr) →
// baris teks; 404 = "No key found" (terverifikasi) → none.
// Base URL adalah var supaya test bisa memakai server in-process.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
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

// pgpKeyserverBase URL dasar keyserver; test mengganti var ini.
var pgpKeyserverBase = "https://keys.openpgp.org"

// pgpReadCap batas byte per respons.
const pgpReadCap = 256 << 10

// PGPKeyserver mengembalikan definisi tool `pgp_keyserver`.
func PGPKeyserver() *registry.Tool {
	return &registry.Tool{
		Name:        "pgp_keyserver",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1589.002",
		MitreName:   "Gather Victim Identity Information: Email Addresses",
		MaxTargets:  16,
		Description: "Look up published PGP keys for an email address on keys.openpgp.org: key fingerprints, algorithms, bit sizes, creation/expiry dates, and verified UIDs. Keys are emitted as rows (fingerprint targets). Read-only; the email address is sent to keys.openpgp.org (third party). Coverage is limited to keys whose UIDs were verified via email confirmation.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamString, Required: true,
				Description: "Email addresses to look up, comma/newline separated (max 16)"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000), Min: i64(1000), Max: i64(30000),
				Description: "Per-request timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(4), Min: i64(1), Max: i64(8),
				Description: "Parallel lookups"},
		},
		Run: runPGPKeyserver,
	}
}

type pgpKey struct {
	Fingerprint string   `json:"fingerprint"`
	Algo        string   `json:"algo"`
	Bits        int64    `json:"bits"`
	Created     int64    `json:"created"`
	Expires     int64    `json:"expires"`
	UIDs        []string `json:"uids,omitempty"`
}

type pgpResult struct {
	Email  string   `json:"email"`
	Keys   []pgpKey `json:"keys,omitempty"`
	State  string   `json:"state"` // keys | none | invalid | error
	Detail string   `json:"detail,omitempty"`
}

func runPGPKeyserver(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	raw, _ := in.Params["targets"].(string)
	targets := splitCommaList(raw)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	if len(targets) > 16 {
		targets = targets[:16]
	}
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 10000)) * time.Millisecond
	conc := int(intParam(in.Params, "concurrency", 4))

	client := &http.Client{Timeout: timeout}

	total := int64(len(targets))
	ev.Progress(0, total)

	var mu sync.Mutex
	results := make([]pgpResult, 0, len(targets))
	done := int64(0)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, raw := range targets {
		t := strings.TrimSpace(raw)
		g.Go(func() error {
			res := fetchPGPKeys(gctx, client, t)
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
	sort.Slice(results, func(i, j int) bool { return results[i].Email < results[j].Email })
	counts := map[string]int64{}
	keyCount := int64(0)
	for _, res := range results {
		counts[res.State]++
		switch res.State {
		case "keys":
			k := res.Keys[0]
			detail := fmt.Sprintf("%d kunci — %s/%d %s", len(res.Keys), k.Algo, k.Bits, truncateFor(k.Fingerprint, 16))
			ev.Row(registry.Row{Target: res.Email, State: "keys",
				Detail: sanitizeDetail(detail), Extra: marshalAny(res)})
			for _, key := range res.Keys {
				keyCount++
				kd := fmt.Sprintf("%s %dbit — dibuat %s", key.Algo, key.Bits, pgpDate(key.Created))
				if key.Expires > 0 {
					kd += " — kedaluwarsa " + pgpDate(key.Expires)
				}
				if len(key.UIDs) > 0 {
					kd += " — UID: " + strings.Join(key.UIDs, ", ")
				}
				ev.Row(registry.Row{Target: key.Fingerprint, State: "key",
					Detail: sanitizeDetail(kd), Extra: marshalAny(key)})
			}
		case "none":
			ev.Row(registry.Row{Target: res.Email, State: "none",
				Detail: "tidak ada kunci PGP terpublikasi di keys.openpgp.org"})
		case "invalid":
			ev.Row(registry.Row{Target: res.Email, State: "invalid", Detail: sanitizeDetail(res.Detail)})
		default:
			ev.Row(registry.Row{Target: res.Email, State: "error", Detail: sanitizeDetail(res.Detail)})
		}
	}
	for _, c := range []struct {
		key string
		n   int64
	}{
		{"emails", int64(len(targets))},
		{"with_keys", counts["keys"]},
		{"keys", keyCount},
		{"none", counts["none"]},
		{"invalid", counts["invalid"]},
		{"errors", counts["error"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writePGPArtifact(in.Workdir, results); err != nil {
		ev.Log("error", "failed writing artifact: "+err.Error())
		return registry.Output{}, err
	}

	samples := make([]string, 0, 20)
	for _, res := range results {
		if len(samples) >= 20 {
			break
		}
		switch res.State {
		case "keys":
			k := res.Keys[0]
			s := res.Email + " " + itoa(len(res.Keys)) + " kunci, " + k.Algo + "/" + itoa(int(k.Bits)) +
				" " + truncateFor(k.Fingerprint, 16)
			samples = append(samples, s)
		case "error":
			samples = append(samples, res.Email+" error: "+truncateFor(res.Detail, 80))
		default:
			samples = append(samples, res.Email+" → "+res.State)
		}
	}
	ev.Log("info", fmt.Sprintf("pgp keyserver finished: %d emails with keys (%d kunci), %d none, %d error",
		counts["keys"], keyCount, counts["none"], counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "pgp_keyserver",
			Counters: map[string]int64{
				"emails": int64(len(targets)), "with_keys": counts["keys"],
				"keys": keyCount, "none": counts["none"],
				"invalid": counts["invalid"], "errors": counts["error"],
			},
			Samples: samples,
			Notes: []string{
				"read-only: keys.openpgp.org tanpa autentikasi; alamat email dikirim ke keyserver (pihak ketiga)",
				"cakupan terbatas: hanya kunci yang UID-nya sudah diverifikasi email (kebijakan keys.openpgp.org)",
				"fingerprint = 40 hex karakter; baris key memuat UID terverifikasi",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "pgp_keys.json", Kind: "json"}},
	}, nil
}

// pgpEmailValid memvalidasi bentuk alamat email (defensif: offline —
// input tidak valid TIDAK PERNAH dikirim ke keyserver). Murni supaya
// bisa di-fuzz.
func pgpEmailValid(s string) bool {
	if s == "" || len(s) > 254 {
		return false
	}
	at := strings.Index(s, "@")
	if at <= 0 || at != strings.LastIndex(s, "@") || at == len(s)-1 {
		return false
	}
	local, domain := s[:at], s[at+1:]
	if strings.ContainsAny(local, " \t/?#%") || strings.ContainsAny(domain, " \t/?#%") {
		return false
	}
	return keybaseDomainValid(domain)
}

// parsePGPMrIndex mem-parse output machine-readable keyserver
// (op=index&options=mr): baris info/pub/uid. Mengembalikan daftar kunci
// dengan UID-nya. Murni supaya bisa di-fuzz.
func parsePGPMrIndex(body string) []pgpKey {
	var keys []pgpKey
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Split(line, ":")
		switch fields[0] {
		case "pub":
			// pub:<fingerprint>:<algo>:<bits>:<created>:<expires>:<flags>
			if len(fields) < 6 {
				continue
			}
			fp := strings.ToUpper(fields[1])
			if len(fp) < 16 || len(fp) > 64 || !isHex(fp) {
				continue
			}
			bits, _ := parseInt64(fields[3])
			created, _ := parseInt64(fields[4])
			expires, _ := parseInt64(fields[5])
			keys = append(keys, pgpKey{
				Fingerprint: fp,
				Algo:        pgpAlgoName(fields[2]),
				Bits:        bits,
				Created:     created,
				Expires:     expires,
			})
		case "uid":
			// uid:<uid>:<created>:<expires>:<flags>
			if len(fields) < 2 || len(keys) == 0 {
				continue
			}
			uid := fields[1]
			if uid == "" || len(uid) > 200 {
				continue
			}
			// UID dikaitkan ke kunci pub terakhir (format mr: uid
			// mengikuti pub-nya).
			k := &keys[len(keys)-1]
			if len(k.UIDs) < 5 {
				k.UIDs = append(k.UIDs, uid)
			}
		}
	}
	return keys
}

func isHex(s string) bool {
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return false
		}
	}
	return true
}

func parseInt64(s string) (int64, bool) {
	if s == "" {
		return 0, false
	}
	var n int64
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
		n = n*10 + int64(r-'0')
		if n > 1<<62 {
			return 0, false
		}
	}
	return n, true
}

// pgpAlgoName menerjemahkan nomor algoritma OpenPGP ke nama ringkas.
// Murni.
func pgpAlgoName(code string) string {
	switch code {
	case "1":
		return "RSA"
	case "3":
		return "RSA-sign"
	case "16":
		return "ElGamal"
	case "17":
		return "DSA"
	case "18":
		return "ECDH"
	case "19":
		return "ECDSA"
	case "22":
		return "EdDSA"
	default:
		if code == "" {
			return "?"
		}
		return "algo-" + code
	}
}

// pgpDate mengubah Unix timestamp ke tanggal YYYY-MM-DD. Murni.
func pgpDate(ts int64) string {
	if ts <= 0 {
		return "?"
	}
	return time.Unix(ts, 0).UTC().Format("2006-01-02")
}

// fetchPGPKeys mencari kunci publik untuk satu email.
func fetchPGPKeys(ctx context.Context, client *http.Client, raw string) pgpResult {
	res := pgpResult{Email: strings.TrimSpace(raw)}
	email := strings.ToLower(res.Email)
	if !pgpEmailValid(email) {
		res.State = "invalid"
		res.Detail = "bentuk alamat email tidak valid"
		return res
	}
	res.Email = email

	u := pgpKeyserverBase + "/pks/lookup?op=index&options=mr&search=" + url.QueryEscape(email)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	req.Header.Set("User-Agent", "Agent1337-pgp_keyserver/1.0")
	resp, err := client.Do(req)
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, pgpReadCap))
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}

	switch resp.StatusCode {
	case http.StatusOK:
		keys := parsePGPMrIndex(string(body))
		if len(keys) == 0 {
			res.State = "none"
			return res
		}
		if len(keys) > 10 {
			keys = keys[:10]
		}
		res.Keys = keys
		res.State = "keys"
	case http.StatusNotFound:
		// Body teks polos "No key found for email address X".
		res.State = "none"
	case http.StatusTooManyRequests:
		res.State = "error"
		res.Detail = "HTTP 429 — rate limit keyserver"
	default:
		res.State = "error"
		res.Detail = fmt.Sprintf("HTTP %d dari keys.openpgp.org", resp.StatusCode)
	}
	return res
}

func writePGPArtifact(workdir string, results []pgpResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/pgp_keys.json", append(b, '\n'), 0o644)
}
