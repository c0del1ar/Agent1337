package tools

// password_audit — audit kekuatan password OFFLINE terhadap hash milik
// USER SENDIRI (M-C, PLAN/10 §2.2: T1110.002).
//
// BATAS ETIKA (PLAN/10 §0 + catatan §2.2):
//   - OFFLINE: hash dari file/teks milik user di mesin ini; TIDAK ADA
//     koneksi jaringan di tool ini. Bukan credential stuffing, bukan
//     brute force online.
//   - RiskLevel=high di manifest → persetujuan user via gate M-A.
//   - Kandidat password dari wordlist embedded (bertanggal, kecil) +
//     varian terbatas — bukan rainbow table, bukan GPU cracking.
//
// Format hash yang didukung: md5/sha1/sha256 tanpa salt (deteksi panjang),
// format "md5:<hex>" / "sha1:<hex>" / "sha256:<hex>" eksplisit, atau
// "$ID$salt$hash" crypt — UNSALTED saja untuk M-C; salted dicatat sebagai
// "skipped" yang jujur.

import (
	"context"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"agent1337/internal/registry"
)

// Max hash & kandidat: desktop-scope, bukan cluster.
const (
	passwordAuditMaxHashes     = 1000
	passwordAuditMaxCandidates = 200_000
)

// commonPasswords — seed list embedded (top password klasik yang stabil
// lintas daftar kebocoran publik; bertanggal). Sengaja beberapa ratus,
// bukan jutaan: nilai tool ini adalah audit cepat, bukan cracking farm.
var commonPasswords = []string{
	"123456", "password", "123456789", "12345678", "12345", "qwerty",
	"1234567890", "111111", "1234567", "password1", "abc123", "monkey",
	"123123", "welcome", "dragon", "football", "iloveyou", "admin",
	"login", "princess", "qwerty123", "solo", "passw0rd", "starwars",
	"master", "sunshine", "shadow", "superman", "trustno1", "batman",
	"letmein", "hello", "freedom", "whatever", "qazwsx", "trustme",
	"password123", "admin123", "root", "toor", "pass123", "test123",
	"guest", "changeme", "letmein123", "welcome123", "admin@123",
	"p@ssw0rd", "p@ssword", "passw0rd!", "secret", "summer", "winter",
	"spring", "autumn", "hello123", "internet", "samsung", "google",
	"facebook", "qwertyuiop", "asdfghjkl", "zxcvbnm", "1q2w3e4r",
	"1qaz2wsx", "qazxsw", "asdfgh", "zxcvbn", "michael", "jennifer",
	"jordan", "harley", "ranger", "hunter", "buster", "soccer",
	"hockey", "killer", "george", "sexy", "andrew", "charlie",
	"thomas", "robert", "access", "love", "computer", "corvette",
	"mercedes", "flower", "hannah", "biteme", "matthew", "madison",
	"dallas", "purple", "angel", "coffee", "banana", "cookie",
	"lovely", "flower1", "chocolate", "password!", "123abc",
	"a1b2c3d4", "1234qwer", "qwe123", "abc123456", "iloveyou1",
	"dragon123", "monkey123", "football1", "starwars1", "super123",
	"asdf1234", "zaq12wsx", "54321", "123321", "654321", "12345678910",
	"qwerty1", "pass", "word", "test", "user", "default", "sample",
	"example", "abcd1234", "abcd@1234", "root123", "toor123",
	"ubuntu", "centos", "debian", "redhat", "raspberry", "pi",
	"raspberry1", "alpine", "kali", "metasploit", "backdoor",
	"frontend", "backend", "developer", "deploy", "production",
	"password2023", "password2024", "password2025", "password2026",
	"admin2024", "admin2025", "admin2026", "qwertyui", "123456a",
	"1qaz2wsx3edc", "q1w2e3r4", "q1w2e3", "123qwe", "zxc123",
	"iloveu", "loveyou", "lovely1", "trustno", "immortal",
	"warrior", "phoenix", "charlie1", "donald", "snoopy",
	"pokemon", "slayer", "metallica", "marina", "mustang",
	"pepper", "ginger", "hamza", "princess1", "diamond",
	"jackson", "scorpio", "tigger", "golden", "anything",
}

