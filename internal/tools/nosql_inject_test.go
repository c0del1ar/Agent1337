package tools

// Test nosql_inject (T10): fixture "aplikasi" mini di atas httptest yang
// MEM-PARSE operator (bukan meng-echo payload mentah): pola mongoose
// Model.find(req.query) klasik — $ne mengembalikan semua item, $eq nol
// hasil; $where / bracket malformed membocorkan error Mongo (500).
//
// Yang dikunci di sini:
//   - happy path auth_bypass (encoding bracket-get) + error (dua varian);
//   - encoding form-post hanya via POST (baseline POST lazy);
//   - encoding json-value hanya bila server mem-parse JSON di nilai;
//   - anti-FP: server bersih → nol temuan; respons meng-echo payload ditolak;
//   - baseline bergated (sudah memuat signature error) → skip jujur;
//   - hit gugur verifikasi pasangan kedua → unverified_hits, bukan confirmed;
//   - bentuk wire encoding (bracket/JSON/$where/malformed) di-pin byte-exact;
//   - determinisme 12 run; cap >= biaya pass penuh; kontrak emitter;
//   - teknik tak dikenal / targets kosong ditolak; IPv6 loopback.

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

// ---------------------------------------------------------------------------
// Fixture: aplikasi mini (pencarian mongoose)
// ---------------------------------------------------------------------------

const (
	nosqlTestItem1 = "item 1: a fine product for sale — details, price, availability"
	nosqlTestMiss  = "no results"
)

// nosqlTestAllItems daftar panjang: $ne (match-all) harus jelas beda dari
// "tidak match".
func nosqlTestAllItems() string {
	var b strings.Builder
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&b, "item %d: a fine product for sale — details, price, availability\n", i)
	}
	return b.String()
}

// nosqlTestRead membaca operator dari nilai param "id" (key bracket atau
// JSON-di-nilai). Fixture memahami payload, tidak pernah meng-echo mentah.
func nosqlTestRead(v url.Values) (op, val string) {
	if val := v.Get("id[$where]"); val != "" {
		return "where", val
	}
	if val, ok := v["id[$ne"]; ok {
		return "bad", strings.Join(val, "")
	}
	if val := v.Get("id[$ne]"); val != "" {
		return "ne", val
	}
	if val := v.Get("id[$eq]"); val != "" {
		return "eq", val
	}
	val = v.Get("id")
	if strings.HasPrefix(val, "{") {
		return "json", val
	}
	return "", val
}

// nosqlTestCore evaluasi ala mongoose: respons canned per operator.
func nosqlTestCore(op, val string) (int, string) {
	switch op {
	case "ne":
		return 200, nosqlTestAllItems()
	case "eq":
		return 200, nosqlTestMiss
	case "where":
		return 500, `{"ok":0,"errmsg":"MongoServerError: unknown top level operator: $where","code":2}`
	case "bad":
		return 500, `{"ok":0,"errmsg":"MongoParseError: Expecting ']', got end of string","code":9}`
	case "json":
		if strings.Contains(val, `"$ne"`) {
			return 200, nosqlTestAllItems()
		}
		return 200, nosqlTestMiss
	default:
		if val == "1" {
			return 200, nosqlTestItem1
		}
		return 200, nosqlTestMiss
	}
}

// nosqlTestHandler server rentan utama: GET + POST form mem-parse operator.
func nosqlTestHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query()
		if r.Method == http.MethodPost {
			_ = r.ParseForm()
			v = r.PostForm
		}
		status, body := nosqlTestCore(nosqlTestRead(v))
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	})
}

func nosqlTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(nosqlTestHandler())
	t.Cleanup(srv.Close)
	return srv
}

// nosqlTestCleanServer: memperlakukan semua nilai sebagai literal —
// operator tidak dievaluasi, tidak ada signature error.
func nosqlTestCleanHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query()
		if r.Method == http.MethodPost {
			_ = r.ParseForm()
			v = r.PostForm
		}
		if v.Get("id") == "1" {
			fmt.Fprint(w, nosqlTestItem1)
			return
		}
		fmt.Fprint(w, nosqlTestMiss)
	})
}

