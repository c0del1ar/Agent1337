package tools

// telegram_lookup — OSINT akun Telegram lewat halaman preview publik
// t.me: kanal (nama + jumlah subscriber/member), bot (tombol Start Bot),
// dan keberadaan akun personal. READ-ONLY: hanya GET halaman publik.
//
// Temuan recon penting: t.me membalas HTTP 200 untuk SEMUA username valid
// (halaman "Contact"), termasuk yang tidak terdaftar — halaman akun
// personal tanpa foto byte-identik dengan halaman username kosong. Karena
// itu status akun personal yang ambigu dikonfirmasi ke fragment.com
// (marketplace resmi username Telegram, kelas tm-status-*): Available =
// belum dipakai, Taken/Sold = terdaftar. Bila keduanya tidak memberi
// sinyal, state "unknown" dilaporkan apa adanya — bukan tebakan.
//
// Status HTTP 302/404 dari t.me = username di luar ruang yang bisa
// didaftarkan (mis. panjang < 4) → not_found.

import (
	"bytes"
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

	"golang.org/x/net/html"
	"golang.org/x/sync/errgroup"

	"agent1337/internal/registry"
)

// telegramBase URL dasar preview t.me; test mengganti var ini.
var telegramBase = "https://t.me"

// telegramFragmentBase marketplace resmi username Telegram; test
// mengganti var ini.
var telegramFragmentBase = "https://fragment.com"

// telegramReadCap batas byte per respons halaman.
const telegramReadCap = 512 << 10

// TelegramLookup mengembalikan definisi tool `telegram_lookup`.
func TelegramLookup() *registry.Tool {
	return &registry.Tool{
		Name:        "telegram_lookup",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1593.001",
		MitreName:   "Search Open Websites/Domains: Social Media",
		MaxTargets:  32,
		ChainStates: []string{"channel", "account"},
		Description: "Look up public Telegram usernames via the t.me preview page: channels/groups with name and subscriber/member count, bots, and personal accounts. When t.me alone cannot tell a personal account from a free username (verified: pages are identical), Telegram's official fragment.com marketplace status is used (Available/Taken/Sold); otherwise the result is reported as unknown. Read-only; the username is sent to t.me and fragment.com.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamString, Required: true,
				Description: "Telegram usernames or t.me links, comma/newline separated (max 32); '@' and URL prefixes are stripped"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000), Min: i64(1000), Max: i64(30000),
				Description: "Per-request timeout in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(4), Min: i64(1), Max: i64(8),
				Description: "Parallel lookups"},
		},
		Run: runTelegramLookup,
	}
}

