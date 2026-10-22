package tools

// Test php_session_uaf: fixture adalah "PHP mini" di atas httptest yang
// MEM-PARSE multipart (menyimpan kunci progress per SID, seperti PHP
// menulis file sesi) dan MENGEKSEKUSI blok PHP dari kunci itu saat file
// sesi di-include — bukan meng-echo payload. Negatif kunci: LFI mati,
// server yang membocorkan SOURCE sesi, dan verifikasi canary kedua yang
// gagal.
//
// Yang dikunci: konfirmasi + verifikasi SID baru, indikator crash tidak
// pernah menjadi konfirmasi, determinisme 12 run, cap >= pass penuh,
// validasi input, fingerprint versi, dan IPv6.

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"agent1337/internal/registry"
)

// ---------------------------------------------------------------------------
// Fixture: PHP mini dengan session store + eksekutor payload tetap
// ---------------------------------------------------------------------------

type phpSessionTestConfig struct {
	lfiParam      string // param yang meng-include file sesi (default "page")
	lfiEnabled    bool
	version       string        // X-Powered-By
	crashOnUpload bool          // POST → 500 tanpa menyimpan kunci (indikator crash)
	firstExecOnly bool          // hanya eksekusi PERTAMA menghasilkan output
	rawSource     bool          // balas SOURCE sesi, bukan hasil eksekusi
	lfiDelay      time.Duration // jeda per GET (memperlambat sapuan)
	windows       bool          // output `ver`, bukan `id` (cabang Windows)
}

type phpSessionTestState struct {
	mu    sync.Mutex
	keys  map[string]string
	execs int
	seq   int
}

func (s *phpSessionTestState) setKey(sid, key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys[sid] = key
}

func (s *phpSessionTestState) getKey(sid string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, ok := s.keys[sid]
	return k, ok
}

func (s *phpSessionTestState) dropKey(sid string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.keys, sid)
}

func (s *phpSessionTestState) nextSID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	return fmt.Sprintf("srv%06d", s.seq)
}

func (s *phpSessionTestState) execCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.execs++
	return s.execs
}

// phpSessionTestExec meniru PHP yang meng-include file sesi: hanya blok
// `<?php ... ?>` dari kunci progress yang dieksekusi. Output = canary +
// hasil `id` (unix) atau `ver` (windows). Tidak pernah mengembalikan teks
// payload mentah.
func phpSessionTestExec(key string, windows bool) (string, bool) {
	i := strings.Index(key, "<?php")
	if i < 0 {
		return "", false
	}
	j := strings.Index(key[i:], "?>")
	if j < 0 {
		return "", false
	}
	code := key[i+len("<?php") : i+j]
	m := regexp.MustCompile(`echo '([^']+)'`).FindStringSubmatch(code)
	if m == nil {
		return "", false
	}
	if !strings.Contains(code, "system('id')") {
		return "", false
	}
	canary := m[1]
	if windows {
		return canary + "\r\nMicrosoft Windows [Version 10.0.19045.3803]\r\n" + canary, true
	}
	return canary + "uid=33(www-data) gid=33(www-data) groups=33(www-data)\n" + canary, true
}

// phpSessionTestSIDFromPath mengambil SID dari nilai param LFI.
func phpSessionTestSIDFromPath(v string) (string, bool) {
	i := strings.LastIndex(v, "sess_")
	if i < 0 {
		return "", false
	}
	sid := v[i+len("sess_"):]
	if sid == "" {
		return "", false
	}
	return sid, true
}

func phpSessionTestServer(t *testing.T, cfg phpSessionTestConfig) *httptest.Server {
	t.Helper()
	st := &phpSessionTestState{keys: map[string]string{}}
	srv := httptest.NewServer(phpSessionTestHandler(cfg, st))
	t.Cleanup(srv.Close)
	return srv
}

// ---------------------------------------------------------------------------
// Happy path & negatif
// ---------------------------------------------------------------------------

