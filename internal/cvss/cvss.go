// Package cvss menghitung CVSS v3.1 base score dari string vector
// (mis. "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"). Murni lokal —
// tanpa jaringan, tanpa dependensi; rumus dan bobot dari spesifikasi
// FIRST CVSS v3.1.
package cvss

import (
	"fmt"
	"math"
	"strings"
)

// Score hasil parse + hitung.
type Score struct {
	Vector   string
	Base     float64
	Severity string // none | low | medium | high | critical
}

type weights struct {
	av, ac, pr, ui, c, i, a float64
	scopeChanged            bool
}

// Parse memvalidasi vector dan menghitung base score. Semua 8 metrik
// base wajib; prefiks "CVSS:3.1/" atau "CVSS:3.0/" opsional.
func Parse(vector string) (Score, error) {
	v := strings.TrimSpace(vector)
	if v == "" {
		return Score{}, fmt.Errorf("cvss: vector kosong")
	}
	parts := strings.Split(v, "/")
	if strings.HasPrefix(strings.ToUpper(parts[0]), "CVSS:") {
		ver := strings.ToUpper(parts[0])
		if ver != "CVSS:3.0" && ver != "CVSS:3.1" {
			return Score{}, fmt.Errorf("cvss: hanya v3.0/v3.1, dapat %q", parts[0])
		}
		parts = parts[1:]
	}
	if len(parts) != 8 {
		return Score{}, fmt.Errorf("cvss: butuh 8 metrik base (AV/AC/PR/UI/S/C/I/A), dapat %d", len(parts))
	}
	var w weights
	seen := map[string]string{}
	for _, p := range parts {
		kv := strings.SplitN(strings.ToUpper(p), ":", 2)
		if len(kv) != 2 {
			return Score{}, fmt.Errorf("cvss: segmen %q tidak berbentuk METRIK:NILAI", p)
		}
		if _, dup := seen[kv[0]]; dup {
			return Score{}, fmt.Errorf("cvss: metrik %s dobel", kv[0])
		}
		seen[kv[0]] = kv[1]
		switch kv[0] {
		case "AV":
			switch kv[1] {
			case "N":
				w.av = 0.85
			case "A":
				w.av = 0.62
			case "L":
				w.av = 0.55
			case "P":
				w.av = 0.20
			default:
				return bad("AV", kv[1])
			}
		case "AC":
			switch kv[1] {
			case "L":
				w.ac = 0.77
			case "H":
				w.ac = 0.44
			default:
				return bad("AC", kv[1])
			}
		case "PR":
			switch kv[1] {
			case "N":
				w.pr = 0.85
			case "L":
				w.pr = 0.62 // (0.68 bila scope berubah — ditetapkan di bawah)
			case "H":
				w.pr = 0.27 // (0.50 bila scope berubah)
			default:
				return bad("PR", kv[1])
			}
		case "UI":
			switch kv[1] {
			case "N":
				w.ui = 0.85
			case "R":
				w.ui = 0.62
			default:
				return bad("UI", kv[1])
			}
		case "S":
			switch kv[1] {
			case "U":
				w.scopeChanged = false
			case "C":
				w.scopeChanged = true
			default:
				return bad("S", kv[1])
			}
		case "C":
			val, err := impactVal(kv[1])
			if err != nil {
				return bad("C", kv[1])
			}
			w.c = val
		case "I":
			val, err := impactVal(kv[1])
			if err != nil {
				return bad("I", kv[1])
			}
			w.i = val
		case "A":
			val, err := impactVal(kv[1])
			if err != nil {
				return bad("A", kv[1])
			}
			w.a = val
		default:
			return Score{}, fmt.Errorf("cvss: metrik tak dikenal %q", kv[0])
		}
	}
	// PR bergantung scope (spec v3.1 tabel 8).
	if w.scopeChanged {
		if seen["PR"] == "L" {
			w.pr = 0.68
		} else if seen["PR"] == "H" {
			w.pr = 0.50
		}
	}
	base := compute(w)
	return Score{Vector: v, Base: base, Severity: severityOf(base)}, nil
}

func impactVal(v string) (float64, error) {
	switch v {
	case "H":
		return 0.56, nil
	case "L":
		return 0.22, nil
	case "N":
		return 0, nil
	}
	return 0, fmt.Errorf("invalid")
}

func bad(metric, val string) (Score, error) {
	return Score{}, fmt.Errorf("cvss: nilai %q tidak sah untuk %s", val, metric)
}

func compute(w weights) float64 {
	// ISS = 1 - ∏(1 - m); Impact subscore dengan rumus scope.
	iss := 1 - (1-w.c)*(1-w.i)*(1-w.a)
	var impact float64
	if w.scopeChanged {
		impact = 7.52*(iss-0.029) - 3.25*math.Pow(iss-0.02, 15)
	} else {
		impact = 6.42 * iss
	}
	if impact <= 0 {
		return 0
	}
	exploitability := 8.22 * w.av * w.ac * w.pr * w.ui
	if w.scopeChanged {
		return roundUp1(min(1.08*(impact+exploitability), 10))
	}
	return roundUp1(min(impact+exploitability, 10))
}

// roundUp1 pembulatan ke atas 1 desimal (spec: Roundup).
func roundUp1(x float64) float64 {
	return math.Ceil(x*10) / 10
}

func severityOf(base float64) string {
	switch {
	case base <= 0:
		return "none"
	case base < 4.0:
		return "low"
	case base < 7.0:
		return "medium"
	case base < 9.0:
		return "high"
	default:
		return "critical"
	}
}

// Valid melapor apakah vector sah (shortcut untuk validasi binding).
func Valid(vector string) bool {
	_, err := Parse(vector)
	return err == nil
}
