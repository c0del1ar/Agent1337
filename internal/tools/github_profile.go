package tools

// github_profile — OSINT profil akun GitHub lewat REST API publik
// (tanpa autentikasi): identitas profil, statistik, organisasi, dan repo
// yang menyebut email/kontak. READ-ONLY.
//
// API publik membatasi 60 request/jam per IP — 429/403 dilaporkan sebagai
// error per target, bukan kegagalan task. Base URL adalah var supaya test
// bisa memakai server in-process.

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

// githubAPIBase URL dasar API GitHub; test mengganti var ini.
var githubAPIBase = "https://api.github.com"

// githubReadCap batas byte per respons API.
const githubReadCap = 1 << 20

// GithubProfile mengembalikan definisi tool `github_profile`.
func GithubProfile() *registry.Tool {
	return &registry.Tool{
		Name:        "github_profile",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1593.003",
		MitreName:   "Search Open Websites/Domains: Code Repositories",
		MaxTargets:  16,
		ChainStates: []string{"repo"},
		Description: "Profile public GitHub accounts via the unauthenticated REST API: name, bio, company, location, blog, creation date, repo/follower counts, public orgs, and recent repositories. Repos are emitted as chainable rows. Read-only; subject to GitHub's anonymous rate limit (60/hour).",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "GitHub usernames to profile; may reference a previous task with task:<task_id>"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000), Min: i64(1000), Max: i64(30000),
				Description: "Per-request timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(2), Min: i64(1), Max: i64(4),
				Description: "Parallel usernames"},
		},
		Run: runGithubProfile,
	}
}

