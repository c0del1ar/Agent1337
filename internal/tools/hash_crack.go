package tools

// hash_crack (ticket #68): consumer pertama pattern binary wrapper yang
// SESUNGGUHNYA dipakai produksi — dictionary attack lewat hashcat ATAU
// john (entri alternatif "hashcat|john" di Tool.Binaries; cukup satu).
//
// Batas yang disengaja:
//   - HANYA mode dictionary (wordlist) — mask/bruteforce tanpa batas
//     komputasi tidak masuk sini.
//   - Tipe hash dideteksi dari format ($1$, $2x$, $5$, $6$, $NT$, panjang
//     hex) — tool ini SENDIRI identifiernya (tidak ada tool deteksi tipe
//     password-hash sebelumnya); param hash_type menimpa deteksi.
//   - Dump campur multi-tipe: maksimum 4 grup tipe, 5000 baris —
//     cracking bukan pekerjaan tanpa batas.
//   - Kelas offensive (ADR 0001): wajib program scope + persetujuan.

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"agent1337/internal/nativefirst"
	"agent1337/internal/registry"
)

// hashFormat padanan format antar engine untuk satu tipe hash.
type hashFormat struct {
	hashcatMode string
	johnFormat  string
}

// hashTypes tabel penerjemah: nama umum (param hash_type) ↔ mode/format.
var hashTypes = map[string]hashFormat{
	"md5":         {hashcatMode: "0", johnFormat: "raw-md5"},
	"sha1":        {hashcatMode: "100", johnFormat: "raw-sha1"},
	"sha256":      {hashcatMode: "1400", johnFormat: "raw-sha256"},
	"sha512":      {hashcatMode: "1800", johnFormat: "raw-sha512"},
	"md5crypt":    {hashcatMode: "500", johnFormat: "md5crypt"},
	"sha256crypt": {hashcatMode: "7400", johnFormat: "sha256crypt"},
	"sha512crypt": {hashcatMode: "1800", johnFormat: "sha512crypt"},
	"bcrypt":      {hashcatMode: "3200", johnFormat: "bcrypt"},
	"ntlm":        {hashcatMode: "1000", johnFormat: "nt"},
}

// hashHexLen panjang hex → tipe raw.
var hashHexLen = map[int]string{32: "md5", 40: "sha1", 64: "sha256", 128: "sha512"}

// hashCryptPrefix prefiks format crypt Unix → tipe.
var hashCryptPrefix = []struct{ prefix, tipe string }{
	{"$1$", "md5crypt"},
	{"$2a$", "bcrypt"}, {"$2b$", "bcrypt"}, {"$2y$", "bcrypt"},
	{"$5$", "sha256crypt"},
	{"$6$", "sha512crypt"},
	{"$NT$", "ntlm"},
}

// hashLimits batas pemrosesan dump.
const (
	hashLinesMax     = 5000
	hashGroupsMax    = 4
	hashRowsMax      = 200 // baris cracked yang jadi Row; sisanya di artifact
	hashTargetMaxRun = 72  // hash dipotong di Row (artifact menyimpan utuh)
)

var hashNTNoise = regexp.MustCompile(`^\$NT\$`)

// extractHash ambil hash dari satu baris dump: "user:hash" → hash
// (kolom terakhir setelah ':'), "hash" → hash apa adanya. Baris
// kosong/komentar → "".
func extractHash(line string) string {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return ""
	}
	if i := strings.LastIndex(line, ":"); i >= 0 {
		return strings.TrimSpace(line[i+1:])
	}
	return line
}

// detectHashType deteksi tipe dari bentuk hash. "" = tidak dikenal.
func detectHashType(h string) string {
	for _, p := range hashCryptPrefix {
		if strings.HasPrefix(h, p.prefix) {
			return p.tipe
		}
	}
	bare := hashNTNoise.ReplaceAllString(h, "")
	if n := len(bare); n%2 == 0 && isHex(bare) {
		if tipe, ok := hashHexLen[n]; ok {
			return tipe
		}
	}
	return ""
}

