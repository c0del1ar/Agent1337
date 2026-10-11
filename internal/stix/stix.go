// Package stix men-serialisasi temuan sebuah proyek menjadi bundle
// STIX 2.1 JSON, supaya IOC yang sudah diproduksi aplikasi (ioc_extract,
// task findings) bisa di-push ke MISP/OpenCTI atau dibagikan ke CERT.
//
// Murni serializer: tidak menyentuh DB, network, atau store — pemanggil
// (bridge) yang mengumpulkan baris task dan menyerahkannya ke Bundle().
// Bentuk keluaran mengikuti STIX 2.1: setiap objek punya id deterministik
// (UUIDv5 dari namespace tetap + konten), type, spec_version "2.1", dan
// created/modified dari waktu export supaya bundle byte-identik untuk
// input identik pada satu panggilan.
package stix

import (
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"time"
)

// SpecVersion adalah versi STIX yang dihasilkan.
const SpecVersion = "2.1"

// IdentityID adalah UUIDv5 identity "Agent1337" — semua objek merujuk
// created_by_ref ini, sesuai kebiasaan STIX.
const IdentityID = "identity--b3d1e0a2-6c1f-4f3a-9d0e-2f8b6a4c7e11"

// Namespace tetap untuk ID deterministik objek (UUIDv5). Bukan rahasia:
// nilainya hanya perlu stabil lintas-run supaya IOC yang sama menghasilkan
// ID yang sama (dedup di MISP/OpenCTI bekerja).
var namespace = [16]byte{
	0x61, 0x67, 0x65, 0x6e, 0x74, 0x31, 0x33, 0x33,
	0x37, 0x73, 0x74, 0x69, 0x78, 0x32, 0x31, 0x01,
}

// Indicator adalah satu IOC yang akan di-export.
type Indicator struct {
	// Kind salah satu: ipv4-addr | ipv6-addr | domain-name | url |
	// email-addr | file:hash:sha256 | file:hash:sha1 | file:hash:md5.
	Kind  string `json:"kind"`
	Value string `json:"value"`
	// Source opsional: task/tool asal temuan (jejak provenance).
	Source string `json:"source,omitempty"`
}

// BundleResult adalah hasil serialisasi: dokumen JSON siap tulis.
type BundleResult struct {
	// JSON dokumen bundle (pretty-printed, trailing newline).
	JSON []byte
	// Counts jumlah objek per tipe untuk ringkasan UI.
	Counts map[string]int
}

// Bundle menyusun STIX 2.1 bundle dari daftar indicator. Indicator
// dengan kind tak dikenal atau value kosong dilewati (tidak ada yang
// dikarang). Indicator duplikat (kind+value sama) di-dedup.
//
// created/updated diambil dari waktu pemanggilan supaya satu export =
// satu timestamp; test determinisme memakai fixed time.
func Bundle(indicators []Indicator, now time.Time) (*BundleResult, error) {
	if now.IsZero() {
		now = time.Now()
	}
	ts := now.UTC().Format("2006-01-02T15:04:05.000Z")

	seen := map[string]bool{}
	counts := map[string]int{}
	objects := make([]map[string]any, 0, len(indicators)+2)

	// Identity: satu per bundle, selalu ada supaya created_by_ref valid.
	objects = append(objects, map[string]any{
		"type":           "identity",
		"spec_version":   SpecVersion,
		"id":             IdentityID,
		"created":        ts,
		"modified":       ts,
		"name":           "Agent1337",
		"identity_class": "system",
		"description":    "Exported by Agent1337 — local security-scanning agent",
	})
	counts["identity"]++

	for _, ind := range indicators {
		value := strings.TrimSpace(ind.Value)
		if value == "" {
			continue
		}
		stixPattern, ok := patternFor(ind.Kind, value)
		if !ok {
			continue
		}
		key := ind.Kind + "|" + strings.ToLower(value)
		if seen[key] {
			continue
		}
		seen[key] = true

		id := deterministicID("indicator", key)
		obj := map[string]any{
			"type":            "indicator",
			"spec_version":    SpecVersion,
			"id":              id,
			"created":         ts,
			"modified":        ts,
			"created_by_ref":  IdentityID,
			"name":            value,
			"pattern":         stixPattern,
			"pattern_type": "stix",
			"valid_from":   ts,
			// "unknown", bukan "malicious-activity": exporter ini
			// menyalin temuan apa adanya (attack surface, IOC dari sampel
			// yang bisa saja benign). Klaim "malicious" adalah keputusan
			// analis, bukan keputusan scanner.
			"indicator_types": []string{"unknown"},
			"labels":          []string{"agent1337", ind.Kind},
		}
		if ind.Source != "" {
			obj["description"] = "source: " + ind.Source
		}
		objects = append(objects, obj)
		counts["indicator"]++
		counts["kind:"+ind.Kind]++
	}

	bundle := map[string]any{
		"type":    "bundle",
		"id":      deterministicID("bundle", fmt.Sprintf("%d", now.UTC().UnixNano())),
		"objects": objects,
	}
	raw, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("stix: marshal bundle: %w", err)
	}
	return &BundleResult{JSON: append(raw, '\n'), Counts: counts}, nil
}

