package tools

// Test ldap_inject (T11): fixture "aplikasi" mini di atas httptest yang
// MEM-PARSE filter (bukan meng-echo payload mentah): pencarian direktori
// klasik yang menyusun filter `(uid=<val>)` — `*` match-all, nilai literal
// no-match, tautologi `)(` menutup filter, malformed membocorkan error
// javax.naming.
//
// Yang dikunci di sini:
//   - happy path tiga teknik (wildcard/bypass/error) terpisah;
//   - anti-FP: server bersih → nol temuan; respons meng-echo ditolak;
//   - baseline bergated (sudah memuat signature error) → skip jujur;
//   - hit gugur verifikasi rand kedua → unverified_hits, bukan confirmed;
//   - determinisme 12 run; cap >= biaya pass penuh; kontrak emitter;
//   - teknik tak dikenal / targets kosong ditolak; IPv6 loopback.

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

// ---------------------------------------------------------------------------
// Fixture: direktori mini (filter evaluator)
// ---------------------------------------------------------------------------

const (
	ldapTestOne     = "uid=1: satu entri (user satu), email satu@example.org"
	ldapTestNoMatch = "tidak ada hasil"
)

func ldapTestAllEntries() string {
	var b strings.Builder
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&b, "uid=%d: entri %d (user %d), email %d@example.org\n", i, i, i, i)
	}
	return b.String()
}

// ldapTestEval mengevaluasi nilai param "uid" ala direktori:
// wildcard `*` match-all; tautologi bypass match-all; malformed → error
// javax.naming; selain itu pencarian literal (tidak ada uid = nilai acak).
func ldapTestEval(val string) (int, string) {
	switch {
	case strings.Contains(val, "*)(uid=*))(|(uid=*"), strings.Contains(val, "*)(objectClass=*"):
		return 200, ldapTestAllEntries() // tautologi → semua
	case val == "*":
		return 200, ldapTestAllEntries() // wildcard match-all
	case strings.Contains(val, "*)("):
		return 500, "javax.naming.directory.InvalidSearchFilterException: Bad search filter"
	case val == "1":
		return 200, ldapTestOne
	default:
		return 200, ldapTestNoMatch // pencarian literal, tidak match
	}
}

func ldapTestHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, body := ldapTestEval(r.URL.Query().Get("uid"))
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	})
}

func ldapServerURL(t *testing.T, h http.Handler) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

// ldapTestLiteralHandler: `*` diperlakukan LITERAL (no match), hanya
// tautologi yang dievaluasi — memaksa jalur teknik bypass.
func ldapTestLiteralHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		val := r.URL.Query().Get("uid")
		switch {
		case strings.Contains(val, "*)(uid=*))(|(uid=*"), strings.Contains(val, "*)(objectClass=*"):
			fmt.Fprint(w, ldapTestAllEntries())
		case val == "1":
			fmt.Fprint(w, ldapTestOne)
		default:
			fmt.Fprint(w, ldapTestNoMatch)
		}
	})
}

// ldapTestCleanHandler: semua nilai literal — filter tidak pernah
// dievaluasi, tidak ada signature error.
func ldapTestCleanHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("uid") == "1" {
			fmt.Fprint(w, ldapTestOne)
			return
		}
		fmt.Fprint(w, ldapTestNoMatch)
	})
}

// ldapTestEchoHandler: differential sungguhan TAPI body meng-echo query
// mentah — gerbang anti-echo wajib menolak.
func ldapTestEchoHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, body := ldapTestEval(r.URL.Query().Get("uid"))
		w.WriteHeader(status)
		fmt.Fprint(w, body+" [query:"+r.URL.RawQuery+"]")
	})
}

// ldapTestGatedHandler: direktori down — SEMUA respons memuat signature
// error (halaman memang sudah bocor) → teknik error harus skip jujur.
func ldapTestGatedHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		fmt.Fprint(w, "LDAPException: connection refused (server down)")
	})
}

// ldapTestFlakyHandler: rentan hanya 3 request pertama (baseline + pasangan
// pertama), lalu bersih — pasangan verifikasi gugur.
func ldapTestFlakyHandler() http.Handler {
	var n int
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		if n > 3 {
			fmt.Fprint(w, ldapTestNoMatch)
			return
		}
		status, body := ldapTestEval(r.URL.Query().Get("uid"))
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	})
}

// ---------------------------------------------------------------------------
// Test integrasi
// ---------------------------------------------------------------------------

