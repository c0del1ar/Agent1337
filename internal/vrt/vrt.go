// Package vrt memetakan temuan ke Bugcrowd Vulnerability Rating
// Taxonomy (VRT). Korpus vrt.json adalah salinan verbatim dari
// bugcrowd/vulnerability-rating-taxonomy (Apache-2.0, lihat
// LICENSE-vrt.txt) — di-embed supaya pemetaan bekerja offline dan
// versinya ter-review seperti korpus tool lain (pola nuclei/CVE KB).
//
// ID VRT adalah path bertitik dari kategori ke varian, mis.
// "server_side_injection.sql_injection". Node induk (kategori/
// subkategori) punya Priority 0 = belum dinilai — pilih anaknya.
// Priority 1..5 = P1..P5; varian ber-priority null (kasus per kasus)
// juga tersimpan sebagai 0.
package vrt

import (
	_ "embed"
	"encoding/json"
	"sort"
	"strings"
	"sync"
)

//go:embed vrt.json
var rawVRT string

// Node satu node taksonomi (induk atau varian).
type Node struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Priority int    `json:"priority"` // 0 = belum dinilai / pilih anak
	Type     string `json:"type"`     // category | subcategory | variant
}

var (
	once   sync.Once
	byID   map[string]Node
	leaves []Node
	date   string
)

func load() {
	once.Do(func() {
		var doc struct {
			Metadata struct {
				ReleaseDate string `json:"release_date"`
			} `json:"metadata"`
			Content []vrtRaw `json:"content"`
		}
		byID = map[string]Node{}
		if err := json.Unmarshal([]byte(rawVRT), &doc); err != nil {
			return // korpus embed tidak pernah rusak; skip = lookup kosong
		}
		date = doc.Metadata.ReleaseDate
		var walk func(nodes []vrtRaw, prefix string)
		walk = func(nodes []vrtRaw, prefix string) {
			for _, n := range nodes {
				id := prefix + n.ID
				node := Node{ID: id, Name: n.Name, Priority: n.Priority, Type: n.Type}
				byID[id] = node
				if len(n.Children) == 0 {
					leaves = append(leaves, node)
				}
				walk(n.Children, id+".")
			}
		}
		walk(doc.Content, "")
		sort.Slice(leaves, func(i, j int) bool { return leaves[i].ID < leaves[j].ID })
	})
}

type vrtRaw struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Type     string   `json:"type"`
	Priority int      `json:"priority"`
	Children []vrtRaw `json:"children"`
}

// Lookup satu node by id (induk atau varian).
func Lookup(id string) (Node, bool) {
	load()
	n, ok := byID[id]
	return n, ok
}

// Leaves semua varian (node tanpa anak), urut id.
func Leaves() []Node {
	load()
	return leaves
}

// ReleaseDate tanggal rilis korpus (string ISO apa adanya).
func ReleaseDate() string {
	load()
	return date
}

// suggest memetakan nama tool (+ state opsional, mis.
// "web_vuln_probe.candidate_sqli") ke node VRT yang paling mungkin,
// paling mungkin duluan. Kunci "tool.state" dicoba sebelum "tool";
// tool tanpa pemetaan → kosong (model/hunter memilih sendiri dari
// Leaves() — saran salah lebih buruk daripada tanpa saran).
var suggest = map[string][]string{
	"sql_inject":     {"server_side_injection.sql_injection"},
	"nosql_inject":   {"server_side_injection.sql_injection"},
	"command_inject": {"server_side_injection.remote_code_execution_rce"},
	"rce_exec":       {"server_side_injection.remote_code_execution_rce"},
	"lfi_read":       {"server_side_injection.file_inclusion.local"},
	"ssti_eval":      {"server_side_injection.ssti.custom", "server_side_injection.ssti.basic"},
	"xxe_verify":     {"server_side_injection.xml_external_entity_injection_xxe"},
	"ldap_inject":    {"server_side_injection.ldap_injection"},
	"jwt_audit": {
		"broken_authentication_and_session_management.excessive_jwt_lifetime",
		"insufficient_security_configurability.weak_jwt_hashing_algorithm",
	},
	"ssrf_fetch": {"server_security_misconfiguration.server_side_request_forgery_ssrf"},
	"subdomain_takeover": {
		"server_security_misconfiguration.misconfigured_dns.subdomain_takeover",
	},
	"credential_exposed": {"sensitive_data_exposure.disclosure_of_secrets"},
	"cookie_audit": {
		"server_security_misconfiguration.missing_secure_or_httponly_cookie_flag",
	},
	"php_session_uaf":   {"server_side_injection.remote_code_execution_rce"},
	"forminator_upload": {"server_side_injection.remote_code_execution_rce"},
	"mainwp_register":   {"broken_authentication_and_session_management.authentication_bypass"},
	"nextjs_middleware_bypass": {
		"broken_authentication_and_session_management.authentication_bypass",
	},
	"vite_fs_bypass":         {"server_security_misconfiguration.path_traversal"},
	"n8n_form_file_read":     {"server_security_misconfiguration.path_traversal"},
	"grafana_path_traversal": {"server_security_misconfiguration.path_traversal"},

	// web_vuln_probe per state kandidat (kunci tool.state).
	"web_vuln_probe.candidate_sqli": {"server_side_injection.sql_injection"},
	"web_vuln_probe.candidate_xss":  {"cross_site_scripting_xss.reflected"},
	"web_vuln_probe.candidate_redirect": {
		"unvalidated_redirects_and_forwards.open_redirect.get_based",
	},
	"web_vuln_probe.candidate_header": {
		"server_side_injection.http_response_manipulation.response_splitting_crlf",
	},
	"web_vuln_probe.candidate_lfi":     {"server_side_injection.file_inclusion.local"},
	"web_vuln_probe.candidate_ssrf":    {"server_security_misconfiguration.server_side_request_forgery_ssrf"},
	"web_vuln_probe.candidate_ssti":    {"server_side_injection.ssti.custom"},
	"graphql_probe":                    {"sensitive_data_exposure.graphql_introspection_enabled"},
	"graphql_probe.open_introspection": {"sensitive_data_exposure.graphql_introspection_enabled"},
	"js_analyze.secret":                {"sensitive_data_exposure.disclosure_of_secrets.for_publicly_accessible_asset"},
}

// Suggest mengembalikan node VRT untuk tool + state (state opsional;
// "confirmed"/"candidate" dsb. sesuai state baris hasil tool).
func Suggest(tool, state string) []Node {
	load()
	var keys []string
	if state != "" {
		keys = append(keys, tool+"."+state)
	}
	keys = append(keys, tool)
	for _, k := range keys {
		ids, ok := suggest[k]
		if !ok {
			continue
		}
		out := make([]Node, 0, len(ids))
		for _, id := range ids {
			if n, ok := byID[id]; ok {
				out = append(out, n)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

// ValidID melapor apakah id VRT dikenal korpus.
func ValidID(id string) bool {
	_, ok := Lookup(strings.TrimSpace(id))
	return ok
}
