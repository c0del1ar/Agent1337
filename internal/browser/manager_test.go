package browser

// Unit test tanpa Chromium: parsing settings, bound snapshot/refs, dan
// kontrak clock/TTL. Jalur rod (launch/tab) diuji e2e di root
// (browser_e2e_test.go, skip tanpa browser).

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"agent1337/internal/registry"
	"time"
)

func newTestManager(t *testing.T, settings map[string]string) *Manager {
	t.Helper()
	m := New(Options{
		ProfileRoot: t.TempDir(),
		SettingsFn: func(_ context.Context, key string) (string, bool) {
			v, ok := settings[key]
			return v, ok
		},
	})
	t.Cleanup(m.Shutdown)
	return m
}

func TestSettingStrUnquote(t *testing.T) {
	cases := map[string]string{
		`"true"`: "true", // JSON string quoted
		`true`:   "true", // JSON bool literal sebagai string mentah
		`15`:     "15",
		`"15"`:   "15",
		`plain`:  "plain",
		`"a\"b"`: `a"b`,
	}
	for raw, want := range cases {
		if got := settingStr(raw); got != want {
			t.Errorf("settingStr(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestSettingBoolDefaults(t *testing.T) {
	cases := []struct {
		val  string
		want bool
	}{
		{"true", true},
		{`"true"`, true},
		{"1", true},
		{"false", false},
		{"nonsense", false}, // parse gagal → default false
		{"", false},
	}
	for _, c := range cases {
		m := newTestManager(t, map[string]string{SettingHeadless: c.val})
		if got := m.settingBool(context.Background(), SettingHeadless, false); got != c.want {
			t.Errorf("settingBool(%q) = %v, want %v", c.val, got, c.want)
		}
	}
}

func TestIdleTTLBounds(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		val  string
		want time.Duration
	}{
		{"", idleTTLDefault},
		{"0", idleTTLDefault},   // <=0 → default
		{"-5", idleTTLDefault},  // <=0 → default
		{"abc", idleTTLDefault}, // parse gagal → default
		{"30", 30 * time.Minute},
		{`"45"`, 45 * time.Minute},
		{"500", idleTTLMax}, // > max → clamp
	}
	for _, c := range cases {
		m := newTestManager(t, map[string]string{SettingIdleTimeout: c.val})
		if got := m.idleTTL(ctx); got != c.want {
			t.Errorf("idleTTL(%q) = %v, want %v", c.val, got, c.want)
		}
	}
	m := newTestManager(t, nil)
	if got := m.idleTTL(ctx); got != idleTTLDefault {
		t.Errorf("idleTTL(nil settings) = %v, want %v", got, idleTTLDefault)
	}
}

func TestClampTimeout(t *testing.T) {
	cases := []struct{ v, min, max, def, want int }{
		{0, 1, 10, 5, 5},
		{-3, 1, 10, 5, 1},
		{99, 1, 10, 5, 10},
		{7, 1, 10, 5, 7},
	}
	for _, c := range cases {
		if got := clampTimeout(c.v, c.min, c.max, c.def); got != c.want {
			t.Errorf("clampTimeout(%d,%d,%d,%d) = %d, want %d", c.v, c.min, c.max, c.def, got, c.want)
		}
	}
}

func TestTruncateStrRuneSafe(t *testing.T) {
	s := "ééééé" // 5 rune, 10 byte
	got := truncateStr(s, 3)
	if want := "ééé…"; got != want {
		t.Errorf("truncateStr = %q, want %q", got, want)
	}
	if truncateStr("abc", 10) != "abc" {
		t.Error("string pendek harus utuh")
	}
}

func TestRefRe(t *testing.T) {
	ok := []string{"e1", "e12", "e999"}
	bad := []string{"", "E1", "e0", "e01", "eabc", "x1", "e1e"}
	for _, r := range ok {
		if !refRe.MatchString(r) {
			t.Errorf("ref %q harus valid", r)
		}
	}
	for _, r := range bad {
		if refRe.MatchString(r) {
			t.Errorf("ref %q harus ditolak", r)
		}
	}
}

func TestRenderSnapshotBoundsAndContent(t *testing.T) {
	out := snapOut{}
	for i := 1; i <= 50; i++ {
		out.Nodes = append(out.Nodes, snapEntry{D: 1, R: "textbox", N: fmt.Sprintf("Field %d", i), V: "value", Ref: fmt.Sprintf("e%d", i)})
	}
	out.Text = []string{"brief paragraph", "second paragraph"}

	snap := renderSnapshot("https://x.test/", "Form", out, 800)
	if snap.RefsTotal != 50 || snap.RefsShown == 50 {
		t.Fatalf("bound salah: shown=%d total=%d", snap.RefsShown, snap.RefsTotal)
	}
	if !snap.Truncated {
		t.Error("snapshot harus bertanda truncated")
	}
	if len(snap.Nodes) != snap.RefsShown {
		t.Errorf("Nodes != RefsShown: %d vs %d", len(snap.Nodes), snap.RefsShown)
	}
	if snap.Rendered == "" || !strings.Contains(snap.Rendered, "[e1]") {
		t.Error("rendered harus memuat baris ref")
	}

	// Budget besar: semua node tampil, tidak truncated, blok teks ada.
	snap2 := renderSnapshot("https://x.test/", "Form", out, 16000)
	if snap2.Truncated || snap2.RefsShown != 50 {
		t.Fatalf("budget besar: shown=%d truncated=%v", snap2.RefsShown, snap2.Truncated)
	}
	if !strings.Contains(snap2.Rendered, "--- text ---") || !strings.Contains(snap2.Rendered, "brief paragraph") {
		t.Error("blok teks halaman harus ikut ter-render")
	}
	if !strings.Contains(snap2.Rendered, `- [e1] textbox "Field 1" = "value"`) {
		t.Errorf("format baris salah:\n%s", snap2.Rendered[:200])
	}
}

func TestRenderSnapshotQuotesUntrustedNames(t *testing.T) {
	out := snapOut{Nodes: []snapEntry{
		{D: 0, R: "button", N: "evil \" quote", Ref: "e1"},
	}}
	snap := renderSnapshot("https://x.test/", "t", out, 8000)
	if !strings.Contains(snap.Rendered, `"evil \" quote"`) {
		t.Errorf("nama harus ter-quote aman: %s", snap.Rendered)
	}
}

func TestRefsFromDescribe(t *testing.T) {
	out := snapOut{Nodes: []snapEntry{
		{D: 0, R: "button", N: "Send report", Ref: "e1"},
		{D: 1, R: "textbox", N: "Title", V: "XSS", Ref: "e2"},
	}}
	refs := refsFrom(out)
	if refs["e1"] != `button "Send report"` {
		t.Errorf("desc e1 = %q", refs["e1"])
	}
	if refs["e2"] != `textbox "Title" = "XSS"` {
		t.Errorf("desc e2 = %q", refs["e2"])
	}
}

func TestSessionRefLifecycle(t *testing.T) {
	s := &session{refs: map[string]string{}}
	s.setRefs(map[string]string{"e1": `button "A"`})
	if _, err := s.resolveRef("e1"); err != nil {
		t.Fatalf("resolve e1: %v", err)
	}
	if _, err := s.resolveRef("e9"); err == nil {
		t.Fatal("ref tak dikenal harus error")
	}
	if _, err := s.resolveRef("evil"); err == nil {
		t.Fatal("ref tidak sesuai format harus error")
	}
	// Snapshot baru mengganti peta — ref lama mati jujur.
	s.setRefs(map[string]string{"e1": `textbox "B"`})
	s.clearRefs()
	if _, err := s.resolveRef("e1"); err == nil {
		t.Fatal("setelah clearRefs ref harus stale")
	}
}

func TestTakeAlertOnce(t *testing.T) {
	s := &session{}
	s.mu.Lock()
	s.alert = "validation failed"
	s.mu.Unlock()
	if got := s.takeAlert(); got != "validation failed" {
		t.Errorf("takeAlert = %q", got)
	}
	if got := s.takeAlert(); got != "" {
		t.Errorf("ambil kedua harus kosong, got %q", got)
	}
}

func TestSameURL(t *testing.T) {
	if !sameURL("https://x.test/a/", "https://x.test/a") {
		t.Error("trailing slash harus sama")
	}
	if sameURL("https://x.test/a", "https://x.test/b") {
		t.Error("path beda tidak boleh sama")
	}
}

func TestNormalizeNavURL(t *testing.T) {
	if _, err := normalizeNavURL("javascript:alert(1)"); err == nil {
		t.Error("javascript: harus ditolak")
	}
	if _, err := normalizeNavURL("file:///etc/passwd"); err == nil {
		t.Error("file: harus ditolak")
	}
	if _, err := normalizeNavURL(""); err == nil {
		t.Error("url kosong harus ditolak")
	}
	if u, err := normalizeNavURL("about:blank"); err != nil || u != "about:blank" {
		t.Errorf("about:blank: %q, %v", u, err)
	}
	u, err := normalizeNavURL("  https://bugcrowd.com/engagements/x  ")
	if err != nil || u != "https://bugcrowd.com/engagements/x" {
		t.Errorf("normalisasi: %q, %v", u, err)
	}
}

func TestReapOnceNoSessionsNoPanic(t *testing.T) {
	m := newTestManager(t, nil)
	m.reapOnce() // browser nil, sessions kosong — tidak boleh panic/close apa pun
}

func TestParseCookieHeader(t *testing.T) {
	pairs := parseCookieHeader("sess=abc123; theme=dark; token=ab==; junk; =bad")
	if len(pairs) != 3 {
		t.Fatalf("pairs = %v, want 3", pairs)
	}
	want := [][2]string{{"sess", "abc123"}, {"theme", "dark"}, {"token", "ab=="}}
	for i, p := range pairs {
		if p != want[i] {
			t.Errorf("pair %d = %v, want %v", i, p, want[i])
		}
	}
}

func TestOpenRejectsNonCookieAuthKind(t *testing.T) {
	// Validasi auth terjadi SEBELUM browser diluncurkan — jadi test ini
	// jalan tanpa Chromium. bearer/header ditolak jujur (§9: cookies only).
	m := newTestManager(t, nil)
	_, err := m.Open(context.Background(), "conv-x", registry.BrowserOpenOpts{
		Auth: &registry.AuthHeader{Name: "Authorization", Value: "Bearer secret"},
	})
	if err == nil || !strings.Contains(err.Error(), "cookie") {
		t.Fatalf("bearer harus ditolak dengan pesan cookie/login-window, got %v", err)
	}
}
