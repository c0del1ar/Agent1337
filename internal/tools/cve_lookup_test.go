package tools

// Test cve_lookup: tiga sumber (CIRCL, EPSS, KEV) diganti httptest via
// var cveLookupBase/cveEPSSBase/cveKEVURL. Kontrak: input bukan-CVE
// diklasifikasi OFFLINE (tidak menyentuh server), degradasi EPSS/KEV
// dicatat tapi tidak menggagalkan, determinisme, fuzzer parser metrics.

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

// Fixture CIRCL CVE 5.x ringkas: state PUBLISHED + cna title +
// adp[1].metrics.cvssV3_1 (lokasi umum skor di CIRCL nyata).
const cveFixtureCritical = `{"cveMetadata":{"cveId":"CVE-2021-44228","state":"PUBLISHED"},` +
	`"containers":{"cna":{"title":"Apache Log4j2 JNDI features do not protect against attacker controlled LDAP",` +
	`"descriptions":[{"lang":"en","value":"..."}],"metrics":[]},` +
	`"adp":[{"metrics":[]},{"metrics":[{"cvssV3_1":{"version":"3.1","baseScore":10,"baseSeverity":"CRITICAL",` +
	`"vectorString":"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:C/C:H/I:H/A:H"}}]}]}}`

const cveFixtureHigh = `{"cveMetadata":{"cveId":"CVE-2023-38408","state":"PUBLISHED"},` +
	`"containers":{"cna":{"title":"OpenSSH ssh-agent PKCS#11 RCE","metrics":[]},` +
	`"adp":[{},{"metrics":[{"cvssV3_1":{"baseScore":9.8,"baseSeverity":"CRITICAL"}}]}]}}`

const cveFixtureTextOnly = `{"cveMetadata":{"cveId":"CVE-2020-9999","state":"PUBLISHED"},` +
	`"containers":{"cna":{"title":"Contoh rating teks","metrics":[{"other":{"type":"unknown","content":{"other":"high"}}}]},"adp":[]}}`

const cveFixtureRejected = `{"cveMetadata":{"cveId":"CVE-2017-1000000","state":"REJECTED"},` +
	`"containers":{"cna":{"rejectedReasons":[{"lang":"en","value":"DO NOT USE THIS CANDIDATE NUMBER."}]}}}`

func withCVELookup(t *testing.T, circl, epss http.HandlerFunc, kevURL string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(func() http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasPrefix(r.URL.Path, "/api/cve/"):
				circl(w, r)
			case strings.HasPrefix(r.URL.Path, "/data/v1/epss"):
				epss(w, r)
			case strings.HasPrefix(r.URL.Path, "/kev.json"):
				http.ServeFile(w, r, kevURL)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}
	}())
	t.Cleanup(srv.Close)
	oldCircl, oldEPSS, oldKEV := cveLookupBase, cveEPSSBase, cveKEVURL
	cveLookupBase = srv.URL
	cveEPSSBase = srv.URL
	cveKEVURL = srv.URL + "/kev.json"
	t.Cleanup(func() { cveLookupBase, cveEPSSBase, cveKEVURL = oldCircl, oldEPSS, oldKEV })
	return srv
}

func writeKEVFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "kev.json")
	body := `{"title":"CISA KEV","count":2,"vulnerabilities":[` +
		`{"cveID":"CVE-2021-44228","vendorProject":"Apache","product":"Log4j2",` +
		`"vulnerabilityName":"Log4Shell","dateAdded":"2021-12-10",` +
		`"knownRansomwareCampaignUse":"Known","cwes":["CWE-502"]},` +
		`{"cveID":"CVE-2023-38408","vendorProject":"OpenSSH","product":"ssh-agent",` +
		`"dateAdded":"2023-07-20","knownRansomwareCampaignUse":"Unknown"}]}`
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCVELookupRun(t *testing.T) {
	var circlHits, epssHits atomic.Int64
	kevPath := writeKEVFixture(t)
	withCVELookup(t, func(w http.ResponseWriter, r *http.Request) {
		circlHits.Add(1)
		switch strings.TrimPrefix(r.URL.Path, "/api/cve/") {
		case "CVE-2021-44228":
			fmt.Fprint(w, cveFixtureCritical)
		case "CVE-2023-38408":
			fmt.Fprint(w, cveFixtureHigh)
		case "CVE-2020-9999":
			fmt.Fprint(w, cveFixtureTextOnly)
		case "CVE-2017-1000000":
			fmt.Fprint(w, cveFixtureRejected)
		case "CVE-1999-0001":
			fmt.Fprint(w, `{}`) // tak dikenal → empty 200
		case "CVE-2030-429999":
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}, func(w http.ResponseWriter, r *http.Request) {
		epssHits.Add(1)
		fmt.Fprint(w, `{"status":"OK","data":[`+
			`{"cve":"CVE-2021-44228","epss":"0.999990000","percentile":"1.000000000","date":"2026-10-09"},`+
			`{"cve":"CVE-2023-38408","epss":"0.797000000","percentile":"0.970000000","date":"2026-10-09"}]}`)
	}, kevPath)

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := CVELookup().Run(context.Background(), registry.Input{
		TaskID: "t_cve", Workdir: workdir,
		Params: map[string]any{
			"targets": []string{"cve-2021-44228", "CVE-2023-38408", "CVE-2020-9999",
				"CVE-2017-1000000", "CVE-1999-0001", "CVE-2030-429999", "bukan-cve", "CVE-99-1"},
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	wantCounters := map[string]int64{
		"cves": 8, "critical": 2, "high": 1, "rejected": 1,
		"not_found": 1, "invalid": 2, "kev": 2, "ransomware": 1,
		"errors": 1, "rate_limited": 1,
	}
	for k, v := range wantCounters {
		if out.Summary.Counters[k] != v {
			t.Errorf("counter %s = %d, ingin %d (semua: %v)", k, out.Summary.Counters[k], v, out.Summary.Counters)
		}
	}
	// hanya 6 CVE valid (termasuk lowercase→uppercase) yang menyentuh CIRCL
	if n := circlHits.Load(); n != 6 {
		t.Errorf("circl hits = %d, ingin 6", n)
	}
	// EPSS dipanggil sekali (batch) — bukan per CVE.
	if n := epssHits.Load(); n != 1 {
		t.Errorf("epss hits = %d, ingin 1 (batch)", n)
	}

	// Row deterministik terurut target (uppercase).
	var got []string
	for _, r := range em.rows {
		got = append(got, r.Target+"|"+r.State)
	}
	want := []string{
		"CVE-1999-0001|not_found",
		"CVE-2017-1000000|rejected",
		"CVE-2020-9999|high",
		"CVE-2021-44228|critical",
		"CVE-2023-38408|critical",
		"CVE-2030-429999|error",
		"CVE-99-1|invalid",
		"bukan-cve|invalid",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows = %v, ingin %v", got, want)
	}

	// Detail Log4Shell menyebut KEV + ransomware + EPSS + CVSS.
	var log4 detailRow
	for _, r := range em.rows {
		if r.Target == "CVE-2021-44228" {
			log4 = detailRow{r.State, r.Detail}
		}
	}
	for _, want := range []string{"CVSS 10.0", "EPSS 1.000", "KEV: known-exploited", "ransomware: Known", "Apache Log4j2"} {
		if !strings.Contains(log4.detail, want) {
			t.Errorf("detail Log4Shell = %q, tidak memuat %q", log4.detail, want)
		}
	}

	// Artifact JSON memuat hasil per CVE.
	raw, err := os.ReadFile(filepath.Join(workdir, "cve_lookup.json"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	for _, wantJSON := range []string{`"CVE-2021-44228"`, `"kev": true`, `"epss": 0.99999`, `"rejected_reason"`} {
		if !strings.Contains(string(raw), wantJSON) {
			t.Errorf("artifact tidak memuat %q", wantJSON)
		}
	}
}

type detailRow struct {
	state  string
	detail string
}

func TestCVELookupInvalidNeverLeavesMachine(t *testing.T) {
	var hits atomic.Int64
	kevPath := writeKEVFixture(t)
	withCVELookup(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "jangan sampai kesini", http.StatusInternalServerError)
	}, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "jangan sampai kesini", http.StatusInternalServerError)
	}, kevPath)

	em := &collectEmitter{}
	out, err := CVELookup().Run(context.Background(), registry.Input{
		TaskID: "t_cve2", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"bukan-cve", "CVE-99-1", "hello world", ""}},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("server dihit %d kali — input invalid bocor", n)
	}
	if out.Summary.Counters["invalid"] != 4 {
		t.Fatalf("invalid = %d, ingin 4: %v", out.Summary.Counters["invalid"], out.Summary.Counters)
	}
}

func TestCVELookupDegradation(t *testing.T) {
	kevPath := writeKEVFixture(t)
	withCVELookup(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, cveFixtureCritical)
	}, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "epss down", http.StatusInternalServerError)
	}, kevPath)

	em := &collectEmitter{}
	out, err := CVELookup().Run(context.Background(), registry.Input{
		TaskID: "t_cve3", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"CVE-2021-44228"}, "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["critical"] != 1 || out.Summary.Counters["kev"] != 1 {
		t.Fatalf("counters = %v, EPSS gagal tidak boleh menggagalkan CIRCL/KEV", out.Summary.Counters)
	}
	found := false
	for _, n := range out.Summary.Notes {
		if strings.Contains(n, "EPSS tidak tersedia") {
			found = true
		}
	}
	if !found {
		t.Errorf("notes tidak menyebut degradasi EPSS: %v", out.Summary.Notes)
	}
}

