package tools

// username_profile — OSINT profiling akun: cek keberadaan sebuah username
// di platform publik (pola "Sherlock"). READ-ONLY: hanya GET halaman
// publik; tidak ada login, tidak ada perubahan, tidak ada data privat.
//
// Platform dipilih yang memberi sinyal status/marker yang jelas (404 atau
// teks "tidak ada user"). Halaman yang selalu membalas 200 (SPA) sengaja
// tidak dipakai — hasilnya tidak bisa dipercaya.

import (
	"context"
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

// usernameBodyCap batas byte body yang dibaca per halaman.
const usernameBodyCap = 64 << 10

// usernamePlatform satu platform pemeriksaan username.
type usernamePlatform struct {
	Name        string
	URLTemplate string // printf dengan %s = username
	// NotFoundMarkers: frasa di body yang berarti "tidak ada" meski
	// status HTTP 200 (mis. Hacker News).
	NotFoundMarkers []string
}

// usernamePlatformsCommon platform paling andal (status 404 jelas).
var usernamePlatformsCommon = []usernamePlatform{
	{Name: "github", URLTemplate: "https://github.com/%s"},
	{Name: "gitlab", URLTemplate: "https://gitlab.com/%s"},
	{Name: "codeberg", URLTemplate: "https://codeberg.org/%s"},
	{Name: "bitbucket", URLTemplate: "https://bitbucket.org/%s/"},
	{Name: "devto", URLTemplate: "https://dev.to/%s"},
	{Name: "keybase", URLTemplate: "https://keybase.io/%s"},
	{Name: "hackernews", URLTemplate: "https://news.ycombinator.com/user?id=%s",
		NotFoundMarkers: []string{"No such user."}},
	{Name: "reddit", URLTemplate: "https://www.reddit.com/user/%s/about.json"},
}

// usernamePlatformsAll = common + platform tambahan yang kadang
// membatasi akses anonim (bisa muncul sebagai error, bukan hasil).
var usernamePlatformsAll = append(append([]usernamePlatform{}, usernamePlatformsCommon...),
	usernamePlatform{Name: "medium", URLTemplate: "https://medium.com/@%s"},
	usernamePlatform{Name: "mastodon", URLTemplate: "https://mastodon.social/@%s"},
	usernamePlatform{Name: "npm", URLTemplate: "https://www.npmjs.com/~%s"},
	usernamePlatform{Name: "pypi", URLTemplate: "https://pypi.org/user/%s/"},
)

// UsernameProfile mengembalikan definisi tool `username_profile`.
func UsernameProfile() *registry.Tool {
	return &registry.Tool{
		Name:        "username_profile",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1593",
		MitreName:   "Search Open Websites/Domains",
		MaxTargets:  8,
		ChainStates: []string{"account"},
		Description: "Profile a username across public platforms (GitHub, GitLab, Codeberg, Bitbucket, dev.to, Keybase, Hacker News, Reddit, …): reports which public accounts exist and their URLs. Read-only page checks; the username is sent to each queried platform.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "Usernames to check (letters/digits/._- only); may reference a previous task with task:<task_id>"},
			{Name: "platforms", Type: registry.ParamEnum, Enum: []string{"common", "all"}, Default: "common",
				Description: "Platform set: common (8 reliable) or all (+Medium, Mastodon, npm, PyPI)"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(8000), Min: i64(1000), Max: i64(20000),
				Description: "Per-request timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(4), Min: i64(1), Max: i64(8),
				Description: "Parallel usernames"},
		},
		Run: runUsernameProfile,
	}
}

type usernameAccount struct {
	Platform string `json:"platform"`
	URL      string `json:"url"`
	Status   int    `json:"status"`
}

type usernameResult struct {
	Username string            `json:"username"`
	Checks   int               `json:"checks"`
	Found    []usernameAccount `json:"found,omitempty"`
	Errors   []string          `json:"errors,omitempty"`
	State    string            `json:"state"` // account | none | error
}

