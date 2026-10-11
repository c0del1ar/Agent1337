package tools

// Test keybase_lookup: API Keybase diganti httptest via var
// keybaseAPIBase. Fixture mengikuti bentuk asli hasil recon: HTTP selalu
// 200 dengan status.code di body (0/205/100), them object (username)
// atau array (domain).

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

const keybaseFixtureUser = `{
  "status": {"code": 0, "name": "OK"},
  "them": {
    "basics": {"username": "chriscoyne", "full_name": "Chris Coyne", "ctime": 1409851200},
    "profile": {"full_name": "Chris Coyne", "bio": "co-founder okcupid", "location": "SF"},
    "proofs_summary": {
      "all": [
        {"proof_type": "github", "nametag": "chriscoyne", "state": 1, "service_url": "https://github.com/chriscoyne", "proof_url": "https://gist.github.com/chriscoyne/abc", "human_url": "https://gist.github.com/chriscoyne/abc"},
        {"proof_type": "twitter", "nametag": "chriscoyne", "state": 1, "service_url": "https://twitter.com/chriscoyne", "proof_url": "https://twitter.com/chriscoyne/status/123", "human_url": "https://twitter.com/chriscoyne/status/123"}
      ]
    }
  }
}`

const keybaseFixtureDomain = `{
  "status": {"code": 0, "name": "OK"},
  "them": [
    {"basics": {"username": "alice", "full_name": "Alice", "ctime": 1500000000},
     "profile": {"full_name": "Alice", "bio": ""},
     "proofs_summary": {"all": [{"proof_type": "dns", "nametag": "example.com", "state": 1, "proof_url": "https://keybase.io/alice", "human_url": "https://keybase.io/alice"}]}},
    {"basics": {"username": "bob", "full_name": "Bob", "ctime": 1500000001},
     "profile": {"full_name": "Bob", "bio": ""},
     "proofs_summary": {"all": []}}
  ]
}`

func withKeybase(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	old := keybaseAPIBase
	keybaseAPIBase = srv.URL
	t.Cleanup(func() { keybaseAPIBase = old })
	return srv
}

func TestKeybaseLookupRun(t *testing.T) {
	withKeybase(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case q.Get("username") == "chriscoyne":
			if !strings.Contains(q.Get("fields"), "proofs_summary") {
				t.Errorf("fields tidak diminta: %q", q.Get("fields"))
			}
			fmt.Fprint(w, keybaseFixtureUser)
		case q.Get("username") == "ghost":
			fmt.Fprint(w, `{"status":{"code":205,"desc":"not found","name":"NOT_FOUND"},"them":null}`)
		case q.Get("username") == "ab":
			fmt.Fprint(w, `{"status":{"code":100,"desc":"invalid name","name":"INPUT_ERROR"}}`)
		case q.Get("domain") == "chriscoyne.com":
			fmt.Fprint(w, keybaseFixtureDomain)
		case q.Get("domain") == "empty.example":
			fmt.Fprint(w, `{"status":{"code":0,"name":"OK"},"them":null}`)
		default:
			t.Errorf("request tak terduga: %s", r.URL)
			http.Error(w, "unexpected", http.StatusBadRequest)
		}
	})

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := KeybaseLookup().Run(context.Background(), registry.Input{
		TaskID: "t_kb", Workdir: workdir,
		Params: map[string]any{
			"targets":    []string{"chriscoyne", "ghost", "ab", "chriscoyne.com", "empty.example"},
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["profiles"] != 1 || out.Summary.Counters["domains"] != 1 ||
		out.Summary.Counters["not_found"] != 2 || out.Summary.Counters["invalid"] != 1 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}
	// Proof count: 2 (user) + 1 (alice dns proof).
	if out.Summary.Counters["proofs"] != 3 {
		t.Fatalf("proofs = %d, ingin 3", out.Summary.Counters["proofs"])
	}

	var rows []string
	for _, r := range em.rows {
		rows = append(rows, r.Target+"|"+r.State)
	}
	want := []string{
		"ab|invalid",
		"chriscoyne|profile",
		"https://gist.github.com/chriscoyne/abc|proof",
		"https://twitter.com/chriscoyne/status/123|proof",
		"chriscoyne.com|accounts",
		"alice|account",
		"bob|account",
		"empty.example|not_found",
		"ghost|not_found",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows = %v\n ingin %v", rows, want)
	}
	if !strings.Contains(em.rows[1].Detail, "Chris Coyne") || !strings.Contains(em.rows[1].Detail, "2 proofs") {
		t.Errorf("detail profil = %q", em.rows[1].Detail)
	}
	if !strings.Contains(em.rows[2].Detail, "github chriscoyne — valid") {
		t.Errorf("detail proof = %q", em.rows[2].Detail)
	}
	raw, err := os.ReadFile(filepath.Join(workdir, "keybase_lookup.json"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(raw), "co-founder okcupid") {
		t.Errorf("artifact tidak memuat bio: %s", raw)
	}
}

func TestKeybasePrivacyIPNeverSent(t *testing.T) {
	var hits atomic.Int64
	withKeybase(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		t.Errorf("request terkirim untuk input yang harus offline: %s", r.URL)
		http.Error(w, "should not happen", http.StatusInternalServerError)
	})

	em := &collectEmitter{}
	out, err := KeybaseLookup().Run(context.Background(), registry.Input{
		TaskID: "t_kb_priv", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    []string{"10.0.0.5", "192.168.1.1", "2001:db8::1", "a"},
			"timeout_ms": int64(2000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("ada %d request untuk input invalid — harus nol", hits.Load())
	}
	if out.Summary.Counters["invalid"] != 4 {
		t.Fatalf("invalid = %d, ingin 4", out.Summary.Counters["invalid"])
	}
	for _, r := range em.rows {
		if r.State != "invalid" {
			t.Errorf("row %q state %q, ingin invalid", r.Target, r.State)
		}
	}
}

func TestKeybaseDeterminism(t *testing.T) {
	withKeybase(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, keybaseFixtureUser)
	})
	run := func(targets []string) []string {
		em := &collectEmitter{}
		_, err := KeybaseLookup().Run(context.Background(), registry.Input{
			TaskID: "t_det", Workdir: t.TempDir(),
			Params: map[string]any{"targets": targets, "timeout_ms": int64(3000), "concurrency": int64(3)},
		}, em)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		var got []string
		for _, r := range em.rows {
			got = append(got, r.Target+"|"+r.State)
		}
		return got
	}
	a := run([]string{"chriscoyne", "other", "third"})
	b := run([]string{"third", "chriscoyne", "other"})
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatalf("dua run berbeda:\n%v\nvs\n%v", a, b)
	}
}

