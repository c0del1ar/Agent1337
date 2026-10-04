package tools

// hash_lookup — hitung & bandingkan hash file (M-E, PLAN/10 §2.4:
// "Compute & compare hashes (offline, no external API)").
// READ-ONLY + OFFLINE: md5/sha1/sha256 dihitung lokal secara streaming
// (satu pass, buffer 1MB), lalu dibandingkan dengan list hash milik user
// bila ada. TIDAK ADA panggilan jaringan/API eksternal sama sekali.
//
// List user: teks polos, satu hash per baris, algo terdeteksi dari
// panjang hex (32=md5, 40=sha1, 64=sha256); baris kosong dan komentar
// '#' diabaikan; perbandingan case-insensitive (disimpan lowercase).

import (
	"bufio"
	"context"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"agent1337/internal/registry"
)

// HashLookupBufSize buffer streaming pembacaan sampel.
const HashLookupBufSize = 1 << 20 // 1MB

// HashLookupMaxListEntries cap entri list yang diparse — overflow tetap
// dihitung dan dilaporkan (list raksasa tidak boleh menghabiskan memori).
const HashLookupMaxListEntries = 500_000

// hashAlgos urutan tetap algo — menentukan urutan baris hasil dan urutan
// pencocokan. Jangan pernah iterasi map untuk urutan ini.
var hashAlgos = []string{"md5", "sha1", "sha256"}

// digestSet tiga digest hex sampel (huruf kecil), akses by nama algo.
type digestSet struct {
	MD5    string
	SHA1   string
	SHA256 string
}

// get mengembalikan digest untuk algo; algo tak dikenal → "".
func (d digestSet) get(algo string) string {
	switch algo {
	case "md5":
		return d.MD5
	case "sha1":
		return d.SHA1
	case "sha256":
		return d.SHA256
	default:
		return ""
	}
}

// hashList hasil parse file list user.
type hashList struct {
	sets     map[string]map[string]bool // algo → set hash (lowercase)
	entries  int
	skipped  int
	overflow bool
}

// hashListInfo versi JSON info list pada artifact.
type hashListInfo struct {
	Provided bool `json:"provided"`
	Entries  int  `json:"entries"`
	Skipped  int  `json:"skipped,omitempty"`
	Overflow bool `json:"overflow,omitempty"`
	MD5      int  `json:"md5"`
	SHA1     int  `json:"sha1"`
	SHA256   int  `json:"sha256"`
}

// hashLookupReport isi artifact hash_lookup.json.
type hashLookupReport struct {
	Filename  string       `json:"filename"`
	SizeBytes int64        `json:"sizeBytes"`
	MD5       string       `json:"md5"`
	SHA1      string       `json:"sha1"`
	SHA256    string       `json:"sha256"`
	List      hashListInfo `json:"list"`
	Matches   []string     `json:"matches,omitempty"` // algo yang cocok, urutan tetap
}

// HashLookup membuat tool `hash_lookup`.
func HashLookup() *registry.Tool {
	return &registry.Tool{
		Name:        "hash_lookup",
		Version:     "1.0.0",
		Category:    "analysis",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Compute MD5/SHA-1/SHA-256 of a sample (streamed locally) and compare them against an optional user-supplied plain-text hash list — fully offline, no external API is ever queried. Matches mean the sample appears in your list; nothing else. Pass files as \"att:<attachment_id>\".",
		Params: []registry.Param{
			{Name: "sample", Type: registry.ParamFile, Required: true,
				Description: "File to hash, \"att:<attachment_id>\""},
			{Name: "list", Type: registry.ParamFile, Required: false,
				Description: "Optional plain-text list of reference hashes, one per line (md5/sha1/sha256 auto-detected by length; empty lines and #comments ignored), \"att:<attachment_id>\""},
		},
		Run: runHashLookup,
	}
}