func TestCVELookupKEVDown(t *testing.T) {
	withCVELookup(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, cveFixtureCritical)
	}, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"cve":"CVE-2021-44228","epss":"0.99","percentile":"0.99","date":"2026-10-09"}]}`)
	}, "/nonexistent-kev.json") // ServeFile → 404

	em := &collectEmitter{}
	out, err := CVELookup().Run(context.Background(), registry.Input{
		TaskID: "t_cve4", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"CVE-2021-44228"}, "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["critical"] != 1 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}
	if out.Summary.Counters["kev"] != 0 {
		t.Fatalf("kev = %d saat KEV down, ingin 0", out.Summary.Counters["kev"])
	}
	found := false
	for _, n := range out.Summary.Notes {
		if strings.Contains(n, "KEV tidak tersedia") {
			found = true
		}
	}
	if !found {
		t.Errorf("notes tidak menyebut degradasi KEV: %v", out.Summary.Notes)
	}
}

func TestCVELookupDeterminism(t *testing.T) {
	kevPath := writeKEVFixture(t)
	withCVELookup(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, cveFixtureCritical)
	}, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[]}`)
	}, kevPath)

	run := func(order []string) []string {
		em := &collectEmitter{}
		_, err := CVELookup().Run(context.Background(), registry.Input{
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
	a := run([]string{"CVE-2021-44228", "CVE-1999-0001", "CVE-2017-1000000"})
	b := run([]string{"CVE-2017-1000000", "CVE-2021-44228", "CVE-1999-0001"})
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatalf("dua run berbeda:\n%v\nvs\n%v", a, b)
	}
}

func TestCVESeverityMapping(t *testing.T) {
	// Skor numerik di adp (bukan cna) tetap terbaca.
	doc := circlCVEDoc{}
	if err := json.Unmarshal([]byte(cveFixtureCritical), &doc); err != nil {
		t.Fatal(err)
	}
	sev, score := cveSeverity(doc)
	if sev != "critical" || score != 10 {
		t.Errorf("severity = %q %.1f, ingin critical 10", sev, score)
	}
	// Rating teks "high" dari metrik other.
	doc2 := circlCVEDoc{}
	if err := json.Unmarshal([]byte(cveFixtureTextOnly), &doc2); err != nil {
		t.Fatal(err)
	}
	sev2, score2 := cveSeverity(doc2)
	if sev2 != "high" || score2 != 0 {
		t.Errorf("severity = %q %.1f, ingin high 0", sev2, score2)
	}
}

// FuzzCVEDocParse: parser CVE 5.x harus tahan JSON acak (metrics bisa
// array/string/absen; struktur bisa terpotong).
func FuzzCVEDocParse(f *testing.F) {
	f.Add(cveFixtureCritical)
	f.Add(cveFixtureHigh)
	f.Add(cveFixtureTextOnly)
	f.Add(cveFixtureRejected)
	f.Add(`{"containers":{"cna":{"metrics":"bukan-array"}}}`)
	f.Add(`{"containers":{"cna":{"metrics":`)
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		var doc circlCVEDoc
		if err := json.Unmarshal([]byte(s), &doc); err != nil {
			return
		}
		sev, score := cveSeverity(doc)
		switch sev {
		case "", "critical", "high", "medium", "low":
		default:
			t.Errorf("severity tak dikenal: %q", sev)
		}
		if score < 0 || score > 10 {
			t.Errorf("score di luar 0..10: %f", score)
		}
		_ = cveTitle(doc)
	})
}
