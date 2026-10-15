package tools

// Test M-C: pentest & red team tools (PLAN/10 §2.1).
//
// SSH: server KEXINIT palsu (wire format sungguhan, satu koneksi).
// Web vuln probe: httptest server yang merefleksikan param / memicu
//   signature. Password audit & vuln fingerprint: logika murni.
// SMB/LDAP: integrasi penuh butuh server nyata — diuji di level
//   parse/validasi (lihat catatan di PLAN/10 §3d).

import (
	"crypto/md5"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

func mcRun(t *testing.T, tool *registry.Tool, params map[string]any) registry.Output {
	t.Helper()
	dir := t.TempDir()
	out, err := tool.Run(testCtx(), registry.Input{Params: params, Workdir: dir}, nopEmitter{})
	if err != nil {
		t.Fatalf("run %s: %v", tool.Name, err)
	}
	return out
}

// ---------------------------------------------------------------------------
// vuln_fingerprint
// ---------------------------------------------------------------------------

func TestVulnFingerprintMatches(t *testing.T) {
	out := mcRun(t, VulnFingerprint(), map[string]any{
		"banner": "OpenSSH_8.2p1 Ubuntu-4ubuntu0.5, OpenSSL 1.1.1f  31 Mar 2022",
	})
	// OpenSSH 8.2 < 9.6 → Terrapin (high) + user enum (medium) & >= 8.0 → 38408 (critical).
	if out.Summary.Counters["candidates"] < 2 {
		t.Errorf("candidates = %d, ingin >= 2", out.Summary.Counters["candidates"])
	}
	foundTerrapin := false
	for _, s := range out.Summary.Samples {
		if strings.Contains(s, "CVE-2023-48795") {
			foundTerrapin = true
		}
	}
	if !foundTerrapin {
		t.Errorf("Terrapin tidak terdeteksi: %v", out.Summary.Samples)
	}
}

func TestVulnFingerprintCleanVersion(t *testing.T) {
	out := mcRun(t, VulnFingerprint(), map[string]any{
		"banner": "OpenSSH_9.9p1 Ubuntu",
	})
	if out.Summary.Counters["candidates"] != 0 {
		t.Errorf("versi baru masih dilaporkan: %v", out.Summary.Samples)
	}
}

func TestVulnFingerprintRejectsEmpty(t *testing.T) {
	if _, err := VulnFingerprint().Run(testCtx(), registry.Input{
		Params: map[string]any{"banner": ""}, Workdir: t.TempDir(),
	}, nopEmitter{}); err == nil {
		t.Fatal("banner kosong harus ditolak")
	}
}

// ---------------------------------------------------------------------------
// ssh_audit — server KEXINIT palsu dengan wire format sungguhan
// ---------------------------------------------------------------------------

// startFakeSSH menjalankan server TCP yang berperilaku seperti SSH:
// version exchange lalu KEXINIT lengkap.
func startFakeSSH(t *testing.T, version string, kex, hostkeys, ciphers, macs string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		fmt.Fprintf(conn, "%s\r\n", version)
		// Baca versi client (sampai \n).
		buf := make([]byte, 1)
		for {
			if _, err := conn.Read(buf); err != nil || buf[0] == '\n' {
				break
			}
		}
		// Baca KEXINIT client (unencrypted packet) — dibaca & dibuang:
		// kita tidak mengevaluasi tawaran client, hanya membalas.
		lenBuf := make([]byte, 4)
		if _, err := ioReadFullSSH(conn, lenBuf); err != nil {
			return
		}
		pktLen := binary.BigEndian.Uint32(lenBuf)
		pkt := make([]byte, pktLen)
		if _, err := ioReadFullSSH(conn, pkt); err != nil {
			return
		}

		// Bangun KEXINIT server: payload = 20 | cookie16 | 10 namelist |
		// first_kex(1) | reserved(4).
		nl := func(s string) []byte {
			b := make([]byte, 4)
			binary.BigEndian.PutUint32(b, uint32(len(s)))
			return append(b, []byte(s)...)
		}
		payload := []byte{20}
		payload = append(payload, make([]byte, 16)...)
		payload = append(payload, nl(kex)...)
		payload = append(payload, nl(hostkeys)...)
		payload = append(payload, nl(ciphers)...)
		payload = append(payload, nl(ciphers)...)
		payload = append(payload, nl(macs)...)
		payload = append(payload, nl(macs)...)
		payload = append(payload, nl("none")...)
		payload = append(payload, nl("none")...)
		payload = append(payload, nl("")...)
		payload = append(payload, nl("")...)
		payload = append(payload, 0, 0, 0, 0, 0)

		padLen := (8 - (len(payload)+5)%8) % 8
		if padLen < 4 {
			padLen += 8
		}
		packet := make([]byte, 4)
		binary.BigEndian.PutUint32(packet, uint32(1+len(payload)+padLen))
		packet = append(packet, byte(padLen))
		packet = append(packet, payload...)
		packet = append(packet, make([]byte, padLen)...)
		conn.Write(packet)
		// Tidak melanjutkan handshake — client kita berhenti di sini.
	}()
	return ln.Addr().String()
}

