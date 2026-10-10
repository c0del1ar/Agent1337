package tools

// Test telegram_lookup: fixture halaman t.me (bentuk asli hasil recon —
// kanal/bot/akun/contact polos) + server fragment in-process. Kasus kunci
// yang dikunci di sini: halaman "Contact" polos TIDAK otomatis berarti
// akun ada (t.me membalas 200 untuk username kosong); statusnya baru
// ditentukan oleh fragment (Available/Taken/Sold) atau dilaporkan
// "unknown" bila tidak ada sinyal.

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

const tgChannelFixture = `<!DOCTYPE html>
<html><head>
<title>Telegram: View @durov</title>
<meta property="og:title" content="Pavel Durov">
<meta property="og:description" content="Founder of Telegram.">
<meta property="og:image" content="https://cdn4.telesco.pe/file/abc.jpg">
</head><body>
<div class="tgme_page_title"><span dir="auto">Pavel Durov</span></div>
<div class="tgme_page_extra">
  10 454 003 subscribers
</div>
<div class="tgme_page_context_link_wrap">
  <a class="tgme_page_context_link" href="/s/durov">Preview channel</a>
</div>
</body></html>`

const tgBotFixture = `<!DOCTYPE html>
<html><head>
<title>Telegram: Launch @BotFather</title>
<meta property="og:title" content="BotFather">
<meta property="og:image" content="https://cdn1.telesco.pe/file/bot.jpg">
</head><body>
<div class="tgme_page_title"><span dir="auto">BotFather</span></div>
<div class="tgme_page_extra">
  @BotFather
</div>
<div class="tgme_page_action">
  <a class="tgme_action_button_new" href="tg://resolve?domain=BotFather">Start Bot</a>
</div>
</body></html>`

// Akun personal dengan foto + nama tampil — bisa diklasifikasi tanpa
// fragment.
const tgAccountFixture = `<!DOCTYPE html>
<html><head>
<title>Telegram: Contact @satoshi</title>
<meta property="og:title" content="Telegram: Contact @satoshi">
<meta property="og:image" content="https://cdn5.telesco.pe/file/sat.jpg">
</head><body>
<div class="tgme_page_title"><span dir="auto">Satoshi</span></div>
<div class="tgme_page_extra">
  @satoshi
</div>
<div class="tgme_page_action">
  <a class="tgme_action_button_new shine" href="tg://resolve?domain=satoshi">Send Message</a>
</div>
</body></html>`

// Halaman "Contact" polos — byte-identik untuk akun tanpa foto DAN
// username kosong (temuan recon). Logo Telegram generik, tanpa nama/extra.
const tgPlainContactFixture = `<!DOCTYPE html>
<html><head>
<title>Telegram: Contact @qwertyzxcvbn1234</title>
<meta property="og:title" content="Telegram: Contact @qwertyzxcvbn1234">
<meta property="og:image" content="https://telegram.org/img/t_logo_2x.png">
<meta property="og:description" content="">
</head><body>
<div class="tgme_page_description">
  If you have <strong>Telegram</strong>, you can contact <a class="tgme_username_link" href="tg://resolve?domain=qwertyzxcvbn1234">@qwertyzxcvbn1234</a> right away.
</div>
<div class="tgme_page_action">
  <a class="tgme_action_button_new" href="tg://resolve?domain=qwertyzxcvbn1234">Send Message</a>
</div>
</body></html>`

func tgFragmentPage(status string) string {
	class := ""
	switch status {
	case "available":
		class = "tm-status-avail"
	case "taken":
		class = "tm-status-taken"
	case "sold":
		class = "tm-status-unavail"
	}
	return `<html><body><h2 class="tm-section-header">
<span class="tm-section-header-domain"><span class="subdomain">x</span><span class="domain">.t.me</span></span>
<span class="tm-section-header-status ` + class + `">` + status + `</span>
</h2></body></html>`
}

