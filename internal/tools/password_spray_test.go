package tools

// password_spray (ticket #81): fixture JSON auth endpoint — valid pair,
// lockout setelah N attempt gagal, combo cap, redaksi password.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"agent1337/internal/registry"
)

// sprayFixture JSON auth endpoint: valid pair dari file list; lockout
// setelah `lockAfter` attempt gagal (body berisi marker "locked").
func sprayFixture(t *testing.T, validUser, validPass string, lockAfter int64) *httptest.Server {
	t.Helper()
	var attempts atomic.Int64
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		// Endpoint JSON nyata: kredensial dari POST body.
		var creds struct {
			User string `json:"u"`
			Pass string `json:"p"`
		}
		_ = json.NewDecoder(r.Body).Decode(&creds)
		user, pass := creds.User, creds.Pass
		if user == validUser && pass == validPass {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true,"page":"dashboard"}`))
			return
		}
		if lockAfter > 0 && n >= lockAfter {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"account locked"}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad credentials"}`))
	}))
}

func sprayRun(t *testing.T, srvURL string, params map[string]any) (registry.Output, *wrapCollector) {
	t.Helper()
	dir := t.TempDir()
	users := filepath.Join(dir, "users.txt")
	passes := filepath.Join(dir, "pass.txt")
	if err := os.WriteFile(users, []byte(strings.Join([]string{"alice", "bob", "carol"}, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(passes, []byte(strings.Join([]string{"Summer2024!", "Winter2024!", "Spring2025!"}, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if params == nil {
		params = map[string]any{}
	}
	params["login_url"] = []string{srvURL}
	params["users"] = users
	params["passwords"] = passes
	ev := &wrapCollector{}
	out, err := PasswordSpray().Run(context.Background(), registry.Input{
		TaskID: "t_spray", Workdir: dir, Params: params,
	}, ev)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return out, ev
}

func TestPasswordSprayFindsValidPair(t *testing.T) {
	srv := sprayFixture(t, "bob", "Summer2024!", 0)
	tpl := `{"u":"{{user}}","p":"{{pass}}"}`
	// Fixture membaca u/p dari POST body JSON (bentuk produksi).
	out, ev := sprayRun(t, srv.URL+"/login", map[string]any{
		"body_template": tpl, "success_marker": "dashboard",
		"interval_ms": int64(0), "timeout_ms": int64(60000),
	})
	if out.Summary.Counters["found"] != 1 {
		t.Fatalf("found = %d, ingin 1: %v", out.Summary.Counters["found"], out.Summary.Counters)
	}
	if len(ev.rows) != 1 || ev.rows[0].State != "exploitable" {
		t.Fatalf("rows salah: %+v", ev.rows)
	}
	detail := ev.rows[0].Detail
	if !strings.Contains(detail, "bob") {
		t.Errorf("proof harus menyebut user: %s", detail)
	}
	if strings.Contains(detail, "Summer2024!") {
		t.Errorf("password TIDAK BOLEH masuk konteks model: %s", detail)
	}
	var extra map[string]any
	_ = jsonUnmarshalExtra(ev.rows[0].Extra, &extra)
	if extra["password"] != "Summ…" {
		t.Errorf("password direaksi salah: %v", extra["password"])
	}
}

func TestPasswordSprayLockoutStopsSweep(t *testing.T) {
	// Lockout pada attempt ke-4: sweep berhenti, row/note eksplisit.
	srv := sprayFixture(t, "nobody", "nomatch", 4)
	out, ev := sprayRun(t, srv.URL+"/login?u={{user}}&p={{pass}}", map[string]any{
		"body_template": `{"u":"{{user}}","p":"{{pass}}"}`,
		"interval_ms":   int64(0), "timeout_ms": int64(60000),
	})
	if out.Summary.Counters["lockouts"] != 1 {
		t.Fatalf("lockouts = %d, ingin 1: %v", out.Summary.Counters["lockouts"], out.Summary.Counters)
	}
	if out.Summary.Counters["attempts"] > 5 {
		t.Errorf("sweep tidak berhenti saat lockout: %v", out.Summary.Counters)
	}
	joined := strings.Join(out.Summary.Notes, " ")
	if !strings.Contains(joined, "LOCKOUT") || !strings.Contains(joined, "dihentikan") {
		t.Errorf("note lockout harus eksplisit: %v", out.Summary.Notes)
	}
	// Row discovered untuk lockout (event), bukan exploitable.
	foundExploitable := false
	for _, r := range ev.rows {
		if r.State == "exploitable" {
			foundExploitable = true
		}
	}
	if foundExploitable {
		t.Error("tidak ada kredensial valid — tidak boleh ada exploitable")
	}
}

func TestPasswordSprayComboCapRefused(t *testing.T) {
	srv := sprayFixture(t, "x", "y", 0)
	// 30 users × 20 passwords = 600 > 500 → ditolak sebelum jalan.
	dir := t.TempDir()
	users := filepath.Join(dir, "u.txt")
	passes := filepath.Join(dir, "p.txt")
	var ub, pb strings.Builder
	for i := 0; i < 30; i++ {
		ub.WriteString("u" + strings.Repeat("a", i) + "\n")
	}
	for i := 0; i < 20; i++ {
		pb.WriteString("p" + strings.Repeat("b", i) + "\n")
	}
	os.WriteFile(users, []byte(ub.String()), 0o644)
	os.WriteFile(passes, []byte(pb.String()), 0o644)
	_, err := PasswordSpray().Run(context.Background(), registry.Input{
		TaskID:  "t_spray_cap",
		Workdir: dir,
		Params: map[string]any{
			"login_url": []string{srv.URL}, "users": users, "passwords": passes,
			"body_template": `{"u":"{{user}}"}`, "timeout_ms": int64(30000),
		},
	}, &wrapCollector{})
	if err == nil || !strings.Contains(err.Error(), "melebihi cap") {
		t.Errorf("combo > cap harus ditolak: %v", err)
	}
}

func FuzzSprayTemplate(f *testing.F) {
	// Checklist §6.4: template injector menerima teks bebas — tidak boleh
	// panic, hasil dibatasi oleh batas render.
	f.Add(`{"u":"{{user}}","p":"{{pass}}"}`, "alice", "Summer2024!")
	f.Add("{{pass}}{{user}}{{pass}}", "bob", "")
	f.Add("no slots", "carol", "x")
	f.Fuzz(func(t *testing.T, template, user, pass string) {
		out := renderSprayBody(template, user, pass)
		if strings.Contains(template, "{{user}}") && !strings.Contains(out, user) {
			t.Fatalf("slot {{user}} tidak terinjeksi: %q", out)
		}
		if strings.Contains(template, "{{pass}}") && !strings.Contains(out, pass) {
			t.Fatalf("slot {{pass}} tidak terinjeksi: %q", out)
		}
	})
}

func TestPasswordSprayRejectsMultipleLoginURLs(t *testing.T) {
	srv := sprayFixture(t, "bob", "Summer2024!", 0)
	dir := t.TempDir()
	users := filepath.Join(dir, "u.txt")
	passes := filepath.Join(dir, "p.txt")
	os.WriteFile(users, []byte("bob\n"), 0o644)
	os.WriteFile(passes, []byte("Summer2024!\n"), 0o644)
	_, err := PasswordSpray().Run(context.Background(), registry.Input{
		TaskID: "t_spray_multi", Workdir: dir,
		Params: map[string]any{
			"login_url": []string{srv.URL + "/one", srv.URL + "/two"},
			"users":     users, "passwords": passes,
			"body_template": `{"u":"{{user}}","p":"{{pass}}"}`,
		},
	}, &wrapCollector{})
	if err == nil || !strings.Contains(err.Error(), "satu URL") {
		t.Fatalf("multiple login_url harus ditolak, err = %v", err)
	}
}

func TestPasswordSprayEmitterCountersAreDeltas(t *testing.T) {
	srv := sprayFixture(t, "bob", "Summer2024!", 0)
	dir := t.TempDir()
	users := filepath.Join(dir, "users.txt")
	passes := filepath.Join(dir, "pass.txt")
	os.WriteFile(users, []byte("alice\nbob\n"), 0o644)
	os.WriteFile(passes, []byte("WrongPass!\nSummer2024!\n"), 0o644)
	em := &collectEmitter{}
	out, err := PasswordSpray().Run(context.Background(), registry.Input{
		TaskID: "t_spray_emit", Workdir: dir,
		Params: map[string]any{
			"login_url": []string{srv.URL + "/login"},
			"users":     users, "passwords": passes,
			"body_template":  `{"u":"{{user}}","p":"{{pass}}"}`,
			"success_marker": "dashboard",
			"interval_ms":    int64(0), "timeout_ms": int64(60000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if em.counter["attempts"] != out.Summary.Counters["attempts"] {
		t.Fatalf("emitter attempts = %d, stored summary attempts = %d (double-count?)",
			em.counter["attempts"], out.Summary.Counters["attempts"])
	}
	if em.counter["found"] != 1 || out.Summary.Counters["found"] != 1 {
		t.Fatalf("found emitter=%d summary=%d, want 1", em.counter["found"], out.Summary.Counters["found"])
	}
	if em.counter["attempts"] != 4 {
		t.Errorf("attempts = %d, want 4 (no post-loop total)", em.counter["attempts"])
	}
}
