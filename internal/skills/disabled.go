package skills

// Opt-in/out per skill (settings user): nama skill yang dinonaktifkan
// tidak masuk index system prompt dan tidak bisa dimuat skill_load.
// Kuncinya kebijakan user — hanya jalur SettingsSave (frontend) yang
// menulisnya; tidak ada tool yang bisa menyentuh set ini.

import (
	"encoding/json"
	"strings"
)

// SettingDisabled key settings: JSON array nama skill yang nonaktif.
const SettingDisabled = "skills.disabled"

// ParseDisabled membaca set nama nonaktif dari nilai settings mentah
// (JSON string per konvensi SettingsSave). Nilai rusak = set kosong —
// skill hilang dari daftar nonaktif lebih aman daripada semua skill
// mati karena satu typo.
func ParseDisabled(raw string) map[string]bool {
	out := map[string]bool{}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return out
	}
	// SettingsSave membungkus nilai sebagai JSON string — buka dulu.
	var wrapped string
	if json.Unmarshal([]byte(raw), &wrapped) == nil {
		raw = strings.TrimSpace(wrapped)
		if raw == "" {
			return out
		}
	}
	if json.Unmarshal([]byte(raw), &out) == nil {
		return out
	}
	var list []string
	if json.Unmarshal([]byte(raw), &list) == nil {
		for _, n := range list {
			out[strings.TrimSpace(n)] = true
		}
	}
	return out
}

// WithoutDisabled menyaring skill yang dinonaktifkan (urutan tetap).
// Nama dibandingkan APA ADANYA — Discover sudah menormalkan nama, dan
// UI mengirim balik nama yang sama seperti yang tertera di daftar.
func WithoutDisabled(list []Skill, disabled map[string]bool) []Skill {
	if len(disabled) == 0 {
		return list
	}
	out := make([]Skill, 0, len(list))
	for _, s := range list {
		if !disabled[s.Name] {
			out = append(out, s)
		}
	}
	return out
}
