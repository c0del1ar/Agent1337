package tools

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agent1337/internal/registry"
)

// fuzzFixture: 200 untuk path terpilih, 404 "not found" untuk lainnya.
func fuzzFixture(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/admin":
			fmt.Fprint(w, "<html>admin panel</html>")
		case "/login":
			fmt.Fprint(w, "<html>sign in</html>")
		case "/api":
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, "forbidden")
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, "not found")
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func fuzzRun(t *testing.T, srvURL string, params map[string]any) (registry.Output, *collectEmitter, string) {
	t.Helper()
	workdir := t.TempDir()
	full := map[string]any{"targets": []string{srvURL}, "wordlist": "small", "timeout_ms": int64(3000), "concurrency": int64(4)}
	for k, v := range params {
		full[k] = v
	}
	em := &collectEmitter{}
	out, err := WebFuzz().Run(context.Background(), registry.Input{
		TaskID: "t_fuzz", Params: full, Workdir: workdir,
	}, em)
	if err != nil {
		t.Fatalf("run web_fuzz: %v", err)
	}
	return out, em, workdir
}

func fuzzTargets(em *collectEmitter) []string {
	var out []string
	for _, r := range em.rows {
		out = append(out, r.Target)
	}
	return out
}

func TestWebFuzzFindsKnownPaths(t *testing.T) {
	srv := fuzzFixture(t)
	out, em, workdir := fuzzRun(t, srv.URL, nil)

	got := fuzzTargets(em)
	for _, want := range []string{srv.URL + "/admin", srv.URL + "/login"} {
		if !listHas(got, want) {
			t.Errorf("path ditemukan %v, kurang %q", got, want)
		}
	}
	if listHas(got, srv.URL+"/robots.txt") {
		t.Errorf("robots.txt seharusnya 404, tapi dilaporkan: %v", got)
	}
	if out.Summary.Counters["found"] != 3 { // admin, login, api(403)
		t.Errorf("found = %d, want 3 (admin, login, api-403); rows=%v", out.Summary.Counters["found"], got)
	}

	// Artifact harus ada dan isinya konsisten.
	body, err := os.ReadFile(filepath.Join(workdir, "fuzz-report.txt"))
	if err != nil {
		t.Fatalf("artifact fuzz-report.txt: %v", err)
	}
	if !strings.Contains(string(body), "/admin") || !strings.Contains(string(body), "200") {
		t.Errorf("isi artifact tidak memuat temuan: %s", body)
	}
	if len(out.Artifacts) != 2 {
		t.Errorf("Artifacts = %v, want fuzz-report.txt + .jsonl", out.Artifacts)
	}
}

// TestWebFuzzSoft404 adalah pembeda utama: server yang mengembalikan 200
// untuk semua path harus menghasilkan found=0, bukan "semua ditemukan".
func TestWebFuzzSoft404(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "<html>same page for everything</html>")
	}))
	t.Cleanup(srv.Close)

	out, em, _ := fuzzRun(t, srv.URL, nil)

	if len(em.rows) != 0 {
		t.Errorf("soft-404: harus 0 temuan, dapat %d: %v", len(em.rows), fuzzTargets(em))
	}
	if out.Summary.Counters["found"] != 0 {
		t.Errorf("found = %d, want 0", out.Summary.Counters["found"])
	}
	if out.Summary.Counters["soft_404"] == 0 {
		t.Error("counter soft_404 harus > 0 saat server 200-for-everything")
	}
}

func TestWebFuzzStatusFilter(t *testing.T) {
	srv := fuzzFixture(t)

	// Default filter sudah memuat 403 → /api ditemukan.
	_, em, _ := fuzzRun(t, srv.URL, nil)
	if !listHas(fuzzTargets(em), srv.URL+"/api") {
		t.Error("403 harus lolos dengan status_filter default")
	}

	// Filter ketat hanya 200 → /api (403) tidak lagi dilaporkan.
	_, em2, _ := fuzzRun(t, srv.URL, map[string]any{"status_filter": "200"})
	if listHas(fuzzTargets(em2), srv.URL+"/api") {
		t.Error("403 tidak boleh lolos saat status_filter=200")
	}
	if !listHas(fuzzTargets(em2), srv.URL+"/admin") {
		t.Error("200 tetap harus ditemukan")
	}
}

