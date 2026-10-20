package tools

import (
	"testing"

	"agent1337/internal/registry"
)

// TestToolCountS16 memastikan batch S16 terdaftar lengkap dan total katalog
// tepat 112 (sanity angka README "108+"; 97 → 102 oleh lima tool eksploitasi
// native T1–T5: sql_inject, command_inject, lfi_read, ssti_eval, ssrf_fetch;
// 102 → 104 oleh T6–T7: rce_exec, cve_poc; 104 → 108 oleh T8–T11:
// xxe_verify, nosql_inject, ldap_inject, jwt_audit; 108 → 109 oleh
// web_search — pencarian web terbuka untuk profiling berbasis nama;
// 109 → 112 oleh harness interaktif: todo_read, todo_write, ask_user;
// 112 → 113 oleh skill_load — playbook proyek yang dimuat on demand;
// 113 → 114 oleh credential_exposed — deteksi kredensial terbuka).
// RegisterAll mem-panic pada duplicate, jadi lewat registerAllOnce seperti
// test lain di paket ini.
func TestToolCountS16(t *testing.T) {
	registerAllOnce.Do(RegisterAll)
	if n := len(registry.All()); n != 114 {
		t.Fatalf("jumlah tool = %d, ingin 114", n)
	}
	for _, name := range []string{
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
		// Pencarian web terbuka (profiling berbasis nama).
		"web_search",
		// Harness interaktif (rencana kerja + klarifikasi).
		"todo_read", "todo_write", "ask_user",
		// Playbook proyek (progressive disclosure).
		"skill_load",
		// Deteksi kredensial terbuka (respons HTTP / file lampiran).
		"credential_exposed",
	} {
		if _, ok := registry.Get(name); !ok {
			t.Errorf("tool %s tidak terdaftar", name)
		}
	}
}
