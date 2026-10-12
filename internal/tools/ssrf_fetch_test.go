package tools

// Test ssrf_fetch (T5): fixture adalah "fetcher mini" di atas httptest —
// server rentan mengambil URL dari param dan mengembalikan body hasil
// (simulasi metadata AWS/Alibaba); server bersih mengabaikan input; server
// redirect me-redirect ke alamat internal; server statis menyajikan konten
// mirip metadata untuk SEMUA request (gerbang baseline harus menolaknya).
//
// Yang dikunci: konfirmasi multi-signature, baseline exclusion (halaman
// statis), observasi redirect_only (tanpa mengikuti redirect), determinisme
// 12 run, cap >= biaya pass penuh, subset tak dikenal ditolak, dan IPv6.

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

// ssrfTestMetadata: body mirip listing metadata AWS (≥2 signature).
const ssrfTestMetadata = "ami-id\nami-launch-index\nami-manifest-path\nhostname\ninstance-id\ninstance-type\nplacement/\npublic-keys/\nreservation-id\n"

// ssrfTestFetcher menirukan server yang mengambil URL dari param:
// 169.254.169.254 → metadata AWS; 100.100.100.200 → metadata Alibaba;
// URL lain → "ok".
func ssrfTestFetcher(v string) (string, bool) {
	switch {
	case strings.Contains(v, "169.254.169.254") && strings.Contains(v, "meta-data"):
		return ssrfTestMetadata, true
	case strings.Contains(v, "100.100.100.200"):
		return "region-id\nzone-id\nimage-id\n", true
	}
	return "", false
}

// ssrfTestVulnServer: rentan — param "url" diambil server.
func ssrfTestVulnServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/fetch", func(w http.ResponseWriter, r *http.Request) {
		if body, ok := ssrfTestFetcher(r.URL.Query().Get("url")); ok {
			fmt.Fprint(w, body)
			return
		}
		fmt.Fprint(w, "ok")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// ssrfTestStaticServer: mengembalikan konten mirip metadata untuk SEMUA