func TestPHPSessionConfirmed(t *testing.T) {
	srv := phpSessionTestServer(t, phpSessionTestConfig{lfiEnabled: true})
	out, dir, em := exploitRun(t, PHPSessionUAF(), map[string]any{
		"targets": srv.URL + "/index.php",
	})

	if out.Summary.Counters["confirmed"] != 1 || out.Summary.Counters["cmd_output"] != 1 {
		t.Fatalf("confirmed=%d cmd_output=%d, ingin 1/1 (samples: %v)",
			out.Summary.Counters["confirmed"], out.Summary.Counters["cmd_output"], out.Summary.Samples)
	}
	if out.Summary.Counters["fingerprint"] != 1 {
		t.Errorf("fingerprint = %d, ingin 1 (X-Powered-By PHP/8.4.4)", out.Summary.Counters["fingerprint"])
	}
	if out.Summary.Counters["uaf_crash_indicator"] != 0 {
		t.Errorf("uaf_crash_indicator = %d, ingin 0", out.Summary.Counters["uaf_crash_indicator"])
	}

	states := rowStates(em.rows)
	want := []string{"fingerprint", "confirmed", "cmd_output"}
	if len(states) != len(want) {
		t.Fatalf("states = %v, ingin %v", states, want)
	}
	for i := range want {
		if states[i] != want[i] {
			t.Fatalf("states = %v, ingin %v", states, want)
		}
	}
	if !strings.Contains(em.rows[1].Extra, `"param":"page"`) {
		t.Errorf("extra confirmed tidak memuat param: %s", em.rows[1].Extra)
	}
	if !strings.Contains(em.rows[2].Detail, "uid=") {
		t.Errorf("cmd_output tidak memuat output id: %s", em.rows[2].Detail)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "php_session_uaf.jsonl"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(raw), `"state":"confirmed"`) {
		t.Errorf("artifact tidak memuat konfirmasi: %s", raw)
	}
	if len(out.Artifacts) != 1 || out.Artifacts[0].Name != "php_session_uaf.jsonl" {
		t.Errorf("artifacts = %+v", out.Artifacts)
	}
}