func runUsernameProfile(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, _ := in.Params["targets"].([]string)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	set := strParam(in.Params, "platforms", "common")
	platforms := usernamePlatformsCommon
	if set == "all" {
		platforms = usernamePlatformsAll
	}
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 8000)) * time.Millisecond
	conc := int(intParam(in.Params, "concurrency", 4))

	client := &http.Client{Timeout: timeout}

	total := int64(len(targets))
	ev.Progress(0, total)

	var mu sync.Mutex
	results := make([]usernameResult, 0, len(targets))
	done := int64(0)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, raw := range targets {
		u := strings.TrimSpace(raw)
		g.Go(func() error {
			res := checkUsername(gctx, client, u, platforms)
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

	// Emisi deterministik: username terurut, akun terurut per platform.
	sort.Slice(results, func(i, j int) bool { return results[i].Username < results[j].Username })
	counts := map[string]int64{}
	checks := int64(0)
	for _, res := range results {
		checks += int64(res.Checks)
		counts[res.State]++
		for _, acc := range res.Found {
			ev.Row(registry.Row{
				Target: acc.URL, State: "account",
				Detail: acc.Platform + ": profil publik ditemukan",
				Extra:  marshalAny(acc),
			})
		}
		switch res.State {
		case "none":
			ev.Row(registry.Row{Target: res.Username, State: "none",
				Detail: fmt.Sprintf("tidak ditemukan di %d platform yang dicek", res.Checks)})
		case "error":
			ev.Row(registry.Row{Target: res.Username, State: "error",
				Detail: sanitizeDetail(strings.Join(res.Errors, "; "))})
		}
	}
	for _, c := range []struct {
		key string
		n   int64
	}{
		{"usernames", int64(len(targets))},
		{"checks", checks},
		{"found", counts["account"]},
		{"none", counts["none"]},
		{"errors", counts["error"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	refs, artErr := writeUsernameArtifacts(in.Workdir, results)
	if artErr != nil {
		ev.Log("error", "failed writing artifacts: "+artErr.Error())
		return registry.Output{}, artErr
	}

	samples := make([]string, 0, 20)
	for _, res := range results {
		if len(samples) >= 20 {
			break
		}
		switch res.State {
		case "account":
			names := make([]string, 0, len(res.Found))
			for _, acc := range res.Found {
				names = append(names, acc.Platform)
			}
			samples = append(samples, fmt.Sprintf("%s → %s (%d akun)", res.Username, strings.Join(names, ", "), len(res.Found)))
		case "error":
			samples = append(samples, res.Username+" error: "+truncateFor(strings.Join(res.Errors, "; "), 80))
		default:
			samples = append(samples, res.Username+" tidak ditemukan")
		}
	}
	ev.Log("info", fmt.Sprintf("username profile finished: %d found, %d none, %d error",
		counts["account"], counts["none"], counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "username_profile",
			Counters: map[string]int64{
				"usernames": int64(len(targets)), "checks": checks,
				"found": counts["account"], "none": counts["none"], "errors": counts["error"],
			},
			Samples: samples,
			Notes: []string{
				"read-only: hanya GET halaman publik; username dikirim ke tiap platform yang dicek (pihak ketiga)",
				"found = halaman publik merespons ada; akun bisa milik orang lain dengan nama sama — verifikasi manual",
				"halaman yang selalu membalas 200 (SPA) tidak dipakai; error bisa berarti rate limit/anti-bot",
			},
		},
		Artifacts: refs,
	}, nil
}

// checkUsername menjalankan semua platform untuk satu username.
func checkUsername(ctx context.Context, client *http.Client, username string, platforms []usernamePlatform) usernameResult {
	res := usernameResult{Username: username}
	if username == "" {
		res.State = "error"
		res.Errors = append(res.Errors, "username kosong")
		return res
	}
	for _, p := range platforms {
		if err := ctx.Err(); err != nil {
			break
		}
		state, detail := checkUsernamePlatform(ctx, client, username, p)
		res.Checks++
		switch state {
		case "found":
			res.Found = append(res.Found, usernameAccount{Platform: p.Name, URL: usernamePlatformURL(username, p), Status: 200})
		case "error":
			res.Errors = append(res.Errors, p.Name+": "+detail)
		}
	}
	sort.Slice(res.Found, func(i, j int) bool { return res.Found[i].Platform < res.Found[j].Platform })
	sort.Strings(res.Errors)
	switch {
	case len(res.Found) > 0:
		res.State = "account"
	case len(res.Errors) > 0 && len(res.Errors) == res.Checks:
		res.State = "error"
	default:
		res.State = "none"
	}
	return res
}

// usernamePlatformURL membentuk URL profil final untuk satu platform.
func usernamePlatformURL(username string, p usernamePlatform) string {
	return fmt.Sprintf(p.URLTemplate, url.PathEscape(username))
}

// checkUsernamePlatform menjalankan satu pemeriksaan → found|not_found|error.
func checkUsernamePlatform(ctx context.Context, client *http.Client, username string, p usernamePlatform) (string, string) {
	u := usernamePlatformURL(username, p)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "error", sanitizeDetail(err.Error())
	}
	req.Header.Set("User-Agent", "Agent1337-username_profile/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return "error", sanitizeDetail(err.Error())
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, usernameBodyCap))
	state := classifyUsernameResponse(resp.StatusCode, body, p.NotFoundMarkers)
	if state == "error" {
		return state, fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
	return state, ""
}

// classifyUsernameResponse menentukan hasil dari status + body satu
// respons: found | not_found | error. Murni supaya bisa di-fuzz.
func classifyUsernameResponse(status int, body []byte, markers []string) string {
	switch {
	case status == http.StatusOK:
		lower := strings.ToLower(string(body))
		for _, m := range markers {
			if strings.Contains(lower, strings.ToLower(m)) {
				return "not_found"
			}
		}
		return "found"
	case status == http.StatusNotFound || status == http.StatusGone:
		return "not_found"
	default:
		return "error"
	}
}

func writeUsernameArtifacts(workdir string, results []usernameResult) ([]registry.ArtifactRef, error) {
	var txt strings.Builder
	for _, res := range results {
		fmt.Fprintf(&txt, "== %s [%s] (%d platform dicek)\n", res.Username, res.State, res.Checks)
		for _, acc := range res.Found {
			fmt.Fprintf(&txt, "  %-12s %s\n", acc.Platform, acc.URL)
		}
		for _, e := range res.Errors {
			fmt.Fprintf(&txt, "  error: %s\n", e)
		}
	}
	txtPath := workdir + "/username-profiles.txt"
	if err := os.WriteFile(txtPath, []byte(txt.String()), 0o644); err != nil {
		return nil, err
	}
	jsonlPath := workdir + "/username-profiles.jsonl"
	if err := writeJSONL(jsonlPath, results); err != nil {
		return nil, err
	}
	infoTxt, _ := os.Stat(txtPath)
	infoJSON, _ := os.Stat(jsonlPath)
	return []registry.ArtifactRef{
		{Name: "username-profiles.txt", Kind: "text", Entries: int64(len(results)), SizeBytes: fileSize(infoTxt)},
		{Name: "username-profiles.jsonl", Kind: "jsonl", Entries: int64(len(results)), SizeBytes: fileSize(infoJSON)},
	}, nil
}