// passwordAuditRules varian sederhana yang layak: suffix angka & kapital.
// Rules ringan — dihitung on-the-fly per kandidat dasar.
// auditAlgos mengembalikan nama algo dalam `sets` dengan urutan stabil.
// `sets` adalah map dan Go mengacak iterasinya; tanpa pengurutan ini,
// password yang sama yang tersimpan sebagai md5 DAN sha256 menghasilkan
// urutan entri `hits` yang berbeda tiap run.
func auditAlgos(sets map[string]map[string]bool) []string {
	out := make([]string, 0, len(sets))
	for algo := range sets {
		out = append(out, algo)
	}
	sort.Strings(out)
	return out
}

func passwordAuditVariants(base string) []string {
	out := []string{base}
	// kapital pertama
	if base != "" {
		out = append(out, strings.ToUpper(base[:1])+base[1:])
		out = append(out, base+"1", base+"12", base+"123", base+"!")
		out = append(out, strings.ToUpper(base[:1])+base[1:]+"123", base+"2024", base+"2025")
	}
	return out
}

// PasswordAudit membuat tool `password_audit`.
func PasswordAudit() *registry.Tool {
	return &registry.Tool{
		Name:     "password_audit",
		Version:  "1.0.0",
		Category: "recon",
		Kind:     registry.KindScanner,
		// O-2: HIGH RISK — persetujuan user via manifest gate.
		RiskLevel:   registry.RiskHigh,
		InputKind:   registry.InputFile,
		MitreID:     "T1110.002",
		MitreName:   "Brute Force: Password Cracking",
		Description: "OFFLINE password audit of the user's OWN unsalted hashes (md5/sha1/sha256, one per line, \"algo:hex\" optional) against a small embedded common-password list with basic variants. No network, no rainbow tables. Requires user approval.",
		Params: []registry.Param{
			{Name: "hashes", Type: registry.ParamString, Required: true,
				Description: "Hashes, one per line (\"md5:…\", \"sha1:…\", \"sha256:…\", or bare hex auto-detected by length). Usually an att:<id> reference is NOT used here — paste the hashes or use the file's content"},
			{Name: "max_candidates", Type: registry.ParamInt, Default: int64(passwordAuditMaxCandidates),
				Min: i64(1000), Max: i64(passwordAuditMaxCandidates),
				Description: "Cap on candidate passwords tried (default all)"},
		},
		Run: runPasswordAudit,
	}
}

type passwordAuditHit struct {
	Hash     string `json:"hash"`
	Algo     string `json:"algo"`
	Password string `json:"password"`
}

func runPasswordAudit(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	raw := strings.TrimSpace(strParam(in.Params, "hashes", ""))
	if raw == "" {
		return registry.Output{}, fmt.Errorf("hashes kosong — kirim hash milik user (satu per baris)")
	}
	if strings.HasPrefix(raw, "att:") {
		return registry.Output{}, fmt.Errorf("hashes harus isi file, bukan referensi att:<id> — baca file dulu (read_input) lalu tempel isinya")
	}
	maxCandidates := int(intParam(in.Params, "max_candidates", passwordAuditMaxCandidates))

	// Parse hash list.
	type parsedHash struct {
		algo string
		val  string
	}
	hashes := []parsedHash{}
	skipped := 0
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if len(hashes) >= passwordAuditMaxHashes {
			skipped++
			continue
		}
		algo := ""
		if i := strings.IndexByte(line, ':'); i > 0 {
			proto := strings.ToLower(line[:i])
			if proto == "md5" || proto == "sha1" || proto == "sha256" {
				algo = proto
				line = line[i+1:]
			} else if strings.HasPrefix(line, "$") {
				skipped++ // crypt salted → tidak didukung M-C
				continue
			}
		}
		if strings.HasPrefix(line, "$") {
			skipped++ // $1$/$2y$/etc — salted, skip yang jujur
			continue
		}
		line = strings.ToLower(strings.TrimSpace(line))
		if algo == "" {
			switch len(line) {
			case 32:
				algo = "md5"
			case 40:
				algo = "sha1"
			case 64:
				algo = "sha256"
			default:
				skipped++
				continue
			}
		}
		if _, err := hex.DecodeString(line); err != nil {
			skipped++
			continue
		}
		hashes = append(hashes, parsedHash{algo: algo, val: line})
	}
	if len(hashes) == 0 {
		return registry.Output{}, fmt.Errorf("tidak ada hash valid (md5=32, sha1=40, sha256=64 hex; salted crypt tidak didukung M-C)")
	}
	ev.Log("info", fmt.Sprintf("audit %d hash offline terhadap wordlist embedded", len(hashes)))

	// Set hash untuk lookup cepat: algo → set hex.
	sets := map[string]map[string]bool{}
	for _, h := range hashes {
		if sets[h.algo] == nil {
			sets[h.algo] = map[string]bool{}
		}
		sets[h.algo][h.val] = true
	}

	// Wordlist + varian → kandidat. Hitung per algo SEKALI per kandidat
	// (bukan per hash): hash kandidat dicocokkan ke set.
	hits := []passwordAuditHit{}
	tried := 0
	candidates := 0
	elapsed := func(algo string, cand string) string {
		switch algo {
		case "md5":
			s := md5.Sum([]byte(cand))
			return hex.EncodeToString(s[:])
		case "sha1":
			s := sha1.Sum([]byte(cand))
			return hex.EncodeToString(s[:])
		default:
			s := sha256.Sum256([]byte(cand))
			return hex.EncodeToString(s[:])
		}
	}

