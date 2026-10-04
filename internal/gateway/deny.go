package gateway

// Deny list per-tool (PLAN/13 §5 #6): kebijakan user yang melarang tool
// tertentu dipanggil sama sekali — berbeda dari mode otonomi (yang
// mengatur KAPAN tool boleh jalan) dan dari gate (yang meminta
// persetujuan). Tool yang dilarang tidak pernah dieksekusi dan tidak
// ditawarkan ke model; pemanggilan yang tetap datang ditolak di choke
// point Execute dan tercatat sebagai policy.deny.

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"agent1337/internal/registry"
	"agent1337/internal/store"
)

// SettingToolDeny menyimpan daftar pola nama tool yang dilarang, satu
// pola per baris (koma juga diterima). Kosong berarti tidak ada yang
// dilarang. Seperti kunci mode, nilainya string JSON karena SettingsSave
// memaksa semua nilai JSON-valid.
const SettingToolDeny = "tools.deny"

// ParseDenyPatterns mengubah teks mentah (baris/koma) menjadi regex
// ter-anchored penuh. Setiap pola adalah REGEX (`http_.*`,
// `mcp_untrusted__.*`, `shell_run`); nama tool hanya berisi [a-z0-9_],
// jadi nama polos adalah literal untuk dirinya sendiri. Baris kosong dan
// `#...` diabaikan.
//
// Return error menyebut pola mana yang tidak bisa dikompilasi — pemanggil
// UI menyimpan daftar hanya kalau semuanya sah, jadi daftar rusak tidak
// pernah menggantikan daftar lama yang bekerja.
func ParseDenyPatterns(raw string) ([]*regexp.Regexp, error) {
	var (
		out []*regexp.Regexp
		bad []string
	)
	for _, pat := range splitDenyPatterns(raw) {
		re, err := regexp.Compile("^(?:" + pat + ")$")
		if err != nil {
			bad = append(bad, fmt.Sprintf("%q: %v", pat, err))
			continue
		}
		out = append(out, re)
	}
	if len(bad) > 0 {
		return nil, fmt.Errorf("pola deny list tidak sah: %s", strings.Join(bad, "; "))
	}
	return out, nil
}

// splitDenyPatterns memecah teks pola pada baris baru dan koma, membuang
// spasi dan komentar `#`.
func splitDenyPatterns(raw string) []string {
	var out []string
	for _, line := range strings.FieldsFunc(raw, func(r rune) bool { return r == '\n' || r == ',' || r == '\r' }) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out
}

// DeniedBy melapor apakah toolName cocok salah satu pola.
func DeniedBy(pats []*regexp.Regexp, toolName string) bool {
	for _, re := range pats {
		if re.MatchString(toolName) {
			return true
		}
	}
	return false
}

// DenyReason mengembalikan alasan penolakan bila toolName dilarang
// kebijakan tools.deny, atau "" bila boleh jalan. Gagal baca settings
// diperlakukan fail-open (konsisten dengan ModeFor): kebijakan tidak
// boleh membuat semua tool mati karena error infrastruktur.
func DenyReason(ctx context.Context, db *store.DB, toolName string) string {
	pats, err := DenyPatterns(ctx, db)
	if err != nil || len(pats) == 0 {
		return ""
	}
	if !DeniedBy(pats, toolName) {
		return ""
	}
	return fmt.Sprintf("tool %q dilarang kebijakan deny list (settings %s)",
		toolName, SettingToolDeny)
}

// DenyPatterns membaca dan mengompilasi deny list dari settings. Pola
// rusak (disimpan lewat jalur lain tanpa validasi) dilewati — lebih baik
// satu pola mati daripada seluruh kebijakan gagal.
func DenyPatterns(ctx context.Context, db *store.DB) ([]*regexp.Regexp, error) {
	all, err := db.AllSettings(ctx)
	if err != nil {
		return nil, err
	}
	raw := unquoteSettingValue(all[SettingToolDeny])
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	pats, err := ParseDenyPatterns(raw)
	if err != nil {
		// Pola tidak sah bukan alasan menolak SEMUA tool: buang diam-diam.
		// Jalur ToolDenySet menolak pola rusak sebelum tersimpan, jadi ini
		// hanya terjadi pada settings yang diedit di luar aplikasi.
		return nil, nil
	}
	return pats, nil
}

// FilterAllowed menyaring daftar tool: hanya yang tidak kena deny list.
// Dipakai agent saat merakit manifest giliran — tool yang dilarang tidak
// perlu dilihat model, dan gateway tetap menolak kalau dipanggil paksa.
func FilterAllowed(pats []*regexp.Regexp, tools []*registry.Tool) []*registry.Tool {
	if len(pats) == 0 {
		return tools
	}
	out := tools[:0:0]
	for _, t := range tools {
		if !DeniedBy(pats, t.Name) {
			out = append(out, t)
		}
	}
	return out
}
