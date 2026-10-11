package tools

// dockerhub_profile — OSINT profil akun Docker Hub lewat API publik
// (tanpa autentikasi): identitas, lokasi/perusahaan, dan repository
// publik dengan bintang/pull. READ-ONLY.
//
// User tidak ada → HTTP 404 {"message":"User not found"} (terverifikasi)
// → not_found. API tidak menyediakan html_url di daftar repo (dibentuk
// dari namespace+name) dan ordering=star_count DITOLAK (HTTP 400) —
// pengurutan bintang dilakukan di klien. Rate limit 180 (header
// x-ratelimit-*). Base URL adalah var supaya test bisa memakai server
// in-process.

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

// dockerhubAPIBase URL dasar API Docker Hub; test mengganti var ini.
var dockerhubAPIBase = "https://hub.docker.com"

// dockerhubReadCap batas byte per respons API.
const dockerhubReadCap = 1 << 20

// DockerhubProfile mengembalikan definisi tool `dockerhub_profile`.
func DockerhubProfile() *registry.Tool {
	return &registry.Tool{
		Name:        "dockerhub_profile",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1593.003",
		MitreName:   "Search Open Websites/Domains: Code Repositories",
		MaxTargets:  16,
		ChainStates: []string{"repo"},
		Description: "Profile public Docker Hub accounts via the unauthenticated API: full name, location, company, join date, and up to 10 public repositories sorted by stars (pull counts included). Repositories are emitted as chainable rows. Read-only; subject to Docker Hub's anonymous rate limit (180).",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "Docker Hub usernames to profile; may reference a previous task with task:<task_id>"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000), Min: i64(1000), Max: i64(30000),
				Description: "Per-request timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(2), Min: i64(1), Max: i64(4),
				Description: "Parallel usernames"},
		},
		Run: runDockerhubProfile,
	}
}

type dockerhubUser struct {
	ID           string `json:"id"`
	Username     string `json:"username"`
	FullName     string `json:"full_name"`
	Location     string `json:"location"`
	Company      string `json:"company"`
	ProfileURL   string `json:"profile_url"`
	DateJoined   string `json:"date_joined"`
	GravatarURL  string `json:"gravatar_url"`
	GravatarMail string `json:"gravatar_email"`
	Type         string `json:"type"`
}

type dockerhubRepo struct {
	Name        string `json:"name"`
	Namespace   string `json:"namespace"`
	Description string `json:"description"`
	StarCount   int64  `json:"star_count"`
	PullCount   int64  `json:"pull_count"`
	LastUpdated string `json:"last_updated"`
}

type dockerhubResult struct {
	Username   string          `json:"username"`
	User       *dockerhubUser  `json:"user,omitempty"`
	Repos      []dockerhubRepo `json:"repos,omitempty"`
	State      string          `json:"state"` // profile | not_found | error
	Detail     string          `json:"detail,omitempty"`
	RateLimits bool            `json:"rate_limited,omitempty"`
}