// nosqlTestEchoHandler: differential sungguhan TAPI body meng-echo query
// mentah — gerbang anti-echo wajib menolak (bukan differential palsu).
func nosqlTestEchoHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query()
		raw := r.URL.RawQuery
		if r.Method == http.MethodPost {
			_ = r.ParseForm()
			v = r.PostForm
			raw = r.PostForm.Encode()
		}
		status, body := nosqlTestCore(nosqlTestRead(v))
		w.WriteHeader(status)
		fmt.Fprint(w, body+" [raw:"+raw+"]")
	})
}

// nosqlTestGatedHandler: DB down — SEMUA respons memuat signature error
// (halaman memang sudah bocor) → teknik error harus skip jujur.
func nosqlTestGatedHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		fmt.Fprint(w, `{"ok":0,"errmsg":"MongoError: connection refused"}`)
	})
}

// nosqlTestFlakyHandler: rentan hanya untuk 3 request pertama (baseline +
// pasangan pertama), lalu bersih — pasangan verifikasi gugur.
func nosqlTestFlakyHandler() http.Handler {
	var n int
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		if n > 3 {
			fmt.Fprint(w, nosqlTestMiss)
			return
		}
		v := r.URL.Query()
		status, body := nosqlTestCore(nosqlTestRead(v))
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	})
}

// nosqlTestJSONOnlyHandler: hanya nilai JSON yang diparse (bracket-get
// tidak dievaluasi) — memaksa jalur encoding json-value.
func nosqlTestJSONOnlyHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		val := r.URL.Query().Get("id")
		if strings.HasPrefix(val, "{") {
			status, body := nosqlTestCore("json", val)
			w.WriteHeader(status)
			fmt.Fprint(w, body)
			return
		}
		if val == "1" {
			fmt.Fprint(w, nosqlTestItem1)
			return
		}
		fmt.Fprint(w, nosqlTestMiss)
	})
}

// nosqlTestPostOnlyHandler: GET literal (bersih), POST form mem-parse
// operator — memaksa jalur encoding form-post + baseline POST lazy.
func nosqlTestPostOnlyHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_ = r.ParseForm()
			status, body := nosqlTestCore(nosqlTestRead(r.PostForm))
			w.WriteHeader(status)
			fmt.Fprint(w, body)
			return
		}
		if r.URL.Query().Get("id") == "1" {
			fmt.Fprint(w, nosqlTestItem1)
			return
		}
		fmt.Fprint(w, nosqlTestMiss)
	})
}

func nosqlServerURL(t *testing.T, h http.Handler) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

// ---------------------------------------------------------------------------
// Test integrasi
// ---------------------------------------------------------------------------

