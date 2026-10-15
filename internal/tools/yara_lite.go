package tools

// yara_lite — pencocokan rule statis bergaya YARA (M-E, PLAN/10 §2.4).
// READ-ONLY: byte dicocokkan, sampel tidak dieksekusi.
//
// SUBSET yang didukung (dinyatakan jujur di output — bukan mesin YARA
// penuh):
//   rule NAME {
//     strings:
//       $a = "text"          // literal
//       $b = { 4D 5A ?? 00 } // hex dengan wildcard ?
//     condition:
//       any of them | all of them | 2 of them | $a | $a and $b | $a or $b
//   }
// Bila butuh kondisi kompleks (for, pe.*, filesize, modules) — pakai
// yara asli di luar aplikasi.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"agent1337/internal/registry"
)

// YaraRulesVersion menandai versi rules embedded (§5 freshness).
const YaraRulesVersion = "embedded-rules-2026-10"

// yaraMaxHitsPerString batas occurrence yang dicatat per string id dalam satu
// rule. Dipakai PER PATTERN, bukan per rule: dengan batas global, satu string
// yang cocok puluhan kali menghabiskan kuota dan string lain pada rule yang
// sama tidak pernah muncul di evidence.
const yaraMaxHitsPerString = 32

// yaraPattern = byte pattern + mask (0xFF = harus sama, 0x00 = wildcard).
type yaraPattern struct {
	data []byte
	mask []byte
}

// yaraLiteRule satu rule hasil parse.
type yaraLiteRule struct {
	Name      string
	Strings   map[string]yaraPattern // $id → pattern (literal / hex+wildcard)
	Condition string
}

// embeddedYaraRules rules bawaan — generik & aman dipublikasikan.
// litPattern helper: literal string → pattern dengan mask penuh.
func litPattern(s string) yaraPattern {
	return yaraPattern{data: []byte(s), mask: bytes.Repeat([]byte{0xFF}, len(s))}
}

var embeddedYaraRules = []yaraLiteRule{
	{
		Name:      "eicar_test_file",
		Strings:   map[string]yaraPattern{"$eicar": litPattern("X5O!P%@AP[4\\PZX54(P^)7CC)7}$EICAR-STANDARD-ANTIVIRUS-TEST-FILE!$H+H*")},
		Condition: "$eicar",
	},
	{
		Name:      "upx_packed_marker",
		Strings:   map[string]yaraPattern{"$upx": litPattern("UPX!")},
		Condition: "$upx",
	},
	{
		Name:      "powershell_encoded_command",
		Strings:   map[string]yaraPattern{"$enc": litPattern("-enc "), "$enc2": litPattern("-EncodedCommand")},
		Condition: "any of them",
	},
	{
		Name:      "php_webshell_eval_b64",
		Strings:   map[string]yaraPattern{"$eval": litPattern("eval(base64_decode")},
		Condition: "$eval",
	},
	{
		Name:      "credential_dumping_marker",
		Strings:   map[string]yaraPattern{"$sek": litPattern("sekurlsa::logonpasswords")},
		Condition: "$sek",
	},
}

// YaraLite membuat tool `yara_lite`.
func YaraLite() *registry.Tool {
	return &registry.Tool{
		Name:        "yara_lite",
		Version:     "1.0.0",
		Category:    "analysis",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Static-sign scanning with a compact YARA-LIKE subset: literal strings, hex patterns with ?? wildcards, conditions any/all/N of them and $id and/or combinations (embedded generic rules " + YaraRulesVersion + ", or pass your own rules text). Read-only; the sample is never executed.",
		Params: []registry.Param{
			{Name: "sample", Type: registry.ParamFile, Required: true,
				Description: "Sample to scan, \"att:<attachment_id>\""},
			{Name: "rules", Type: registry.ParamString, Default: "",
				Description: "Optional YARA-like rules text (subset — see description); default = embedded rules"},
		},
		Run: runYaraLite,
	}
}

// yaraMatch satu kecocokan rule.
type yaraMatch struct {
	Rule string   `json:"rule"`
	Hits []string `json:"hits"` // "$a @ offset 0x123"
}

