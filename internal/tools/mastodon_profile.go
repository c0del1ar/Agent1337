package tools

// mastodon_profile — OSINT profil akun Mastodon lewat API publik
// mastodon.social (tanpa autentikasi): identitas, statistik, bio, dan
// tautan profil yang (mungkin) terverifikasi. READ-ONLY.
//
// Lookup terfederasi: akun instance lain tetap resolve lewat
// mastodon.social (mis. stux@mstdn.social — terverifikasi), jadi satu
// host cukup. Format acct yang diterima: `user`, `user@host`, `@user`.
// 404 JSON untuk tidak ada. Field `note` dan `fields[].value` berisi
// HTML — dibersihkan; URL field diambil dari href (teks terlihat bisa
// menyembunyikan skema). Base URL adalah var supaya test bisa memakai
// server in-process.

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

// mastodonAPIBase URL dasar instance lookup Mastodon; test mengganti var ini.
var mastodonAPIBase = "https://mastodon.social"

// mastodonReadCap batas byte per respons API.
const mastodonReadCap = 512 << 10

// MastodonProfile mengembalikan definisi tool `mastodon_profile`.
func MastodonProfile() *registry.Tool {
	return &registry.Tool{
		Name:        "mastodon_profile",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1593.001",
		MitreName:   "Search Open Websites/Domains: Social Media",
		MaxTargets:  16,
		ChainStates: []string{"link"},
		Description: "Profile public Mastodon accounts via mastodon.social's unauthenticated lookup API (federated — accounts on other instances resolve too): display name, bio, follower/following/post counts, creation date, and profile links with verification status. Links are emitted as chainable rows. Read-only; the account name is sent to mastodon.social.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamString, Required: true,
				Description: "Mastodon accounts (user, user@host, or @user), comma/newline separated (max 16)"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000), Min: i64(1000), Max: i64(30000),
				Description: "Per-request timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(4), Min: i64(1), Max: i64(8),
				Description: "Parallel accounts"},
		},
		Run: runMastodonProfile,
	}
}

type mastodonField struct {
	Name       string `json:"name"`
	Value      string `json:"value"`
	VerifiedAt string `json:"verified_at"`
}

type mastodonAccount struct {
	ID             string          `json:"id"`
	Username       string          `json:"username"`
	Acct           string          `json:"acct"`
	DisplayName    string          `json:"display_name"`
	Note           string          `json:"note"`
	URL            string          `json:"url"`
	CreatedAt      string          `json:"created_at"`
	FollowersCount int64           `json:"followers_count"`
	FollowingCount int64           `json:"following_count"`
	StatusesCount  int64           `json:"statuses_count"`
	Bot            bool            `json:"bot"`
	Locked         bool            `json:"locked"`
	Fields         []mastodonField `json:"fields"`
}

type mastodonResult struct {
	Target     string           `json:"target"`
	Account    *mastodonAccount `json:"account,omitempty"`
	State      string           `json:"state"` // profile | not_found | invalid | error
	Detail     string           `json:"detail,omitempty"`
	RateLimits bool             `json:"rate_limited,omitempty"`
}

