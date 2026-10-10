package tools

// bluesky_profile — OSINT profil akun Bluesky lewat API publik resmi
// (public.api.bsky.app, tanpa autentikasi): identitas, bio, statistik
// follower/following/post, tanggal dibuat, dan DID. READ-ONLY.
//
// Handle tidak ada → HTTP 400 {"error":"InvalidRequest","message":"Profile
// not found"} (terverifikasi) — diperlakukan sebagai not_found, bukan error.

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

// blueskyAPIBase URL dasar API publik Bluesky; test mengganti var ini.
var blueskyAPIBase = "https://public.api.bsky.app"

// blueskyReadCap batas byte per respons API.
const blueskyReadCap = 512 << 10

// BlueskyProfile mengembalikan definisi tool `bluesky_profile`.
func BlueskyProfile() *registry.Tool {
	return &registry.Tool{
		Name:        "bluesky_profile",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1593.001",
		MitreName:   "Search Open Websites/Domains: Social Media",
		MaxTargets:  32,
		ChainStates: []string{"profile"},
		Description: "Profile public Bluesky accounts via the official unauthenticated API: handle, display name, bio, DID, follower/following/post counts, creation date, avatar/banner presence, and verification status. Profiles are emitted as chainable rows. Read-only; the handle is sent to public.api.bsky.app.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamString, Required: true,
				Description: "Bluesky handles (user.bsky.social, custom domains), comma/newline separated (max 32); leading '@' is stripped"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000), Min: i64(1000), Max: i64(30000),
				Description: "Per-request timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(4), Min: i64(1), Max: i64(8),
				Description: "Parallel handles"},
		},
		Run: runBlueskyProfile,
	}
}

type blueskyProfileData struct {
	DID            string `json:"did"`
	Handle         string `json:"handle"`
	DisplayName    string `json:"displayName"`
	Description    string `json:"description"`
	Avatar         string `json:"avatar"`
	Banner         string `json:"banner"`
	CreatedAt      string `json:"createdAt"`
	FollowersCount int64  `json:"followersCount"`
	FollowsCount   int64  `json:"followsCount"`
	PostsCount     int64  `json:"postsCount"`
	Verification   struct {
		VerifiedStatus string `json:"verifiedStatus"`
	} `json:"verification"`
}

type blueskyResult struct {
	Handle      string              `json:"handle"`
	Profile     *blueskyProfileData `json:"profile,omitempty"`
	State       string              `json:"state"` // profile | not_found | invalid | error
	Detail      string              `json:"detail,omitempty"`
	RateLimited bool                `json:"rate_limited,omitempty"`
}

