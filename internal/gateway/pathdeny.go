package gateway

// Path deny list (kembang dari tools.deny): kebijakan user yang melarang
// tool file menyentuh path tertentu — ~/.ssh, ~/.gnupg, **/.env, folder
// klien lain, apa pun. Enforcement di finalizeTargets, tempat SEMUA param
// file ter-resolve melewatinya — dan SEBELUM mode/gate: larangan user
// tidak bisa dilewati mode otonomi apa pun, termasuk full access.
//
// Batas yang jujur: deny list ini membatasi channel PARAMETER FILE (semua
// tool yang menerima file/folder: read_file, write_file, edit_file,
// grep_files, file_identify, shell_run cwd, dst). Command string shell_run
// adalah teks bebas dan tidak bisa dibatasi di sini — shell tetap punya
// klasifikasi risiko + persetujuannya sendiri.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"agent1337/internal/store"
)

// SettingPathDeny menyimpan daftar prefix path yang dilarang, satu per
// baris (koma juga diterima). `~` diekspansi ke home user. Kosong berarti
// tidak ada yang dilarang. Nilainya string JSON (konvensi SettingsSave).
const SettingPathDeny = "paths.deny"

// ParsePathDenyPatterns mengubah teks mentah menjadi daftar prefix path
// bersih: `~` diekspansi, path di-Clean, jadi absolut bila input absolut.
// Baris kosong dan `#...` diabaikan. Tidak ada validasi ketat — path yang
// tidak ada sah sebagai kebijakan (boleh melindungi path yang belum ada).
func ParsePathDenyPatterns(raw string) []string {
	home, _ := os.UserHomeDir()
	out := make([]string, 0, 8)
	for _, line := range splitDenyPatterns(raw) {
		if home != "" && (line == "~" || strings.HasPrefix(line, "~/") || strings.HasPrefix(line, "~\\")) {
			line = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(line, "~"), string(filepath.Separator)))
		}
		line = filepath.Clean(line)
		if line == "" || line == "." {
			continue
		}
		out = append(out, line)
	}
	return out
}

// DeniedPath mengembalikan alasan penolakan bila path (hasil resolusi
// attachment) masuk wilayah yang dilarang, atau "" bila boleh. Fail-open
// pada kegagalan baca settings (konsisten dengan tools.deny): kebijakan
// tidak boleh membuat semua tool mati karena error infrastruktur —
// dan pola tidak sah diabaikan per baris.
func DeniedPath(ctx context.Context, db *store.DB, path string) string {
	patterns := ParsePathDenyPatterns(
		unquoteSettingValueOrEmpty(ctx, db, SettingPathDeny))
	if len(patterns) == 0 {
		return ""
	}

	p := filepath.Clean(path)
	if !filepath.IsAbs(p) {
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
	}
	ci := runtime.GOOS == "windows" // Windows: perbandingan case-insensitive
	canonical := p
	if ci {
		if resolved, err := filepath.EvalSymlinks(p); err == nil {
			canonical = resolved
		}
		p = strings.ToLower(p)
		canonical = strings.ToLower(canonical)
	}
	for _, pat := range patterns {
		q := pat
		if ci {
			q = strings.ToLower(q)
		}
		if pathWithinDenyPrefix(p, q) || pathWithinDenyPrefix(canonical, q) ||
			(ci && windowsDenyAliasMatches(p, canonical, pat)) {
			return fmt.Sprintf("path %s dilarang kebijakan deny list (settings %s: %s)",
				path, SettingPathDeny, pat)
		}
	}
	return ""
}

func pathWithinDenyPrefix(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+string(filepath.Separator))
}

func windowsDenyAliasMatches(path, canonical, prefix string) bool {
	// File attachments use resolved paths. An existing Windows deny rule may
	// use the target's 8.3 name, so resolve that spelling as well. The caller
	// checks the original prefix even when the rule's target does not exist.
	if !filepath.IsAbs(prefix) {
		return false
	}
	resolved, err := filepath.EvalSymlinks(prefix)
	if err != nil {
		return false
	}
	resolved = strings.ToLower(resolved)
	return pathWithinDenyPrefix(path, resolved) || pathWithinDenyPrefix(canonical, resolved)
}

// unquoteSettingValueOrEmpty membaca satu settings key dengan konvensi
// nilai JSON-string, "" bila tidak ada / gagal baca (fail-open).
func unquoteSettingValueOrEmpty(ctx context.Context, db *store.DB, key string) string {
	all, err := db.AllSettings(ctx)
	if err != nil {
		return ""
	}
	return unquoteSettingValue(all[key])
}
