package agent

// Tabel chaining — SATU SUMBER KEBENARAN (spec #80 retro, ticket #84):
// dulu berupa prosa yang diketik tangan di SystemPrompt, dan integrasi
// tool baru ke daftar ini terlewat tiga kali (template_scan, _
// delivery_fetch, privesc_verify) sebelum review menangkapnya. Sekarang
// data + renderer, dengan TestChainStatesDocumented menegakkan bahwa
// setiap tool ber-ChainStates di registry punya entri di sini.
//
// Urutan entries = urutan tampil di prompt (dikelompokkan per family).
// States harus SETARA dengan manifest ChainStates tool-nya
// (TestChainStatesDocumented menegakkan dua arah).

import "strings"

// ChainEntry satu produsen chainable: nama tool + state baris yang
// boleh dirujuk konsumen via task:<id>.
type ChainEntry struct {
	Tool   string
	States []string
}

// ChainTable daftar produsen chainable, terurut sesuai tampilan prompt.
var ChainTable = []ChainEntry{
	{Tool: "discover_hosts", States: []string{"live"}},
	{Tool: "port_scan", States: []string{"open"}},
	{Tool: "web_fuzz", States: []string{"found"}},
	{Tool: "http_probe", States: []string{"responded"}},
	{Tool: "web_vuln_probe", States: []string{"candidate*"}},
	{Tool: "service_banner", States: []string{"banner"}},
	{Tool: "whois_lookup", States: []string{"registered"}},
	{Tool: "dns_records", States: []string{"resolved"}},
	{Tool: "cert_transparency", States: []string{"subdomain"}},
	{Tool: "username_profile", States: []string{"account"}},
	{Tool: "email_osint", States: []string{"custom_domain"}},
	{Tool: "web_search", States: []string{"result"}},
	{Tool: "github_profile", States: []string{"repo"}},
	{Tool: "wayback_urls", States: []string{"url"}},
	{Tool: "subdomain_takeover", States: []string{"candidate", "dangling"}},
	{Tool: "ip_geo", States: []string{"located"}},
	{Tool: "social_links", States: []string{"social"}},
	{Tool: "telegram_lookup", States: []string{"channel", "account"}},
	{Tool: "bluesky_profile", States: []string{"profile"}},
	{Tool: "gravatar_profile", States: []string{"profile", "account"}},
	{Tool: "urlscan_search", States: []string{"scan"}},
	{Tool: "ripe_stat", States: []string{"prefix"}},
	{Tool: "vuln_fingerprint", States: []string{"critical", "high", "medium", "low"}},
	{Tool: "cve_lookup", States: []string{"critical", "high", "medium", "low", "unknown"}},
	{Tool: "blocklist_check", States: []string{"listed"}},
	{Tool: "robtex_intel", States: []string{"pdns"}},
	{Tool: "keybase_lookup", States: []string{"proof", "account"}},
	{Tool: "gitlab_profile", States: []string{"project"}},
	{Tool: "dockerhub_profile", States: []string{"repo"}},
	{Tool: "devto_profile", States: []string{"article"}},
	{Tool: "hackernews_profile", States: []string{"story", "comment"}},
	{Tool: "mastodon_profile", States: []string{"link"}},
	{Tool: "js_analyze", States: []string{"endpoint"}},
	{Tool: "param_mine", States: []string{"candidate"}},
	{Tool: "hash_crack", States: []string{"cracked"}},
	{Tool: "sql_inject", States: []string{"confirmed", "metadata"}},
	{Tool: "command_inject", States: []string{"confirmed", "cmd_output"}},
	{Tool: "lfi_read", States: []string{"confirmed", "file_read"}},
	{Tool: "ssti_eval", States: []string{"confirmed", "engine"}},
	{Tool: "ssrf_fetch", States: []string{"confirmed", "redirect_only"}},
	{Tool: "rce_exec", States: []string{"confirmed", "cmd_output"}},
	{Tool: "cve_poc", States: []string{"confirmed"}},
	{Tool: "xxe_verify", States: []string{"confirmed", "file_read"}},
	{Tool: "nosql_inject", States: []string{"confirmed"}},
	{Tool: "ldap_inject", States: []string{"confirmed"}},
	{Tool: "jwt_audit", States: []string{"confirmed"}},
	{Tool: "php_session_uaf", States: []string{"confirmed", "cmd_output"}},
	{Tool: "forminator_upload", States: []string{"confirmed", "write_confirmed", "cmd_output"}},
	{Tool: "mainwp_register", States: []string{"confirmed", "admin_session"}},
	{Tool: "nextjs_middleware_bypass", States: []string{"confirmed", "bypass"}},
	{Tool: "vite_fs_bypass", States: []string{"confirmed", "file_read"}},
	{Tool: "n8n_form_file_read", States: []string{"confirmed", "file_read"}},
	{Tool: "grafana_path_traversal", States: []string{"confirmed", "file_read"}},
	{Tool: "node_brotli_trigger", States: []string{"confirmed"}},
	{Tool: "template_scan", States: []string{"confirmed"}},
	{Tool: "beacon_simulate", States: []string{"beacon_ok"}},
	{Tool: "delivery_fetch", States: []string{"fetched_ok"}},
	{Tool: "privesc_linux", States: []string{"discovered", "exploitable"}},
	{Tool: "privesc_windows", States: []string{"discovered", "exploitable"}},
	{Tool: "privesc_verify", States: []string{"exploitable"}},
}

// RenderChainTable merender daftar produsen chainable untuk rule 7
// prompt sistem — data dari ChainTable, bukan prosa ketikan tangan.
func RenderChainTable() string {
	parts := make([]string, 0, len(ChainTable))
	for _, e := range ChainTable {
		parts = append(parts, e.Tool+" ("+strings.Join(e.States, ", ")+")")
	}
	return strings.Join(parts, ", ")
}
