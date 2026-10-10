package tools

// Test osv_query: API api.osv.dev diganti httptest via var osvBase.
// Kontrak: spec invalid diklasifikasi OFFLINE (tidak menyentuh server),
// response `{}` → clean, vuln dipetakan severity + fixed, determinisme,
// fuzzer parser spec.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"agent1337/internal/registry"
)

// Fixture respons OSV untuk lodash 4.17.20 (bentuk nyata: vulns[] dengan
// aliases, database_specific.severity, affected.ranges.events).
const osvFixtureLodash = `{"vulns":[` +
	`{"id":"GHSA-35jh-r3h4-6jhm","aliases":["CVE-2021-23337"],"summary":"Command Injection in lodash",` +
	`"details":"...","database_specific":{"severity":"HIGH"},` +
	`"affected":[{"ranges":[{"events":[{"introduced":"0"},{"fixed":"4.17.21"}]}]}]},` +
	`{"id":"GHSA-29mw-wpgm-hmr9","aliases":["CVE-2020-28500"],"summary":"Regular Expression DoS in lodash",` +
	`"database_specific":{"severity":"MODERATE"},` +
	`"affected":[{"ranges":[{"events":[{"introduced":"0"},{"fixed":"4.17.21"}]}]}]}]}`

const osvFixtureLog4j = `{"vulns":[` +
	`{"id":"GHSA-jfh8-c2jp-5v3q","aliases":["CVE-2021-44228"],"summary":"Remote code execution in Log4j2",` +
	`"database_specific":{"severity":"CRITICAL"},` +
	`"affected":[{"ranges":[{"events":[{"introduced":"2.0.0"},{"fixed":"2.15.0"}]}]}]}]}`

func withOSV(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	old := osvBase
	osvBase = srv.URL
	t.Cleanup(func() { osvBase = old })
	return srv
}

