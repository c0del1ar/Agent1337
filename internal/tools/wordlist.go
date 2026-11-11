package tools

// wordlist_info + resolver wl:<name> (ticket #66): wordlist menjadi
// aset lokal proyek yang dikelola — hidup di <workspace>/wordlists/,
// dirujuk lintas tool lewat referensi "wl:<name>" (muncul apa adanya
// di params task, di-resolve tool konsumen saat Run). Benign penuh:
// membaca folder lokal, tidak menyentuh target.
//
// Ke model TIDAK PERNAH ada path absolut dari tool ini — hanya
// referensi wl:<name> (SECURITY.md §7). Path abs adalah urusan
// operator, bukan konteks LLM.

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"agent1337/internal/registry"
)

// wordlistLinesMax batas entri: hitung katalog DAN pemuatan web_fuzz
// memakai angka yang sama — katalog tidak boleh menjanjikan angka yang
// lebih besar dari yang task benar-benar pakai.
const wordlistLinesMax = 100000

// wordlistCatalogMax batas file yang dicantumkan katalog — folder ribuan
// file tidak boleh membesungkan konteks model.
const wordlistCatalogMax = 100

// wordlistHashMaxSize batas ukuran file yang di-hash inline — identitas
// sha256 dihitung di jalur utility inline (turn harus cepat).
const wordlistHashMaxSize = 16 << 20

// wordlistDir folder aset wordlist proyek.
func wordlistDir(workspacePath string) string {
	return filepath.Join(workspacePath, "wordlists")
}

// ResolveWordlistRef mengubah referensi "wl:<name>" menjadi path absolut
// DI DALAM folder wordlists proyek — traversal ("..", absolut) dan
// symlink yang menunjuk keluar jail ditolak. Referensi non-wl →
// handled=false (pemanggil pakai jalur lamanya). Error bila workspace
// tak diketahui atau nama mencurigakan.
func ResolveWordlistRef(workspacePath, ref string) (string, bool, error) {
	if !strings.HasPrefix(ref, "wl:") {
		return "", false, nil
	}
	if workspacePath == "" {
		return "", true, fmt.Errorf("referensi %s butuh percakapan proyek — wordlist proyek tidak tersedia di luar workspace", ref)
	}
	name := strings.TrimPrefix(ref, "wl:")
	if name == "" {
		return "", true, fmt.Errorf("referensi %s tanpa nama — bentuknya wl:<nama-file>", ref)
	}
	base := wordlistDir(workspacePath)
	if filepath.IsAbs(name) || strings.HasPrefix(name, "/") || strings.HasPrefix(name, "\\") || filepath.VolumeName(name) != "" {
		return "", true, fmt.Errorf("nama wordlist %q keluar dari folder wordlists proyek", name)
	}
	for _, seg := range strings.Split(filepath.ToSlash(name), "/") {
		if seg == ".." {
			return "", true, fmt.Errorf("nama wordlist %q keluar dari folder wordlists proyek", name)
		}
	}
	p := filepath.Join(base, filepath.Clean(name))
	if !strings.HasPrefix(p, base+string(os.PathSeparator)) {
		return "", true, fmt.Errorf("nama wordlist %q keluar dari folder wordlists proyek", name)
	}
	// Symlink di dalam folder wordlists tidak boleh membawa keluar jail:
	// target symlink dievaluasi dan dicocokkan lagi ke folder itu.
	if resolvedBase, err := filepath.EvalSymlinks(base); err == nil {
		base = resolvedBase
		if resolved, err := filepath.EvalSymlinks(p); err == nil {
			if !strings.HasPrefix(resolved, base+string(os.PathSeparator)) && resolved != base {
				return "", true, fmt.Errorf("wordlist %q menunjuk ke luar folder wordlists proyek (symlink)", name)
			}
		}
	}
	return p, true, nil
}

// countWordlistLines menghitung entri (baris non-kosong, non-komentar)
// — aturan sama dengan pemuat wordlist web_fuzz. capped=true berarti
// hitungan berhenti di batas (file lebih besar dari itu).
func countWordlistLines(path string) (int, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, false, err
	}
	defer f.Close()
	n := 0
	capped := false
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		if n >= wordlistLinesMax {
			capped = true
			break
		}
		if normalizeWordlistLine(sc.Text()) != "" {
			n++
		}
	}
	return n, capped, sc.Err()
}

// fileSHA256Prefix 12 hex pertama sha256 file (streaming) — identitas
// ringkas untuk katalog.
func fileSHA256Prefix(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil))[:12], nil
}

