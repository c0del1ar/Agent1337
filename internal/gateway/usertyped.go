package gateway

// Path yang DIKETIK user — jalur kedua menuju file di luar himpunan
// lampiran.
//
// Model tetap tidak boleh mengarang path. Sebuah path hanya sah kalau user
// menuliskannya sendiri di chat percakapan ini ("baca
// /home/user/Downloads/vuln.txt"). Dengan begitu himpunan path tetap
// tertutup dan tetap milik user — sama seperti lampiran, hanya sumbernya
// teks pesan alih-alih dialog file. Pesan assistant dan hasil tool TIDAK
// dihitung: instruksi yang disuntikkan ke output tool tidak bisa
// memperluas himpunan ini.
//
// Dua bentuk otorisasi, keduanya sempit:
//   - path persis yang diketik user (file atau folder), dan
//   - path di bawah folder yang diketik user.
// Path INDUK dari path yang diketik sengaja TIDAK otomatis sah: mengetik
// "/home/u/a.txt" tidak boleh membuka seluruh "/home/u".
//
// Deny list (paths.deny) berlaku di atasnya dan menang: user boleh
// mengetik sebuah path lalu melarangnya lewat kebijakan.
//
// Yang sengaja TIDAK dilakukan: menebak path dari konteks, memperluas
// variabel environment, atau membaca direktori tetangga.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"agent1337/internal/store"
)

// UserTypedPaths mengembalikan path yang ada di disk dan diketik di teks
// ini. Diekspor untuk agent: model perlu tahu bahwa path yang baru saja
// diketik user boleh langsung dipakai, bukan sesuatu yang harus
// dilampirkan dulu.
func UserTypedPaths(text string) []string { return typedPathCandidates(text) }

// errNotUserTyped menandai "path ini bukan wewenang jalur ini" — bukan
// kegagalan yang perlu dilaporkan ke model, cukup diteruskan ke pesan
// penolakan yang lebih umum.
var errNotUserTyped = errors.New("path bukan milik user")

const (
	// typedPathMaxChars membatasi panjang satu kandidat path; path yang
	// lebih panjang dari ini bukan sesuatu yang wajar diketik.
	typedPathMaxChars = 4096
	// typedPathMaxPaths membatasi jumlah path yang diekstrak per
	// percakapan supaya percakapan panjang tidak memicu pemindaian besar.
	typedPathMaxPaths = 64
	// typedPathMaxStarts / typedPathMaxTries membatasi kerja ekstraksi
	// per pesan: stat per kandidat bisa mahal, dan pesan user bisa panjang.
	// Batas percobaan berlaku untuk SELURUH pesan (bukan per titik mulai),
	// supaya satu pesan panjang tidak memicu ribuan stat.
	typedPathMaxStarts = 64
	typedPathMaxTries  = 192
)

// pathTerminators mengakhiri kandidat path. Spasi TIDAK termasuk — path
// user sah mengandung spasi ("Telegram Desktop").
const pathTerminators = "\n\r\"'`<>|;&*?"

func isPathTerminator(r byte) bool { return strings.IndexByte(pathTerminators, r) >= 0 }

// pathStartsAt melaporkan apakah s[i] memulai path absolut: "/" di awal
// atau setelah pemisah, "~/", atau drive Windows ("C:\").
func pathStartsAt(s string, i int) bool {
	if i >= len(s) {
		return false
	}
	if s[i] == '~' {
		return i+1 < len(s) && (s[i+1] == '/' || s[i+1] == '\\')
	}
	if isWindowsDrive(s, i) {
		return true
	}
	if s[i] != '/' {
		return false
	}
	if i == 0 {
		return true
	}
	// "/" di tengah kata ("and/or", "http://") bukan path absolut.
	return strings.IndexByte(" \t\n\r\"'`(<[{,;:=", s[i-1]) >= 0
}

