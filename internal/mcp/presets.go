package mcp

import (
	"sort"
)

// Preset adalah cetak biru ServerConfig untuk aplikasi MCP yang umum,
// dipasang satu klik dari Settings. Katalog ini dikompilasi ke dalam
// binary dengan sengaja (bukan diambil dari remote): preset membawa
// override risiko yang menentukan tool mana yang melewati confirmation
// gate, dan keputusan itu harus bisa direview di kode, bukan diam-diam
// diubah dari jaringan.
type Preset struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	// Category untuk badge di UI ("web", "sast", "browser", ...).
	Category string `json:"category"`
	// Requires menjelaskan prasyarat yang TIDAK bisa dipasang tombol
	// install: aplikasi tujuan harus sudah berjalan (Burp), CLI harus
	// sudah ada di PATH (semgrep), dan sebagainya.
	Requires string       `json:"requires"`
	Docs     string       `json:"docs,omitempty"`
	Server   ServerConfig `json:"server"`
}

// catalog adalah sumber tunggal daftar preset. Aturan isinya:
//   - Server.Enabled selalu false: preset dipasang TIDAK aktif sampai
//     probe koneksi berhasil — server yang aktif tapi mati tetap
//     menawarkan tool-nya ke model, dan tool itu akan gagal di tengah
//     giliran.
//   - Kunci map Risk WAJIB nama tool penuh bentuk ToolName
//     (mcp_<server>__<tool>) — bentuk itulah yang dicari RiskLevel.
//   - Tool yang mengirim traffic ke target pihak ketua (request,
//     intruder, repeater) dinaikkan ke high supaya confirmation gate
//     yang sudah ada yang memutuskan, bukan mode otonomi.
var catalog = []Preset{
	{
		ID:          "burp_suite",
		Title:       "Burp Suite",
		Description: "Connect Burp Suite to the workspace.",
		Category:    "web",
		Requires:    "Burp Suite with the official MCP Server extension enabled.",
		Docs:        "https://portswigger.net/bappstore/9952290f04ed4f628e624d0aa9dccebc",
		Server: ServerConfig{
			Name:      "burp_suite",
			Transport: TransportSSE,
			URL:       "http://127.0.0.1:9876",
			TimeoutS:  120,
			Risk: map[string]string{
				// Traffic keluar ke target: satu keputusan user per aksi.
				"mcp_burp_suite__send_http1_request":        "high",
				"mcp_burp_suite__send_http2_request":        "high",
				"mcp_burp_suite__send_to_intruder":          "high",
				"mcp_burp_suite__create_repeater_tab":       "high",
				"mcp_burp_suite__create_repeater_tab_http2": "high",
				// Pembacaan history/issue dan helper murni lokal.
				"mcp_burp_suite__get_proxy_http_history":            "low",
				"mcp_burp_suite__get_proxy_http_history_regex":      "low",
				"mcp_burp_suite__get_proxy_websocket_history":       "low",
				"mcp_burp_suite__get_proxy_websocket_history_regex": "low",
				"mcp_burp_suite__get_organizer_items":               "low",
				"mcp_burp_suite__get_organizer_items_regex":         "low",
				"mcp_burp_suite__get_scanner_issues":                "low",
				"mcp_burp_suite__get_collaborator_interactions":     "low",
				"mcp_burp_suite__generate_collaborator_payload":     "low",
				"mcp_burp_suite__output_project_options":            "low",
				"mcp_burp_suite__output_user_options":               "low",
				"mcp_burp_suite__get_active_editor_contents":        "low",
				"mcp_burp_suite__url_encode":                        "low",
				"mcp_burp_suite__url_decode":                        "low",
				"mcp_burp_suite__base64_encode":                     "low",
				"mcp_burp_suite__base64_decode":                     "low",
				"mcp_burp_suite__generate_random_string":            "low",
				// set_* (options, intercept state, editor) dibiarkan
				// default medium: mengubah kondisi Burp lokal, bukan
				// mengirim traffic ke target.
			},
		},
	},
	{
		ID:          "semgrep",
		Title:       "Semgrep",
		Description: "Review code findings and rules with Semgrep.",
		Category:    "sast",
		Requires:    "Semgrep CLI on PATH.",
		Docs:        "https://github.com/semgrep/semgrep",
		Server: ServerConfig{
			Name:    "semgrep",
			Command: "semgrep",
			Args:    []string{"mcp"},
		},
	},
	{
		ID:          "playwright",
		Title:       "Playwright",
		Description: "Use a browser session for application testing.",
		Category:    "browser",
		Requires:    "Node.js, npx and a Playwright browser.",
		Docs:        "https://github.com/microsoft/playwright-mcp",
		Server: ServerConfig{
			Name:     "playwright",
			Command:  "npx",
			Args:     []string{"-y", "@playwright/mcp@latest"},
			TimeoutS: 180,
		},
	},
	{
		ID:          "nmap",
		Title:       "Nmap",
		Description: "Connect the local Nmap integration.",
		Category:    "recon",
		Requires:    "Nmap, Node.js and npx.",
		Docs:        "https://github.com/PhialsBasement/nmap-mcp-server",
		Server: ServerConfig{
			Name:     "nmap",
			Command:  "npx",
			Args:     []string{"-y", "mcp-nmap-server"},
			TimeoutS: 300,
		},
	},
	{
		ID:          "github_remote",
		Title:       "GitHub (official remote)",
		Description: "Access repositories, issues and pull requests through GitHub’s hosted service.",
		Category:    "code",
		Requires:    "A scoped GitHub token in the Authorization header.",
		Docs:        "https://github.com/github/github-mcp-server",
		Server: ServerConfig{
			Name:      "github_remote",
			Transport: TransportHTTP,
			URL:       "https://api.githubcopilot.com/mcp/",
			TimeoutS:  120,
		},
	},
	{
		ID:          "shodan",
		Title:       "Shodan",
		Description: "Connect the Shodan API. Some requests use account credits.",
		Category:    "recon",
		Requires:    "Node.js, npx and the server environment variable SHODAN_API_KEY.",
		Docs:        "https://github.com/Cyreslab-AI/shodan-mcp-server",
		Server: ServerConfig{
			Name:     "shodan",
			Command:  "npx",
			Args:     []string{"-y", "@iflow-mcp/mcp-shodan-server@0.2.0"},
			TimeoutS: 60,
			Risk: map[string]string{
				// Query baca-saja ke Shodan (pihak ketiga, memakai kredit
				// user) — tidak menyentuh target; setara history Burp.
				"mcp_shodan__get_host_info":       "low",
				"mcp_shodan__get_host_count":      "low",
				"mcp_shodan__search_shodan":       "low",
				"mcp_shodan__search_iot_devices":  "low",
				"mcp_shodan__get_ssl_info":        "low",
				"mcp_shodan__get_domain_info":     "low",
				"mcp_shodan__get_dns_resolve":     "low",
				"mcp_shodan__get_dns_reverse":     "low",
				"mcp_shodan__list_search_facets":  "low",
				"mcp_shodan__list_search_filters": "low",
				"mcp_shodan__parse_search_tokens": "low",
				"mcp_shodan__get_cve_info":        "low",
				"mcp_shodan__search_cves":         "low",
				"mcp_shodan__get_cpes":            "low",
				"mcp_shodan__get_newest_cves":     "low",
				"mcp_shodan__get_kev_cves":        "low",
				"mcp_shodan__get_cves_by_epss":    "low",
				"mcp_shodan__get_internetdb_host": "low",
				"mcp_shodan__get_api_info":        "low",
				// create_* (network alert, notifier) dibiarkan default
				// medium: mengubah kondisi akun Shodan user.
			},
		},
	},
	{
		ID:          "censys_platform",
		Title:       "Censys Platform (official remote)",
		Description: "Connect the hosted Censys Platform service. Requests use account credits.",
		Category:    "recon",
		Requires:    "A Censys Platform token and organization ID, or OAuth.",
		Docs:        "https://docs.censys.com/docs/platform-mcp-server",
		Server: ServerConfig{
			Name:      "censys_platform",
			Transport: TransportHTTP,
			URL:       "https://mcp.platform.censys.io/platform/mcp/",
			TimeoutS:  120,
			// Tanpa risk map: semua tool-nya query berbayar — default
			// medium (gate di cautious) sudah jujur; tidak ada tool
			// yang menyentuh target user.
		},
	},
	{
		ID:          "ghidra",
		Title:       "Ghidra (GhidraMCP)",
		Description: "Inspect the open project in Ghidra.",
		Category:    "re",
		Requires:    "Ghidra with GhidraMCP active. Set the absolute path to the local bridge script.",
		Docs:        "https://github.com/LaurieWired/GhidraMCP",
		Server: ServerConfig{
			Name:     "ghidra",
			Command:  "python3",
			Args:     []string{"/path/to/bridge_mcp_ghidra.py"},
			TimeoutS: 120,
		},
	},
}

// Catalog mengembalikan salinan katalog preset, terurut judul. Salinan:
// pemanggil (binding/UI) tidak boleh bisa memutasi katalog process-wide.
func Catalog() []Preset {
	out := make([]Preset, len(catalog))
	copy(out, catalog)
	sort.Slice(out, func(i, j int) bool { return out[i].Title < out[j].Title })
	return out
}

// PresetByID mencari preset menurut id katalog.
func PresetByID(id string) (Preset, bool) {
	for _, p := range catalog {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}
