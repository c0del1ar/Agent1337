package tools

// Test lfi_read (T3): fixture adalah aplikasi rentan yang me-resolve
// traversal (mengikuti rantai decode proxy/app) dan menyajikan isi file
// sistem well-known; dua negatif kunci: server bersih ("not found") dan
// halaman STATIS yang memuat konten mirip passwd untuk SEMUA request
// (gerbang baseline harus menolaknya).
//
// Yang dikunci: konfirmasi + verifikasi file kedua + pembacaan lanjutan,
// anti-FP (halaman statis), verifikasi teknik kedua saat subset satu file,
// determinisme 12 run, cap >= biaya pass penuh, subset tak dikenal
// ditolak, pemilihan file verifikasi (bukan file yang sudah gagal), dan
// IPv6 loopback.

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

// lfiTestFiles: isi file well-known untuk fixture (urutan tetap).
var lfiTestFiles = []struct{ rel, content string }{
	{"etc/passwd", "root:x:0:0:root:/root:/bin/bash\ndaemon:x:1:1:daemon:/usr/sbin:/usr/sbin/nologin\nwww-data:x:33:33:www-data:/var/www:/usr/sbin/nologin\n"},
	{"etc/hostname", "web01\n"},
	{"etc/os-release", "PRETTY_NAME=\"Debian GNU/Linux 12 (bookworm)\"\nNAME=\"Debian GNU/Linux\"\nVERSION_ID=\"12\"\n"},
	{"proc/self/cmdline", "/usr/sbin/nginx\x00-g\x00daemon on;\x00"},
	{"etc/hosts", "127.0.0.1\tlocalhost\n::1\tlocalhost ip6-localhost\n"},
	{"windows/win.ini", "; for 16-bit app support\n[fonts]\n[extensions]\n"},
	{"boot.ini", "[boot loader]\ntimeout=30\n"},
}

