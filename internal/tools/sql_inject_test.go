package tools

// Test sql_inject (T1): fixture adalah "aplikasi" mini di atas httptest
// yang menirukan server rentan SQLi — error sintaks bocor, differential
// boolean, delay SLEEP, dan UNION SELECT yang benar-benar dievaluasi
// (jumlah kolom 3; ekspresi dijawab dari corpus tool sendiri supaya
// fixture tidak bisa "hafal" payload yang salah).
//
// Yang dikunci di sini:
//   - happy path tiga teknik (error/boolean/time) + metadata lengkap;
//   - anti-FP: server bersih → nol temuan;
//   - determinisme 12 run;
//   - cap >= biaya pass penuh (sinkron korpus);
//   - kontrak taskmgr: counters via ev.Counter == Summary.Counters;
//   - teknik tak dikenal ditolak; targets kosong ditolak; IPv6 loopback.

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"agent1337/internal/registry"
)

// ---------------------------------------------------------------------------
// Fixture: aplikasi mini dengan SQL "sungguhan" (3 kolom)
// ---------------------------------------------------------------------------

const (
	sqlTestNormalPage = "item 1: a fine product for sale — details, price, description, and availability"
	sqlTestShortPage  = "no results"
)

var (
	sqlTestConcatRe = regexp.MustCompile(`^CONCAT\(0x([0-9a-f]+),\((.*)\),0x([0-9a-f]+)\)$`)
	sqlTestPipeRe   = regexp.MustCompile(`^'(.*)'\|\|\((.*)\)\|\|'(.*)'$`)
	sqlTestCastRe   = regexp.MustCompile(`^'(.*)'\+CAST\(\((.*)\) AS NVARCHAR\(MAX\)\)\+'(.*)'$`)
)

// sqlTestCanned: nilai yang "dikembalikan database" untuk tiap ekspresi
// corpus. Di-key dengan dbms|key dari sqlMetadataQueries — otomatis
// mengikuti korpus tool, jadi test tidak bisa basi diam-diam.
var sqlTestCanned = map[string]string{
	"mysql|version": "8.0.36", "mysql|user": "app@localhost",
	"mysql|database": "shop", "mysql|tables": "users|orders|products",
	"postgres|version": "PostgreSQL 15.3", "postgres|user": "postgres",
	"postgres|database": "shopdb", "postgres|tables": "users|orders",
	"mssql|version": "Microsoft SQL Server 2019", "mssql|user": "sa",
	"mssql|database": "master", "mssql|tables": "users|orders",
	"sqlite|version": "3.44.0", "sqlite|tables": "t1|t2",
}

// sqlTestEvalExpr menjawab ekspresi SQL dari corpus tool dengan nilai
// canned; ekspresi tak dikenal → miss (bukan tebakan).
func sqlTestEvalExpr(expr string) (string, bool) {
	for _, dbms := range []string{"mysql", "postgres", "mssql", "sqlite"} {
		for _, q := range sqlMetadataQueries(dbms) {
			if q.expr == expr {
				v, ok := sqlTestCanned[dbms+"|"+q.key]
				return v, ok
			}
		}
	}
	return "", false
}

