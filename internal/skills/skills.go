// Package skills menemukan dan memuat "skill" proyek: berkas markdown
// yang berisi prosedur tetap untuk jenis pekerjaan tertentu (playbook
// audit web, format laporan klien, urutan tool untuk engagement, ...).
//
// Desainnya progressive disclosure, sama seperti skill pada coding agent:
// konteks model hanya memuat INDEX (nama + satu baris deskripsi), dan
// isi penuhnya baru masuk ketika model memanggil skill_load. Tanpa itu,
// sepuluh playbook akan memakan konteks setiap giliran — termasuk
// giliran yang tidak membutuhkannya.
//
// Layout yang dipindai (per root):
//
//	<root>/.skills/<name>/SKILL.md
//	<root>/.skills/<name>.md
//
// Root diproses berurutan dan root PERTAMA menang untuk nama yang sama —
// itu yang membuat skill proyek bisa mengganti playbook umum dari
// workspace utama tanpa menghapusnya.
package skills

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	// DirName folder skill di dalam root workspace.
	DirName = ".skills"
	// FileName berkas utama di dalam folder skill.
	FileName = "SKILL.md"

	// NameMax / DescMax membatasi yang masuk konteks model lewat index.
	NameMax = 64
	DescMax = 400
	// BodyMax membatasi isi yang dikembalikan skill_load — satu skill
	// tidak boleh bisa menghabiskan seluruh budget konteks.
	BodyMax = 20_000
)

// Skill adalah metadata satu skill yang ditemukan.
type Skill struct {
	Name        string
	Description string
	Path        string // path absolut ke berkas skill
	Dir         string // folder root tempat skill ditemukan
}

// Discover memindai roots berurutan dan mengembalikan skill unik, urut
// nama. Root yang tidak ada dilewati; root pertama yang mendefinisikan
// sebuah nama menang (root dipanggil dengan prioritas tertinggi dulu).
func Discover(roots []string) []Skill {
	byName := map[string]Skill{}
	var order []string
	for _, root := range roots {
		for _, s := range discoverRoot(root) {
			if _, seen := byName[s.Name]; seen {
				continue
			}
			order = append(order, s.Name)
			byName[s.Name] = s
		}
	}
	sort.Strings(order)
	out := make([]Skill, 0, len(order))
	for _, name := range order {
		out = append(out, byName[name])
	}
	return out
}

// discoverRoot membaca satu root. Kegagalan baca satu skill tidak
// menggagalkan discovery — skill rusak dilewati, sisanya tetap berguna.
func discoverRoot(root string) []Skill {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil
	}
	dir := filepath.Join(root, DirName)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []Skill
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		var path, fallback string
		if e.IsDir() {
			path = filepath.Join(dir, name, FileName)
			fallback = name
		} else if strings.EqualFold(filepath.Ext(name), ".md") {
			path = filepath.Join(dir, name)
			fallback = strings.TrimSuffix(name, filepath.Ext(name))
		} else {
			continue
		}
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			continue
		}
		s, err := readSkill(path, fallback)
		if err != nil {
			continue
		}
		s.Dir = root
		out = append(out, s)
	}
	return out
}

// Load mengembalikan metadata + isi satu skill. Isi dipotong pada
// BodyMax dengan penanda eksplisit supaya model tahu ada yang hilang.
func Load(roots []string, name string) (Skill, string, error) {
	raw := strings.TrimSpace(name)
	name = normalizeName(raw)
	if name == "" {
		if raw == "" {
			return Skill{}, "", errors.New("nama skill kosong")
		}
		return Skill{}, "", fmt.Errorf("nama skill %q tidak valid: hanya huruf, angka, titik, garis bawah, dan tanda hubung", raw)
	}
	list := Discover(roots)
	for _, s := range list {
		if s.Name != name {
			continue
		}
		raw, err := os.ReadFile(s.Path)
		if err != nil {
			return Skill{}, "", fmt.Errorf("skill %q tidak bisa dibaca: %w", name, err)
		}
		_, body := splitFrontmatter(string(raw))
		body = strings.TrimSpace(body)
		if body == "" {
			return Skill{}, "", fmt.Errorf("skill %q kosong (tidak ada isi setelah frontmatter)", name)
		}
		if len([]rune(body)) > BodyMax {
			body = string([]rune(body)[:BodyMax]) + "\n\n[skill truncated: body exceeds " +
				fmt.Sprint(BodyMax) + " characters]"
		}
		return s, body, nil
	}
	if len(list) == 0 {
		return Skill{}, "", fmt.Errorf("skill %q tidak ditemukan: belum ada skill di %s/", name, DirName)
	}
	names := make([]string, 0, len(list))
	for _, s := range list {
		names = append(names, s.Name)
	}
	return Skill{}, "", fmt.Errorf("skill %q tidak ditemukan (tersedia: %s)", name, strings.Join(names, ", "))
}

