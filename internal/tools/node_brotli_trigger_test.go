package tools

// Tests for node_brotli_trigger. The generator is pinned to the upstream
// PoC by SHA-256, so the first test is the port-fidelity gate; the rest
// drive the three transports against fake labs (vulnerable = health
// disappears, patched = stream rejected while health stays).

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"agent1337/internal/registry"
)

func TestNodeBrotliStreamMatchesUpstreamPoC(t *testing.T) {
	trigger, err := nodeBrotliStream()
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if len(trigger) != nodeBrotliTriggerSize {
		t.Fatalf("ukuran trigger = %d, ingin %d", len(trigger), nodeBrotliTriggerSize)
	}
	sum := sha256.Sum256(trigger)
	if got := hex.EncodeToString(sum[:]); got != nodeBrotliTriggerSHA256 {
		t.Fatalf("sha256 = %s, ingin %s", got, nodeBrotliTriggerSHA256)
	}

	// Determinisme: dua panggilan harus identik byte-per-byte.
	again, err := nodeBrotliStream()
	if err != nil {
		t.Fatalf("generate kedua: %v", err)
	}
	if string(again) != string(trigger) {
		t.Fatal("dua panggilan nodeBrotliStream menghasilkan byte berbeda")
	}
}

func TestNodeBrotliStagesLayout(t *testing.T) {
	first, second, err := nodeBrotliStages()
	if err != nil {
		t.Fatalf("stages: %v", err)
	}
	if len(first) != nodeBrotliTriggerSize+3 {
		t.Fatalf("stage satu = %d byte, ingin %d", len(first), nodeBrotliTriggerSize+3)
	}
	if !strings.HasSuffix(string(first), "\x00\x00\x00") {
		t.Fatal("stage satu harus diakhiri tiga byte nol")
	}
	if len(second) != 127 {
		t.Fatalf("stage dua = %d byte, ingin 127", len(second))
	}
	if second[7] != 8 {
		t.Fatalf("second[7] = %d, ingin 8", second[7])
	}
	for _, off := range []int{15, 19, 23} {
		if got := binary.LittleEndian.Uint32(second[off:]); got != 0x7FFFFFFF {
			t.Fatalf("second[%d] = %#x, ingin 0x7fffffff", off, got)
		}
	}
}

func TestNodeBrotliParseTarget(t *testing.T) {
	cases := []struct {
		raw       string
		transport string
		wantErr   bool
		host      string
		port      string
	}{
		{raw: "http://127.0.0.1:3000", transport: "framed", host: "127.0.0.1", port: "3000"},
		{raw: "http://127.0.0.1", transport: "framed", host: "127.0.0.1", port: "3000"},
		{raw: "http://[::1]:3000/", transport: "framed", host: "::1", port: "3000"},
		{raw: "http://localhost:3000/lab", transport: "framed", host: "localhost", port: "3000"},
		{raw: "http://127.0.0.1:8080", transport: "http_body", host: "127.0.0.1", port: "8080"},
		{raw: "http://127.0.0.1", transport: "http_body", host: "127.0.0.1", port: "80"},
		{raw: "https://127.0.0.1", transport: "http_body", host: "127.0.0.1", port: "443"},
		{raw: "http://example.com:3000", transport: "framed", wantErr: true},
		{raw: "http://10.0.0.5:3000", transport: "framed", wantErr: true},
		{raw: "ftp://127.0.0.1", transport: "framed", wantErr: true},
		{raw: "127.0.0.1:3000", transport: "framed", wantErr: true},
		{raw: "http://", transport: "framed", wantErr: true},
	}
	for _, tc := range cases {
		got, err := nodeBrotliParseTarget(tc.raw, tc.transport)
		if tc.wantErr {
			if err == nil {
				t.Errorf("%s (%s): ingin error, dapat %+v", tc.raw, tc.transport, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s (%s): %v", tc.raw, tc.transport, err)
			continue
		}
		if got.host != tc.host || got.port != tc.port {
			t.Errorf("%s: host/port = %s/%s, ingin %s/%s", tc.raw, got.host, got.port, tc.host, tc.port)
		}
	}
}

func TestNodeBrotliValidateBind(t *testing.T) {
	ok := []string{"127.0.0.1:0", "127.0.0.1:4000", "[::1]:4000", "192.168.1.10:4444"}
	for _, addr := range ok {
		if err := nodeBrotliValidateBind(addr); err != nil {
			t.Errorf("%s harus valid: %v", addr, err)
		}
	}
	bad := []string{"", "localhost:4000", "0.0.0.0:4000", "[::]:4000", "127.0.0.1"}
	for _, addr := range bad {
		if err := nodeBrotliValidateBind(addr); err == nil {
			t.Errorf("%s harus ditolak", addr)
		}
	}
}

// framedLab adalah lab framed sintetis: PONG untuk frame kosong, ACK
// untuk stage pertama. mode "vuln" mematikan listener setelah stage
// kedua (meniru proses yang mati), "patched" menolak stream dan tetap
// melayani.
type framedLab struct {
	ln       net.Listener
	mu       sync.Mutex
	conns    []net.Conn
	dead     atomic.Bool
	stopOnce sync.Once
}

func startFramedLab(t *testing.T, mode string) (*framedLab, string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	lab := &framedLab{ln: ln}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			lab.mu.Lock()
			lab.conns = append(lab.conns, conn)
			lab.mu.Unlock()
			go lab.handle(conn, mode)
		}
	}()
	t.Cleanup(lab.stop)
	return lab, ln.Addr().String()
}