// sqlTestSplitTopLevel memecah daftar SELECT pada koma depth-0 (koma di
// dalam kurung/string bukan pemisah kolom).
func sqlTestSplitTopLevel(list string) []string {
	var out []string
	depth, start := 0, 0
	inQuote := false
	for i := 0; i < len(list); i++ {
		switch list[i] {
		case '\'':
			inQuote = !inQuote
		case '(':
			if !inQuote {
				depth++
			}
		case ')':
			if !inQuote {
				depth--
			}
		case ',':
			if !inQuote && depth == 0 {
				out = append(out, strings.TrimSpace(list[start:i]))
				start = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(list[start:]))
	return out
}

// sqlTestEvalColumn mengevaluasi satu kolom SELECT untuk shape yang
// dibangun tool: literal marker, CONCAT (mysql), || (postgres), CAST
// (mssql). NULL/unknown → "".
func sqlTestEvalColumn(col string) (string, bool) {
	col = strings.TrimSpace(col)
	if col == "NULL" {
		return "", true
	}
	if m := sqlTestConcatRe.FindStringSubmatch(col); m != nil {
		prefix, _ := hexDecodeTest(m[1])
		suffix, _ := hexDecodeTest(m[3])
		v, ok := sqlTestEvalExpr(m[2])
		if !ok {
			return "", false
		}
		return prefix + v + suffix, true
	}
	if m := sqlTestPipeRe.FindStringSubmatch(col); m != nil {
		v, ok := sqlTestEvalExpr(m[2])
		if !ok {
			return "", false
		}
		return m[1] + v + m[3], true
	}
	if m := sqlTestCastRe.FindStringSubmatch(col); m != nil {
		v, ok := sqlTestEvalExpr(m[2])
		if !ok {
			return "", false
		}
		return m[1] + v + m[3], true
	}
	if len(col) >= 2 && col[0] == '\'' && col[len(col)-1] == '\'' {
		return col[1 : len(col)-1], true // literal string (marker discovery)
	}
	return "", false
}

func hexDecodeTest(s string) (string, bool) {
	if len(s)%2 != 0 {
		return "", false
	}
	b := make([]byte, len(s)/2)
	for i := 0; i < len(b); i++ {
		n, err := strconv.ParseUint(s[i*2:i*2+2], 16, 8)
		if err != nil {
			return "", false
		}
		b[i] = byte(n)
	}
	return string(b), true
}

// sqlTestAppEval menirukan aplikasi: id = '<v>' di query string.
// Return body + apakah server membocorkan error sintaks.
func sqlTestAppEval(v string, sleepDelay time.Duration) (string, bool) {
	// UNION: daftar kolom harus 3 (jumlah kolom app); mismatch = error.
	if i := strings.Index(v, "UNION SELECT "); i >= 0 {
		list := strings.TrimSuffix(v[i+len("UNION SELECT "):], " -- -")
		cols := sqlTestSplitTopLevel(list)
		if len(cols) != 3 {
			return "", true
		}
		val, ok := sqlTestEvalColumn(cols[0])
		if !ok {
			return "", true
		}
		return val, false
	}
	switch {
	case v == "1":
		return sqlTestNormalPage, false
	case v == "1'", v == `1"`, v == `1\`:
		return "", true
	case strings.HasSuffix(v, "' AND '1'='1") || strings.HasSuffix(v, " AND 1=1"):
		return sqlTestNormalPage, false
	case strings.HasSuffix(v, "' AND '1'='2") || strings.HasSuffix(v, " AND 1=2"):
		return sqlTestShortPage, false
	case strings.Contains(v, "SLEEP("):
		if sleepDelay > 0 {
			time.Sleep(sleepDelay)
		}
		return sqlTestNormalPage, false
	}
	return sqlTestNormalPage, false
}

// sqlTestServer mengangkat httptest server dengan fixture di atas.
// sleepDelay=0 → tanpa delay (untuk test boolean/error); >0 → SLEEP nyata.
func sqlTestServer(t *testing.T, sleepDelay time.Duration) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/item", func(w http.ResponseWriter, r *http.Request) {
		body, sqlErr := sqlTestAppEval(r.URL.Query().Get("id"), sleepDelay)
		if sqlErr {
			fmt.Fprint(w, "You have an error in your SQL syntax near '"+r.URL.Query().Get("id")+"' at line 1")
			return
		}
		fmt.Fprint(w, body)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// sqlTestCleanServer: server yang mengabaikan input (parameterized) —
// tidak pernah error, tidak pernah delay, tidak pernah mengevaluasi.
func sqlTestCleanServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/item", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, sqlTestNormalPage)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestSQLInjectErrorBasedConfirmsAndExtractsMetadata(t *testing.T) {
	srv := sqlTestServer(t, 0)
	out, dir, em := exploitRun(t, SQLInject(), map[string]any{
		"targets": []string{srv.URL + "/item?id=1"},
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (samples: %v)", out.Summary.Counters["confirmed"], out.Summary.Samples)
	}
	if out.Summary.Counters["confirmed_error"] != 1 {
		t.Errorf("confirmed_error = %d, ingin 1", out.Summary.Counters["confirmed_error"])
	}
	if out.Summary.Counters["metadata"] != 1 {
		t.Fatalf("metadata = %d, ingin 1 (samples: %v)", out.Summary.Counters["metadata"], out.Summary.Samples)
	}
	// Metadata nyata dari fixture (bukan placeholder).
	joined := strings.Join(out.Summary.Samples, " | ")
	for _, want := range []string{"8.0.36", "app@localhost", "shop", "users,orders,products"} {
		if !strings.Contains(joined, want) {
			t.Errorf("samples tidak memuat %q: %s", want, joined)
		}
	}
	// Rows: confirmed lalu metadata, lewat emitter (bukan hanya summary).
	var states []string
	for _, r := range em.rows {
		states = append(states, r.State)
	}
	if strings.Join(states, ",") != "confirmed,metadata" {
		t.Errorf("row states = %v, ingin [confirmed metadata]", states)
	}
	// Kontrak taskmgr: counters WAJIB lewat ev.Counter dan cocok summary.
	for k, v := range out.Summary.Counters {
		if em.counter[k] != v {
			t.Errorf("counter %q: emitter=%d summary=%d (kontrak finalize)", k, em.counter[k], v)
		}
	}
	// Artifact: satu baris hasil dengan metadata terisi.
	raw, err := os.ReadFile(filepath.Join(dir, "sql_inject.jsonl"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(raw), `"technique":"error"`) || !strings.Contains(string(raw), `"version":"8.0.36"`) {
		t.Errorf("sql_inject.jsonl tidak memuat hasil: %s", raw)
	}
	if len(out.Artifacts) != 1 || out.Artifacts[0].Name != "sql_inject.jsonl" {
		t.Errorf("artifacts = %+v", out.Artifacts)
	}
}

func TestSQLInjectBooleanDifferentialConfirms(t *testing.T) {
	srv := sqlTestServer(t, 0)
	out, _, _ := exploitRun(t, SQLInject(), map[string]any{
		"targets":    []string{srv.URL + "/item?id=1"},
		"techniques": "boolean",
	})
	if out.Summary.Counters["confirmed"] != 1 || out.Summary.Counters["confirmed_boolean"] != 1 {
		t.Fatalf("confirmed_boolean = %d, ingin 1 (samples: %v)",
			out.Summary.Counters["confirmed_boolean"], out.Summary.Samples)
	}
	if out.Summary.Counters["metadata"] != 1 {
		t.Errorf("metadata = %d, ingin 1 (lanjutan setelah konfirmasi boolean)", out.Summary.Counters["metadata"])
	}
}

func TestSQLInjectTimeBasedConfirms(t *testing.T) {
	// Fixture benar-benar menahan respons; tool harus mengukur delay
	// ≥ ambang DI ATAS baseline dan memverifikasi ulang sekali.
	// Wall-clock test ini ~5.4 dtk (2 x 2.65 dtk sleep) — disengaja.
	if testing.Short() {
		t.Skip("time-based butuh sleep nyata")
	}
	srv := sqlTestServer(t, 2650*time.Millisecond)
	out, _, _ := exploitRun(t, SQLInject(), map[string]any{
		"targets":    []string{srv.URL + "/item?id=1"},
		"techniques": "time",
	})
	if out.Summary.Counters["confirmed"] != 1 || out.Summary.Counters["confirmed_time"] != 1 {
		t.Fatalf("confirmed_time = %d, ingin 1 (samples: %v)",
			out.Summary.Counters["confirmed_time"], out.Summary.Samples)
	}
	joined := strings.Join(out.Summary.Samples, " ")
	if !strings.Contains(joined, "dbms=mysql") {
		t.Errorf("SLEEP(3) harus memfingerprint mysql: %s", joined)
	}
}

func TestSQLInjectCleanServerNoFindings(t *testing.T) {
	srv := sqlTestCleanServer(t)
	out, _, em := exploitRun(t, SQLInject(), map[string]any{
		"targets": []string{srv.URL + "/item?id=1"},
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Errorf("server bersih terkonfirmasi: %v", out.Summary.Samples)
	}
	if out.Summary.Counters["metadata"] != 0 {
		t.Errorf("metadata diambil tanpa konfirmasi")
	}
	if len(em.rows) != 0 {
		t.Errorf("rows pada server bersih: %+v", em.rows)
	}
}

func TestSQLInjectDeterministicAcrossRuns(t *testing.T) {
	srv := sqlTestServer(t, 0)
	targets := []string{srv.URL + "/item?id=1"}
	var firstCounters, firstStates string
	for i := 0; i < 12; i++ {
		out, _, em := exploitRun(t, SQLInject(), map[string]any{"targets": targets})
		var states []string
		for _, r := range em.rows {
			states = append(states, r.State)
		}
		gotC := fmt.Sprintf("confirmed=%d metadata=%d total=%d",
			out.Summary.Counters["confirmed"], out.Summary.Counters["metadata"],
			out.Summary.Counters["confirmed"]+out.Summary.Counters["metadata"])
		gotS := strings.Join(states, ",")
		if i == 0 {
			firstCounters, firstStates = gotC, gotS
			continue
		}
		if gotC != firstCounters || gotS != firstStates {
			t.Fatalf("run %d tidak deterministik: %s/%s vs %s/%s", i, gotC, gotS, firstCounters, firstStates)
		}
	}
	if firstCounters != "confirmed=1 metadata=1 total=2" {
		t.Errorf("counter stabil tapi salah: %s", firstCounters)
	}
}

// TestSQLInjectCapCoversFullPass menjaga cap tetap >= biaya satu pass
// penuh (kasus terburuk: tidak ada konfirmasi dini, semua teknik aktif,
// metadata penuh). Sinkron dengan komentar sqlInjectMaxReqPerTarget.
func TestSQLInjectCapCoversFullPass(t *testing.T) {
	need := 0
	need += exploitMaxParams                         // baseline per param
	need += exploitMaxParams * len(sqlErrorPayloads) // error-based
	need += exploitMaxParams * len(sqlBoolPairs) * 2 // boolean (TRUE+FALSE)
	need += sqlTimeMaxAttempts                       // time-based
	need += 2 * sqlInjectMaxUnionCols                // discovery 2 prefix
	// Ekstraksi tanpa fingerprint: 3 kandidat DBMS gagal (1 query masing-
	// masing) + kandidat ke-4 berhasil (4 query) = 7.
	need += 3 + len(sqlMetadataQueries("mysql"))
	if sqlInjectMaxReqPerTarget < need {
		t.Errorf("cap %d < biaya pass penuh %d — check terakhir bisa kelewatan",
			sqlInjectMaxReqPerTarget, need)
	}
}

func TestSQLInjectUnknownTechniqueRejected(t *testing.T) {
	_, err := SQLInject().Run(testCtx(), registry.Input{
		Params:  map[string]any{"targets": "http://127.0.0.1/item?id=1", "techniques": "rce"},
		Workdir: t.TempDir(),
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "tidak dikenal") {
		t.Errorf("err = %v, ingin penolakan teknik tak dikenal", err)
	}
}

func TestSQLInjectEmptyTargetsRejected(t *testing.T) {
	_, err := SQLInject().Run(testCtx(), registry.Input{
		Params: map[string]any{}, Workdir: t.TempDir(),
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "targets kosong") {
		t.Errorf("err = %v, ingin penolakan targets kosong", err)
	}
}

func TestSQLInjectIPv6Target(t *testing.T) {
	l := startV6Server(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, sqlErr := sqlTestAppEval(r.URL.Query().Get("id"), 0)
		if sqlErr {
			fmt.Fprint(w, "You have an error in your SQL syntax")
			return
		}
		fmt.Fprint(w, body)
	}))
	addr := l.Addr().String() // "[::1]:port"
	port := addr[strings.LastIndex(addr, ":")+1:]
	out, _, _ := exploitRun(t, SQLInject(), map[string]any{
		"targets": []string{"http://[::1]:" + port + "/item?id=1"},
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (target IPv6 loopback)", out.Summary.Counters["confirmed"])
	}
}

func TestSQLFingerprintSig(t *testing.T) {
	cases := []struct{ body, want string }{
		{"Warning: mysql_query(): supplied argument is not valid", "mysql"},
		{"PostgreSQL query failed: pg_query(): server closed", "postgres"},
		{"Microsoft OLE DB Provider for SQL Server error '80040e14'", "mssql"},
		{"ORA-00933: SQL command not properly ended", "oracle"},
		{"SQLite error: no such table: users", "sqlite"},
		{"You have an error in your SQL syntax near '1'", ""},
		{"totally clean page", ""},
	}
	for _, c := range cases {
		if got := fingerprintSQLSig(c.body); got != c.want {
			t.Errorf("fingerprint(%q) = %q, ingin %q", c.body, got, c.want)
		}
	}
}
