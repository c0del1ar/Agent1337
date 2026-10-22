package tools

// fs_harness — file harness tools untuk alur kerja agentic di atas file
// milik user (CTF challenge, proyek kode): list_files, read_file,
// write_file. File dibaca langsung dari path aslinya (attachment
// live-reference — tidak ada salinan).
//
// Batas keamanan: SEMUA path datang dari referensi attachment yang
// di-resolve gateway (nama file persis / "folder/rel-path" / att:<id>) —
// himpunan tertutup atas lampiran giliran ini, tidak ada path sembarang.
// write_file ber-RiskLevel high → SELALU melewati gerbang persetujuan;
// read-only tools ber-RiskInfo.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"agent1337/internal/registry"
)

// fsListFilesCap membatasi entri yang dilaporkan list_files: folder
// challenge bisa berisi node_modules — tanpa cap, konteks model meledak.
const fsListFilesCap = 500

// fsReadDefaultBytes / fsReadMaxBytes: batas baca per panggilan.
const fsReadDefaultBytes = 64 << 10
const fsReadMaxBytes = 256 << 10

// fsWriteMaxBytes membatasi content write_file.
const fsWriteMaxBytes = 8 << 20

// grepMaxFiles membatasi jumlah file yang dipindai list_files... grep_files
// per giliran: folder raksasa (node_modules) tidak boleh menghabiskan
// giliran hanya untuk dipindai.
const grepMaxFiles = 5000

// grepMaxFileBytes: file lebih besar dari ini dilewati (bukan target grep).
const grepMaxFileBytes = 8 << 20

// grepSnippetChars membatasi panjang baris hasil.
const grepSnippetChars = 200

// isTextBytes: deteksi biner kasar dari head file — NUL byte atau UTF-8
// tidak valid berarti biner (dipakai read_file & grep_files).
func isTextBytes(b []byte) bool {
	if !utf8.Valid(b) {
		return false
	}
	for _, c := range b {
		if c == 0 {
			return false
		}
	}
	return true
}

// deniedPrefixes membaca kebijakan path yang di-inject gateway
// (Extra["deny_prefixes"], SettingPathDeny) — root yang diizinkan tidak
// boleh menjadi jalan pintas ke subtree yang dilarang saat traversal.
func deniedPrefixes(in registry.Input) []string {
	if in.Extra == nil {
		return nil
	}
	raw, _ := in.Extra["deny_prefixes"].([]string)
	return raw
}