func TestKeybaseParseThem(t *testing.T) {
	users, found := parseKeybaseThem([]byte(`{"basics":{"username":"x"}}`))
	if !found || len(users) != 1 || users[0].Basics.Username != "x" {
		t.Fatalf("object: %v found=%v", users, found)
	}
	users, found = parseKeybaseThem([]byte(`[{"basics":{"username":"a"}},{"basics":{"username":"b"}}]`))
	if !found || len(users) != 2 {
		t.Fatalf("array: %v found=%v", users, found)
	}
	for _, in := range []string{"null", "", "[]", `{"basics":{}}`, "bukan json"} {
		if _, found := parseKeybaseThem([]byte(in)); found {
			t.Errorf("parseKeybaseThem(%q) found=true, ingin false", in)
		}
	}
}

func TestKeybaseClassify(t *testing.T) {
	cases := map[string]string{
		"chriscoyne":     "username",
		"ChrisCoyne":     "username",
		"a_b123":         "username",
		"chriscoyne.com": "domain",
		"sub.example.co": "domain",
		"has.dot.name":   "domain",
		"a":              "invalid",
		"ab-cd":          "invalid",
		"10.0.0.5":       "invalid",
		"2001:db8::1":    "invalid",
		"":               "invalid",
	}
	for in, want := range cases {
		got, _ := classifyKeybaseTarget(in)
		if got != want {
			t.Errorf("classify(%q) = %q, ingin %q", in, got, want)
		}
	}
}

// FuzzKeybaseParse: parser them + klasifikasi target harus tahan input
// acak; hasil klasifikasi valid tidak boleh mengandung karakter path
// berbahaya.
func FuzzKeybaseParse(f *testing.F) {
	f.Add(`{"status":{"code":0},"them":{"basics":{"username":"x"}}}`)
	f.Add(`{"them":[{"basics":{"username":"a"}}]}`)
	f.Add(`{"them":null}`)
	f.Add(`{"them":"bukan"}`)
	f.Add("chriscoyne")
	f.Add("chriscoyne.com")
	f.Add("10.0.0.5")
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		parseKeybaseThem([]byte(s))
		mode, norm := classifyKeybaseTarget(s)
		if mode == "invalid" {
			return
		}
		if strings.ContainsAny(norm, " \t/@?#%&") {
			t.Fatalf("target lolos tidak aman: %q", norm)
		}
	})
}
