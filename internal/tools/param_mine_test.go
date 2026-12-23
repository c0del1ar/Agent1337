package tools

// Tes param_mine (issue #25): parameter tersembunyi ditemukan lewat
// batch-bisect-verifikasi, budget request dihormati, endpoint tidak
// stabil tidak menghasilkan false positive, dan korpus hanya berisi
// NAMA parameter (tanpa payload).

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"agent1337/internal/registry"
)

// paramMineFixture: endpoint yang bereaksi terhadap `debug` (ubah isi),
// merefleksikan nilai param `ref` (query saja), dan mengabaikan sisanya.
func paramMineFixture(t *testing.T) (*httptest.Server, *int64) {
	t.Helper()
	var calls int64
	mux := http.NewServeMux()
	handle := func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt64(&calls, 1)
		_ = r.ParseForm()
		// debug=canary → isi berubah (sinyal status/panjang).
		if r.Form.Get("debug") == paramMineCanary {
			fmt.Fprint(w, "DEBUG MODE ON — internal diagnostics enabled for this request")
			return
		}
		// ref → nilai direfleksikan (sinyal refleksi).
		if v := r.Form.Get("ref"); strings.Contains(v, paramMineCanary) {
			fmt.Fprintf(w, "jump to %s — home", v)
			return
		}
		fmt.Fprint(w, "plain search results page")
	}
	mux.HandleFunc("/search", handle)
	return httptest.NewServer(mux), &calls
}

func execParamMine(t *testing.T, target string, maxReq int64) (registry.Output, []registry.Row, error) {
	t.Helper()
	var rows []registry.Row
	em := rowCollector{&rows}
	out, err := ParamMine().Run(context.Background(), registry.Input{
		Params: map[string]any{
			"target": []string{target}, "max_requests": maxReq, "timeout_ms": int64(3000),
		},
	}, em)
	return out, rows, err
}

func findParam(rows []registry.Row, param string) *registry.Row {
	for i := range rows {
		if strings.Contains(rows[i].Detail, "param "+param+" ") {
			return &rows[i]
		}
	}
	return nil
}

func TestParamMineFindsHiddenParams(t *testing.T) {
	srv, calls := paramMineFixture(t)
	defer srv.Close()
	out, rows, err := execParamMine(t, srv.URL+"/search", 600)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if r := findParam(rows, "debug"); r == nil {
		t.Errorf("param debug tidak ditemukan; rows: %v", rows)
	} else if r.State != "candidate" {
		t.Errorf("state = %s, ingin candidate", r.State)
	}
	if r := findParam(rows, "ref"); r == nil {
		t.Errorf("param ref (refleksi) tidak ditemukan; rows: %v", rows)
	}
	// Handler membaca r.Form → query DAN form keduanya menemukan kedua
	// param; json tidak (handler tidak membaca body JSON).
	if len(rows) != 4 {
		t.Errorf("rows = %d, ingin 2 param × 2 transport (query+form)", len(rows))
	}
	seen := map[string]bool{}
	for _, r := range rows {
		// Detail: "param <name> (<transport>): <signals>"
		i := strings.Index(r.Detail, " (")
		j := strings.Index(r.Detail, "):")
		if i < 6 || j <= i {
			continue
		}
		seen[r.Detail[6:i]+"/"+r.Detail[i+2:j]] = true
	}
	for _, want := range []string{"debug/query", "debug/form", "ref/query", "ref/form"} {
		if !seen[want] {
			t.Errorf("kombinasi %s hilang; ada %v", want, seen)
		}
	}
	// Budget dihormati: seluruh korpus × 3 transport jauh di bawah cap.
	if out.Summary.Counters["requests"] > 600 {
		t.Errorf("requests = %d melebihi cap", out.Summary.Counters["requests"])
	}
	if *calls != out.Summary.Counters["requests"] {
		t.Errorf("counter requests (%d) ≠ request nyata (%d)", out.Summary.Counters["requests"], *calls)
	}
	// Target chainable memuat param di query string.
	if r := findParam(rows, "debug"); r != nil && !strings.Contains(r.Target, "debug=") {
		t.Errorf("target chainable tanpa param: %s", r.Target)
	}
}

func TestParamMineBudgetCapsWork(t *testing.T) {
	srv, calls := paramMineFixture(t)
	defer srv.Close()
	out, _, err := execParamMine(t, srv.URL+"/search", 20)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if *calls > 20 {
		t.Errorf("request nyata (%d) melebihi budget 20", *calls)
	}
	if out.Summary.Counters["truncated"] != 1 {
		t.Errorf("truncated harus tercatat saat budget habis")
	}
}

func TestParamMineUnstableNoFalsePositives(t *testing.T) {
	var n int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt64(&n, 1)
		// Timestamp per-request: baseline #1 ≠ baseline #2 → hanya sinyal
		// refleksi yang sah; server ini tidak merefleksikan apa pun.
		fmt.Fprintf(w, "page ts=%d", n)
	}))
	defer srv.Close()
	_, rows, err := execParamMine(t, srv.URL+"/p", 600)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(rows) != 0 {
		t.Errorf("endpoint tidak stabil tanpa refleksi tidak boleh menghasilkan kandidat: %v", rows)
	}
}

func TestParamMineCorpusNamesOnly(t *testing.T) {
	names, err := loadParamCorpus()
	if err != nil {
		t.Fatalf("loadParamCorpus: %v", err)
	}
	if len(names) < 500 {
		t.Fatalf("korpus terlalu kecil: %d nama", len(names))
	}
	pattern := regexp.MustCompile(`^[A-Za-z0-9_.\[\]-]{1,32}$`)
	for _, n := range names {
		if !pattern.MatchString(n) {
			t.Errorf("korpus memuat bukan-nama-murni: %q", n)
		}
	}
}