// underDeniedPrefix: abs sama dengan prefix atau di bawahnya (batas
// komponen path, bukan substring).
func underDeniedPrefix(abs string, prefixes []string) bool {
	for _, p := range prefixes {
		if abs == p || strings.HasPrefix(abs, p+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// GrepFiles mengembalikan tool harness `grep_files`.
func GrepFiles() *registry.Tool {
	defResults := int64(50)
	maxResults := int64(200)
	return &registry.Tool{
		Name:      "grep_files",
		Version:   "1.0.0",
		Category:  "utility",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskInfo,
		InputKind: registry.InputFile,
		Description: "Search file contents under an attached folder (or a single attached file) with a regular expression (RE2). " +
			"Returns path:line snippets. Binary files are skipped. Reference root by attachment filename (e.g. root=\"chal\") " +
			"or by an absolute path the user typed themselves in the chat.",
		Params: []registry.Param{
			{Name: "root", Type: registry.ParamFile, Required: true,
				Description: "Attached folder or file reference by filename, e.g. \"chal\""},
			{Name: "pattern", Type: registry.ParamString, Required: true,
				Description: "Regular expression (RE2), e.g. \"flag\\{[^}]*\\}\""},
			{Name: "glob", Type: registry.ParamString, Required: false,
				Description: "Optional glob to filter files by relative path or name, e.g. \"*.txt\""},
			{Name: "ignore_case", Type: registry.ParamBool, Required: false,
				Default: false, Description: "Case-insensitive matching"},
			{Name: "max_results", Type: registry.ParamInt, Required: false,
				Default: &defResults, Min: &defResults, Max: &maxResults,
				Description: "Maximum matched lines returned (default 50, max 200)"},
		},
		Run: runGrepFiles,
	}
}

func runGrepFiles(_ context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	root, _ := in.Params["root"].(string)
	pattern, _ := in.Params["pattern"].(string)
	glob, _ := in.Params["glob"].(string)
	ignoreCase := boolParam(in.Params, "ignore_case", false)
	maxResults := intParam(in.Params, "max_results", 50)
	if root == "" {
		return registry.Output{}, fmt.Errorf("root kosong — isi param root dengan nama folder/file yang dilampirkan user")
	}
	if strings.TrimSpace(pattern) == "" {
		return registry.Output{}, fmt.Errorf("pattern kosong")
	}
	if ignoreCase {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return registry.Output{}, fmt.Errorf("pattern tidak sah: %w", err)
	}
	if maxResults < 1 {
		maxResults = 50
	}
	if maxResults > 200 {
		maxResults = 200
	}

	st, err := os.Stat(root)
	if err != nil {
		return registry.Output{}, fmt.Errorf("root tidak bisa dibaca: %w", err)
	}

	var (
		matches    int64
		scanned    int64
		binSkipped int64
		withMatch  int64
		truncated  bool
	)
	prefixes := deniedPrefixes(in)
	searchFile := func(path, rel string) {
		if truncated || matches >= maxResults || scanned >= grepMaxFiles {
			return
		}
		if abs, err := filepath.Abs(path); err == nil && underDeniedPrefix(abs, prefixes) {
			return // subtree terlarang (SettingPathDeny)
		}
		scanned++
		f, err := os.Open(path)
		if err != nil {
			return
		}
		data, err := io.ReadAll(io.LimitReader(f, grepMaxFileBytes))
		f.Close()
		if err != nil {
			return
		}
		// Deteksi biner dari head data (satu pembacaan — jangan buang
		// offset file dengan dua kali baca).
		headLen := 8 * 1024
		if len(data) < headLen {
			headLen = len(data)
		}
		if headLen > 0 && !isTextBytes(data[:headLen]) {
			binSkipped++
			return
		}
		found := false
		for i, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
			if matches >= maxResults {
				truncated = true
				return
			}
			if re.MatchString(line) {
				if !found {
					withMatch++
					found = true
				}
				matches++
				snippet := line
				if len(snippet) > grepSnippetChars {
					snippet = snippet[:grepSnippetChars] + "…"
				}
				ev.Row(registry.Row{Target: fmt.Sprintf("%s:%d", rel, i+1), State: snippet})
			}
		}
	}

	if !st.IsDir() {
		searchFile(root, filepath.Base(root))
	} else {
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil // file tak terbaca dilewati, pencarian lanjut
			}
			if d.IsDir() {
				return nil
			}
			if scanned >= grepMaxFiles {
				truncated = true
				return filepath.SkipAll
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return nil
			}
			if abs, err := filepath.Abs(p); err == nil && underDeniedPrefix(abs, prefixes) {
				return nil // subtree terlarang (SettingPathDeny)
			}
			if glob != "" {
				// Lihat runListFiles: pattern '/' harus dikonversi ke separator
				// platform dulu agar match di Windows (filepath.Match menganggap
				// '\' pemisah, jadi "src/*" gagal match "src\a.c").
				g := filepath.FromSlash(glob)
				mRel, errRel := filepath.Match(g, rel)
				mBase, errBase := filepath.Match(g, d.Name())
				if (errRel != nil || !mRel) && (errBase != nil || !mBase) {
					return nil
				}
			}
			if info, err := d.Info(); err == nil && info.Size() > grepMaxFileBytes {
				scanned++
				binSkipped++ // terlalu besar — diperlakukan sama dengan biner
				return nil
			}
			searchFile(p, rel)
			return nil
		})
	}

	notes := []string{fmt.Sprintf("pattern: %s", pattern)}
	if binSkipped > 0 {
		notes = append(notes, fmt.Sprintf("%d file dilewati (biner/terlalu besar)", binSkipped))
	}
	if truncated {
		notes = append(notes, fmt.Sprintf("dihentikan pada %d hasil — persempit pattern/glob atau naikkan max_results", maxResults))
	}
	if matches == 0 {
		notes = append(notes, "tidak ada yang cocok — coba pattern lebih longgar atau tanpa glob")
	}
	// Counter lewat emitter: finalize menimpa Summary.Counters dengan snapshot
	// emitter (taskmgr), jadi nilai Summary saja hilang di produksi.
	ev.Counter("matches", matches)
	ev.Counter("files_scanned", scanned)
	ev.Counter("files_with_match", withMatch)
	ev.Counter("files_skipped", binSkipped)
	return registry.Output{Summary: registry.SummarySpec{
		Tool: "grep_files", Status: "ok",
		Counters: map[string]int64{
			"matches":          matches,
			"files_scanned":    scanned,
			"files_with_match": withMatch,
			"files_skipped":    binSkipped,
		},
		Notes: notes,
	}}, nil
}

