package tools

// Test ssti_eval (T4): fixture adalah "engine mini" di atas httptest yang
// mengevaluasi ekspresi aritmetika di 8 keluarga sintaks (mode jinja2:
// 'a'*b → string repeat; mode twig: 'a'*b → koersi numerik). Negatif kunci:
// server bersih (tanpa evaluasi), server refleksi (ekspresi mentah
// muncul), dan server "debug" yang mengevaluasi TAPI juga meng-echo
// ekspresi mentah (harus DITOLAK gerbang raw-expression).
//
// Yang dikunci: konfirmasi dua pasangan operand, pemersempitan engine
// jinja2 vs twig, anti-FP (bersih/refleksi/debug), determinisme 12 run,
// cap >= biaya satu param penuh, dan IPv6 loopback.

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

	"agent1337/internal/registry"
)

// sstiTestNumeric: ekspresi aritmetika numerik di keluarga non-curly.
var sstiTestNumeric = []*regexp.Regexp{
	regexp.MustCompile(`\$\{\{(\d+)\*(\d+)\}\}`),      // spring
	regexp.MustCompile(`\$\{(\d+)\*(\d+)\}`),          // dollar
	regexp.MustCompile(`<%= (\d+)\*(\d+) %>`),         // erb
	regexp.MustCompile(`#\{(\d+)\*(\d+)\}`),           // hash
	regexp.MustCompile(`\{(\d+)\*(\d+)\}`),            // smarty
	regexp.MustCompile(`@\((\d+)\*(\d+)\)`),           // razor
	regexp.MustCompile(`#set\(\$x=(\d+)\*(\d+)\)\$x`), // velocity
}

var (
	sstiTestCurlyNum = regexp.MustCompile(`\{\{(\d+)\*(\d+)\}\}`)
	sstiTestCurlyStr = regexp.MustCompile(`\{\{'(\d+)'\*(\d+)\}\}`)
)

// sstiTestEval menirukan engine: {{'a'*b}} → repeat (jinja2) atau produk
// (twig); {{a*b}} dan keluarga lain → produk. Tanpa match → "".
func sstiTestEval(v, mode string) (string, bool) {
	if m := sstiTestCurlyStr.FindStringSubmatch(v); m != nil {
		a, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[2])
		if mode == "twig" {
			return strconv.Itoa(a * b), true
		}
		return strings.Repeat(m[1], b), true
	}
	if m := sstiTestCurlyNum.FindStringSubmatch(v); m != nil {
		a, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[2])
		return strconv.Itoa(a * b), true
	}
	for _, re := range sstiTestNumeric {
		if m := re.FindStringSubmatch(v); m != nil {
			a, _ := strconv.Atoi(m[1])
			b, _ := strconv.Atoi(m[2])
			return strconv.Itoa(a * b), true
		}
	}
	return "", false
}