func TestSSHAuditParsesKexInit(t *testing.T) {
	addr := startFakeSSH(t, "SSH-2.0-OpenSSH_8.2p1",
		"curve25519-sha256,diffie-hellman-group14-sha1", // strong + weak
		"ssh-ed25519,ssh-rsa",                           // strong + weak
		"chacha20-poly1305@openssh.com,3des-cbc",        // strong + deprecated
		"hmac-sha2-256-etm@openssh.com,hmac-sha1",       // strong + weak
	)
	host, portStr, _ := net.SplitHostPort(addr)
	port, _ := strconv.Atoi(portStr)

	out := mcRun(t, SSHAudit(), map[string]any{
		"targets": []string{host}, "port": int64(port), "timeout_ms": int64(3000),
	})
	// weak: group14-sha1, ssh-rsa, 3des-cbc, hmac-sha1 = 4.
	if out.Summary.Counters["weak_algorithms_total"] != 4 {
		t.Errorf("weak_algorithms_total = %d, ingin 4 (samples: %v)", out.Summary.Counters["weak_algorithms_total"], out.Summary.Samples)
	}
}

func TestSSHAuditConnectionRefused(t *testing.T) {
	// Port yang pasti ditutup: ambil listener lalu tutup.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	dir := t.TempDir()
	out, err := SSHAudit().Run(testCtx(), registry.Input{
		Params:  map[string]any{"targets": []string{"127.0.0.1"}, "port": int64(port), "timeout_ms": int64(1000)},
		Workdir: dir,
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if out.Summary.Counters["weak_algorithms_total"] != 0 {
		t.Error("host mati tidak boleh menghasilkan temuan")
	}
}

// ---------------------------------------------------------------------------
// web_vuln_probe
// ---------------------------------------------------------------------------

// testSSTIRe mensimulasikan template engine di server uji: mencari ekspresi
// "A*B" dan menggantinya dengan hasil kali (lihat TestWebVulnProbeSSTI*).
var testSSTIRe = regexp.MustCompile(`(\d+)\s*\*\s*(\d+)`)

func TestWebVulnProbeDetectsReflectionAndSQLError(t *testing.T) {
	mux := http.NewServeMux()
	// Refleksi mentah: server echo param id tanpa escape (probe memakai
	// param pertama dari query string target — di sini "id").
	mux.HandleFunc("/ref", func(w http.ResponseWriter, r *http.Request) {
		// Respons HTML: refleksi hanya kandidat XSS di konteks HTML
		// (gerbang content-type di checkReflection).
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, "search: %s", r.URL.Query().Get("id"))
	})
	// SQL error: server "menyimpan" error DB bila param id diakhiri kutip.
	mux.HandleFunc("/item", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		// Tool mengirim kutip di DEPAN (payload: "'"+canary).
		if strings.HasPrefix(id, "'") {
			fmt.Fprint(w, "Warning: mysql_query(): You have an error in your SQL syntax near")
			return
		}
		fmt.Fprint(w, "item ok")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	out := mcRun(t, WebVulnProbe(), map[string]any{
		"targets": []string{srv.URL + "/ref?id=1", srv.URL + "/item?id=1"},
	})
	if out.Summary.Counters["candidates_xss"] != 1 {
		t.Errorf("candidates_xss = %d, ingin 1 (samples: %v)", out.Summary.Counters["candidates_xss"], out.Summary.Samples)
	}
	if out.Summary.Counters["candidates_sqli"] != 1 {
		t.Errorf("candidates_sqli = %d, ingin 1", out.Summary.Counters["candidates_sqli"])
	}
}

func TestWebVulnProbeEscapedReflectionNotReported(t *testing.T) {
	mux := http.NewServeMux()
	// Server meng-escape: <b> jadi &lt;b&gt; → bukan kandidat.
	mux.HandleFunc("/safe", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		v := r.URL.Query().Get("q")
		v = strings.ReplaceAll(v, "<", "&lt;")
		v = strings.ReplaceAll(v, ">", "&gt;")
		fmt.Fprintf(w, "search: %s", v)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	out := mcRun(t, WebVulnProbe(), map[string]any{
		"targets": []string{srv.URL + "/safe?q=x"}, "checks": "xss",
	})
	if out.Summary.Counters["candidates_xss"] != 0 {
		t.Errorf("refleksi ter-escape dilaporkan sebagai kandidat: %v", out.Summary.Samples)
	}
}

func TestWebVulnProbeUnknownCheckRejected(t *testing.T) {
	_, err := WebVulnProbe().Run(testCtx(), registry.Input{
		Params:  map[string]any{"targets": "http://127.0.0.1/", "checks": "rce"},
		Workdir: t.TempDir(),
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "tidak dikenal") {
		t.Errorf("err = %v, ingin penolakan check tak dikenal", err)
	}
}

// ---------------------------------------------------------------------------
// Determinisme web_vuln_probe (P0 hardening)
//
// Dulu `for name := range enabled` mengiterasi map Go, yang urutannya
// diacak. Cap keras 8 request/target lebih kecil dari biaya satu pass penuh
// kelima check (13), jadi check yang kebagian urutan akhir kadang tidak
// jalan sama sekali — kandidat sqli/xss hilang-timbul pada scan yang
// identik. Empat test di bawah mengunci invariannya.

// TestWebVulnProbeCapCoversFullPass: cap per target harus >= biaya satu pass
// penuh (kasus terburuk tanpa hit), kalau tidak check terakhir bisa kelewatan
// oleh cap. Aritmetika ini harus sinkron dengan komentar webVulnMaxReqPerTarget.
func TestWebVulnProbeCapCoversFullPass(t *testing.T) {
	need := 0
	for _, name := range webVulnCheckOrder {
		switch name {
		case "sqli":
			need += len(sqliPayloads)
		case "xss":
			need += len(xssPayloads)
		case "header":
			need += len(headerPayloads)
		case "lfi":
			need += len(lfiPayloads)
		case "redirect":
			need += len(redirectParams) + len(redirectPathPayloads)
		case "ssrf":
			need += len(ssrfParams) * len(ssrfPayloads)
		case "ssti":
			need += len(sstiTemplates)
		case "cors":
			need += 2 // canary origin + "null"
		default:
			need++
		}
	}
	// +1 per check sqli/lfi/ssrf: verifikasi baseline saat kandidat ditemukan
	// (satu-satunya jalur yang bisa melampaui biaya korpus — dan karena hit
	// menghentikan sisa korpus check itu, ruangnya selalu tersedia).
	need += 3
	if webVulnMaxReqPerTarget < need {
		t.Errorf("cap %d < biaya pass penuh %d — check terakhir bisa kelewatan",
			webVulnMaxReqPerTarget, need)
	}
}

// TestWebVulnProbeOrderCoversEveryCheck: setiap check yang bisa diaktifkan
// harus punya entri di webVulnCheckOrder, kalau tidak check itu tidak pernah
// dieksekusi. Ini menjaga urutan tetap sinkron dengan peta `enabled`.
func TestWebVulnProbeOrderCoversEveryCheck(t *testing.T) {
	wanted := []string{"sqli", "xss", "redirect", "header", "lfi", "ssrf", "ssti", "cors"}
	if len(webVulnCheckOrder) != len(wanted) {
		t.Fatalf("webVulnCheckOrder = %v, ingin %d check", webVulnCheckOrder, len(wanted))
	}
	for _, name := range wanted {
		found := false
		for _, got := range webVulnCheckOrder {
			if got == name {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("check %q tidak ada di webVulnCheckOrder — tidak akan pernah jalan", name)
		}
	}
}

// TestWebVulnProbeDeterministicAcrossRuns: scan yang sama berulang kali
// harus memberi counter yang sama persis. Inilah yang dulu gagal 2-in-7.
func TestWebVulnProbeDeterministicAcrossRuns(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/ref", func(w http.ResponseWriter, r *http.Request) {
		// Respons HTML: refleksi hanya kandidat XSS di konteks HTML
		// (gerbang content-type di checkReflection).
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, "search: %s", r.URL.Query().Get("id"))
	})
	mux.HandleFunc("/item", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Query().Get("id"), "'") {
			fmt.Fprint(w, "Warning: mysql_query(): You have an error in your SQL syntax near")
			return
		}
		fmt.Fprint(w, "item ok")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	targets := []string{srv.URL + "/ref?id=1", srv.URL + "/item?id=1"}
	var first string
	for i := 0; i < 12; i++ {
		out := mcRun(t, WebVulnProbe(), map[string]any{"targets": targets, "checks": "sqli,xss"})
		got := fmt.Sprintf("sqli=%d xss=%d total=%d",
			out.Summary.Counters["candidates_sqli"],
			out.Summary.Counters["candidates_xss"],
			out.Summary.Counters["candidates_total"])
		if i == 0 {
			first = got
			continue
		}
		if got != first {
			t.Fatalf("run %d tidak deterministik: %s, run 0 = %s", i, got, first)
		}
	}
	if first != "sqli=1 xss=1 total=2" {
		t.Errorf("counter stabil tapi salah: %s, ingin sqli=1 xss=1 total=2", first)
	}
}

// TestWebVulnProbeAllChecksDetected: target yang rentan ke kedelapan check
// harus menghasilkan delapan kandidat dalam satu pass — bukti cap cukup
// untuk semua. Server menirukan tiap perilaku rentan sekaligus.
func TestWebVulnProbeAllChecksDetected(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		q := r.URL.Query()
		// CORS: pantulkan Origin spesifik (bukan "*").
		if o := r.Header.Get("Origin"); o != "" {
			w.Header().Set("Access-Control-Allow-Origin", o)
		}
		// SSRF-lite: param url-ish diisi tujuan internal → Location internal.
		// Dicek SEBELUM cabang redirect karena "url" ada di kedua korpus.
		for _, p := range ssrfParams {
			if v := q.Get(p); ssrfLocationHit(v) {
				w.Header().Set("Location", v)
				w.WriteHeader(http.StatusFound)
				return
			}
		}
		// Param redirect hanya muncul kalau checkOpenRedirect menyuntikkannya;
		// target sendiri tidak memakainya, jadi request lain tidak ikut 302.
		for _, p := range redirectParams {
			if v := q.Get(p); v != "" {
				w.Header().Set("Location", v)
				w.WriteHeader(http.StatusFound)
				return
			}
		}
		w.Header().Set("X-Agent1337-Injected", "1")
		// SSTI: server "mengevaluasi" ekspresi aritmetika (meniru template
		// engine) — hasil menggantikan ekspresi mentah di respons.
		// XSS: echo nilai param apa adanya (refleksi mentah).
		id := q.Get("id")
		body := id
		body = testSSTIRe.ReplaceAllStringFunc(body, func(m string) string {
			parts := testSSTIRe.FindStringSubmatch(m)
			a, _ := strconv.Atoi(parts[1])
			b, _ := strconv.Atoi(parts[2])
			return strconv.Itoa(a * b)
		})
		// Signature SQL/LFI HANYA muncul saat pemicunya disisipkan — target
		// yang tidak rentan tidak boleh membocorkannya di baseline, kalau
		// tidak verifikasi baseline (v1.2.0) membatalkan kandidat.
		prefix := ""
		if strings.HasPrefix(id, "'") || strings.HasSuffix(id, "\\") {
			prefix += "sql syntax error "
		}
		if strings.Contains(id, "..") {
			prefix += "root:x:0:0:root:/root:/bin/bash "
		}
		fmt.Fprintf(w, "%s%s", prefix, body)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	out := mcRun(t, WebVulnProbe(), map[string]any{
		"targets": []string{srv.URL + "/x?id=1"},
	})
	for _, check := range []string{"sqli", "xss", "redirect", "header", "lfi", "ssrf", "ssti", "cors"} {
		key := "candidates_" + check
		if out.Summary.Counters[key] != 1 {
			t.Errorf("%s = %d, ingin 1 (samples: %v)", key, out.Summary.Counters[key], out.Summary.Samples)
		}
	}
	if out.Summary.Counters["candidates_total"] != 8 {
		t.Errorf("candidates_total = %d, ingin 8", out.Summary.Counters["candidates_total"])
	}
}

// TestWebVulnProbeSSRFInternalLocation: server yang "mem-proxy" param url ke
// Location internal → kandidat ssrf. Detection-only: tool hanya melihat
// Location, tidak mem-fetch 127.0.0.1.
func TestWebVulnProbeSSRFInternalLocation(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/fetch", func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query().Get("url")
		if strings.HasPrefix(v, "http://") {
			w.Header().Set("Location", v)
			w.WriteHeader(http.StatusFound)
			return
		}
		fmt.Fprint(w, "ok")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	out := mcRun(t, WebVulnProbe(), map[string]any{
		"targets": []string{srv.URL + "/fetch?url=x"}, "checks": "ssrf",
	})
	if out.Summary.Counters["candidates_ssrf"] != 1 {
		t.Errorf("candidates_ssrf = %d, ingin 1 (samples: %v)", out.Summary.Counters["candidates_ssrf"], out.Summary.Samples)
	}
}

// TestWebVulnProbeSSRFExternalLocationNotReported: redirect ke domain
// EKSTERNAL bukan SSRF — Location eksternal tidak boleh dilaporkan.
func TestWebVulnProbeSSRFExternalLocationNotReported(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/fetch", func(w http.ResponseWriter, r *http.Request) {
		// Server redirect ke domain publik: open redirect, bukan SSRF.
		w.Header().Set("Location", "https://example.com/")
		w.WriteHeader(http.StatusFound)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	out := mcRun(t, WebVulnProbe(), map[string]any{
		"targets": []string{srv.URL + "/fetch?url=x"}, "checks": "ssrf",
	})
	if out.Summary.Counters["candidates_ssrf"] != 0 {
		t.Errorf("redirect eksternal dilaporkan ssrf: %v", out.Summary.Samples)
	}
}

// TestSSRFLocationHit: evaluasi Location harus persis-host, bukan substring.
func TestSSRFLocationHit(t *testing.T) {
	cases := []struct {
		loc  string
		want bool
	}{
		{"http://127.0.0.1/", true},
		{"http://127.0.0.1:8080/x", true},
		{"http://[::1]/", true},
		{"http://localhost/", true},
		{"http://LOCALHOST:81/", true},
		{"http://169.254.169.254/latest/meta-data/", true},
		{"http://127.0.0.1.evil.com/", false}, // substring palsu
		{"http://localhost.evil.com/", false}, // substring palsu
		{"https://example.com/", false},
		{"", false},
		{"//127.0.0.1/x", true}, // scheme-relative ke loopback
		// v1.2.0: bentuk long-IP/short-form/metadata yang melewati filter naif.
		{"http://2130706433/", true},                         // desimal 32-bit → 127.0.0.1
		{"http://127.1/", true},                              // short-form inet_aton
		{"http://127.0.0.2/", true},                          // seluruh 127.0.0.0/8
		{"http://0.0.0.0/", true},                            // unspecified → localhost
		{"http://metadata.google.internal/", true},           // metadata GCP
		{"http://100.100.100.200/", true},                    // metadata Alibaba
		{"http://167772161/", false},                         // 10.0.0.1 — privat, bukan loopback/metadata
		{"http://4294967296/", false},                        // overflow uint32
		{"http://metadata.google.internal.evil.com/", false}, // sufiks palsu
	}
	for _, tc := range cases {
		if got := ssrfLocationHit(tc.loc); got != tc.want {
			t.Errorf("ssrfLocationHit(%q) = %v, ingin %v", tc.loc, got, tc.want)
		}
	}
}

// TestRedirectHitsCanary: open redirect hanya bila Location ABSOLUT/
// protocol-relative ke host yang memuat canary — Location relatif bukan
// open redirect (browser tetap di host yang sama).
func TestRedirectHitsCanary(t *testing.T) {
	const c = "zzcanaryzz"
	cases := []struct {
		loc  string
		want bool
	}{
		{"https://" + c + ".example.invalid/", true},
		{"//" + c + ".example.invalid/", true},
		{"/" + c + ".example.invalid/", false},                // relatif: host tidak berubah
		{"https://example.com/?u=" + c, false},                // canary hanya di query host eksternal
		{"https://" + c + ".example.invalid.evil.com/", true}, // input mengendalikan host
		{"", false},
	}
	for _, tc := range cases {
		h := http.Header{}
		if tc.loc != "" {
			h.Set("Location", tc.loc)
		}
		if got := redirectHitsCanary(302, h, c); got != tc.want {
			t.Errorf("redirectHitsCanary(%q) = %v, ingin %v", tc.loc, got, tc.want)
		}
	}
	if redirectHitsCanary(200, http.Header{"Location": []string{"https://" + c + ".example.invalid/"}}, c) {
		t.Error("status 200 tidak boleh dianggap redirect")
	}
}

// TestHTMLResponseGate: refleksi hanya kandidat XSS bila respons diparse
// browser sebagai HTML.
func TestHTMLResponseGate(t *testing.T) {
	cases := []struct {
		ct   string
		want bool
	}{
		{"", true}, // tanpa Content-Type: browser men-sniff
		{"text/html", true},
		{"text/html; charset=utf-8", true},
		{"TEXT/HTML; charset=UTF-8", true},
		{"application/xhtml+xml", true},
		{"text/plain", false},
		{"application/json", false},
		{"image/png", false},
	}
	for _, tc := range cases {
		h := http.Header{}
		if tc.ct != "" {
			h.Set("Content-Type", tc.ct)
		}
		if got := htmlResponse(h); got != tc.want {
			t.Errorf("htmlResponse(%q) = %v, ingin %v", tc.ct, got, tc.want)
		}
	}
}

// TestPickParamDeterministic: pemilihan param ber-hint harus deterministik
// dan jatuh ke param pertama (leksikografis) bila tidak ada hint cocok.
func TestPickParamDeterministic(t *testing.T) {
	for i := 0; i < 20; i++ {
		if got := pickParam("http://h/p?zeta=1&file=2&alpha=3", lfiParamHints); got != "file" {
			t.Fatalf("run %d: pickParam = %q, ingin \"file\" (hint)", i, got)
		}
		if got := pickParam("http://h/p?zeta=1&alpha=2", lfiParamHints); got != "alpha" {
			t.Fatalf("run %d: pickParam = %q, ingin \"alpha\" (fallback)", i, got)
		}
	}
	if got := pickParam("http://h/p", lfiParamHints); got != "" {
		t.Errorf("pickParam tanpa query = %q, ingin \"\"", got)
	}
	if got := pickParam("://bad", lfiParamHints); got != "" {
		t.Errorf("pickParam URL tak-parse-able = %q, ingin \"\"", got)
	}
}

// TestWebVulnProbeSQLiSecondPayload: server yang hanya tersedak pada kutip
// GANDA (” ) — payload pertama lolos, korpus kedua menangkap.
func TestWebVulnProbeSQLiSecondPayload(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/item", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		// Simulasi filter naif: kutip tunggal tunggal di-escape, '' lolos.
		if strings.HasPrefix(id, "''") {
			fmt.Fprint(w, "Warning: mysql_query(): You have an error in your SQL syntax near")
			return
		}
		fmt.Fprint(w, "item ok")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	out := mcRun(t, WebVulnProbe(), map[string]any{
		"targets": []string{srv.URL + "/item?id=1"}, "checks": "sqli",
	})
	if out.Summary.Counters["candidates_sqli"] != 1 {
		t.Errorf("candidates_sqli = %d, ingin 1 (samples: %v)", out.Summary.Counters["candidates_sqli"], out.Summary.Samples)
	}
}

// TestWebVulnProbeLFIDoubleEncoded: server yang hanya mau payload
// double-encoded — membuktikan korpus traversal diperluas benar.
func TestWebVulnProbeLFIDoubleEncoded(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/read", func(w http.ResponseWriter, r *http.Request) {
		f := r.URL.Query().Get("file")
		// Hanya double-encoded yang "lolos" (server men-decode sekali di depan).
		if strings.Contains(f, "..%252f") {
			fmt.Fprint(w, "root:x:0:0:root:/root:/bin/bash")
			return
		}
		fmt.Fprint(w, "not found")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	out := mcRun(t, WebVulnProbe(), map[string]any{
		"targets": []string{srv.URL + "/read?file=x"}, "checks": "lfi",
	})
	if out.Summary.Counters["candidates_lfi"] != 1 {
		t.Errorf("candidates_lfi = %d, ingin 1 (samples: %v)", out.Summary.Counters["candidates_lfi"], out.Summary.Samples)
	}
}

// TestWebVulnProbeFirstQueryParamDeterministic: target ber-param ganda harus
// memilih param yang SAMA tiap run (dulu: iterasi map Go = acak).
func TestWebVulnProbeFirstQueryParamDeterministic(t *testing.T) {
	first := ""
	for i := 0; i < 20; i++ {
		got := firstQueryParam("http://h/p?zeta=1&alpha=2&mid=3")
		if i == 0 {
			first = got
			continue
		}
		if got != first {
			t.Fatalf("run %d: %q != %q — firstQueryParam tidak deterministik", i, got, first)
		}
	}
	if first != "alpha" {
		t.Errorf("firstQueryParam = %q, ingin \"alpha\" (leksikografis)", first)
	}
}

// TestWebVulnProbeHeaderLFOnly: server yang hanya meneruskan LF telanjang
// (CRLF di-strip) — korpus kedua menangkap.
func TestWebVulnProbeHeaderLFOnly(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/h", func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query().Get("id")
		// Simulasi: CRLF dibersihkan, LF telanjang lolos.
		if strings.Contains(v, "\r\n") {
			fmt.Fprint(w, "clean")
			return
		}
		if strings.Contains(v, "\nX-Agent1337-Injected: 1") {
			w.Header().Set("X-Agent1337-Injected", "1")
		}
		fmt.Fprint(w, "ok")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	out := mcRun(t, WebVulnProbe(), map[string]any{
		"targets": []string{srv.URL + "/h?id=1"}, "checks": "header",
	})
	if out.Summary.Counters["candidates_header"] != 1 {
		t.Errorf("candidates_header = %d, ingin 1 (samples: %v)", out.Summary.Counters["candidates_header"], out.Summary.Samples)
	}
}

// TestWebVulnProbeCountersViaEmitter: counter WAJIB dilaporkan lewat
// ev.Counter — taskmgr.finalize menimpa Summary.Counters dengan snapshot
// emitter, jadi Summary saja = counter hilang di produksi.
func TestWebVulnProbeCountersViaEmitter(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/ref", func(w http.ResponseWriter, r *http.Request) {
		// Respons HTML: refleksi hanya kandidat XSS di konteks HTML
		// (gerbang content-type di checkReflection).
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, "search: %s", r.URL.Query().Get("id"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	em := &collectEmitter{}
	_, err := WebVulnProbe().Run(testCtx(), registry.Input{
		Params:  map[string]any{"targets": []string{srv.URL + "/ref?id=1"}, "checks": "xss"},
		Workdir: t.TempDir(),
	}, em)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if em.counter["candidates_xss"] != 1 || em.counter["candidates_total"] != 1 {
		t.Errorf("counter emitter = %v, ingin candidates_xss=1 candidates_total=1", em.counter)
	}
}

// ---------------------------------------------------------------------------
// web_vuln_probe v1.2.0 — SSTI/CORS, baseline anti-FP, gerbang content-type,
// hint param, redirect path-variant
// ---------------------------------------------------------------------------

// TestWebVulnProbeSSTIDetected: server "mengevaluasi" ekspresi aritmetika
// (hasil menggantikan ekspresi mentah) → kandidat ssti.
func TestWebVulnProbeSSTIDetected(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/render", func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query().Get("q")
		v = testSSTIRe.ReplaceAllStringFunc(v, func(m string) string {
			parts := testSSTIRe.FindStringSubmatch(m)
			a, _ := strconv.Atoi(parts[1])
			b, _ := strconv.Atoi(parts[2])
			return strconv.Itoa(a * b)
		})
		fmt.Fprint(w, "hello "+v)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	out := mcRun(t, WebVulnProbe(), map[string]any{
		"targets": []string{srv.URL + "/render?q=x"}, "checks": "ssti",
	})
	if out.Summary.Counters["candidates_ssti"] != 1 {
		t.Errorf("candidates_ssti = %d, ingin 1 (samples: %v)", out.Summary.Counters["candidates_ssti"], out.Summary.Samples)
	}
}

// TestWebVulnProbeSSTIReflectionNotReported: server yang hanya
// merefleksikan input mentah memuat ekspresi (bukan hasil) → bukan kandidat.
func TestWebVulnProbeSSTIReflectionNotReported(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "search: %s", r.URL.Query().Get("q"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	out := mcRun(t, WebVulnProbe(), map[string]any{
		"targets": []string{srv.URL + "/echo?q=x"}, "checks": "ssti",
	})
	if out.Summary.Counters["candidates_ssti"] != 0 {
		t.Errorf("refleksi ekspresi dilaporkan ssti: %v", out.Summary.Samples)
	}
}

// TestWebVulnProbeCORSMisconfigDetected: ACAO memantulkan Origin spesifik
// (dengan credentials) → kandidat cors.
func TestWebVulnProbeCORSMisconfigDetected(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api", func(w http.ResponseWriter, r *http.Request) {
		if o := r.Header.Get("Origin"); o != "" {
			w.Header().Set("Access-Control-Allow-Origin", o)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		fmt.Fprint(w, `{"ok":true}`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	out := mcRun(t, WebVulnProbe(), map[string]any{
		"targets": []string{srv.URL + "/api"}, "checks": "cors",
	})
	if out.Summary.Counters["candidates_cors"] != 1 {
		t.Errorf("candidates_cors = %d, ingin 1 (samples: %v)", out.Summary.Counters["candidates_cors"], out.Summary.Samples)
	}
}

// TestWebVulnProbeCORSStarNotReported: ACAO "*" tanpa credentials adalah
// API publik yang disengaja → bukan kandidat.
func TestWebVulnProbeCORSStarNotReported(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		fmt.Fprint(w, `{"ok":true}`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	out := mcRun(t, WebVulnProbe(), map[string]any{
		"targets": []string{srv.URL + "/api"}, "checks": "cors",
	})
	if out.Summary.Counters["candidates_cors"] != 0 {
		t.Errorf("ACAO * dilaporkan cors: %v", out.Summary.Samples)
	}
}

// TestWebVulnProbeXSSContentTypeGate: refleksi mentah di respons
// text/plain tidak dieksekusi browser sebagai HTML → bukan kandidat.
func TestWebVulnProbeXSSContentTypeGate(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/raw", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintf(w, "search: %s", r.URL.Query().Get("q"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	out := mcRun(t, WebVulnProbe(), map[string]any{
		"targets": []string{srv.URL + "/raw?q=x"}, "checks": "xss",
	})
	if out.Summary.Counters["candidates_xss"] != 0 {
		t.Errorf("refleksi non-HTML dilaporkan xss: %v", out.Summary.Samples)
	}
}

// TestWebVulnProbeSQLiBaselineSuppresses: halaman error permanen (signature
// SQL muncul juga TANPA payload) bukan bukti injeksi — baseline membatalkan.
func TestWebVulnProbeSQLiBaselineSuppresses(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/broken", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "sql syntax error: service degraded")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	out := mcRun(t, WebVulnProbe(), map[string]any{
		"targets": []string{srv.URL + "/broken?id=1"}, "checks": "sqli",
	})
	if out.Summary.Counters["candidates_sqli"] != 0 {
		t.Errorf("halaman error permanen dilaporkan sqli: %v", out.Summary.Samples)
	}
}

// TestWebVulnProbeLFIBaselineSuppresses: konten /etc/passwd yang memang
// selalu tampil di halaman (dokumentasi) bukan bukti traversal.
func TestWebVulnProbeLFIBaselineSuppresses(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/docs", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "contoh isi /etc/passwd: root:x:0:0:root:/root:/bin/bash")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	out := mcRun(t, WebVulnProbe(), map[string]any{
		"targets": []string{srv.URL + "/docs?file=x"}, "checks": "lfi",
	})
	if out.Summary.Counters["candidates_lfi"] != 0 {
		t.Errorf("konten statis dilaporkan lfi: %v", out.Summary.Samples)
	}
}

// TestWebVulnProbeSSRFBaselineSuppresses: target yang memang selalu
// redirect ke loopback bukan kandidat ssrf (pemicunya bukan param kita).
func TestWebVulnProbeSSRFBaselineSuppresses(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/go", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "http://127.0.0.1/")
		w.WriteHeader(http.StatusFound)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	out := mcRun(t, WebVulnProbe(), map[string]any{
		"targets": []string{srv.URL + "/go?url=x"}, "checks": "ssrf",
	})
	if out.Summary.Counters["candidates_ssrf"] != 0 {
		t.Errorf("redirect internal permanen dilaporkan ssrf: %v", out.Summary.Samples)
	}
}

// TestWebVulnProbeLFIParamHint: param dengan hint (file) dipilih walau ada
// param lain yang lebih dulu secara leksikografis.
func TestWebVulnProbeLFIParamHint(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/read", func(w http.ResponseWriter, r *http.Request) {
		// Hanya param "file" yang rentan; param "alpha" aman.
		if strings.Contains(r.URL.Query().Get("file"), "..") {
			fmt.Fprint(w, "root:x:0:0:root:/root:/bin/bash")
			return
		}
		fmt.Fprint(w, "not found")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	out := mcRun(t, WebVulnProbe(), map[string]any{
		"targets": []string{srv.URL + "/read?alpha=1&file=x"}, "checks": "lfi",
	})
	if out.Summary.Counters["candidates_lfi"] != 1 {
		t.Errorf("candidates_lfi = %d, ingin 1 — param ber-hint 'file' harus dipilih (samples: %v)",
			out.Summary.Counters["candidates_lfi"], out.Summary.Samples)
	}
}

// TestWebVulnProbeRedirectPathVariant: server yang mengendalikan Location
// dari PATH (//host) tanpa param apa pun → kandidat redirect. Handler polos
// TANPA ServeMux: net/http menormalkan "//x" → "/x" dengan 301 relatif
// sebelum mux melihatnya (normalisasi itu sendiri bukan temuan).
func TestWebVulnProbeRedirectPathVariant(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "//") {
			w.Header().Set("Location", "https:"+r.URL.Path)
			w.WriteHeader(http.StatusFound)
			return
		}
		fmt.Fprint(w, "ok")
	}))
	t.Cleanup(srv.Close)

	out := mcRun(t, WebVulnProbe(), map[string]any{
		"targets": []string{srv.URL + "/landing"}, "checks": "redirect",
	})
	if out.Summary.Counters["candidates_redirect"] != 1 {
		t.Errorf("candidates_redirect = %d, ingin 1 — varian path //host (samples: %v)",
			out.Summary.Counters["candidates_redirect"], out.Summary.Samples)
	}
}