// formatHumanBytes ukuran yang terbaca manusia (KiB/MiB).
func formatHumanBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// WordlistInfo mengembalikan definisi tool `wordlist_info`.
func WordlistInfo() *registry.Tool {
	return &registry.Tool{
		Name:        "wordlist_info",
		Version:     "1.0.0",
		Category:    "utility",
		Kind:        registry.KindUtility,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNone,
		Description: "List or inspect the project's managed wordlists (files under <workspace>/wordlists/). Without a name: the whole catalog with entries, size, and source name. With a name: one wordlist in detail — entries, bytes, sha256 identity, first lines as samples. Reference a managed wordlist in other tools as \"wl:<name>\" (e.g. web_fuzz wordlist param).",
		Params: []registry.Param{
			{Name: "name", Type: registry.ParamString,
				Description: "Optional: inspect one wordlist (\"wl:<name>\" or plain file name relative to wordlists/) — omit to list the catalog"},
		},
		Run: runWordlistInfo,
	}
}

func runWordlistInfo(_ context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	wsPath, _ := in.Extra["workspace_path"].(string)
	if wsPath == "" {
		return registry.Output{}, fmt.Errorf("wordlist_info butuh workspace — jalankan dari percakapan proyek, atau taruh wordlist di <workspace>/wordlists/")
	}
	dir := wordlistDir(wsPath)

	name := strings.TrimSpace(strParam(in.Params, "name", ""))
	if name != "" {
		ref := name
		if !strings.HasPrefix(ref, "wl:") {
			ref = "wl:" + name
		}
		path, _, err := ResolveWordlistRef(wsPath, ref)
		if err != nil {
			return registry.Output{}, err
		}
		return inspectWordlist(path, ref)
	}
	return listWordlists(dir)
}

// listWordlists katalog: file di folder wordlists (satu level), terurut
// nama — entri, ukuran, sumber. Tanpa path absolut: referensi wl: saja.
func listWordlists(dir string) (registry.Output, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return registry.Output{Summary: registry.SummarySpec{
				Tool:     "wordlist_info",
				Status:   "ok",
				Counters: map[string]int64{"wordlists": 0},
				Notes:    []string{"folder wordlists proyek belum ada — buat <workspace>/wordlists/ dan taruh file wordlist (satu kandidat per baris)"},
			}}, nil
		}
		return registry.Output{}, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	total := len(names)
	shown := names
	if total > wordlistCatalogMax {
		shown = names[:wordlistCatalogMax]
	}
	notes := make([]string, 0, len(shown)+1)
	list := make([]map[string]any, 0, len(shown))
	for _, n := range shown {
		p := filepath.Join(dir, n)
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		count, capped, _ := countWordlistLines(p)
		label := fmt.Sprintf("wl:%s — %d entri, %s", n, count, formatHumanBytes(st.Size()))
		if capped {
			label += "+ (dihitung sampai batas)"
		}
		// Identitas sha256 hanya untuk file wajar — hashing raksasa di
		// jalur utility inline membekukan giliran.
		if st.Size() <= wordlistHashMaxSize {
			if sum, err := fileSHA256Prefix(p); err == nil {
				label += ", sha256:" + sum
			}
		}
		notes = append(notes, label)
		list = append(list, map[string]any{
			"name": n, "entries": count, "bytes": st.Size(), "capped": capped,
		})
	}
	if total > wordlistCatalogMax {
		notes = append(notes, fmt.Sprintf("… dan %d file lagi tidak dicantumkan (batas katalog %d)", total-wordlistCatalogMax, wordlistCatalogMax))
	}
	return registry.Output{Summary: registry.SummarySpec{
		Tool:     "wordlist_info",
		Status:   "ok",
		Counters: map[string]int64{"wordlists": int64(total)},
		Fields:   map[string]any{"wordlists": list},
		Notes:    notes,
	}}, nil
}

// inspectWordlist satu wordlist: identitas + sampel baris pertama.
func inspectWordlist(path, ref string) (registry.Output, error) {
	st, err := os.Stat(path)
	if err != nil {
		return registry.Output{}, fmt.Errorf("wordlist %s tidak ada di folder wordlists proyek — panggil tanpa nama untuk katalog", ref)
	}
	entries, capped, err := countWordlistLines(path)
	if err != nil {
		return registry.Output{}, fmt.Errorf("baca wordlist: %w", err)
	}
	sum, err := fileSHA256Prefix(path)
	if err != nil {
		return registry.Output{}, err
	}

	samples := make([]string, 0, 5)
	ff, err := os.Open(path)
	if err == nil {
		sc := bufio.NewScanner(ff)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for i := 0; sc.Scan() && i < 5; {
			if line := normalizeWordlistLine(sc.Text()); line != "" {
				samples = append(samples, truncateRunes(line, 100))
				i++
			}
		}
		ff.Close()
	}

	return registry.Output{Summary: registry.SummarySpec{
		Tool:     "wordlist_info",
		Status:   "ok",
		Counters: map[string]int64{"entries": int64(entries)},
		Fields: map[string]any{
			"ref": ref, "entries": entries, "entries_capped": capped,
			"bytes": st.Size(), "sha256": sum, "samples": samples,
		},
		Notes: []string{
			fmt.Sprintf("%s — %d entri, %s, sha256:%s", ref, entries, formatHumanBytes(st.Size()), sum),
			"referensikan sebagai \"" + ref + "\" di param wordlist tool lain (mis. web_fuzz)",
		},
		Samples: samples,
	}}, nil
}
