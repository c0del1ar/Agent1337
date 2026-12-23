package tools

// Tes graphql_probe (issue #27) terhadap httptest server: introspection
// terbuka/blokir, field suggestions, content-type, console path, budget
// request, dan jujur pada endpoint non-GraphQL.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

// gqlServer handler fixture GraphQL sederhana.
func gqlServer(t *testing.T, introspectionOpen, suggestions, textPlainOK bool, consolePath string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	var calls int
	mux.HandleFunc("/gql", func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls > graphqlMaxReq+2 {
			t.Errorf("budget request terlampaui: %d", calls)
		}
		q := r.URL.Query().Get("query")
		if r.Method == http.MethodPost {
			buf := make([]byte, 4096)
			n, _ := r.Body.Read(buf)
			if strings.Contains(string(buf[:n]), "__typename") && !strings.Contains(string(buf[:n]), "__schema") {
				w.Write([]byte(`{"data":{"__typename":"Query"}}`))
				return
			}
			if strings.Contains(string(buf[:n]), "usres") {
				if suggestions {
					w.Write([]byte(`{"errors":[{"message":"Cannot query field 'usres' on type 'Query'. Did you mean 'users'?"}]}`))
				} else {
					w.Write([]byte(`{"errors":[{"message":"Cannot query field 'usres' on type 'Query'."}]}`))
				}
				return
			}
			// introspection
			if r.Header.Get("Content-Type") == "text/plain" && !textPlainOK {
				w.Write([]byte(`{"errors":[{"message":"content-type not allowed"}]}`))
				return
			}
			if introspectionOpen {
				w.Write([]byte(`{"data":{"__schema":{"queryType":{"name":"Query"}}}}`))
			} else {
				w.Write([]byte(`{"errors":[{"message":"GraphQL introspection is not allowed"}]}`))
			}
			return
		}
		// GET introspection
		if strings.Contains(q, "__schema") && introspectionOpen {
			w.Write([]byte(`{"data":{"__schema":{"queryType":{"name":"Query"}}}}`))
			return
		}
		w.Write([]byte(`{"errors":[{"message":"introspection disabled"}]}`))
	})
	if consolePath != "" {
		mux.HandleFunc(consolePath, func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte("<html><head><title>GraphiQL</title></head><body>console</body></html>"))
		})
	}
	return httptest.NewServer(mux)
}

func runGraphQL(t *testing.T, url string) (registry.Output, []registry.Row) {
	t.Helper()
	var rows []registry.Row
	out, err := GraphQLProbe().Run(context.Background(), registry.Input{
		Params: map[string]any{"target": []string{url}, "timeout_ms": int64(3000)},
	}, rowCollector{&rows})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return out, rows
}

type rowCollector struct{ rows *[]registry.Row }

func (rowCollector) Log(string, string)    {}
func (rowCollector) Counter(string, int64) {}
func (rowCollector) Progress(int64, int64) {}
func (c rowCollector) Row(r registry.Row)  { *c.rows = append(*c.rows, r) }

func rowsState(rows []registry.Row) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.State)
	}
	return out
}

func hasState(rows []registry.Row, state string) bool {
	for _, r := range rows {
		if r.State == state {
			return true
		}
	}
	return false
}

func TestGraphQLProbeOpenIntrospection(t *testing.T) {
	srv := gqlServer(t, true, true, true, "/graphiql")
	defer srv.Close()
	out, rows := runGraphQL(t, srv.URL+"/gql")
	for _, want := range []string{"open_introspection", "field_suggestions", "content_type_unenforced", "console_exposed"} {
		if !hasState(rows, want) {
			t.Errorf("state %s hilang; ada %v", want, rowsState(rows))
		}
	}
	if out.Summary.Counters["requests"] > graphqlMaxReq {
		t.Errorf("requests = %d melebihi cap %d", out.Summary.Counters["requests"], graphqlMaxReq)
	}
}

func TestGraphQLProbeBlocked(t *testing.T) {
	srv := gqlServer(t, false, false, false, "")
	defer srv.Close()
	_, rows := runGraphQL(t, srv.URL+"/gql")
	if !hasState(rows, "introspection_blocked") {
		t.Fatalf("introspection_blocked hilang; ada %v", rowsState(rows))
	}
	for _, not := range []string{"open_introspection", "field_suggestions", "content_type_unenforced"} {
		if hasState(rows, not) {
			t.Errorf("state %s tidak boleh ada saat introspection tertutup", not)
		}
	}
}

func TestGraphQLProbeNotGraphQL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("plain html page"))
	}))
	defer srv.Close()
	_, rows := runGraphQL(t, srv.URL+"/")
	if !hasState(rows, "not_graphql") || len(rows) != 1 {
		t.Fatalf("non-GraphQL harus berhenti jujur; ada %v", rowsState(rows))
	}
}

// TestGraphQLProbeCorpusOnly menjaga invarian "model tidak pernah
// menulis query": seluruh query yang dikirim tool harus identik dengan
// konstanta korpus (dicek lewat handler yang mencatat payload).
func TestGraphQLProbeCorpusOnly(t *testing.T) {
	var payloads []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			buf := make([]byte, 8192)
			n, _ := r.Body.Read(buf)
			payloads = append(payloads, string(buf[:n]))
		}
		w.Write([]byte(`{"data":{"__typename":"Query"}}`))
	}))
	defer srv.Close()
	runGraphQL(t, srv.URL+"/gql")
	corpus := map[string]bool{
		`{"query":"{__typename}"}`:                true,
		`{"query":"{__schema{queryType{name}}}"}`: true,
		`{"query":"{usres}"}`:                     true,
	}
	for _, p := range payloads {
		if !corpus[p] {
			t.Errorf("payload di luar korpus terkirim: %q", p)
		}
	}
}
