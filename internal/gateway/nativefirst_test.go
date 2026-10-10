package gateway

import (
	"context"
	"strings"
	"testing"

	"agent1337/internal/audit"
)

// auditOutcomes mengembalikan seluruh outcome untuk satu event, supaya test
// bisa memeriksa bahwa keputusan native-first benar-benar terekam.
func auditOutcomes(t *testing.T, g *Gateway, event string) []string {
	t.Helper()
	rows, err := g.db.Query(`SELECT outcome FROM audit WHERE event = ? ORDER BY ts`, event)
	if err != nil {
		t.Fatalf("query audit: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var o string
		if err := rows.Scan(&o); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out = append(out, o)
	}
	return out
}

// Kasus 1: perintah yang punya padanan native ditolak, dan penolakannya
// menunjuk tool yang benar.
func TestNativeFirstRejectsAndSuggests(t *testing.T) {
	registerShellRun()
	g := newTestGateway(t)

	cases := []struct {
		command string
		want    string
	}{
		{"nmap -sV 10.0.0.1", "port_scan"},
		{"ffuf -u https://x/FUZZ -w list.txt", "web_fuzz"},
		{"dig axfr example.com", "dns_axfr"},
		{"dig example.com A", "dns_records"},
		{"whois example.com", "whois_lookup"},
		{"exiftool photo.jpg", "metadata_extract"},
		{"theHarvester -d example.com -b all", "email_osint"},
		{"holehe user@example.com", "email_osint"},
		{"sherlock alice", "username_profile"},
		{"socialscan alice@example.com", "username_profile"},
		{"waybackurls example.com", "wayback_urls"},
		{"subjack -w hosts.txt -t 100", "subdomain_takeover"},
		{"phoneinfoga scan -n \"+628123456789\"", "phone_intel"},
		{"geoiplookup 8.8.8.8", "ip_geo"},
		{"shodan host 8.8.8.8", "shodan_internetdb"},
		{"curl -I https://x", "http_probe"},
		{"openssl s_client -connect x:443 -showcerts", "tls_inspect"},
	}
	for _, c := range cases {
		res := g.Execute(context.Background(), "shell_run",
			map[string]any{"command": c.command}, newTestConv(t, g), nil)
		if res.Status != "rejected" {
			t.Errorf("Execute(%q).Status = %q, ingin rejected", c.command, res.Status)
			continue
		}
		if !strings.Contains(res.Error, c.want) {
			t.Errorf("Execute(%q) tidak menyarankan %q: %s", c.command, c.want, res.Error)
		}
	}

	// Penolakan harus tercatat sebagai redirect, bukan approve.
	if got := auditOutcomes(t, g, string(auditEventNativeRedirect)); len(got) != len(cases) {
		t.Errorf("audit shell.native_redirect = %d baris, ingin %d", len(got), len(cases))
	}
	for _, o := range auditOutcomes(t, g, auditEventNativeRedirect) {
		if o != "rejected" {
			t.Errorf("outcome redirect = %q, ingin rejected", o)
		}
	}
}

// Kasus 2: user menyalakan override lewat Settings, perintah berjalan, dan
// keputusan itu terekam sebagai bypass.
func TestNativeFirstUserOverrideIsAudited(t *testing.T) {
	registerShellRun()
	g := newTestGateway(t)
	ctx := context.Background()

	if err := g.db.SetSetting(ctx, SettingNativeBypass, "true"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}

	// `nmap` memicu redirection tanpa risiko tinggi, jadi begitu override
	// menyala perintahnya langsung dieksekusi.
	res := g.Execute(ctx, "shell_run",
		map[string]any{"command": "nmap --version"}, newTestConv(t, g), nil)
	if res.Status == "rejected" {
		t.Fatalf("override aktif tapi perintah tetap ditolak: %s", res.Error)
	}
	if res.Status != "ok" {
		t.Errorf("Status = %q, ingin ok (perintah berisiko rendah)", res.Status)
	}

	// `sudo` memicu level high, jadi override TIDAK boleh melewati gate
	// risiko: ia hanya melewati redirection native-first. Perintahnya
	// dipilih yang tidak merusak apa pun kalau sampai bocor ke eksekusi.
	res = g.Execute(ctx, "shell_run",
		map[string]any{"command": "sudo -n true"}, newTestConv(t, g), nil)
	if res.Status != "pending_confirmation" {
		t.Errorf("Status = %q, ingin pending_confirmation (tetap lewat gate risiko)", res.Status)
	}

	got := auditOutcomes(t, g, auditEventNativeOverride)
	if len(got) != 1 || got[0] != "bypassed" {
		t.Errorf("audit shell.native_override = %v, ingin satu baris outcome=bypassed", got)
	}
}

// Kasus 3: perintah majemuk dan perintah tanpa padanan native harus tetap
// sampai ke gate risiko, tidak dicadangkan native-first.
func TestNativeFirstDoesNotInterceptLegitimateShell(t *testing.T) {
	registerShellRun()
	g := newTestGateway(t)
	ctx := context.Background()

	pass := []struct {
		why     string
		command string
	}{
		{"pipeline", "curl -I https://x | grep nginx"},
		{"chaining", "ffuf -u https://x/FUZZ -w l.txt && echo done"},
		{"redirect", "nmap -oN out.txt 10.0.0.1 > /dev/null"},
		{"binary as argument", "echo nmap"},
		{"unrelated command", "cat /etc/hosts"},
		{"nc without -z", "nc 10.0.0.1 9000"},
		{"shodan search has no native equivalent", "shodan search apache"},
		{"shodan scan is an active scan", "shodan scan submit 10.0.0.1"},
	}
	for _, c := range pass {
		res := g.Execute(ctx, "shell_run",
			map[string]any{"command": c.command}, newTestConv(t, g), nil)
		if res.Status == "rejected" && strings.Contains(res.Error, "tool native") {
			t.Errorf("Execute(%q) [%s] dicadangkan native-first: %s", c.command, c.why, res.Error)
		}
	}
	if got := auditOutcomes(t, g, auditEventNativeRedirect); len(got) != 0 {
		t.Errorf("ada %d redirect terAudit untuk perintah yang seharusnya lolos: %v", len(got), got)
	}
}

// Default-nya MATI: tanpa setting, redirection berlaku. Ini yang menjaga
// gate tetap berguna bagi agent yang tidak disiplin.
func TestNativeFirstDefaultsToEnforcing(t *testing.T) {
	registerShellRun()
	g := newTestGateway(t)
	ctx := context.Background()

	for _, v := range []string{"", "false", "0", "no", "off", "OFF", "  "} {
		if err := g.db.SetSetting(ctx, SettingNativeBypass, v); err != nil {
			t.Fatalf("SetSetting: %v", err)
		}
		if g.nativeBypassEnabled(ctx) {
			t.Errorf("setting %q dianggap override aktif", v)
		}
	}
	for _, v := range []string{"true", "1", "yes", "on", "TRUE", " True "} {
		if err := g.db.SetSetting(ctx, SettingNativeBypass, v); err != nil {
			t.Fatalf("SetSetting: %v", err)
		}
		if !g.nativeBypassEnabled(ctx) {
			t.Errorf("setting %q tidak dianggap override aktif", v)
		}
	}
}

// Bentuk yang BENAR-BENAR ditulis frontend adalah JSON: saveSettings()
// mengirim JSON.stringify("true"), jadi yang tersimpan di DB adalah
// `"true"` DENGAN tanda kutip. Kalau parser hanya membandingkan teks polos,
// toggle di UI akan tersimpan tapi tidak pernah berefek — bug senyap yang
// hanya muncul di aplikasi nyata, bukan di test yang menulis "true" mentah.
func TestNativeFirstParsesJSONEncodedSetting(t *testing.T) {
	registerShellRun()
	g := newTestGateway(t)
	ctx := context.Background()

	cases := []struct {
		stored string
		want   bool
	}{
		{`"true"`, true}, // JSON string — bentuk dari saveSettings()
		{`"1"`, true},
		{`"on"`, true},
		{`true`, true}, // JSON boolean
		{`"false"`, false},
		{`false`, false},
		{`"nonsense"`, false},
		{`""`, false},
		{`{}`, false},
	}
	for _, c := range cases {
		if err := g.db.SetSetting(ctx, SettingNativeBypass, c.stored); err != nil {
			t.Fatalf("SetSetting(%q): %v", c.stored, err)
		}
		if got := g.nativeBypassEnabled(ctx); got != c.want {
			t.Errorf("parseSettingBool(%q) = %v, ingin %v", c.stored, got, c.want)
		}
	}
}

// TestNativeFirstOverrideEndToEndViaJSON menutup jalur yang paling mungkin
// dipakai user: toggle UI -> SettingsSave -> gateway.
func TestNativeFirstOverrideEndToEndViaJSON(t *testing.T) {
	registerShellRun()
	g := newTestGateway(t)
	ctx := context.Background()

	// Sebelum override: ditolak.
	if res := g.Execute(ctx, "shell_run",
		map[string]any{"command": "nmap -sV 10.0.0.1"}, newTestConv(t, g), nil); res.Status != "rejected" {
		t.Fatalf("sebelum override harus ditolak, dapat %q", res.Status)
	}

	// Tulis persis seperti yang dikirim frontend.
	if err := g.db.SetSetting(ctx, SettingNativeBypass, `"true"`); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}

	res := g.Execute(ctx, "shell_run",
		map[string]any{"command": "nmap -sV 10.0.0.1"}, newTestConv(t, g), nil)
	if res.Status == "rejected" {
		t.Errorf("override JSON tidak dibaca: %s", res.Error)
	}
	if got := auditOutcomes(t, g, auditEventNativeOverride); len(got) != 1 || got[0] != "bypassed" {
		t.Errorf("audit override = %v, ingin satu baris bypassed", got)
	}
}

