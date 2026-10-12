package tools

// Test rce_exec (T6): fixture adalah "engine mini" di atas httptest yang
// mengeksekusi gadget yang didukung server dan mengembalikan output
// perintah recon (`id`/`ver`) — TANPA meng-echo payload. Negatif kunci:
// server debug (mengevaluasi TAPI meng-echo payload mentah — gerbang
// token harus menolaknya), server refleksi, server bersih, dan server
// yang hanya mengeksekusi varian pertama (verifikasi varian kedua gugur
// → tidak dilaporkan).
//
// Yang dikunci: konfirmasi shell (marker + uid) dan argv (uid di body),
// gerbang baseline (uid statis tidak lolos), verifikasi varian kedua,
// determinisme 12 run, cap >= biaya sapuan penuh, validasi param, dan
// IPv6 loopback.

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

var (
	rceTestCycler    = regexp.MustCompile(`cycler\.__init__\.__globals__\.os\.popen\('([^']*)'\)`)
	rceTestLipsum    = regexp.MustCompile(`lipsum\.__globals__\.os\.popen\('([^']*)'\)`)
	rceTestTwigFil   = regexp.MustCompile(`\{\{\['([^']*)'\]\|filter\('system'\)\}\}`)
	rceTestTwigMap   = regexp.MustCompile(`\{\{\['([^']*)'\]\|map\('system'\)\}\}`)
	rceTestSpringPB1 = regexp.MustCompile(`new java\.lang\.ProcessBuilder\("([^"]*)"\)`)
	rceTestSpringPB2 = regexp.MustCompile(`new java\.lang\.ProcessBuilder\(new java\.lang\.String\[\]\{"([^"]*)"\}\)`)
)

// rceTestShell menirukan eksekusi shell string: segmen `echo`/`id`/`ver`.
func rceTestShell(script string) string {
	var out strings.Builder
	for _, cmd := range strings.FieldsFunc(script, func(r rune) bool {
		return r == ';' || r == '&' || r == '|' || r == '\n'
	}) {
		cmd = strings.TrimSpace(cmd)
		switch {
		case strings.HasPrefix(cmd, "echo "):
			out.WriteString(strings.TrimPrefix(cmd, "echo "))
		case cmd == "id":
			out.WriteString("uid=33(www-data) gid=33(www-data) groups=33(www-data)")
		case cmd == "ver":
			out.WriteString("Microsoft Windows [Version 10.0.19041.1052]")
		}
	}
	return out.String()
}

// rceTestRun menirukan executor argv: hanya perintah recon tetap.
func rceTestRun(argv string) string {
	switch argv {
	case "id":
		return "uid=33(www-data) gid=33(www-data) groups=33(www-data)"
	case "cmd.exe /c ver":
		return "Microsoft Windows [Version 10.0.19041.1052]"
	}
	return ""
}

// rceTestEval: deteksi gadget yang didukung server, eksekusi perintah
// recon di dalamnya, kembalikan output (tanpa payload mentah).
func rceTestEval(v string, supported map[string]bool) (string, bool) {
	for _, g := range []struct {
		label string
		re    *regexp.Regexp
		argv  bool
	}{
		{"popen-cycler", rceTestCycler, false},
		{"popen-lipsum", rceTestLipsum, false},
		{"filter-system", rceTestTwigFil, false},
		{"map-system", rceTestTwigMap, false},
		{"processbuilder", rceTestSpringPB1, true},
		{"processbuilder-array", rceTestSpringPB2, true},
	} {
		if !supported[g.label] {
			continue
		}
		m := g.re.FindStringSubmatch(v)
		if m == nil {
			continue
		}
		if g.argv {
			return rceTestRun(m[1]), true
		}
		return rceTestShell(m[1]), true
	}
	return "", false
}

