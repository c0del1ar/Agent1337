package gateway

// Test chaining per-producer (PLAN/00 §3): task:<id> kini mengikuti
// ChainStates tool penghasil — web_fuzz "found" bisa dirantai ke
// http_probe, URL utuh dipertahankan, dan pesan error memuat histogram
// state yang bisa ditindaklanjuti model.

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"agent1337/internal/registry"
	"agent1337/internal/store"
	"agent1337/internal/tools"
)

var (
	chainRegOnce      sync.Once
	osintChainRegOnce sync.Once
)

// registerChainTools: registry.Register panic bila duplikat, jadi cek
// dulu — test lain di package ini mendaftarkan tool yang sama.
func registerChainTools() {
	chainRegOnce.Do(func() {
		for _, tool := range []struct {
			name string
			reg  func() *registry.Tool
		}{
			{"web_fuzz", tools.WebFuzz},
			{"web_vuln_probe", tools.WebVulnProbe},
		} {
			if _, ok := registry.Get(tool.name); !ok {
				registry.Register(tool.reg())
			}
		}
	})
}

// seedChainTask membuat task selesai + baris hasil dengan state apa adanya.
func seedChainTask(t *testing.T, g *Gateway, db *store.DB, tool string, rows []store.ResultRow) string {
	t.Helper()
	ctx := context.Background()
	if err := db.CreateTask(ctx, store.Task{
		ID: "t_chain_" + tool + "_" + strings.ToLower(tool)[:2], Tool: tool, ToolVersion: "1", Status: "completed",
		Params: "{}", Workdir: "/tmp/nowhere", CreatedAt: time.Now().Unix(),
	}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if err := db.InsertResults(ctx, "t_chain_"+tool+"_"+strings.ToLower(tool)[:2], rows); err != nil {
		t.Fatalf("InsertResults: %v", err)
	}
	return "t_chain_" + tool + "_" + strings.ToLower(tool)[:2]
}

func TestChainWebFuzzFoundIntoURLConsumer(t *testing.T) {
	registerChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "web_fuzz", []store.ResultRow{
		{Seq: 1, Target: "https://target.example:8443/admin", State: "found"},
		{Seq: 2, Target: "http://target.example/.git/config", State: "found"},
		{Seq: 3, Target: "https://target.example/", State: "notfound"},
	})

	// Consumer url: URL utuh dipertahankan — skema, port, path.
	chain, detail, err := g.chainTargetsForConsumer(context.Background(), taskID, true)
	if err != nil {
		t.Fatalf("chainTargetsForConsumer: %v", err)
	}
	if detail != "" {
		t.Fatalf("detail = %q, ingin kosong", detail)
	}
	if len(chain) != 2 {
		t.Fatalf("chain = %+v, ingin 2 URL (state found saja)", chain)
	}
	if chain[0].Target != "http://target.example/.git/config" {
		t.Errorf("url[0] = %s", chain[0].Target)
	}
	if chain[1].Target != "https://target.example:8443/admin" {
		t.Errorf("url[1] = %s — skema/port/path harus utuh", chain[1].Target)
	}
}

func TestChainHostlistExtractsHostFromURL(t *testing.T) {
	registerChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "web_fuzz", []store.ResultRow{
		{Seq: 1, Target: "https://target.example:8443/admin", State: "found"},
	})

	hosts, err := g.taskUsableHosts(context.Background(), taskID)
	if err != nil {
		t.Fatalf("taskUsableHosts: %v", err)
	}
	// Port DILEPAS: consumer hostlist memakai param port sendiri, dan
	// bentuk host:port lama malah ditolak parser hostlist (':' tidak
	// valid untuk hostname). IPv6 pun kehilangan kurungnya di sini —
	// "[::1]" jadi "::1" yang bentuk kanoniknya.
	if len(hosts) != 1 || hosts[0] != "target.example" {
		t.Fatalf("hosts = %v, ingin host tanpa port dari URL", hosts)
	}
}

func TestChainDiscoverStillWorks(t *testing.T) {
	registerChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "discover_hosts", []store.ResultRow{
		{Seq: 1, Target: "10.0.0.5", State: "live"},
		{Seq: 2, Target: "10.0.0.6", State: "dead"},
	})
	hosts, err := g.taskUsableHosts(context.Background(), taskID)
	if err != nil {
		t.Fatalf("taskUsableHosts: %v", err)
	}
	if len(hosts) != 1 || hosts[0] != "10.0.0.5" {
		t.Fatalf("hosts = %v, ingin [10.0.0.5]", hosts)
	}
}

