package tools

// hacktivity_search — riset dedup untuk bug bounty (issue #24):
// mencari LAPORAN TERDISKLOSURE di Hacker One lewat Hacker API resmi.
// PASIF terhadap target: tidak ada trafik apa pun ke target — hanya
// api.hackerone.com yang dihubungi, memakai token user yang di-inject
// gateway lewat Extra (bukan param model; token tidak pernah
// model-visible). Berguna sebelum finding_create: hindari duplikat.
//
// Utility inline (bukan task): satu panggilan GraphQL, hasilnya
// langsung di Summary untuk giliran berjalan — persis kebutuhan dedup.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"agent1337/internal/registry"
)

// h1HacktivityEndpoint var (bukan const) agar test mengarahkannya ke
// httptest server — tidak ada trafik ke api.hackerone.com dari suite.
var h1HacktivityEndpoint = "https://api.hackerone.com/graphql"

const h1HacktivityQuery = `query($q: String!, $first: Int!) {
  hacktivity(query: $q, first: $first) {
    edges { node { ... on Report {
      _id url title disclosed_at severity_rating
      cve_ids weakness { name }
      team { handle name }
    } } }
  }
}`

// HacktivitySearch mengembalikan definisi tool `hacktivity_search`.
func HacktivitySearch() *registry.Tool {
	return &registry.Tool{
		Name:      "hacktivity_search",
		Version:   "1.0.0",
		Category:  "analysis",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskMedium,
		InputKind: registry.InputNone,
		Description: "Search HackerOne DISCLOSED reports (hacktivity) via the official Hacker API for dedup research before filing a finding — zero traffic to any target. " +
			"The HackerOne token is supplied by the app (Settings → project Scope panel), never by the model. Results list title, severity, weakness/CVE, program handle, and report URL; use them to avoid duplicate reports, not as proof.",
		Params: []registry.Param{
			{Name: "query", Type: registry.ParamString,
				Description: "Free-text search (title/weakness), e.g. \"graphql introspection\""},
			{Name: "program_handle", Type: registry.ParamString,
				Description: "Program handle, e.g. acme — limits results to that program"},
			{Name: "limit", Type: registry.ParamInt, Default: int64(10), Min: i64(1), Max: i64(25),
				Description: "Max results"},
		},
		Run: runHacktivitySearch,
	}
}

func runHacktivitySearch(ctx context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	q := strings.TrimSpace(rawStringParam(in.Params, "query"))
	handle := strings.TrimSpace(rawStringParam(in.Params, "program_handle"))
	if q == "" && handle == "" {
		return registry.Output{}, fmt.Errorf("isi query atau program_handle (salah satu)")
	}
	search := q
	if handle != "" {
		search = strings.TrimSpace(handle + " " + q)
	}
	limit := int(intParam(in.Params, "limit", 10))
	if limit < 1 {
		limit = 1
	}
	if limit > 25 {
		limit = 25
	}

	token, _ := in.Extra["h1_token"].(string)
	if strings.TrimSpace(token) == "" {
		return registry.Output{}, fmt.Errorf("token Hacker One belum diatur — setel di panel Scope proyek (Settings → Scope), lalu ulangi")
	}

	body, err := json.Marshal(map[string]any{
		"query":     h1HacktivityQuery,
		"variables": map[string]any{"q": search, "first": limit},
	})
	if err != nil {
		return registry.Output{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h1HacktivityEndpoint, bytes.NewReader(body))
	if err != nil {
		return registry.Output{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if !strings.Contains(token, ":") {
		token += ":"
	}
	req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(token)))

	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return registry.Output{}, fmt.Errorf("hacktivity: %w", err)
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return registry.Output{}, fmt.Errorf("hacktivity: token ditolak (401) — periksa token di panel Scope")
	}
	if resp.StatusCode != http.StatusOK {
		return registry.Output{}, fmt.Errorf("hacktivity: Hacker One menjawab %s", resp.Status)
	}

	var doc struct {
		Data struct {
			Hacktivity struct {
				Edges []struct {
					Node struct {
						ID        string   `json:"_id"`
						URL       string   `json:"url"`
						Title     string   `json:"title"`
						Disclosed string   `json:"disclosed_at"`
						Severity  string   `json:"severity_rating"`
						CVEs      []string `json:"cve_ids"`
						Weakness  struct {
							Name string `json:"name"`
						} `json:"weakness"`
						Team struct {
							Handle string `json:"handle"`
							Name   string `json:"name"`
						} `json:"team"`
					} `json:"node"`
				} `json:"edges"`
			} `json:"hacktivity"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return registry.Output{}, fmt.Errorf("hacktivity: respons tidak bisa dibaca: %w", err)
	}
	if len(doc.Errors) > 0 {
		return registry.Output{}, fmt.Errorf("hacktivity: Hacker One: %s", doc.Errors[0].Message)
	}

	var samples []string
	n := 0
	for _, e := range doc.Data.Hacktivity.Edges {
		r := e.Node
		if r.Title == "" && r.URL == "" {
			continue
		}
		n++
		line := fmt.Sprintf("%s [%s] @%s — %s", r.Title, r.Severity, r.Team.Handle, r.URL)
		if r.Disclosed != "" {
			line += " (" + strings.SplitN(r.Disclosed, "T", 2)[0] + ")"
		}
		if r.Weakness.Name != "" {
			line += " — " + r.Weakness.Name
		}
		if len(r.CVEs) > 0 {
			line += " — " + strings.Join(r.CVEs, ",")
		}
		samples = append(samples, line)
	}
	if n == 0 {
		samples = append(samples, "tidak ada laporan terdisklosure yang cocok — bukan bukti belum pernah dilaporkan (hanya hasil pencarian)")
	}
	return registry.Output{Summary: registry.SummarySpec{
		Tool: "hacktivity_search", Status: "ok",
		Counters: map[string]int64{"reports": int64(n)},
		Samples:  samples,
		Notes:    []string{"hasil pencarian terdisklosure untuk dedup — bukan bukti eksploitasi; trafik hanya ke api.hackerone.com, tidak pernah ke target"},
	}}, nil
}