func TestLDAPInjectWildcard(t *testing.T) {
	srv := ldapServerURL(t, ldapTestHandler())
	out, dir, em := exploitRun(t, LDAPInject(), map[string]any{
		"targets": []string{srv + "/search?uid=1"},
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (samples: %v)", out.Summary.Counters["confirmed"], out.Summary.Samples)
	}
	if out.Summary.Counters["confirmed_wildcard"] != 1 {
		t.Errorf("confirmed_wildcard = %d, ingin 1", out.Summary.Counters["confirmed_wildcard"])
	}
	joined := strings.Join(out.Summary.Samples, " ")
	if !strings.Contains(joined, "teknik=wildcard") {
		t.Errorf("samples tidak memuat teknik wildcard: %s", joined)
	}
	if len(em.rows) != 1 || em.rows[0].State != "confirmed" {
		t.Fatalf("rows = %+v, ingin satu confirmed", em.rows)
	}
	extra := em.rows[0].Extra
	for _, want := range []string{"wildcard", "differential", "verifikasi rand kedua"} {
		if !strings.Contains(extra, want) {
			t.Errorf("extra tidak memuat %q: %s", want, extra)
		}
	}
	// Kontrak taskmgr: counters via ev.Counter == Summary.Counters.
	for k, v := range out.Summary.Counters {
		if em.counter[k] != v {
			t.Errorf("counter %q: emitter=%d summary=%d (kontrak finalize)", k, em.counter[k], v)
		}
	}
	// Artifact.
	raw, err := os.ReadFile(filepath.Join(dir, "ldap_inject.jsonl"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(raw), `"technique":"wildcard"`) {
		t.Errorf("ldap_inject.jsonl tidak memuat hasil: %s", raw)
	}
	if len(out.Artifacts) != 1 || out.Artifacts[0].Name != "ldap_inject.jsonl" {
		t.Errorf("artifacts = %+v", out.Artifacts)
	}
}

func TestLDAPInjectBypass(t *testing.T) {
	srv := ldapServerURL(t, ldapTestLiteralHandler())
	out, _, em := exploitRun(t, LDAPInject(), map[string]any{
		"targets": []string{srv + "/search?uid=1"},
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (samples: %v)", out.Summary.Counters["confirmed"], out.Summary.Samples)
	}
	if out.Summary.Counters["confirmed_bypass"] != 1 {
		t.Errorf("confirmed_bypass = %d, ingin 1", out.Summary.Counters["confirmed_bypass"])
	}
	if len(em.rows) != 1 || !strings.Contains(em.rows[0].Extra, "bypass-uid") {
		t.Fatalf("rows = %+v, ingin payload bypass-uid", em.rows)
	}
}

func TestLDAPInjectErrorTechnique(t *testing.T) {
	srv := ldapServerURL(t, ldapTestHandler())
	out, _, em := exploitRun(t, LDAPInject(), map[string]any{
		"targets":    []string{srv + "/search?uid=1"},
		"techniques": "error",
	})
	if out.Summary.Counters["confirmed"] != 1 || out.Summary.Counters["confirmed_error"] != 1 {
		t.Fatalf("confirmed = %d error = %d, ingin 1/1 (samples: %v)",
			out.Summary.Counters["confirmed"], out.Summary.Counters["confirmed_error"], out.Summary.Samples)
	}
	if len(em.rows) != 1 || em.rows[0].State != "confirmed" {
		t.Fatalf("rows = %+v", em.rows)
	}
	extra := em.rows[0].Extra
	for _, want := range []string{"javax.naming", "verifikasi varian kedua"} {
		if !strings.Contains(extra, want) {
			t.Errorf("extra tidak memuat %q: %s", want, extra)
		}
	}
}

func TestLDAPInjectCleanServerNoFindings(t *testing.T) {
	srv := ldapServerURL(t, ldapTestCleanHandler())
	out, _, em := exploitRun(t, LDAPInject(), map[string]any{
		"targets": []string{srv + "/search?uid=1"},
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Errorf("server bersih terkonfirmasi: %v", out.Summary.Samples)
	}
	if len(em.rows) != 0 {
		t.Errorf("rows pada server bersih: %+v", em.rows)
	}
}

func TestLDAPInjectEchoRejected(t *testing.T) {
	srv := ldapServerURL(t, ldapTestEchoHandler())
	out, _, _ := exploitRun(t, LDAPInject(), map[string]any{
		"targets": []string{srv + "/search?uid=1"},
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Errorf("respons meng-echo payload tapi terkonfirmasi: %v", out.Summary.Samples)
	}
}

func TestLDAPInjectBaselineGated(t *testing.T) {
	srv := ldapServerURL(t, ldapTestGatedHandler())
	out, _, em := exploitRun(t, LDAPInject(), map[string]any{
		"targets":    []string{srv + "/search?uid=1"},
		"techniques": "error",
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Errorf("halaman sudah bocor tapi terkonfirmasi: %v", out.Summary.Samples)
	}
	if out.Summary.Counters["baseline_gated"] != 1 {
		t.Errorf("baseline_gated = %d, ingin 1", out.Summary.Counters["baseline_gated"])
	}
	if len(em.rows) != 0 {
		t.Errorf("rows pada baseline bergated: %+v", em.rows)
	}
}

func TestLDAPInjectUnverifiedHitNotConfirmed(t *testing.T) {
	srv := ldapServerURL(t, ldapTestFlakyHandler())
	out, dir, em := exploitRun(t, LDAPInject(), map[string]any{
		"targets":    []string{srv + "/search?uid=1"},
		"techniques": "wildcard",
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Errorf("hit gugur verifikasi tapi terkonfirmasi: %v", out.Summary.Samples)
	}
	if out.Summary.Counters["unverified_hits"] != 1 {
		t.Errorf("unverified_hits = %d, ingin 1", out.Summary.Counters["unverified_hits"])
	}
	if len(em.rows) != 0 {
		t.Errorf("rows pada hit tak terverifikasi: %+v", em.rows)
	}
	// Catatan jujur per target ada di artifact (pola cve_poc/sql_inject).
	raw, err := os.ReadFile(filepath.Join(dir, "ldap_inject.jsonl"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(raw), "gugur verifikasi") {
		t.Errorf("artifact tidak mencatat verifikasi gugur: %s", raw)
	}
}

func TestLDAPInjectFocusParamAddsParam(t *testing.T) {
	srv := ldapServerURL(t, ldapTestHandler())
	out, _, _ := exploitRun(t, LDAPInject(), map[string]any{
		"targets": []string{srv + "/search"}, // tanpa query param
		"params":  "uid",
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (fokus `params` menambah param)", out.Summary.Counters["confirmed"])
	}
}

func TestLDAPInjectNoParamsSkipped(t *testing.T) {
	srv := ldapServerURL(t, ldapTestHandler())
	out, _, em := exploitRun(t, LDAPInject(), map[string]any{
		"targets": []string{srv + "/search"},
	})
	if out.Summary.Counters["skipped_no_params"] != 1 {
		t.Errorf("skipped_no_params = %d, ingin 1", out.Summary.Counters["skipped_no_params"])
	}
	if len(em.rows) != 0 {
		t.Errorf("rows tanpa param: %+v", em.rows)
	}
}

func TestLDAPInjectDeterministicAcrossRuns(t *testing.T) {
	srv := ldapServerURL(t, ldapTestHandler())
	targets := []string{srv + "/search?uid=1"}
	var firstCounters, firstStates string
	for i := 0; i < 12; i++ {
		out, _, em := exploitRun(t, LDAPInject(), map[string]any{"targets": targets})
		var states []string
		for _, r := range em.rows {
			states = append(states, r.State)
		}
		gotC := fmt.Sprintf("confirmed=%d wildcard=%d total=%d",
			out.Summary.Counters["confirmed"], out.Summary.Counters["confirmed_wildcard"],
			out.Summary.Counters["confirmed"]+out.Summary.Counters["confirmed_wildcard"])
		gotS := strings.Join(states, ",")
		if i == 0 {
			firstCounters, firstStates = gotC, gotS
			continue
		}
		if gotC != firstCounters || gotS != firstStates {
			t.Fatalf("run %d tidak deterministik: %s/%s vs %s/%s", i, gotC, gotS, firstCounters, firstStates)
		}
	}
	if firstCounters != "confirmed=1 wildcard=1 total=2" {
		t.Errorf("counter stabil tapi salah: %s", firstCounters)
	}
}

// TestLDAPInjectCapCoversFullPass menjaga cap tetap >= biaya satu pass
// penuh TANPA konfirmasi (semua param, semua payload) + satu verifikasi
// pasangan. Sinkron dengan komentar ldapInjectMaxReqPerTarget.
func TestLDAPInjectCapCoversFullPass(t *testing.T) {
	need := 0
	need += exploitMaxParams                                // baseline per param
	need += exploitMaxParams * 2                            // wildcard: pair TRUE/FALSE
	need += exploitMaxParams * 2 * len(ldapBypassFilters()) // bypass: 2 varian x pair
	need += exploitMaxParams * len(ldapErrFilters())        // error: 2 varian
	need += 2                                               // satu verifikasi pasangan
	if ldapInjectMaxReqPerTarget < need {
		t.Errorf("cap %d < biaya pass penuh %d — check terakhir bisa kelewatan",
			ldapInjectMaxReqPerTarget, need)
	}
}

func TestLDAPInjectUnknownTechniqueRejected(t *testing.T) {
	_, err := LDAPInject().Run(testCtx(), registry.Input{
		Params:  map[string]any{"targets": "http://127.0.0.1/search?uid=1", "techniques": "rce"},
		Workdir: t.TempDir(),
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "tidak dikenal") {
		t.Errorf("err = %v, ingin penolakan teknik tak dikenal", err)
	}
}

func TestLDAPInjectEmptyTargetsRejected(t *testing.T) {
	_, err := LDAPInject().Run(testCtx(), registry.Input{
		Params: map[string]any{}, Workdir: t.TempDir(),
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "targets kosong") {
		t.Errorf("err = %v, ingin penolakan targets kosong", err)
	}
}

func TestLDAPInjectIPv6Target(t *testing.T) {
	l := startV6Server(t, ldapTestHandler())
	addr := l.Addr().String() // "[::1]:port"
	out, _, _ := exploitRun(t, LDAPInject(), map[string]any{
		"targets": []string{"http://" + addr + "/search?uid=1"},
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (HTTP di [::1])", out.Summary.Counters["confirmed"])
	}
}

// ---------------------------------------------------------------------------
// Unit: gerbang differential/anti-echo + error
// ---------------------------------------------------------------------------

func TestLDAPInjectDifferentialHit(t *testing.T) {
	bl := ldapBaseline{status: 200, length: len(ldapTestOne), body: ldapTestOne}
	all := ldapTestAllEntries()
	// Hit klasik: TRUE semua entri, FALSE no-match.
	if _, ok := ldapDifferentialHit(200, all, 200, ldapTestNoMatch, "zzrandzz", bl, []string{"*)(uid=*"}); !ok {
		t.Error("TRUE semua vs FALSE no-match harus hit")
	}
	// FALSE meng-echo rand (tidak ada di baseline) → tolak.
	if _, ok := ldapDifferentialHit(200, all, 200, "tidak ada hasil untuk zzrandzz", "zzrandzz", bl, nil); ok {
		t.Error("FALSE yang meng-echo rand harus ditolak")
	}
	// TRUE meng-echo payload (tidak ada di baseline) → tolak.
	if _, ok := ldapDifferentialHit(200, all+" [query: uid=*)(uid=*", 200, ldapTestNoMatch, "zzrandzz", bl, []string{"*)(uid=*"}); ok {
		t.Error("TRUE yang meng-echo payload harus ditolak")
	}
	// Respons identik → tolak.
	if _, ok := ldapDifferentialHit(200, all, 200, all, "zzrandzz", bl, nil); ok {
		t.Error("respons identik harus ditolak")
	}
	// TRUE 403 (WAF) → tolak.
	if _, ok := ldapDifferentialHit(403, all, 200, ldapTestNoMatch, "zzrandzz", bl, nil); ok {
		t.Error("TRUE 403 (WAF) harus ditolak")
	}
	// Token yang sudah ada di baseline tidak memblokir.
	blTok := ldapBaseline{status: 200, length: 30, body: "petunjuk: gunakan *)(uid=* untuk contoh"}
	if _, ok := ldapDifferentialHit(200, all, 200, ldapTestNoMatch, "zzrandzz", blTok, []string{"*)(uid=*"}); !ok {
		t.Error("token yang sudah ada di baseline tidak boleh memblokir")
	}
}

func TestLDAPInjectErrHit(t *testing.T) {
	bl := ldapBaseline{status: 200, length: len(ldapTestOne), body: ldapTestOne}
	f := ldapErrFilters()[0]
	// Signature + status 500 + payload tidak ter-echo → hit.
	ev, ok := ldapErrHit(500, "javax.naming.directory.InvalidSearchFilterException: Bad search filter", f, bl)
	if !ok || !strings.Contains(ev, "javax.naming") {
		t.Errorf("hit = %v (%s), ingin signature javax.naming", ok, ev)
	}
	// Status 200 dengan teks serupa → tolak (halaman debug).
	if _, ok := ldapErrHit(200, "javax.naming.directory.InvalidSearchFilterException: Bad search filter", f, bl); ok {
		t.Error("status 200 harus ditolak")
	}
	// Payload ter-echo → tolak.
	if _, ok := ldapErrHit(500, "Bad search filter: *)( [query: uid=%2A%29%28]", f, bl); ok {
		t.Error("payload ter-echo harus ditolak")
	}
	// Baseline sudah memuat signature → tolak.
	if _, ok := ldapErrHit(500, "LDAPException: down", f, ldapBaseline{status: 500, length: 10, sig: true, body: "LDAPException"}); ok {
		t.Error("baseline bergated harus ditolak")
	}
}