func TestPHPSessionParamCorpusNotJustFirst(t *testing.T) {
	// Param LFI hanya `file` — tool harus menyapu korpus, bukan berhenti
	// di `page`.
	srv := phpSessionTestServer(t, phpSessionTestConfig{lfiParam: "file", lfiEnabled: true})
	out, _, em := exploitRun(t, PHPSessionUAF(), map[string]any{
		"targets": srv.URL + "/app.php",
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (samples: %v)", out.Summary.Counters["confirmed"], out.Summary.Samples)
	}
	if len(em.rows) < 2 || !strings.Contains(em.rows[1].Extra, `"param":"file"`) {
		t.Fatalf("rows = %+v, ingin konfirmasi pada param=file", em.rows)
	}
}

func TestPHPSessionUploadHeldOpenDuringSweep(t *testing.T) {
	// Sapuan lambat: param yang berfungsi adalah `load` (terakhir di
	// korpus), jadi hit baru muncul setelah 9 param × 7 path × 60 ms ≈
	// 3.8 dtk — jauh lebih lama dari jendela upload tetap (~2 dtk).
	// PHP menghapus progress entry begitu upload selesai, jadi konfirmasi
	// HANYA bisa terjadi bila penutup multipart ditahan selama sapuan
	// (phpSessionUpload `hold`).
	srv := phpSessionTestServer(t, phpSessionTestConfig{
		lfiParam:   "load",
		lfiEnabled: true,
		lfiDelay:   60 * time.Millisecond,
	})
	out, _, em := exploitRun(t, PHPSessionUAF(), map[string]any{
		"targets": srv.URL + "/index.php",
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 — upload tidak bertahan selama sapuan (rows: %+v)",
			out.Summary.Counters["confirmed"], em.rows)
	}
}

func TestPHPSessionWindowsVerOutput(t *testing.T) {
	// Target Windows: `id` tidak ada, `ver` yang menghasilkan signature.
	// Konfirmasi harus tetap terjadi dan extra mencatat command=ver.
	srv := phpSessionTestServer(t, phpSessionTestConfig{lfiEnabled: true, windows: true})
	out, _, em := exploitRun(t, PHPSessionUAF(), map[string]any{
		"targets": srv.URL + "/index.php",
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (samples: %v)", out.Summary.Counters["confirmed"], out.Summary.Samples)
	}
	var cmdRow *registry.Row
	for i := range em.rows {
		if em.rows[i].State == "cmd_output" {
			cmdRow = &em.rows[i]
		}
	}
	if cmdRow == nil {
		t.Fatalf("tidak ada row cmd_output: %+v", em.rows)
	}
	if !strings.Contains(cmdRow.Extra, `"command":"ver"`) {
		t.Errorf("extra = %s, ingin command=ver", cmdRow.Extra)
	}
	if !strings.Contains(strings.ToLower(cmdRow.Detail), "microsoft windows") {
		t.Errorf("detail tidak memuat output ver: %s", cmdRow.Detail)
	}
}

func TestPHPSessionCleanServerNoFindings(t *testing.T) {
	srv := phpSessionTestServer(t, phpSessionTestConfig{lfiEnabled: false})
	out, _, em := exploitRun(t, PHPSessionUAF(), map[string]any{
		"targets": srv.URL + "/index.php",
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Errorf("server bersih terkonfirmasi: %v", out.Summary.Samples)
	}
	if out.Summary.Counters["unverified_hits"] != 0 {
		t.Errorf("unverified_hits = %d, ingin 0", out.Summary.Counters["unverified_hits"])
	}
	// Hanya baris fingerprint; tidak ada confirmed/cmd_output.
	for _, r := range em.rows {
		if r.State == "confirmed" || r.State == "cmd_output" {
			t.Errorf("rows pada server bersih: %+v", em.rows)
			break
		}
	}
}

func TestPHPSessionSourceLeakRejected(t *testing.T) {
	// LFI mengembalikan SOURCE file sesi (memuat canary + `<?php`) —
	// bukan eksekusi. Tidak boleh dikonfirmasi.
	srv := phpSessionTestServer(t, phpSessionTestConfig{lfiEnabled: true, rawSource: true})
	out, _, em := exploitRun(t, PHPSessionUAF(), map[string]any{
		"targets": srv.URL + "/index.php",
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Fatalf("source bocor dianggap konfirmasi: %v", out.Summary.Samples)
	}
	for _, r := range em.rows {
		if r.State == "confirmed" || r.State == "cmd_output" {
			t.Errorf("rows pada source leak: %+v", em.rows)
		}
	}
}

func TestPHPSessionUnverifiedHitNotConfirmed(t *testing.T) {
	// Eksekusi hanya berhasil sekali (canary pertama); verifikasi pada
	// SID baru gagal → unverified_hits, bukan confirmed.
	srv := phpSessionTestServer(t, phpSessionTestConfig{lfiEnabled: true, firstExecOnly: true})
	out, dir, em := exploitRun(t, PHPSessionUAF(), map[string]any{
		"targets": srv.URL + "/index.php",
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Fatalf("hit tanpa verifikasi dianggap konfirmasi: %v", out.Summary.Samples)
	}
	if out.Summary.Counters["unverified_hits"] != 1 {
		t.Errorf("unverified_hits = %d, ingin 1", out.Summary.Counters["unverified_hits"])
	}
	for _, r := range em.rows {
		if r.State == "confirmed" {
			t.Errorf("rows pada hit tak terverifikasi: %+v", em.rows)
		}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "php_session_uaf.jsonl"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(raw), "gagal") {
		t.Errorf("artifact tidak mencatat verifikasi gagal: %s", raw)
	}
}

func TestPHPSessionCrashIndicatorNotConfirmation(t *testing.T) {
	srv := phpSessionTestServer(t, phpSessionTestConfig{lfiEnabled: true, crashOnUpload: true})
	out, _, em := exploitRun(t, PHPSessionUAF(), map[string]any{
		"targets": srv.URL + "/index.php",
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Fatalf("indikator crash dianggap konfirmasi: %v", out.Summary.Samples)
	}
	if out.Summary.Counters["uaf_crash_indicator"] != 1 {
		t.Fatalf("uaf_crash_indicator = %d, ingin 1", out.Summary.Counters["uaf_crash_indicator"])
	}
	var sawCrash bool
	for _, r := range em.rows {
		if r.State == "crash_indicator" {
			sawCrash = true
			if !strings.Contains(r.Detail, "BUKAN konfirmasi") {
				t.Errorf("detail crash tidak jujur: %s", r.Detail)
			}
		}
	}
	if !sawCrash {
		t.Errorf("rows tidak memuat crash_indicator: %+v", em.rows)
	}
}

func TestPHPSessionVersionOutsideRange(t *testing.T) {
	srv := phpSessionTestServer(t, phpSessionTestConfig{lfiEnabled: false, version: "8.4.27"})
	out, dir, _ := exploitRun(t, PHPSessionUAF(), map[string]any{
		"targets": srv.URL + "/index.php",
	})
	if out.Summary.Counters["fingerprint"] != 0 {
		t.Errorf("fingerprint = %d, ingin 0 (8.4.27 sudah fixed)", out.Summary.Counters["fingerprint"])
	}
	raw, err := os.ReadFile(filepath.Join(dir, "php_session_uaf.jsonl"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(raw), "di luar rentang") {
		t.Errorf("artifact tidak mencatat versi di luar rentang: %s", raw)
	}
}

// ---------------------------------------------------------------------------
// Invarian: determinisme, cap, input, IPv6
// ---------------------------------------------------------------------------

func TestPHPSessionDeterministicAcrossRuns(t *testing.T) {
	wantCounters := map[string]int64(nil)
	wantStates := []string(nil)
	for run := 0; run < 12; run++ {
		srv := phpSessionTestServer(t, phpSessionTestConfig{lfiEnabled: true})
		out, _, em := exploitRun(t, PHPSessionUAF(), map[string]any{
			"targets": srv.URL + "/index.php",
		})
		states := rowStates(em.rows)
		if run == 0 {
			wantCounters = map[string]int64{}
			for k, v := range out.Summary.Counters {
				wantCounters[k] = v
			}
			wantStates = states
			continue
		}
		for k, v := range wantCounters {
			if out.Summary.Counters[k] != v {
				t.Fatalf("run %d: counter %s = %d, ingin %d", run, k, out.Summary.Counters[k], v)
			}
		}
		if len(states) != len(wantStates) {
			t.Fatalf("run %d: states = %v, ingin %v", run, states, wantStates)
		}
		for i := range wantStates {
			if states[i] != wantStates[i] {
				t.Fatalf("run %d: states = %v, ingin %v", run, states, wantStates)
			}
		}
	}
}

func TestPHPSessionCapCoversFullPass(t *testing.T) {
	// baseline + upload + sapuan penuh + verifikasi (SID + upload + 3 LFI).
	full := 1 + 1 + len(phpSessionParams)*len(phpSessionPaths) + 1 + 1 + 3
	if full > phpSessionMaxReqPerTarget {
		t.Fatalf("pass penuh = %d request, cap %d", full, phpSessionMaxReqPerTarget)
	}
	if phpSessionMaxReqPerTarget-phpSessionReserve < len(phpSessionParams)*len(phpSessionPaths) {
		t.Fatalf("anggaran konfirmasi %d < sapuan penuh %d",
			phpSessionMaxReqPerTarget-phpSessionReserve, len(phpSessionParams)*len(phpSessionPaths))
	}
}

func TestPHPSessionMissingTargetRejected(t *testing.T) {
	_, err := PHPSessionUAF().Run(testCtx(), registry.Input{
		Params:  map[string]any{},
		Workdir: t.TempDir(),
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "targets kosong") {
		t.Errorf("err = %v, ingin penolakan target kosong", err)
	}
}

func TestPHPSessionIPv6Target(t *testing.T) {
	cfg := phpSessionTestConfig{lfiEnabled: true}
	st := &phpSessionTestState{keys: map[string]string{}}
	l := startV6Server(t, phpSessionTestHandler(cfg, st))
	addr := l.Addr().String() // "[::1]:port"
	out, _, _ := exploitRun(t, PHPSessionUAF(), map[string]any{
		"targets": "http://" + addr + "/index.php",
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (HTTP di [::1])", out.Summary.Counters["confirmed"])
	}
}

// phpSessionTestHandler memisahkan handler dari server supaya bisa dipakai
// listener IPv6 (startV6Server menerima http.Handler).
func phpSessionTestHandler(cfg phpSessionTestConfig, st *phpSessionTestState) http.Handler {
	if cfg.lfiParam == "" {
		cfg.lfiParam = "page"
	}
	if cfg.version == "" {
		cfg.version = "8.4.4"
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sid := ""
		if ck, err := r.Cookie("PHPSESSID"); err == nil {
			sid = ck.Value
		}
		if sid == "" {
			sid = st.nextSID()
			http.SetCookie(w, &http.Cookie{Name: "PHPSESSID", Value: sid, Path: "/"})
		}
		if r.Method == http.MethodPost {
			if cfg.crashOnUpload {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			// Baca part pertama (progress field) dan simpan kuncinya
			// SEGERA — PHP menulis progress entry sebelum FILE_DATA
			// selesai; itulah jendela include.
			if mr, err := r.MultipartReader(); err == nil {
				for {
					p, perr := mr.NextPart()
					if perr != nil {
						break
					}
					if p.FormName() == "PHP_SESSION_UPLOAD_PROGRESS" {
						v, _ := io.ReadAll(io.LimitReader(p, 4096))
						st.setKey(sid, string(v))
					}
					_, _ = io.Copy(io.Discard, p)
				}
			}
			// PHP membersihkan progress entry saat upload berakhir.
			st.dropKey(sid)
			fmt.Fprint(w, "ok")
			return
		}
		// GET: LFI include file sesi.
		if cfg.lfiDelay > 0 {
			time.Sleep(cfg.lfiDelay)
		}
		if cfg.lfiEnabled {
			if v := r.URL.Query().Get(cfg.lfiParam); v != "" {
				if sid2, ok := phpSessionTestSIDFromPath(v); ok {
					if key, ok := st.getKey(sid2); ok {
						if cfg.rawSource {
							fmt.Fprint(w, key) // source bocor, bukan eksekusi
							return
						}
						if out, ok := phpSessionTestExec(key, cfg.windows); ok {
							if cfg.firstExecOnly && st.execCount() > 1 {
								fmt.Fprint(w, "welcome")
								return
							}
							fmt.Fprint(w, out)
							return
						}
					}
				}
			}
		}
		w.Header().Set("X-Powered-By", "PHP/"+cfg.version)
		fmt.Fprint(w, "welcome")
	})
}

// ---------------------------------------------------------------------------
// Unit: fingerprint versi
// ---------------------------------------------------------------------------

func TestPHPVersionAffectedRanges(t *testing.T) {
	cases := []struct {
		version string
		want    bool
	}{
		{"5.4.0", true},
		{"7.4.33", true},
		{"8.1.31", true},
		{"8.2.34", true},
		{"8.2.35", false},
		{"8.3.35", true},
		{"8.3.36", false},
		{"8.4.26", true},
		{"8.4.27", false},
		{"8.5.11", true},
		{"8.5.12", false},
		{"8.6.0", false},
		{"4.4.9", false},
	}
	for _, c := range cases {
		v, ok := phpVersionFind("PHP/" + c.version)
		if !ok {
			t.Fatalf("versi %s tidak terparse", c.version)
		}
		if got := phpVersionAffected(v); got != c.want {
			t.Errorf("phpVersionAffected(%s) = %v, ingin %v", c.version, got, c.want)
		}
	}
	if _, ok := phpVersionFind("tidak ada versi di sini"); ok {
		t.Error("teks tanpa versi PHP terdeteksi sebagai versi")
	}
}

// rowStates mengambil urutan state baris untuk asersi.
func rowStates(rows []registry.Row) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.State)
	}
	return out
}