// Mutasi: mematikan applyNativeFirst harus membuat test penolakan gagal.
func TestNativeFirstIsNotSilentlySkipped(t *testing.T) {
	registerShellRun()
	g := newTestGateway(t)
	ctx := context.Background()

	res := g.Execute(ctx, "shell_run", map[string]any{"command": "nmap 10.0.0.1"}, newTestConv(t, g), nil)
	if res.Status != "rejected" {
		t.Fatalf("nmap tidak ditolak: %+v", res)
	}
	// Nyalakan override: harus lolos ke gate, bukan tetap ditolak.
	if err := g.db.SetSetting(ctx, SettingNativeBypass, "1"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	res = g.Execute(ctx, "shell_run", map[string]any{"command": "nmap 10.0.0.1"}, newTestConv(t, g), nil)
	if res.Status == "rejected" && strings.Contains(res.Error, "tool native") {
		t.Errorf("override tidak mengubah perilaku: %s", res.Error)
	}
}

// Tool tanpa hook NativeFirst tidak boleh tersentuh sama sekali.
func TestNativeFirstNoOpForOtherTools(t *testing.T) {
	registerDiscoverHosts()
	g := newTestGateway(t)
	res := g.Execute(context.Background(), "discover_hosts",
		map[string]any{"targets": "127.0.0.1"}, newTestConv(t, g), nil)
	if res.Status == "rejected" && strings.Contains(res.Error, "tool native") {
		t.Errorf("tool biasa ikut kena redirection: %s", res.Error)
	}
}

// Alias supaya test tidak mengetik string event yang salah.
const (
	auditEventNativeRedirect = string(audit.EventShellNativeRedirect)
	auditEventNativeOverride = string(audit.EventShellNativeOverride)
)
