package tools

// discord_invite — OSINT resolusi invite Discord lewat API publik resmi
// (discord.com/api/v9, tanpa autentikasi): nama server, deskripsi,
// perkiraan jumlah member & online, kanal, dan masa berlaku invite.
// READ-ONLY.
//
// Invite tidak ada → HTTP 404 {"message":"Unknown Invite","code":10006}
// (terverifikasi) — dilaporkan not_found, bukan error.

import (
	"context"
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

// discordAPIBase URL dasar API publik Discord; test mengganti var ini.
var discordAPIBase = "https://discord.com/api/v9"

// discordReadCap batas byte per respons API.
const discordReadCap = 512 << 10

// DiscordInvite mengembalikan definisi tool `discord_invite`.
func DiscordInvite() *registry.Tool {
	return &registry.Tool{
		Name:        "discord_invite",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1593.001",
		MitreName:   "Search Open Websites/Domains: Social Media",
		MaxTargets:  32,
		Description: "Resolve Discord invite codes/links via the official public API: server (guild) name, description, approximate member and online counts, landing channel, and invite expiry. Read-only; the invite code is sent to discord.com. Never joins the server.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamString, Required: true,
				Description: "Invite codes or URLs (discord.gg/x, discord.com/invite/x), comma/newline separated (max 32)"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000), Min: i64(1000), Max: i64(30000),
				Description: "Per-request timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(4), Min: i64(1), Max: i64(8),
				Description: "Parallel invites"},
		},
		Run: runDiscordInvite,
	}
}

type discordInviteData struct {
	Code                     string `json:"code"`
	ExpiresAt                string `json:"expires_at"`
	ApproximateMemberCount   int64  `json:"approximate_member_count"`
	ApproximatePresenceCount int64  `json:"approximate_presence_count"`
	Guild                    *struct {
		ID                string `json:"id"`
		Name              string `json:"name"`
		Description       string `json:"description"`
		VerificationLevel int64  `json:"verification_level"`
	} `json:"guild"`
	Channel *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Type int64  `json:"type"`
	} `json:"channel"`
}

type discordResult struct {
	Input       string             `json:"input"`
	Code        string             `json:"code,omitempty"`
	Invite      *discordInviteData `json:"invite,omitempty"`
	State       string             `json:"state"` // guild | not_found | invalid | error
	Detail      string             `json:"detail,omitempty"`
	RateLimited bool               `json:"rate_limited,omitempty"`
}