func TestChainErrorListsStateHistogram(t *testing.T) {
	registerChainTools()
	g, db := newBareGateway(t)
	// Task http_probe yang error-nya saja — dulu error menyebut
	// live/open tanpa petunjuk; sekarang histogram state muncul.
	taskID := seedChainTask(t, g, db, "web_fuzz", []store.ResultRow{
		{Seq: 1, Target: "https://x/1", State: "notfound"},
		{Seq: 2, Target: "https://x/2", State: "notfound"},
		{Seq: 3, Target: "https://x/3", State: "error"},
	})
	// Paksa chainStates yang tidak cocok: produk tidak punya state chainable.
	_, err := g.taskUsableHosts(context.Background(), taskID)
	if err == nil {
		t.Fatal("harusnya error (tidak ada state found)")
	}
	for _, want := range []string{"notfound=2", "error=1"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q tidak memuat %q", err.Error(), want)
		}
	}
}

func TestChainStatesForFallback(t *testing.T) {
	if got := chainStatesFor("tool_tidak_ada"); len(got) != 2 || got[0] != "live" {
		t.Errorf("fallback = %v, ingin [live open]", got)
	}
	if got := chainStatesFor("web_fuzz"); len(got) != 1 || got[0] != "found" {
		t.Errorf("web_fuzz = %v, ingin [found]", got)
	}
}

func TestChainCandidatePrefixMatch(t *testing.T) {
	registerChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "web_vuln_probe", []store.ResultRow{
		{Seq: 1, Target: "https://x/login", State: "candidate_sqli"},
	})
	chain, _, err := g.chainTargetsForConsumer(context.Background(), taskID, true)
	if err != nil {
		t.Fatalf("chain: %v", err)
	}
	if len(chain) != 1 || chain[0].State != "candidate_sqli" {
		t.Fatalf("chain = %+v, prefix candidate harus cocok", chain)
	}
}

// --- OSINT producers (S10) ---------------------------------------------

// registerOSINTChainTools mendaftarkan producer OSINT bila belum ada —
// chainStatesFor membaca ChainStates dari manifest.
func registerOSINTChainTools() {
	osintChainRegOnce.Do(func() {
		for _, tool := range []struct {
			name string
			reg  func() *registry.Tool
		}{
			{"web_fuzz", tools.WebFuzz},
			{"web_vuln_probe", tools.WebVulnProbe},
			{"whois_lookup", tools.WhoisLookup},
			{"dns_records", tools.DNSRecords},
			{"cert_transparency", tools.CertTransparency},
			{"username_profile", tools.UsernameProfile},
			{"email_osint", tools.EmailOSINT},
			{"github_profile", tools.GithubProfile},
			{"wayback_urls", tools.WaybackURLs},
			{"subdomain_takeover", tools.SubdomainTakeover},
			{"ip_geo", tools.IPGeo},
			{"social_links", tools.SocialLinks},
			{"telegram_lookup", tools.TelegramLookup},
			{"bluesky_profile", tools.BlueskyProfile},
			{"gravatar_profile", tools.GravatarProfile},
			{"urlscan_search", tools.UrlscanSearch},
			{"ripe_stat", tools.RipeStat},
			{"vuln_fingerprint", tools.VulnFingerprint},
			{"cve_lookup", tools.CVELookup},
			{"blocklist_check", tools.BlocklistCheck},
			{"robtex_intel", tools.RobtexIntel},
			{"keybase_lookup", tools.KeybaseLookup},
			{"gitlab_profile", tools.GitlabProfile},
			{"dockerhub_profile", tools.DockerhubProfile},
			{"devto_profile", tools.DevtoProfile},
			{"hackernews_profile", tools.HackernewsProfile},
			{"mastodon_profile", tools.MastodonProfile},
		} {
			if _, ok := registry.Get(tool.name); !ok {
				registry.Register(tool.reg())
			}
		}
	})
}

// dns_records "resolved" → consumer hostlist mendapat host apa adanya.
func TestChainDNSRecordsResolvedIntoHostConsumer(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "dns_records", []store.ResultRow{
		{Seq: 1, Target: "www.example.test", State: "resolved"},
		{Seq: 2, Target: "mail.example.test", State: "record"},
		{Seq: 3, Target: "void.example.test", State: "no_record"},
		{Seq: 4, Target: "dead.example.test", State: "error"},
	})
	hosts, err := g.taskUsableHosts(context.Background(), taskID)
	if err != nil {
		t.Fatalf("taskUsableHosts: %v", err)
	}
	if len(hosts) != 1 || hosts[0] != "www.example.test" {
		t.Fatalf("hosts = %v, ingin hanya state resolved", hosts)
	}
}