type githubUser struct {
	Login       string `json:"login"`
	Name        string `json:"name"`
	Company     string `json:"company"`
	Blog        string `json:"blog"`
	Location    string `json:"location"`
	Email       string `json:"email"`
	Bio         string `json:"bio"`
	Twitter     string `json:"twitter_username"`
	PublicRepos int    `json:"public_repos"`
	Followers   int    `json:"followers"`
	Following   int    `json:"following"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
	Hireable    bool   `json:"hireable"`
	SiteAdmin   bool   `json:"site_admin"`
}

type githubRepo struct {
	Name     string `json:"name"`
	HTMLURL  string `json:"html_url"`
	Language string `json:"language"`
	Fork     bool   `json:"fork"`
	Stars    int    `json:"stargazers_count"`
	PushedAt string `json:"pushed_at"`
}

type githubOrg struct {
	Login string `json:"login"`
}

type githubProfileResult struct {
	Username   string       `json:"username"`
	User       *githubUser  `json:"user,omitempty"`
	Orgs       []string     `json:"orgs,omitempty"`
	Repos      []githubRepo `json:"repos,omitempty"`
	State      string       `json:"state"` // profile | not_found | error
	Detail     string       `json:"detail,omitempty"`
	RateLimits bool         `json:"rate_limited,omitempty"`
}

func runGithubProfile(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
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
	results := make([]githubProfileResult, 0, len(targets))
	done := int64(0)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, raw := range targets {
		u := strings.TrimSpace(raw)
		g.Go(func() error {
			res := fetchGithubProfile(gctx, client, u)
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

	sort.Slice(results, func(i, j int) bool { return results[i].Username < results[j].Username })
	counts := map[string]int64{}
	repoCount := int64(0)
	for _, res := range results {
		counts[res.State]++
		if res.RateLimits {
			counts["rate_limited"]++
		}
		switch res.State {
		case "profile":
			u := res.User
			detail := fmt.Sprintf("repos=%d followers=%d", u.PublicRepos, u.Followers)
			if u.Name != "" {
				detail = u.Name + " — " + detail
			}
			if u.Company != "" {
				detail += " company=" + truncateFor(u.Company, 40)
			}
			if u.Location != "" {
				detail += " loc=" + truncateFor(u.Location, 30)
			}
			ev.Row(registry.Row{Target: res.Username, State: "profile", Detail: sanitizeDetail(detail), Extra: marshalAny(res)})
			for _, repo := range res.Repos {
				repoCount++
				ev.Row(registry.Row{Target: repo.HTMLURL, State: "repo",
					Detail: fmt.Sprintf("%s lang=%s stars=%d pushed=%s", repo.Name, repo.Language, repo.Stars, repo.PushedAt),
					Extra:  marshalAny(repo)})
			}
		case "not_found":
			ev.Row(registry.Row{Target: res.Username, State: "not_found", Detail: "akun GitHub tidak ada"})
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
		{"repos", repoCount},
		{"errors", counts["error"]},
		{"rate_limited", counts["rate_limited"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writeGithubArtifact(in.Workdir, results); err != nil {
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
			s := res.Username + " repos=" + itoa(u.PublicRepos) + " followers=" + itoa(u.Followers)
			if u.CreatedAt != "" {
				s += " since=" + truncateFor(u.CreatedAt, 10)
			}
			samples = append(samples, s)
		case "error":
			samples = append(samples, res.Username+" error: "+truncateFor(res.Detail, 80))
		default:
			samples = append(samples, res.Username+" tidak ditemukan")
		}
	}
	ev.Log("info", fmt.Sprintf("github profile finished: %d profiles, %d repos, %d errors",
		counts["profile"], repoCount, counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "github_profile",
			Counters: map[string]int64{
				"usernames": int64(len(targets)), "profiles": counts["profile"],
				"not_found": counts["not_found"], "repos": repoCount,
				"errors": counts["error"], "rate_limited": counts["rate_limited"],
			},
			Samples: samples,
			Notes: []string{
				"read-only: API publik GitHub tanpa autentikasi (rate limit 60/jam per IP)",
				"email profil hanya muncul bila user sendiri mempublikasikannya",
				"repo yang tampil = 10 terbaru yang di-push; detail lengkap ada di artifact",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "github_profiles.json", Kind: "json"}},
	}, nil
}

// githubUsernameValid memvalidasi bentuk username GitHub (defensif:
// menolak karakter yang bisa menyusup ke path URL). Murni supaya bisa
// di-fuzz.
func githubUsernameValid(username string) bool {
	return username != "" && !strings.ContainsAny(username, " \t/@?#%")
}

// fetchGithubProfile mengambil user + orgs + repo terbaru.
func fetchGithubProfile(ctx context.Context, client *http.Client, username string) githubProfileResult {
	res := githubProfileResult{Username: username}
	if !githubUsernameValid(username) {
		res.State = "error"
		res.Detail = "username tidak valid"
		return res
	}

	var user githubUser
	code, err := githubGetJSON(ctx, client, "/users/"+username, &user)
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	switch {
	case code == http.StatusNotFound:
		res.State = "not_found"
		return res
	case code == http.StatusForbidden || code == http.StatusTooManyRequests:
		res.State = "error"
		res.RateLimits = true
		res.Detail = fmt.Sprintf("HTTP %d — rate limit API GitHub tercapai, coba lagi nanti", code)
		return res
	case code != http.StatusOK:
		res.State = "error"
		res.Detail = fmt.Sprintf("HTTP %d dari API GitHub", code)
		return res
	}
	res.User = &user

	var orgs []githubOrg
	if _, err := githubGetJSON(ctx, client, "/users/"+username+"/orgs", &orgs); err == nil {
		for _, o := range orgs {
			res.Orgs = append(res.Orgs, o.Login)
		}
		sort.Strings(res.Orgs)
	}

	var repos []githubRepo
	if _, err := githubGetJSON(ctx, client, "/users/"+username+"/repos?sort=pushed&per_page=10", &repos); err == nil {
		for _, r := range repos {
			if r.Fork {
				continue
			}
			res.Repos = append(res.Repos, r)
		}
		sort.Slice(res.Repos, func(i, j int) bool { return res.Repos[i].PushedAt > res.Repos[j].PushedAt })
	}

	res.State = "profile"
	return res
}

// githubGetJSON melakukan GET dan decode JSON; mengembalikan status code.
func githubGetJSON(ctx context.Context, client *http.Client, path string, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, githubAPIBase+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "Agent1337-github_profile/1.0")
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, githubReadCap))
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

func writeGithubArtifact(workdir string, results []githubProfileResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/github_profiles.json", append(b, '\n'), 0o644)
}