func runDockerhubProfile(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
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
	results := make([]dockerhubResult, 0, len(targets))
	done := int64(0)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, raw := range targets {
		u := strings.TrimSpace(raw)
		g.Go(func() error {
			res := fetchDockerhubProfile(gctx, client, u)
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
	repoCount := int64(0)
	for _, res := range results {
		counts[res.State]++
		if res.RateLimits {
			counts["rate_limited"]++
		}
		switch res.State {
		case "profile":
			u := res.User
			detail := fmt.Sprintf("%d repo publik", len(res.Repos))
			if u.FullName != "" {
				detail = u.FullName + " — " + detail
			}
			if u.Location != "" {
				detail += " loc=" + truncateFor(u.Location, 30)
			}
			if u.Company != "" {
				detail += " company=" + truncateFor(u.Company, 40)
			}
			ev.Row(registry.Row{Target: res.Username, State: "profile",
				Detail: sanitizeDetail(detail), Extra: marshalAny(res)})
			for _, repo := range res.Repos {
				repoCount++
				ev.Row(registry.Row{Target: "https://hub.docker.com/r/" + repo.Namespace + "/" + repo.Name, State: "repo",
					Detail: sanitizeDetail(fmt.Sprintf("★%d pulls=%d — %s", repo.StarCount, repo.PullCount, truncateFor(repo.LastUpdated, 10))),
					Extra:  marshalAny(repo)})
			}
		case "not_found":
			ev.Row(registry.Row{Target: res.Username, State: "not_found", Detail: "akun Docker Hub tidak ada"})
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

	if err := writeDockerhubArtifact(in.Workdir, results); err != nil {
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
			s := res.Username + " repos=" + itoa(len(res.Repos))
			if u.FullName != "" {
				s += " name=" + truncateFor(u.FullName, 40)
			}
			if u.DateJoined != "" {
				s += " since=" + truncateFor(u.DateJoined, 10)
			}
			samples = append(samples, s)
		case "error":
			samples = append(samples, res.Username+" error: "+truncateFor(res.Detail, 80))
		default:
			samples = append(samples, res.Username+" tidak ditemukan")
		}
	}
	ev.Log("info", fmt.Sprintf("dockerhub profile finished: %d profiles, %d repos, %d errors",
		counts["profile"], repoCount, counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "dockerhub_profile",
			Counters: map[string]int64{
				"usernames": int64(len(targets)), "profiles": counts["profile"],
				"not_found": counts["not_found"], "repos": repoCount,
				"errors": counts["error"], "rate_limited": counts["rate_limited"],
			},
			Samples: samples,
			Notes: []string{
				"read-only: API publik Docker Hub tanpa autentikasi (rate limit 180 per IP)",
				"email gravatar hanya muncul bila user mempublikasikannya",
				"repo = 10 teratas setelah diurutkan bintang di klien (API menolak ordering=star_count)",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "dockerhub_profiles.json", Kind: "json"}},
	}, nil
}

// dockerhubUsernameValid memvalidasi bentuk username Docker Hub
// (defensif: menolak karakter yang bisa menyusup ke path URL). Murni
// supaya bisa di-fuzz.
func dockerhubUsernameValid(username string) bool {
	return username != "" && len(username) <= 255 && !strings.ContainsAny(username, " \t/@?#%&")
}

// fetchDockerhubProfile mengambil user + repository (urut bintang desc).
func fetchDockerhubProfile(ctx context.Context, client *http.Client, username string) dockerhubResult {
	res := dockerhubResult{Username: username}
	if !dockerhubUsernameValid(username) {
		res.State = "error"
		res.Detail = "username tidak valid"
		return res
	}

	var user dockerhubUser
	code, err := dockerhubGetJSON(ctx, client, "/v2/users/"+url.PathEscape(username)+"/", &user)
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
		res.Detail = "HTTP 429 — rate limit API Docker Hub"
		return res
	case code != http.StatusOK:
		res.State = "error"
		res.Detail = fmt.Sprintf("HTTP %d dari API Docker Hub", code)
		return res
	}
	res.User = &user

	var page struct {
		Results []dockerhubRepo `json:"results"`
	}
	if _, err := dockerhubGetJSON(ctx, client,
		"/v2/repositories/"+url.PathEscape(username)+"/?page_size=10", &page); err == nil {
		repos := page.Results
		if len(repos) > 10 {
			repos = repos[:10]
		}
		sort.Slice(repos, func(i, j int) bool {
			if repos[i].StarCount != repos[j].StarCount {
				return repos[i].StarCount > repos[j].StarCount
			}
			return repos[i].Name < repos[j].Name
		})
		res.Repos = repos
	}

	res.State = "profile"
	return res
}

// dockerhubGetJSON melakukan GET dan decode JSON; mengembalikan status code.
func dockerhubGetJSON(ctx context.Context, client *http.Client, path string, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dockerhubAPIBase+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "Agent1337-dockerhub_profile/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, dockerhubReadCap))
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

func writeDockerhubArtifact(workdir string, results []dockerhubResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/dockerhub_profiles.json", append(b, '\n'), 0o644)
}