done:
	for _, base := range commonPasswords {
		for _, variant := range passwordAuditVariants(base) {
			if candidates >= maxCandidates {
				break done
			}
			if err := ctx.Err(); err != nil {
				return registry.Output{}, fmt.Errorf("dibatalkan")
			}
			candidates++
			tried++
			for _, algo := range auditAlgos(sets) {
				set := sets[algo]
				digest := elapsed(algo, variant)
				if set[digest] {
					// Temukan hash asli untuk laporan.
					for _, h := range hashes {
						if h.algo == algo && h.val == digest {
							hits = append(hits, passwordAuditHit{Hash: h.val, Algo: algo, Password: variant})
							delete(set, digest) // tidak dilaporkan dua kali
						}
					}
				}
			}
		}
	}
	if skipped > 0 {
		ev.Log("warn", fmt.Sprintf("%d baris di-skip (salted crypt / format tidak dikenal)", skipped))
	}
	if tried >= maxCandidates {
		ev.Log("warn", fmt.Sprintf("batas kandidat %d tercapai — wordlist terpotong", maxCandidates))
	}

	if b, err := json.MarshalIndent(map[string]any{
		"offline":     true,
		"wordlist":    "embedded-common-" + fmt.Sprint(len(commonPasswords)) + "+variants",
		"hashesTotal": len(hashes), "hashesCracked": len(hits), "skipped": skipped,
		"candidatesTried": candidates, "hits": hits,
	}, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "password_audit.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	ev.Counter("hashes", int64(len(hashes)))
	ev.Counter("cracked", int64(len(hits)))
	ev.Counter("candidates", int64(candidates))

	for _, h := range hits {
		ev.Row(registry.Row{Target: h.Hash[:12] + "…", State: "cracked",
			Detail: fmt.Sprintf("algo=%s password=%q", h.Algo, h.Password)})
	}

	notes := []string{
		"OFFLINE: tidak ada koneksi jaringan di tool ini; hash milik user di mesin ini",
		"wordlist embedded kecil + varian dasar — hasil kosong BUKAN jaminan password kuat",
		"password asli yang ter-crack ada di password_audit.json (lokal), audit log hanya menyimpan count",
	}
	if len(hits) == 0 {
		notes = append(notes, "tidak ada hash yang cocok dengan wordlist")
	}
	samples := make([]string, 0, len(hits))
	for _, h := range hits {
		samples = append(samples, fmt.Sprintf("%s:%s → %q", h.Algo, h.Hash[:min(8, len(h.Hash))], h.Password))
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "password_audit", Status: "ok",
			Counters: map[string]int64{
				"hashes": int64(len(hashes)), "cracked": int64(len(hits)),
				"candidates": int64(candidates), "skipped": int64(skipped),
			},
			Samples: samples,
			Notes:   notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "password_audit.json", Kind: "json"}},
	}, nil
}