// cert_transparency "subdomain" → URL consumer mendapat skema http://
// otomatis (host telanjang), host consumer mendapat host apa adanya.
func TestChainCertTransparencySubdomain(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "cert_transparency", []store.ResultRow{
		{Seq: 1, Target: "api.example.test", State: "subdomain"},
		{Seq: 2, Target: "www.example.test", State: "subdomain"},
		{Seq: 3, Target: "example.test", State: "none"},
		{Seq: 4, Target: "bad.example.test", State: "error"},
	})

	chain, detail, err := g.chainTargetsForConsumer(context.Background(), taskID, true)
	if err != nil {
		t.Fatalf("chainTargetsForConsumer: %v", err)
	}
	if detail != "" {
		t.Fatalf("detail = %q", detail)
	}
	if len(chain) != 2 {
		t.Fatalf("chain = %+v, ingin 2 subdomain", chain)
	}
	if chain[0].Target != "http://api.example.test" || chain[1].Target != "http://www.example.test" {
		t.Fatalf("chain = %+v, host telanjang harus menjadi http://host", chain)
	}

	hosts, err := g.taskUsableHosts(context.Background(), taskID)
	if err != nil {
		t.Fatalf("taskUsableHosts: %v", err)
	}
	if len(hosts) != 2 || hosts[0] != "api.example.test" || hosts[1] != "www.example.test" {
		t.Fatalf("hosts = %v", hosts)
	}
}

// whois_lookup "registered" → host consumer mendapat domain terdaftar.
func TestChainWhoisRegisteredIntoHostConsumer(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "whois_lookup", []store.ResultRow{
		{Seq: 1, Target: "registered.example", State: "registered"},
		{Seq: 2, Target: "free.example", State: "available"},
		{Seq: 3, Target: "mystery.example", State: "unknown"},
		{Seq: 4, Target: "broken.example", State: "error"},
	})
	hosts, err := g.taskUsableHosts(context.Background(), taskID)
	if err != nil {
		t.Fatalf("taskUsableHosts: %v", err)
	}
	if len(hosts) != 1 || hosts[0] != "registered.example" {
		t.Fatalf("hosts = %v, ingin hanya state registered", hosts)
	}
}

// Error histogram untuk producer OSINT juga informatif.
func TestChainOSINTErrorHistogram(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "dns_records", []store.ResultRow{
		{Seq: 1, Target: "a.test", State: "record"},
		{Seq: 2, Target: "b.test", State: "no_record"},
		{Seq: 3, Target: "c.test", State: "error"},
	})
	_, err := g.taskUsableHosts(context.Background(), taskID)
	if err == nil {
		t.Fatal("harusnya error (tidak ada state resolved)")
	}
	for _, want := range []string{"record=1", "no_record=1", "error=1"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q tidak memuat %q", err.Error(), want)
		}
	}
}

// --- OSINT profiling producers (S11) ------------------------------------

// username_profile "account" → URL consumer mendapat URL profil utuh
// (skema/port/path dipertahankan, tidak dibungkus ulang).
func TestChainUsernameProfileAccountIntoURLConsumer(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "username_profile", []store.ResultRow{
		{Seq: 1, Target: "https://github.com/alice", State: "account"},
		{Seq: 2, Target: "https://keybase.io/alice", State: "account"},
		{Seq: 3, Target: "alice", State: "none"},
		{Seq: 4, Target: "bob", State: "error"},
	})
	chain, _, err := g.chainTargetsForConsumer(context.Background(), taskID, true)
	if err != nil {
		t.Fatalf("chain: %v", err)
	}
	if len(chain) != 2 {
		t.Fatalf("chain = %+v, ingin 2 akun", chain)
	}
	if chain[0].Target != "https://github.com/alice" || chain[1].Target != "https://keybase.io/alice" {
		t.Fatalf("chain = %+v, URL profil harus utuh", chain)
	}

	// Host consumer mengekstrak hostname-nya saja.
	hosts, err := g.taskUsableHosts(context.Background(), taskID)
	if err != nil {
		t.Fatalf("taskUsableHosts: %v", err)
	}
	if len(hosts) != 2 || hosts[0] != "github.com" || hosts[1] != "keybase.io" {
		t.Fatalf("hosts = %v", hosts)
	}
}