// ListFiles mengembalikan tool harness `list_files`.
func ListFiles() *registry.Tool {
	return &registry.Tool{
		Name:      "list_files",
		Version:   "1.0.0",
		Category:  "utility",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskInfo,
		InputKind: registry.InputFile,
		Description: "List files under a folder, recursively, up to 500 entries. " +
			"Pass the attachment filename as root (e.g. root=\"chal\" for an attached folder \"chal\"), or an absolute path the user typed themselves in the chat; " +
			"optional glob filters by relative path (e.g. \"*.txt\").",
		Params: []registry.Param{
			{Name: "root", Type: registry.ParamFile, Required: true,
				Description: "Attached folder (or file) reference by filename, e.g. \"chal\""},
			{Name: "glob", Type: registry.ParamString, Required: false,
				Description: "Optional glob matched against the relative path, e.g. \"src/*.c\""},
		},
		Run: runListFiles,
	}
}

func runListFiles(_ context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	root, _ := in.Params["root"].(string)
	if root == "" {
		return registry.Output{}, fmt.Errorf("root kosong — isi param root dengan nama folder yang dilampirkan user")
	}
	st, err := os.Stat(root)
	if err != nil {
		return registry.Output{}, fmt.Errorf("root tidak bisa dibaca: %w", err)
	}
	if !st.IsDir() {
		// File attachment: listing satu entri tetap berguna (konfirmasi ada).
		base := filepath.Base(root)
		ev.Row(registry.Row{Target: base, State: fmt.Sprintf("%d bytes", st.Size())})
		ev.Counter("files", 1)
		return registry.Output{Summary: registry.SummarySpec{
			Tool: "list_files", Status: "ok",
			Counters: map[string]int64{"files": 1},
			Samples:  []string{fmt.Sprintf("%s (%d bytes)", base, st.Size())},
			Notes:    []string{fmt.Sprintf("root %q is a file, not a folder — single entry listed", base)},
		}}, nil
	}

	pattern, _ := in.Params["glob"].(string)

	type entry struct {
		rel  string
		size int64
		dir  bool
	}
	var entries []entry
	truncated := false
	prefixes := deniedPrefixes(in)
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if abs, err := filepath.Abs(p); err == nil && underDeniedPrefix(abs, prefixes) {
			if d.IsDir() {
				return filepath.SkipDir // subtree terlarang (SettingPathDeny)
			}
			return nil
		}
		if len(entries) >= fsListFilesCap {
			truncated = true
			return filepath.SkipAll
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if pattern != "" {
			// Pattern user memakai '/' (docs contoh "src/*.c"); di Windows
			// separator path adalah '\' dan filepath.Match memperlakukannya
			// sebagai pemisah — "src/*" tidak akan match "src\a.c" tanpa
			// FromSlash.
			p := filepath.FromSlash(pattern)
			matchRel, errRel := filepath.Match(p, rel)
			matchBase, errBase := filepath.Match(p, d.Name())
			if (errRel != nil || !matchRel) && (errBase != nil || !matchBase) {
				if d.IsDir() {
					return nil // jangan descend — biar glob tetap murah
				}
				return nil
			}
		}
		entries = append(entries, entry{rel: rel, size: info.Size(), dir: d.IsDir()})
		return nil
	})
	if err != nil {
		return registry.Output{}, fmt.Errorf("list %s: %w", filepath.Base(root), err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].rel < entries[j].rel })

	for _, e := range entries {
		state := fmt.Sprintf("%d bytes", e.size)
		if e.dir {
			state = "dir"
		}
		ev.Row(registry.Row{Target: e.rel, State: state})
	}

	files := int64(0)
	for _, e := range entries {
		if !e.dir {
			files++
		}
	}
	notes := []string{fmt.Sprintf("root: %s", filepath.Base(root))}
	if truncated {
		notes = append(notes, fmt.Sprintf("truncated at %d entries — narrow with glob", fsListFilesCap))
	}
	ev.Counter("files", files)
	ev.Counter("dirs", int64(len(entries))-files)
	return registry.Output{Summary: registry.SummarySpec{
		Tool: "list_files", Status: "ok",
		Counters: map[string]int64{"files": files, "dirs": int64(len(entries)) - files},
		Samples:  []string{fmt.Sprintf("%d entries under %s", len(entries), filepath.Base(root))},
		Notes:    notes,
	}}, nil
}