// lfiTestResolve menirukan aplikasi rentan: decode berantai (proxy/app,
// maks 3 pass), normalisasi separator, lalu resolve traversal ke isi file.
// Tanpa ".." atau file tak dikenal → "" (not found).
func lfiTestResolve(v string) string {
	for i := 0; i < 3; i++ {
		d, err := url.QueryUnescape(v)
		if err != nil || d == v {
			break
		}
		v = d
	}
	v = strings.ReplaceAll(v, `\`, "/")
	if !strings.Contains(v, "..") {
		return ""
	}
	for _, f := range lfiTestFiles {
		if strings.Contains(v, f.rel) {
			return f.content
		}
	}
	return ""
}

// lfiTestVulnServer: rentan — param "file" me-resolve traversal.
func lfiTestVulnServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/read", func(w http.ResponseWriter, r *http.Request) {
		if content := lfiTestResolve(r.URL.Query().Get("file")); content != "" {
			fmt.Fprint(w, content)
			return
		}
		fmt.Fprint(w, "not found")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// lfiTestStaticServer: mengembalikan konten mirip passwd untuk SEMUA
// request — termasuk baseline. Gerbang baseline harus menolaknya.
func lfiTestStaticServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/read", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, lfiTestFiles[0].content) // passwd, selalu
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// lfiTestCleanServer: "not found" untuk semua input.
func lfiTestCleanServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/read", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "not found")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestLFIReadConfirmsAndReadsFiles(t *testing.T) {
	srv := lfiTestVulnServer(t)
	out, dir, em := exploitRun(t, LFIRead(), map[string]any{
		"targets": []string{srv.URL + "/read?file=1"},
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (samples: %v)", out.Summary.Counters["confirmed"], out.Summary.Samples)
	}
	// passwd (pemicu) + hostname (verifikasi) + os-release + cmdline + hosts.
	if out.Summary.Counters["file_read"] != 5 {
		t.Fatalf("file_read = %d, ingin 5 (samples: %v)", out.Summary.Counters["file_read"], out.Summary.Samples)
	}
	var states []string
	for _, r := range em.rows {
		states = append(states, r.State)
	}
	want := "confirmed,file_read,file_read,file_read,file_read,file_read"
	if strings.Join(states, ",") != want {
		t.Errorf("row states = %v, ingin %s", states, want)
	}
	joined := strings.Join(out.Summary.Samples, " | ")
	if !strings.Contains(joined, "root:x:0:0:") {
		t.Errorf("preview passwd tidak terambil: %s", joined)
	}
	if !strings.Contains(joined, "teknik=plain") {
		t.Errorf("samples tidak menyebut teknik: %s", joined)
	}
	for k, v := range out.Summary.Counters {
		if em.counter[k] != v {
			t.Errorf("counter %q: emitter=%d summary=%d (kontrak finalize)", k, em.counter[k], v)
		}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "lfi_read.jsonl"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(raw), `"file":"passwd"`) || !strings.Contains(string(raw), "root:x:0:0:") {
		t.Errorf("lfi_read.jsonl tidak memuat bacaan: %s", raw)
	}
	if len(out.Artifacts) != 1 || out.Artifacts[0].Name != "lfi_read.jsonl" {
		t.Errorf("artifacts = %+v", out.Artifacts)
	}
}

func TestLFIReadStaticPageRejected(t *testing.T) {
	// Konten mirip passwd ada di baseline → bukan traversal, tidak dilaporkan.
	srv := lfiTestStaticServer(t)
	out, _, em := exploitRun(t, LFIRead(), map[string]any{
		"targets": []string{srv.URL + "/read?file=1"},
	})
	if out.Summary.Counters["confirmed"] != 0 || out.Summary.Counters["file_read"] != 0 {
		t.Errorf("halaman statis menghasilkan temuan: %v", out.Summary.Samples)
	}
	if len(em.rows) != 0 {
		t.Errorf("rows pada halaman statis: %+v", em.rows)
	}
}

func TestLFIReadCleanServerNoFindings(t *testing.T) {
	srv := lfiTestCleanServer(t)
	out, _, _ := exploitRun(t, LFIRead(), map[string]any{
		"targets": []string{srv.URL + "/read?file=1"},
	})
	if out.Summary.Counters["confirmed"] != 0 || out.Summary.Counters["file_read"] != 0 {
		t.Errorf("server bersih menghasilkan temuan: %v", out.Summary.Samples)
	}
}

func TestLFIReadSingleFileSubsetUsesAlternateTechnique(t *testing.T) {
	// Subset hanya menyisakan satu file → tidak ada file kedua sefamily;
	// verifikasi memakai teknik traversal KEDUA pada file yang sama.
	srv := lfiTestVulnServer(t)
	out, _, em := exploitRun(t, LFIRead(), map[string]any{
		"targets": []string{srv.URL + "/read?file=1"},
		"files":   "passwd",
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (samples: %v)", out.Summary.Counters["confirmed"], out.Summary.Samples)
	}
	if out.Summary.Counters["file_read"] != 1 {
		t.Fatalf("file_read = %d, ingin 1 (hanya file pemicu)", out.Summary.Counters["file_read"])
	}
	joined := strings.Join(out.Summary.Samples, " ")
	if !strings.Contains(joined, "teknik kedua") {
		t.Errorf("samples tidak menyebut verifikasi teknik kedua: %s", joined)
	}
	var states []string
	for _, r := range em.rows {
		states = append(states, r.State)
	}
	if strings.Join(states, ",") != "confirmed,file_read" {
		t.Errorf("row states = %v, ingin [confirmed file_read]", states)
	}
}

func TestLFIReadDeterministicAcrossRuns(t *testing.T) {
	srv := lfiTestVulnServer(t)
	targets := []string{srv.URL + "/read?file=1"}
	var first string
	for i := 0; i < 12; i++ {
		out, _, em := exploitRun(t, LFIRead(), map[string]any{"targets": targets})
		var states []string
		for _, r := range em.rows {
			states = append(states, r.State)
		}
		got := fmt.Sprintf("confirmed=%d file_read=%d states=%s",
			out.Summary.Counters["confirmed"], out.Summary.Counters["file_read"], strings.Join(states, ","))
		if i == 0 {
			first = got
			continue
		}
		if got != first {
			t.Fatalf("run %d tidak deterministik: %s vs %s", i, got, first)
		}
	}
	if first != "confirmed=1 file_read=5 states=confirmed,file_read,file_read,file_read,file_read,file_read" {
		t.Errorf("counter stabil tapi salah: %s", first)
	}
}

// TestLFIReadCapCoversFullPass menjaga dua jaminan: (a) cap >= biaya
// baseline + matriks penuh + verifikasi + pembacaan lanjutan; (b) matriks
// penuh SATU param selalu muat di bawah cap−reserve — param pertama tidak
// pernah terpotong oleh anggaran.
func TestLFIReadCapCoversFullPass(t *testing.T) {
	matrix := 0
	for _, f := range lfiReadFiles {
		rel, sep := lfiFileSpec(f)
		seen := map[string]bool{}
		for _, tr := range lfiTraversals {
			seen[tr.tmpl(rel, sep)] = true // dedup seperti tool (windows backslash==plain)
		}
		matrix += len(seen)
	}
	need := exploitMaxParams + matrix + 1 + lfiReadMaxExtraRead
	if lfiReadMaxReqPerTarget < need {
		t.Errorf("cap %d < biaya pass penuh %d — pembacaan lanjutan bisa kelewatan",
			lfiReadMaxReqPerTarget, need)
	}
	if exploitMaxParams+matrix > lfiReadMaxReqPerTarget-lfiReadReserve {
		t.Errorf("baseline+matriks (%d) > cap−reserve (%d) — param pertama terpotong",
			exploitMaxParams+matrix, lfiReadMaxReqPerTarget-lfiReadReserve)
	}
}

func TestLFIReadUnknownFileRejected(t *testing.T) {
	_, err := LFIRead().Run(testCtx(), registry.Input{
		Params:  map[string]any{"targets": "http://127.0.0.1/read?file=1", "files": "shadow"},
		Workdir: t.TempDir(),
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "tidak dikenal") {
		t.Errorf("err = %v, ingin penolakan file tak dikenal", err)
	}
}

func TestLFIReadEmptyTargetsRejected(t *testing.T) {
	_, err := LFIRead().Run(testCtx(), registry.Input{
		Params:  map[string]any{},
		Workdir: t.TempDir(),
	}, nopEmitter{})
	if err == nil {
		t.Error("targets kosong tidak ditolak")
	}
}

func TestLFIReadNoQueryParamSkips(t *testing.T) {
	// Tanpa query param dan tanpa `params`, tidak ada yang diprobe —
	// dicatat sebagai skip, bukan error.
	out, _, em := exploitRun(t, LFIRead(), map[string]any{
		"targets": []string{"http://127.0.0.1:1/x"},
	})
	if out.Summary.Counters["skipped_no_params"] != 1 {
		t.Errorf("skipped_no_params = %d, ingin 1", out.Summary.Counters["skipped_no_params"])
	}
	if len(em.rows) != 0 {
		t.Errorf("rows = %+v, ingin kosong", em.rows)
	}
}

// TestLFISecondAfterSkipsEarlierAndCrossFamily mengunci perbaikan bug
// pemilihan file verifikasi: file SEBELUM trigger sudah gagal untuk param
// itu (bukan kandidat), dan verifikasi tidak boleh melompati keluarga OS.
func TestLFISecondAfterSkipsEarlierAndCrossFamily(t *testing.T) {
	all := map[string]bool{}
	for _, f := range lfiReadFiles {
		all[f.label] = true
	}
	// Trigger passwd (idx 0) → verifikasi hostname (idx 1, sefamily).
	if got := lfiSecondAfter(0, all); got == nil || got.label != "hostname" {
		t.Errorf("lfiSecondAfter(0) = %v, ingin hostname", got)
	}
	// Trigger hosts (idx 4, unix terakhir) → tidak ada kandidat sefamily.
	if got := lfiSecondAfter(4, all); got != nil {
		t.Errorf("lfiSecondAfter(4) = %v, ingin nil (unix terakhir)", got)
	}
	// Subset passwd+win.ini: tidak ada file kedua sefamily.
	if got := lfiSecondAfter(0, map[string]bool{"passwd": true, "win.ini": true}); got != nil {
		t.Errorf("lfiSecondAfter subset lintas-OS = %v, ingin nil", got)
	}
	// Teknik alternatif: next di urutan tetap, wrap-around.
	if alt := lfiAlternateTraversal("plain"); alt == nil || alt.label != "encoded" {
		t.Errorf("alternate(plain) = %v, ingin encoded", alt)
	}
	if alt := lfiAlternateTraversal("bs-encoded"); alt == nil || alt.label != "plain" {
		t.Errorf("alternate(bs-encoded) = %v, ingin plain (wrap)", alt)
	}
}

func TestLFIReadWindowsFamily(t *testing.T) {
	// Subset windows: win.ini terkonfirmasi, verifikasi boot.ini (sefamily),
	// tanpa menyentuh file unix — dan teknik backslash (dedup) tetap bekerja.
	srv := lfiTestVulnServer(t)
	out, _, _ := exploitRun(t, LFIRead(), map[string]any{
		"targets": []string{srv.URL + "/read?file=1"},
		"files":   "win.ini,boot.ini",
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (samples: %v)", out.Summary.Counters["confirmed"], out.Summary.Samples)
	}
	// win.ini (pemicu) + boot.ini (verifikasi) = 2 file_read.
	if out.Summary.Counters["file_read"] != 2 {
		t.Fatalf("file_read = %d, ingin 2 (samples: %v)", out.Summary.Counters["file_read"], out.Summary.Samples)
	}
	joined := strings.Join(out.Summary.Samples, " | ")
	if !strings.Contains(joined, "16-bit app support") {
		t.Errorf("preview win.ini tidak terambil: %s", joined)
	}
}

func TestLFIReadIPv6Target(t *testing.T) {
	l := startV6Server(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if content := lfiTestResolve(r.URL.Query().Get("file")); content != "" {
			fmt.Fprint(w, content)
			return
		}
		fmt.Fprint(w, "not found")
	}))
	addr := l.Addr().String()
	port := addr[strings.LastIndex(addr, ":")+1:]
	out, _, _ := exploitRun(t, LFIRead(), map[string]any{
		"targets": []string{"http://[::1]:" + port + "/read?file=1"},
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (target IPv6 loopback)", out.Summary.Counters["confirmed"])
	}
}
