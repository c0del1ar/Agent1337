package skills

// Set nonaktif: parse toleran (JSON string / array mentah / rusak) dan
// filter menjaga urutan.

import "testing"

func TestParseDisabled(t *testing.T) {
	// JSON string bentuk SettingsSave.
	got := ParseDisabled(`"[\"a\",\"b\"]"`)
	if !got["a"] || !got["b"] || got["c"] {
		t.Fatalf("string form: %v", got)
	}
	// Array mentah.
	got = ParseDisabled(`["x"]`)
	if !got["x"] {
		t.Fatalf("raw array: %v", got)
	}
	// Map langsung.
	got = ParseDisabled(`{"y":true}`)
	if !got["y"] {
		t.Fatalf("map: %v", got)
	}
	// Rusak / kosong = set kosong (fail-open: skill tetap hidup).
	if l := ParseDisabled("not-json"); len(l) != 0 {
		t.Fatalf("rusak harus kosong: %v", l)
	}
	if l := ParseDisabled(""); len(l) != 0 {
		t.Fatalf("kosong harus kosong: %v", l)
	}
}

func TestWithoutDisabled(t *testing.T) {
	list := []Skill{{Name: "a"}, {Name: "b"}, {Name: "c"}}
	got := WithoutDisabled(list, map[string]bool{"b": true})
	if len(got) != 2 || got[0].Name != "a" || got[1].Name != "c" {
		t.Fatalf("filter salah: %+v", got)
	}
	// Set kosong: identik (bukan slice baru kosong).
	if got := WithoutDisabled(list, nil); len(got) != 3 {
		t.Fatalf("set kosong harus lolos semua: %+v", got)
	}
}
