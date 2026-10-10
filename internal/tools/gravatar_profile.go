package tools

// gravatar_profile — OSINT profil Gravatar dari alamat email: nama tampil,
// bio, lokasi, URL profil publik, dan — inti "vice versa" — akun-akun
// platform lain yang ditautkan (X, LinkedIn, GitHub, Instagram, …).
// READ-ONLY + PASIF.
//
// PRIVASI: alamat email TIDAK pernah dikirim ke mana pun; hanya hash MD5
// (huruf kecil, di-trim) yang menjadi bagian URL — persis kontrak yang
// sama dengan email_osint.checkGravatar. Test mengunci jaminan ini.
//
// Endpoint yang dipakai adalah API JSON legacy secure.gravatar.com
// (terverifikasi live: 200 JSON profil / 404 "User not found").
// Kasus tepi yang juga terverifikasi: avatar ada tetapi profil publik
// tidak → 404 HTML; karena itu 404 JSON/HTML dikonfirmasi ulang lewat
// endpoint avatar ?d=404 supaya statusnya jujur (state "avatar").

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"agent1337/internal/registry"
)

// gravatarProfileBase host API JSON Gravatar; test mengganti var ini.
var gravatarProfileBase = "https://secure.gravatar.com"

// gravatarReadCap batas byte per respons API.
const gravatarReadCap = 512 << 10

// gravatarMaxAccounts batas akun tertaut yang dilaporkan per profil.
const gravatarMaxAccounts = 20

// GravatarProfile mengembalikan definisi tool `gravatar_profile`.
func GravatarProfile() *registry.Tool {
	return &registry.Tool{
		Name:        "gravatar_profile",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1589.002",
		MitreName:   "Gather Victim Identity Information: Email Addresses",
		MaxTargets:  32,
		ChainStates: []string{"profile", "account"},
		Description: "Profile email addresses through Gravatar: display name, bio, location, public profile URL, and the linked accounts the owner published (X, LinkedIn, GitHub, Instagram, …). Only the MD5 hash of each address leaves this machine — the address itself is never sent anywhere. Profiles and linked accounts are emitted as chainable rows.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamString, Required: true,
				Description: "Email addresses to profile, comma/newline separated (max 32)"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000), Min: i64(1000), Max: i64(30000),
				Description: "Per-request timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(4), Min: i64(1), Max: i64(8),
				Description: "Parallel addresses"},
		},
		Run: runGravatarProfile,
	}
}

type gravatarAccount struct {
	Domain    string `json:"domain"`
	Display   string `json:"display"`
	URL       string `json:"url"`
	Username  string `json:"username"`
	Verified  bool   `json:"verified"`
	Name      string `json:"name"`
	Shortname string `json:"shortname"`
}

type gravatarEntry struct {
	Hash              string            `json:"hash"`
	ProfileURL        string            `json:"profileUrl"`
	PreferredUsername string            `json:"preferredUsername"`
	DisplayName       string            `json:"displayName"`
	AboutMe           string            `json:"aboutMe"`
	CurrentLocation   string            `json:"currentLocation"`
	JobTitle          string            `json:"job_title"`
	Company           string            `json:"company"`
	Accounts          []gravatarAccount `json:"accounts"`
}

type gravatarResult struct {
	Email       string            `json:"email"`
	State       string            `json:"state"` // profile | avatar | not_found | invalid | error
	Profile     *gravatarEntry    `json:"profile,omitempty"`
	Accounts    []gravatarAccount `json:"accounts,omitempty"`
	ProfileURL  string            `json:"profile_url,omitempty"`
	Detail      string            `json:"detail,omitempty"`
	RateLimited bool              `json:"rate_limited,omitempty"`
}

