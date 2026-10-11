package tools

// hackernews_profile — OSINT profil akun Hacker News lewat API Algolia
// publik (tanpa autentikasi): karma, about, dan aktivitas terbaru
// (story + komentar). READ-ONLY.
//
// Endpoint Firebase /v0/user/<u>.json DITOLAK sebagai sumber: responsnya
// 114-642 KB karena menyertakan seluruh submitted[] — Algolia /users/<u>
// hanya ~54 B. Quirk Algolia (terverifikasi): user tidak ada dibalas
// HTTP 500 HTML, bukan 404 — makanya kandidat 500 dikonfirmasi lewat
// endpoint pencarian (tags=story,author_X / comment,author_X): 200
// dengan 0 hit berarti not_found, ada hit berarti profil terdegradasi
// (karma/about tidak tersedia). Base URL adalah var supaya test bisa
// memakai server in-process.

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

// hackernewsAPIBase URL dasar API Algolia HN; test mengganti var ini.
var hackernewsAPIBase = "https://hn.algolia.com"

// hackernewsReadCap batas byte per respons API (5 hit ≈ 10-12 KB).
const hackernewsReadCap = 2 << 20

// hackernewsItemBase URL item HN untuk baris story/comment.
const hackernewsItemBase = "https://news.ycombinator.com/item?id="

// HackernewsProfile mengembalikan definisi tool `hackernews_profile`.
func HackernewsProfile() *registry.Tool {
	return &registry.Tool{
		Name:        "hackernews_profile",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1593.001",
		MitreName:   "Search Open Websites/Domains: Social Media",
		MaxTargets:  16,
		ChainStates: []string{"story", "comment"},
		Description: "Profile public Hacker News accounts via the public Algolia API: karma, about text, and up to 5 recent stories + 5 recent comments with dates. Story/comment rows are chainable via their HN item URLs. Read-only; the username is sent to hn.algolia.com.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "Hacker News usernames to profile; may reference a previous task with task:<task_id>"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000), Min: i64(1000), Max: i64(30000),
				Description: "Per-request timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(2), Min: i64(1), Max: i64(4),
				Description: "Parallel usernames"},
		},
		Run: runHackernewsProfile,
	}
}

type hackernewsUser struct {
	Username string `json:"username"`
	About    string `json:"about"`
	Karma    int64  `json:"karma"`
}

type hackernewsHit struct {
	ObjectID    string `json:"objectID"`
	Title       string `json:"title"`
	StoryTitle  string `json:"story_title"`
	URL         string `json:"url"`
	CreatedAt   string `json:"created_at"`
	Points      *int64 `json:"points"`
	NumComments *int64 `json:"num_comments"`
}

type hackernewsResult struct {
	Username   string          `json:"username"`
	User       *hackernewsUser `json:"user,omitempty"`
	Stories    []hackernewsHit `json:"stories,omitempty"`
	Comments   []hackernewsHit `json:"comments,omitempty"`
	State      string          `json:"state"` // profile | not_found | error
	Detail     string          `json:"detail,omitempty"`
	RateLimits bool            `json:"rate_limited,omitempty"`
}