// withTelegram memakai satu server untuk t.me dan satu untuk fragment.
// tgHandler menerima username; fragmentStatus: "" = balas 302 (tanpa
// halaman status), "err" = 500.
func withTelegram(t *testing.T, tgHandler http.HandlerFunc, fragmentStatus func(user string) string) *httptest.Server {
	t.Helper()
	tgSrv := httptest.NewServer(tgHandler)
	t.Cleanup(tgSrv.Close)
	oldTG := telegramBase
	telegramBase = tgSrv.URL
	t.Cleanup(func() { telegramBase = oldTG })

	fragSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := strings.TrimPrefix(r.URL.Path, "/username/")
		st := fragmentStatus(user)
		switch st {
		case "":
			http.Redirect(w, r, "/?query="+user, http.StatusFound)
		case "err":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			fmt.Fprint(w, tgFragmentPage(st))
		}
	}))
	t.Cleanup(fragSrv.Close)
	oldFrag := telegramFragmentBase
	telegramFragmentBase = fragSrv.URL
	t.Cleanup(func() { telegramFragmentBase = oldFrag })
	return fragSrv
}

func TestTelegramLookupClassifierVariants(t *testing.T) {
	tgPages := map[string]string{
		"durov":            tgChannelFixture,
		"botfather":        tgBotFixture,
		"satoshi":          tgAccountFixture,
		"qwertyzxcvbn1234": tgPlainContactFixture,
		"lmnopqrstuv":      strings.ReplaceAll(tgPlainContactFixture, "qwertyzxcvbn1234", "lmnopqrstuv"),
	}
	withTelegram(t, func(w http.ResponseWriter, r *http.Request) {
		user := strings.TrimPrefix(r.URL.Path, "/")
		if page, ok := tgPages[user]; ok {
			fmt.Fprint(w, page)
			return
		}
		http.Redirect(w, r, "/", http.StatusFound) // 302 = di luar ruang username
	}, func(user string) string {
		switch user {
		case "qwertyzxcvbn1234":
			return "available"
		case "lmnopqrstuv":
			return "taken"
		default:
			return ""
		}
	})

	em := &collectEmitter{}
	out, err := TelegramLookup().Run(context.Background(), registry.Input{
		TaskID: "t_tg", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    "durov, BotFather, satoshi, qwertyzxcvbn1234, lmnopqrstuv, ab, zzlongname1",
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// ab → invalid (di bawah 4 char, ditolak normalizer tanpa HTTP);
	// zzlongname1 → 302 dari t.me → not_found.
	if out.Summary.Counters["channels"] != 1 || out.Summary.Counters["bots"] != 1 ||
		out.Summary.Counters["accounts"] != 2 || out.Summary.Counters["available"] != 1 ||
		out.Summary.Counters["invalid"] != 1 || out.Summary.Counters["not_found"] != 1 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}

	byUser := map[string]registry.Row{}
	for _, r := range em.rows {
		// row target = URL (state chainable) atau username; normalisasi.
		for _, u := range []string{"durov", "botfather", "satoshi", "qwertyzxcvbn1234", "lmnopqrstuv", "ab", "zzlongname1"} {
			if strings.Contains(r.Target, u) {
				byUser[u] = r
			}
		}
	}
	if r := byUser["durov"]; r.State != "channel" || !strings.Contains(r.Detail, "Pavel Durov") || !strings.Contains(r.Detail, "10 454 003 subscribers") {
		t.Errorf("durov row = %+v", r)
	}
	if r := byUser["botfather"]; r.State != "bot" {
		t.Errorf("botfather row = %+v", r)
	}
	if r := byUser["satoshi"]; r.State != "account" || !strings.Contains(r.Target, "/satoshi") {
		t.Errorf("satoshi row = %+v", r)
	}
	if r := byUser["qwertyzxcvbn1234"]; r.State != "available" {
		t.Errorf("plain contact + fragment Available harus available, dapat %+v", r)
	}
	if r := byUser["lmnopqrstuv"]; r.State != "account" {
		t.Errorf("plain contact + fragment Taken harus account, dapat %+v", r)
	}
	if r := byUser["ab"]; r.State != "invalid" {
		t.Errorf("ab harus invalid, dapat %+v", r)
	}
	if r := byUser["zzlongname1"]; r.State != "not_found" {
		t.Errorf("302 harus not_found, dapat %+v", r)
	}

	// Extra durov membawa count numerik.
	for _, r := range em.rows {
		if strings.Contains(r.Target, "durov") {
			if !strings.Contains(r.Extra, `"count":10454003`) {
				t.Errorf("Extra durov = %s", r.Extra)
			}
		}
	}
}

func TestTelegramLookupPlainContactNoSignalIsUnknown(t *testing.T) {
	// Fragment membalas 302 (tanpa halaman status): hasil jujur = unknown,
	// bukan not_found maupun account.
	withTelegram(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, tgPlainContactFixture)
	}, func(user string) string { return "" })

	em := &collectEmitter{}
	out, err := TelegramLookup().Run(context.Background(), registry.Input{
		TaskID: "t_tg2", Workdir: t.TempDir(),
		Params: map[string]any{"targets": "qwertyzxcvbn1234", "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["unknown"] != 1 || out.Summary.Counters["accounts"] != 0 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}
	if len(em.rows) != 1 || em.rows[0].State != "unknown" {
		t.Fatalf("rows = %+v", em.rows)
	}
}

func TestTelegramLookupFragmentErrorIsUnknown(t *testing.T) {
	withTelegram(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, tgPlainContactFixture)
	}, func(user string) string { return "err" })

	em := &collectEmitter{}
	out, err := TelegramLookup().Run(context.Background(), registry.Input{
		TaskID: "t_tg3", Workdir: t.TempDir(),
		Params: map[string]any{"targets": "qwertyzxcvbn1234", "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["unknown"] != 1 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}
	if !strings.Contains(em.rows[0].Detail, "fragment") {
		t.Errorf("detail = %q", em.rows[0].Detail)
	}
}

func TestTelegramLookupNoFragmentCallWhenUnambiguous(t *testing.T) {
	// Kanal/bot/akun berfoto harus selesai tanpa menyentuh fragment.
	var fragmentHits int
	withTelegram(t, func(w http.ResponseWriter, r *http.Request) {
		switch strings.TrimPrefix(r.URL.Path, "/") {
		case "durov":
			fmt.Fprint(w, tgChannelFixture)
		case "botfather":
			fmt.Fprint(w, tgBotFixture)
		case "satoshi":
			fmt.Fprint(w, tgAccountFixture)
		default:
			http.Redirect(w, r, "/", http.StatusFound)
		}
	}, func(user string) string { fragmentHits++; return "" })

	em := &collectEmitter{}
	if _, err := TelegramLookup().Run(context.Background(), registry.Input{
		TaskID: "t_tg4", Workdir: t.TempDir(),
		Params: map[string]any{"targets": "durov, botfather, satoshi", "timeout_ms": int64(3000)},
	}, em); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if fragmentHits != 0 {
		t.Errorf("fragment dipanggil %d kali untuk kasus tidak ambigu", fragmentHits)
	}
}

func TestTelegramLookupNormalize(t *testing.T) {
	valid := map[string]string{
		"@durov":                "durov",
		"https://t.me/durov":    "durov",
		"http://t.me/Durov?x=1": "durov",
		"t.me/s/telegram":       "telegram",
		"telegram.me/durov":     "durov",
		"  Durov  ":             "durov",
		"https://t.me/durov/":   "durov",
	}
	for in, want := range valid {
		got, ok := normalizeTelegramUsername(in)
		if !ok || got != want {
			t.Errorf("normalize(%q) = %q ok=%v, ingin %q", in, got, ok, want)
		}
	}
	invalid := []string{"ab", "", "a", "user name", "user-name", "user.name", strings.Repeat("a", 33)}
	for _, in := range invalid {
		if got, ok := normalizeTelegramUsername(in); ok {
			t.Errorf("normalize(%q) = %q, ingin ditolak", in, got)
		}
	}
}

func TestTelegramLookupDeterminism(t *testing.T) {
	withTelegram(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, tgChannelFixture)
	}, func(user string) string { return "" })

	run := func(order string) []string {
		em := &collectEmitter{}
		_, err := TelegramLookup().Run(context.Background(), registry.Input{
			TaskID: "t_det", Workdir: t.TempDir(),
			Params: map[string]any{"targets": order, "timeout_ms": int64(3000), "concurrency": int64(3)},
		}, em)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		var got []string
		for _, r := range em.rows {
			got = append(got, r.Target+"|"+r.State)
		}
		return got
	}
	a := run("bbb, aaa, ccc")
	b := run("ccc, aaa, bbb")
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatalf("dua run berbeda:\n%v\nvs\n%v", a, b)
	}
}