func runGravatarProfile(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	raw, _ := in.Params["targets"].(string)
	targets := splitCommaList(raw)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	if len(targets) > 32 {
		targets = targets[:32]
	}
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 10000)) * time.Millisecond
	conc := int(intParam(in.Params, "concurrency", 4))

	client := &http.Client{Timeout: timeout}

	total := int64(len(targets))
	ev.Progress(0, total)

	var mu sync.Mutex
	results := make([]gravatarResult, 0, len(targets))
	done := int64(0)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, raw := range targets {
		email := strings.TrimSpace(raw)
		g.Go(func() error {
			res := fetchGravatarProfile(gctx, client, email)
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
	accountTotal := int64(0)
	for _, res := range results {
		counts[res.State]++
		if res.RateLimited {
			counts["rate_limited"]++
		}
		switch res.State {
		case "profile":
			p := res.Profile
			detail := fmt.Sprintf("%d akun tertaut", len(res.Accounts))
			if p.DisplayName != "" {
				detail = p.DisplayName + " — " + detail
			}
			if p.CurrentLocation != "" {
				detail += " loc=" + truncateFor(p.CurrentLocation, 30)
			}
			ev.Row(registry.Row{Target: res.ProfileURL, State: "profile",
				Detail: sanitizeDetail(detail), Extra: marshalAny(res)})
			for _, acc := range res.Accounts {
				accountTotal++
				accDetail := acc.Name
				if acc.Username != "" {
					accDetail += " @" + acc.Username
				}
				if acc.Verified {
					accDetail += " (terverifikasi)"
				}
				ev.Row(registry.Row{Target: acc.URL, State: "account",
					Detail: sanitizeDetail(accDetail), Extra: marshalAny(acc)})
			}
		case "avatar":
			ev.Row(registry.Row{Target: res.Email, State: "avatar",
				Detail: "gravatar terdaftar (avatar ada) tetapi profil publik tidak tersedia"})
		case "not_found":
			ev.Row(registry.Row{Target: res.Email, State: "not_found",
				Detail: "tidak ada gravatar untuk alamat ini"})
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
		{"profiles", counts["profile"]},
		{"avatar_only", counts["avatar"]},
		{"accounts", accountTotal},
		{"not_found", counts["not_found"]},
		{"invalid", counts["invalid"]},
		{"errors", counts["error"]},
		{"rate_limited", counts["rate_limited"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writeGravatarArtifact(in.Workdir, results); err != nil {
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
			names := make([]string, 0, len(res.Accounts))
			for _, acc := range res.Accounts {
				names = append(names, acc.Shortname)
			}
			s := res.Email + " → " + truncateFor(res.Profile.DisplayName, 30)
			if len(names) > 0 {
				s += " + " + strings.Join(names, ", ")
			}
			samples = append(samples, s)
		case "error":
			samples = append(samples, res.Email+" error: "+truncateFor(res.Detail, 80))
		default:
			samples = append(samples, res.Email+" → "+res.State)
		}
	}
	ev.Log("info", fmt.Sprintf("gravatar profile finished: %d profiles, %d avatar-only, %d accounts, %d not_found, %d error",
		counts["profile"], counts["avatar"], accountTotal, counts["not_found"], counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "gravatar_profile",
			Counters: map[string]int64{
				"emails": int64(len(targets)), "profiles": counts["profile"],
				"avatar_only": counts["avatar"], "accounts": accountTotal,
				"not_found": counts["not_found"], "invalid": counts["invalid"],
				"errors": counts["error"], "rate_limited": counts["rate_limited"],
			},
			Samples: samples,
			Notes: []string{
				"PASIF + PRIVASI: alamat email tidak pernah dikirim; hanya hash MD5 yang menjadi bagian URL (pihak ketiga hanya melihat hash)",
				"profil publik bersifat opt-in pemiliknya; banyak email hanya punya avatar tanpa profil — dilaporkan state avatar",
				"akun tertaut (X/LinkedIn/GitHub/…) adalah data yang dipublikasikan pemilik profil, bukan hasil enumerasi",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "gravatar_profiles.json", Kind: "json"}},
	}, nil
}

// gravatarMD5 menghitung hash yang dikirim ke Gravatar: MD5 dari alamat
// huruf kecil yang di-trim (kontrak sama dengan email_osint). Murni
// supaya bisa di-fuzz.
func gravatarMD5(email string) string {
	sum := md5.Sum([]byte(strings.ToLower(strings.TrimSpace(email))))
	return hex.EncodeToString(sum[:])
}

// parseGravatarProfile mengekstrak entry dari body JSON API. Murni supaya
// bisa di-fuzz.
func parseGravatarProfile(body []byte) ([]gravatarEntry, error) {
	var resp struct {
		Entry []gravatarEntry `json:"entry"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	return resp.Entry, nil
}

// fetchGravatarProfile mengambil profil satu alamat (hash-only).
func fetchGravatarProfile(ctx context.Context, client *http.Client, email string) gravatarResult {
	res := gravatarResult{Email: email}
	if !emailAddrPattern.MatchString(email) || strings.Count(email, "@") != 1 {
		res.State = "invalid"
		res.Detail = "bentuk alamat tidak valid"
		return res
	}
	hash := gravatarMD5(email)

	body, status, err := gravatarGet(ctx, client, gravatarProfileBase+"/"+hash+".json")
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	switch status {
	case http.StatusOK:
		entries, err := parseGravatarProfile(body)
		if err != nil || len(entries) == 0 {
			res.State = "error"
			res.Detail = "JSON profil tidak valid"
			return res
		}
		entry := entries[0]
		entry.Accounts = sortAndCapAccounts(entry.Accounts)
		res.Profile = &entry
		res.Accounts = entry.Accounts
		res.ProfileURL = entry.ProfileURL
		if res.ProfileURL == "" {
			res.ProfileURL = "https://gravatar.com/" + hash
		}
		res.State = "profile"
	case http.StatusNotFound:
		// Bisa berarti: tidak ada gravatar sama sekali, ATAU avatar ada
		// tetapi profil publik tidak (terverifikasi live → 404 HTML).
		// Konfirmasi lewat endpoint avatar supaya statusnya jujur.
		code, err := gravatarAvatarExists(ctx, client, hash)
		switch {
		case err != nil:
			res.State = "error"
			res.Detail = sanitizeDetail(err.Error())
		case code == http.StatusOK:
			res.State = "avatar"
		default:
			res.State = "not_found"
		}
	case http.StatusTooManyRequests:
		res.State = "error"
		res.RateLimited = true
		res.Detail = "HTTP 429 — rate limit Gravatar"
	default:
		res.State = "error"
		res.Detail = fmt.Sprintf("HTTP %d dari Gravatar", status)
	}
	return res
}

// gravatarGet GET satu URL dengan UA tool.
func gravatarGet(ctx context.Context, client *http.Client, u string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "Agent1337-gravatar_profile/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, gravatarReadCap))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return body, resp.StatusCode, nil
}

// gravatarAvatarExists memeriksa keberadaan avatar (hash-only, ?d=404).
func gravatarAvatarExists(ctx context.Context, client *http.Client, hash string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, gravatarProfileBase+"/avatar/"+hash+"?d=404", nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "Agent1337-gravatar_profile/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<10))
	return resp.StatusCode, nil
}

// sortAndCapAccounts mengurutkan akun tertaut berdasarkan URL dan
// membatasi jumlahnya. Murni supaya bisa di-fuzz.
func sortAndCapAccounts(accounts []gravatarAccount) []gravatarAccount {
	out := make([]gravatarAccount, 0, len(accounts))
	for _, acc := range accounts {
		if acc.URL == "" {
			continue
		}
		out = append(out, acc)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].URL < out[j].URL })
	if len(out) > gravatarMaxAccounts {
		out = out[:gravatarMaxAccounts]
	}
	return out
}

func writeGravatarArtifact(workdir string, results []gravatarResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/gravatar_profiles.json", append(b, '\n'), 0o644)
}
