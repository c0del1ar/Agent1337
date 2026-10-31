package tools

// cred_dump_inventory (spec #80, ticket #82): dump SIMULASI — operator
// menyediakan file dump (attachment), tool menginventarisasi kredensial
// di dalamnya secara generik (format-agnostic): bentuk baris
// user:hash / user:password dan blob JSON dengan kunci berbentuk
// kredensial. Tipe hash dideteksi dengan tabel hash_crack.
//
// Disiplin rahasia (SECURITY.md §3): nilai kredensial DIREDAKSI di
// baris/ringkasan (tidak pernah masuk konteks model); inventaris PENUH
// (nilai asli) hidup di artifact workdir — di disk, milik operator.
// TIDAK ADA akses ke credential store hidup — dump hanya file yang
// dilampirkan operator. TANPA ChainStates: kredensial tidak boleh
// mengalir otomatis (disiplin credential_exposed); hand-off ke
// hash_crack dilakukan operator via artifact.
//
// Kelas offensive (ADR 0001). Dua tingkat: semua inventaris =
// discovered (bahan kredensial terlokasi); exploitable menunggu bukti
// (crack/login) di tool lain.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"agent1337/internal/registry"
)

// dumpLimits batas inventaris dump.
const (
	dumpLinesMax   = 5000
	dumpSizeMax    = 64 << 20 // 64 MB — file dump lebih besar ditolak
	dumpEntriesMax = 1000     // entri inventaris (artifact memuat semua)
	dumpRowsMax    = 200      // baris Row; sisanya di artifact (pola hash_crack)
)

// credKeyPattern kunci JSON yang berbentuk kredensial — "key" menutup
// api_key/apikey/license_key; lebih sempit = lebih sedikit noise.
var credKeyPattern = regexp.MustCompile(`(?i)(pass|pwd|secret|token|hash|key|credential)`)

// dumpEntry satu kredensial inventaris (nilai mentah disimpan untuk
// artifact; baris/ringkasan memakai redaksi).
type dumpEntry struct {
	Source   string // "line:NN" atau "json:<key.path>"
	User     string
	Secret   string
	Type     string // "hash" | "plaintext" (classifyDumpSecret)
	HashType string // nama tipe bila hash, kosong bila bukan
}

// classifyDumpSecret fungsi MURNI: nilai → (jenis, hashType).
// Hash dikenali via tabel hash_crack (detectHashType); hex panjang
// generik; sisanya plaintext.
func classifyDumpSecret(v string) (string, string) {
	if t := detectHashType(v); t != "" {
		return "hash", t
	}
	return "plaintext", ""
}

// extractDumpEntries fungsi MURNI (deterministik): isi dump → entri.
// Line: "user:secret" (kolom terakhir setelah ':' = secret, pola
// extractHash) atau bare hash. JSON: baris yang parse sebagai objek —
// kunci berbentuk kredensial diekstrak (satu level, path bertitik).
func extractDumpEntries(content string) ([]dumpEntry, bool) {
	var out []dumpEntry
	seen := map[string]bool{}
	capped := false
	add := func(e dumpEntry) {
		if len(out) >= dumpEntriesMax {
			capped = true
			return
		}
		key := e.Source + "|" + e.User + "|" + e.Secret
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, e)
	}
	// Pretty-print JSON utuh dulu: dump satu objek (multi-baris) tetap
	// terinventaris, tidak jatuh ke parser baris yang salah baca.
	var whole map[string]any
	if err := json.Unmarshal([]byte(content), &whole); err == nil {
		walkDumpJSON(whole, "", add)
		return out, capped
	}
	ln := 0
	for _, line := range strings.Split(content, "\n") {
		ln++
		if ln > dumpLinesMax {
			break
		}
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// JSONL: baris objek dengan kunci kredensial.
		if strings.HasPrefix(line, "{") {
			var obj map[string]any
			if err := json.Unmarshal([]byte(line), &obj); err == nil {
				walkDumpJSON(obj, "", add)
				continue
			}
		}
		// Line shape: user:secret (kolom terakhir = extractHash) ATAU
		// bare hash yang dikenali. Bare plaintext (prosa) BUKAN
		// kredensial — dilewati, bukan di-inventaris salah.
		h := extractHash(line)
		if h == "" {
			continue
		}
		user := line
		if i := strings.LastIndex(line, ":"); i > 0 {
			user = strings.TrimSpace(line[:i])
		} else if kind, _ := classifyDumpSecret(h); kind != "hash" {
			continue // bare line tanpa bentuk hash = prosa, bukan kredensial
		} else {
			user = "(bare)"
		}
		kind, ht := classifyDumpSecret(h)
		add(dumpEntry{Source: fmt.Sprintf("line:%d", ln), User: user, Secret: h, Type: kind, HashType: ht})
	}
	return out, capped
}

// walkDumpJSON telusuri objek JSON (rekursif, path bertitik) dan kumpulkan
// nilai string di kunci berbentuk kredensial.
func walkDumpJSON(obj map[string]any, prefix string, add func(dumpEntry)) {
	for _, k := range sortedJSONKeys(obj) {
		path := k
		if prefix != "" {
			path = prefix + "." + k
		}
		v := obj[k]
		switch tv := v.(type) {
		case string:
			if tv == "" || !credKeyPattern.MatchString(k) {
				continue
			}
			kind, ht := classifyDumpSecret(tv)
			add(dumpEntry{Source: fmt.Sprintf("json:%s", path), User: k, Secret: tv, Type: kind, HashType: ht})
		case map[string]any:
			walkDumpJSON(tv, path, add)
		}
	}
}

