package tools

// Test command_inject (T2): fixture adalah "shell mini" di atas httptest —
// server rentan mengeksekusi segmen setelah separator dan mengembalikan
// output `echo`/`id`/`ver`; server refleksi mengembalikan nilai mentah
// (harus DITOLAK gerbang anti-refleksi); server bersih mengabaikan input.
//
// Yang dikunci: konfirmasi + output recon (unix dan windows), anti-FP
// (refleksi dan server bersih → nol temuan), determinisme 12 run, cap >=
// biaya pass penuh, mode os memfilter korpus, dan IPv6 loopback.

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

// cmdTestShellOutput menirukan eksekusi shell atas nilai param: ambil
// bagian setelah separator pertama (atau dalam $()/backtick), eksekusi
// segmen echo/id/ver, kembalikan output gabungan.
func cmdTestShellOutput(v string) string {
	var script string
	if i := strings.Index(v, "$("); i >= 0 {
		if j := strings.Index(v[i+2:], ")"); j >= 0 {
			script = v[i+2 : i+2+j]
		}
	} else if strings.Count(v, "`") >= 2 {
		parts := strings.SplitN(v, "`", 3)
		script = parts[1]
	} else {
		idx := -1
		for _, sep := range []string{"\n", "&&", "||", ";", "|", "&"} {
			if i := strings.Index(v, sep); i >= 0 && (idx == -1 || i < idx) {
				idx = i
			}
		}
		if idx < 0 {
			return ""
		}
		script = v[idx:]
	}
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

// cmdTestVulnServer: mengeksekusi input (rentan) — untuk param "cmd".
func cmdTestVulnServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/run", func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query().Get("cmd")
		if v == "" || v == "1" {
			fmt.Fprint(w, "ping ok")
			return
		}
		fmt.Fprint(w, "result: "+cmdTestShellOutput(v))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// cmdTestReflectServer: merefleksikan nilai mentah tanpa eksekusi —
// gerbang anti-refleksi harus menolaknya (nol temuan).
func cmdTestReflectServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/run", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "you sent: "+r.URL.Query().Get("cmd"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// cmdTestCleanServer: mengabaikan input sepenuhnya.
func cmdTestCleanServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/run", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "ping ok")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestCommandInjectConfirmsAndExtractsUnixOutput(t *testing.T) {
	srv := cmdTestVulnServer(t)
	out, dir, em := exploitRun(t, CommandInject(), map[string]any{
		"targets": []string{srv.URL + "/run?cmd=1"},
		"os":      "unix",
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (samples: %v)", out.Summary.Counters["confirmed"], out.Summary.Samples)
	}
	if out.Summary.Counters["cmd_output"] != 1 {
		t.Fatalf("cmd_output = %d, ingin 1 (samples: %v)", out.Summary.Counters["cmd_output"], out.Summary.Samples)
	}
	joined := strings.Join(out.Summary.Samples, " | ")
	if !strings.Contains(joined, "uid=33(www-data)") {
		t.Errorf("output id tidak terambil: %s", joined)
	}
	var states []string
	for _, r := range em.rows {
		states = append(states, r.State)
	}
	if strings.Join(states, ",") != "confirmed,cmd_output" {
		t.Errorf("row states = %v, ingin [confirmed cmd_output]", states)
	}
	for k, v := range out.Summary.Counters {
		if em.counter[k] != v {
			t.Errorf("counter %q: emitter=%d summary=%d (kontrak finalize)", k, em.counter[k], v)
		}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "command_inject.jsonl"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(raw), `"os":"unix"`) || !strings.Contains(string(raw), "uid=33") {
		t.Errorf("command_inject.jsonl tidak memuat output: %s", raw)
	}
	if len(out.Artifacts) != 1 || out.Artifacts[0].Name != "command_inject.jsonl" {
		t.Errorf("artifacts = %+v", out.Artifacts)
	}
}

func TestCommandInjectWindowsOutput(t *testing.T) {
	srv := cmdTestVulnServer(t)
	out, _, _ := exploitRun(t, CommandInject(), map[string]any{
		"targets": []string{srv.URL + "/run?cmd=1"},
		"os":      "windows",
	})
	if out.Summary.Counters["confirmed"] != 1 || out.Summary.Counters["cmd_output"] != 1 {
		t.Fatalf("windows: confirmed=%d cmd_output=%d, ingin 1/1 (samples: %v)",
			out.Summary.Counters["confirmed"], out.Summary.Counters["cmd_output"], out.Summary.Samples)
	}
	joined := strings.Join(out.Summary.Samples, " ")
	if !strings.Contains(joined, "Microsoft Windows") {
		t.Errorf("output ver tidak terambil: %s", joined)
	}
}

func TestCommandInjectReflectionRejected(t *testing.T) {
	// Server yang meng-echo nilai mentah TIDAK boleh dilaporkan: canary
	// muncul, tapi bentuk `echo <canary>` mentah ikut muncul → refleksi.
	srv := cmdTestReflectServer(t)
	out, _, em := exploitRun(t, CommandInject(), map[string]any{
		"targets": []string{srv.URL + "/run?cmd=1"},
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Errorf("server refleksi terkonfirmasi: %v", out.Summary.Samples)
	}
	if len(em.rows) != 0 {
		t.Errorf("rows pada server refleksi: %+v", em.rows)
	}
}

func TestCommandInjectCleanServerNoFindings(t *testing.T) {
	srv := cmdTestCleanServer(t)
	out, _, _ := exploitRun(t, CommandInject(), map[string]any{
		"targets": []string{srv.URL + "/run?cmd=1"},
	})
	if out.Summary.Counters["confirmed"] != 0 || out.Summary.Counters["cmd_output"] != 0 {
		t.Errorf("server bersih menghasilkan temuan: %v", out.Summary.Samples)
	}
}

func TestCommandInjectDeterministicAcrossRuns(t *testing.T) {
	srv := cmdTestVulnServer(t)
	targets := []string{srv.URL + "/run?cmd=1"}
	var first string
	for i := 0; i < 12; i++ {
		out, _, em := exploitRun(t, CommandInject(), map[string]any{"targets": targets, "os": "unix"})
		var states []string
		for _, r := range em.rows {
			states = append(states, r.State)
		}
		got := fmt.Sprintf("confirmed=%d output=%d states=%s",
			out.Summary.Counters["confirmed"], out.Summary.Counters["cmd_output"], strings.Join(states, ","))
		if i == 0 {
			first = got
			continue
		}
		if got != first {
			t.Fatalf("run %d tidak deterministik: %s vs %s", i, got, first)
		}
	}
	if first != "confirmed=1 output=1 states=confirmed,cmd_output" {
		t.Errorf("counter stabil tapi salah: %s", first)
	}
}

// TestCommandInjectCapCoversFullPass menjaga cap >= biaya pass penuh
// (auto: 8 param x 8 separator konfirmasi + 8 baseline + 2 ekstraksi).
func TestCommandInjectCapCoversFullPass(t *testing.T) {
	need := exploitMaxParams // baseline
	need += exploitMaxParams * len(cmdSepsFor("auto"))
	need += 2 // ekstraksi unix + windows
	if cmdInjectMaxReqPerTarget < need {
		t.Errorf("cap %d < biaya pass penuh %d — check terakhir bisa kelewatan",
			cmdInjectMaxReqPerTarget, need)
	}
}

func TestCommandInjectOSModeFiltersCorpus(t *testing.T) {
	auto := cmdSepsFor("auto")
	unix := cmdSepsFor("unix")
	win := cmdSepsFor("windows")
	// Semua separator bekerja di unix — mode unix = korpus penuh.
	if len(unix) != len(auto) {
		t.Errorf("mode unix: %d separator, ingin %d (semua separator bekerja di unix)", len(unix), len(auto))
	}
	// Windows subset ketat (bukan semua separator cmd.exe).
	if len(win) == 0 || len(win) >= len(auto) {
		t.Errorf("mode windows: %d separator, ingin subset auto (%d)", len(win), len(auto))
	}
	for _, s := range win {
		if !s.windows {
			t.Errorf("separator %q bukan windows tapi lolos filter", s.label)
		}
	}
}

func TestCommandInjectUnknownOSRejected(t *testing.T) {
	_, err := CommandInject().Run(testCtx(), registry.Input{
		Params:  map[string]any{"targets": "http://127.0.0.1/run?cmd=1", "os": "plan9"},
		Workdir: t.TempDir(),
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "tidak dikenal") {
		t.Errorf("err = %v, ingin penolakan os tak dikenal", err)
	}
}

func TestCommandInjectIPv6Target(t *testing.T) {
	l := startV6Server(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query().Get("cmd")
		if v == "" || v == "1" {
			fmt.Fprint(w, "ping ok")
			return
		}
		fmt.Fprint(w, "result: "+cmdTestShellOutput(v))
	}))
	addr := l.Addr().String()
	port := addr[strings.LastIndex(addr, ":")+1:]
	out, _, _ := exploitRun(t, CommandInject(), map[string]any{
		"targets": []string{"http://[::1]:" + port + "/run?cmd=1"},
		"os":      "unix",
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (target IPv6 loopback)", out.Summary.Counters["confirmed"])
	}
}
