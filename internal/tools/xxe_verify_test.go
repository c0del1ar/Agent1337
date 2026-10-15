package tools

// Test xxe_verify (T8): fixture adalah parser XML rentan mini yang
// BENAR-BENAR mengevaluasi entity eksternal (regex-driven) — bukan
// meng-echo dokumen. Negatif kunci: server yang meng-echo markup mentah,
// baseline yang sudah memuat konten file (dokumentasi), server bersih,
// dan check blind tanpa callback (skip jujur).
//
// Yang dikunci: konfirmasi in-band + verifikasi file kedua, error-based
// dengan token acak, OOB via listener tool sendiri (fixture mendial
// listener saat melihat external DTD), determinisme 12 run, cap >= pass
// penuh, validasi files, dan IPv6.

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"agent1337/internal/registry"
)

// xxeTestFileContent isi file well-known yang dikenali signature
// lfi_read (passwd/hostname/os-release/cmdline/hosts).
var xxeTestFileContent = map[string]string{
	"etc/passwd":        cveTestPasswd,
	"etc/hostname":      "agent1337-test-host\n",
	"etc/os-release":    "PRETTY_NAME=\"Debian GNU/Linux 12\"\nID=debian\nVERSION_ID=\"12\"\n",
	"proc/self/cmdline": "/usr/sbin/nginx\x00-g\x00daemon off;\n",
	"etc/hosts":         "127.0.0.1\tlocalhost\n::1\tlocalhost ip6-localhost\n",
	"windows/win.ini":   "[fonts]\r\n[extensions]\r\n",
	"boot.ini":          "[boot loader]\r\ntimeout=30\r\n",
}

// xxeTestEntityURI: ekstrak path relatif dari entity SYSTEM file:// —
// mesin regex yang meniru parser rentan mengevaluasi entity.
var xxeTestEntityRe = regexp.MustCompile(`(?s)<!ENTITY\s+\w+\s+SYSTEM\s+["']file:///([^"']+)["']`)

func xxeTestEntityURI(b string) (string, bool) {
	m := xxeTestEntityRe.FindStringSubmatch(b)
	if m == nil {
		return "", false
	}
	uri := strings.TrimPrefix(m[1], "c:/")
	return strings.TrimPrefix(uri, "/"), true
}