// TestWebVulnProbeRedirectRelativeLocationNotReported: Location relatif
// yang memuat canary (redirect normalisasi path) bukan open redirect.
func TestWebVulnProbeRedirectRelativeLocationNotReported(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// Tiru normalisasi path: Location relatif apa pun isinya.
		w.Header().Set("Location", r.URL.Path)
		w.WriteHeader(http.StatusMovedPermanently)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	out := mcRun(t, WebVulnProbe(), map[string]any{
		"targets": []string{srv.URL + "/x?next=1"}, "checks": "redirect",
	})
	if out.Summary.Counters["candidates_redirect"] != 0 {
		t.Errorf("Location relatif dilaporkan redirect: %v", out.Summary.Samples)
	}
}

// TestWebVulnProbeSSRFShortFormLocation: server naif yang HANYA
// mem-proxy bentuk long-IP (2130706433) ke Location — payload loopback
// biasa tidak memicu, jadi kandidat membuktikan korpus long-IP benar
// dicoba (bukan sekadar payload pertama yang kebetulan kena).
func TestWebVulnProbeSSRFShortFormLocation(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/fetch", func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query().Get("url")
		if v == "http://2130706433/" {
			w.Header().Set("Location", v)
			w.WriteHeader(http.StatusFound)
			return
		}
		fmt.Fprint(w, "ok")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	out := mcRun(t, WebVulnProbe(), map[string]any{
		"targets": []string{srv.URL + "/fetch?url=x"}, "checks": "ssrf",
	})
	if out.Summary.Counters["candidates_ssrf"] != 1 {
		t.Errorf("candidates_ssrf = %d, ingin 1 — korpus long-IP harus dicoba (samples: %v)",
			out.Summary.Counters["candidates_ssrf"], out.Summary.Samples)
	}
}

