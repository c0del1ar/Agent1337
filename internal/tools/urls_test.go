package tools

import (
	"strings"
	"testing"
)

func TestURLParamsGatewaySliceAndLegacyString(t *testing.T) {
	got, err := urlParams(map[string]any{
		"targets": []string{"https://a.example/x", " http://b.example/y "},
	}, "targets")
	if err != nil {
		t.Fatalf("urlParams slice: %v", err)
	}
	if len(got) != 2 || got[0] != "https://a.example/x" || got[1] != "http://b.example/y" {
		t.Fatalf("slice targets = %v", got)
	}

	got, err = urlParams(map[string]any{
		"targets": "https://a.example/x,http://b.example/y\nhttps://c.example/z # comment",
	}, "targets")
	if err != nil {
		t.Fatalf("urlParams string: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("string targets = %v, want 3", got)
	}
}

func TestURLParamsMissingAndEmpty(t *testing.T) {
	for name, params := range map[string]map[string]any{
		"missing":  {},
		"nil":      {"targets": nil},
		"empty":    {"targets": ""},
		"emptyset": {"targets": []string{}},
	} {
		got, err := urlParams(params, "targets")
		if err != nil || len(got) != 0 {
			t.Errorf("%s: urlParams = %v, %v; want empty nil error", name, got, err)
		}
	}
}

func TestURLParamsRejectsInvalidValues(t *testing.T) {
	cases := []struct {
		name   string
		params map[string]any
		want   string
	}{
		{"wrong type", map[string]any{"targets": 42}, "harus string atau []string"},
		{"bad scheme", map[string]any{"targets": []string{"ftp://a.example/x"}}, "hanya http/https"},
		{"no host", map[string]any{"targets": []string{"http:///x"}}, "tidak punya host"},
		{"parse error", map[string]any{"targets": []string{"http://[::1"}}, "tidak valid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := urlParams(tc.params, "targets"); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestSingleURLParamForms(t *testing.T) {
	cases := []struct {
		name   string
		params map[string]any
		want   string
	}{
		{"gateway slice", map[string]any{"target": []string{"http://h/x"}}, "http://h/x"},
		{"legacy string", map[string]any{"target": " http://h/x "}, "http://h/x"},
		{"slice with blank", map[string]any{"target": []string{"", "http://h/x"}}, "http://h/x"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := singleURLParam(tc.params, "target")
			if err != nil || got != tc.want {
				t.Fatalf("singleURLParam = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestSingleURLParamRejectsMultipleAndMissing(t *testing.T) {
	if _, err := singleURLParam(map[string]any{"target": []string{"http://a/x", "http://b/x"}}, "target"); err == nil || !strings.Contains(err.Error(), "satu URL") {
		t.Errorf("multiple URLs err = %v, must reject instead of picking first", err)
	}
	if _, err := singleURLParam(map[string]any{"target": []string{}}, "target"); err == nil || !strings.Contains(err.Error(), "target kosong") {
		t.Errorf("empty slice err = %v, want target kosong", err)
	}
	if _, err := singleURLParam(map[string]any{}, "target"); err == nil || !strings.Contains(err.Error(), "target kosong") {
		t.Errorf("missing err = %v, want target kosong", err)
	}
	if _, err := singleURLParam(map[string]any{"target": "ftp://a/x"}, "target"); err == nil || !strings.Contains(err.Error(), "hanya http/https") {
		t.Errorf("invalid URL err = %v", err)
	}
}
