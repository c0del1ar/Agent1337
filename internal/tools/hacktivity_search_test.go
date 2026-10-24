package tools

// Tes hacktivity_search (issue #24): parsing fixture hacktivity,
// token wajib (dari Extra, bukan param), auth header benar, dan
// smoke test live opsional di belakang AGENT1337_H1_SMOKE (pola
// AGENT1337_MCP_SMOKE — tanpa env, suite tidak menyentuh jaringan).

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

const h1HacktivityFixture = `{"data":{"hacktivity":{"edges":[
 {"node":{"_id":"r1","url":"https://hackerone.com/reports/1001","title":"GraphQL introspection exposed","disclosed_at":"2026-02-01T10:00:00Z","severity_rating":"medium","cve_ids":[],"weakness":{"name":"GraphQL Introspection"},"team":{"handle":"acme","name":"Acme"}}},
 {"node":{"_id":"r2","url":"https://hackerone.com/reports/1002","title":"SQL injection in old API","disclosed_at":"2025-11-12T08:00:00Z","severity_rating":"critical","cve_ids":["CVE-2025-1111"],"weakness":{"name":"SQL Injection"},"team":{"handle":"acme","name":"Acme"}}}
]}}}`

func runHacktivity(t *testing.T, params map[string]any, token string) (registry.Output, error) {
	t.Helper()
	extra := map[string]any{}
	if token != "" {
		extra["h1_token"] = token
	}
	return HacktivitySearch().Run(context.Background(), registry.Input{
		Params: params, Extra: extra,
	}, rowCollector{nil})
}

func TestHacktivitySearchParsesFixture(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		want := "Basic " + base64.StdEncoding.EncodeToString([]byte("user:secret"))
		if r.Header.Get("Authorization") != want {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body struct {
			Variables struct {
				Q     string `json:"q"`
				First int    `json:"first"`
			} `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotQuery = body.Variables.Q
		_, _ = w.Write([]byte(h1HacktivityFixture))
	}))
	defer srv.Close()
	h1HacktivityEndpoint = srv.URL
	t.Cleanup(func() { h1HacktivityEndpoint = "https://api.hackerone.com/graphql" })

	out, err := runHacktivity(t, map[string]any{
		"query": "graphql", "program_handle": "acme", "limit": int64(25),
	}, "user:secret")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if gotQuery != "acme graphql" {
		t.Errorf("query terkirim = %q, ingin \"acme graphql\"", gotQuery)
	}
	if out.Summary.Counters["reports"] != 2 {
		t.Fatalf("reports = %v, ingin 2", out.Summary.Counters)
	}
	joined := strings.Join(out.Summary.Samples, "\n")
	for _, want := range []string{
		"GraphQL introspection exposed [medium] @acme",
		"https://hackerone.com/reports/1001",
		"SQL injection in old API [critical] @acme",
		"CVE-2025-1111",
		"(2026-02-01)", // tanggal disclosed tanpa waktu
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("sample kehilangan %q:\n%s", want, joined)
		}
	}
}

func TestHacktivitySearchRequiresQueryAndToken(t *testing.T) {
	if _, err := runHacktivity(t, map[string]any{}, "tok"); err == nil {
		t.Error("tanpa query/handle harus error")
	}
	_, err := runHacktivity(t, map[string]any{"query": "x"}, "")
	if err == nil || !strings.Contains(err.Error(), "panel Scope") {
		t.Errorf("tanpa token harus error yang menunjuk panel Scope: %v", err)
	}
}

func TestHacktivitySearchSurfacesGraphQLErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errors":[{"message":"field 'hacktivity' unknown"}]}`))
	}))
	defer srv.Close()
	h1HacktivityEndpoint = srv.URL
	t.Cleanup(func() { h1HacktivityEndpoint = "https://api.hackerone.com/graphql" })
	_, err := runHacktivity(t, map[string]any{"query": "x"}, "tok")
	if err == nil || !strings.Contains(err.Error(), "hacktivity") {
		t.Errorf("error GraphQL harus diteruskan apa adanya: %v", err)
	}
}

// TestHacktivitySearchLiveSmoke JALAN HANYA bila AGENT1337_H1_SMOKE=1
// dan AGENT1337_H1_TOKEN terisi — menyentuh api.hackerone.com sungguhan
// (pola AGENT1337_MCP_SMOKE: opt-in eksplisit, suite default offline).
func TestHacktivitySearchLiveSmoke(t *testing.T) {
	if os.Getenv("AGENT1337_H1_SMOKE") == "" || os.Getenv("AGENT1337_H1_TOKEN") == "" {
		t.Skip("live smoke opt-in: AGENT1337_H1_SMOKE=1 + AGENT1337_H1_TOKEN")
	}
	out, err := runHacktivity(t, map[string]any{"query": "xss", "limit": int64(5)},
		os.Getenv("AGENT1337_H1_TOKEN"))
	if err != nil {
		t.Fatalf("live: %v", err)
	}
	t.Logf("live reports: %v; samples: %v", out.Summary.Counters["reports"], out.Summary.Samples)
}