// rceTestServer: rentan — mengeksekusi gadget yang didukung.
func rceTestServer(t *testing.T, supported map[string]bool) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/render", func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query().Get("tpl")
		if v == "" || v == "1" {
			fmt.Fprint(w, "ping ok")
			return
		}
		if out, ok := rceTestEval(v, supported); ok {
			fmt.Fprint(w, "Result: "+out)
			return
		}
		fmt.Fprint(w, "welcome")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// rceTestDebugServer: mengevaluasi TAPI juga meng-echo payload mentah —
// gerbang token mentah harus menolaknya.
func rceTestDebugServer(t *testing.T, supported map[string]bool) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/render", func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query().Get("tpl")
		out, _ := rceTestEval(v, supported)
		fmt.Fprintf(w, "Debug: input=%s result=%s", v, out)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// rceTestReflectServer: merefleksikan input mentah tanpa evaluasi.
func rceTestReflectServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/render", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "you sent: "+r.URL.Query().Get("tpl"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// rceTestCleanServer: halaman statis tanpa evaluasi.
func rceTestCleanServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/render", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "welcome")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func rceTestJinja() map[string]bool {
	return map[string]bool{"popen-cycler": true, "popen-lipsum": true}
}

func TestRCEExecConfirmsJinja2ShellUnix(t *testing.T) {
	srv := rceTestServer(t, rceTestJinja())
	out, dir, _ := exploitRun(t, RCEExec(), map[string]any{
		"targets": []string{srv.URL + "/render?tpl=1"},
		"os":      "unix",
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (samples: %v)", out.Summary.Counters["confirmed"], out.Summary.Samples)
	}
	if out.Summary.Counters["cmd_output"] != 1 {
		t.Fatalf("cmd_output = %d, ingin 1", out.Summary.Counters["cmd_output"])
	}
	joined := strings.Join(out.Summary.Samples, " | ")
	if !strings.Contains(joined, "engine=jinja2") || !strings.Contains(joined, "gadget=popen-cycler") {
		t.Errorf("samples tidak menyebut engine/gadget: %s", joined)
	}
	if !strings.Contains(joined, "uid=33(www-data)") {
		t.Errorf("samples tidak memuat output id: %s", joined)
	}
	// Artifact tertulis.
	if _, err := os.Stat(filepath.Join(dir, "rce_exec.jsonl")); err != nil {
		t.Errorf("artifact rce_exec.jsonl tidak ada: %v", err)
	}
	if len(out.Artifacts) != 1 || out.Artifacts[0].Name != "rce_exec.jsonl" {
		t.Errorf("artifacts = %+v, ingin rce_exec.jsonl", out.Artifacts)
	}
}

func TestRCEExecTwigShellGadget(t *testing.T) {
	srv := rceTestServer(t, map[string]bool{"filter-system": true, "map-system": true})
	out, _, _ := exploitRun(t, RCEExec(), map[string]any{
		"targets": []string{srv.URL + "/render?tpl=1"},
		"engines": "twig",
		"os":      "unix",
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (samples: %v)", out.Summary.Counters["confirmed"], out.Summary.Samples)
	}
	joined := strings.Join(out.Summary.Samples, " | ")
	if !strings.Contains(joined, "engine=twig") || !strings.Contains(joined, "uid=33(www-data)") {
		t.Errorf("samples twig salah: %s", joined)
	}
}

func TestRCEExecWindowsVer(t *testing.T) {
	srv := rceTestServer(t, map[string]bool{"filter-system": true, "map-system": true})
	out, _, _ := exploitRun(t, RCEExec(), map[string]any{
		"targets": []string{srv.URL + "/render?tpl=1"},
		"engines": "twig",
		"os":      "windows",
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (samples: %v)", out.Summary.Counters["confirmed"], out.Summary.Samples)
	}
	joined := strings.Join(out.Summary.Samples, " | ")
	if !strings.Contains(strings.ToLower(joined), "microsoft windows [version") {
		t.Errorf("samples tidak memuat output ver: %s", joined)
	}
}

func TestRCEExecArgvGadgetSpring(t *testing.T) {
	// Gadget argv (ProcessBuilder): tanpa marker — signature uid= di body,
	// dan baseline tidak boleh memuatnya.
	srv := rceTestServer(t, map[string]bool{"processbuilder": true, "processbuilder-array": true})
	out, _, _ := exploitRun(t, RCEExec(), map[string]any{
		"targets": []string{srv.URL + "/render?tpl=1"},
		"engines": "spring",
		"os":      "unix",
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (samples: %v)", out.Summary.Counters["confirmed"], out.Summary.Samples)
	}
	joined := strings.Join(out.Summary.Samples, " | ")
	if !strings.Contains(joined, "engine=spring") || !strings.Contains(joined, "uid=33(www-data)") {
		t.Errorf("samples spring salah: %s", joined)
	}
}

func TestRCEExecBaselineGateArgv(t *testing.T) {
	// Halaman statis yang memuat uid= di SEMUA respons (mis. dokumentasi):
	// gate baseline harus menolak gadget argv.
	mux := http.NewServeMux()
	mux.HandleFunc("/render", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "docs: example uid=0(root) gid=0(root) groups=0(root)")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	out, _, _ := exploitRun(t, RCEExec(), map[string]any{
		"targets": []string{srv.URL + "/render?tpl=1"},
		"engines": "spring",
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Fatalf("confirmed = %d, ingin 0 (uid= statis di baseline tidak boleh lolos)", out.Summary.Counters["confirmed"])
	}
}

func TestRCEExecDebugEchoRejected(t *testing.T) {
	// Mengeksekusi TAPI meng-echo payload mentah → token gadget muncul →
	// ditolak (nol temuan).
	srv := rceTestDebugServer(t, rceTestJinja())
	out, _, _ := exploitRun(t, RCEExec(), map[string]any{
		"targets": []string{srv.URL + "/render?tpl=1"},
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Fatalf("confirmed = %d, ingin 0 (payload mentah ter-echo)", out.Summary.Counters["confirmed"])
	}
}

func TestRCEExecReflectAndCleanZero(t *testing.T) {
	for name, srv := range map[string]*httptest.Server{
		"reflect": rceTestReflectServer(t),
		"clean":   rceTestCleanServer(t),
	} {
		out, _, _ := exploitRun(t, RCEExec(), map[string]any{
			"targets": []string{srv.URL + "/render?tpl=1"},
		})
		if out.Summary.Counters["confirmed"] != 0 {
			t.Errorf("%s: confirmed = %d, ingin 0", name, out.Summary.Counters["confirmed"])
		}
	}
}

func TestRCEExecSecondVariantRequired(t *testing.T) {
	// Server hanya mengeksekusi varian pertama (cycler) — verifikasi
	// varian kedua (lipsum) gagal → TIDAK boleh dilaporkan.
	srv := rceTestServer(t, map[string]bool{"popen-cycler": true})
	out, _, em := exploitRun(t, RCEExec(), map[string]any{
		"targets": []string{srv.URL + "/render?tpl=1"},
		"engines": "jinja2",
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Fatalf("confirmed = %d, ingin 0 (verifikasi varian kedua gagal)", out.Summary.Counters["confirmed"])
	}
	if em.counter["unverified_hits"] < 1 {
		t.Errorf("unverified_hits = %d, ingin >= 1", em.counter["unverified_hits"])
	}
}

func TestRCEExecDeterministic(t *testing.T) {
	srv := rceTestServer(t, rceTestJinja())
	for i := 0; i < 12; i++ {
		out, _, _ := exploitRun(t, RCEExec(), map[string]any{
			"targets": []string{srv.URL + "/render?tpl=1"},
			"engines": "jinja2",
			"os":      "unix",
		})
		if out.Summary.Counters["confirmed"] != 1 {
			t.Fatalf("run %d: confirmed = %d, ingin 1", i, out.Summary.Counters["confirmed"])
		}
	}
}

func TestRCEExecCapCoversFullPass(t *testing.T) {
	// Biaya sapuan penuh satu os yang DIJAMIN muat di bawah cap:
	// baseline per param + param × engine + verifikasi varian kedua.
	sweep := exploitMaxParams + exploitMaxParams*len(rceEngines) + 2
	if sweep > rceExecMaxReqPerTarget {
		t.Fatalf("sapuan penuh %d > cap %d", sweep, rceExecMaxReqPerTarget)
	}
	if rceExecMaxReqPerTarget-rceExecReserve < exploitMaxParams+exploitMaxParams*len(rceEngines) {
		t.Fatalf("anggaran konfirmasi %d < biaya sapuan %d — hit di ujung anggaran selalu gugur",
			rceExecMaxReqPerTarget-rceExecReserve, exploitMaxParams+exploitMaxParams*len(rceEngines))
	}
}

func TestRCEExecUnknownEngineRejected(t *testing.T) {
	srv := rceTestServer(t, rceTestJinja())
	_, err := RCEExec().Run(testCtx(), registry.Input{
		Params: map[string]any{
			"targets": []string{srv.URL + "/render?tpl=1"},
			"engines": "metasploit",
		},
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "tidak dikenal") {
		t.Fatalf("engine tak dikenal → %v, ingin error 'tidak dikenal'", err)
	}
}

func TestRCEExecEmptyTargetsRejected(t *testing.T) {
	_, err := RCEExec().Run(testCtx(), registry.Input{
		Params: map[string]any{},
	}, nopEmitter{})
	if err == nil {
		t.Fatal("targets kosong diterima, ingin error")
	}
}

func TestRCEExecNoParams(t *testing.T) {
	// URL tanpa query param dan tanpa `params` → skip jujur (bukan error).
	srv := rceTestServer(t, rceTestJinja())
	out, _, _ := exploitRun(t, RCEExec(), map[string]any{
		"targets": []string{srv.URL + "/render"},
	})
	if out.Summary.Counters["skipped_no_params"] != 1 {
		t.Fatalf("skipped_no_params = %d, ingin 1", out.Summary.Counters["skipped_no_params"])
	}
}

func TestRCEExecIPv6Target(t *testing.T) {
	l := startV6Server(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query().Get("tpl")
		if v == "" || v == "1" {
			fmt.Fprint(w, "ping ok")
			return
		}
		if out, ok := rceTestEval(v, rceTestJinja()); ok {
			fmt.Fprint(w, "Result: "+out)
			return
		}
		fmt.Fprint(w, "welcome")
	}))
	addr := l.Addr().String()
	port := addr[strings.LastIndex(addr, ":")+1:]
	out, _, _ := exploitRun(t, RCEExec(), map[string]any{
		"targets": []string{"http://[::1]:" + port + "/render?tpl=1"},
		"engines": "jinja2",
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (target IPv6 loopback)", out.Summary.Counters["confirmed"])
	}
}

func TestRCEExecSigLineByteSafe(t *testing.T) {
	// Body biner (byte non-UTF8): strings.ToLower bisa memperpanjang string
	// sehingga indeks melewati len(text) → panic. exploitIndexFold harus
	// aman byte-wise, case-insensitive.
	binary := "prefix \xff\xfe\xfd UID=33(WWW-DATA) suffix \xff\xfe"
	line, ok := exploitSigLine(binary, "uid=", 500)
	if !ok || !strings.Contains(line, "UID=33(WWW-DATA)") {
		t.Fatalf("sigLine = %q, %v; ingin baris dengan UID=33", line, ok)
	}
	if _, ok := exploitSigLine("\xff\xfe tanpa signature", "uid=", 500); ok {
		t.Error("signature absen tapi ok=true")
	}
	if got := exploitIndexFold("\xff\xfeAbCd\xff", "abcd"); got != 2 {
		t.Errorf("exploitIndexFold = %d, ingin 2 (fold per byte)", got)
	}
	if got := exploitIndexFold("nope", "abcd"); got != -1 {
		t.Errorf("exploitIndexFold absen = %d, ingin -1", got)
	}
}