// ---------------------------------------------------------------------------
// password_audit
// ---------------------------------------------------------------------------

func TestPasswordAuditCracksKnownHash(t *testing.T) {
	sum := sha256.Sum256([]byte("monkey"))
	sha := hex.EncodeToString(sum[:])
	m := md5.Sum([]byte("letmein"))
	md := hex.EncodeToString(m[:])

	out := mcRun(t, PasswordAudit(), map[string]any{
		"hashes": fmt.Sprintf("sha256:%s\n%s", sha, md),
	})
	if out.Summary.Counters["hashes"] != 2 {
		t.Errorf("hashes = %d, ingin 2", out.Summary.Counters["hashes"])
	}
	if out.Summary.Counters["cracked"] != 2 {
		t.Errorf("cracked = %d, ingin 2 (samples: %v)", out.Summary.Counters["cracked"], out.Summary.Samples)
	}
}

func TestPasswordAuditSkipsSaltedAndInvalid(t *testing.T) {
	out := mcRun(t, PasswordAudit(), map[string]any{
		"hashes": "$2y$10$saltedsaltedaltedsaltedsaltedsaltedhashhashhashhashhashhashh\nnot-a-hash\n12345678901234567890123456789012",
	})
	// Baris 1 (bcrypt) + baris 2 di-skip; baris 3 = md5 "…" (tidak cracked).
	if out.Summary.Counters["hashes"] != 1 {
		t.Errorf("hashes = %d, ingin 1", out.Summary.Counters["hashes"])
	}
	if out.Summary.Counters["skipped"] != 2 {
		t.Errorf("skipped = %d, ingin 2", out.Summary.Counters["skipped"])
	}
}

func TestPasswordAuditRejectsAttRef(t *testing.T) {
	_, err := PasswordAudit().Run(testCtx(), registry.Input{
		Params: map[string]any{"hashes": "att:a_1"}, Workdir: t.TempDir(),
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "att:") {
		t.Errorf("att:<id> harus ditolak dengan pesan jelas, got %v", err)
	}
}
