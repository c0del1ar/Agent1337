package tools

// Test phone_intel: 100% offline — parser murni + tool run tanpa jaringan.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

func TestPhoneIntelParsesInternational(t *testing.T) {
	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := PhoneIntel().Run(context.Background(), registry.Input{
		TaskID: "t_phone", Workdir: workdir,
		Params: map[string]any{
			"targets": "+62 812-3456-7890, +1 202 555 0147, +44 7911 123456",
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["parsed"] != 3 {
		t.Fatalf("parsed = %d, ingin 3: %v", out.Summary.Counters["parsed"], out.Summary.Counters)
	}
	if out.Summary.Counters["mobile"] != 2 {
		t.Fatalf("mobile = %d, ingin 2 (+62/+44)", out.Summary.Counters["mobile"])
	}
	var rows []string
	for _, r := range em.rows {
		rows = append(rows, r.Target+"|"+r.State)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %v", rows)
	}
	// +62 812… → mobile, region ID, E.164 +6281234567890.
	extra := em.rows[0].Extra
	for _, want := range []string{`"e164":"+6281234567890"`, `"region":"ID"`, `"type":"mobile"`} {
		if !strings.Contains(extra, want) {
			t.Errorf("Extra +62 tidak memuat %q: %s", want, extra)
		}
	}
	// +1 NANP → unknown type (nomor portabel), bukan klaim mobile/fixed.
	usExtra := em.rows[1].Extra
	if !strings.Contains(usExtra, `"type":"unknown"`) {
		t.Errorf("Extra +1 = %s, ingin type unknown (NANP portabel)", usExtra)
	}
	if _, err := os.Stat(filepath.Join(workdir, "phone_intel.json")); err != nil {
		t.Error(err)
	}
}

func TestPhoneIntelNationalWithDefaultRegion(t *testing.T) {
	em := &collectEmitter{}
	out, err := PhoneIntel().Run(context.Background(), registry.Input{
		TaskID: "t_phone2", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":        "0812345678",
			"default_region": "ID",
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["parsed"] != 1 {
		t.Fatalf("parsed = %d, ingin 1", out.Summary.Counters["parsed"])
	}
	if !strings.Contains(em.rows[0].Extra, `"e164":"+62812345678"`) {
		t.Errorf("Extra = %s, ingin trunk 0 dibuang + kode 62", em.rows[0].Extra)
	}
}

func TestPhoneIntelInvalid(t *testing.T) {
	em := &collectEmitter{}
	out, err := PhoneIntel().Run(context.Background(), registry.Input{
		TaskID: "t_phone3", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets": "bukan-nomor, 0812345678, +999999999, ++62123",
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// bukan-nomor (tanpa digit), 0812345678 (tanpa + & tanpa region),
	// +999999999 (kode tak dikenal) → invalid. ++62123 → invalid (dua +).
	if out.Summary.Counters["invalid"] != 4 {
		t.Fatalf("invalid = %d, ingin 4: %v", out.Summary.Counters["invalid"], out.Summary.Counters)
	}
}

func TestPhoneIntelLengthHeuristic(t *testing.T) {
	em := &collectEmitter{}
	out, err := PhoneIntel().Run(context.Background(), registry.Input{
		TaskID: "t_phone4", Workdir: t.TempDir(),
		Params: map[string]any{
			// +62 12 → NSN 2 digit, jauh di bawah 9-12 → parsed tapi
			// panjang tidak lazim (valid_length=false).
			"targets": "+6212",
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["valid_length"] != 0 {
		t.Fatalf("valid_length = %d, ingin 0", out.Summary.Counters["valid_length"])
	}
	if !strings.Contains(em.rows[0].Extra, `"valid_length":false`) {
		t.Errorf("Extra = %s", em.rows[0].Extra)
	}
}

func TestPhoneIntelDeterminism(t *testing.T) {
	run := func() []string {
		em := &collectEmitter{}
		_, err := PhoneIntel().Run(context.Background(), registry.Input{
			TaskID: "t_det", Workdir: t.TempDir(),
			Params: map[string]any{"targets": "+819012345678,+6281234567890,+33612345678"},
		}, em)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		var got []string
		for _, r := range em.rows {
			got = append(got, r.Target+"|"+r.State+"|"+r.Detail)
		}
		return got
	}
	a, b := run(), run()
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatalf("dua run berbeda:\n%v\nvs\n%v", a, b)
	}
	// Urutan input dipertahankan (bukan map).
	if len(a) != 3 || !strings.HasPrefix(a[0], "+819012345678|") {
		t.Fatalf("rows = %v", a)
	}
}

// ---- parser unit (murni) ----

func TestParsePhoneNumber(t *testing.T) {
	cases := []struct {
		in        string
		region    string
		wantState string
		wantE164  string
		wantType  string
		wantCC    string
	}{
		{"+6281234567890", "", "parsed", "+6281234567890", "mobile", "62"},
		{"+62 812 3456 7890", "", "parsed", "+6281234567890", "mobile", "62"},
		{"+1-202-555-0147", "", "parsed", "+12025550147", "unknown", "1"},
		{"+442071838750", "", "parsed", "+442071838750", "fixed", "44"},
		{"0812345678", "ID", "parsed", "+62812345678", "mobile", "62"},
		{"0812345678", "id", "parsed", "+62812345678", "mobile", "62"}, // case-insensitive
		{"0812345678", "", "invalid", "", "", ""},                      // tanpa region
		{"", "", "invalid", "", "", ""},
		{"+", "", "invalid", "", "", ""},
		{"++123", "", "invalid", "", "", ""},
		{"+999999999999", "", "invalid", "", "", ""}, // kode tak dikenal
		{"0+", "BD", "invalid", "", "", ""},          // + di tengah (temuan fuzzer: E164 "+880+")
		{"00+62", "ID", "invalid", "", "", ""},       // + di tengah setelah trunk prefix
	}
	for _, c := range cases {
		got := parsePhoneNumber(c.in, c.region)
		if got.State != c.wantState {
			t.Errorf("parse(%q, %q).State = %q, ingin %q", c.in, c.region, got.State, c.wantState)
			continue
		}
		if c.wantState != "parsed" {
			continue
		}
		if got.E164 != c.wantE164 || got.Type != c.wantType || got.CountryCode != c.wantCC {
			t.Errorf("parse(%q) = e164=%q type=%q cc=%q, ingin %q %q %q",
				c.in, got.E164, got.Type, got.CountryCode, c.wantE164, c.wantType, c.wantCC)
		}
	}
}

func TestPhoneCallingCodeForRegion(t *testing.T) {
	if code, ok := phoneCallingCodeForRegion("ID"); !ok || code != "62" {
		t.Errorf("ID = %q %v", code, ok)
	}
	if _, ok := phoneCallingCodeForRegion("ZZ"); ok {
		t.Error("ZZ harus tidak dikenal")
	}
}

// FuzzPhoneParse: nomor acak → parser tidak panic; state dikenal; E.164
// hanya digit setelah +.
func FuzzPhoneParse(f *testing.F) {
	f.Add("+6281234567890", "ID")
	f.Add("0812345678", "ID")
	f.Add("+1 202 555 0147", "")
	f.Add("bukan nomor", "")
	f.Add("+", "US")
	f.Add("+999", "ZZ")

	f.Fuzz(func(t *testing.T, in, region string) {
		res := parsePhoneNumber(in, region)
		switch res.State {
		case "parsed", "invalid":
		default:
			t.Errorf("state tak dikenal: %q", res.State)
		}
		if res.State == "parsed" {
			if !strings.HasPrefix(res.E164, "+") {
				t.Errorf("E164 tanpa +: %q", res.E164)
			}
			for _, r := range strings.TrimPrefix(res.E164, "+") {
				if r < '0' || r > '9' {
					t.Errorf("E164 memuat non-digit: %q", res.E164)
				}
			}
			switch res.Type {
			case "mobile", "fixed", "unknown":
			default:
				t.Errorf("type tak dikenal: %q", res.Type)
			}
		}
	})
}