// email_osint "custom_domain" → host consumer mendapat domain kustom.
func TestChainEmailOSINTCustomDomain(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "email_osint", []store.ResultRow{
		{Seq: 1, Target: "alice@acme-corp.test", State: "profile"},
		{Seq: 2, Target: "acme-corp.test", State: "custom_domain"},
		{Seq: 3, Target: "bob@acme-corp.test", State: "profile"},
	})
	hosts, err := g.taskUsableHosts(context.Background(), taskID)
	if err != nil {
		t.Fatalf("taskUsableHosts: %v", err)
	}
	if len(hosts) != 1 || hosts[0] != "acme-corp.test" {
		t.Fatalf("hosts = %v, ingin hanya custom_domain", hosts)
	}
}

// github_profile "repo" → URL consumer mendapat URL repo (bukan profil).
func TestChainGithubProfileRepo(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "github_profile", []store.ResultRow{
		{Seq: 1, Target: "alice", State: "profile"},
		{Seq: 2, Target: "https://github.com/alice/tool", State: "repo"},
		{Seq: 3, Target: "https://github.com/alice/dotfiles", State: "repo"},
		{Seq: 4, Target: "ghost", State: "not_found"},
	})
	chain, _, err := g.chainTargetsForConsumer(context.Background(), taskID, true)
	if err != nil {
		t.Fatalf("chain: %v", err)
	}
	if len(chain) != 2 {
		t.Fatalf("chain = %+v, ingin 2 repo (profile/not_found bukan chainable)", chain)
	}
	if chain[0].Target != "https://github.com/alice/dotfiles" || chain[1].Target != "https://github.com/alice/tool" {
		t.Fatalf("chain = %+v", chain)
	}
}

// wayback_urls "url" → URL consumer mendapat URL arsip utuh (path,
// query, port dipertahankan — ini inti gunanya: menemukan endpoint lama).
func TestChainWaybackURLsIntoURLConsumer(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "wayback_urls", []store.ResultRow{
		{Seq: 1, Target: "example.test", State: "archived"},
		{Seq: 2, Target: "https://example.test/old/admin.php?debug=1", State: "url"},
		{Seq: 3, Target: "http://example.test:8080/backup.zip", State: "url"},
		{Seq: 4, Target: "void.test", State: "none"},
	})
	chain, _, err := g.chainTargetsForConsumer(context.Background(), taskID, true)
	if err != nil {
		t.Fatalf("chain: %v", err)
	}
	if len(chain) != 2 {
		t.Fatalf("chain = %+v, ingin 2 URL arsip", chain)
	}
	if chain[0].Target != "http://example.test:8080/backup.zip" {
		t.Errorf("chain[0] = %s — port harus utuh", chain[0].Target)
	}
	if chain[1].Target != "https://example.test/old/admin.php?debug=1" {
		t.Errorf("chain[1] = %s — path+query harus utuh", chain[1].Target)
	}
}

// subdomain_takeover "candidate" DAN "dangling" → keduanya chainable;
// host consumer mendapat subdomain-nya untuk diverifikasi lebih lanjut.
func TestChainSubdomainTakeoverCandidates(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "subdomain_takeover", []store.ResultRow{
		{Seq: 1, Target: "blog.example.test", State: "candidate"},
		{Seq: 2, Target: "cdn.example.test", State: "dangling"},
		{Seq: 3, Target: "www.example.test", State: "safe"},
		{Seq: 4, Target: "void.example.test", State: "nodata"},
		{Seq: 5, Target: "dead.example.test", State: "error"},
	})
	hosts, err := g.taskUsableHosts(context.Background(), taskID)
	if err != nil {
		t.Fatalf("taskUsableHosts: %v", err)
	}
	if len(hosts) != 2 || hosts[0] != "blog.example.test" || hosts[1] != "cdn.example.test" {
		t.Fatalf("hosts = %v, ingin candidate + dangling", hosts)
	}
}

// ip_geo "located" → host consumer mendapat IP yang punya geolokasi;
// IP privat/reserved tidak ikut (tidak ada lokasi untuk dirantai).
func TestChainIPGeoLocatedIntoHostConsumer(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "ip_geo", []store.ResultRow{
		{Seq: 1, Target: "203.0.113.10", State: "located"},
		{Seq: 2, Target: "10.0.0.5", State: "private"},
		{Seq: 3, Target: "240.0.0.1", State: "reserved"},
		{Seq: 4, Target: "198.51.100.9", State: "error"},
	})
	hosts, err := g.taskUsableHosts(context.Background(), taskID)
	if err != nil {
		t.Fatalf("taskUsableHosts: %v", err)
	}
	if len(hosts) != 1 || hosts[0] != "203.0.113.10" {
		t.Fatalf("hosts = %v, ingin hanya state located", hosts)
	}
}