// ReadFile mengembalikan tool harness `read_file`.
func ReadFile() *registry.Tool {
	maxBytes := int64(fsReadDefaultBytes)
	maxCap := int64(fsReadMaxBytes)
	return &registry.Tool{
		Name:      "read_file",
		Version:   "1.0.0",
		Category:  "utility",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskInfo,
		InputKind: registry.InputFile,
		Description: "Read a file and return its text content, up to max_bytes. " +
			"Reference by attachment filename (file=\"chal/src/main.c\" for a file inside the attached folder \"chal\") " +
			"or by the absolute path the user typed themselves in the chat (e.g. file=\"/home/me/Downloads/vuln.txt\"). " +
			"Binary files are not returned as text — use file_identify / strings_extract instead.",
		Params: []registry.Param{
			{Name: "file", Type: registry.ParamFile, Required: true,
				Description: "Attached file reference: filename, \"folder/rel-path\", or \"att:<attachment_id>\""},
			{Name: "max_bytes", Type: registry.ParamInt, Required: false,
				Default: &maxBytes, Min: &maxBytes, Max: &maxCap,
				Description: "Maximum bytes returned (default 64KB, max 256KB)"},
		},
		Run: runReadFile,
	}
}

func runReadFile(_ context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	path, _ := in.Params["file"].(string)
	if path == "" {
		return registry.Output{}, fmt.Errorf("file kosong — isi param file dengan nama file yang dilampirkan user")
	}
	limit := int64(fsReadDefaultBytes)
	if v, ok := in.Params["max_bytes"].(int64); ok && v > 0 {
		limit = v
	}
	if limit > fsReadMaxBytes {
		limit = fsReadMaxBytes
	}

	f, err := os.Open(path)
	if err != nil {
		return registry.Output{}, fmt.Errorf("buka file: %w", err)
	}
	defer f.Close()

	head := make([]byte, limit+1)
	n, err := io.ReadFull(f, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return registry.Output{}, fmt.Errorf("baca file: %w", err)
	}
	head = head[:n]
	truncated := int64(n) > limit
	if truncated {
		head = head[:limit]
	}

	name := filepath.Base(path)
	if !utf8.Valid(head) || strings.ContainsRune(string(head), 0) {
		return registry.Output{Summary: registry.SummarySpec{
			Tool: "read_file", Status: "ok",
			Notes: []string{fmt.Sprintf("%s is binary (%d bytes) — text not returned; use file_identify, strings_extract, or sample_meta", name, n)},
		}}, nil
	}

	payload, _ := json.Marshal(map[string]any{
		"file":      name,
		"size":      n,
		"truncated": truncated,
		"content":   string(head),
	})
	ev.Log("info", fmt.Sprintf("read_file: %s (%d bytes)", name, n))
	return registry.Output{Summary: registry.SummarySpec{
		Tool: "read_file", Status: "ok",
		Notes: []string{string(payload)},
	}}, nil
}