func TestWebFuzzMatchSizeFilter(t *testing.T) {
	srv := fuzzFixture(t)
	// Panjang body /admin = len("<html>admin panel</html>") = 24.
	_, em, _ := fuzzRun(t, srv.URL, map[string]any{"match_size": int64(24)})
	got := fuzzTargets(em)
	if !listHas(got, srv.URL+"/admin") {
		t.Errorf("match_size=24 harus menemukan /admin, got %v", got)
	}
	if listHas(got, srv.URL+"/login") {
		t.Errorf("match_size=24 harus menyaring /login, got %v", got)
	}
}

func TestWebFuzzBasePathAndExtensions(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/app/admin.php":
			fmt.Fprint(w, "found php")
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, "nf")
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	_, em, _ := fuzzRun(t, srv.URL, map[string]any{
		"base_path":  "/app",
		"extensions": ".php",
	})
	if !listHas(fuzzTargets(em), srv.URL+"/app/admin.php") {
		t.Errorf("base_path+extensions tidak menemukan /app/admin.php, got %v", fuzzTargets(em))
	}
}

func TestWebFuzzMaxRequestsTruncates(t *testing.T) {
	srv := fuzzFixture(t)
	out, _, _ := fuzzRun(t, srv.URL, map[string]any{"max_requests": int64(2)})
	if out.Summary.Counters["requests"] > 2 {
		t.Errorf("requests = %d, harus ≤ max_requests=2", out.Summary.Counters["requests"])
	}
	if out.Summary.Counters["requests"] == 0 {
		t.Error("requests harus > 0")
	}
	var noted bool
	for _, n := range out.Summary.Notes {
		if strings.Contains(n, "max_requests") {
			noted = true
		}
	}
	if !noted {
		t.Errorf("Summary.Notes harus menyebut truncation; dapat %v", out.Summary.Notes)
	}
}

func TestWebFuzzRespectsCancel(t *testing.T) {
	srv := fuzzFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := WebFuzz().Run(ctx, registry.Input{
		TaskID: "t_cancel",
		Params: map[string]any{
			"targets": []string{srv.URL}, "wordlist": "default",
			"timeout_ms": int64(2000), "concurrency": int64(4),
		},
		Workdir: t.TempDir(),
	}, &collectEmitter{})
	// Kalibrasi memakai ctx yang sudah dibatalkan → error, bukan panic/hang.
	if err == nil {
		t.Fatal("ctx dibatalkan seharusnya menghasilkan error")
	}
}

func TestWebFuzzRejectsBadStatusFilter(t *testing.T) {
	srv := fuzzFixture(t)
	_, err := WebFuzz().Run(context.Background(), registry.Input{
		TaskID: "t_bad",
		Params: map[string]any{
			"targets": []string{srv.URL}, "wordlist": "small",
			"status_filter": "not-a-code",
		},
		Workdir: t.TempDir(),
	}, &collectEmitter{})
	if err == nil {
		t.Fatal("status_filter tidak valid harus ditolak")
	}
}

func TestJoinFuzzURL(t *testing.T) {
	cases := []struct{ base, prefix, word, ext, want string }{
		{"http://a.example", "", "admin", "", "http://a.example/admin"},
		{"http://a.example/", "", "admin", "", "http://a.example/admin"},
		{"http://a.example/app", "", "admin", "", "http://a.example/app/admin"},
		{"http://a.example", "/app/", "admin", ".php", "http://a.example/app/admin.php"},
		{"http://a.example/x/", "/", "/admin/", "", "http://a.example/x/admin"},
		{"https://a.example:8440", "", "a/b", "", "https://a.example:8440/a/b"},
	}
	for _, c := range cases {
		if got := joinFuzzURL(c.base, c.prefix, c.word, c.ext); got != c.want {
			t.Errorf("joinFuzzURL(%q,%q,%q,%q) = %q, want %q", c.base, c.prefix, c.word, c.ext, got, c.want)
		}
	}
}