func runDiscordInvite(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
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
	results := make([]discordResult, 0, len(targets))
	done := int64(0)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, raw := range targets {
		t := strings.TrimSpace(raw)
		g.Go(func() error {
			res := fetchDiscordInvite(gctx, client, t)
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
	sort.Slice(results, func(i, j int) bool {
		if results[i].Code != results[j].Code {
			return results[i].Code < results[j].Code
		}
		return results[i].Input < results[j].Input
	})
	counts := map[string]int64{}
	for _, res := range results {
		counts[res.State]++
		if res.RateLimited {
			counts["rate_limited"]++
		}
		switch res.State {
		case "guild":
			inv := res.Invite
			name := inv.Guild.Name
			if name == "" {
				name = "(nama tidak tersedia)"
			}
			detail := fmt.Sprintf("%s — ~%d member, ~%d online", name,
				inv.ApproximateMemberCount, inv.ApproximatePresenceCount)
			if inv.Channel != nil && inv.Channel.Name != "" {
				detail += ", kanal #" + inv.Channel.Name
			}
			if inv.ExpiresAt == "" {
				detail += " (permanen)"
			} else {
				detail += " expires=" + truncateFor(inv.ExpiresAt, 10)
			}
			ev.Row(registry.Row{Target: "https://discord.gg/" + res.Code, State: "guild",
				Detail: sanitizeDetail(detail), Extra: marshalAny(res)})
		case "not_found":
			ev.Row(registry.Row{Target: res.Code, State: "not_found",
				Detail: "invite tidak dikenal atau kedaluwarsa"})
		case "invalid":
			ev.Row(registry.Row{Target: res.Input, State: "invalid", Detail: sanitizeDetail(res.Detail)})
		default:
			ev.Row(registry.Row{Target: res.Input, State: "error", Detail: sanitizeDetail(res.Detail)})
		}
	}
	for _, c := range []struct {
		key string
		n   int64
	}{
		{"invites", int64(len(targets))},
		{"guilds", counts["guild"]},
		{"not_found", counts["not_found"]},
		{"invalid", counts["invalid"]},
		{"errors", counts["error"]},
		{"rate_limited", counts["rate_limited"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writeDiscordArtifact(in.Workdir, results); err != nil {
		ev.Log("error", "failed writing artifact: "+err.Error())
		return registry.Output{}, err
	}

	samples := make([]string, 0, 20)
	for _, res := range results {
		if len(samples) >= 20 {
			break
		}
		switch res.State {
		case "guild":
			inv := res.Invite
			samples = append(samples, fmt.Sprintf("%s → %q ~%d member", res.Code,
				truncateFor(inv.Guild.Name, 40), inv.ApproximateMemberCount))
		case "error":
			samples = append(samples, res.Input+" error: "+truncateFor(res.Detail, 80))
		default:
			samples = append(samples, res.Input+" → "+res.State)
		}
	}
	ev.Log("info", fmt.Sprintf("discord invite finished: %d guilds, %d not_found, %d error",
		counts["guild"], counts["not_found"], counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "discord_invite",
			Counters: map[string]int64{
				"invites": int64(len(targets)), "guilds": counts["guild"],
				"not_found": counts["not_found"], "invalid": counts["invalid"],
				"errors": counts["error"], "rate_limited": counts["rate_limited"],
			},
			Samples: samples,
			Notes: []string{
				"read-only: API publik resmi Discord tanpa autentikasi; kode invite dikirim ke discord.com (pihak ketiga)",
				"tool tidak pernah JOIN server — hanya membaca metadata preview",
				"jumlah member/online adalah perkiraan (approximate) dari Discord, bukan angka pasti",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "discord_invites.json", Kind: "json"}},
	}, nil
}

// extractDiscordInviteCode mengambil kode invite dari input: kode telanjang,
// discord.gg/<kode>, discord.com/invite/<kode>, dengan/tanpa skema dan
// query. Murni supaya bisa di-fuzz.
func extractDiscordInviteCode(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	lower := strings.ToLower(s)
	for _, p := range []string{"https://", "http://"} {
		if strings.HasPrefix(lower, p) {
			s, lower = s[len(p):], lower[len(p):]
			break
		}
	}
	for _, p := range []string{"www.discord.gg/", "discord.gg/", "www.discord.com/invite/", "discord.com/invite/", "discordapp.com/invite/"} {
		if strings.HasPrefix(lower, p) {
			s, lower = s[len(p):], lower[len(p):]
			break
		}
	}
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		s = s[:i]
	}
	s = strings.Trim(strings.TrimSpace(s), "/")
	if len(s) < 2 || len(s) > 64 {
		return "", false
	}
	for _, r := range s {
		if !(r == '-' || r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			return "", false
		}
	}
	return s, true
}

// fetchDiscordInvite menyelesaikan satu invite.
func fetchDiscordInvite(ctx context.Context, client *http.Client, raw string) discordResult {
	res := discordResult{Input: strings.TrimSpace(raw)}
	code, ok := extractDiscordInviteCode(raw)
	if !ok {
		res.State = "invalid"
		res.Detail = "bentuk kode invite tidak valid"
		return res
	}
	res.Code = code

	u := discordAPIBase + "/invites/" + code + "?with_counts=true"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	req.Header.Set("User-Agent", "Agent1337-discord_invite/1.0")
	resp, err := client.Do(req)
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, discordReadCap))
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}

	switch resp.StatusCode {
	case http.StatusOK:
		var inv discordInviteData
		if err := json.Unmarshal(body, &inv); err != nil {
			res.State = "error"
			res.Detail = "JSON tidak valid: " + sanitizeDetail(err.Error())
			return res
		}
		if inv.Guild == nil {
			// Invite grup DM / tanpa guild — bukan target OSINT server.
			res.State = "error"
			res.Detail = "invite bukan untuk server (tanpa guild)"
			return res
		}
		res.Invite = &inv
		res.State = "guild"
	case http.StatusNotFound:
		// {"message":"Unknown Invite","code":10006} (terverifikasi)
		res.State = "not_found"
	case http.StatusTooManyRequests:
		res.State = "error"
		res.RateLimited = true
		res.Detail = "HTTP 429 — rate limit API Discord"
	default:
		res.State = "error"
		res.Detail = fmt.Sprintf("HTTP %d dari API Discord", resp.StatusCode)
	}
	return res
}

func writeDiscordArtifact(workdir string, results []discordResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/discord_invites.json", append(b, '\n'), 0o644)
}