func runHackernewsProfile(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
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
	results := make([]hackernewsResult, 0, len(targets))
	done := int64(0)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, raw := range targets {
		u := strings.TrimSpace(raw)
		g.Go(func() error {
			res := fetchHackernewsProfile(gctx, client, u)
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
	storyCount, commentCount := int64(0), int64(0)
	for _, res := range results {
		counts[res.State]++
		if res.RateLimits {
			counts["rate_limited"]++
		}
		switch res.State {
		case "profile":
			detail := fmt.Sprintf("karma=%d — %d story, %d komentar", res.User.Karma, len(res.Stories), len(res.Comments))
			if about := htmlToText(res.User.About, 120); about != "" {
				detail += " — " + about
			}
			if res.Detail != "" { // profil terdegradasi (500 quirk + ada aktivitas)
				detail = res.Detail + " — " + detail
			}
			ev.Row(registry.Row{Target: res.Username, State: "profile",
				Detail: sanitizeDetail(detail), Extra: marshalAny(res)})
			for _, s := range res.Stories {
				storyCount++
				sd := s.Title
				if sd == "" {
					sd = "(tanpa judul)"
				}
				if s.Points != nil {
					sd += fmt.Sprintf(" — %d poin", *s.Points)
				}
				if s.NumComments != nil {
					sd += fmt.Sprintf(" — %d komentar", *s.NumComments)
				}
				if s.CreatedAt != "" {
					sd += " — " + truncateFor(s.CreatedAt, 10)
				}
				ev.Row(registry.Row{Target: hackernewsItemBase + s.ObjectID, State: "story",
					Detail: sanitizeDetail(sd), Extra: marshalAny(s)})
			}
			for _, c := range res.Comments {
				commentCount++
				cd := "komentar"
				if c.StoryTitle != "" {
					cd = "pada " + truncateFor(c.StoryTitle, 80)
				}
				if c.CreatedAt != "" {
					cd += " — " + truncateFor(c.CreatedAt, 10)
				}
				ev.Row(registry.Row{Target: hackernewsItemBase + c.ObjectID, State: "comment",
					Detail: sanitizeDetail(cd), Extra: marshalAny(c)})
			}
		case "not_found":
			ev.Row(registry.Row{Target: res.Username, State: "not_found", Detail: "akun Hacker News tidak ada"})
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
		{"stories", storyCount},
		{"comments", commentCount},
		{"errors", counts["error"]},
		{"rate_limited", counts["rate_limited"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writeHackernewsArtifact(in.Workdir, results); err != nil {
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
			s := res.Username + " karma=" + itoa(int(res.User.Karma)) +
				" stories=" + itoa(len(res.Stories)) + " comments=" + itoa(len(res.Comments))
			samples = append(samples, s)
		case "error":
			samples = append(samples, res.Username+" error: "+truncateFor(res.Detail, 80))
		default:
			samples = append(samples, res.Username+" tidak ditemukan")
		}
	}
	ev.Log("info", fmt.Sprintf("hackernews profile finished: %d profiles, %d stories, %d comments, %d errors",
		counts["profile"], storyCount, commentCount, counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "hackernews_profile",
			Counters: map[string]int64{
				"usernames": int64(len(targets)), "profiles": counts["profile"],
				"not_found": counts["not_found"], "stories": storyCount,
				"comments": commentCount, "errors": counts["error"],
				"rate_limited": counts["rate_limited"],
			},
			Samples: samples,
			Notes: []string{
				"read-only: API Algolia HN tanpa autentikasi; username dikirim ke hn.algolia.com (pihak ketiga)",
				"quirk Algolia: user tidak ada dibalas HTTP 500 — dikonfirmasi lewat endpoint pencarian (200 + 0 hit = not_found)",
				"about berisi HTML — dibersihkan ke teks polos; aktivitas = 5 story + 5 komentar terbaru",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "hackernews_profiles.json", Kind: "json"}},
	}, nil
}

// hackernewsUsernameValid memvalidasi bentuk username HN (defensif:
// menolak karakter yang bisa menyusup ke path/query URL). Murni supaya
// bisa di-fuzz.
func hackernewsUsernameValid(username string) bool {
	return username != "" && len(username) <= 255 && !strings.ContainsAny(username, " \t/@?#%&,")
}

// fetchHackernewsProfile mengambil profil + aktivitas terbaru.
func fetchHackernewsProfile(ctx context.Context, client *http.Client, username string) hackernewsResult {
	res := hackernewsResult{Username: username}
	if !hackernewsUsernameValid(username) {
		res.State = "error"
		res.Detail = "username tidak valid"
		return res
	}

	// 1) Profil.
	var user hackernewsUser
	code, err := hackernewsGetJSON(ctx, client, "/api/v1/users/"+url.PathEscape(username), &user)
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	switch {
	case code == http.StatusOK && user.Username != "":
		res.User = &user
	case code == http.StatusOK:
		// Body 200 tapi bukan user (bentuk tak terduga) — perlakukan
		// seperti kandidat tidak ada, konfirmasi via aktivitas.
		code = http.StatusNotFound
		fallthrough
	case code == http.StatusNotFound || code == http.StatusInternalServerError:
		// Quirk: user tidak ada → 500. Konfirmasi lewat pencarian:
		// 200 + 0 hit di KEDUA query = not_found; ada hit = profil
		// terdegradasi (karma/about tidak tersedia).
		stories, comments, searchErr := hackernewsActivity(ctx, client, username)
		if searchErr != nil {
			res.State = "error"
			res.Detail = "profil tidak tersedia (HTTP " + itoa(code) + ") dan pencarian aktivitas gagal: " + sanitizeDetail(searchErr.Error())
			return res
		}
		if len(stories) == 0 && len(comments) == 0 {
			res.State = "not_found"
			return res
		}
		res.Stories = stories
		res.Comments = comments
		res.User = &hackernewsUser{Username: username}
		res.Detail = "profil tidak tersedia (HTTP " + itoa(code) + "); data dari aktivitas terbaru"
		res.State = "profile"
		return res
	case code == http.StatusTooManyRequests:
		res.State = "error"
		res.RateLimits = true
		res.Detail = "HTTP 429 — rate limit API Algolia"
		return res
	default:
		res.State = "error"
		res.Detail = fmt.Sprintf("HTTP %d dari API Algolia", code)
		return res
	}

	// 2) Aktivitas (opsional — kegagalan tidak membatalkan profil).
	stories, comments, _ := hackernewsActivity(ctx, client, username)
	res.Stories = stories
	res.Comments = comments

	res.State = "profile"
	return res
}

// hackernewsActivity mengambil 5 story + 5 komentar terbaru; kegagalan
// salah satu query tidak membatalkan yang lain (mengembalikan error
// hanya bila KEDUANYA gagal).
func hackernewsActivity(ctx context.Context, client *http.Client, username string) ([]hackernewsHit, []hackernewsHit, error) {
	var stories, comments []hackernewsHit
	// search_by_date untuk keduanya: aktivitas TERBARU, bukan skor.
	storyErr := hackernewsSearch(ctx, client, "search_by_date", "story", username, &stories)
	commentErr := hackernewsSearch(ctx, client, "search_by_date", "comment", username, &comments)
	if storyErr != nil && commentErr != nil {
		return nil, nil, storyErr
	}
	return stories, comments, nil
}

// hackernewsSearch menjalankan satu query Algolia per tipe.
func hackernewsSearch(ctx context.Context, client *http.Client, endpoint, tag, username string, out *[]hackernewsHit) error {
	var doc struct {
		Hits []hackernewsHit `json:"hits"`
	}
	path := "/api/v1/" + endpoint + "?tags=" + tag + ",author_" + url.QueryEscape(username) + "&hitsPerPage=5"
	code, err := hackernewsGetJSON(ctx, client, path, &doc)
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("HTTP %d", code)
	}
	if len(doc.Hits) > 5 {
		doc.Hits = doc.Hits[:5]
	}
	*out = doc.Hits
	return nil
}

// hackernewsGetJSON melakukan GET dan decode JSON; mengembalikan status code.
func hackernewsGetJSON(ctx context.Context, client *http.Client, path string, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, hackernewsAPIBase+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "Agent1337-hackernews_profile/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, hackernewsReadCap))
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

func writeHackernewsArtifact(workdir string, results []hackernewsResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/hackernews_profiles.json", append(b, '\n'), 0o644)
}
