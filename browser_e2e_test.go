package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"agent1337/internal/browser"
	"agent1337/internal/gateway"
	"agent1337/internal/programs"
	"agent1337/internal/registry"
)

// formPage halaman uji: heading, form POST, teks brief — mirror bentuk
// form laporan platform (title + body + submit) tanpa menyentuh jaringan
// eksternal.
const formPage = `<html><head><title>Engagement Form</title></head><body>
<h1>Submit a report</h1>
<form method="POST" action="/submit">
<label for="t">Title</label><input id="t" name="title" placeholder="Title">
<label for="b">Body</label><textarea id="b" name="body"></textarea>
<button type="submit">Send report</button>
</form>
<p>This is the engagement brief text.</p>
</body></html>`

// newFormServer server uji form: hitung POST + tangkap title terkirim.
func newFormServer(t *testing.T) (*httptest.Server, *int64, *atomic.Value) {
	t.Helper()
	var posted int64
	var postedTitle atomic.Value
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, formPage)
	})
	mux.HandleFunc("/submit", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt64(&posted, 1)
		postedTitle.Store(r.FormValue("title"))
		fmt.Fprintf(w, `<html><head><title>OK</title></head><body><h1>Report submitted: %s</h1></body></html>`, r.FormValue("title"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &posted, &postedTitle
}

// newBrowserE2E menyiapkan app + browser manager dengan wiring produksi
// (gw.SetBrowserProvider → Extra injection; profil dir di temp test).
// Headless dipaksa true untuk test — headed butuh display. binaryPath
// kosong = auto; terisi = pin browser.binary (dipakai test firefox).
func newBrowserE2E(t *testing.T, binaryPath string) (*App, *gateway.Gateway, *browser.Manager, string, string) {
	t.Helper()
	app, db, _, gw, _ := newE2EApp(t)
	if err := db.SetSetting(context.Background(), "browser.headless", "true"); err != nil {
		t.Fatalf("set headless: %v", err)
	}
	if binaryPath != "" {
		if err := db.SetSetting(context.Background(), "browser.binary", fmt.Sprintf("%q", binaryPath)); err != nil {
			t.Fatalf("set binary: %v", err)
		}
	}
	entry, err := app.workspaceAddPath(t.TempDir())
	if err != nil {
		t.Fatalf("workspaceAddPath: %v", err)
	}
	conv, err := app.ConversationCreate(entry.ID)
	if err != nil {
		t.Fatalf("ConversationCreate: %v", err)
	}
	profileParent, err := os.MkdirTemp("", "agent1337-browser-e2e-*")
	if err != nil {
		t.Fatalf("mkdirtemp browser-profile: %v", err)
	}
	mgr := browser.New(browser.Options{
		ProfileRoot: filepath.Join(profileParent, "browser-profile"),
		Logger:      slog.Default(),
		SettingsFn: func(ctx context.Context, key string) (string, bool) {
			v, ok, err := db.GetSetting(ctx, key)
			if err != nil {
				return "", false
			}
			return v, ok
		},
	})
	gw.SetBrowserProvider(mgr)
	t.Cleanup(func() {
		mgr.Shutdown()
		// Chromium helper/crashpad processes may still hold profile files briefly after Browser.close.
		for i := 0; i < 20; i++ {
			if os.RemoveAll(profileParent) == nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		_ = os.RemoveAll(profileParent)
	})
	return app, gw, mgr, conv.ID, entry.ID
}

// nopEmitter untuk panggilan tool.Run langsung di luar gateway.
type nopEmitterE2E struct{}

func (nopEmitterE2E) Log(string, string)    {}
func (nopEmitterE2E) Counter(string, int64) {}
func (nopEmitterE2E) Progress(int64, int64) {}
func (nopEmitterE2E) Row(registry.Row)      {}

// findRef ambil ref pertama untuk role tertentu dari rendered snapshot.
func findRef(t *testing.T, rendered, role string) string {
	t.Helper()
	re := regexp.MustCompile(`\[e(\d+)\] ` + regexp.QuoteMeta(role))
	m := re.FindStringSubmatch(rendered)
	if m == nil {
		return ""
	}
	return "e" + m[1]
}

// approveAndRun setujui task ber-gate lalu tunggu terminal — dipakai
// browser_type/browser_click (RiskHigh) di jalur e2e. Task failed tidak
// hanya dilaporkan: detail error di summary Notes ikut ter-cetak supaya
// diagnosis driver cepat.
func approveAndRun(t *testing.T, app *App, taskID string) {
	t.Helper()
	if err := app.tasks.Approve(taskID); err != nil {
		t.Fatalf("approve %s: %v", taskID, err)
	}
	deadline := time.After(45 * time.Second)
	for {
		row, err := app.db.GetTask(context.Background(), taskID)
		if err != nil {
			t.Fatalf("GetTask: %v", err)
		}
		switch row.Status {
		case "completed", "completed_with_errors":
			return
		case "failed", "canceled":
			spec, _, serr := app.gateway.TaskSummary(context.Background(), taskID)
			reason := ""
			if serr == nil {
				reason = strings.Join(spec.Notes, " | ")
			}
			t.Fatalf("task %s berakhir %s: %s", taskID, row.Status, reason)
		}
		select {
		case <-deadline:
			t.Fatalf("task %s timeout (status %s)", taskID, row.Status)
		case <-time.After(25 * time.Millisecond):
		}
	}
}

// browserReportFlow alur laporan penuh, identik untuk kedua keluarga
// driver (CDP & BiDi lewat kontrak tabHandle yang sama): open → snapshot
// refs → type ×2 (gate→approve) → click submit (gate→approve) → POST
// terkirim sekali → UI membuktikan.
func browserReportFlow(t *testing.T, app *App, exec func(tool string, args map[string]any) gateway.Result, mgr *browser.Manager, conv, srvURL string, posted *int64, postedTitle *atomic.Value) {
	t.Helper()

	// 1) open + navigate: utility medium — jalan langsung tanpa gate.
	res := exec("browser_open", map[string]any{"url": srvURL + "/"})
	if res.Status != "ok" || res.Summary == nil {
		t.Fatalf("browser_open rejected: %+v", res)
	}

	// 2) snapshot: refs textbox ×2 + button + teks brief.
	snap := exec("browser_snapshot", nil)
	if snap.Status != "ok" || snap.Summary == nil {
		t.Fatalf("browser_snapshot rejected: %+v", snap)
	}
	rendered, _ := snap.Summary.Fields["snapshot"].(string)
	if !strings.Contains(rendered, "Submit a report") || !strings.Contains(rendered, "engagement brief") {
		t.Fatalf("snapshot tidak memuat konten halaman:\n%s", rendered)
	}
	textboxes := regexp.MustCompile(`\[e(\d+)\] textbox`).FindAllStringSubmatch(rendered, 2)
	if len(textboxes) < 2 {
		t.Fatalf("dua textbox tidak ketemu:\n%s", rendered)
	}
	titleRef, bodyRef := "e"+textboxes[0][1], "e"+textboxes[1][1]
	submitMatches := regexp.MustCompile(`\[e(\d+)\] button "Send report"`).FindAllStringSubmatch(rendered, 1)
	if len(submitMatches) == 0 {
		t.Fatalf("submit button tidak ketemu:\n%s", rendered)
	}
	submitRef := "e" + submitMatches[0][1]

	// 3) type title: RiskHigh → parkir pending_confirmation, approve, jalan.
	res = exec("browser_type", map[string]any{"ref": titleRef, "text": "XSS in profile bio"})
	if res.Status != "pending_confirmation" {
		t.Fatalf("browser_type harus parkir, got %+v", res)
	}
	approveAndRun(t, app, res.TaskID)

	// 4) type body (parkir lagi — tiap aksi ber-gate di standard mode).
	res = exec("browser_type", map[string]any{"ref": bodyRef, "text": "1. go to profile\n2. inject <img>"})
	if res.Status != "pending_confirmation" {
		t.Fatalf("browser_type body harus parkir, got %+v", res)
	}
	approveAndRun(t, app, res.TaskID)

	// 5) klik submit: parkir → approve → form terkirim sekali.
	res = exec("browser_click", map[string]any{"ref": submitRef, "expect": "Send report button"})
	if res.Status != "pending_confirmation" {
		t.Fatalf("browser_click harus parkir, got %+v", res)
	}
	approveAndRun(t, app, res.TaskID)

	if got := atomic.LoadInt64(posted); got != 1 {
		t.Fatalf("server menerima %d POST, want 1", got)
	}
	if title, _ := postedTitle.Load().(string); title != "XSS in profile bio" {
		t.Fatalf("title terkirim = %q", title)
	}

	// 6) halaman hasil: snapshot sesudah click membuktikan efek di UI.
	snap2, err := mgr.Snapshot(context.Background(), conv, 8000)
	if err != nil {
		t.Fatalf("snapshot akhir: %v", err)
	}
	if !strings.Contains(snap2.Rendered, "Report submitted: XSS in profile bio") {
		t.Fatalf("halaman hasil tidak membuktikan submit:\n%s", snap2.Rendered)
	}

	// 7) close: jalur bersih; open ulang sesudahnya jalan lagi (profil persisten).
	if res := exec("browser_close", nil); res.Status != "ok" {
		t.Fatalf("browser_close: %+v", res)
	}
	if res := exec("browser_open", nil); res.Status != "ok" {
		t.Fatalf("open ulang: %+v", res)
	}
}

// findDetectedFamily browser pertama keluarga tertentu dari deteksi —
// dipakai test untuk pin binary per keluarga.
func findDetectedFamily(t *testing.T, f browser.Family) string {
	t.Helper()
	for _, d := range browser.Detect() {
		if d.Family == f {
			return d.Path
		}
	}
	return ""
}

// TestE2EBrowserReportFlow (keluarga chromium — CDP/go-rod): alur
// laporan penuh di atas driver_cdp.
func TestE2EBrowserReportFlow(t *testing.T) {
	if _, err := findChromiumForTest(); err != nil {
		t.Skipf("Chromium tidak tersedia: %v", err)
	}
	srv, posted, postedTitle := newFormServer(t)
	app, gw, mgr, conv, _ := newBrowserE2E(t, "")
	exec := func(tool string, args map[string]any) gateway.Result {
		return gw.Execute(context.Background(), tool, args, conv, nil)
	}
	browserReportFlow(t, app, exec, mgr, conv, srv.URL, posted, postedTitle)
}

// TestE2EBrowserFirefoxReportFlow (keluarga firefox — WebDriver BiDi):
// alur laporan yang SAMA di atas driver_bidi, dengan binary dipin ke
// Firefox-family terpasang.
func TestE2EBrowserFirefoxReportFlow(t *testing.T) {
	firefoxBin := findDetectedFamily(t, browser.FamilyFirefox)
	if firefoxBin == "" {
		t.Skip("tidak ada browser firefox-family terpasang")
	}
	srv, posted, postedTitle := newFormServer(t)
	app, gw, mgr, conv, _ := newBrowserE2E(t, firefoxBin)
	exec := func(tool string, args map[string]any) gateway.Result {
		return gw.Execute(context.Background(), tool, args, conv, nil)
	}
	browserReportFlow(t, app, exec, mgr, conv, srv.URL, posted, postedTitle)
}

// TestE2EBrowserStaleRef: navigasi mengganti dokumen — ref lama mati
// JUJUR: task ber-gate disetujui lalu GAGAL dengan pesan "stale/snapshot
// ulang" di summary, sesi tetap hidup, snapshot ulang memulihkan.
func TestE2EBrowserStaleRef(t *testing.T) {
	if _, err := findChromiumForTest(); err != nil {
		t.Skipf("Chromium tidak tersedia: %v", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/p1", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body><button id="a">One</button></body></html>`)
	})
	mux.HandleFunc("/p2", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body><button id="b">Two</button></body></html>`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	app, gw, mgr, conv, _ := newBrowserE2E(t, "")
	exec := func(tool string, args map[string]any) gateway.Result {
		return gw.Execute(context.Background(), tool, args, conv, nil)
	}

	if res := exec("browser_open", map[string]any{"url": srv.URL + "/p1"}); res.Status != "ok" {
		t.Fatalf("open: %+v", res)
	}
	snap := exec("browser_snapshot", nil)
	if snap.Status != "ok" || snap.Summary == nil {
		t.Fatalf("snapshot rejected: %+v", snap)
	}
	rendered, _ := snap.Summary.Fields["snapshot"].(string)
	ref := findRef(t, rendered, "button")
	if ref == "" {
		t.Fatalf("button tidak ketemu:\n%s", rendered)
	}

	if res := exec("browser_navigate", map[string]any{"url": srv.URL + "/p2"}); res.Status != "ok" {
		t.Fatalf("navigate: %+v", res)
	}
	res := exec("browser_click", map[string]any{"ref": ref, "expect": "One"})
	if res.Status != "pending_confirmation" {
		t.Fatalf("stale click tetap parkir (gate dari params), got %+v", res)
	}
	if err := app.tasks.Approve(res.TaskID); err != nil {
		t.Fatalf("approve: %v", err)
	}
	// Tunggu terminal FAILED — waitTerminal menolak failed, jadi poll
	// manual di sini.
	deadline := time.After(30 * time.Second)
	for {
		row, err := app.db.GetTask(context.Background(), res.TaskID)
		if err != nil {
			t.Fatalf("GetTask: %v", err)
		}
		switch row.Status {
		case "failed":
			spec, _, serr := gw.TaskSummary(context.Background(), res.TaskID)
			if serr != nil {
				t.Fatalf("TaskSummary: %v", serr)
			}
			joined := strings.Join(spec.Notes, "\n")
			// Dua varian pesan jujur: map ref sudah dibersihkan navigasi
			// ("tidak ada di snapshot terakhir") atau elemen hilang
			// ("stale"). Keduanya memerintah snapshot ulang.
			if !strings.Contains(joined, "re-snapshot") && !strings.Contains(joined, "stale") {
				t.Fatalf("summary tidak menjelaskan stale: %q", joined)
			}
			// Sesi tetap hidup: snapshot ulang memulihkan.
			snap2, serr := mgr.Snapshot(context.Background(), conv, 8000)
			if serr != nil {
				t.Fatalf("snapshot recovery: %v", serr)
			}
			if !strings.Contains(snap2.Rendered, "Two") {
				t.Fatalf("halaman p2 tidak terbaca:\n%s", snap2.Rendered)
			}
			return
		case "completed", "completed_with_errors", "canceled":
			t.Fatalf("stale click seharusnya gagal, status = %s", row.Status)
		}
		select {
		case <-deadline:
			t.Fatalf("task stale timeout (status %s)", row.Status)
		case <-time.After(25 * time.Millisecond):
		}
	}
}

// TestE2EBrowserNoWiring: tanpa provider (dev/test tanpa wiring), tool
// browser_ menolak jujur — tidak mengarang sesi.
func TestE2EBrowserNoWiring(t *testing.T) {
	newE2EApp(t) // gateway TANPA SetBrowserProvider
	tool, ok := registry.Get("browser_open")
	if !ok {
		t.Fatal("browser_open harus terdaftar")
	}
	_, err := tool.Run(context.Background(), registry.Input{
		Params: map[string]any{},
		Extra:  map[string]any{"workspace_path": "x"},
	}, nopEmitterE2E{})
	if err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("tanpa wiring harus error jujur, got %v", err)
	}
}

// TestE2EBrowserAuthProfileCookie: skenario dari lapangan — user mendaftar
// Auth Profile (kind cookie) di panel Scope proyek, lalu browser_open
// dengan auth_profile harus replay cookie itu: request PERTAMA ke target
// sudah terautentikasi. Auth profile dipakai berdampingan dengan sesi
// login platform: cookie TIDAK dipasang di host platform.
func TestE2EBrowserAuthProfileCookie(t *testing.T) {
	if _, err := findChromiumForTest(); err != nil {
		t.Skipf("Chromium tidak tersedia: %v", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/whoami", func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie("sess")
		if err != nil || c.Value == "" {
			fmt.Fprint(w, `<html><body>anonymous</body></html>`)
			return
		}
		fmt.Fprintf(w, `<html><body>session=%s</body></html>`, c.Value)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	app, gw, mgr, conv, projID := newBrowserE2E(t, "")
	if err := app.AuthProfilesSave(projID, []programs.AuthProfile{
		{Alias: "tgt-session", Kind: "cookie", Value: "sess=abc123"},
	}); err != nil {
		t.Fatalf("AuthProfilesSave: %v", err)
	}

	exec := func(tool string, args map[string]any) gateway.Result {
		return gw.Execute(context.Background(), tool, args, conv, nil)
	}
	res := exec("browser_open", map[string]any{"url": srv.URL + "/whoami", "auth_profile": "tgt-session"})
	if res.Status != "pending_confirmation" {
		t.Fatalf("browser_open dengan auth profile harus parkir (gate sesi terautentikasi), got %+v", res)
	}
	approveAndRun(t, app, res.TaskID)

	snap, err := mgr.Snapshot(context.Background(), conv, 8000)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if !strings.Contains(snap.Rendered, "session=abc123") {
		t.Fatalf("cookie auth profile tidak ter-replay:\n%s", snap.Rendered)
	}

	// Navigasi berikutnya mewarisi binding yang sama (sesi, bukan sekali).
	res = exec("browser_navigate", map[string]any{"url": srv.URL + "/whoami"})
	if res.Status != "ok" {
		t.Fatalf("navigate: %+v", res)
	}
	snap, err = mgr.Snapshot(context.Background(), conv, 8000)
	if err != nil {
		t.Fatalf("snapshot 2: %v", err)
	}
	if !strings.Contains(snap.Rendered, "session=abc123") {
		t.Fatalf("cookie hilang setelah navigasi:\n%s", snap.Rendered)
	}
}

// Varian firefox (BiDi storage.setCookies) — skenario sama.
func TestE2EBrowserAuthProfileCookieFirefox(t *testing.T) {
	firefoxBin := findDetectedFamily(t, browser.FamilyFirefox)
	if firefoxBin == "" {
		t.Skip("tidak ada browser firefox-family terpasang")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/whoami", func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie("sess")
		if err != nil || c.Value == "" {
			fmt.Fprint(w, `<html><body>anonymous</body></html>`)
			return
		}
		fmt.Fprintf(w, `<html><body>session=%s</body></html>`, c.Value)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	app, gw, mgr, conv, projID := newBrowserE2E(t, firefoxBin)
	if err := app.AuthProfilesSave(projID, []programs.AuthProfile{
		{Alias: "tgt-session", Kind: "cookie", Value: "sess=abc123"},
	}); err != nil {
		t.Fatalf("AuthProfilesSave: %v", err)
	}

	exec := func(tool string, args map[string]any) gateway.Result {
		return gw.Execute(context.Background(), tool, args, conv, nil)
	}
	res := exec("browser_open", map[string]any{"url": srv.URL + "/whoami", "auth_profile": "tgt-session"})
	if res.Status != "pending_confirmation" {
		t.Fatalf("browser_open harus parkir, got %+v", res)
	}
	approveAndRun(t, app, res.TaskID)

	snap, err := mgr.Snapshot(context.Background(), conv, 8000)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if !strings.Contains(snap.Rendered, "session=abc123") {
		t.Fatalf("cookie BiDi tidak ter-replay:\n%s", snap.Rendered)
	}
}
