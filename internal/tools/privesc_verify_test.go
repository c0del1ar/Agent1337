package tools

// privesc_verify (ticket #78): dua kind verifikasi terhadap fixture HTTP
// yang meniru lab operator — .env exposure (Laravel) dan route ter-gate.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

// envFixture server Laravel .env exposure: /.env bocor, /admin ter-gate
// session (Authorization: Bearer low), /login redirect anonim.
func verifyFixture(t *testing.T, envLeak bool) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/.env", func(w http.ResponseWriter, r *http.Request) {
		if envLeak {
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("APP_KEY=base64:SuperSecretKey123\nDB_PASSWORD=hunter2hunter2\n"))
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("/admin", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer lowpriv" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("admin panel"))
			return
		}
		w.WriteHeader(http.StatusForbidden)
	})
	mux.HandleFunc("/open", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("public page"))
	})
	// /settings: gate redirect paling umum — anonim 302 -> /login;
	// session low-priv 200 (route terjangkau = crossing).
	mux.HandleFunc("/settings", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer lowpriv" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("settings page"))
			return
		}
		http.Redirect(w, r, "/login", http.StatusFound)
	})
	return httptest.NewServer(mux)
}

func TestPrivescVerifyExposureExploitable(t *testing.T) {
	srv := verifyFixture(t, true)
	ev := &wrapCollector{}
	out, err := PrivescVerify().Run(context.Background(), registry.Input{
		TaskID:  "t_pv",
		Workdir: t.TempDir(),
		Params: map[string]any{
			"targets": []string{srv.URL + "/.env"}, "kind": "exposure",
			"timeout_ms": int64(15000),
		},
	}, ev)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["exploitable"] != 1 {
		t.Fatalf("exploitable = %d: %v", out.Summary.Counters["exploitable"], out.Summary.Counters)
	}
	if len(ev.rows) != 1 || ev.rows[0].State != "exploitable" {
		t.Fatalf("rows salah: %+v", ev.rows)
	}
	// Proof menyebut pola + NILAI DIREDAKSI — bukan nilai penuh.
	detail := ev.rows[0].Detail
	if !strings.Contains(detail, "APP_KEY") || !strings.Contains(detail, "DB_PASSWORD") {
		t.Errorf("proof harus menyebut pola: %s", detail)
	}
	if strings.Contains(detail, "SuperSecretKey123") || strings.Contains(detail, "hunter2hunter2") {
		t.Errorf("nilai rahasia TIDAK BOLEH masuk konteks model: %s", detail)
	}
	var extra map[string]any
	_ = jsonUnmarshalExtra(ev.rows[0].Extra, &extra)
	if extra["technique"] != "T1552.001" {
		t.Errorf("technique = %v, ingin T1552.001", extra["technique"])
	}
}

func TestPrivescVerifyExposureDiscoveredWhenNoSecrets(t *testing.T) {
	srv := verifyFixture(t, false)
	ev := &wrapCollector{}
	out, err := PrivescVerify().Run(context.Background(), registry.Input{
		TaskID:  "t_pv2",
		Workdir: t.TempDir(),
		Params: map[string]any{
			"targets": []string{srv.URL + "/open"}, "kind": "exposure",
			"timeout_ms": int64(15000),
		},
	}, ev)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// /open 200 tapi tidak ada pola rahasia → discovered.
	if out.Summary.Counters["discovered"] != 1 || out.Summary.Counters["exploitable"] != 0 {
		t.Errorf("counter salah: %v", out.Summary.Counters)
	}
	// /.env 404 → discovered juga (tidak bisa membuktikan).
	out, err = PrivescVerify().Run(context.Background(), registry.Input{
		TaskID:  "t_pv3",
		Workdir: t.TempDir(),
		Params: map[string]any{
			"targets": []string{srv.URL + "/.env"}, "kind": "exposure",
			"timeout_ms": int64(15000),
		},
	}, ev)
	if err != nil {
		t.Fatalf("Run 404: %v", err)
	}
	if out.Summary.Counters["exploitable"] != 0 {
		t.Errorf("404 tidak boleh exploitable: %v", out.Summary.Counters)
	}
}