// patternFor memetakan kind IOC ke pattern STIX. Mengembalikan ok=false
// untuk kind/value yang tidak didukung — pemanggil melewatinya, bukan
// menebak.
func patternFor(kind, value string) (string, bool) {
	switch kind {
	case "ipv4-addr":
		if net.ParseIP(value) == nil || strings.Contains(value, ":") {
			return "", false
		}
		return fmt.Sprintf("[ipv4-addr:value = '%s']", value), true
	case "ipv6-addr":
		ip := net.ParseIP(value)
		if ip == nil || !strings.Contains(value, ":") {
			return "", false
		}
		return fmt.Sprintf("[ipv6-addr:value = '%s']", value), true
	case "domain-name":
		if !validDomain(value) {
			return "", false
		}
		return fmt.Sprintf("[domain-name:value = '%s']", value), true
	case "url":
		if !strings.HasPrefix(value, "http://") && !strings.HasPrefix(value, "https://") {
			return "", false
		}
		return fmt.Sprintf("[url:value = '%s']", value), true
	case "email-addr":
		if !strings.Contains(value, "@") {
			return "", false
		}
		return fmt.Sprintf("[email-addr:value = '%s']", value), true
	case "file:hash:sha256":
		if len(value) != 64 {
			return "", false
		}
		return fmt.Sprintf("[file:hashes.'SHA-256' = '%s']", strings.ToLower(value)), true
	case "file:hash:sha1":
		if len(value) != 40 {
			return "", false
		}
		return fmt.Sprintf("[file:hashes.'SHA-1' = '%s']", strings.ToLower(value)), true
	case "file:hash:md5":
		if len(value) != 32 {
			return "", false
		}
		return fmt.Sprintf("[file:hashes.'MD5' = '%s']", strings.ToLower(value)), true
	}
	return "", false
}

// validDomain menyaring kandidat domain: butuh minimal satu titik,
// label non-kosong, TLD alfabetis ≥2 karakter. Bukan validasi DNS
// penuh — cukup supaya deretan seperti "foo.bar." atau "1.2" tidak
// jadi indicator.
func validDomain(s string) bool {
	s = strings.TrimSuffix(strings.ToLower(s), ".")
	if len(s) < 4 || len(s) > 253 || !strings.Contains(s, ".") {
		return false
	}
	labels := strings.Split(s, ".")
	for i, l := range labels {
		if l == "" || len(l) > 63 {
			return false
		}
		for _, r := range l {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
				return false
			}
		}
		if i == len(labels)-1 {
			if len(l) < 2 {
				return false
			}
			for _, r := range l {
				if r < 'a' || r > 'z' {
					return false
				}
			}
		}
	}
	return true
}

// deterministicID membuat id STIX (type--uuidv5) dari namespace tetap +
// nama. UUIDv5 = SHA-1(namespace || name) dengan bit versi/variant
// di-set — implementasi lokal supaya tidak menambah dependensi.
func deterministicID(typ, name string) string {
	h := sha1.New()
	h.Write(namespace[:])
	h.Write([]byte(name))
	sum := h.Sum(nil)
	var u [16]byte
	copy(u[:], sum[:16])
	u[6] = (u[6] & 0x0f) | 0x50 // version 5
	u[8] = (u[8] & 0x3f) | 0x80 // variant RFC 4122
	return fmt.Sprintf("%s--%x-%x-%x-%x-%x", typ, u[0:4], u[4:6], u[6:8], u[8:10], u[10:16])
}