func runBlueskyProfile(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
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
	results := make([]blueskyResult, 0, len(targets))
	done := int64(0)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, raw := range targets {
		h := strings.TrimSpace(raw)
		g.Go(func() error {
			res := fetchBlueskyProfile(gctx, client, h)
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
	sort.Slice(results, func(i, j int) bool { return results[i].Handle < results[j].Handle })
	counts := map[string]int64{}
	for _, res := range results {
		counts[res.State]++
		if res.RateLimited {
			counts["rate_limited"]++
		}
		switch res.State {
		case "profile":
			p := res.Profile
			detail := fmt.Sprintf("followers=%d posts=%d", p.FollowersCount, p.PostsCount)
			if p.DisplayName != "" {
				detail = p.DisplayName + " — " + detail
			}
			if p.Verification.VerifiedStatus == "valid" {
				detail += " verified"
			}
			ev.Row(registry.Row{Target: "https://bsky.app/profile/" + p.Handle, State: "profile",
				Detail: sanitizeDetail(detail), Extra: marshalAny(res)})
		case "not_found":
			ev.Row(registry.Row{Target: res.Handle, State: "not_found", Detail: "profil Bluesky tidak ada"})
		case "invalid":
			ev.Row(registry.Row{Target: res.Handle, State: "invalid", Detail: sanitizeDetail(res.Detail)})
		default:
			ev.Row(registry.Row{Target: res.Handle, State: "error", Detail: sanitizeDetail(res.Detail)})
		}
	}
	for _, c := range []struct {
		key string
		n   int64
	}{
		{"handles", int64(len(targets))},
		{"profiles", counts["profile"]},
		{"not_found", counts["not_found"]},
		{"invalid", counts["invalid"]},
		{"errors", counts["error"]},
		{"rate_limited", counts["rate_limited"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writeBlueskyArtifact(in.Workdir, results); err != nil {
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
			p := res.Profile
			s := res.Handle + " followers=" + itoa(int(p.FollowersCount)) + " posts=" + itoa(int(p.PostsCount))
			if p.CreatedAt != "" {
				s += " since=" + truncateFor(p.CreatedAt, 10)
			}
			samples = append(samples, s)
		case "error":
			samples = append(samples, res.Handle+" error: "+truncateFor(res.Detail, 80))
		default:
			samples = append(samples, res.Handle+" → "+res.State)
		}
	}
	ev.Log("info", fmt.Sprintf("bluesky profile finished: %d profiles, %d not_found, %d error",
		counts["profile"], counts["not_found"], counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "bluesky_profile",
			Counters: map[string]int64{
				"handles": int64(len(targets)), "profiles": counts["profile"],
				"not_found": counts["not_found"], "invalid": counts["invalid"],
				"errors": counts["error"], "rate_limited": counts["rate_limited"],
			},
			Samples: samples,
			Notes: []string{
				"read-only: API publik resmi Bluesky tanpa autentikasi; handle dikirim ke public.api.bsky.app (pihak ketiga)",
				"handle tidak ada dibalas HTTP 400 'Profile not found' — dilaporkan sebagai not_found, bukan error",
				"profil chainable state profile (URL bsky.app); statistik hanya snapshot saat pemanggilan",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "bluesky_profiles.json", Kind: "json"}},
	}, nil
}

// normalizeBlueskyHandle membersihkan input (URL, @, query) dan
// memvalidasi bentuk handle. Murni supaya bisa di-fuzz.
func normalizeBlueskyHandle(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "@")
	lower := strings.ToLower(s)
	for _, p := range []string{"https://", "http://"} {
		if strings.HasPrefix(lower, p) {
			s, lower = s[len(p):], lower[len(p):]
			break
		}
	}
	for _, p := range []string{"www.bsky.app/profile/", "bsky.app/profile/"} {
		if strings.HasPrefix(lower, p) {
			s, lower = s[len(p):], lower[len(p):]
			break
		}
	}
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		s = s[:i]
	}
	s = strings.ToLower(strings.Trim(strings.TrimSpace(s), "/"))
	if s == "" || len(s) > 253 {
		return "", false
	}
	// Handle Bluesky = domain: minimal satu titik, label alfanumerik/-.
	if !strings.Contains(s, ".") {
		return "", false
	}
	for _, label := range strings.Split(s, ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return "", false
		}
		for _, r := range label {
			if !(r == '-' || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')) {
				return "", false
			}
		}
	}
	return s, true
}

// fetchBlueskyProfile mengambil profil satu handle.
func fetchBlueskyProfile(ctx context.Context, client *http.Client, raw string) blueskyResult {
	res := blueskyResult{Handle: strings.TrimSpace(raw)}
	h, ok := normalizeBlueskyHandle(raw)
	if !ok {
		res.State = "invalid"
		res.Detail = "bentuk handle tidak valid (mis. nama.bsky.social)"
		return res
	}
	res.Handle = h

	u := blueskyAPIBase + "/xrpc/app.bsky.actor.getProfile?actor=" + url.QueryEscape(h)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	req.Header.Set("User-Agent", "Agent1337-bluesky_profile/1.0")
	resp, err := client.Do(req)
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, blueskyReadCap))
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}

	switch resp.StatusCode {
	case http.StatusOK:
		var p blueskyProfileData
		if err := json.Unmarshal(body, &p); err != nil {
			res.State = "error"
			res.Detail = "JSON tidak valid: " + sanitizeDetail(err.Error())
			return res
		}
		res.Profile = &p
		res.State = "profile"
	case http.StatusBadRequest, http.StatusNotFound:
		// 400 {"error":"InvalidRequest","message":"Profile not found"}
		// (terverifikasi) atau 404 — keduanya berarti tidak ada.
		res.State = "not_found"
	case http.StatusTooManyRequests:
		res.State = "error"
		res.RateLimited = true
		res.Detail = "HTTP 429 — rate limit API Bluesky"
	default:
		res.State = "error"
		res.Detail = fmt.Sprintf("HTTP %d dari API Bluesky", resp.StatusCode)
	}
	return res
}

func writeBlueskyArtifact(workdir string, results []blueskyResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/bluesky_profiles.json", append(b, '\n'), 0o644)
}
