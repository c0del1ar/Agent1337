package tools

// gitlab_profile — OSINT profil akun GitLab lewat REST API publik
// (tanpa autentikasi): identitas, status akun, dan project publik
// terbaru. READ-ONLY.
//
// /users?username=X cocok PERSIS (bukan prefix); tidak ada → [] dengan
// HTTP 200 (terverifikasi) — diperlakukan not_found. Rate limit anonim
// 500/jam per IP (header ratelimit-*) → 429 dilaporkan per target.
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

// gitlabAPIBase URL dasar API GitLab; test mengganti var ini.
var gitlabAPIBase = "https://gitlab.com"

// gitlabReadCap batas byte per respons API.
const gitlabReadCap = 1 << 20

// GitlabProfile mengembalikan definisi tool `gitlab_profile`.
func GitlabProfile() *registry.Tool {
	return &registry.Tool{
		Name:        "gitlab_profile",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1593.003",
		MitreName:   "Search Open Websites/Domains: Code Repositories",
		MaxTargets:  16,
		ChainStates: []string{"project"},
		Description: "Profile public GitLab accounts via the unauthenticated REST API: name, state, public email (when published), and up to 10 recent public projects with stars/forks/visibility. Projects are emitted as chainable rows. Read-only; subject to GitLab's anonymous rate limit (500/hour).",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "GitLab usernames to profile; may reference a previous task with task:<task_id>"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000), Min: i64(1000), Max: i64(30000),
				Description: "Per-request timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(2), Min: i64(1), Max: i64(4),
				Description: "Parallel usernames"},
		},
		Run: runGitlabProfile,
	}
}

type gitlabUser struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	Name        string `json:"name"`
	State       string `json:"state"`
	Locked      bool   `json:"locked"`
	PublicEmail string `json:"public_email"`
	WebURL      string `json:"web_url"`
}

type gitlabProject struct {
	Name              string   `json:"name"`
	PathWithNamespace string   `json:"path_with_namespace"`
	Description       string   `json:"description"`
	Visibility        string   `json:"visibility"`
	StarCount         int64    `json:"star_count"`
	ForksCount        int64    `json:"forks_count"`
	LastActivityAt    string   `json:"last_activity_at"`
	WebURL            string   `json:"web_url"`
	DefaultBranch     string   `json:"default_branch"`
	Topics            []string `json:"topics"`
}

type gitlabProfileResult struct {
	Username   string          `json:"username"`
	User       *gitlabUser     `json:"user,omitempty"`
	Projects   []gitlabProject `json:"projects,omitempty"`
	State      string          `json:"state"` // profile | not_found | error
	Detail     string          `json:"detail,omitempty"`
	RateLimits bool            `json:"rate_limited,omitempty"`
}