// subdomain_takeover "candidate" TANPA wildcard: hanya state exact yang
// cocok — beda dengan web_vuln_probe yang memakai "candidate*".
func TestChainSubdomainTakeoverExactCandidate(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "subdomain_takeover", []store.ResultRow{
		{Seq: 1, Target: "blog.example.test", State: "candidate"},
		{Seq: 2, Target: "weird.example.test", State: "candidate_sqli"},
	})
	hosts, err := g.taskUsableHosts(context.Background(), taskID)
	if err != nil {
		t.Fatalf("taskUsableHosts: %v", err)
	}
	if len(hosts) != 1 || hosts[0] != "blog.example.test" {
		t.Fatalf("hosts = %v, candidate_sqli tidak boleh ikut (state exact)", hosts)
	}
}

// --- OSINT social/platform producers (S12) ------------------------------

// social_links "social" → URL consumer mendapat URL profil sosial utuh;
// baris "none"/"error" tidak ikut.
func TestChainSocialLinksIntoURLConsumer(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "social_links", []store.ResultRow{
		{Seq: 1, Target: "https://x.com/acme", State: "social"},
		{Seq: 2, Target: "https://github.com/acme", State: "social"},
		{Seq: 3, Target: "acme.example", State: "none"},
		{Seq: 4, Target: "dead.example", State: "error"},
	})
	chain, _, err := g.chainTargetsForConsumer(context.Background(), taskID, true)
	if err != nil {
		t.Fatalf("chain: %v", err)
	}
	if len(chain) != 2 {
		t.Fatalf("chain = %+v, ingin 2 tautan sosial", chain)
	}
	if chain[0].Target != "https://github.com/acme" || chain[1].Target != "https://x.com/acme" {
		t.Fatalf("chain = %+v, URL profil harus utuh", chain)
	}
}

// telegram_lookup "channel" + "account" → keduanya chainable; state
// available/unknown/not_found tidak ikut.
func TestChainTelegramChannelAndAccount(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "telegram_lookup", []store.ResultRow{
		{Seq: 1, Target: "https://t.me/durov", State: "channel"},
		{Seq: 2, Target: "https://t.me/satoshi", State: "account"},
		{Seq: 3, Target: "freeuser", State: "available"},
		{Seq: 4, Target: "mystery", State: "unknown"},
		{Seq: 5, Target: "ab", State: "not_found"},
	})
	chain, _, err := g.chainTargetsForConsumer(context.Background(), taskID, true)
	if err != nil {
		t.Fatalf("chain: %v", err)
	}
	if len(chain) != 2 {
		t.Fatalf("chain = %+v, ingin channel + account", chain)
	}
	if chain[0].Target != "https://t.me/durov" || chain[1].Target != "https://t.me/satoshi" {
		t.Fatalf("chain = %+v", chain)
	}
}

// bluesky_profile "profile" → URL consumer mendapat URL bsky.app.
func TestChainBlueskyProfileIntoURLConsumer(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "bluesky_profile", []store.ResultRow{
		{Seq: 1, Target: "https://bsky.app/profile/jay.bsky.team", State: "profile"},
		{Seq: 2, Target: "ghost.bsky.social", State: "not_found"},
		{Seq: 3, Target: "not a handle", State: "invalid"},
	})
	chain, _, err := g.chainTargetsForConsumer(context.Background(), taskID, true)
	if err != nil {
		t.Fatalf("chain: %v", err)
	}
	if len(chain) != 1 || chain[0].Target != "https://bsky.app/profile/jay.bsky.team" {
		t.Fatalf("chain = %+v, ingin hanya state profile", chain)
	}
}

// gravatar_profile "profile" + "account" → keduanya chainable; avatar/
// not_found tidak ikut.
func TestChainGravatarProfileAndAccounts(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "gravatar_profile", []store.ResultRow{
		{Seq: 1, Target: "https://gravatar.com/beau", State: "profile"},
		{Seq: 2, Target: "https://github.com/beaulebens", State: "account"},
		{Seq: 3, Target: "x@example.test", State: "avatar"},
		{Seq: 4, Target: "y@example.test", State: "not_found"},
	})
	chain, _, err := g.chainTargetsForConsumer(context.Background(), taskID, true)
	if err != nil {
		t.Fatalf("chain: %v", err)
	}
	if len(chain) != 2 {
		t.Fatalf("chain = %+v, ingin profile + account", chain)
	}
	if chain[0].Target != "https://github.com/beaulebens" || chain[1].Target != "https://gravatar.com/beau" {
		t.Fatalf("chain = %+v", chain)
	}
}

