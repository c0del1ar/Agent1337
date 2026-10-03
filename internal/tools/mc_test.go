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

func TestWebVulnProbeDetectsReflectionAndSQLError(t *testing.T) {
	mux := http.NewServeMux()
	// Refleksi mentah: server echo param id tanpa escape (probe memakai
	// param pertama dari query string target — di sini "id").
	mux.HandleFunc("/ref", func(w http.ResponseWriter, r *http.Request) {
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
// penuh, kalau tidak check terakhir bisa kelewatan oleh cap.
func TestWebVulnProbeCapCoversFullPass(t *testing.T) {
	need := 0
	for _, name := range webVulnCheckOrder {
		switch name {
		case "redirect":
			need += len(redirectParams)
		case "lfi":
			need += len(lfiPayloads)
		default:
			need++
		}
	}
	if webVulnMaxReqPerTarget < need {
		t.Errorf("cap %d < biaya pass penuh %d — check terakhir bisa kelewatan",
			webVulnMaxReqPerTarget, need)
	}
}

// TestWebVulnProbeOrderCoversEveryCheck: setiap check yang bisa diaktifkan
// harus punya entri di webVulnCheckOrder, kalau tidak check itu tidak pernah
// dieksekusi. Ini menjaga urutan tetap sinkron dengan peta `enabled`.
func TestWebVulnProbeOrderCoversEveryCheck(t *testing.T) {
	wanted := []string{"sqli", "xss", "redirect", "header", "lfi"}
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
		out := mcRun(t, WebVulnProbe(), map[string]any{"targets": targets})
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

// TestWebVulnProbeAllChecksDetected: target yang rentan ke kelima check harus
// menghasilkan lima kandidat dalam satu pass — bukti cap cukup untuk semua.
func TestWebVulnProbeAllChecksDetected(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		// Param redirect hanya muncul kalau checkOpenRedirect menyuntikkannya;
		// target sendiri tidak memakainya, jadi request lain tidak ikut 302.
		for _, p := range redirectParams {
			if v := q.Get(p); v != "" {
				w.Header().Set("Location", "https://"+v)
				w.WriteHeader(http.StatusFound)
				return
			}
		}
		w.Header().Set("X-Agent1337-Injected", "1")
		// Echo nilai param apa adanya (refleksi mentah) + signature DB + /etc/passwd.
		fmt.Fprintf(w, "sql syntax error /bin/bash %s", q.Get("id"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	out := mcRun(t, WebVulnProbe(), map[string]any{
		"targets": []string{srv.URL + "/x?id=1"},
	})
	for _, check := range []string{"sqli", "xss", "redirect", "header", "lfi"} {
		key := "candidates_" + check
		if out.Summary.Counters[key] != 1 {
			t.Errorf("%s = %d, ingin 1 (samples: %v)", key, out.Summary.Counters[key], out.Summary.Samples)
		}
	}
	if out.Summary.Counters["candidates_total"] != 5 {
		t.Errorf("candidates_total = %d, ingin 5", out.Summary.Counters["candidates_total"])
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
