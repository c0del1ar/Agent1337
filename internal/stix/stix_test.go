package stix

// Determinisme adalah kontrak utama serializer ini: input sama +
// timestamp sama → byte identik. ID objek deterministik (UUIDv5) supaya
// MISP/OpenCTI bisa dedup lintas export.

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

var fixedTime = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

func TestBundleDeterministic(t *testing.T) {
	in := []Indicator{
		{Kind: "ipv4-addr", Value: "203.0.113.7", Source: "ioc_extract/t_1"},
		{Kind: "domain-name", Value: "evil.example.com"},
		{Kind: "file:hash:sha256", Value: strings.Repeat("ab", 32)},
		{Kind: "url", Value: "https://evil.example.com/payload.bin"},
		{Kind: "email-addr", Value: "attacker@evil.example.com"},
	}
	a, err := Bundle(in, fixedTime)
	if err != nil {
		t.Fatalf("Bundle: %v", err)
	}
	b, err := Bundle(in, fixedTime)
	if err != nil {
		t.Fatalf("Bundle(2): %v", err)
	}
	if !bytes.Equal(a.JSON, b.JSON) {
		t.Fatal("dua Bundle dengan input sama tidak byte-identik")
	}
}

func TestBundleDedupsIndicators(t *testing.T) {
	in := []Indicator{
		{Kind: "ipv4-addr", Value: "203.0.113.7"},
		{Kind: "ipv4-addr", Value: "203.0.113.7"},
		{Kind: "domain-name", Value: "EVIL.example.com"},
		{Kind: "domain-name", Value: "evil.example.com"},
	}
	res, err := Bundle(in, fixedTime)
	if err != nil {
		t.Fatalf("Bundle: %v", err)
	}
	if res.Counts["indicator"] != 2 {
		t.Errorf("indicator = %d, ingin 2 (dedup kind+value case-insensitive)", res.Counts["indicator"])
	}
}

func TestBundleSkipsInvalidValues(t *testing.T) {
	in := []Indicator{
		{Kind: "ipv4-addr", Value: "not-an-ip"},
		{Kind: "ipv6-addr", Value: "203.0.113.7"}, // v4 dikirim sebagai v6 → skip
		{Kind: "domain-name", Value: "nodot"},
		{Kind: "file:hash:md5", Value: "xyz"},
		{Kind: "mystery-kind", Value: "whatever"},
		{Kind: "ipv4-addr", Value: ""},
	}
	res, err := Bundle(in, fixedTime)
	if err != nil {
		t.Fatalf("Bundle: %v", err)
	}
	if res.Counts["indicator"] != 0 {
		t.Errorf("indicator = %d, ingin 0 (semua invalid)", res.Counts["indicator"])
	}
	// Identity tetap ada — bundle tanpa indicator masih sah.
	if res.Counts["identity"] != 1 {
		t.Errorf("identity = %d, ingin 1", res.Counts["identity"])
	}
}

func TestBundlePatterns(t *testing.T) {
	cases := []struct {
		kind, value, wantPattern string
	}{
		{"ipv4-addr", "203.0.113.7", "[ipv4-addr:value = '203.0.113.7']"},
		{"ipv6-addr", "2001:db8::1", "[ipv6-addr:value = '2001:db8::1']"},
		{"domain-name", "evil.example.com", "[domain-name:value = 'evil.example.com']"},
		{"url", "http://evil.example.com/a", "[url:value = 'http://evil.example.com/a']"},
		{"email-addr", "a@evil.example.com", "[email-addr:value = 'a@evil.example.com']"},
		{"file:hash:sha256", strings.Repeat("AB", 32), "[file:hashes.'SHA-256' = '" + strings.Repeat("ab", 32) + "']"},
		{"file:hash:sha1", strings.Repeat("cd", 20), "[file:hashes.'SHA-1' = '" + strings.Repeat("cd", 20) + "']"},
		{"file:hash:md5", strings.Repeat("ef", 16), "[file:hashes.'MD5' = '" + strings.Repeat("ef", 16) + "']"},
	}
	for _, tc := range cases {
		res, err := Bundle([]Indicator{{Kind: tc.kind, Value: tc.value}}, fixedTime)
		if err != nil {
			t.Fatalf("%s: Bundle: %v", tc.kind, err)
		}
		var doc struct {
			Objects []map[string]any `json:"objects"`
		}
		if err := json.Unmarshal(res.JSON, &doc); err != nil {
			t.Fatalf("%s: unmarshal: %v", tc.kind, err)
		}
		var got string
		for _, o := range doc.Objects {
			if o["type"] == "indicator" {
				got, _ = o["pattern"].(string)
			}
		}
		if got != tc.wantPattern {
			t.Errorf("%s pattern = %q, ingin %q", tc.kind, got, tc.wantPattern)
		}
	}
}

// ID deterministik: dua pemanggilan dengan kind+value sama (bahkan
// lintas waktu) menghasilkan id sama; value beda → id beda.
func TestIndicatorIDStableAcrossTime(t *testing.T) {
	ind := Indicator{Kind: "ipv4-addr", Value: "203.0.113.7"}
	extract := func(res *BundleResult) string {
		var doc struct {
			Objects []map[string]any `json:"objects"`
		}
		if err := json.Unmarshal(res.JSON, &doc); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		for _, o := range doc.Objects {
			if o["type"] == "indicator" {
				return o["id"].(string)
			}
		}
		t.Fatal("indicator tidak ditemukan")
		return ""
	}
	a, _ := Bundle([]Indicator{ind}, fixedTime)
	b, _ := Bundle([]Indicator{ind}, fixedTime.Add(24*time.Hour))
	if extract(a) != extract(b) {
		t.Error("id indicator berubah antar waktu — dedup MISP akan pecah")
	}
	other, _ := Bundle([]Indicator{{Kind: "ipv4-addr", Value: "203.0.113.8"}}, fixedTime)
	if extract(a) == extract(other) {
		t.Error("id sama untuk value berbeda")
	}
}

// Struktur dokumen: bundle → objects; setiap objek punya field wajib
// STIX (type/spec_version/id). Validasi bentuk, bukan skema penuh.
func TestBundleDocumentShape(t *testing.T) {
	res, err := Bundle([]Indicator{{Kind: "domain-name", Value: "evil.example.com"}}, fixedTime)
	if err != nil {
		t.Fatalf("Bundle: %v", err)
	}
	var doc struct {
		Type    string           `json:"type"`
		ID      string           `json:"id"`
		Objects []map[string]any `json:"objects"`
	}
	if err := json.Unmarshal(res.JSON, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if doc.Type != "bundle" || !strings.HasPrefix(doc.ID, "bundle--") {
		t.Errorf("bundle type/id = %q/%q", doc.Type, doc.ID)
	}
	for i, o := range doc.Objects {
		if o["type"] == "" || o["id"] == "" {
			t.Errorf("objek %d kehilangan type/id: %v", i, o)
		}
		if o["spec_version"] != SpecVersion {
			t.Errorf("objek %d spec_version = %v, ingin %s", i, o["spec_version"], SpecVersion)
		}
	}
	// Semua indicator merujuk identity yang ada di bundle.
	ids := map[string]bool{}
	for _, o := range doc.Objects {
		if id, ok := o["id"].(string); ok {
			ids[id] = true
		}
	}
	for _, o := range doc.Objects {
		if o["type"] == "indicator" {
			ref, _ := o["created_by_ref"].(string)
			if ref != IdentityID || !ids[ref] {
				t.Errorf("indicator created_by_ref = %q, ingin identity %q di bundle", ref, IdentityID)
			}
		}
	}
}