func runHashLookup(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	path, _ := in.Params["sample"].(string)
	if path == "" {
		return registry.Output{}, fmt.Errorf("sample kosong — isi param sample dengan att:<id>")
	}
	listPath, _ := in.Params["list"].(string)

	f, err := os.Open(path)
	if err != nil {
		return registry.Output{}, fmt.Errorf("buka sampel: %w", err)
	}
	defer f.Close()
	name := filepath.Base(path)
	ev.Log("info", "hash lookup (offline): "+name)

	st, err := f.Stat()
	if err != nil {
		return registry.Output{}, fmt.Errorf("stat sampel: %w", err)
	}

	// Satu pass streaming untuk ketiga algo sekaligus (buffer 1MB).
	h256, h1, hmd5 := sha256.New(), sha1.New(), md5.New()
	if _, err := io.CopyBuffer(io.MultiWriter(h256, h1, hmd5), f, make([]byte, HashLookupBufSize)); err != nil {
		return registry.Output{}, fmt.Errorf("hitung hash: %w", err)
	}
	digests := digestSet{
		MD5:    hex.EncodeToString(hmd5.Sum(nil)),
		SHA1:   hex.EncodeToString(h1.Sum(nil)),
		SHA256: hex.EncodeToString(h256.Sum(nil)),
	}

	var hl hashList
	listProvided := false
	if listPath != "" {
		lf, err := os.Open(listPath)
		if err != nil {
			return registry.Output{}, fmt.Errorf("buka list: %w", err)
		}
		defer lf.Close()
		listProvided = true
		hl = parseHashList(lf)
	}

	// Pencocokan: urutan tetap hashAlgos, bukan iterasi map.
	var matches []string
	for _, algo := range hashAlgos {
		if hl.sets[algo][digests.get(algo)] {
			matches = append(matches, algo)
		}
	}

	listInfo := hashListInfo{
		Provided: listProvided,
		Entries:  hl.entries,
		Skipped:  hl.skipped,
		Overflow: hl.overflow,
	}
	for _, algo := range hashAlgos {
		switch algo {
		case "md5":
			listInfo.MD5 = len(hl.sets[algo])
		case "sha1":
			listInfo.SHA1 = len(hl.sets[algo])
		case "sha256":
			listInfo.SHA256 = len(hl.sets[algo])
		}
	}

	rep := hashLookupReport{
		Filename:  name,
		SizeBytes: st.Size(),
		MD5:       digests.MD5,
		SHA1:      digests.SHA1,
		SHA256:    digests.SHA256,
		List:      listInfo,
		Matches:   matches,
	}

	if b, err := json.MarshalIndent(rep, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "hash_lookup.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	ev.Counter("list_entries", int64(hl.entries))
	ev.Counter("matches", int64(len(matches)))

	// Baris hash — urutan tetap md5, sha1, sha256.
	for _, algo := range hashAlgos {
		ev.Row(registry.Row{Target: name, State: algo, Detail: digests.get(algo)})
	}
	// Baris kecocokan — kecocokan berarti sampel ada di list user.
	for _, algo := range matches {
		ev.Row(registry.Row{Target: name, State: "match:" + algo,
			Detail: "hash sampel ADA di list user (offline compare — bukan kesimpulan malicious)"})
	}

	notes := []string{"offline only — no external lookup performed"}
	switch {
	case !listProvided:
		notes = append(notes, "no list provided — hashes computed for manual/reference use")
	case hl.entries == 0:
		notes = append(notes, "list disediakan tetapi tidak ada entri hash valid (harus hex 32/40/64 karakter) — hash hanya untuk pemakaian manual/referensi")
	}
	if hl.skipped > 0 {
		notes = append(notes, fmt.Sprintf("%d baris list dilewati (bukan hex 32/40/64 karakter)", hl.skipped))
	}
	if hl.overflow {
		notes = append(notes, fmt.Sprintf("list dipotong pada %d entri", HashLookupMaxListEntries))
	}
	if len(matches) > 0 {
		notes = append(notes, fmt.Sprintf("kecocokan: %s — sampel ada di list yang user berikan", strings.Join(matches, ", ")))
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "hash_lookup", Status: "ok",
			Counters: map[string]int64{
				"list_entries": int64(hl.entries),
				"matches":      int64(len(matches)),
			},
			Samples: []string{
				"md5=" + digests.MD5,
				"sha1=" + digests.SHA1,
				"sha256=" + digests.SHA256,
			},
			Notes: notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "hash_lookup.json", Kind: "json"}},
	}, nil
}

// parseHashList baca list hash baris-per-baris: trim spasi, abaikan baris
// kosong dan komentar '#', deteksi algo dari panjang hex, simpan lowercase
// (perbandingan case-insensitive). Cap entri dengan flag overflow.
func parseHashList(r io.Reader) hashList {
	hl := hashList{sets: map[string]map[string]bool{
		"md5": {}, "sha1": {}, "sha256": {},
	}}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.ToLower(line)
		algo := classifyHashLen(line)
		if algo == "" || !isHexLower(line) {
			hl.skipped++
			continue
		}
		if hl.entries >= HashLookupMaxListEntries {
			hl.overflow = true
			continue
		}
		hl.entries++
		hl.sets[algo][line] = true
	}
	return hl
}

// classifyHashLen deteksi algo dari panjang hex: 32=md5, 40=sha1,
// 64=sha256; selain itu "" (bukan panjang hash yang dikenal).
func classifyHashLen(s string) string {
	switch len(s) {
	case 32:
		return "md5"
	case 40:
		return "sha1"
	case 64:
		return "sha256"
	default:
		return ""
	}
}

// isHexLower true bila s tidak kosong dan semua karakternya hex kecil/digit.
func isHexLower(s string) bool {
	if len(s) == 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