func TestParseStatusFilter(t *testing.T) {
	m, all, err := parseStatusFilter("200,204")
	if err != nil || all || !m[200] || !m[204] || m[404] {
		t.Errorf("parseStatusFilter(200,204) = %v all=%v err=%v", m, all, err)
	}
	if _, all, err := parseStatusFilter("all"); err != nil || !all {
		t.Errorf("parseStatusFilter(all) all=%v err=%v", all, err)
	}
	for _, bad := range []string{"", "abc", "99", "600", ",,,"} {
		if _, _, err := parseStatusFilter(bad); err == nil {
			t.Errorf("parseStatusFilter(%q) seharusnya error", bad)
		}
	}
}

func TestParseExtensions(t *testing.T) {
	if got := parseExtensions(".php, html,,.js"); len(got) != 3 || got[0] != ".php" || got[1] != ".html" || got[2] != ".js" {
		t.Errorf("parseExtensions = %v", got)
	}
	if got := parseExtensions("  "); got != nil {
		t.Errorf("parseExtensions kosong harus nil, got %v", got)
	}
	if got := parseExtensions("../evil"); got != nil {
		t.Errorf("path traversal harus ditolak, got %v", got)
	}
}

func TestLoadPathWordlist(t *testing.T) {
	small, err := loadPathWordlist("small")
	if err != nil || len(small) == 0 {
		t.Fatalf("loadPathWordlist(small) = %d, %v", len(small), err)
	}
	def, err := loadPathWordlist("default")
	if err != nil {
		t.Fatalf("loadPathWordlist(default): %v", err)
	}
	if len(def) <= len(small) {
		t.Errorf("default (%d) harus lebih besar dari small (%d)", len(def), len(small))
	}
	// Tidak ada duplikat dan tidak ada entri kosong/komentar.
	seen := map[string]bool{}
	for _, w := range def {
		if w == "" || strings.HasPrefix(w, "#") {
			t.Errorf("entri wordlist tidak valid: %q", w)
		}
		if seen[w] {
			t.Errorf("duplikat di wordlist: %q", w)
		}
		seen[w] = true
	}
	if _, err := loadPathWordlist("tidak-ada"); err == nil {
		t.Error("wordlist tak dikenal harus ditolak")
	}
	//("../../etc/passwd") harus tetap ada untuk memastikan tidak ada
	//('../../../etc/passwd' di sanitasi sebelum dipakai.
	if !listHas(def, ".env") {
		t.Error("wordlist default harus memuat .env")
	}
}

func TestWebFuzzToolManifest(t *testing.T) {
	tool := WebFuzz()
	if tool.Name != "web_fuzz" || tool.Kind != registry.KindScanner {
		t.Errorf("manifest salah: %s/%s", tool.Name, tool.Kind)
	}
	if tool.MitreID == "" {
		t.Error("MitreID wajib diisi (purple layer)")
	}
	// Checklist 03-TOOLS §7: param numerik wajib punya batas; string/enum
	// divalidasi di dalam Run, bukan lewat Min/Max.
	for _, p := range tool.Params {
		if p.Type == registry.ParamEnum && len(p.Enum) == 0 {
			t.Errorf("param %s enum tanpa opsi", p.Name)
		}
		switch p.Type {
		case registry.ParamBool, registry.ParamString, registry.ParamEnum, registry.ParamURL:
			continue
		}
		if p.Min == nil || p.Max == nil {
			t.Errorf("param %s (%s) tanpa Min/Max", p.Name, p.Type)
		}
	}
}

func listHas(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

var _ = time.Second
