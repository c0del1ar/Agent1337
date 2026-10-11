package tools

// devto_profile — OSINT profil akun DEV Community (dev.to) lewat API
// publik (tanpa autentikasi): identitas, lokasi, akun tertaut
// (twitter/github), dan artikel terbaru dengan reaksi/komentar.
// READ-ONLY.
//
// User tidak ada → HTTP 404 {"error":"not found"} (terverifikasi);
// artikel user tidak ada → HTTP 200 [] (bukan error). joined_at dari API
// berformat tampilan manusia ("Dec 27, 2015") — apa adanya, hanya
// published_timestamp artikel yang ISO. Base URL adalah var supaya test
// bisa memakai server in-process.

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

// devtoAPIBase URL dasar API dev.to; test mengganti var ini.
var devtoAPIBase = "https://dev.to"

// devtoReadCap batas byte per respons API.
const devtoReadCap = 1 << 20

// DevtoProfile mengembalikan definisi tool `devto_profile`.
func DevtoProfile() *registry.Tool {
	return &registry.Tool{
		Name:        "devto_profile",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1593.001",
		MitreName:   "Search Open Websites/Domains: Social Media",
		MaxTargets:  16,
		ChainStates: []string{"article"},
		Description: "Profile public DEV Community (dev.to) accounts via the public API: name, summary, location, website, linked Twitter/GitHub handles, join date, and up to 5 recent articles (reactions/comments/reading time). Articles are emitted as chainable rows. Read-only; the username is sent to dev.to.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "dev.to usernames to profile; may reference a previous task with task:<task_id>"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000), Min: i64(1000), Max: i64(30000),
				Description: "Per-request timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(2), Min: i64(1), Max: i64(4),
				Description: "Parallel usernames"},
		},
		Run: runDevtoProfile,
	}
}

type devtoUser struct {
	Username     string `json:"username"`
	Name         string `json:"name"`
	Summary      string `json:"summary"`
	Location     string `json:"location"`
	WebsiteURL   string `json:"website_url"`
	TwitterUser  string `json:"twitter_username"`
	GithubUser   string `json:"github_username"`
	JoinedAt     string `json:"joined_at"`
	ProfileImage string `json:"profile_image"`
}

type devtoArticle struct {
	Title           string `json:"title"`
	Description     string `json:"description"`
	URL             string `json:"url"`
	PublishedAt     string `json:"published_at"`
	PublishedStamp  string `json:"published_timestamp"`
	PublicReactions int64  `json:"public_reactions_count"`
	CommentsCount   int64  `json:"comments_count"`
	ReadingTimeMin  int64  `json:"reading_time_minutes"`
	Tags            string `json:"tags"`
	Language        string `json:"language"`
}

type devtoResult struct {
	Username   string         `json:"username"`
	User       *devtoUser     `json:"user,omitempty"`
	Articles   []devtoArticle `json:"articles,omitempty"`
	State      string         `json:"state"` // profile | not_found | error
	Detail     string         `json:"detail,omitempty"`
	RateLimits bool           `json:"rate_limited,omitempty"`
}