func runMastodonProfile(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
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
	results := make([]mastodonResult, 0, len(targets))
	done := int64(0)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, raw := range targets {
		t := strings.TrimSpace(raw)
		g.Go(func() error {
			res := fetchMastodonProfile(gctx, client, t)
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
	linkCount := int64(0)
	for _, res := range results {
		counts[res.State]++
		if res.RateLimits {
			counts["rate_limited"]++
		}
		switch res.State {
		case "profile":
			a := res.Account
			detail := fmt.Sprintf("followers=%d posts=%d", a.FollowersCount, a.StatusesCount)
			if a.DisplayName != "" {
				detail = a.DisplayName + " — " + detail
			}
			if a.CreatedAt != "" {
				detail += " — sejak " + truncateFor(a.CreatedAt, 10)
			}
			if a.Bot {
				detail += " bot"
			}
			if a.Locked {
				detail += " locked"
			}
			if note := htmlToText(a.Note, 120); note != "" {
				detail += " — " + note
			}
			ev.Row(registry.Row{Target: res.Target, State: "profile",
				Detail: sanitizeDetail(detail), Extra: marshalAny(res)})
			for _, f := range a.Fields {
				href := mastodonFieldHref(f.Value)
				if href == "" {
					continue
				}
				linkCount++
				status := "belum terverifikasi"
				if f.VerifiedAt != "" {
					status = "terverifikasi"
				}
				ev.Row(registry.Row{Target: href, State: "link",
					Detail: sanitizeDetail(htmlToText(f.Name, 60) + " — " + status)})
			}
		case "not_found":
			ev.Row(registry.Row{Target: res.Target, State: "not_found", Detail: "akun Mastodon tidak ada"})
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
		{"accounts", int64(len(targets))},
		{"profiles", counts["profile"]},
		{"not_found", counts["not_found"]},
		{"invalid", counts["invalid"]},
		{"links", linkCount},
		{"errors", counts["error"]},
		{"rate_limited", counts["rate_limited"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writeMastodonArtifact(in.Workdir, results); err != nil {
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
			a := res.Account
			s := res.Target + " followers=" + itoa(int(a.FollowersCount)) + " posts=" + itoa(int(a.StatusesCount))
			if a.DisplayName != "" {
				s += " name=" + truncateFor(a.DisplayName, 40)
			}
			samples = append(samples, s)
		case "error":
			samples = append(samples, res.Target+" error: "+truncateFor(res.Detail, 80))
		default:
			samples = append(samples, res.Target+" → "+res.State)
		}
	}
	ev.Log("info", fmt.Sprintf("mastodon profile finished: %d profiles, %d links, %d errors",
		counts["profile"], linkCount, counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "mastodon_profile",
			Counters: map[string]int64{
				"accounts": int64(len(targets)), "profiles": counts["profile"],
				"not_found": counts["not_found"], "invalid": counts["invalid"],
				"links": linkCount, "errors": counts["error"],
				"rate_limited": counts["rate_limited"],
			},
			Samples: samples,
			Notes: []string{
				"read-only: API lookup mastodon.social tanpa autentikasi; nama akun dikirim ke mastodon.social (pihak ketiga)",
				"lookup terfederasi: akun instance lain (user@host) tetap resolve lewat mastodon.social",
				"bio/field berisi HTML — dibersihkan; URL field diambil dari href-nya",
				"baris link chainable hanya bila field punya URL",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "mastodon_profiles.json", Kind: "json"}},
	}, nil
}

// normalizeMastodonAcct membersihkan dan memvalidasi bentuk acct:
// `user`, `user@host`, atau `@user` → bentuk lookup API. Host
// di-lowercase. Murni supaya bisa di-fuzz.
func normalizeMastodonAcct(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "@")
	if s == "" || len(s) > 320 {
		return "", false
	}
	parts := strings.Split(s, "@")
	if len(parts) > 2 {
		return "", false
	}
	user := parts[0]
	if user == "" || len(user) > 128 {
		return "", false
	}
	for _, r := range user {
		if !(r == '_' || r == '-' || r == '.' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			return "", false
		}
	}
	if len(parts) == 1 {
		return user, true
	}
	host := strings.ToLower(parts[1])
	if !keybaseDomainValid(host) {
		return "", false
	}
	return user + "@" + host, true
}

// mastodonFieldHref mengambil URL dari HTML value sebuah field profil.
// Nilai terverifikasi berbentuk <a href="…" …><span…>…</span></a> dan
// teks terlihat bisa MENYEMBUNYIKAN skema ("https://" di span invisible)
// — jadi href yang dipakai, bukan teks. Murni supaya bisa di-fuzz.
func mastodonFieldHref(value string) string {
	i := strings.Index(value, "href=\"")
	if i < 0 {
		return ""
	}
	rest := value[i+len("href=\""):]
	j := strings.Index(rest, "\"")
	if j < 0 {
		return ""
	}
	href := strings.TrimSpace(rest[:j])
	if !strings.HasPrefix(href, "http://") && !strings.HasPrefix(href, "https://") {
		return ""
	}
	if len(href) > 500 {
		return ""
	}
	return href
}

// fetchMastodonProfile mengambil satu akun lewat lookup terfederasi.
func fetchMastodonProfile(ctx context.Context, client *http.Client, raw string) mastodonResult {
	res := mastodonResult{Target: strings.TrimSpace(raw)}
	acct, ok := normalizeMastodonAcct(raw)
	if !ok {
		res.State = "invalid"
		res.Detail = "bentuk akun tidak valid (user, user@host, atau @user)"
		return res
	}
	res.Target = acct

	u := mastodonAPIBase + "/api/v1/accounts/lookup?acct=" + url.QueryEscape(acct)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	req.Header.Set("User-Agent", "Agent1337-mastodon_profile/1.0")
	resp, err := client.Do(req)
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, mastodonReadCap))
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}

	switch resp.StatusCode {
	case http.StatusOK:
		var a mastodonAccount
		if err := json.Unmarshal(body, &a); err != nil {
			res.State = "error"
			res.Detail = "JSON tidak valid: " + sanitizeDetail(err.Error())
			return res
		}
		res.Account = &a
		res.State = "profile"
	case http.StatusNotFound:
		res.State = "not_found"
	case http.StatusTooManyRequests:
		res.State = "error"
		res.RateLimits = true
		res.Detail = "HTTP 429 — rate limit mastodon.social"
	default:
		res.State = "error"
		res.Detail = fmt.Sprintf("HTTP %d dari mastodon.social", resp.StatusCode)
	}
	return res
}

func writeMastodonArtifact(workdir string, results []mastodonResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/mastodon_profiles.json", append(b, '\n'), 0o644)
}
