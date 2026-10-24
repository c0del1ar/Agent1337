package cvss

// Tes kalkulator terhadap vector sampel NVD FIRST (nilai resmi dari
// dokumentasi spesifikasi CVSS v3.1 examples) + jalur penolakan.

import "testing"

func TestParseScores(t *testing.T) {
	cases := []struct {
		vector string
		want   float64
		sev    string
	}{
		// Sampel vector lazim dengan skor resmi NVD.
		{"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H", 9.8, "critical"},
		{"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:N/A:N", 7.5, "high"},
		{"CVSS:3.1/AV:N/AC:L/PR:N/UI:R/S:C/C:L/I:L/A:N", 6.1, "medium"},
		{"CVSS:3.1/AV:P/AC:H/PR:H/UI:R/S:U/C:L/I:N/A:N", 1.6, "low"},
		{"CVSS:3.1/AV:N/AC:H/PR:N/UI:N/S:U/C:N/I:N/A:N", 0, "none"},
		{"AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H", 9.8, "critical"}, // tanpa prefiks
		// Scope changed menaikkan skor (PR:L 0.62 → 0.68) — vector yang
		// lazim di NVD dengan skor resmi 9.9.
		{"CVSS:3.1/AV:N/AC:L/PR:L/UI:N/S:C/C:H/I:H/A:H", 9.9, "critical"},
	}
	for _, c := range cases {
		got, err := Parse(c.vector)
		if err != nil {
			t.Fatalf("Parse(%q): %v", c.vector, err)
		}
		if got.Base != c.want {
			t.Errorf("Parse(%q).Base = %v, want %v", c.vector, got.Base, c.want)
		}
		if got.Severity != c.sev {
			t.Errorf("Parse(%q).Severity = %q, want %q", c.vector, got.Severity, c.sev)
		}
	}
}

func TestParseRejects(t *testing.T) {
	bad := []string{
		"",
		"CVSS:2.0/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H",
		"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H",         // 7 metrik
		"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:X/I:H/A:H",     // nilai impact asing
		"CVSS:3.1/AV:N/AC:L/PR:N/UI:R/S:X/C:H/I:H/A:H",     // scope asing
		"CVSS:3.1/AV:N/AV:L/PR:N/UI:N/S:U/C:H/I:H/A:H/A:L", // dobel + lebih
		"bukan-vector",
	}
	for _, v := range bad {
		if Valid(v) {
			t.Errorf("vector tidak sah harus ditolak: %q", v)
		}
	}
}