// request — termasuk baseline. Gerbang baseline harus menolaknya.
func ssrfTestStaticServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/fetch", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, ssrfTestMetadata)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// ssrfTestCleanServer: mengabaikan input.
func ssrfTestCleanServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/fetch", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "ok")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// ssrfTestRedirectServer: me-redirect ke alamat internal via Location
// (param apa pun) — harus dilaporkan sebagai redirect_only, BUKAN
// diikuti/di-fetch oleh tool.
func ssrfTestRedirectServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/fetch", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("url") == "1" {
			fmt.Fprint(w, "ok")
			return
		}
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// ssrfTestAlwaysRedirectServer: baseline JUGA redirect internal — bukan
// temuan (server selalu begitu).
func ssrfTestAlwaysRedirectServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/fetch", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1/", http.StatusFound)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestSSRFFetchConfirmsAWSMetadata(t *testing.T) {
	srv := ssrfTestVulnServer(t)
	out, dir, em := exploitRun(t, SSRFetch(), map[string]any{
		"targets": []string{srv.URL + "/fetch?url=1"},
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (samples: %v)", out.Summary.Counters["confirmed"], out.Summary.Samples)
	}
	joined := strings.Join(out.Summary.Samples, " | ")
	if !strings.Contains(joined, "endpoint=aws") {
		t.Errorf("endpoint aws tidak dikonfirmasi: %s", joined)
	}
	if !strings.Contains(joined, "ami-id") {
		t.Errorf("signature tidak dilaporkan: %s", joined)
	}
	var states []string
	for _, r := range em.rows {
		states = append(states, r.State)
	}
	if strings.Join(states, ",") != "confirmed" {
		t.Errorf("row states = %v, ingin [confirmed]", states)
	}
	for k, v := range out.Summary.Counters {
		if em.counter[k] != v {
			t.Errorf("counter %q: emitter=%d summary=%d (kontrak finalize)", k, em.counter[k], v)
		}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "ssrf_fetch.jsonl"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(raw), `"endpoint":"aws"`) || !strings.Contains(string(raw), "ami-id") {
		t.Errorf("ssrf_fetch.jsonl tidak memuat hasil: %s", raw)
	}
	if len(out.Artifacts) != 1 || out.Artifacts[0].Name != "ssrf_fetch.jsonl" {
		t.Errorf("artifacts = %+v", out.Artifacts)
	}
}

func TestSSRFFetchAlibabaEndpoint(t *testing.T) {
	srv := ssrfTestVulnServer(t)
	out, _, _ := exploitRun(t, SSRFetch(), map[string]any{
		"targets":   []string{srv.URL + "/fetch?url=1"},
		"endpoints": "alibaba",
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (alibaba)", out.Summary.Counters["confirmed"])
	}
	joined := strings.Join(out.Summary.Samples, " ")
	if !strings.Contains(joined, "endpoint=alibaba") {
		t.Errorf("endpoint alibaba tidak dikonfirmasi: %s", joined)
	}
}

func TestSSRFFetchStaticMetadataRejected(t *testing.T) {
	// Konten metadata ada di baseline → bukan SSRF, tidak dilaporkan.
	srv := ssrfTestStaticServer(t)
	out, _, em := exploitRun(t, SSRFetch(), map[string]any{
		"targets": []string{srv.URL + "/fetch?url=1"},
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Errorf("halaman statis terkonfirmasi: %v", out.Summary.Samples)
	}
	if len(em.rows) != 0 {
		t.Errorf("rows pada halaman statis: %+v", em.rows)
	}
}

func TestSSRFFetchCleanServerNoFindings(t *testing.T) {
	srv := ssrfTestCleanServer(t)
	out, _, _ := exploitRun(t, SSRFetch(), map[string]any{
		"targets": []string{srv.URL + "/fetch?url=1"},
	})
	if out.Summary.Counters["confirmed"] != 0 || out.Summary.Counters["redirect_only"] != 0 {
		t.Errorf("server bersih menghasilkan temuan: %v", out.Summary.Samples)
	}
}

func TestSSRFFetchRedirectOnlyObservation(t *testing.T) {
	srv := ssrfTestRedirectServer(t)
	out, _, em := exploitRun(t, SSRFetch(), map[string]any{
		"targets": []string{srv.URL + "/fetch?url=1"},
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Errorf("redirect bukan konfirmasi: %v", out.Summary.Samples)
	}
	if out.Summary.Counters["redirect_only"] != 1 {
		t.Fatalf("redirect_only = %d, ingin 1 (samples: %v)", out.Summary.Counters["redirect_only"], out.Summary.Samples)
	}
	var states []string
	for _, r := range em.rows {
		states = append(states, r.State)
	}
	if strings.Join(states, ",") != "redirect_only" {
		t.Errorf("row states = %v, ingin [redirect_only]", states)
	}
	joined := strings.Join(out.Summary.Samples, " ")
	if !strings.Contains(joined, "redirect internal") || !strings.Contains(joined, "169.254.169.254") {
		t.Errorf("samples tidak melaporkan redirect internal: %s", joined)
	}
}

func TestSSRFFetchAlwaysRedirectRejected(t *testing.T) {
	// Baseline juga redirect internal → observasi dibatalkan (bukan temuan).
	srv := ssrfTestAlwaysRedirectServer(t)
	out, _, _ := exploitRun(t, SSRFetch(), map[string]any{
		"targets": []string{srv.URL + "/fetch?url=1"},
	})
	if out.Summary.Counters["redirect_only"] != 0 {
		t.Errorf("server yang selalu redirect internal dilaporkan: %v", out.Summary.Samples)
	}
}

func TestSSRFFetchDeterministicAcrossRuns(t *testing.T) {
	srv := ssrfTestVulnServer(t)
	targets := []string{srv.URL + "/fetch?url=1"}
	var first string
	for i := 0; i < 12; i++ {
		out, _, em := exploitRun(t, SSRFetch(), map[string]any{"targets": targets})
		var states []string
		for _, r := range em.rows {
			states = append(states, r.State)
		}
		got := fmt.Sprintf("confirmed=%d redirect=%d states=%s",
			out.Summary.Counters["confirmed"], out.Summary.Counters["redirect_only"], strings.Join(states, ","))
		if i == 0 {
			first = got
			continue
		}
		if got != first {
			t.Fatalf("run %d tidak deterministik: %s vs %s", i, got, first)
		}
	}
	if first != "confirmed=1 redirect=0 states=confirmed" {
		t.Errorf("counter stabil tapi salah: %s", first)
	}
}

// TestSSRFFetchCapCoversFullPass: cap >= baseline semua param + matriks
// param × endpoint.
func TestSSRFFetchCapCoversFullPass(t *testing.T) {
	need := exploitMaxParams + exploitMaxParams*len(ssrfFetchEndpoints)
	if ssrfFetchMaxReqPerTarget < need {
		t.Errorf("cap %d < biaya pass penuh %d — endpoint terakhir bisa kelewatan",
			ssrfFetchMaxReqPerTarget, need)
	}
}

func TestSSRFFetchUnknownEndpointRejected(t *testing.T) {
	_, err := SSRFetch().Run(testCtx(), registry.Input{
		Params:  map[string]any{"targets": "http://127.0.0.1/fetch?url=1", "endpoints": "azure"},
		Workdir: t.TempDir(),
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "tidak dikenal") {
		t.Errorf("err = %v, ingin penolakan endpoint tak dikenal", err)
	}
}

func TestSSRFFetchSigCount(t *testing.T) {
	if n := ssrfSigCount(ssrfTestMetadata, ssrfFetchEndpoints[0].sigs); n < 2 {
		t.Errorf("sig count metadata AWS = %d, ingin >= 2", n)
	}
	if n := ssrfSigCount("ok", ssrfFetchEndpoints[0].sigs); n != 0 {
		t.Errorf("sig count 'ok' = %d, ingin 0", n)
	}
	// GCP tanpa signature → 0 (hanya observasi redirect).
	if n := ssrfSigCount("anything", ssrfFetchEndpoints[3].sigs); n != 0 {
		t.Errorf("sig count GCP = %d, ingin 0", n)
	}
}

func TestSSRFFetchIPv6Target(t *testing.T) {
	l := startV6Server(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body, ok := ssrfTestFetcher(r.URL.Query().Get("url")); ok {
			fmt.Fprint(w, body)
			return
		}
		fmt.Fprint(w, "ok")
	}))
	addr := l.Addr().String()
	port := addr[strings.LastIndex(addr, ":")+1:]
	out, _, _ := exploitRun(t, SSRFetch(), map[string]any{
		"targets": []string{"http://[::1]:" + port + "/fetch?url=1"},
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (target IPv6 loopback)", out.Summary.Counters["confirmed"])
	}
}