func runYaraLite(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	path, _ := in.Params["sample"].(string)
	if path == "" {
		return registry.Output{}, fmt.Errorf("sample kosong — isi param sample dengan att:<id>")
	}
	rulesText := strParam(in.Params, "rules", "")

	rules, parseErr := yaraRulesFrom(rulesText)
	rulesSource := "embedded " + YaraRulesVersion
	if rulesText != "" {
		rulesSource = "user rules"
		if parseErr != nil {
			return registry.Output{}, parseErr
		}
		if len(rules) == 0 {
			return registry.Output{}, fmt.Errorf("tidak ada rule ter-parse dari text rules (cek format subset)")
		}
	} else {
		rules = embeddedYaraRules
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return registry.Output{}, fmt.Errorf("baca sampel: %w", err)
	}
	name := filepath.Base(path)
	ev.Log("info", fmt.Sprintf("yara_lite: %s terhadap %d rule (%s)", name, len(rules), rulesSource))

	var matches []yaraMatch
	for _, rule := range rules {
		if hits, matched := yaraScanRule(rule, data); matched {
			matches = append(matches, yaraMatch{Rule: rule.Name, Hits: hits})
		}
		if err := ctx.Err(); err != nil {
			return registry.Output{}, fmt.Errorf("dibatalkan")
		}
	}

	if b, err := json.MarshalIndent(map[string]any{
		"file": name, "rulesSource": rulesSource, "rulesParsed": len(rules),
		"matches": matches,
	}, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "yara.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	ev.Counter("rules", int64(len(rules)))
	ev.Counter("matches", int64(len(matches)))

	for _, m := range matches {
		detail := "—"
		if len(m.Hits) > 0 {
			detail = strings.Join(m.Hits[:min(3, len(m.Hits))], ", ")
		}
		ev.Row(registry.Row{Target: m.Rule, State: "match", Detail: detail})
	}

	notes := []string{
		"read-only: sampel dicocokkan statis, tidak dieksekusi",
		"subset YARA: literal, hex+??, any/all/N of them, $id and/or — kondisi kompleks butuh yara asli",
	}
	if len(matches) == 0 {
		notes = append(notes, "tidak ada rule yang cocok")
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "yara_lite", Status: "ok",
			Counters: map[string]int64{"rules": int64(len(rules)), "matches": int64(len(matches))},
			Samples:  ruleNames(matches, 5),
			Notes:    notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "yara.json", Kind: "json"}},
	}, nil
}

// yaraScanRule mengevaluasi satu rule atas data: hits terurut per string-id
// (map Go diacak — tanpa sort, isi hits/yara.json/detail baris berubah tiap
// run untuk sampel yang sama persis) + condition. Diekstrak supaya
// detection_payloads memakai mesin yang PERSIS sama dengan yara_lite.
func yaraScanRule(rule yaraLiteRule, data []byte) ([]string, bool) {
	hits := []string{}
	ids := make([]string, 0, len(rule.Strings))
	for id := range rule.Strings {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		searchFrom := 0
		found := 0
		for {
			off := indexOfPattern(data[searchFrom:], rule.Strings[id])
			if off < 0 {
				break
			}
			hits = append(hits, fmt.Sprintf("%s @ 0x%x", id, searchFrom+off))
			searchFrom += off + 1
			found++
			if found >= yaraMaxHitsPerString {
				break
			}
		}
	}
	return hits, yaraConditionMet(rule.Condition, rule.Strings, hits)
}

// yaraRulesFrom mem-parse text rules subset; bila kosong → nil (pakai
// embedded). Parse error dikembalikan untuk jalur user rules.
func yaraRulesFrom(text string) ([]yaraLiteRule, error) {
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	var rules []yaraLiteRule
	// Pisah rule: "rule NAME { ... }" — brace matching sederhana.
	re := regexp.MustCompile(`(?s)rule\s+([A-Za-z0-9_]+)\s*\{`)
	loc := re.FindAllStringSubmatchIndex(text, -1)
	for i, l := range loc {
		name := text[l[2]:l[3]]
		// Cari closing brace seimbang.
		depth := 1
		j := l[1]
		for j < len(text) && depth > 0 {
			switch text[j] {
			case '{':
				depth++
			case '}':
				depth--
			}
			j++
		}
		if depth != 0 {
			return nil, fmt.Errorf("rule %q: kurung kurawal tidak seimbang", name)
		}
		body := text[l[1] : j-1]
		_ = i
		rule := yaraLiteRule{Name: name, Strings: map[string]yaraPattern{}}
		// Strings section.
		if si := strings.Index(body, "strings:"); si >= 0 {
			rest := body[si+len("strings:"):]
			ci := strings.LastIndex(rest, "condition:")
			if ci >= 0 {
				rest = rest[:ci]
			}
			parseYaraStrings(rest, rule.Strings)
		}
		// Condition section.
		if ci := strings.LastIndex(body, "condition:"); ci >= 0 {
			cond := strings.TrimSpace(body[ci+len("condition:"):])
			cond = strings.TrimSuffix(strings.TrimSpace(cond), ";")
			rule.Condition = cond
		}
		if len(rule.Strings) == 0 {
			return nil, fmt.Errorf("rule %q: tanpa strings (subset hanya mendukung match berbasis string)", name)
		}
		if rule.Condition == "" {
			return nil, fmt.Errorf("rule %q: condition kosong", name)
		}
		rules = append(rules, rule)
	}
	if len(rules) == 0 {
		return nil, fmt.Errorf("tidak ada rule ter-parse")
	}
	return rules, nil
}