func runGitlabProfile(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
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
	results := make([]gitlabProfileResult, 0, len(targets))
	done := int64(0)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, raw := range targets {
		u := strings.TrimSpace(raw)
		g.Go(func() error {
			res := fetchGitlabProfile(gctx, client, u)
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
	projectCount := int64(0)
	for _, res := range results {
		counts[res.State]++
		if res.RateLimits {
			counts["rate_limited"]++
		}
		switch res.State {
		case "profile":
			u := res.User
			detail := fmt.Sprintf("%d project publik", len(res.Projects))
			if u.Name != "" {
				detail = u.Name + " — " + detail
			}
			if u.State != "" && u.State != "active" {
				detail += " state=" + u.State
			}
			if u.Locked {
				detail += " locked"
			}
			if u.PublicEmail != "" {
				detail += " email=" + truncateFor(u.PublicEmail, 40)
			}
			ev.Row(registry.Row{Target: res.Username, State: "profile",
				Detail: sanitizeDetail(detail), Extra: marshalAny(res)})
			for _, p := range res.Projects {
				projectCount++
				ev.Row(registry.Row{Target: p.WebURL, State: "project",
					Detail: sanitizeDetail(fmt.Sprintf("%s ★%d forks=%d %s — %s",
						p.PathWithNamespace, p.StarCount, p.ForksCount, p.Visibility, truncateFor(p.LastActivityAt, 10))),
					Extra: marshalAny(p)})
			}
		case "not_found":
			ev.Row(registry.Row{Target: res.Username, State: "not_found", Detail: "akun GitLab tidak ada"})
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
		{"projects", projectCount},
		{"errors", counts["error"]},
		{"rate_limited", counts["rate_limited"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writeGitlabArtifact(in.Workdir, results); err != nil {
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
			s := res.Username + " projects=" + itoa(len(res.Projects))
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
	ev.Log("info", fmt.Sprintf("gitlab profile finished: %d profiles, %d projects, %d errors",
		counts["profile"], projectCount, counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "gitlab_profile",
			Counters: map[string]int64{
				"usernames": int64(len(targets)), "profiles": counts["profile"],
				"not_found": counts["not_found"], "projects": projectCount,
				"errors": counts["error"], "rate_limited": counts["rate_limited"],
			},
			Samples: samples,
			Notes: []string{
				"read-only: API publik GitLab tanpa autentikasi (rate limit 500/jam per IP)",
				"pencarian username cocok persis; email publik hanya bila dipublikasikan user",
				"project = 10 terbaru berdasarkan aktivitas; detail lengkap ada di artifact",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "gitlab_profiles.json", Kind: "json"}},
	}, nil
}

// gitlabUsernameValid memvalidasi bentuk username GitLab (defensif:
// menolak karakter yang bisa menyusup ke query URL). Murni supaya bisa
// di-fuzz.
func gitlabUsernameValid(username string) bool {
	return username != "" && len(username) <= 255 && !strings.ContainsAny(username, " \t/@?#%&")
}

// fetchGitlabProfile mengambil user (cocok persis) + project publik.
func fetchGitlabProfile(ctx context.Context, client *http.Client, username string) gitlabProfileResult {
	res := gitlabProfileResult{Username: username}
	if !gitlabUsernameValid(username) {
		res.State = "error"
		res.Detail = "username tidak valid"
		return res
	}

	var users []gitlabUser
	code, err := gitlabGetJSON(ctx, client, "/api/v4/users?username="+url.QueryEscape(username), &users)
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	switch {
	case code == http.StatusForbidden || code == http.StatusTooManyRequests:
		res.State = "error"
		res.RateLimits = true
		res.Detail = fmt.Sprintf("HTTP %d — rate limit API GitLab tercapai, coba lagi nanti", code)
		return res
	case code != http.StatusOK:
		res.State = "error"
		res.Detail = fmt.Sprintf("HTTP %d dari API GitLab", code)
		return res
	}
	// Cocok persis; API bisa mengembalikan lebih dari satu bila ada
	// variasi case — pilih yang sama persis (case-insensitive).
	var user *gitlabUser
	for i := range users {
		if strings.EqualFold(users[i].Username, username) {
			user = &users[i]
			break
		}
	}
	if user == nil {
		res.State = "not_found"
		return res
	}
	res.User = user

	var projects []gitlabProject
	if _, err := gitlabGetJSON(ctx, client,
		"/api/v4/users/"+itoa(int(user.ID))+"/projects?per_page=10&order_by=last_activity_at&sort=desc", &projects); err == nil {
		if len(projects) > 10 {
			projects = projects[:10]
		}
		res.Projects = projects
	}

	res.State = "profile"
	return res
}

// gitlabGetJSON melakukan GET dan decode JSON; mengembalikan status code.
func gitlabGetJSON(ctx context.Context, client *http.Client, path string, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, gitlabAPIBase+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "Agent1337-gitlab_profile/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, gitlabReadCap))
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

func writeGitlabArtifact(workdir string, results []gitlabProfileResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/gitlab_profiles.json", append(b, '\n'), 0o644)
}