// isWindowsDrive mendeteksi "C:\" / "C:/" pada i.
func isWindowsDrive(s string, i int) bool {
	if i+2 >= len(s) {
		return false
	}
	c := s[i]
	if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z') {
		return false
	}
	return s[i+1] == ':' && (s[i+2] == '\\' || s[i+2] == '/')
}

// expandTilde mengekspansi "~" dan "~/..." ke home user. Tidak ada
// ekspansi variabel environment: path yang tidak diketik user apa adanya
// tidak boleh berubah arti.
func expandTilde(p string) string {
	if p != "~" && !strings.HasPrefix(p, "~/") && !strings.HasPrefix(p, `~\`) {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	return filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(p, "~"), string(filepath.Separator)))
}

// normalizeTypedPath menjadikan sebuah referensi path absolut dan bersih.
func normalizeTypedPath(raw string) string {
	p := strings.TrimSpace(raw)
	// Kutip yang ikut tersalin dari pesan user ("'/path/x'").
	p = strings.Trim(p, `"'`+"`")
	p = expandTilde(p)
	if p == "" {
		return ""
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	return filepath.Clean(p)
}

// isBroadRoot menolak home user dan root volume sebagai dasar otorisasi:
// mengetik "~" di satu kalimat tidak boleh membuka seluruh isi home.
func isBroadRoot(p string) bool {
	if p == "" {
		return true
	}
	if home, err := os.UserHomeDir(); err == nil && samePath(p, home) {
		return true
	}
	if vol := filepath.VolumeName(p); vol != "" && samePath(p, vol+string(filepath.Separator)) {
		return true
	}
	return filepath.Dir(p) == p
}

// samePath membandingkan dua path absolut secara case-insensitive di
// Windows.
func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// underPath melaporkan apakah child berada di bawah parent (batas
// komponen path, bukan substring).
func underPath(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != "."
}

// typedPathCandidates mengekstrak path yang ADA di disk dari satu pesan
// user.
//
// Kandidat hanya berakhir di batas kata: ujung run atau posisi spasi.
// Pemotongan di tengah path sengaja TIDAK dilakukan — dari
// "/tmp/x/ghost.txt" (file yang tidak ada), memotong sampai
// "/tmp/x" akan mengotorisasi seluruh isi folder yang tidak pernah
// disebut user. Batas kata juga membuat path berspasi tetap utuh
// ("/path/with space/vuln.txt please" → file-nya).
func typedPathCandidates(msg string) []string {
	var out []string
	seen := map[string]bool{}
	starts := 0
	tries := 0
	for i := 0; i < len(msg); i++ {
		if !pathStartsAt(msg, i) {
			continue
		}
		if starts >= typedPathMaxStarts || tries >= typedPathMaxTries {
			break
		}
		starts++

		end := i
		for end < len(msg) && !isPathTerminator(msg[end]) && end-i < typedPathMaxChars {
			end++
		}
		// Batas kandidat, terpanjang dulu.
		ends := make([]int, 0, 8)
		for j := end; j > i+1; j-- {
			if j == end || msg[j] == ' ' || msg[j] == '\t' {
				ends = append(ends, j)
				if len(ends) >= typedPathMaxTries {
					break
				}
			}
		}
		for _, j := range ends {
			if tries >= typedPathMaxTries {
				break
			}
			cand := strings.TrimSpace(msg[i:j])
			// Tanda baca ekor yang bukan bagian path ("...vuln.txt.").
			cand = strings.TrimRight(cand, ".,;:!?)]}")
			if cand == "" {
				continue
			}
			tries++
			p := normalizeTypedPath(cand)
			if p == "" || seen[p] {
				continue
			}
			if _, err := os.Stat(p); err == nil {
				seen[p] = true
				out = append(out, p)
				// Lewati sisa path yang sudah cocok: jangan mulai
				// kandidat baru di tengahnya.
				i = j - 1
				break
			}
		}
		if len(out) >= typedPathMaxPaths {
			break
		}
	}
	return out
}

// userMessages memuat isi pesan user percakapan ini. Kegagalan baca =
// nil (fail-closed: tanpa riwayat tidak ada otoritas).
func (g *Gateway) userMessages(ctx context.Context, convID string) []string {
	if convID == "" {
		return nil
	}
	msgs, err := g.db.ListUserMessageContents(ctx, convID)
	if err != nil {
		return nil
	}
	return msgs
}

// typedInMessages melaporkan apakah salah satu pesan user menyebut path
// ini apa adanya. Pencocokan sadar-batas: "/a/bc" tidak dianggap disebut
// oleh pesan yang berisi "/a/bcd".
//
// Bentuk dengan pemisah di ujung ikut diterima: user menulis folder
// sebagai "/home/u/Downloads/" sementara path yang dinormalisasi tidak
// berakhiran pemisah.
func typedInMessages(msgs []string, clean string) bool {
	sep := string(filepath.Separator)
	needles := []string{clean, clean + sep, clean + "/"}
	for _, needle := range needles {
		if needle == "" {
			continue
		}
		for _, m := range msgs {
			if strings.HasSuffix(needle, sep) || strings.HasSuffix(needle, "/") {
				// Pemisah di ujung sudah menjadi batas kanan: "/a/bc/"
				// tidak muncul di dalam "/a/bcd/".
				if strings.Contains(m, needle) {
					return true
				}
				continue
			}
			if containsPathToken(m, needle) {
				return true
			}
		}
	}
	return false
}

// containsPathToken mencari needle di msg dengan batas kanan: karakter
// setelah match tidak boleh melanjutkan path (huruf/angka/._-).
func containsPathToken(msg, needle string) bool {
	from := 0
	for {
		idx := strings.Index(msg[from:], needle)
		if idx < 0 {
			return false
		}
		start := from + idx
		end := start + len(needle)
		if end >= len(msg) || !isPathContinuation(msg[end]) {
			return true
		}
		from = start + 1
	}
}

func isPathContinuation(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	return c == '.' || c == '_' || c == '-' || c == '/'
}

// typedDirectoryContaining mencari folder yang diketik user dan memuat
// path ini. Hanya folder yang benar-benar disebut (atau path yang diketik
// user dan ternyata folder) yang dihitung.
func typedDirectoryContaining(msgs []string, clean string) (string, bool) {
	for _, m := range msgs {
		for _, cand := range typedPathCandidates(m) {
			if isBroadRoot(cand) {
				continue
			}
			if !underPath(cand, clean) {
				continue
			}
			if st, err := os.Stat(cand); err == nil && st.IsDir() {
				return cand, true
			}
		}
	}
	return "", false
}

// authorizeTypedPath memutuskan apakah user mengotorisasi path ini, dan
// mengembalikan folder dasar otorisasinya ("" untuk pencocokan persis).
func authorizeTypedPath(msgs []string, clean string) bool {
	if typedInMessages(msgs, clean) {
		return true
	}
	_, ok := typedDirectoryContaining(msgs, clean)
	return ok
}

// looksAbsoluteRef melaporkan apakah referensi ini berbentuk path absolut
// yang bisa diketik user. Nama file lampiran polos ("vuln.txt") dan
// "att:<id>" BUKAN path — keduanya tidak boleh diartikan relatif terhadap
// cwd proses.
func looksAbsoluteRef(raw string) bool {
	p := strings.Trim(strings.TrimSpace(raw), `"'`+"`")
	if p == "" {
		return false
	}
	if strings.HasPrefix(p, "att:") {
		return false
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		return true
	}
	if isWindowsDrive(p, 0) {
		return true
	}
	return strings.HasPrefix(p, "/")
}

// resolveUserTypedRef me-resolve referensi path yang user ketik sendiri.
// Mengembalikan errNotUserTyped bila path tidak diotorisasi user, dan
// error lain (deny list) bila user melarangnya.
func (g *Gateway) resolveUserTypedRef(ctx context.Context, convID, raw string) (string, error) {
	if convID == "" || !looksAbsoluteRef(raw) {
		return "", errNotUserTyped
	}
	clean := normalizeTypedPath(raw)
	if clean == "" || !filepath.IsAbs(clean) {
		return "", errNotUserTyped
	}
	msgs := g.userMessages(ctx, convID)
	if len(msgs) == 0 || !authorizeTypedPath(msgs, clean) {
		return "", errNotUserTyped
	}

	// Batas ukuran yang sama dengan jalur lampiran: jalur otorisasi
	// tidak boleh jadi celah untuk meneruskan file raksasa ke tool.
	if st, serr := os.Stat(clean); serr == nil && st.Size() > sampleMaxBytes {
		return "", fmt.Errorf("path: %s lebih besar dari batas %d MB", filepath.Base(clean), sampleMaxBytes>>20)
	}

	// Deny list user menang atas otorisasi path — kebijakan tidak bisa
	// dilewati dengan mengetik path-nya.
	if reason := DeniedPath(ctx, g.db, clean); reason != "" {
		return "", errors.New(reason)
	}
	// Symlink bisa menunjuk ke wilayah terlarang walau path leksikalnya
	// bersih; periksa hasil resolve-nya juga.
	if resolved, rerr := filepath.EvalSymlinks(clean); rerr == nil && resolved != clean {
		if reason := DeniedPath(ctx, g.db, resolved); reason != "" {
			return "", errors.New(reason)
		}
	}
	return clean, nil
}

// resolveFileRef me-resolve satu param bertipe file: himpunan lampiran
// lebih dulu (jalur utama), lalu path yang diketik user.
func (g *Gateway) resolveFileRef(ctx context.Context, convID, raw string, attachments []store.Attachment) (string, error) {
	path, err := g.resolveSampleRef(ctx, raw, attachments)
	if err == nil {
		return path, nil
	}
	typed, terr := g.resolveUserTypedRef(ctx, convID, raw)
	if terr == nil {
		return typed, nil
	}
	if !errors.Is(terr, errNotUserTyped) {
		return "", terr // deny list / batas ukuran: alasan sebenarnya
	}
	// Kedua jalur menolak. Pesan menyebut KEDUA cara yang sah supaya
	// model tidak menyimpulkan "path lokal tidak bisa dijangkau".
	if looksAbsoluteRef(raw) {
		return "", fmt.Errorf("path %q bukan file yang dilampirkan dan tidak disebut user di percakapan ini — "+
			"minta user mengetik path-nya sendiri, atau lampirkan filenya", strings.TrimSpace(raw))
	}
	return "", fmt.Errorf("%w — lampirkan filenya, atau ketik path absolutnya sendiri di chat", err)
}

// expandUserTypedPathRefs mengganti, di dalam nilai param hostlist, setiap
// path file yang diketik user dengan isi barisnya. Penggantian substring
// (bukan per-token) supaya path berspasi tetap utuh.
func (g *Gateway) expandUserTypedPathRefs(ctx context.Context, convID, value string) string {
	msgs := g.userMessages(ctx, convID)
	if len(msgs) == 0 {
		return value
	}
	var paths []string
	seen := map[string]bool{}
	for _, m := range msgs {
		for _, p := range typedPathCandidates(m) {
			if seen[p] {
				continue
			}
			seen[p] = true
			paths = append(paths, p)
			if len(paths) >= typedPathMaxPaths {
				break
			}
		}
	}
	// Path terpanjang lebih dulu: prefix yang lebih pendek tidak boleh
	// memotong path yang lebih spesifik.
	for i := 0; i < len(paths); i++ {
		for j := i + 1; j < len(paths); j++ {
			if len(paths[j]) > len(paths[i]) {
				paths[i], paths[j] = paths[j], paths[i]
			}
		}
	}
	for _, p := range paths {
		if !strings.Contains(value, p) {
			continue
		}
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			continue
		}
		if DeniedPath(ctx, g.db, p) != "" {
			continue
		}
		lines, err := readAttachmentLines(p)
		if err != nil || len(lines) == 0 {
			continue
		}
		value = strings.ReplaceAll(value, p, strings.Join(lines, ","))
	}
	return value
}