func TestTelegramLookupIPv6Loopback(t *testing.T) {
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("listener IPv6 loopback tidak tersedia: %v", err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/username/") {
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
		fmt.Fprint(w, tgChannelFixture)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })

	oldTG, oldFrag := telegramBase, telegramFragmentBase
	telegramBase, telegramFragmentBase = "http://"+ln.Addr().String(), "http://"+ln.Addr().String()
	t.Cleanup(func() { telegramBase, telegramFragmentBase = oldTG, oldFrag })

	em := &collectEmitter{}
	out, err := TelegramLookup().Run(context.Background(), registry.Input{
		TaskID: "t_tg_v6", Workdir: t.TempDir(),
		Params: map[string]any{"targets": "durov", "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["channels"] != 1 {
		t.Fatalf("channels = %d via [::1]", out.Summary.Counters["channels"])
	}
}

// ---- parser unit (murni) ----

func TestParseTelegramPreview(t *testing.T) {
	p := parseTelegramPreview([]byte(tgChannelFixture))
	if p.Title != "Telegram: View @durov" || p.Name != "Pavel Durov" ||
		p.Extra != "10 454 003 subscribers" || p.Count != 10454003 {
		t.Fatalf("preview = %+v", p)
	}
	if classifyTelegramPreview(p) != "channel" {
		t.Errorf("classify = %q", classifyTelegramPreview(p))
	}

	p = parseTelegramPreview([]byte(tgBotFixture))
	if p.Action != "Start Bot" || classifyTelegramPreview(p) != "bot" {
		t.Fatalf("bot preview = %+v → %q", p, classifyTelegramPreview(p))
	}

	p = parseTelegramPreview([]byte(tgAccountFixture))
	if p.Name != "Satoshi" || p.Extra != "@satoshi" || classifyTelegramPreview(p) != "account" {
		t.Fatalf("account preview = %+v → %q", p, classifyTelegramPreview(p))
	}

	p = parseTelegramPreview([]byte(tgPlainContactFixture))
	if classifyTelegramPreview(p) != "contact" {
		t.Fatalf("plain contact classify = %q (%+v)", classifyTelegramPreview(p), p)
	}
}

func TestParseLeadingCount(t *testing.T) {
	cases := map[string]int64{
		"10 454 003 subscribers": 10454003,
		"35 026 subscribers":     35026,
		"418 subscribers":        418,
		"@satoshi":               0,
		"":                       0,
		"members":                0,
		"1\u00a0234 members":     1234, // NBSP (varian lama)
		"9999999999999999999999": 0,    // lebih dari 15 digit: jangan overflow
	}
	for in, want := range cases {
		if got := parseLeadingCount(in); got != want {
			t.Errorf("parseLeadingCount(%q) = %d, ingin %d", in, got, want)
		}
	}
}

func TestParseFragmentStatus(t *testing.T) {
	cases := map[string]string{
		"available": "available",
		"taken":     "taken",
		"sold":      "sold",
	}
	for st, want := range cases {
		if got := parseFragmentStatus([]byte(tgFragmentPage(st))); got != want {
			t.Errorf("parseFragmentStatus(%s) = %q", st, got)
		}
	}
	if got := parseFragmentStatus([]byte("<html><body>no status</body></html>")); got != "" {
		t.Errorf("tanpa status = %q", got)
	}
}

// FuzzTelegramPreview: parser + classifier harus tahan HTML acak.
func FuzzTelegramPreview(f *testing.F) {
	f.Add(tgChannelFixture)
	f.Add(tgBotFixture)
	f.Add(tgAccountFixture)
	f.Add(tgPlainContactFixture)
	f.Add("<div class=\"tgme_page_extra\">9 999 subscribers")
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		p := parseTelegramPreview([]byte(s))
		_ = classifyTelegramPreview(p)
		_ = parseLeadingCount(s)
		_ = parseFragmentStatus([]byte(s))
	})
}