// resolveHashType param hash_type: nama dari tabel, ATAU digit murni
// (mode hashcat) — digit diterima apa adanya (hashFormat tanpa padanan
// john), dan bila engine terpilih john, grup itu ditolak dengan pesan
// yang jelas di run time (runJohnGroup), bukan di sini: engine baru
// diketahui setelah PickBinary.
func resolveHashType(param string) (string, hashFormat, error) {
	if f, ok := hashTypes[param]; ok {
		return param, f, nil
	}
	if isNumeric(param) {
		return param, hashFormat{hashcatMode: param}, nil
	}
	return "", hashFormat{}, fmt.Errorf("hash_type %q tidak dikenal (pilihan: %s)", param, knownHashTypes())
}

func knownHashTypes() string {
	names := make([]string, 0, len(hashTypes))
	for n := range hashTypes {
		names = append(names, n)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

func isNumeric(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// hashTimeoutDefault anggaran proses bawaan — satu sumber untuk Default
// manifest dan fallback Run.
const hashTimeoutDefault = 600000

// HashCrack mengembalikan definisi tool `hash_crack`.
func HashCrack() *registry.Tool {
	nativefirst.Register("hash_crack", "hash cracking (hashcat/john)", "hashcat", "john")

	return &registry.Tool{
		Name:      "hash_crack",
		Version:   "0.1.0",
		Category:  "analysis",
		Kind:      registry.KindScanner,
		RiskLevel: registry.RiskHigh,
		Offensive: true, // kelas offensive (ADR 0001)
		Binaries:  []string{"hashcat|john"},
		InputKind: registry.InputFile,
		// Baris cracked rantai-able (GLOSSARY: task:<id>) ke tool
		// lanjutan — mis. demonstrasi dampak kredensial.
		ChainStates: []string{"cracked"},
		MitreID:     "T1110.002",
		MitreName:   "Brute Force: Password Cracking",
		Description: "Dictionary-attack password hashes via hashcat OR john (whichever is installed). Hash types are auto-detected from the dump ($1$, $2x$, $5$, $6$, $NT$, hex length) and grouped per type; hash_type overrides detection. Dictionary ONLY — no mask/bruteforce. Offensive-class: requires the project's loaded program scope and approval. Attach the hash dump and the wordlist; cracked pairs land as rows plus the potfile artifact.",
		Params: []registry.Param{
			{Name: "hashes", Type: registry.ParamFile, Required: true,
				Description: "Hash dump, one per line — \"user:hash\" rows are fine (last colon field is taken), \"att:<attachment_id>\" (max 5000 lines)"},
			{Name: "wordlist", Type: registry.ParamFile, Required: true,
				Description: "Dictionary wordlist, one candidate per line, \"att:<attachment_id>\""},
			{Name: "hash_type", Type: registry.ParamString,
				Description: "Override auto-detection: name (" + knownHashTypes() + ") or hashcat mode digits (hashcat-only runs)"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: hashTimeoutDefault, Min: i64(10000), Max: i64(1800000),
				Description: "Kill the whole process tree after this many milliseconds"},
		},
		Run: runHashCrack,
	}
}

// hashGroup satu grup tipe: mode/format + baris hash mentahnya.
type hashGroup struct {
	tipe  string
	fmt   hashFormat
	lines []string
}

func runHashCrack(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	engine := PickBinary("hashcat|john")
	if engine == "" {
		// Gateway seharusnya menolak lebih awal; pengaman kedua.
		return registry.Output{}, fmt.Errorf("binary tidak terpasang: hashcat|john — instal minimal satu (keputusan operator)")
	}
	hashPath, _ := in.Params["hashes"].(string)
	wordPath, _ := in.Params["wordlist"].(string)
	if hashPath == "" || wordPath == "" {
		return registry.Output{}, fmt.Errorf("hashes dan wordlist wajib diisi (att:<attachment_id>)")
	}

	// Baca dump TERBATAS: scanner dengan cap baris — dump raksasa tidak
	// boleh ter-slurp utuh ke memori sebelum batas diterapkan.
	f, err := os.Open(hashPath)
	if err != nil {
		return registry.Output{}, fmt.Errorf("baca hash dump: %w", err)
	}
	defer f.Close()

	// hash_type divalidasi SEKALI di awal — nilai asing ditolak dengan
	// pesan lengkap, bukan membentuk grup sampah yang memakan slot.
	hashTypeParam := strParam(in.Params, "hash_type", "")
	if hashTypeParam != "" {
		if _, _, err := resolveHashType(hashTypeParam); err != nil {
			return registry.Output{}, err
		}
	}

	total, skipped, groups := 0, 0, map[string]*hashGroup{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		if total >= hashLinesMax {
			break
		}
		h := extractHash(sc.Text())
		if h == "" {
			continue
		}
		total++
		tipe := hashTypeParam
		if tipe == "" {
			tipe = detectHashType(h)
		}
		if tipe == "" {
			skipped++
			continue
		}
		g, ok := groups[tipe]
		if !ok {
			if len(groups) >= hashGroupsMax {
				skipped++
				continue
			}
			_, fmtHash, resErr := resolveHashType(tipe)
			if resErr != nil {
				skipped++
				continue
			}
			g = &hashGroup{tipe: tipe, fmt: fmtHash}
			groups[tipe] = g
		}
		g.lines = append(g.lines, h)
	}
	if len(groups) == 0 {
		return registry.Output{}, fmt.Errorf("tidak ada hash yang dikenali (%d baris dibaca, %d dilewati) — cek format dump atau isi hash_type", total, skipped)
	}

	timeoutMS := int64(600000)
	if t, ok := in.Params["timeout_ms"].(int64); ok {
		timeoutMS = t
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMS)*time.Millisecond)
	defer cancel()

	ev.Counter("hashes", int64(total))
	ev.Counter("skipped", int64(skipped))
	ev.Counter("types", int64(len(groups)))

	cracked := 0
	var artifacts []registry.ArtifactRef
	notes := []string{fmt.Sprintf("engine: %s — %d hash / %d tipe / %d dilewati", engine, total, len(groups), skipped)}
	names := make([]string, 0, len(groups))
	for t := range groups {
		names = append(names, t)
	}
	sort.Strings(names)

	for _, tipe := range names {
		g := groups[tipe]
		if err := os.WriteFile(g.hashFile(in.Workdir), []byte(strings.Join(g.lines, "\n")+"\n"), 0o600); err != nil {
			return registry.Output{}, err
		}
		artifacts = append(artifacts, registry.ArtifactRef{Name: "hashes-" + tipe + ".txt", Kind: "text", Entries: int64(len(g.lines))})
		var n int
		var runErr error
		if engine == "hashcat" {
			n, runErr = runHashcatGroup(runCtx, ev, in.Workdir, g, wordPath)
		} else {
			n, runErr = runJohnGroup(runCtx, ev, in.Workdir, g, wordPath)
		}
		cracked += n
		if runErr != nil {
			ev.Log("warn", fmt.Sprintf("grup %s: %v", tipe, runErr))
		}
	}
	// Potfile + cracked per-tipe: SELURUH pasangan cracked hidup di sini —
	// Row hanya sampai hashRowsMax; sisanya diambil dari artifact.
	if fileNonEmpty(filepath.Join(in.Workdir, "pot")) {
		artifacts = append(artifacts, registry.ArtifactRef{Name: "pot", Kind: "text"})
	}
	if engine == "hashcat" {
		for _, tipe := range names {
			if fileNonEmpty(filepath.Join(in.Workdir, "cracked-"+tipe+".txt")) {
				artifacts = append(artifacts, registry.ArtifactRef{Name: "cracked-" + tipe + ".txt", Kind: "text"})
			}
		}
	}
	ev.Counter("cracked", int64(cracked))
	notes = append(notes, fmt.Sprintf("cracked: %d (baris Row dibatasi %d; seluruhnya di potfile artifact)", cracked, hashRowsMax))
	for _, t := range names {
		notes = append(notes, fmt.Sprintf("tipe %s: %d hash", t, len(groups[t].lines)))
	}

	return registry.Output{Summary: registry.SummarySpec{
		Tool:   "hash_crack",
		Status: "ok",
		Counters: map[string]int64{
			"hashes": int64(total), "cracked": int64(cracked),
			"skipped": int64(skipped), "types": int64(len(groups)),
		},
		Notes: notes,
	}, Artifacts: artifacts}, nil
}

// fileNonEmpty melapor apakah file ada dan berisi — kandidat artifact.
func fileNonEmpty(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Size() > 0
}

// emitCracked mem-parsing baris "hash:plaintext" (format potfile john/
// hashcat) menjadi Row — dibatasi hashRowsMax; pemanggil menjamin
// artifact menyimpan seluruhnya.
func emitCracked(ev registry.Emitter, engine, tipe string, lines []string) int {
	n := 0
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || !strings.Contains(line, ":") {
			continue
		}
		i := strings.Index(line, ":")
		hash, plain := line[:i], line[i+1:]
		n++
		if n <= hashRowsMax {
			ev.Row(registry.Row{
				Target: truncateRunes(hash, hashTargetMaxRun),
				State:  "cracked",
				Detail: "plaintext: " + sanitizeDetail(plain),
				Extra: extraJSON(map[string]any{
					"engine": engine, "hash_type": tipe,
				}),
			})
		}
	}
	return n
}

// runHashcatGroup satu grup via hashcat: potfile ditambahkan sendiri ke
// dalam workdir — status machine-nya tidak di-parse, hasil dibaca dari
// file -o (format baris sama dengan potfile: hash:plaintext).
func runHashcatGroup(ctx context.Context, ev registry.Emitter, workdir string, g *hashGroup, wordlist string) (int, error) {
	mode := g.fmt.hashcatMode
	if mode == "" {
		return 0, fmt.Errorf("tipe %s tanpa mode hashcat", g.tipe)
	}
	pot := filepath.Join(workdir, "pot")
	out := filepath.Join(workdir, "cracked-"+g.tipe+".txt")
	args := []string{"-m", mode, "-a", "0", "--potfile-path", pot,
		"-o", out, g.hashFile(workdir), wordlist}
	if _, err := RunWrapped(ctx, ev, workdir, "hashcat", args,
		func(string) (registry.Row, bool) { return registry.Row{}, false }); err != nil {
		return 0, err
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		return 0, nil // tidak ada yang cracked — bukan error
	}
	return emitCracked(ev, "hashcat", g.tipe, strings.Split(string(raw), "\n")), nil
}

// runJohnGroup satu grup via john: crack dulu (--pot di workdir, file
// hash per-grup — konsisten dengan hashcat), lalu --show mengubah pot
// menjadi pasangan hash:plaintext di stdout.
func runJohnGroup(ctx context.Context, ev registry.Emitter, workdir string, g *hashGroup, wordlist string) (int, error) {
	f := g.fmt.johnFormat
	if f == "" {
		return 0, fmt.Errorf("tipe %s (mode hashcat %s) tidak punya padanan format john — pakai hashcat atau nama tipe lain", g.tipe, g.fmt.hashcatMode)
	}
	pot := filepath.Join(workdir, "pot")
	groupFile := g.hashFile(workdir)
	args := []string{"--format=" + f, "--wordlist=" + wordlist, "--pot=" + pot, groupFile}
	if _, err := RunWrapped(ctx, ev, workdir, "john", args,
		func(string) (registry.Row, bool) { return registry.Row{}, false }); err != nil {
		return 0, err
	}
	var cracked int
	_, err := RunWrapped(ctx, ev, workdir, "john",
		[]string{"--format=" + f, "--pot=" + pot, "--show", groupFile},
		func(line string) (registry.Row, bool) {
			i := strings.Index(line, ":")
			if i <= 0 {
				return registry.Row{}, false
			}
			cracked++
			hash, plain := line[:i], line[i+1:]
			ev.Row(registry.Row{
				Target: sanitizeDetail(truncateRunes(hash, hashTargetMaxRun)),
				State:  "cracked",
				Detail: "plaintext: " + sanitizeDetail(plain),
				Extra:  extraJSON(map[string]any{"engine": "john", "hash_type": g.tipe}),
			})
			return registry.Row{}, false // Row sudah dikirim manual
		})
	if err != nil {
		return cracked, err
	}
	return cracked, nil
}

// hashFile path file hash grup — hashcat dipanggil per grup.
func (g *hashGroup) hashFile(workdir string) string {
	return filepath.Join(workdir, "hashes-"+g.tipe+".txt")
}