func TestOSVQueryRun(t *testing.T) {
	var hits atomic.Int64
	withOSV(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/v1/query" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var req osvQueryRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch req.Package.Ecosystem + "|" + req.Package.Name + "@" + req.Version {
		case "npm|lodash@4.17.20":
			fmt.Fprint(w, osvFixtureLodash)
		case "Maven|org.apache.logging.log4j:log4j-core@2.14.1":
			fmt.Fprint(w, osvFixtureLog4j)
		case "PyPI|django@5.0.0":
			fmt.Fprint(w, `{}`) // clean
		case "npm|leftpad@1.0.0":
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	})

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := OsvQuery().Run(context.Background(), registry.Input{
		TaskID: "t_osv", Workdir: workdir,
		Params: map[string]any{
			"targets":    "npm:lodash@4.17.20, Maven:org.apache.logging.log4j:log4j-core@2.14.1\nPyPI:django@5.0.0, npm:leftpad@1.0.0, npm:lodash, unknown:foo@1.0, pypi:Django@2.2.0",
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// pypi:Django@2.2.0 → server default 400 → error.
	wantCounters := map[string]int64{
		"packages": 7, "vulns": 3, "critical": 1, "high": 1, "medium": 1,
		"clean": 1, "invalid": 2, "errors": 2, "rate_limited": 1,
	}
	for k, v := range wantCounters {
		if out.Summary.Counters[k] != v {
			t.Errorf("counter %s = %d, ingin %d (semua: %v)", k, out.Summary.Counters[k], v, out.Summary.Counters)
		}
	}
	// 5 spec valid yang menyentuh server (lodash, log4j, django, leftpad, Django@2.2.0).
	if n := hits.Load(); n != 5 {
		t.Errorf("hits = %d, ingin 5 (spec invalid tidak dikirim)", n)
	}

	// Baris paket deterministik; baris vuln menyusul per paket.
	var got []string
	for _, r := range em.rows {
		got = append(got, r.Target+"|"+r.State)
	}
	want := []string{
		"Maven:org.apache.logging.log4j:log4j-core@2.14.1|vulns",
		"GHSA-jfh8-c2jp-5v3q|critical",
		"PyPI:django@5.0.0|clean",
		"npm:leftpad@1.0.0|error",
		"npm:lodash|invalid",
		"npm:lodash@4.17.20|vulns",
		"GHSA-35jh-r3h4-6jhm|high",
		"GHSA-29mw-wpgm-hmr9|medium",
		"pypi:Django@2.2.0|error",
		"unknown:foo@1.0|invalid",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows = %v\n ingin %v", got, want)
	}

	// Detail vuln lodash menyebut CVE + fixed.
	for _, r := range em.rows {
		if r.Target == "GHSA-35jh-r3h4-6jhm" {
			for _, want := range []string{"CVE-2021-23337", "fixed 4.17.21"} {
				if !strings.Contains(r.Detail, want) {
					t.Errorf("detail = %q, tidak memuat %q", r.Detail, want)
				}
			}
		}
	}

	raw, err := os.ReadFile(filepath.Join(workdir, "osv_query.json"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	for _, wantJSON := range []string{"GHSA-35jh-r3h4-6jhm", `"state": "clean"`, `"state": "invalid"`} {
		if !strings.Contains(string(raw), wantJSON) {
			t.Errorf("artifact tidak memuat %q", wantJSON)
		}
	}
}

func TestOSVSpecParsing(t *testing.T) {
	cases := []struct {
		in        string
		valid     bool
		ecosystem string
		name      string
		version   string
	}{
		{"npm:lodash@4.17.20", true, "npm", "lodash", "4.17.20"},
		{"NPM:lodash@4.17.20", true, "npm", "lodash", "4.17.20"},
		{"pypi:django@2.2.0", true, "PyPI", "django", "2.2.0"},
		{"Maven:org.apache.logging.log4j:log4j-core@2.14.1", true, "Maven", "org.apache.logging.log4j:log4j-core", "2.14.1"},
		{"npm:@babel/traverse@7.0.0", true, "npm", "@babel/traverse", "7.0.0"},
		{"go:github.com/gin-gonic/gin@1.9.0", true, "Go", "github.com/gin-gonic/gin", "1.9.0"},
		{"crates.io:time@0.1.44", true, "crates.io", "time", "0.1.44"},
		{"RubyGems:rails@5.2.0", true, "RubyGems", "rails", "5.2.0"},
		{"NuGet:Newtonsoft.Json@12.0.1", true, "NuGet", "Newtonsoft.Json", "12.0.1"},
		{"Hex:plug@1.0.0", true, "Hex", "plug", "1.0.0"},
		{"npm:lodash", false, "", "", ""},
		{"lodash@4.17.20", false, "", "", ""},
		{"unknown:foo@1.0", false, "", "", ""},
		{"npm:@1.0", false, "", "", ""},
		{"", false, "", "", ""},
	}
	for _, c := range cases {
		s := parseOSVSpec(c.in)
		if s.Valid != c.valid {
			t.Errorf("parseOSVSpec(%q).Valid = %v, ingin %v (%s)", c.in, s.Valid, c.valid, s.Detail)
			continue
		}
		if !c.valid {
			continue
		}
		if s.Ecosystem != c.ecosystem || s.Name != c.name || s.Version != c.version {
			t.Errorf("parseOSVSpec(%q) = %q/%q/%q, ingin %q/%q/%q",
				c.in, s.Ecosystem, s.Name, s.Version, c.ecosystem, c.name, c.version)
		}
	}
}

func TestOSVInvalidNeverLeavesMachine(t *testing.T) {
	var hits atomic.Int64
	withOSV(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "jangan sampai kesini", http.StatusInternalServerError)
	})

	em := &collectEmitter{}
	out, err := OsvQuery().Run(context.Background(), registry.Input{
		TaskID: "t_osv2", Workdir: t.TempDir(),
		Params: map[string]any{"targets": "npm:lodash, unknown:foo@1.0, bukan-spec, , empty:v@1"},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("server dihit %d kali — spec invalid bocor", n)
	}
	if out.Summary.Counters["invalid"] != 4 {
		t.Fatalf("invalid = %d, ingin 4: %v", out.Summary.Counters["invalid"], out.Summary.Counters)
	}
}

func TestOSVTruncation(t *testing.T) {
	// 60 vuln → baris dipotong di 50, counter tetap 60.
	var b strings.Builder
	b.WriteString(`{"vulns":[`)
	for i := 0; i < 60; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"id":"GHSA-%04d","summary":"v%d","database_specific":{"severity":"LOW"}}`, i, i)
	}
	b.WriteString(`]}`)
	withOSV(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, b.String())
	})

	em := &collectEmitter{}
	out, err := OsvQuery().Run(context.Background(), registry.Input{
		TaskID: "t_osv3", Workdir: t.TempDir(),
		Params: map[string]any{"targets": "npm:bigpkg@1.0.0", "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["vulns"] != 60 || out.Summary.Counters["truncated"] != 1 {
		t.Fatalf("counters = %v, ingin vulns 60 truncated 1", out.Summary.Counters)
	}
	vulnRows := 0
	for _, r := range em.rows {
		if strings.HasPrefix(r.Target, "GHSA-") {
			vulnRows++
		}
	}
	if vulnRows != osvVulnRowCap {
		t.Fatalf("baris vuln = %d, ingin %d", vulnRows, osvVulnRowCap)
	}
}

func TestOSVDeterminism(t *testing.T) {
	withOSV(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, osvFixtureLodash)
	})
	run := func(order string) []string {
		em := &collectEmitter{}
		_, err := OsvQuery().Run(context.Background(), registry.Input{
			TaskID: "t_det", Workdir: t.TempDir(),
			Params: map[string]any{"targets": order, "timeout_ms": int64(3000), "concurrency": int64(2)},
		}, em)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		var got []string
		for _, r := range em.rows {
			got = append(got, r.Target+"|"+r.State)
		}
		return got
	}
	a := run("npm:b@1.0, npm:a@1.0, npm:c@1.0")
	b := run("npm:c@1.0, npm:b@1.0, npm:a@1.0")
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatalf("dua run berbeda:\n%v\nvs\n%v", a, b)
	}
}

// FuzzOSVSpecParse: parser spec harus tahan string acak dan selalu
// mengembalikan spec yang konsisten (valid → field terisi; invalid →
// detail terisi).
func FuzzOSVSpecParse(f *testing.F) {
	f.Add("npm:lodash@4.17.20")
	f.Add("Maven:org.apache.logging.log4j:log4j-core@2.14.1")
	f.Add("npm:@babel/traverse@7.0.0")
	f.Add("npm:lodash")
	f.Add(":")
	f.Add("@")
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		spec := parseOSVSpec(s)
		if spec.Valid {
			if spec.Ecosystem == "" || spec.Name == "" || spec.Version == "" {
				t.Errorf("spec valid tapi field kosong: %+v", spec)
			}
			if _, ok := osvEcosystems[strings.ToLower(spec.Ecosystem)]; !ok {
				t.Errorf("ekosistem valid tapi tidak dikenal: %q", spec.Ecosystem)
			}
		} else if spec.Detail == "" {
			t.Errorf("spec invalid tanpa detail: %+v", spec)
		}
	})
}