func (l *framedLab) handle(conn net.Conn, mode string) {
	defer conn.Close()
	for {
		var hdr [4]byte
		if _, err := io.ReadFull(conn, hdr[:]); err != nil {
			return
		}
		body := make([]byte, binary.BigEndian.Uint32(hdr[:]))
		if _, err := io.ReadFull(conn, body); err != nil {
			return
		}
		if len(body) == 0 {
			if _, err := conn.Write([]byte("PONG\n")); err != nil {
				return
			}
			continue
		}
		if mode == "patched" {
			_, _ = conn.Write([]byte("ERR ERR__ERROR_FORMAT_BLOCK_SWITCH\n"))
			continue
		}
		// Vuln: ACK stage pertama, lalu mati setelah stage kedua.
		if _, err := conn.Write([]byte("ACK\n")); err != nil {
			return
		}
		var hdr2 [4]byte
		if _, err := io.ReadFull(conn, hdr2[:]); err != nil {
			return
		}
		stage2 := make([]byte, binary.BigEndian.Uint32(hdr2[:]))
		if _, err := io.ReadFull(conn, stage2); err != nil {
			return
		}
		l.dead.Store(true)
		l.stop()
		return
	}
}

func (l *framedLab) stop() {
	l.stopOnce.Do(func() {
		_ = l.ln.Close()
		l.mu.Lock()
		for _, c := range l.conns {
			_ = c.Close()
		}
		l.mu.Unlock()
	})
}

func runNodeBrotli(t *testing.T, params map[string]any) registry.Output {
	t.Helper()
	out, err := NodeBrotliTrigger().Run(context.Background(), registry.Input{Params: params}, fuzzEmitter{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return out
}

func TestNodeBrotliFramedDoSConfirmed(t *testing.T) {
	_, addr := startFramedLab(t, "vuln")
	out := runNodeBrotli(t, map[string]any{
		"targets":    []string{"http://" + addr},
		"transport":  "framed",
		"timeout_ms": int64(5000),
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("counters = %+v, ingin satu confirmed; samples=%v", out.Summary.Counters, out.Summary.Samples)
	}
	if out.Summary.Counters["healthy_before"] != 1 {
		t.Fatalf("baseline health tidak tercatat: %+v", out.Summary.Counters)
	}
}

func TestNodeBrotliFramedPatchedRejected(t *testing.T) {
	_, addr := startFramedLab(t, "patched")
	out := runNodeBrotli(t, map[string]any{
		"targets":    []string{"http://" + addr},
		"transport":  "framed",
		"timeout_ms": int64(5000),
	})
	if out.Summary.Counters["rejected"] != 1 {
		t.Fatalf("counters = %+v, ingin satu rejected; samples=%v", out.Summary.Counters, out.Summary.Samples)
	}
	if out.Summary.Counters["confirmed"] != 0 {
		t.Fatalf("build yang menolak stream tidak boleh diklaim DoS: %+v", out.Summary.Counters)
	}
}

func TestNodeBrotliUnhealthyBaselineIsError(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	out := runNodeBrotli(t, map[string]any{
		"targets":    []string{"http://" + addr},
		"transport":  "framed",
		"timeout_ms": int64(2000),
	})
	if out.Summary.Counters["unhealthy_before"] != 1 {
		t.Fatalf("counters = %+v, ingin satu unhealthy_before", out.Summary.Counters)
	}
	if out.Summary.Counters["confirmed"] != 0 {
		t.Fatalf("layanan yang sudah mati tidak boleh diklaim DoS: %+v", out.Summary.Counters)
	}
}

// httpLab adalah lab HTTP sintetis untuk http_body/http_fetch.
type httpLab struct {
	srv      *httptest.Server
	mode     string
	dead     atomic.Bool
	fetched  atomic.Int64
	uploaded atomic.Int64
}

func startHTTPLab(t *testing.T, mode string) *httpLab {
	t.Helper()
	lab := &httpLab{mode: mode}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		if lab.dead.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, "PONG\n")
	})
	mux.HandleFunc("/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Encoding") != "br" {
			t.Errorf("Content-Encoding = %q, ingin br", r.Header.Get("Content-Encoding"))
		}
		n, _ := io.Copy(io.Discard, r.Body)
		lab.uploaded.Store(n)
		if mode == "patched" {
			_, _ = io.WriteString(w, "Decompression failed\n")
			return
		}
		lab.dead.Store(true)
	})
	mux.HandleFunc("/fetch", func(w http.ResponseWriter, r *http.Request) {
		origin := r.URL.Query().Get("url")
		resp, err := http.Get(origin)
		if err != nil {
			t.Errorf("target fetch origin: %v", err)
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		lab.fetched.Add(1)
		if mode == "patched" {
			_, _ = io.WriteString(w, "Decompression failed\n")
			return
		}
		lab.dead.Store(true)
	})
	lab.srv = httptest.NewServer(mux)
	t.Cleanup(lab.srv.Close)
	return lab
}