// --- OSINT IP & infrastructure producers (S13) --------------------------

// urlscan_search "scan" → URL consumer mendapat URL asli yang pernah
// dipindai (utuh); none/error tidak ikut.
func TestChainURLScanIntoURLConsumer(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "urlscan_search", []store.ResultRow{
		{Seq: 1, Target: "https://target.example/admin", State: "scan"},
		{Seq: 2, Target: "http://target.example:8080/old.php", State: "scan"},
		{Seq: 3, Target: "other.example", State: "none"},
		{Seq: 4, Target: "dead.example", State: "error"},
	})
	chain, _, err := g.chainTargetsForConsumer(context.Background(), taskID, true)
	if err != nil {
		t.Fatalf("chain: %v", err)
	}
	if len(chain) != 2 {
		t.Fatalf("chain = %+v, ingin 2 URL scan", chain)
	}
	if chain[0].Target != "http://target.example:8080/old.php" || chain[1].Target != "https://target.example/admin" {
		t.Fatalf("chain = %+v, URL scan harus utuh (skema/port/path)", chain)
	}
}

// ripe_stat "prefix" → host consumer mendapat CIDR apa adanya — gateway
// mengekspansi CIDR saat dipakai sebagai target. Baris asn/unknown tidak
// ikut (bukan target yang bisa dipindai).
func TestChainRIPEPrefixIntoHostConsumer(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "ripe_stat", []store.ResultRow{
		{Seq: 1, Target: "AS13335", State: "asn"},
		{Seq: 2, Target: "1.1.1.0/24", State: "prefix"},
		{Seq: 3, Target: "104.16.0.0/13", State: "prefix"},
		{Seq: 4, Target: "AS999999", State: "unknown"},
		{Seq: 5, Target: "bukan-target", State: "invalid"},
	})
	hosts, err := g.taskUsableHosts(context.Background(), taskID)
	if err != nil {
		t.Fatalf("taskUsableHosts: %v", err)
	}
	if len(hosts) != 2 || hosts[0] != "1.1.1.0/24" || hosts[1] != "104.16.0.0/13" {
		t.Fatalf("hosts = %v, ingin CIDR prefix apa adanya (urut)", hosts)
	}
}

// vuln_fingerprint severity states → CVE IDs utuh ke hostlist consumer
// (cve_lookup menerimanya sebagai target hostlist).
func TestChainVulnFingerprintIntoCVELookup(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "vuln_fingerprint", []store.ResultRow{
		{Seq: 1, Target: "CVE-2023-38408", State: "critical"},
		{Seq: 2, Target: "CVE-2023-48795", State: "high"},
		{Seq: 3, Target: "CVE-2018-15473", State: "medium"},
		{Seq: 4, Target: "CVE-1999-0001", State: "low"},
		{Seq: 5, Target: "CVE-0000-0000", State: "error"},
	})
	hosts, err := g.taskUsableHosts(context.Background(), taskID)
	if err != nil {
		t.Fatalf("taskUsableHosts: %v", err)
	}
	want := []string{"CVE-1999-0001", "CVE-2018-15473", "CVE-2023-38408", "CVE-2023-48795"}
	if strings.Join(hosts, "|") != strings.Join(want, "|") {
		t.Fatalf("hosts = %v, ingin %v (severity states, CVE utuh)", hosts, want)
	}
}

