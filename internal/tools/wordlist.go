package tools

// wordlist_info + resolver wl:<name> (ticket #66): wordlist menjadi
// aset lokal proyek yang dikelola — hidup di <workspace>/wordlists/,
// dirujuk lintas tool lewat referensi "wl:<name>" (muncul apa adanya
// di params task, di-resolve tool konsumen saat Run). Benign penuh:
// membaca folder lokal, tidak menyentuh target.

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

// wordlistEntriesMax batas hitung entri per wordlist — file raksasa
// (rockyou) tetap terinspeksi tanpa membaca sampai habis dua kali.
const wordlistEntriesMax = 200000

// wordlistDir folder aset wordlist proyek.
func wordlistDir(workspacePath string) string {
	return filepath.Join(workspacePath, "wordlists")
}

// ResolveWordlistRef mengubah referensi "wl:<name>" menjadi path absolut
// DI DALAM folder wordlists proyek — traversal ("..", abs) ditolak.
// Referensi non-wl → handled=false (pemanggil pakai jalur lamanya).
// Error bila workspace tak diketahui atau nama mencurigakan.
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
	p := filepath.Join(base, filepath.Clean(name))
	if filepath.IsAbs(name) || strings.Contains(name, "..") || !strings.HasPrefix(p, base+string(os.PathSeparator)) {
		return "", true, fmt.Errorf("nama wordlist %q keluar dari folder wordlists proyek", name)
	}
	return p, true, nil
}

// countWordlistLines menghitung entri (baris non-kosong, non-komentar)
// — aturan sama dengan pemuat wordlist web_fuzz.
func countWordlistLines(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	n := 0
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() && n < wordlistEntriesMax {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		n++
	}
	return n, sc.Err()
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
		Description: "List or inspect the project's managed wordlists (files under <workspace>/wordlists/). Without a name: the whole catalog with entries, size, and source path. With a name: one wordlist in detail — entries, bytes, sha256 identity, first lines as samples. Reference a managed wordlist in other tools as \"wl:<name>\" (e.g. web_fuzz wordlist param).",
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

// listWordlists katalog: semua file di folder wordlists (satu level),
// terurut nama — entri, ukuran, sumber.
func listWordlists(dir string) (registry.Output, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return registry.Output{Summary: registry.SummarySpec{
				Tool:     "wordlist_info",
				Status:   "ok",
				Counters: map[string]int64{"wordlists": 0},
				Notes:    []string{fmt.Sprintf("folder %s belum ada — buat dan taruh file wordlist (satu kandidat per baris)", dir)},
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

	notes := make([]string, 0, len(names))
	list := make([]map[string]any, 0, len(names))
	for _, n := range names {
		p := filepath.Join(dir, n)
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		count, _ := countWordlistLines(p)
		sum, _ := fileSHA256Prefix(p)
		notes = append(notes, fmt.Sprintf("wl:%s — %d entri, %s, sha256:%s", n, count, formatHumanBytes(st.Size()), sum))
		list = append(list, map[string]any{
			"name": n, "entries": count, "bytes": st.Size(), "sha256": sum,
		})
	}
	return registry.Output{Summary: registry.SummarySpec{
		Tool:     "wordlist_info",
		Status:   "ok",
		Counters: map[string]int64{"wordlists": int64(len(names))},
		Fields:   map[string]any{"wordlists": list, "dir": dir},
		Notes:    notes,
	}}, nil
}

// inspectWordlist satu wordlist: identitas + sampel baris pertama.
func inspectWordlist(path, ref string) (registry.Output, error) {
	st, err := os.Stat(path)
	if err != nil {
		return registry.Output{}, fmt.Errorf("wordlist %s tidak ada di folder wordlists proyek — panggil tanpa nama untuk katalog", ref)
	}
	entries, err := countWordlistLines(path)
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
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			samples = append(samples, truncateRunes(line, 100))
			i++
		}
		ff.Close()
	}

	return registry.Output{Summary: registry.SummarySpec{
		Tool:     "wordlist_info",
		Status:   "ok",
		Counters: map[string]int64{"entries": int64(entries)},
		Fields: map[string]any{
			"ref": ref, "entries": entries, "bytes": st.Size(),
			"sha256": sum, "samples": samples, "path": path,
		},
		Notes: []string{
			fmt.Sprintf("%s — %d entri, %s, sha256:%s", ref, entries, formatHumanBytes(st.Size()), sum),
			"referensikan sebagai \"" + ref + "\" di param wordlist tool lain (mis. web_fuzz)",
		},
		Samples: samples,
	}}, nil
}