func TestNodeBrotliHTTPBodyDoSConfirmed(t *testing.T) {
	lab := startHTTPLab(t, "vuln")
	out := runNodeBrotli(t, map[string]any{
		"targets":    []string{lab.srv.URL},
		"transport":  "http_body",
		"timeout_ms": int64(15000),
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("counters = %+v, ingin satu confirmed; samples=%v", out.Summary.Counters, out.Summary.Samples)
	}
	if got := lab.uploaded.Load(); got != nodeBrotliTriggerSize+3+127 {
		t.Fatalf("body diterima %d byte, ingin %d", got, nodeBrotliTriggerSize+3+127)
	}
}

func TestNodeBrotliHTTPBodyPatchedRejected(t *testing.T) {
	lab := startHTTPLab(t, "patched")
	out := runNodeBrotli(t, map[string]any{
		"targets":    []string{lab.srv.URL},
		"transport":  "http_body",
		"timeout_ms": int64(15000),
	})
	if out.Summary.Counters["rejected"] != 1 {
		t.Fatalf("counters = %+v, ingin satu rejected; samples=%v", out.Summary.Counters, out.Summary.Samples)
	}
}

func TestNodeBrotliHTTPFetchDoSConfirmed(t *testing.T) {
	lab := startHTTPLab(t, "vuln")
	out := runNodeBrotli(t, map[string]any{
		"targets":    []string{lab.srv.URL},
		"transport":  "http_fetch",
		"timeout_ms": int64(15000),
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("counters = %+v, ingin satu confirmed; samples=%v", out.Summary.Counters, out.Summary.Samples)
	}
	if lab.fetched.Load() != 1 {
		t.Fatalf("target fetch origin %d kali, ingin 1", lab.fetched.Load())
	}
}

func TestNodeBrotliHTTPFetchPatchedRejected(t *testing.T) {
	lab := startHTTPLab(t, "patched")
	out := runNodeBrotli(t, map[string]any{
		"targets":    []string{lab.srv.URL},
		"transport":  "http_fetch",
		"timeout_ms": int64(15000),
	})
	if out.Summary.Counters["rejected"] != 1 {
		t.Fatalf("counters = %+v, ingin satu rejected; samples=%v", out.Summary.Counters, out.Summary.Samples)
	}
}

func TestNodeBrotliRejectsRemoteTarget(t *testing.T) {
	out := runNodeBrotli(t, map[string]any{
		"targets":    []string{"http://example.com:3000"},
		"transport":  "framed",
		"timeout_ms": int64(1000),
	})
	if out.Summary.Counters["errors"] != 1 {
		t.Fatalf("counters = %+v, ingin satu errors", out.Summary.Counters)
	}
}

func TestNodeBrotliTransportEnum(t *testing.T) {
	_, err := NodeBrotliTrigger().Run(context.Background(), registry.Input{
		Params: map[string]any{
			"targets":   []string{"http://127.0.0.1:3000"},
			"transport": "bogus",
		},
	}, fuzzEmitter{})
	if err == nil {
		t.Fatal("transport tak dikenal harus ditolak")
	}
}

// FuzzNodeBrotliTargetURL: URL acak tidak boleh membuat parser panic.
func FuzzNodeBrotliTargetURL(f *testing.F) {
	for _, seed := range []string{
		"http://127.0.0.1:3000",
		"http://[::1]:3000/x",
		"http://localhost",
		"http://example.com",
		"://",
		"",
		"http://127.0.0.1:99999999",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		for _, transport := range []string{"framed", "http_body", "http_fetch"} {
			_, _ = nodeBrotliParseTarget(raw, transport)
		}
	})
}

// FuzzNodeBrotliRejection: respons acak tidak boleh panic.
func FuzzNodeBrotliRejection(f *testing.F) {
	f.Add("ERR ERR__ERROR_FORMAT_BLOCK_SWITCH\n")
	f.Add("HTTP 500\nDecompression failed")
	f.Add("")
	f.Fuzz(func(t *testing.T, response string) {
		for _, transport := range []string{"framed", "http_body", "http_fetch"} {
			_ = nodeBrotliRejection(transport, response)
		}
	})
}
