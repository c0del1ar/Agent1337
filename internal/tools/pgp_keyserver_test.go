package tools

// Test pgp_keyserver: keyserver diganti httptest via var
// pgpKeyserverBase. Fixture mengikuti output machine-readable asli
// (op=index&options=mr): baris info/pub/uid; 404 = "No key found".

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"agent1337/internal/registry"
)

const pgpFixtureIndex = `info:1:2
pub:4AEE18F83AFDEB23:1:4096:1500000000:1600000000:
uid:Linus Torvalds <torvalds@example.test>:1500000000:1600000000:
uid:Second UID <second@example.test>:1500000001:1600000000:
pub:BBBB18F83AFDEB99:22:256:1600000000::
uid:Another Key <another@example.test>:1600000000::
`

func withPGP(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	old := pgpKeyserverBase
	pgpKeyserverBase = srv.URL
	t.Cleanup(func() { pgpKeyserverBase = old })
	return srv
}

func TestPGPKeyserverRun(t *testing.T) {
	withPGP(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("op") != "index" || r.URL.Query().Get("options") != "mr" {
			t.Errorf("query tidak sesuai: %s", r.URL.RawQuery)
		}
		switch r.URL.Query().Get("search") {
		case "torvalds@example.test":
			fmt.Fprint(w, pgpFixtureIndex)
		case "ghost@example.test":
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, "No key found for email address ghost@example.test")
		default:
			t.Errorf("search tak terduga: %s", r.URL.Query().Get("search"))
			http.Error(w, "unexpected", http.StatusBadRequest)
		}
	})

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := PGPKeyserver().Run(context.Background(), registry.Input{
		TaskID: "t_pgp", Workdir: workdir,
		Params: map[string]any{
			"targets":    "Torvalds@Example.Test, ghost@example.test, bukan-email, ada spasi@x.test",
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["with_keys"] != 1 || out.Summary.Counters["keys"] != 2 ||
		out.Summary.Counters["none"] != 1 || out.Summary.Counters["invalid"] != 2 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}

	var rows []string
	for _, r := range em.rows {
		rows = append(rows, r.Target+"|"+r.State)
	}
	want := []string{
		"ada spasi@x.test|invalid",
		"bukan-email|invalid",
		"ghost@example.test|none",
		"torvalds@example.test|keys",
		"4AEE18F83AFDEB23|key",
		"BBBB18F83AFDEB99|key",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows = %v\n ingin %v", rows, want)
	}
	if !strings.Contains(em.rows[3].Detail, "2 kunci") || !strings.Contains(em.rows[3].Detail, "RSA/4096") {
		t.Errorf("detail keys = %q", em.rows[3].Detail)
	}
	if !strings.Contains(em.rows[4].Detail, "RSA 4096bit") ||
		!strings.Contains(em.rows[4].Detail, "Linus Torvalds <torvalds@example.test>") {
		t.Errorf("detail key = %q", em.rows[4].Detail)
	}
	if !strings.Contains(em.rows[5].Detail, "EdDSA 256bit") {
		t.Errorf("detail key 2 = %q", em.rows[5].Detail)
	}
	raw, err := os.ReadFile(filepath.Join(workdir, "pgp_keys.json"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(raw), "4AEE18F83AFDEB23") {
		t.Errorf("artifact tidak memuat fingerprint: %s", raw)
	}
}

func TestPGPPrivacyInvalidNeverSent(t *testing.T) {
	var hits atomic.Int64
	withPGP(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		t.Errorf("request terkirim untuk input invalid: %s", r.URL)
		http.Error(w, "should not happen", http.StatusInternalServerError)
	})

	em := &collectEmitter{}
	out, err := PGPKeyserver().Run(context.Background(), registry.Input{
		TaskID: "t_pgp_priv", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    "tanpa-at, @tanpa-local, dua@at@x.test, spasi di@x.test, x@",
			"timeout_ms": int64(2000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("ada %d request untuk input invalid — harus nol", hits.Load())
	}
	if out.Summary.Counters["invalid"] != 5 {
		t.Fatalf("invalid = %d, ingin 5", out.Summary.Counters["invalid"])
	}
}

func TestPGPRateLimit(t *testing.T) {
	withPGP(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	})
	em := &collectEmitter{}
	out, err := PGPKeyserver().Run(context.Background(), registry.Input{
		TaskID: "t_pgp_429", Workdir: t.TempDir(),
		Params: map[string]any{"targets": "x@example.test", "timeout_ms": int64(2000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["errors"] != 1 {
		t.Fatalf("errors = %d", out.Summary.Counters["errors"])
	}
	if !strings.Contains(em.rows[0].Detail, "429") {
		t.Errorf("detail = %q", em.rows[0].Detail)
	}
}

func TestPGPParseMrIndex(t *testing.T) {
	keys := parsePGPMrIndex(pgpFixtureIndex)
	if len(keys) != 2 {
		t.Fatalf("keys = %d, ingin 2", len(keys))
	}
	if keys[0].Fingerprint != "4AEE18F83AFDEB23" || keys[0].Algo != "RSA" || keys[0].Bits != 4096 {
		t.Errorf("key[0] = %+v", keys[0])
	}
	if len(keys[0].UIDs) != 2 || keys[0].UIDs[0] != "Linus Torvalds <torvalds@example.test>" {
		t.Errorf("UIDs = %v", keys[0].UIDs)
	}
	if keys[1].Algo != "EdDSA" || keys[1].Expires != 0 {
		t.Errorf("key[1] = %+v", keys[1])
	}
	// Garbage → kosong, tidak panic.
	for _, in := range []string{"", "pub:", "uid:tanpa-pub", "pub:ZZZ:1:2:3:4:5:", "pub:4AEE18F83AFDEB23", strings.Repeat("uid:x\n", 100)} {
		keys := parsePGPMrIndex(in)
		if len(keys) > 1 {
			t.Errorf("parse(%q) = %d keys, ingin ≤1", in, len(keys))
		}
	}
}

func TestPGPDate(t *testing.T) {
	if got := pgpDate(1500000000); got != "2017-07-14" {
		t.Errorf("pgpDate = %q", got)
	}
	if got := pgpDate(0); got != "?" {
		t.Errorf("pgpDate(0) = %q", got)
	}
}

// FuzzPgpParse: parser mr-index harus tahan input acak; fingerprint
// yang diterima selalu hex aman.
func FuzzPgpParse(f *testing.F) {
	f.Add(pgpFixtureIndex)
	f.Add("")
	f.Add("pub::1:2:3:4:5:")
	f.Add("uid:x:1:2:")
	f.Add(strings.Repeat("pub:4AEE18F83AFDEB23:1:4096:1500000000:1600000000:\n", 50))
	f.Fuzz(func(t *testing.T, s string) {
		keys := parsePGPMrIndex(s)
		if len(keys) > 1<<10 {
			t.Fatalf("keys tidak dibatasi: %d", len(keys))
		}
		for _, k := range keys {
			if !isHex(k.Fingerprint) || len(k.Fingerprint) < 16 {
				t.Fatalf("fingerprint tidak aman: %q", k.Fingerprint)
			}
		}
	})
}