// WriteFile mengembalikan tool harness `write_file` — SATU-SATUNYA tool
// yang mengubah file user, jadi ber-RiskLevel high: gateway memarkirnya
// untuk persetujuan user SEBELUM eksekusi (juga di mode standard).
func WriteFile() *registry.Tool {
	return &registry.Tool{
		Name:      "write_file",
		Version:   "1.0.0",
		Category:  "utility",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskHigh,
		InputKind: registry.InputFile,
		Description: "Create or overwrite a file. Either pass file=<registered file or user-typed absolute path> to overwrite it, " +
			"or root=<attached folder or user-typed absolute folder> + rel_path=<path under it> to create one. " +
			"Requires user approval before it runs. Content is written verbatim (UTF-8, max 8MB).",
		Params: []registry.Param{
			{Name: "file", Type: registry.ParamFile, Required: false,
				Description: "Registered file to overwrite: filename, \"folder/rel-path\", or \"att:<attachment_id>\""},
			{Name: "root", Type: registry.ParamFile, Required: false,
				Description: "Attached folder to create the file under"},
			{Name: "rel_path", Type: registry.ParamString, Required: false,
				Description: "Path relative to root, e.g. \"src/exploit.py\" (no \"..\", no absolute paths)"},
			{Name: "content", Type: registry.ParamString, Required: true,
				Description: "Full file content to write"},
		},
		Run: runWriteFile,
	}
}

func runWriteFile(_ context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	content, _ := in.Params["content"].(string)
	if int64(len(content)) > fsWriteMaxBytes {
		return registry.Output{}, fmt.Errorf("content %d MB melebihi batas %d MB", len(content)>>20, fsWriteMaxBytes>>20)
	}

	fileRef, _ := in.Params["file"].(string)
	rootRef, _ := in.Params["root"].(string)
	relPath, _ := in.Params["rel_path"].(string)

	var target string
	switch {
	case fileRef != "":
		if rootRef != "" || relPath != "" {
			return registry.Output{}, fmt.Errorf("pakai file ATAU root+rel_path, bukan keduanya")
		}
		target = fileRef // sudah di-resolve gateway ke path terdaftar
	case rootRef != "":
		if relPath == "" {
			return registry.Output{}, fmt.Errorf("root dipakai tanpa rel_path")
		}
		root := rootRef // resolved gateway; wajib folder terdaftar
		st, err := os.Stat(root)
		if err != nil {
			return registry.Output{}, fmt.Errorf("root tidak bisa dibaca: %w", err)
		}
		if !st.IsDir() {
			return registry.Output{}, fmt.Errorf("root %s bukan folder", filepath.Base(root))
		}
		cleanRel := filepath.Clean(relPath)
		// IsLocal menolak absolut, rooted (mis. \etc\evil di Windows),
		// drive-relative (C:foo), reserved names, dan ".." — lebih ketat
		// dari cek IsAbs+prefix yang dulu lolos untuk path rooted Windows.
		if cleanRel == "." || !filepath.IsLocal(cleanRel) {
			return registry.Output{}, fmt.Errorf("rel_path %q harus di dalam root (tanpa \"..\", tanpa path absolut)", relPath)
		}
		target = filepath.Join(root, cleanRel)
	default:
		return registry.Output{}, fmt.Errorf("isi param file (overwrite) atau root+rel_path (buat baru)")
	}

	// Re-verify target tetap di bawah root ketika menulis via folder —
	// bela dua lapis terhadap symlink/kenaikan direktori.
	if rootRef != "" {
		if rel, err := filepath.Rel(rootRef, target); err != nil || rel == ".." ||
			strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return registry.Output{}, fmt.Errorf("target keluar dari root")
		}
	}
	if dir := filepath.Dir(target); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return registry.Output{}, fmt.Errorf("siapkan folder: %w", err)
		}
	}
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		return registry.Output{}, fmt.Errorf("tulis file: %w", err)
	}

	sum := sha256.Sum256([]byte(content))
	ev.Log("info", fmt.Sprintf("write_file: %s (%d bytes)", filepath.Base(target), len(content)))
	ev.Row(registry.Row{Target: filepath.Base(target), State: fmt.Sprintf("%d bytes written", len(content))})
	ev.Counter("bytes_written", int64(len(content)))
	payload, _ := json.Marshal(map[string]any{
		"file":   filepath.Base(target),
		"path":   target,
		"bytes":  len(content),
		"sha256": hex.EncodeToString(sum[:]),
	})
	return registry.Output{Summary: registry.SummarySpec{
		Tool: "write_file", Status: "ok",
		Counters: map[string]int64{"bytes_written": int64(len(content))},
		Samples:  []string{fmt.Sprintf("%s: %d bytes written", filepath.Base(target), len(content))},
		Notes:    []string{string(payload)},
	}}, nil
}

