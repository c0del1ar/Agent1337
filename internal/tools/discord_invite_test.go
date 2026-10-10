package tools

// Test discord_invite: server in-process menggantikan discord.com/api/v9
// (var discordAPIBase) — 200 guild dengan counts (bentuk asli hasil recon),
// 404 Unknown Invite, 429, JSON rusak, dan invite non-guild.

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

const discordFixtureGuild = `{
  "code": "discord-developers",
  "expires_at": null,
  "approximate_member_count": 307309,
  "approximate_presence_count": 57357,
  "guild": {"id": "613425648685547541", "name": "Discord Developers", "description": "Welcome", "verification_level": 2},
  "channel": {"id": "613430047285706767", "type": 0, "name": "rules"}
}`

func withDiscord(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	old := discordAPIBase
	discordAPIBase = srv.URL
	t.Cleanup(func() { discordAPIBase = old })
	return srv
}

func TestDiscordInviteRun(t *testing.T) {
	withDiscord(t, func(w http.ResponseWriter, r *http.Request) {
		code := strings.TrimPrefix(r.URL.Path, "/invites/")
		if !strings.HasPrefix(r.URL.Path, "/invites/") {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("with_counts") != "true" {
			t.Errorf("with_counts tidak dikirim: %s", r.URL.RawQuery)
		}
		switch code {
		case "discord-developers", "abc123":
			fmt.Fprint(w, discordFixtureGuild)
		case "dmgroup":
			fmt.Fprint(w, `{"code":"dmgroup","guild":null}`)
		case "ratelimited":
			w.WriteHeader(http.StatusTooManyRequests)
		case "broken":
			fmt.Fprint(w, `{not json`)
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"message": "Unknown Invite", "code": 10006}`)
		}
	})

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := DiscordInvite().Run(context.Background(), registry.Input{
		TaskID: "t_dc", Workdir: workdir,
		Params: map[string]any{
			"targets":    "discord.gg/abc123, https://discord.com/invite/discord-developers?x=1, zzznotreal999, dmgroup, ratelimited, broken, !!",
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["guilds"] != 2 || out.Summary.Counters["not_found"] != 1 ||
		out.Summary.Counters["invalid"] != 1 || out.Summary.Counters["errors"] != 3 ||
		out.Summary.Counters["rate_limited"] != 1 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}

	var rows []string
	for _, r := range em.rows {
		rows = append(rows, r.Target+"|"+r.State)
	}
	want := []string{
		"!!|invalid",
		"https://discord.gg/abc123|guild",
		"broken|error",
		"https://discord.gg/discord-developers|guild",
		"dmgroup|error",
		"ratelimited|error",
		"zzznotreal999|not_found",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows = %v, ingin %v", rows, want)
	}
	if !strings.Contains(em.rows[1].Detail, "Discord Developers") ||
		!strings.Contains(em.rows[1].Detail, "~307309 member") ||
		!strings.Contains(em.rows[1].Detail, "#rules") ||
		!strings.Contains(em.rows[1].Detail, "permanen") {
		t.Errorf("detail guild = %q", em.rows[1].Detail)
	}
	raw, err := os.ReadFile(filepath.Join(workdir, "discord_invites.json"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(raw), "613425648685547541") {
		t.Errorf("artifact tidak memuat guild id: %s", raw)
	}
}

func TestExtractDiscordInviteCode(t *testing.T) {
	valid := map[string]string{
		"abc123":                               "abc123",
		"discord.gg/abc123":                    "abc123",
		"https://discord.gg/abc123":            "abc123",
		"http://discord.gg/abc123?event=1":     "abc123",
		"https://discord.com/invite/abc123":    "abc123",
		"www.discord.com/invite/abc123/":       "abc123",
		"https://discordapp.com/invite/abc123": "abc123",
		"  abc-123_X  ":                        "abc-123_X",
	}
	for in, want := range valid {
		got, ok := extractDiscordInviteCode(in)
		if !ok || got != want {
			t.Errorf("extract(%q) = %q ok=%v, ingin %q", in, got, ok, want)
		}
	}
	invalid := []string{"", "a", "!!", "abc 123", "abc/def", strings.Repeat("a", 65)}
	for _, in := range invalid {
		if got, ok := extractDiscordInviteCode(in); ok {
			t.Errorf("extract(%q) = %q, ingin ditolak", in, got)
		}
	}
}

func TestDiscordInviteIPv6Loopback(t *testing.T) {
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("listener IPv6 loopback tidak tersedia: %v", err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, discordFixtureGuild)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })

	old := discordAPIBase
	discordAPIBase = "http://" + ln.Addr().String()
	t.Cleanup(func() { discordAPIBase = old })

	em := &collectEmitter{}
	out, err := DiscordInvite().Run(context.Background(), registry.Input{
		TaskID: "t_dc_v6", Workdir: t.TempDir(),
		Params: map[string]any{"targets": "abc123", "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["guilds"] != 1 {
		t.Fatalf("guilds = %d via [::1]", out.Summary.Counters["guilds"])
	}
}

func TestDiscordInviteDeterminism(t *testing.T) {
	withDiscord(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, discordFixtureGuild)
	})
	run := func(order string) []string {
		em := &collectEmitter{}
		_, err := DiscordInvite().Run(context.Background(), registry.Input{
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

// FuzzDiscordInviteCode: extractor harus tahan input acak; hasil yang
// diterima selalu karakter aman path URL.
func FuzzDiscordInviteCode(f *testing.F) {
	f.Add("discord.gg/abc")
	f.Add("https://discord.com/invite/x?y=1")
	f.Add("bare-code_1")
	f.Add("")
	f.Add("!!!")
	f.Fuzz(func(t *testing.T, s string) {
		code, ok := extractDiscordInviteCode(s)
		if !ok {
			return
		}
		if strings.ContainsAny(code, " \t/?#%\"'<>") {
			t.Fatalf("kode tidak aman: %q", code)
		}
	})
}
