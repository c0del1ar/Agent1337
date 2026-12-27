package main

// Verifikasi PLAN/07 §10 item 4 (versi S11): API key memang disimpan
// plaintext di settings DB (keputusan S11 — milik user, mesin user),
// tapi key tidak boleh sampai ke audit log, ke log aplikasi, atau ke
// payload yang dibroadcast/dikembalikan selain milik user sendiri
// (ProviderGet hanya boleh membawa mask).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/agent"
	"agent1337/internal/audit"
	"agent1337/internal/gateway"
	"agent1337/internal/llm"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
)

// keyLeakCanary: 4 karakter pertama/terakhir boleh tampil di KeyMask
// (AAAA…BBBB), jadi canary-nya adalah bagian tengah — substring yang
// tidak muncul di mask.
const (
	leakKey    = "AAAA-leak-DO-NOT-LEAK-9876-BBBB"
	leakCanary = "leak-DO-NOT-LEAK-9876"
)

func newLeakTestApp(t *testing.T) (*App, *bytes.Buffer, string) {
	t.Helper()
	workspace := t.TempDir()
	db, err := store.Open(filepath.Join(workspace, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))
	aud, err := audit.Open(workspace, db, logger)
	if err != nil {
		t.Fatalf("audit.Open: %v", err)
	}
	registerAllToolsOnce()
	tasks := taskmgr.New(db, workspace, nil)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	tasks.Start(ctx)
	gw := gateway.New(db, aud, tasks, nil)
	app := NewApp(Deps{
		Logger:    logger,
		DB:        db,
		Audit:     aud,
		Workspace: workspace,
		Tasks:     tasks,
		Gateway:   gw,
		Agent: agent.New(gw, db,
			func(context.Context) (*llm.Client, error) { return nil, errors.New("no provider") },
			nil, nil),
	})
	app.startup(context.Background())
	return app, &logBuf, workspace
}

func assertNoLeak(t *testing.T, where, body string) {
	t.Helper()
	if strings.Contains(body, leakCanary) {
		t.Errorf("API key bocor ke %s", where)
	}
	if strings.Contains(body, leakKey) {
		t.Errorf("API key utuh bocor ke %s", where)
	}
}

func TestAPIKeyNeverLeaksToAuditLogAppLogOrUI(t *testing.T) {
	app, logBuf, workspace := newLeakTestApp(t)

	// Gateway palsu: validasi aktivasi berhasil untuk key canary.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			http.NotFound(w, r)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer "+leakKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"gateway-model-leak"}]}`))
	}))
	defer srv.Close()
	t.Setenv("AGENT1337_API_BASE_URL", srv.URL)

	if _, err := app.ProviderActivate(leakKey); err != nil {
		t.Fatalf("ProviderActivate: %v", err)
	}
	if _, err := app.SettingsSave(map[string]string{"ui.theme": `"dark"`}); err != nil {
		t.Fatalf("SettingsSave: %v", err)
	}
	res := app.ProviderTest()
	if !res.Ok {
		t.Fatalf("ProviderTest terhadap gateway palsu harusnya sukses: %s", res.Error)
	}
	info, _ := app.ProviderGet()
	if !info.HasKey || info.KeyMask == "" {
		t.Fatalf("ProviderGet tidak melihat key: %+v", info)
	}

	// (1) Audit: file JSONL + tabel mirror. settings.change memang sah
	// tercatat (nama key saja), tapi nilainya tidak boleh ikut.
	entries, err := os.ReadDir(filepath.Join(workspace, "audit"))
	if err != nil {
		t.Fatalf("readdir audit: %v", err)
	}
	var jsonl strings.Builder
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".jsonl") {
			raw, err := os.ReadFile(filepath.Join(workspace, "audit", e.Name()))
			if err != nil {
				t.Fatalf("read %s: %v", e.Name(), err)
			}
			jsonl.Write(raw)
		}
	}
	assertNoLeak(t, "audit JSONL", jsonl.String())
	if !strings.Contains(jsonl.String(), `"event":"settings.change"`) {
		t.Error("settings.change tidak tercatat — jejak audit hilang")
	}

	rows, err := app.db.Query(`SELECT detail FROM audit`)
	if err != nil {
		t.Fatalf("query audit: %v", err)
	}
	defer rows.Close()
	var dbDetails strings.Builder
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			t.Fatalf("scan: %v", err)
		}
		dbDetails.WriteString(d)
	}
	assertNoLeak(t, "tabel audit", dbDetails.String())

	// (2) Log aplikasi: jalur sukses maupun gagal (audit error, provider
	// error) tidak boleh membawa key.
	assertNoLeak(t, "log aplikasi", logBuf.String())

	// (3) Payload UI: ProviderGet (satunya bentuk settings provider yang
	// dikembalikan setelah save) hanya boleh memuat mask.
	b, _ := json.Marshal(info)
	assertNoLeak(t, "payload ProviderGet", string(b))
	if strings.Contains(info.KeyMask, leakCanary) {
		t.Errorf("KeyMask membawa bagian tengah key: %q", info.KeyMask)
	}
}

// TestMaskKeyTidakBocor: mask hanya boleh memuat 4 karakter ujung.
func TestMaskKeyTidakBocor(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"short", "••••"},
		{"12345678", "••••"},
		{"sk-abcdef0123456789", "sk-a…6789"},
	}
	for _, c := range cases {
		if got := maskKey(c.in); got != c.want {
			t.Errorf("maskKey(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