// sortedJSONKeys kunci objek JSON terurut deterministik.
func sortedJSONKeys(obj map[string]any) []string {
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// CredDumpInventory mengembalikan definisi tool `cred_dump_inventory`.
func CredDumpInventory() *registry.Tool {
	return &registry.Tool{
		Name:      "cred_dump_inventory",
		Version:   "0.1.0",
		Category:  "analysis",
		Kind:      registry.KindScanner,
		RiskLevel: registry.RiskHigh,
		Offensive: true, // kelas offensive (ADR 0001)
		InputKind: registry.InputFile,
		// SENGAJA tanpa ChainStates: kredensial tidak boleh mengalir
		// otomatis (disiplin credential_exposed); hand-off hash_crack
		// via artifact oleh operator.
		MitreID:     "T1003",
		MitreName:   "OS Credential Dumping",
		Description: "Dump SIMULATION: inventory the credentials inside an operator-provided dump file (attachment) — generic and format-agnostic: 'user:hash'/'user:password' line shapes and JSON blobs with credential-shaped keys, hash types identified via the hash_crack table. Rows are 'discovered' with values REDACTED (plaintext passwords never enter the model channel — the full inventory lives in a workdir artifact); identified hashes are listed for manual hash_crack hand-off. NEVER touches live credential stores — operator-provided files only. Offensive-class: scope-required and approval-gated.",
		Params: []registry.Param{
			{Name: "dump", Type: registry.ParamFile, Required: true,
				Description: "Credential dump file, \"att:<attachment_id>\" (max 64 MB, 5000 lines inventoried)"},
		},
		Run: runCredDumpInventory,
	}
}

func runCredDumpInventory(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	dumpPath, _ := in.Params["dump"].(string)
	if dumpPath == "" {
		return registry.Output{}, fmt.Errorf("dump wajib — lampirkan file dump (att:<attachment_id>)")
	}
	st, err := os.Stat(dumpPath)
	if err != nil {
		return registry.Output{}, fmt.Errorf("baca dump: %w", err)
	}
	if st.Size() > dumpSizeMax {
		return registry.Output{}, fmt.Errorf("dump %d MB melebihi batas %d MB", st.Size()>>20, dumpSizeMax>>20)
	}
	raw, err := os.ReadFile(dumpPath)
	if err != nil {
		return registry.Output{}, fmt.Errorf("baca dump: %w", err)
	}

	entries, capped := extractDumpEntries(string(raw))
	if len(entries) == 0 {
		return registry.Output{}, fmt.Errorf("tidak ada kredensial dikenali dalam dump (baris dianalisis: cukup?) — bentuk yang didukung: user:hash, user:password, JSON blob dengan kunci kredensial")
	}

	// Artifact inventaris PENUH (nilai asli) — di disk, milik operator.
	invPath := filepath.Join(in.Workdir, "cred-inventory.json")
	invBytes, mErr := json.MarshalIndent(entries, "", "  ")
	if mErr != nil {
		return registry.Output{}, mErr
	}
	if err := os.WriteFile(invPath, invBytes, 0o600); err != nil {
		return registry.Output{}, err
	}

	// Baris REDAKSI + DIBATASI (pola hash_crack: 200 Row; sisanya di
	// artifact inventaris yang memuat nilai asli).
	discovered := 0
	hashTypes := map[string]int{}
	hashHandoff := []string{}
	for _, e := range entries {
		if discovered < dumpRowsMax {
			ev.Row(registry.Row{
				Target: sanitizeDetail(e.User),
				State:  "discovered",
				Detail: sanitizeDetail(fmt.Sprintf("%s: %s (%s) — nilai direaksi", e.Source, e.Type, e.HashType)),
				Extra: extraJSON(map[string]any{
					"source":    sanitizeDetail(e.Source),
					"cred_type": e.Type,
					"hash_type": e.HashType,
					"value":     redactSecret(e.Secret),
					"technique": "T1003",
				}),
			})
		}
		discovered++
		if e.Type == "hash" {
			hashTypes[e.HashType]++
			if len(hashHandoff) < 20 {
				hashHandoff = append(hashHandoff, e.HashType+":"+e.Secret)
			}
		}
	}
	ev.Counter("entries", int64(discovered))

	// Ringkasan tipe hash untuk hand-off hash_crack.
	types := make([]string, 0, len(hashTypes))
	for t, n := range hashTypes {
		types = append(types, fmt.Sprintf("%s×%d", t, n))
	}
	sort.Strings(types)
	notes := []string{
		fmt.Sprintf("inventaris dump: %d entri (%s)", discovered, strings.Join(types, ", ")),
		"inventaris PENUH (nilai asli) di artifact cred-inventory.json — hash bisa dilampirkan ke hash_crack oleh operator",
		"plaintext password TIDAK pernah masuk konteks model (direaksi)",
	}
	if discovered > dumpRowsMax {
		notes = append(notes, fmt.Sprintf("Row dibatasi %d; seluruh entri ada di artifact", dumpRowsMax))
	}
	if capped {
		notes = append(notes, fmt.Sprintf("inventaris berhenti di batas %d entri", dumpEntriesMax))
	}
	if len(hashHandoff) > 0 {
		notes = append(notes, "hand-off hash_crack (format:hash): "+strings.Join(hashHandoff, ", "))
	}

	return registry.Output{
		Artifacts: []registry.ArtifactRef{{Name: "cred-inventory.json", Kind: "json", Entries: int64(discovered)}},
		Summary: registry.SummarySpec{
			Tool:     "cred_dump_inventory",
			Status:   "ok",
			Counters: map[string]int64{"entries": int64(discovered)},
			Notes:    notes,
		}}, nil
}