// sstiTestServer: rentan — mengevaluasi input (mode jinja2/twig).
func sstiTestServer(t *testing.T, mode string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/render", func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query().Get("tpl")
		if out, ok := sstiTestEval(v, mode); ok {
			fmt.Fprint(w, "Result: "+out)
			return
		}
		fmt.Fprint(w, "welcome")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// sstiTestDebugServer: mengevaluasi TAPI juga meng-echo ekspresi mentah —
// gerbang raw-expression harus menolaknya.
func sstiTestDebugServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/render", func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query().Get("tpl")
		out, _ := sstiTestEval(v, "jinja2")
		fmt.Fprintf(w, "Debug: input=%s result=%s", v, out)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// sstiTestReflectServer: mengembalikan input mentah tanpa evaluasi.
func sstiTestReflectServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/render", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "you sent: "+r.URL.Query().Get("tpl"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// sstiTestCleanServer: halaman statis.
func sstiTestCleanServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/render", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "welcome")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestSSTIEvalConfirmsAndNarrowsJinja(t *testing.T) {
	srv := sstiTestServer(t, "jinja2")
	out, dir, em := exploitRun(t, SSTIEval(), map[string]any{
		"targets": []string{srv.URL + "/render?tpl=1"},
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (samples: %v)", out.Summary.Counters["confirmed"], out.Summary.Samples)
	}
	if out.Summary.Counters["engine"] != 1 {
		t.Fatalf("engine = %d, ingin 1", out.Summary.Counters["engine"])
	}
	joined := strings.Join(out.Summary.Samples, " | ")
	if !strings.Contains(joined, "family=curly") {
		t.Errorf("samples tidak menyebut keluarga curly: %s", joined)
	}
	if !strings.Contains(joined, "jinja2") {
		t.Errorf("pemersempitan engine gagal (jinja2): %s", joined)
	}
	var states []string
	for _, r := range em.rows {
		states = append(states, r.State)
	}
	if strings.Join(states, ",") != "confirmed,engine" {
		t.Errorf("row states = %v, ingin [confirmed engine]", states)
	}
	for k, v := range out.Summary.Counters {
		if em.counter[k] != v {
			t.Errorf("counter %q: emitter=%d summary=%d (kontrak finalize)", k, em.counter[k], v)
		}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "ssti_eval.jsonl"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(raw), `"family":"curly"`) || !strings.Contains(string(raw), "jinja2") {
		t.Errorf("ssti_eval.jsonl tidak memuat hasil: %s", raw)
	}
}

func TestSSTIEvalNarrowsTwig(t *testing.T) {
	srv := sstiTestServer(t, "twig")
	out, _, _ := exploitRun(t, SSTIEval(), map[string]any{
		"targets": []string{srv.URL + "/render?tpl=1"},
	})
	joined := strings.Join(out.Summary.Samples, " | ")
	if out.Summary.Counters["confirmed"] != 1 || !strings.Contains(joined, "twig") {
		t.Errorf("twig tidak teridentifikasi: %s", joined)
	}
}

func TestSSTIEvalRawEchoRejected(t *testing.T) {
	srv := sstiTestDebugServer(t)
	out, _, em := exploitRun(t, SSTIEval(), map[string]any{
		"targets": []string{srv.URL + "/render?tpl=1"},
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Errorf("server debug (raw echo) terkonfirmasi: %v", out.Summary.Samples)
	}
	if len(em.rows) != 0 {
		t.Errorf("rows pada server debug: %+v", em.rows)
	}
}

func TestSSTIEvalReflectionRejected(t *testing.T) {
	srv := sstiTestReflectServer(t)
	out, _, _ := exploitRun(t, SSTIEval(), map[string]any{
		"targets": []string{srv.URL + "/render?tpl=1"},
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Errorf("server refleksi terkonfirmasi: %v", out.Summary.Samples)
	}
}

func TestSSTIEvalCleanServerNoFindings(t *testing.T) {
	srv := sstiTestCleanServer(t)
	out, _, _ := exploitRun(t, SSTIEval(), map[string]any{
		"targets": []string{srv.URL + "/render?tpl=1"},
	})
	if out.Summary.Counters["confirmed"] != 0 || out.Summary.Counters["engine"] != 0 {
		t.Errorf("server bersih menghasilkan temuan: %v", out.Summary.Samples)
	}
}

func TestSSTIEvalDeterministicAcrossRuns(t *testing.T) {
	srv := sstiTestServer(t, "jinja2")
	targets := []string{srv.URL + "/render?tpl=1"}
	var first string
	for i := 0; i < 12; i++ {
		out, _, em := exploitRun(t, SSTIEval(), map[string]any{"targets": targets})
		var states []string
		for _, r := range em.rows {
			states = append(states, r.State)
		}
		got := fmt.Sprintf("confirmed=%d engine=%d states=%s",
			out.Summary.Counters["confirmed"], out.Summary.Counters["engine"], strings.Join(states, ","))
		if i == 0 {
			first = got
			continue
		}
		if got != first {
			t.Fatalf("run %d tidak deterministik: %s vs %s", i, got, first)
		}
	}
	if first != "confirmed=1 engine=1 states=confirmed,engine" {
		t.Errorf("counter stabil tapi salah: %s", first)
	}
}

// TestSSTIEvalCapCoversFullPass: (a) cap >= satu param penuh (2 pair × 8
// keluarga) + probe engine; (b) matriks satu param + probe selalu muat di
// bawah cap−reserve.
func TestSSTIEvalCapCoversFullPass(t *testing.T) {
	matrix := 2 * len(sstiFamilies)
	need := matrix + 1
	if sstiMaxReqPerTarget < need {
		t.Errorf("cap %d < biaya satu param penuh %d", sstiMaxReqPerTarget, need)
	}
	if matrix+1 > sstiMaxReqPerTarget-sstiReserve {
		t.Errorf("matriks+probe (%d) > cap−reserve (%d) — param pertama terpotong", matrix+1, sstiMaxReqPerTarget-sstiReserve)
	}
}

func TestSSTIEvalNoQueryParamSkips(t *testing.T) {
	out, _, em := exploitRun(t, SSTIEval(), map[string]any{
		"targets": []string{"http://127.0.0.1:1/x"},
	})
	if out.Summary.Counters["skipped_no_params"] != 1 {
		t.Errorf("skipped_no_params = %d, ingin 1", out.Summary.Counters["skipped_no_params"])
	}
	if len(em.rows) != 0 {
		t.Errorf("rows = %+v, ingin kosong", em.rows)
	}
}

func TestSSTIEvalOperandsIndependent(t *testing.T) {
	// 64 run: pasangan kedua tidak boleh kembar dengan pasangan pertama.
	for i := 0; i < 64; i++ {
		ops := sstiOperands()
		if ops[0] < 1000 || ops[0] > 9999 || ops[2] < 1000 || ops[2] > 9999 {
			t.Fatalf("operand di luar 1000..9999: %v", ops)
		}
		if ops[0] == ops[2] && ops[1] == ops[3] {
			t.Fatalf("pasangan kedua kembar: %v", ops)
		}
	}
}

func TestSSTIEvalIPv6Target(t *testing.T) {
	l := startV6Server(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if out, ok := sstiTestEval(r.URL.Query().Get("tpl"), "jinja2"); ok {
			fmt.Fprint(w, "Result: "+out)
			return
		}
		fmt.Fprint(w, "welcome")
	}))
	addr := l.Addr().String()
	port := addr[strings.LastIndex(addr, ":")+1:]
	out, _, _ := exploitRun(t, SSTIEval(), map[string]any{
		"targets": []string{"http://[::1]:" + port + "/render?tpl=1"},
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (target IPv6 loopback)", out.Summary.Counters["confirmed"])
	}
}

func TestSSTIEvalEmptyTargetsRejected(t *testing.T) {
	_, err := SSTIEval().Run(testCtx(), registry.Input{
		Params:  map[string]any{},
		Workdir: t.TempDir(),
	}, nopEmitter{})
	if err == nil {
		t.Error("targets kosong tidak ditolak")
	}
}