func TestNoSQLInjectAuthBypass(t *testing.T) {
	srv := nosqlTestServer(t)
	out, dir, em := exploitRun(t, NoSQLInject(), map[string]any{
		"targets": []string{srv.URL + "/items?id=1"},
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (samples: %v)", out.Summary.Counters["confirmed"], out.Summary.Samples)
	}
	if out.Summary.Counters["confirmed_auth_bypass"] != 1 {
		t.Errorf("confirmed_auth_bypass = %d, ingin 1", out.Summary.Counters["confirmed_auth_bypass"])
	}
	joined := strings.Join(out.Summary.Samples, " ")
	if !strings.Contains(joined, "teknik=auth_bypass") || !strings.Contains(joined, "encoding=bracket-get") {
		t.Errorf("samples tidak memuat teknik/encoding: %s", joined)
	}
	// Row confirmed dengan bukti diferensial di Extra.
	if len(em.rows) != 1 || em.rows[0].State != "confirmed" {
		t.Fatalf("rows = %+v, ingin satu confirmed", em.rows)
	}
	extra := em.rows[0].Extra
	for _, want := range []string{"auth_bypass", "bracket-get", "differential", "verifikasi pasangan kedua"} {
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
	raw, err := os.ReadFile(filepath.Join(dir, "nosql_inject.jsonl"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(raw), `"technique":"auth_bypass"`) || !strings.Contains(string(raw), `"encoding":"bracket-get"`) {
		t.Errorf("nosql_inject.jsonl tidak memuat hasil: %s", raw)
	}
	if len(out.Artifacts) != 1 || out.Artifacts[0].Name != "nosql_inject.jsonl" {
		t.Errorf("artifacts = %+v", out.Artifacts)
	}
}

func TestNoSQLInjectErrorTechnique(t *testing.T) {
	srv := nosqlTestServer(t)
	out, _, em := exploitRun(t, NoSQLInject(), map[string]any{
		"targets":    []string{srv.URL + "/items?id=1"},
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
	for _, want := range []string{"MongoServerError", "MongoParseError", "verifikasi varian kedua"} {
		if !strings.Contains(extra, want) {
			t.Errorf("extra tidak memuat %q: %s", want, extra)
		}
	}
}

func TestNoSQLInjectJSONValueEncoding(t *testing.T) {
	srv := nosqlServerURL(t, nosqlTestJSONOnlyHandler())
	out, _, em := exploitRun(t, NoSQLInject(), map[string]any{
		"targets": []string{srv + "/items?id=1"},
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (samples: %v)", out.Summary.Counters["confirmed"], out.Summary.Samples)
	}
	if len(em.rows) != 1 || !strings.Contains(em.rows[0].Extra, "json-value") {
		t.Fatalf("rows = %+v, ingin encoding json-value", em.rows)
	}
}

func TestNoSQLInjectFormPostEncoding(t *testing.T) {
	srv := nosqlServerURL(t, nosqlTestPostOnlyHandler())
	out, _, em := exploitRun(t, NoSQLInject(), map[string]any{
		"targets": []string{srv + "/items?id=1"},
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (samples: %v)", out.Summary.Counters["confirmed"], out.Summary.Samples)
	}
	if len(em.rows) != 1 || !strings.Contains(em.rows[0].Extra, "form-post") {
		t.Fatalf("rows = %+v, ingin encoding form-post", em.rows)
	}
}

func TestNoSQLInjectCleanServerNoFindings(t *testing.T) {
	srv := nosqlServerURL(t, nosqlTestCleanHandler())
	out, _, em := exploitRun(t, NoSQLInject(), map[string]any{
		"targets": []string{srv + "/items?id=1"},
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Errorf("server bersih terkonfirmasi: %v", out.Summary.Samples)
	}
	if len(em.rows) != 0 {
		t.Errorf("rows pada server bersih: %+v", em.rows)
	}
}

func TestNoSQLInjectEchoRejected(t *testing.T) {
	srv := nosqlServerURL(t, nosqlTestEchoHandler())
	out, _, _ := exploitRun(t, NoSQLInject(), map[string]any{
		"targets": []string{srv + "/items?id=1"},
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Errorf("respons meng-echo payload tapi terkonfirmasi: %v", out.Summary.Samples)
	}
}

func TestNoSQLInjectBaselineGated(t *testing.T) {
	srv := nosqlServerURL(t, nosqlTestGatedHandler())
	out, _, em := exploitRun(t, NoSQLInject(), map[string]any{
		"targets":    []string{srv + "/items?id=1"},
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

func TestNoSQLInjectUnverifiedHitNotConfirmed(t *testing.T) {
	srv := nosqlServerURL(t, nosqlTestFlakyHandler())
	out, dir, em := exploitRun(t, NoSQLInject(), map[string]any{
		"targets":    []string{srv + "/items?id=1"},
		"techniques": "auth_bypass",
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
	raw, err := os.ReadFile(filepath.Join(dir, "nosql_inject.jsonl"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(raw), "gugur verifikasi") {
		t.Errorf("artifact tidak mencatat verifikasi gugur: %s", raw)
	}
}

func TestNoSQLInjectFocusParamAddsParam(t *testing.T) {
	srv := nosqlTestServer(t)
	out, _, _ := exploitRun(t, NoSQLInject(), map[string]any{
		"targets": []string{srv.URL + "/items"}, // tanpa query param
		"params":  "id",
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (fokus `params` menambah param)", out.Summary.Counters["confirmed"])
	}
}

func TestNoSQLInjectNoParamsSkipped(t *testing.T) {
	srv := nosqlTestServer(t)
	out, _, em := exploitRun(t, NoSQLInject(), map[string]any{
		"targets": []string{srv.URL + "/items"},
	})
	if out.Summary.Counters["skipped_no_params"] != 1 {
		t.Errorf("skipped_no_params = %d, ingin 1", out.Summary.Counters["skipped_no_params"])
	}
	if len(em.rows) != 0 {
		t.Errorf("rows tanpa param: %+v", em.rows)
	}
}

func TestNoSQLInjectDeterministicAcrossRuns(t *testing.T) {
	srv := nosqlTestServer(t)
	targets := []string{srv.URL + "/items?id=1"}
	var firstCounters, firstStates string
	for i := 0; i < 12; i++ {
		out, _, em := exploitRun(t, NoSQLInject(), map[string]any{"targets": targets})
		var states []string
		for _, r := range em.rows {
			states = append(states, r.State)
		}
		gotC := fmt.Sprintf("confirmed=%d auth=%d total=%d",
			out.Summary.Counters["confirmed"], out.Summary.Counters["confirmed_auth_bypass"],
			out.Summary.Counters["confirmed"]+out.Summary.Counters["confirmed_auth_bypass"])
		gotS := strings.Join(states, ",")
		if i == 0 {
			firstCounters, firstStates = gotC, gotS
			continue
		}
		if gotC != firstCounters || gotS != firstStates {
			t.Fatalf("run %d tidak deterministik: %s/%s vs %s/%s", i, gotC, gotS, firstCounters, firstStates)
		}
	}
	if firstCounters != "confirmed=1 auth=1 total=2" {
		t.Errorf("counter stabil tapi salah: %s", firstCounters)
	}
}

func TestNoSQLInjectUnknownTechniqueRejected(t *testing.T) {
	_, err := NoSQLInject().Run(testCtx(), registry.Input{
		Params:  map[string]any{"targets": "http://127.0.0.1/items?id=1", "techniques": "rce"},
		Workdir: t.TempDir(),
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "tidak dikenal") {
		t.Errorf("err = %v, ingin penolakan teknik tak dikenal", err)
	}
}

func TestNoSQLInjectEmptyTargetsRejected(t *testing.T) {
	_, err := NoSQLInject().Run(testCtx(), registry.Input{
		Params: map[string]any{}, Workdir: t.TempDir(),
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "targets kosong") {
		t.Errorf("err = %v, ingin penolakan targets kosong", err)
	}
}

func TestNoSQLInjectIPv6Target(t *testing.T) {
	l := startV6Server(t, nosqlTestHandler())
	addr := l.Addr().String() // "[::1]:port"
	out, _, _ := exploitRun(t, NoSQLInject(), map[string]any{
		"targets": []string{"http://" + addr + "/items?id=1"},
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (HTTP di [::1])", out.Summary.Counters["confirmed"])
	}
}

// TestNoSQLInjectCapCoversFullPass menjaga cap tetap >= biaya satu pass
// penuh TANPA konfirmasi (kasus terburuk: semua param, semua encoding,
// semua payload dicoba) + satu verifikasi penuh. Sinkron dengan komentar
// nosqlInjectMaxReqPerTarget.
func TestNoSQLInjectCapCoversFullPass(t *testing.T) {
	need := 0
	need += exploitMaxParams                             // baseline GET per param
	need += exploitMaxParams                             // baseline POST per param (lazy)
	need += exploitMaxParams * len(nosqlEncodings()) * 2 // auth: 3 encoding x pair T/F
	need += exploitMaxParams * 2                         // error: 2 varian per param
	// Satu verifikasi penuh (pasangan/varian kedua) harus muat di sisa cap.
	need += 2
	if nosqlInjectMaxReqPerTarget < need {
		t.Errorf("cap %d < biaya pass penuh %d — check terakhir bisa kelewatan",
			nosqlInjectMaxReqPerTarget, need)
	}
}

// ---------------------------------------------------------------------------
// Unit: bentuk wire encoding + gerbang diferensial/anti-echo
// ---------------------------------------------------------------------------

func TestNoSQLInjectWireForms(t *testing.T) {
	cases := []struct {
		param, key, value, want string
	}{
		{"id", "id[$ne]", "zzc", "http://h/items?id%5B%24ne%5D=zzc"},
		{"id", "id[$eq]", "zzc", "http://h/items?id%5B%24eq%5D=zzc"},
		{"id", "id", `{"$ne":"zzc"}`, "http://h/items?id=%7B%22%24ne%22%3A%22zzc%22%7D"},
		{"id", "id", `{"$eq":"zzc"}`, "http://h/items?id=%7B%22%24eq%22%3A%22zzc%22%7D"},
		{"id", "id[$where]", "1", "http://h/items?id%5B%24where%5D=1"},
		{"id", "id[$ne", "1", "http://h/items?id%5B%24ne=1"},
	}
	for _, c := range cases {
		if got := nosqlInjectGet("http://h/items?id=1", c.param, c.key, c.value); got != c.want {
			t.Errorf("nosqlInjectGet(%q,%q) = %q, ingin %q", c.key, c.value, got, c.want)
		}
	}
	if got := paramOfKey("id[$ne]"); got != "id" {
		t.Errorf("paramOfKey = %q, ingin id", got)
	}
	if got := paramOfKey("id"); got != "id" {
		t.Errorf("paramOfKey = %q, ingin id", got)
	}
}

func TestNoSQLInjectAuthDifferential(t *testing.T) {
	bl := nosqlBaseline{status: 200, length: len(nosqlTestItem1), body: nosqlTestItem1}
	list := strings.Repeat("x", 400)
	// Hit klasik: TRUE panjang, FALSE kosong.
	if _, ok := nosqlAuthDifferential(nosqlPair{200, 200, list, "", "u"}, bl); !ok {
		t.Error("TRUE panjang vs FALSE kosong harus hit")
	}
	// TRUE 403 (WAF memblokir $ne) → tolak.
	if _, ok := nosqlAuthDifferential(nosqlPair{403, 200, list, "", "u"}, bl); ok {
		t.Error("TRUE 403 (WAF) harus ditolak")
	}
	// Respons identik (server tidak mem-parse operator) → tolak.
	if _, ok := nosqlAuthDifferential(nosqlPair{200, 200, list, list, "u"}, bl); ok {
		t.Error("respons identik harus ditolak")
	}
	// FALSE hanya sedikit lebih pendek (dalam toleransi) → bukan diferensial.
	if _, ok := nosqlAuthDifferential(nosqlPair{200, 200, strings.Repeat("x", 500), strings.Repeat("x", 480), "u"}, bl); ok {
		t.Error("panjang serupa harus ditolak")
	}
	// FALSE 401 (ditolak) vs TRUE 200 → hit.
	if _, ok := nosqlAuthDifferential(nosqlPair{200, 401, "ok", "denied", "u"}, bl); !ok {
		t.Error("FALSE 401 vs TRUE 200 harus hit")
	}
}

func TestNoSQLInjectAuthHitEchoGate(t *testing.T) {
	bl := nosqlBaseline{status: 200, length: len(nosqlTestItem1), body: nosqlTestItem1}
	list := strings.Repeat("x", 400)
	clean := nosqlPair{200, 200, list, "", "u"}
	if _, ok := nosqlAuthHit(clean, bl, []string{"[$ne]"}); !ok {
		t.Error("diferensial tanpa refleksi harus lolos")
	}
	echoed := nosqlPair{200, 200, list + " [$ne]", "", "u"}
	if _, ok := nosqlAuthHit(echoed, bl, []string{"[$ne]"}); ok {
		t.Error("payload ter-echo harus ditolak")
	}
	// Token sudah ada di baseline → bukan refleksi payload ini.
	blTok := nosqlBaseline{status: 200, length: 20, body: "panduan: gunakan [$ne] untuk operator"}
	if _, ok := nosqlAuthHit(echoed, blTok, []string{"[$ne]"}); !ok {
		t.Error("token yang sudah ada di baseline tidak boleh memblokir")
	}
}