// editFileMaxBytes membatasi ukuran file yang bisa diedit: edit membaca
// seluruh isi ke memori untuk pencarian string.
const editFileMaxBytes = 8 << 20

// EditFile mengembalikan tool harness `edit_file` — penggantian string
// presisi (search/replace) pada file milik user. RiskHigh: selalu lewat
// gerbang persetujuan, seperti write_file.
func EditFile() *registry.Tool {
	return &registry.Tool{
		Name:      "edit_file",
		Version:   "1.0.0",
		Category:  "utility",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskHigh,
		InputKind: registry.InputFile,
		Description: "Edit a text file by exact string replacement: old_string is replaced with new_string (first occurrence, or all with replace_all=true). " +
			"Reference the file like read_file (\"chal/src/main.c\", or an absolute path the user typed themselves). " +
			"Requires user approval. For creating whole files use write_file.",
		Params: []registry.Param{
			{Name: "file", Type: registry.ParamFile, Required: true,
				Description: "Attached file reference: filename, \"folder/rel-path\", or \"att:<attachment_id>\""},
			{Name: "old_string", Type: registry.ParamString, Required: true,
				Description: "Exact text to replace — must be unique in the file unless replace_all=true"},
			{Name: "new_string", Type: registry.ParamString, Required: true,
				Description: "Replacement text (may be empty to delete)"},
			{Name: "replace_all", Type: registry.ParamBool, Required: false,
				Default: false, Description: "Replace every occurrence instead of just the first"},
		},
		Run: runEditFile,
	}
}

func runEditFile(_ context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	path, _ := in.Params["file"].(string)
	if path == "" {
		return registry.Output{}, fmt.Errorf("file kosong — isi param file dengan nama file yang dilampirkan user")
	}
	oldStr, _ := in.Params["old_string"].(string)
	newStr, _ := in.Params["new_string"].(string)
	replaceAll := boolParam(in.Params, "replace_all", false)
	if oldStr == "" {
		return registry.Output{}, fmt.Errorf("old_string kosong — isi teks yang mau diganti persis seperti di file")
	}

	f, err := os.Open(path)
	if err != nil {
		return registry.Output{}, fmt.Errorf("buka file: %w", err)
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return registry.Output{}, fmt.Errorf("stat file: %w", err)
	}
	if st.Size() > editFileMaxBytes {
		f.Close()
		return registry.Output{}, fmt.Errorf("file %d MB melebihi batas edit %d MB", st.Size()>>20, editFileMaxBytes>>20)
	}
	mode := st.Mode().Perm()
	content, err := io.ReadAll(f)
	f.Close()
	if err != nil {
		return registry.Output{}, fmt.Errorf("baca file: %w", err)
	}
	if !utf8.Valid(content) || strings.ContainsRune(string(content), 0) {
		return registry.Output{}, fmt.Errorf("%s adalah file biner — edit_file hanya untuk teks; pakai write_file untuk menulis ulang", filepath.Base(path))
	}

	name := filepath.Base(path)
	updated, n, err := applyEdit(string(content), oldStr, newStr, replaceAll, name)
	if err != nil {
		return registry.Output{}, err
	}
	if err := os.WriteFile(path, []byte(updated), mode); err != nil {
		return registry.Output{}, fmt.Errorf("tulis file: %w", err)
	}

	sum := sha256.Sum256([]byte(updated))
	ev.Log("info", fmt.Sprintf("edit_file: %s (%d replacement)", name, n))
	ev.Row(registry.Row{Target: name, State: fmt.Sprintf("%d replacement", n)})
	ev.Counter("replacements", int64(n))
	payload, _ := json.Marshal(map[string]any{
		"file":         name,
		"path":         path,
		"replacements": n,
		"bytes":        len(updated),
		"sha256":       hex.EncodeToString(sum[:]),
	})
	return registry.Output{Summary: registry.SummarySpec{
		Tool: "edit_file", Status: "ok",
		Counters: map[string]int64{"replacements": int64(n)},
		Samples:  []string{fmt.Sprintf("%s: %d replacement, %d bytes", name, n, len(updated))},
		Notes:    []string{string(payload)},
	}}, nil
}