// Index merender blok SKILLS untuk system prompt. Kosong berarti tidak
// ada skill — pemanggil tidak menambahkan apa pun.
func Index(list []Skill) string {
	if len(list) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("SKILLS (project playbooks; call skill_load(name) BEFORE improvising when one matches the task):\n")
	for _, s := range list {
		b.WriteString("- ")
		b.WriteString(s.Name)
		if s.Description != "" {
			b.WriteString(": ")
			b.WriteString(s.Description)
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// readSkill membaca metadata + deskripsi; isi tidak disimpan di sini
// karena Discover hanya butuh index.
func readSkill(path, fallbackName string) (Skill, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Skill{}, err
	}
	meta, body := splitFrontmatter(string(raw))
	name := normalizeName(meta["name"])
	if name == "" {
		name = normalizeName(fallbackName)
	}
	if name == "" {
		return Skill{}, errors.New("nama skill tidak valid")
	}
	desc := strings.TrimSpace(meta["description"])
	if desc == "" {
		desc = firstLine(body)
	}
	if len([]rune(desc)) > DescMax {
		desc = string([]rune(desc)[:DescMax]) + "…"
	}
	return Skill{Name: name, Description: desc, Path: path}, nil
}

// splitFrontmatter memisahkan header `---` sederhana (key: value) dari
// isi. Frontmatter YAML penuh tidak didukung dengan sengaja: format yang
// lebih kaya hanya menambah parser yang harus dipercaya, sementara yang
// dibutuhkan cuma name/description.
func splitFrontmatter(raw string) (map[string]string, string) {
	text := strings.TrimPrefix(raw, "\ufeff")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	meta := map[string]string{}
	if !strings.HasPrefix(text, "---\n") {
		return meta, text
	}
	rest := text[len("---\n"):]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return meta, text
	}
	header := rest[:end]
	body := rest[end+len("\n---"):]
	body = strings.TrimPrefix(body, "\n")
	parseHeader(header, meta)
	return meta, body
}

// parseHeader menerima `key: value` per baris; baris lanjutan (tanpa
// `key:`) digabung ke nilai sebelumnya supaya deskripsi panjang tetap
// terbaca.
func parseHeader(header string, meta map[string]string) {
	lastKey := ""
	for _, line := range strings.Split(header, "\n") {
		line = strings.TrimRight(line, " \t")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if i := strings.Index(line, ":"); i > 0 && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			key := strings.ToLower(strings.TrimSpace(line[:i]))
			val := strings.TrimSpace(line[i+1:])
			val = strings.Trim(val, `"'`)
			if key != "" {
				meta[key] = val
				lastKey = key
			}
			continue
		}
		if lastKey != "" {
			meta[lastKey] = strings.TrimSpace(meta[lastKey] + " " + strings.TrimSpace(line))
		}
	}
}

// normalizeName memvalidasi nama skill: huruf/angka/._- saja, tidak
// diawali tanda baca. Nama dinormalkan ke huruf kecil supaya lookup tidak
// bergantung pada kapitalisasi yang ditulis model.
func normalizeName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" || len(name) > NameMax {
		return ""
	}
	for i, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
		case r == '.' || r == '_' || r == '-':
			if i == 0 {
				return ""
			}
		default:
			return ""
		}
	}
	return name
}

func firstLine(body string) string {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(strings.TrimLeft(line, "#"))
		if line != "" {
			if len([]rune(line)) > DescMax {
				return string([]rune(line)[:DescMax]) + "…"
			}
			return line
		}
	}
	return ""
}