func TestPrivescVerifyAuthBypassTwoTier(t *testing.T) {
	srv := verifyFixture(t, false)
	authHdr := registry.AuthHeader{Name: "Authorization", Value: "Bearer lowpriv"}
	ev := &wrapCollector{}

	// /admin: 403 anonim, 200 dengan session low-priv → EXPLOITABLE.
	out, err := PrivescVerify().Run(context.Background(), registry.Input{
		TaskID:  "t_pv_ab",
		Workdir: t.TempDir(),
		Params: map[string]any{
			"targets": []string{srv.URL + "/admin"}, "kind": "auth-bypass",
			"timeout_ms": int64(15000),
		},
		Extra: map[string]any{"auth_header": authHdr},
	}, ev)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["exploitable"] != 1 {
		t.Fatalf("exploitable = %d: %v", out.Summary.Counters["exploitable"], out.Summary.Counters)
	}
	var extra map[string]any
	_ = jsonUnmarshalExtra(ev.rows[0].Extra, &extra)
	if extra["technique"] != "T1078" {
		t.Errorf("technique = %v, ingin T1078", extra["technique"])
	}

	// /open: 2xx untuk keduanya → discovered (tidak ter-gate).
	out, err = PrivescVerify().Run(context.Background(), registry.Input{
		TaskID:  "t_pv_ab2",
		Workdir: t.TempDir(),
		Params: map[string]any{
			"targets": []string{srv.URL + "/open"}, "kind": "auth-bypass",
			"timeout_ms": int64(15000),
		},
		Extra: map[string]any{"auth_header": authHdr},
	}, ev)
	if err != nil {
		t.Fatalf("Run open: %v", err)
	}
	if out.Summary.Counters["discovered"] != 1 {
		t.Errorf("route tidak ter-gate harus discovered: %v", out.Summary.Counters)
	}

	// /settings: 302 anonim (redirect TIDAK diikuti) + 200 session →
	// EXPLOITABLE — gate redirect paling umum tidak boleh false negative.
	out, err = PrivescVerify().Run(context.Background(), registry.Input{
		TaskID:  "t_pv_ab4",
		Workdir: t.TempDir(),
		Params: map[string]any{
			"targets": []string{srv.URL + "/settings"}, "kind": "auth-bypass",
			"timeout_ms": int64(15000),
		},
		Extra: map[string]any{"auth_header": authHdr},
	}, ev)
	if err != nil {
		t.Fatalf("Run redirect: %v", err)
	}
	if out.Summary.Counters["exploitable"] != 1 {
		t.Errorf("redirect gate harus exploitable: %v", out.Summary.Counters)
	}

	// auth-bypass tanpa auth profile → ditolak dengan arahan.
	if _, err := PrivescVerify().Run(context.Background(), registry.Input{
		TaskID:  "t_pv_ab3",
		Workdir: t.TempDir(),
		Params: map[string]any{
			"targets": []string{srv.URL + "/admin"}, "kind": "auth-bypass",
			"timeout_ms": int64(15000),
		},
	}, &wrapCollector{}); err == nil || !strings.Contains(err.Error(), "auth_profile") {
		t.Errorf("auth-bypass tanpa profile harus ditolak jelas: %v", err)
	}
}

func TestPrivescVerifyUnknownKindRejected(t *testing.T) {
	if _, err := PrivescVerify().Run(context.Background(), registry.Input{
		TaskID:  "t_pv_k",
		Workdir: t.TempDir(),
		Params: map[string]any{
			"targets": []string{"http://x/"}, "kind": "ransomware",
			"timeout_ms": int64(15000),
		},
	}, &wrapCollector{}); err == nil || !strings.Contains(err.Error(), "exposure|auth-bypass") {
		t.Errorf("kind asing harus ditolak dengan daftar: %v", err)
	}
}

func FuzzSecretPatterns(f *testing.F) {
	// Checklist §6.4: scanner body tak terpercaya — tidak boleh panic,
	// output selalu direaksi (tidak ada nilai > 4 char + ellipsis).
	f.Add("APP_KEY=base64:SuperSecret\nDB_PASSWORD=x\n")
	f.Add("no secrets here")
	f.Add("JWT_SECRET=aaaaaaaaaaaaaaaaaaaaaaaaaa\n")
	f.Fuzz(func(t *testing.T, body string) {
		for _, found := range findSecretPatterns(body) {
			i := strings.Index(found, "(")
			j := strings.LastIndex(found, ")")
			if i < 0 || j < i {
				t.Fatalf("bentuk proof rusak: %q", found)
			}
			val := found[i+1 : j]
			if val == "present" {
				continue
			}
			r := []rune(val)
			if !strings.HasSuffix(val, "…") || len(r) > 5 {
				t.Fatalf("nilai tidak direaksi (maks 4 rune + …): %q dari %q", found, body)
			}
		}
	})
}