// xxeTestFileServer: parser rentan yang mengevaluasi entity SYSTEM
// file:///<rel> — respons = ISI FILE (nilai entity), file non-eksisten →
// pesan parser khas yang memuat path. Persis yang diharapkan signature
// lfi_read (konten mentah).
func xxeTestFileServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		b, _ := readAll(r)
		uri, ok := xxeTestEntityURI(b)
		if !ok {
			fmt.Fprint(w, "<ok>1</ok>")
			return
		}
		content, ok := xxeTestFileContent[uri]
		if !ok {
			content, ok = xxeTestFileContent[strings.ReplaceAll(uri, "/", `\`)]
		}
		if !ok {
			// Parser asli: file non-eksisten → pesan error yang memuat
			// path (token acak di dalamnya).
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprintf(w, "error: failed to load external entity \"file:///%s\" — No such file or directory", uri)
			return
		}
		fmt.Fprint(w, content)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// xxeTestOnlyPasswdServer: hanya /etc/passwd yang bisa dibaca — file
// kedua sefamily GAGAL dan error parser TIDAK memuat path (bukan
// signature) → verifikasi gugur, fase error juga tidak lolos
// (unverified, bukan confirmed).
func xxeTestOnlyPasswdServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		b, _ := readAll(r)
		uri, ok := xxeTestEntityURI(b)
		if !ok {
			fmt.Fprint(w, "<ok>1</ok>")
			return
		}
		if uri == "etc/passwd" {
			fmt.Fprint(w, cveTestPasswd)
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, "error: malformed xml")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// xxeTestOOBParamServer: mengevaluasi entity eksternal http:// (blind
// OOB) — saat melihat SYSTEM "http://addr/canary" ia MENDIAL addr dan
// mengirim byte permintaan HTTP yang memuat canary di path, menirukan
// parser yang resolve external DTD. Bentuk parameter-entity dan
// general-entity dua-duanya didial (seperti parser asli).
func xxeTestOOBParamServer(t *testing.T, paramOnly bool) *httptest.Server {
	t.Helper()
	httpRe := regexp.MustCompile(`SYSTEM\s+["']http://([^"'/]+)/([^"']+)["']`)
	dial := func(b string) {
		m := httpRe.FindStringSubmatch(b)
		if m == nil {
			return
		}
		conn, err := net.DialTimeout("tcp", m[1], time.Second)
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("GET /" + m[2] + " HTTP/1.1\r\nHost: " + m[1] + "\r\n\r\n"))
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		b, _ := readAll(r)
		if paramOnly {
			// Parser yang hanya mengevaluasi parameter-entity (% d;).
			if strings.Contains(b, "<!ENTITY % ") {
				dial(b)
			}
		} else {
			dial(b)
		}
		fmt.Fprint(w, "<ok>1</ok>")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// xxeTestEchoServer: meng-echo dokumen XML mentah — markup ter-refleksi
// → semua check harus ditolak.
func xxeTestEchoServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		b, _ := readAll(r)
		fmt.Fprint(w, "received: "+b)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// xxeTestDocServer: halaman yang sudah memuat root: (dokumentasi) —
// baseline gate harus men-skip passwd, bukan melaporkannya.
func xxeTestDocServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		b, _ := readAll(r)
		if strings.Contains(b, "file:///") {
			fmt.Fprint(w, "<docs>"+cveTestPasswd+"</docs>")
			return
		}
		fmt.Fprint(w, "<docs>example /etc/passwd: root:x:0:0:root:/root:/bin/bash</docs>")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// xxeTestCleanServer: endpoint XML jinak.
func xxeTestCleanServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<ok>1</ok>")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestXXEVerifyInBandFileRead(t *testing.T) {
	srv := xxeTestFileServer(t)
	out, dir, em := exploitRun(t, XXEVerify(), map[string]any{
		"targets": []string{srv.URL + "/"},
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (samples: %v)", out.Summary.Counters["confirmed"], out.Summary.Samples)
	}
	// File pemicu + verifikasi + pembacaan lanjutan (≤2): 2..4 baris.
	if n := out.Summary.Counters["file_read"]; n < 2 || n > 4 {
		t.Fatalf("file_read = %d, ingin 2..4", n)
	}
	joined := strings.Join(out.Summary.Samples, " | ")
	if !strings.Contains(joined, "passwd") {
		t.Errorf("samples tidak menyebut passwd: %v", out.Summary.Samples)
	}
	// Kontrak emitter ↔ summary.
	for k, v := range out.Summary.Counters {
		if em.counter[k] != v {
			t.Errorf("counter %s: emitter %d != summary %d", k, em.counter[k], v)
		}
	}
	// Urutan state: confirmed dulu, baru file_read (kontrak lfi_read).
	var states []string
	for _, r := range em.rows {
		states = append(states, r.State)
	}
	if len(states) == 0 || states[0] != "confirmed" {
		t.Fatalf("state = %v, ingin diawali confirmed", states)
	}
	// Artifact ada + memuat bukti.
	b, err := os.ReadFile(filepath.Join(dir, "xxe_verify.jsonl"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(b), "in_band") {
		t.Errorf("artifact tidak memuat teknik in_band: %s", b)
	}
}

func TestXXEVerifyErrorBased(t *testing.T) {
	// Parser yang hanya membalas pesan error (file selalu gagal dibaca)
	// — fase error-based harus mengonfirmasi dengan token acak.
	entityRe := regexp.MustCompile(`SYSTEM\s+["']file:///([^"']+)["']`)
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		b, _ := readAll(r)
		m := entityRe.FindStringSubmatch(b)
		if m == nil {
			fmt.Fprint(w, "<ok>1</ok>")
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprintf(w, "error: failed to load external entity \"file:///%s\" — No such file or directory", m[1])
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	out, _, _ := exploitRun(t, XXEVerify(), map[string]any{
		"targets": []string{srv.URL + "/"},
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (samples: %v)", out.Summary.Counters["confirmed"], out.Summary.Samples)
	}
	joined := strings.Join(out.Summary.Samples, " | ")
	if !strings.Contains(joined, "error_based") {
		t.Errorf("samples tidak menyebut error_based: %v", out.Summary.Samples)
	}
}

func TestXXEVerifyBlindOOB(t *testing.T) {
	srv := xxeTestOOBParamServer(t, false)
	// Listener tool sendiri, alamat loopback — fixture mendial balik.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	ln.Close()
	out, _, _ := exploitRun(t, XXEVerify(), map[string]any{
		"targets":  []string{srv.URL + "/"},
		"callback": addr,
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (samples: %v)", out.Summary.Counters["confirmed"], out.Summary.Samples)
	}
	joined := strings.Join(out.Summary.Samples, " | ")
	if !strings.Contains(joined, "oob") {
		t.Errorf("samples tidak menyebut oob: %v", out.Summary.Samples)
	}
}

func TestXXEVerifyOOBParamEntityOnly(t *testing.T) {
	// Parser yang HANYA mengevaluasi parameter-entity — bentuk pertama
	// (xxeOOBParam) harus mengonfirmasi; bentuk kedua tidak perlu.
	srv := xxeTestOOBParamServer(t, true)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	ln.Close()
	out, _, _ := exploitRun(t, XXEVerify(), map[string]any{
		"targets":  []string{srv.URL + "/"},
		"callback": addr,
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (samples: %v)", out.Summary.Counters["confirmed"], out.Summary.Samples)
	}
}

func TestXXEVerifyNoCallbackSkipsOOB(t *testing.T) {
	// Server rentan hanya blind (entity file:// tidak ada) + tanpa
	// callback → OOB di-skip jujur, nol konfirmasi.
	srv := xxeTestOOBParamServer(t, false)
	out, _, _ := exploitRun(t, XXEVerify(), map[string]any{
		"targets": []string{srv.URL + "/"},
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Fatalf("confirmed = %d, ingin 0 (tanpa callback)", out.Summary.Counters["confirmed"])
	}
	if out.Summary.Counters["oob_skipped"] != 1 {
		t.Fatalf("oob_skipped = %d, ingin 1", out.Summary.Counters["oob_skipped"])
	}
	joined := strings.Join(out.Summary.Notes, " | ")
	if !strings.Contains(joined, "callback tidak diberikan") {
		t.Errorf("notes tidak menyebut callback: %v", out.Summary.Notes)
	}
}

func TestXXEVerifyConnectOnlyNoConfirm(t *testing.T) {
	// Fixture yang hanya CONNECT ke listener tanpa memuat canary —
	// konfirmasi harus nol (canary adalah bukti, koneksi polos bukan).
	dialNoCanary := func(b string) {
		m := regexp.MustCompile(`SYSTEM\s+["']http://([^"'/]+)/`).FindStringSubmatch(b)
		if m == nil {
			return
		}
		conn, err := net.DialTimeout("tcp", m[1], time.Second)
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("GET / HTTP/1.0\r\n\r\n"))
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		b, _ := readAll(r)
		dialNoCanary(b)
		fmt.Fprint(w, "<ok>1</ok>")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	ln.Close()
	out, _, _ := exploitRun(t, XXEVerify(), map[string]any{
		"targets":  []string{srv.URL + "/"},
		"callback": addr,
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Fatalf("confirmed = %d, ingin 0 (connect-only tanpa canary)", out.Summary.Counters["confirmed"])
	}
}

func TestXXEVerifyBaselineGated(t *testing.T) {
	// Baseline memuat root: → file passwd di-skip jujur (baseline_gated),
	// bukan dilaporkan.
	srv := xxeTestDocServer(t)
	out, _, _ := exploitRun(t, XXEVerify(), map[string]any{
		"targets": []string{srv.URL + "/"},
		"files":   "passwd",
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Fatalf("confirmed = %d, ingin 0 (root: ada di baseline)", out.Summary.Counters["confirmed"])
	}
	if out.Summary.Counters["baseline_gated"] < 1 {
		t.Errorf("baseline_gated = %d, ingin >= 1", out.Summary.Counters["baseline_gated"])
	}
}

func TestXXEVerifyEchoRejected(t *testing.T) {
	srv := xxeTestEchoServer(t)
	out, _, _ := exploitRun(t, XXEVerify(), map[string]any{
		"targets": []string{srv.URL + "/"},
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Fatalf("confirmed = %d, ingin 0 (markup ter-echo)", out.Summary.Counters["confirmed"])
	}
}

func TestXXEVerifySecondFileRequired(t *testing.T) {
	// Hanya passwd yang terbaca; subset berisi passwd+hostname → file
	// kedua gagal → verifikasi gugur → nol konfirmasi (unverified).
	srv := xxeTestOnlyPasswdServer(t)
	out, _, _ := exploitRun(t, XXEVerify(), map[string]any{
		"targets": []string{srv.URL + "/"},
		"files":   "passwd,hostname",
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Fatalf("confirmed = %d, ingin 0 (verifikasi file kedua gagal)", out.Summary.Counters["confirmed"])
	}
	if out.Summary.Counters["unverified_hits"] < 1 {
		t.Errorf("unverified_hits = %d, ingin >= 1", out.Summary.Counters["unverified_hits"])
	}
}

func TestXXEVerifyCleanServerZero(t *testing.T) {
	srv := xxeTestCleanServer(t)
	out, _, _ := exploitRun(t, XXEVerify(), map[string]any{
		"targets": []string{srv.URL + "/"},
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Fatalf("confirmed = %d, ingin 0", out.Summary.Counters["confirmed"])
	}
	if out.Summary.Counters["errors"] != 0 {
		t.Fatalf("errors = %d, ingin 0", out.Summary.Counters["errors"])
	}
}

func TestXXEVerifyDeterministic(t *testing.T) {
	srv := xxeTestFileServer(t)
	var fingerprint string
	for i := 0; i < 12; i++ {
		out, _, em := exploitRun(t, XXEVerify(), map[string]any{
			"targets": []string{srv.URL + "/"},
		})
		var b strings.Builder
		for _, r := range em.rows {
			b.WriteString(r.State + "|" + r.Target + "\n")
		}
		keys := make([]string, 0, len(out.Summary.Counters))
		for k := range out.Summary.Counters {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			b.WriteString(fmt.Sprintf("%s=%d\n", k, out.Summary.Counters[k]))
		}
		if i == 0 {
			fingerprint = b.String()
			continue
		}
		if b.String() != fingerprint {
			t.Fatalf("run %d tidak deterministik:\n%s\nvs\n%s", i, b.String(), fingerprint)
		}
	}
}

func TestXXEVerifyCapCoversFullPass(t *testing.T) {
	// Batas atas pass penuh: baseline + 7 file + verifikasi + 2 lanjutan +
	// 2 error + 4 OOB (2 bentuk × attempt+verifikasi).
	full := 1 + len(lfiReadFiles) + 1 + xxeVerifyMaxExtraRead + 2 + 4
	if full > xxeVerifyMaxReqPerTarget {
		t.Fatalf("pass penuh %d > cap %d", full, xxeVerifyMaxReqPerTarget)
	}
	// Reserve harus menutup verifikasi + lanjutan + error + OOB.
	if xxeVerifyReserve < 1+xxeVerifyMaxExtraRead+2+4 {
		t.Fatalf("reserve %d < kebutuhan verifikasi + fase lanjutan", xxeVerifyReserve)
	}
}

func TestXXEVerifyUnknownFileRejected(t *testing.T) {
	srv := xxeTestCleanServer(t)
	_, err := XXEVerify().Run(testCtx(), registry.Input{
		Params: map[string]any{
			"targets": []string{srv.URL + "/"},
			"files":   "shadow",
		},
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "tidak dikenal") {
		t.Errorf("err = %v, ingin penolakan file tak dikenal", err)
	}
}

func TestXXEVerifyEmptyTargetsRejected(t *testing.T) {
	_, err := XXEVerify().Run(testCtx(), registry.Input{Params: map[string]any{}}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "targets kosong") {
		t.Errorf("err = %v, ingin penolakan targets kosong", err)
	}
}

func TestXXEVerifyBadCallbackRejected(t *testing.T) {
	srv := xxeTestCleanServer(t)
	_, err := XXEVerify().Run(testCtx(), registry.Input{
		Params: map[string]any{
			"targets":  []string{srv.URL + "/"},
			"callback": "0.0.0.0:8000",
		},
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "unspecified") {
		t.Errorf("err = %v, ingin penolakan 0.0.0.0", err)
	}
}

func TestXXEVerifyIPv6Target(t *testing.T) {
	l := startV6Server(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := readAll(r)
		uri, ok := xxeTestEntityURI(b)
		if !ok {
			fmt.Fprint(w, "<ok>1</ok>")
			return
		}
		content, ok := xxeTestFileContent[uri]
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprintf(w, "error: failed to load external entity \"file:///%s\"", uri)
			return
		}
		fmt.Fprint(w, content)
	}))
	addr := l.Addr().String()
	port := addr[strings.LastIndex(addr, ":")+1:]
	out, _, _ := exploitRun(t, XXEVerify(), map[string]any{
		"targets": []string{"http://[::1]:" + port + "/"},
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (target IPv6 loopback)", out.Summary.Counters["confirmed"])
	}
}
