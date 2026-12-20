package tools

import (
	"testing"

	"agent1337/internal/registry"
)

// TestToolCountS16 memastikan batch S16 terdaftar lengkap dan total katalog
// tepat 122 (sanity angka README "121+"; 97 → 102 oleh lima tool eksploitasi
// native T1–T5: sql_inject, command_inject, lfi_read, ssti_eval, ssrf_fetch;
// 102 → 104 oleh T6–T7: rce_exec, cve_poc; 104 → 108 oleh T8–T11:
// xxe_verify, nosql_inject, ldap_inject, jwt_audit; 108 → 109 oleh T13:
// php_session_uaf; 109 → 110 oleh T14: forminator_upload; 110 → 111 oleh
// T15: mainwp_register; 111 → 112 oleh T16: nextjs_middleware_bypass;
// 112 → 113 oleh T17: vite_fs_bypass; 113 → 114 oleh T18:
// n8n_form_file_read; 114 → 115 oleh T19: grafana_path_traversal; 115 → 121
// oleh enam tool dari main: web_search, todo_read, todo_write, ask_user,
// skill_load, credential_exposed; 121 → 122 oleh T20: node_brotli_trigger;
// 122 → 125 oleh tiga tool findings issue #22: finding_create,
// finding_update, finding_list; 125 → 126 oleh graphql_probe issue #27;
// 126 → 127 oleh param_mine issue #25; 127 → 128 oleh js_analyze
// issue #26; 128 → 129 oleh hacktivity_search issue #24; 129 → 146
// oleh batch Q1–Q5 + T-batch selanjutnya (lihat riwayat file ini);
// 146 → 153 oleh keluarga browser_* ADR 0002: browser_open,
// browser_navigate, browser_snapshot, browser_click, browser_type,
// browser_screenshot, browser_close; 153 → 154 oleh scope_add
// (auto-fill target scope dari halaman program, flow bug bounty);
// 162 → 169 oleh tujuh tool kontrol komputer (opt-in): computer_screenshot,
// computer_click, computer_move, computer_type, computer_key,
// computer_scroll, computer_windows;
// 154 → 162 oleh P0+P1 core-gaps: proxy_listen, proxy_stop,
// proxy_flows, proxy_replay, asset_upsert, asset_list, coverage_mark,
// finding_retest.
// RegisterAll mem-panic pada duplicate, jadi lewat registerAllOnce seperti
// test lain di paket ini.
func TestToolCountS16(t *testing.T) {
	registerAllOnce.Do(RegisterAll)
	if n := len(registry.All()); n != 169 {
		t.Fatalf("jumlah tool = %d, ingin 169", n)
	}
	for _, name := range []string{
		"computer_screenshot", "computer_click", "computer_move", "computer_type",
		"computer_key", "computer_scroll", "computer_windows",
		"keybase_lookup", "pgp_keyserver", "gitlab_profile", "dockerhub_profile",
		"devto_profile", "hackernews_profile", "mastodon_profile",
		// Batch lanjutan (Q1–Q5).
		"cookie_audit", "tls_fingerprint", "detection_payloads",
		// Eksploitasi native (T1–T5).
		"sql_inject", "command_inject", "lfi_read", "ssti_eval", "ssrf_fetch",
		// Eksploitasi native lanjutan (T6–T7).
		"rce_exec", "cve_poc",
		// Eksploitasi native lanjutan (T8–T11).
		"xxe_verify", "nosql_inject", "ldap_inject", "jwt_audit",
		// Eksploitasi native lanjutan (T13–T20).
		"php_session_uaf", "forminator_upload", "mainwp_register",
		"nextjs_middleware_bypass", "vite_fs_bypass", "n8n_form_file_read",
		"grafana_path_traversal", "node_brotli_trigger",
		// Pencarian web terbuka (profiling berbasis nama).
		"web_search",
		// Harness interaktif (rencana kerja + klarifikasi).
		"todo_read", "todo_write", "ask_user",
		// Playbook proyek (progressive disclosure).
		"skill_load",
		// Deteksi kredensial terbuka (respons HTTP / file lampiran).
		"credential_exposed",
		// Sesi browser + platform submission (ADR 0002).
		"browser_open", "browser_navigate", "browser_snapshot",
		"browser_click", "browser_type", "browser_screenshot", "browser_close",
		"scope_add",
		// Traffic capture proxy (P0 core-gaps).
		"proxy_listen", "proxy_stop", "proxy_flows", "proxy_replay",
		// Graf aset + ledger coverage (P1 core-gaps).
		"asset_upsert", "asset_list", "coverage_mark",
		// Retest temuan (P1 core-gaps).
		"finding_retest",
	} {
		if _, ok := registry.Get(name); !ok {
			t.Errorf("tool %s tidak terdaftar", name)
		}
	}
}