type telegramResult struct {
	Username    string `json:"username"`
	State       string `json:"state"` // channel | bot | account | available | unknown | not_found | invalid | error
	URL         string `json:"url,omitempty"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	Extra       string `json:"extra,omitempty"` // "N subscribers" / "N members"
	Count       int64  `json:"count,omitempty"`
	Detail      string `json:"detail,omitempty"`
}

func runTelegramLookup(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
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

	// Redirect TIDAK diikuti: t.me memakai 302 sebagai sinyal "tidak ada",
	// dan fragment.com 302 = tidak ada halaman status.
	client := &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	total := int64(len(targets))
	ev.Progress(0, total)

	var mu sync.Mutex
	results := make([]telegramResult, 0, len(targets))
	done := int64(0)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, raw := range targets {
		u := strings.TrimSpace(raw)
		g.Go(func() error {
			res := checkTelegram(gctx, client, u)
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
	for _, res := range results {
		counts[res.State]++
		detail := res.Detail
		if detail == "" {
			switch res.State {
			case "channel":
				detail = strings.TrimSpace(res.Name + " — " + res.Extra)
			case "bot":
				detail = strings.TrimSpace(res.Name)
				if detail == "" {
					detail = "bot Telegram"
				}
			case "account":
				detail = strings.TrimSpace(res.Name)
				if detail == "" {
					detail = "akun personal terdaftar"
				}
			}
		}
		// Baris chainable memakai URL profil; state tanpa URL memakai
		// username agar baris tetap terbaca.
		rowTarget := res.URL
		if rowTarget == "" {
			rowTarget = res.Username
		}
		ev.Row(registry.Row{Target: rowTarget, State: res.State, Detail: sanitizeDetail(detail), Extra: marshalAny(res)})
	}
	for _, c := range []struct {
		key string
		n   int64
	}{
		{"usernames", int64(len(targets))},
		{"channels", counts["channel"]},
		{"bots", counts["bot"]},
		{"accounts", counts["account"]},
		{"available", counts["available"]},
		{"unknown", counts["unknown"]},
		{"not_found", counts["not_found"]},
		{"invalid", counts["invalid"]},
		{"errors", counts["error"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writeTelegramArtifact(in.Workdir, results); err != nil {
		ev.Log("error", "failed writing artifact: "+err.Error())
		return registry.Output{}, err
	}

	samples := make([]string, 0, 20)
	for _, res := range results {
		if len(samples) >= 20 {
			break
		}
		switch res.State {
		case "channel":
			samples = append(samples, fmt.Sprintf("%s → kanal %q (%s)", res.Username, truncateFor(res.Name, 40), res.Extra))
		case "bot":
			samples = append(samples, fmt.Sprintf("%s → bot %q", res.Username, truncateFor(res.Name, 40)))
		case "account":
			samples = append(samples, res.Username+" → akun personal terdaftar")
		case "available":
			samples = append(samples, res.Username+" → belum dipakai (marketplace: Available)")
		case "error":
			samples = append(samples, res.Username+" error: "+truncateFor(res.Detail, 80))
		default:
			samples = append(samples, res.Username+" → "+res.State)
		}
	}
	ev.Log("info", fmt.Sprintf("telegram lookup finished: %d channel, %d bot, %d account, %d available, %d unknown, %d not_found, %d error",
		counts["channel"], counts["bot"], counts["account"], counts["available"], counts["unknown"], counts["not_found"], counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "telegram_lookup",
			Counters: map[string]int64{
				"usernames": int64(len(targets)), "channels": counts["channel"], "bots": counts["bot"],
				"accounts": counts["account"], "available": counts["available"], "unknown": counts["unknown"],
				"not_found": counts["not_found"], "invalid": counts["invalid"], "errors": counts["error"],
			},
			Samples: samples,
			Notes: []string{
				"read-only: hanya halaman preview publik t.me; username dikirim ke Telegram (dan fragment.com untuk kasus ambigu) — pihak ketiga",
				"t.me tidak membedakan akun personal tanpa foto dari username kosong (terverifikasi: halaman identik); kasus itu dikonfirmasi ke marketplace resmi fragment.com",
				"unknown = tidak ada sinyal dari t.me maupun fragment — bukan berarti tidak ada; verifikasi manual",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "telegram_lookup.json", Kind: "json"}},
	}, nil
}

// normalizeTelegramUsername membersihkan input (link t.me, @, /s/, query)
// dan memvalidasi bentuk username Telegram (4-32 huruf/angka/_). Murni
// supaya bisa di-fuzz.
func normalizeTelegramUsername(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "@")
	lower := strings.ToLower(s)
	for _, p := range []string{"https://", "http://"} {
		if strings.HasPrefix(lower, p) {
			s, lower = s[len(p):], lower[len(p):]
			break
		}
	}
	for _, p := range []string{"www.t.me/", "t.me/", "telegram.me/", "telegram.dog/"} {
		if strings.HasPrefix(lower, p) {
			s, lower = s[len(p):], lower[len(p):]
			break
		}
	}
	if strings.HasPrefix(lower, "s/") { // jalur preview kanal t.me/s/<nama>
		s = s[2:]
	}
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		s = s[:i]
	}
	s = strings.ToLower(strings.Trim(strings.TrimSpace(s), "/"))
	if len(s) < 4 || len(s) > 32 {
		return "", false
	}
	for _, r := range s {
		if !(r == '_' || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')) {
			return "", false
		}
	}
	return s, true
}

// checkTelegram menjalankan seluruh lookup untuk satu username.
func checkTelegram(ctx context.Context, client *http.Client, raw string) telegramResult {
	res := telegramResult{Username: strings.TrimSpace(raw)}
	u, ok := normalizeTelegramUsername(raw)
	if !ok {
		res.State = "invalid"
		res.Detail = "bentuk username tidak valid (4-32 huruf/angka/_)"
		return res
	}
	res.Username = u

	body, status, err := telegramGet(ctx, client, telegramBase+"/"+u)
	if err != nil {
		res.State = "error"
		res.Detail = sanitizeDetail(err.Error())
		return res
	}
	switch {
	case status == http.StatusFound || status == http.StatusNotFound || status == http.StatusGone:
		res.State = "not_found"
		res.Detail = "halaman t.me tidak ada (username di luar ruang yang bisa didaftarkan)"
		return res
	case status == http.StatusTooManyRequests:
		res.State = "error"
		res.Detail = "HTTP 429 — rate limit t.me"
		return res
	case status != http.StatusOK:
		res.State = "error"
		res.Detail = fmt.Sprintf("HTTP %d dari t.me", status)
		return res
	}

	page := parseTelegramPreview(body)
	res.Name, res.Description, res.Extra, res.Count = page.Name, page.Description, page.Extra, page.Count
	kind := classifyTelegramPreview(page)
	switch kind {
	case "channel":
		res.State = "channel"
		res.URL = telegramBase + "/" + u
	case "bot":
		res.State = "bot"
		res.URL = telegramBase + "/" + u
	case "account":
		res.State = "account"
		res.URL = telegramBase + "/" + u
	case "contact":
		// Ambigu: halaman contact polos. Konfirmasi ke marketplace resmi.
		fstat, ferr := fragmentUsernameStatus(ctx, client, u)
		switch fstat {
		case "available":
			res.State = "available"
			res.Detail = "belum dipakai — tersedia di marketplace resmi Telegram (fragment)"
		case "taken", "sold":
			res.State = "account"
			res.URL = telegramBase + "/" + u
			res.Detail = "akun personal terdaftar (marketplace: " + fstat + ")"
		default:
			res.State = "unknown"
			if ferr != "" {
				res.Detail = "tidak bisa dipastikan: " + ferr
			} else {
				res.Detail = "halaman contact polos; t.me dan fragment tidak memberi sinyal status"
			}
		}
	default:
		res.State = "unknown"
		res.Detail = "halaman t.me tidak dikenali"
	}
	return res
}

// telegramGet GET satu halaman; redirect tidak diikuti (302 = sinyal).
func telegramGet(ctx context.Context, client *http.Client, u string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "Agent1337-telegram_lookup/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, telegramReadCap))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return body, resp.StatusCode, nil
}

// tgPreview data yang diekstrak dari halaman t.me.
type tgPreview struct {
	Title       string // <title>
	OGTitle     string
	Description string // og:description
	Image       string // og:image
	Name        string // isi tgme_page_title
	Extra       string // isi tgme_page_extra ("N subscribers"/"N members"/"@x")
	Action      string // isi tgme_page_action ("Send Message"/"Start Bot"/…)
	Count       int64  // angka awal Extra
}

// parseTelegramPreview mengekstrak field halaman t.me. Murni supaya bisa
// di-fuzz.
func parseTelegramPreview(body []byte) tgPreview {
	var p tgPreview
	z := html.NewTokenizer(bytes.NewReader(body))
	capture := ""
	var buf strings.Builder
	flush := func() {
		s := strings.TrimSpace(buf.String())
		switch capture {
		case "doctitle":
			p.Title = s
		case "pagetitle":
			p.Name = s
		case "pageextra":
			p.Extra = s
		case "action":
			p.Action = s
		}
		buf.Reset()
	}
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		switch tt {
		case html.StartTagToken, html.SelfClosingTagToken:
			name, hasAttr := z.TagName()
			tag := string(name)
			if capture != "" && tag != "span" && tag != "a" && tag != "strong" {
				flush()
				capture = ""
			}
			switch tag {
			case "title":
				capture = "doctitle"
			case "meta":
				if !hasAttr {
					break
				}
				prop, content := "", ""
				for {
					k, v, more := z.TagAttr()
					switch string(k) {
					case "property":
						prop = string(v)
					case "content":
						content = string(v)
					}
					if !more {
						break
					}
				}
				switch prop {
				case "og:title":
					p.OGTitle = content
				case "og:description":
					p.Description = content
				case "og:image":
					p.Image = content
				}
			case "div":
				if !hasAttr {
					break
				}
				class := ""
				for {
					k, v, more := z.TagAttr()
					if string(k) == "class" {
						class = string(v)
					}
					if !more {
						break
					}
				}
				switch {
				case strings.Contains(class, "tgme_page_title"):
					capture = "pagetitle"
				case strings.Contains(class, "tgme_page_extra"):
					capture = "pageextra"
				case strings.Contains(class, "tgme_page_action"):
					capture = "action"
				}
			}
		case html.TextToken:
			if capture != "" {
				buf.Write(z.Text())
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			if capture != "" {
				switch string(name) {
				case "title", "div":
					flush()
					capture = ""
				}
			}
		}
	}
	if capture != "" {
		flush()
	}
	p.Count = parseLeadingCount(p.Extra)
	return p
}

// parseLeadingCount mengambil angka di awal teks extra ("10 454 003
// subscribers" → 10454003). Murni supaya bisa di-fuzz.
func parseLeadingCount(s string) int64 {
	s = strings.TrimSpace(s)
	var n int64
	digits := 0
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			n = n*10 + int64(r-'0')
			digits++
			if digits > 15 {
				return 0
			}
		case r == ' ' || r == '\u00a0' || r == '\u202f':
			continue
		default:
			if digits == 0 {
				return 0
			}
			return n
		}
	}
	return n
}

// classifyTelegramPreview menentukan jenis halaman dari field yang
// diekstrak: channel | bot | account | contact (ambigu) | unknown. Murni
// supaya bisa di-fuzz.
func classifyTelegramPreview(p tgPreview) string {
	extraLower := strings.ToLower(p.Extra)
	descLower := strings.ToLower(p.Description)
	titleLower := strings.ToLower(p.Title)
	switch {
	case strings.Contains(titleLower, "telegram: view"),
		strings.Contains(extraLower, "subscriber"),
		strings.Contains(extraLower, "member"),
		strings.Contains(descLower, "view and join"):
		return "channel"
	case strings.Contains(titleLower, "telegram: launch"),
		strings.Contains(strings.ToLower(p.Action), "start bot"):
		return "bot"
	case strings.Contains(titleLower, "telegram: contact"),
		strings.Contains(titleLower, "telegram: join"):
		// Sinyal kuat akun terdaftar: ada nama tampil, foto non-generik,
		// atau extra "@username" (halaman username kosong tidak punya
		// ketiganya — terverifikasi dari recon).
		if p.Name != "" || strings.HasPrefix(p.Extra, "@") || avatarCustom(p.Image) {
			return "account"
		}
		return "contact"
	}
	return "unknown"
}

// avatarCustom true bila og:image bukan logo generik Telegram.
func avatarCustom(image string) bool {
	if image == "" {
		return false
	}
	lower := strings.ToLower(image)
	if strings.Contains(lower, "t_logo") || strings.Contains(lower, "telegram.org/img") {
		return false
	}
	return strings.Contains(lower, "telesco.pe")
}

// fragmentUsernameStatus membaca status marketplace resmi Telegram:
// available | taken | sold | "" (tidak ada halaman). Murni supaya bisa
// di-fuzz.
func parseFragmentStatus(body []byte) string {
	z := html.NewTokenizer(bytes.NewReader(body))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			return ""
		}
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			continue
		}
		name, hasAttr := z.TagName()
		if string(name) != "span" || !hasAttr {
			continue
		}
		class := ""
		for {
			k, v, more := z.TagAttr()
			if string(k) == "class" {
				class = string(v)
			}
			if !more {
				break
			}
		}
		for _, tok := range strings.Fields(class) {
			switch tok {
			case "tm-status-avail":
				return "available"
			case "tm-status-taken":
				return "taken"
			case "tm-status-unavail":
				return "sold"
			}
		}
	}
}

// fragmentUsernameStatus menanyakan status username ke fragment.com.
// Mengembalikan status dan pesan error non-fatal ("" bila sukses).
func fragmentUsernameStatus(ctx context.Context, client *http.Client, username string) (string, string) {
	body, status, err := telegramGet(ctx, client, telegramFragmentBase+"/username/"+username)
	if err != nil {
		return "", sanitizeDetail(err.Error())
	}
	switch status {
	case http.StatusOK:
		return parseFragmentStatus(body), ""
	case http.StatusFound, http.StatusMovedPermanently:
		return "", "" // tidak ada halaman status — bukan sinyal
	default:
		return "", fmt.Sprintf("fragment HTTP %d", status)
	}
}

func writeTelegramArtifact(workdir string, results []telegramResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/telegram_lookup.json", append(b, '\n'), 0o644)
}