func runDevtoProfile(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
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
	results := make([]devtoResult, 0, len(targets))
	done := int64(0)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, raw := range targets {
		u := strings.TrimSpace(raw)
		g.Go(func() error {
			res := fetchDevtoProfile(gctx, client, u)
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
	sort.Slice(results, func(i, j int) bool { return results[i].Username < results[j].Username })
	counts := map[string]int64{}
	articleCount := int64(0)
	for _, res := range results {
		counts[res.State]++
		if res.RateLimits {
			counts["rate_limited"]++
		}
		switch res.State {
		case "profile":
			u := res.User
			detail := fmt.Sprintf("%d artikel", len(res.Articles))
			if u.Name != "" {
				detail = u.Name + " — " + detail
			}
			if u.JoinedAt != "" {
				detail += " — bergabung " + truncateFor(u.JoinedAt, 20)
			}
			if u.Location != "" {
				detail += " loc=" + truncateFor(u.Location, 30)
			}
			if u.TwitterUser != "" {
				detail += " tw=@" + truncateFor(u.TwitterUser, 20)
			}
			if u.GithubUser != "" {
				detail += " gh=" + truncateFor(u.GithubUser, 20)
			}
			ev.Row(registry.Row{Target: res.Username, State: "profile",
				Detail: sanitizeDetail(detail), Extra: marshalAny(res)})
			for _, a := range res.Articles {
				articleCount++
				ad := fmt.Sprintf("%s — ♥%d 💬%d — %d mnt", a.Title, a.PublicReactions, a.CommentsCount, a.ReadingTimeMin)
				if a.PublishedStamp != "" {
					ad += " — " + truncateFor(a.PublishedStamp, 10)
				}
				ev.Row(registry.Row{Target: a.URL, State: "article",
					Detail: sanitizeDetail(ad), Extra: marshalAny(a)})
			}
		case "not_found":
			ev.Row(registry.Row{Target: res.Username, State: "not_found", Detail: "akun dev.to tidak ada"})
		default:
			ev.Row(registry.Row{Target: res.Username, State: "error", Detail: sanitizeDetail(res.Detail)})
		}
	}
	for _, c := range []struct {
		key string
		n   int64
	}{
		{"usernames", int64(len(targets))},
		{"profiles", counts["profile"]},
		{"not_found", counts["not_found"]},
		{"articles", articleCount},
		{"errors", counts["error"]},
		{"rate_limited", counts["rate_limited"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writeDevtoArtifact(in.Workdir, results); err != nil {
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
			s := res.Username + " articles=" + itoa(len(res.Articles))
			if u.Name != "" {
				s += " name=" + truncateFor(u.Name, 40)
			}
			samples = append(samples, s)
		case "error":
			samples = append(samples, res.Username+" error: "+truncateFor(res.Detail, 80))
		default:
			samples = append(samples, res.Username+" tidak ditemukan")
		}
	}
	ev.Log("info", fmt.Sprintf("devto profile finished: %d profiles, %d articles, %d errors",
		counts["profile"], articleCount, counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "devto_profile",
			Counters: map[string]int64{
				"usernames": int64(len(targets)), "profiles": counts["profile"],
				"not_found": counts["not_found"], "articles": articleCount,
				"errors": counts["error"], "rate_limited": counts["rate_limited"],
			},
			Samples: samples,
			Notes: []string{
				"read-only: API publik dev.to tanpa autentikasi; username dikirim ke dev.to (pihak ketiga)",
				"tanggal bergabung dari API berformat tampilan (mis. \"Dec 27, 2015\") — hanya artikel yang ISO",
				"artikel = 5 terbaru; baris article chainable lewat URL-nya",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "devto_profiles.json", Kind: "json"}},
	}, nil
}

// devtoUsernameValid memvalidasi bentuk username dev.to (defensif:
// menolak karakter yang bisa menyusup ke query URL). Murni supaya bisa
// di-fuzz.
func devtoUsernameValid(username string) bool {
	return username != "" && len(username) <= 255 && !strings.ContainsAny(username, " \t/@?#%&")
}

// fetchDevtoProfile mengambil user + artikel terbaru.
func fetchDevtoProfile(ctx context.Context, client *http.Client, username string) devtoResult {
	res := devtoResult{Username: username}
	if !devtoUsernameValid(username) {
		res.State = "error"
		res.Detail = "username tidak valid"
		return res
	}

	var user devtoUser
	code, err := devtoGetJSON(ctx, client, "/api/users/by_username?url="+url.QueryEscape(username), &user)
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	switch {
	case code == http.StatusNotFound:
		res.State = "not_found"
		return res
	case code == http.StatusTooManyRequests:
		res.State = "error"
		res.RateLimits = true
		res.Detail = "HTTP 429 — rate limit API dev.to"
		return res
	case code != http.StatusOK:
		res.State = "error"
		res.Detail = fmt.Sprintf("HTTP %d dari API dev.to", code)
		return res
	}
	res.User = &user

	var articles []devtoArticle
	if _, err := devtoGetJSON(ctx, client,
		"/api/articles?username="+url.QueryEscape(username)+"&per_page=5", &articles); err == nil {
		if len(articles) > 5 {
			articles = articles[:5]
		}
		res.Articles = articles
	}

	res.State = "profile"
	return res
}

// devtoGetJSON melakukan GET dan decode JSON; mengembalikan status code.
func devtoGetJSON(ctx context.Context, client *http.Client, path string, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, devtoAPIBase+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "Agent1337-devto_profile/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, devtoReadCap))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return resp.StatusCode, fmt.Errorf("JSON tidak valid: %w", err)
	}
	return resp.StatusCode, nil
}

func writeDevtoArtifact(workdir string, results []devtoResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/devto_profiles.json", append(b, '\n'), 0o644)
}