// applyEdit menerapkan semantik edit_file pada isi teks: old_string harus
// unik (kecuali replaceAll), new_string boleh kosong (penghapusan).
// Dipakai tool SAAT eksekusi dan gateway SAAT membangun preview diff
// persetujuan — satu sumber kebenaran, preview tidak bisa menyesatkan.
func applyEdit(content, oldStr, newStr string, replaceAll bool, name string) (string, int, error) {
	count := strings.Count(content, oldStr)
	switch {
	case count == 0:
		return "", 0, fmt.Errorf("old_string tidak ditemukan di %s — baca file dengan read_file dulu dan salin teksnya persis", name)
	case count > 1 && !replaceAll:
		return "", 0, fmt.Errorf("old_string muncul %d kali di %s — perpanjang old_string agar unik, atau pakai replace_all=true", count, name)
	}
	if replaceAll {
		return strings.ReplaceAll(content, oldStr, newStr), count, nil
	}
	return strings.Replace(content, oldStr, newStr, 1), 1, nil
}

// ApprovalDiff membuat preview diff untuk tool file-harness yang
// diparkir di gerbang persetujuan — user melihat APA yang akan berubah
// sebelum menyetujui. "" bila preview tidak tersedia (bukan tool file
// harness, file tidak terbaca, atau tidak ada perubahan). Best-effort:
// kegagalan baca tidak boleh menghalangi persetujuan itu sendiri.
func ApprovalDiff(toolName string, clean map[string]any) string {
	switch toolName {
	case "edit_file":
		path, _ := clean["file"].(string)
		oldStr, _ := clean["old_string"].(string)
		newStr, _ := clean["new_string"].(string)
		replaceAll := boolParam(clean, "replace_all", false)
		if path == "" || oldStr == "" {
			return ""
		}
		f, err := os.Open(path)
		if err != nil {
			return ""
		}
		content, err := io.ReadAll(io.LimitReader(f, editFileMaxBytes))
		f.Close()
		if err != nil {
			return ""
		}
		updated, _, err := applyEdit(string(content), oldStr, newStr, replaceAll, filepath.Base(path))
		if err != nil {
			return ""
		}
		return DiffPreview(filepath.Base(path), string(content), updated)

	case "write_file":
		content, _ := clean["content"].(string)
		fileRef, _ := clean["file"].(string)
		rootRef, _ := clean["root"].(string)
		relPath, _ := clean["rel_path"].(string)
		var target string
		switch {
		case fileRef != "":
			target = fileRef // sudah di-resolve gateway
		case rootRef != "" && relPath != "":
			cleanRel := filepath.Clean(relPath)
			if cleanRel == "." || !filepath.IsLocal(cleanRel) {
				return ""
			}
			target = filepath.Join(rootRef, cleanRel)
		default:
			return ""
		}
		var old string
		if b, err := os.ReadFile(target); err == nil {
			old = string(b)
		}
		return DiffPreview(filepath.Base(target), old, content)
	}
	return ""
}