// parseYaraStrings: baris "$id = \"literal\"" atau "$id = { 4D 5A ?? }".
func parseYaraStrings(section string, into map[string]yaraPattern) {
	sc := bufio.NewScanner(strings.NewReader(section))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "$") {
			continue
		}
		eq := strings.Index(line, "=")
		if eq < 0 {
			continue
		}
		id := strings.TrimSpace(line[:eq])
		val := strings.TrimSpace(line[eq+1:])
		switch {
		case strings.HasPrefix(val, "{"):
			hexStr := strings.Trim(val, "{} ")
			into[id] = parseHexPattern(hexStr)
		case strings.HasPrefix(val, "\""):
			lit := strings.Trim(val, "\"")
			into[id] = litPattern(lit)
		}
	}
}

// parseHexPattern hex string YARA ("4D 5A ?? 00") → pattern + mask.
// '??' = mask 0x00 (wildcard); byte lain mask 0xFF.
func parseHexPattern(s string) yaraPattern {
	fields := strings.Fields(s)
	var data, mask []byte
	for _, f := range fields {
		if f == "??" || f == "?" {
			data = append(data, 0)
			mask = append(mask, 0x00)
			continue
		}
		b, err := hex.DecodeString(f)
		if err != nil || len(b) != 1 {
			continue
		}
		data = append(data, b[0])
		mask = append(mask, 0xFF)
	}
	return yaraPattern{data: data, mask: mask}
}

// indexOfPattern mencari pattern dengan mask (wildcard = mask 0x00).
func indexOfPattern(data []byte, pat yaraPattern) int {
	if len(pat.data) == 0 {
		return -1
	}
	for i := 0; i+len(pat.data) <= len(data); i++ {
		match := true
		for j, pb := range pat.data {
			if data[i+j]&pat.mask[j] != pb&pat.mask[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

// yaraConditionMet evaluasi subset condition.
func yaraConditionMet(cond string, strs map[string]yaraPattern, hits []string) bool {
	hitIDs := map[string]bool{}
	for _, h := range hits {
		hitIDs[strings.SplitN(h, " ", 2)[0]] = true
	}
	// "N of them" / "all of them" menghitung ID STRING yang berbeda, bukan
	// jumlah kemunculan. Kalau yang dihitung len(hits), satu string yang cocok
	// 40 kali sudah memenuhi "2 of them" padahal string kedua tidak pernah
	// cocok (false positive), dan "all of them" nyaris mustahil terpenuhi
	// karena satu string saja sudah melewati len(strs).
	matched := len(hitIDs)
	cond = strings.TrimSpace(strings.ToLower(cond))
	switch {
	case cond == "any of them":
		return matched > 0
	case cond == "all of them":
		return matched == len(strs)
	case strings.HasSuffix(cond, " of them"):
		var n int
		fmt.Sscanf(cond, "%d", &n)
		return n > 0 && matched >= n
	default:
		// $a | $a and $b | $a or $b — evaluasi per id.
		if strings.Contains(cond, " and ") {
			parts := strings.Split(cond, " and ")
			for _, p := range parts {
				id := strings.TrimSpace(p)
				if strings.HasPrefix(id, "$") && !hitIDs[id] {
					return false
				}
			}
			return true
		}
		if strings.Contains(cond, " or ") {
			parts := strings.Split(cond, " or ")
			for _, p := range parts {
				id := strings.TrimSpace(p)
				if strings.HasPrefix(id, "$") && hitIDs[id] {
					return true
				}
			}
			return false
		}
		return hitIDs[cond] && strings.HasPrefix(cond, "$")
	}
}

func ruleNames(ms []yaraMatch, n int) []string {
	var out []string
	for _, m := range ms {
		if len(out) >= n {
			break
		}
		out = append(out, m.Rule)
	}
	return out
}