// cve_lookup severity states (termasuk unknown) → CVE IDs utuh ke
// hostlist consumer (exploit_intel menerimanya sebagai target hostlist).
func TestChainCVELookupIntoExploitIntel(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "cve_lookup", []store.ResultRow{
		{Seq: 1, Target: "CVE-2021-44228", State: "critical"},
		{Seq: 2, Target: "CVE-2023-48795", State: "high"},
		{Seq: 3, Target: "CVE-2018-15473", State: "medium"},
		{Seq: 4, Target: "CVE-1999-0001", State: "low"},
		{Seq: 5, Target: "CVE-2024-3094", State: "unknown"},
		{Seq: 6, Target: "CVE-2020-9999", State: "rejected"},
		{Seq: 7, Target: "CVE-2020-9998", State: "not_found"},
		{Seq: 8, Target: "CVE-2020-9997", State: "error"},
		{Seq: 9, Target: "bukan-cve", State: "invalid"},
	})
	hosts, err := g.taskUsableHosts(context.Background(), taskID)
	if err != nil {
		t.Fatalf("taskUsableHosts: %v", err)
	}
	want := []string{"CVE-1999-0001", "CVE-2018-15473", "CVE-2021-44228", "CVE-2023-48795", "CVE-2024-3094"}
	if strings.Join(hosts, "|") != strings.Join(want, "|") {
		t.Fatalf("hosts = %v, ingin %v (severity states + unknown, CVE utuh)", hosts, want)
	}
}

// blocklist_check "listed" → host consumer mendapat IP listed saja.
func TestChainBlocklistListedIntoHostConsumer(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "blocklist_check", []store.ResultRow{
		{Seq: 1, Target: "45.155.205.233", State: "listed"},
		{Seq: 2, Target: "185.220.101.1", State: "listed"},
		{Seq: 3, Target: "9.9.9.9", State: "clean"},
		{Seq: 4, Target: "10.0.0.1", State: "private"},
		{Seq: 5, Target: "bukan-ip", State: "invalid"},
	})
	hosts, err := g.taskUsableHosts(context.Background(), taskID)
	if err != nil {
		t.Fatalf("taskUsableHosts: %v", err)
	}
	if len(hosts) != 2 || hosts[0] != "185.220.101.1" || hosts[1] != "45.155.205.233" {
		t.Fatalf("hosts = %v, ingin hanya state listed", hosts)
	}
}

// robtex_intel "pdns" → host consumer mendapat hostname/IP hasil PDNS.
func TestChainRobtexPDNSIntoHostConsumer(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "robtex_intel", []store.ResultRow{
		{Seq: 1, Target: "cloudflare-dns.com", State: "pdns"},
		{Seq: 2, Target: "93.184.216.34", State: "pdns"},
		{Seq: 3, Target: "1.1.1.1", State: "as"},
		{Seq: 4, Target: "example.com", State: "none"},
		{Seq: 5, Target: "dead.example", State: "error"},
	})
	hosts, err := g.taskUsableHosts(context.Background(), taskID)
	if err != nil {
		t.Fatalf("taskUsableHosts: %v", err)
	}
	if len(hosts) != 2 || hosts[0] != "93.184.216.34" || hosts[1] != "cloudflare-dns.com" {
		t.Fatalf("hosts = %v, ingin hanya state pdns (urut)", hosts)
	}
}

// --- OSINT profiling & identity producers (S16) -------------------------

// keybase_lookup "proof" → URL consumer mendapat URL proof utuh;
// "account" (mode domain) → host consumer mendapat username Keybase.
func TestChainKeybaseProofAndAccount(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "keybase_lookup", []store.ResultRow{
		{Seq: 1, Target: "https://gist.github.com/chriscoyne/abc", State: "proof"},
		{Seq: 2, Target: "https://twitter.com/chriscoyne/status/123", State: "proof"},
		{Seq: 3, Target: "alice", State: "account"},
		{Seq: 4, Target: "chriscoyne.com", State: "accounts"},
		{Seq: 5, Target: "ghost", State: "not_found"},
		{Seq: 6, Target: "bad target", State: "invalid"},
		{Seq: 7, Target: "dead", State: "error"},
	})

	chain, _, err := g.chainTargetsForConsumer(context.Background(), taskID, true)
	if err != nil {
		t.Fatalf("chain: %v", err)
	}
	if len(chain) != 3 {
		t.Fatalf("chain = %+v, ingin 2 proof + 1 account", chain)
	}
	// Urut target ASC: "alice" (jadi http://alice) dulu, lalu URL proof.
	if chain[0].Target != "http://alice" ||
		chain[1].Target != "https://gist.github.com/chriscoyne/abc" ||
		chain[2].Target != "https://twitter.com/chriscoyne/status/123" {
		t.Fatalf("chain = %+v, URL proof harus utuh", chain)
	}

	hosts, err := g.taskUsableHosts(context.Background(), taskID)
	if err != nil {
		t.Fatalf("taskUsableHosts: %v", err)
	}
	if len(hosts) != 3 || hosts[0] != "alice" || hosts[1] != "gist.github.com" || hosts[2] != "twitter.com" {
		t.Fatalf("hosts = %v", hosts)
	}
}

// gitlab_profile "project" → URL consumer mendapat URL project utuh.
func TestChainGitlabProject(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "gitlab_profile", []store.ResultRow{
		{Seq: 1, Target: "alice", State: "profile"},
		{Seq: 2, Target: "https://gitlab.com/alice/tool", State: "project"},
		{Seq: 3, Target: "https://gitlab.com/alice/lib", State: "project"},
		{Seq: 4, Target: "ghost", State: "not_found"},
	})
	chain, _, err := g.chainTargetsForConsumer(context.Background(), taskID, true)
	if err != nil {
		t.Fatalf("chain: %v", err)
	}
	if len(chain) != 2 {
		t.Fatalf("chain = %+v, ingin 2 project", chain)
	}
	if chain[0].Target != "https://gitlab.com/alice/lib" || chain[1].Target != "https://gitlab.com/alice/tool" {
		t.Fatalf("chain = %+v", chain)
	}
}

// dockerhub_profile "repo" → URL consumer mendapat URL repo Docker Hub.
func TestChainDockerhubRepo(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "dockerhub_profile", []store.ResultRow{
		{Seq: 1, Target: "tianon", State: "profile"},
		{Seq: 2, Target: "https://hub.docker.com/r/tianon/high", State: "repo"},
		{Seq: 3, Target: "ghost", State: "not_found"},
	})
	chain, _, err := g.chainTargetsForConsumer(context.Background(), taskID, true)
	if err != nil {
		t.Fatalf("chain: %v", err)
	}
	if len(chain) != 1 || chain[0].Target != "https://hub.docker.com/r/tianon/high" {
		t.Fatalf("chain = %+v, ingin hanya state repo", chain)
	}
}

// devto_profile "article" → URL consumer mendapat URL artikel utuh.
func TestChainDevtoArticle(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "devto_profile", []store.ResultRow{
		{Seq: 1, Target: "ben", State: "profile"},
		{Seq: 2, Target: "https://dev.to/ben/first-post", State: "article"},
		{Seq: 3, Target: "ghost", State: "not_found"},
	})
	chain, _, err := g.chainTargetsForConsumer(context.Background(), taskID, true)
	if err != nil {
		t.Fatalf("chain: %v", err)
	}
	if len(chain) != 1 || chain[0].Target != "https://dev.to/ben/first-post" {
		t.Fatalf("chain = %+v, ingin hanya state article", chain)
	}
}

// hackernews_profile "story" + "comment" → URL consumer mendapat URL
// item HN utuh.
func TestChainHackernewsStoriesAndComments(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "hackernews_profile", []store.ResultRow{
		{Seq: 1, Target: "pg", State: "profile"},
		{Seq: 2, Target: "https://news.ycombinator.com/item?id=1001", State: "story"},
		{Seq: 3, Target: "https://news.ycombinator.com/item?id=2001", State: "comment"},
		{Seq: 4, Target: "ghost", State: "not_found"},
		{Seq: 5, Target: "dead", State: "error"},
	})
	chain, _, err := g.chainTargetsForConsumer(context.Background(), taskID, true)
	if err != nil {
		t.Fatalf("chain: %v", err)
	}
	if len(chain) != 2 {
		t.Fatalf("chain = %+v, ingin story + comment", chain)
	}
	if chain[0].Target != "https://news.ycombinator.com/item?id=1001" ||
		chain[1].Target != "https://news.ycombinator.com/item?id=2001" {
		t.Fatalf("chain = %+v", chain)
	}
}

// mastodon_profile "link" → URL consumer mendapat URL tautan terverifikasi.
func TestChainMastodonLink(t *testing.T) {
	registerOSINTChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "mastodon_profile", []store.ResultRow{
		{Seq: 1, Target: "Gargron", State: "profile"},
		{Seq: 2, Target: "https://github.com/Gargron", State: "link"},
		{Seq: 3, Target: "https://eugenrochko.com", State: "link"},
		{Seq: 4, Target: "ghost", State: "not_found"},
		{Seq: 5, Target: "bukan akun!", State: "invalid"},
	})
	chain, _, err := g.chainTargetsForConsumer(context.Background(), taskID, true)
	if err != nil {
		t.Fatalf("chain: %v", err)
	}
	if len(chain) != 2 {
		t.Fatalf("chain = %+v, ingin 2 link", chain)
	}
	if chain[0].Target != "https://eugenrochko.com" || chain[1].Target != "https://github.com/Gargron" {
		t.Fatalf("chain = %+v", chain)
	}
}
