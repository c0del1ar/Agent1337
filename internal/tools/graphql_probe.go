package tools

// graphql_probe — cek miskonfigurasi GraphQL umum dengan korpus query
// TETAP (issue #27). Model memilih endpoint; query, path console, dan
// typo field TIDAK PERNAH datang dari model.
//
// Pemeriksaan (urutan tetap, semua payload hardcoded):
//   - baseline `{__typename}` membuktikan endpoint benar GraphQL;
//     gagal → state not_graphql, berhenti jujur.
//   - introspection POST (`{__schema{queryType{name}}}`) dan GET —
//     terbuka bila data.__schema hadir; kedua ditolak →
//     introspection_blocked (negatif tetap dicatat).
//   - field suggestions: field typo tetap `usres` — kandidat bila error
//     menyebut "did you mean".
//   - content-type enforcemen: introspection ulang sebagai text/plain —
//     diterima → content_type_unenforced (relevan CSRF).
//   - console path tetap (/graphiql, /graphql, /graphql-ui, /playground,
//     /altair): console_exposed bila 200 + marker HTML konsol dikenal.
//
// Cap keras: ≤9 request, respons ≤1 MB, MaxTargets 1, RiskMedium.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"agent1337/internal/registry"
)

const (
	graphqlMaxReq  = 10 // baseline + intro POST + intro GET + typo + text/plain + ≤5 console
	graphqlMaxBody = 1 << 20
)

// graphqlQueries korpus query — satu-satunya payload yang pernah dikirim.
var (
	graphqlBaseline = map[string]any{"query": "{__typename}"}
	graphqlIntro    = map[string]any{"query": "{__schema{queryType{name}}}"}
	graphqlTypo     = map[string]any{"query": "{usres}"}
)

// graphqlConsolePaths + marker HTML-nya (deteksi konsol, bukan sekadar
// status 200 — /console generik milik app mana pun, bukan konsol GraphQL).
var graphqlConsoleChecks = []struct {
	Path    string
	Markers []string
}{
	{"/graphiql", []string{"GraphiQL", "graphiql"}},
	{"/graphql", []string{"GraphiQL", "graphiql", "GraphQL Playground", "graphql-playground", "Altair", "Apollo Sandbox"}},
	{"/graphql-ui", []string{"GraphiQL", "graphiql"}},
	{"/playground", []string{"GraphQL Playground", "graphql-playground"}},
	{"/altair", []string{"Altair"}},
}

// GraphQLProbe mengembalikan definisi tool `graphql_probe`.
func GraphQLProbe() *registry.Tool {
	return &registry.Tool{
		Name:       "graphql_probe",
		Version:    "1.0.0",
		Category:   "web",
		Kind:       registry.KindScanner,
		RiskLevel:  registry.RiskMedium,
		InputKind:  registry.InputNetwork,
		MitreID:    "T1190",
		MitreName:  "Exploit Public-Facing Application",
		MaxTargets: 1,
		Description: "Fixed-corpus GraphQL misconfiguration check on ONE user-designated endpoint: baseline __typename (must prove it is GraphQL), introspection via POST and GET (blocked is reported too), field-suggestion leakage from a fixed typo, content-type enforcement (text/plain re-post, CSRF-relevant), and known console paths (GraphiQL/Playground/Altair markers). " +
			"No payload, query, or path is ever model-supplied; hard cap of 10 requests. Findings feed finding_create (VRT: sensitive_data_exposure.graphql_introspection_enabled).",
		Params: []registry.Param{
			{Name: "target", Type: registry.ParamURL, Required: true,
				Description: "Single GraphQL endpoint URL, http(s)://host/path"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(8000), Min: i64(500), Max: i64(30000),
				Description: "Per-request timeout in milliseconds"},
			authProfileParam(),
		},
		Run: runGraphQLProbe,
	}
}

// graphqlResp body respons terbatas + status.
type graphqlResp struct {
	status int
	body   string
}

func runGraphQLProbe(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	if err := requireAuthResolved(in); err != nil {
		return registry.Output{}, err
	}
	target := jwtSingleTarget(in.Params, "target")
	if target == "" || (!strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://")) {
		return registry.Output{}, fmt.Errorf("target harus satu URL http(s)://…")
	}
	timeoutMs := int(intParam(in.Params, "timeout_ms", 8000))
	if timeoutMs < 500 {
		timeoutMs = 500
	}
	if timeoutMs > 30000 {
		timeoutMs = 30000
	}
	client := newExploitClient()
	client.h.Timeout = time.Duration(timeoutMs) * time.Millisecond
	client.h = authClient(client.h, in.Extra)

	ev.Progress(0, 1)
	res := graphqlProbeOne(ctx, client, target)
	ev.Progress(1, 1)

	for k, v := range res.counters {
		ev.Counter(k, v)
	}
	for _, r := range res.rows {
		ev.Row(r)
	}
	samples := make([]string, 0, len(res.rows))
	for _, r := range res.rows {
		samples = append(samples, fmt.Sprintf("%s @ %s", r.State, r.Target))
	}
	return registry.Output{Summary: registry.SummarySpec{
		Tool: "graphql_probe", Status: "ok",
		Counters: res.counters,
		Samples:  samples,
		Notes: []string{
			"queries are a fixed corpus — model never authors GraphQL; negative results (introspection_blocked) are recorded on purpose",
		},
	}}, nil
}

type graphqlOutcome struct {
	counters map[string]int64
	rows     []registry.Row
}

// graphqlPostOne kirim satu POST JSON. n menukar anggaran request.
func graphqlPost(ctx context.Context, c *vulnClient, target string, payload map[string]any, contentType string, n *int) (graphqlResp, error) {
	if *n >= graphqlMaxReq {
		return graphqlResp{}, fmt.Errorf("budget request habis")
	}
	*n++
	body, err := json.Marshal(payload)
	if err != nil {
		return graphqlResp{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(string(body)))
	if err != nil {
		return graphqlResp{}, err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", c.ua)
	return graphqlDo(c, req)
}

func graphqlGet(ctx context.Context, c *vulnClient, target, rawQuery string, n *int) (graphqlResp, error) {
	if *n >= graphqlMaxReq {
		return graphqlResp{}, fmt.Errorf("budget request habis")
	}
	*n++
	u, err := url.Parse(target)
	if err != nil {
		return graphqlResp{}, err
	}
	if rawQuery != "" {
		q := u.Query()
		q.Set("query", rawQuery)
		u.RawQuery = q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return graphqlResp{}, err
	}
	req.Header.Set("User-Agent", c.ua)
	return graphqlDo(c, req)
}

func graphqlDo(c *vulnClient, req *http.Request) (graphqlResp, error) {
	resp, err := c.h.Do(req)
	if err != nil {
		return graphqlResp{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, graphqlMaxBody))
	return graphqlResp{status: resp.StatusCode, body: string(raw)}, nil
}

// gqlData mem-parse respons GraphQL dan melaporkan data.<field> ada.
func gqlHasData(body, field string) bool {
	var doc struct {
		Data map[string]json.RawMessage `json:"data"`
		Errs []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal([]byte(body), &doc); err != nil || doc.Data == nil {
		return false
	}
	raw, ok := doc.Data[field]
	return ok && string(raw) != "null"
}

func gqlErrorText(body string) string {
	var doc struct {
		Errs []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	_ = json.Unmarshal([]byte(body), &doc)
	if len(doc.Errs) == 0 {
		return ""
	}
	return strings.ToLower(doc.Errs[0].Message)
}

// graphqlProbeOne menjalankan seluruh urutan pemeriksaan.
func graphqlProbeOne(ctx context.Context, c *vulnClient, target string) graphqlOutcome {
	out := graphqlOutcome{counters: map[string]int64{"requests": 0}}
	row := func(state, detail string, extra map[string]any) {
		out.counters[state]++
		out.rows = append(out.rows, registry.Row{
			Target: target, State: state, Detail: sanitizeDetail(detail),
			Extra: marshalAny(extra),
		})
	}
	n := 0

	// 1. Baseline: buktikan endpoint GraphQL. Tanpa ini, "introspection
	// blocked" tidak bisa dibedakan dari "bukan GraphQL".
	base, err := graphqlPost(ctx, c, target, graphqlBaseline, "application/json", &n)
	out.counters["requests"] = int64(n)
	if err != nil || base.status >= 500 || !gqlHasData(base.body, "__typename") {
		detail := "endpoint tidak menjawab {__typename} sebagai GraphQL"
		if err != nil {
			detail += fmt.Sprintf(" (%v)", err)
		} else if base.body != "" {
			detail += fmt.Sprintf(" (status %d)", base.status)
		}
		row("not_graphql", detail, nil)
		return out
	}

	// 2. Introspection POST lalu GET.
	introPost, err := graphqlPost(ctx, c, target, graphqlIntro, "application/json", &n)
	out.counters["requests"] = int64(n)
	introOpen := err == nil && gqlHasData(introPost.body, "__schema")
	if !introOpen {
		if introGet, err := graphqlGet(ctx, c, target, "{__schema{queryType{name}}}", &n); err == nil {
			out.counters["requests"] = int64(n)
			introOpen = gqlHasData(introGet.body, "__schema")
		}
	}
	if introOpen {
		row("open_introspection",
			"__schema terbaca tanpa autentikasi — seluruh skema terekspos",
			map[string]any{"severity": "medium", "vrt": "sensitive_data_exposure.graphql_introspection_enabled"})
	} else {
		// Negatif tetap dicatat: konteks penting untuk laporan.
		hint := ""
		if msg := gqlErrorText(introPost.body); msg != "" &&
			(strings.Contains(msg, "introspection") || strings.Contains(msg, "disabled")) {
			hint = " — server menyatakan introspection dinonaktifkan"
		}
		row("introspection_blocked", "introspection ditolak (POST dan GET)"+hint, nil)
	}

	// 3. Field suggestion: typo tetap; kandidat bila error menawarkan
	// koreksi ("did you mean") — tidak pernah diklaim tanpa kalimat itu.
	if typo, err := graphqlPost(ctx, c, target, graphqlTypo, "application/json", &n); err == nil {
		out.counters["requests"] = int64(n)
		msg := gqlErrorText(typo.body)
		if strings.Contains(msg, "did you mean") {
			row("field_suggestions",
				"error menawarkan koreksi field untuk typo — skema bocor lewat pesan error",
				map[string]any{"severity": "low"})
		}
	}

	// 4. Content-type enforcement: ulang introspection sebagai text/plain.
	// Hanya bermakna bila introspection terbuka; kalau tertutup, penolakan
	// text/plain tidak membuktikan apa pun.
	if introOpen {
		if tp, err := graphqlPost(ctx, c, target, graphqlIntro, "text/plain", &n); err == nil {
			out.counters["requests"] = int64(n)
			if gqlHasData(tp.body, "__schema") {
				row("content_type_unenforced",
					"introspection diterima sebagai text/plain — konten-type tidak diperiksa (relevan CSRF)",
					map[string]any{"severity": "low"})
			}
		}
	}

	// 5. Console paths (GET, marker HTML dikenal). Konsol hampir selalu
	// di root host (graphiql.example.com / example.com/graphiql), bukan
	// di bawah path endpoint — probe host-relative.
	root := target
	if pu, err := url.Parse(target); err == nil {
		root = pu.Scheme + "://" + pu.Host
	}
	for _, cc := range graphqlConsoleChecks {
		if n >= graphqlMaxReq {
			break
		}
		u := strings.TrimRight(root, "/") + cc.Path
		resp, err := graphqlGet(ctx, c, u, "", &n)
		out.counters["requests"] = int64(n)
		if err != nil || resp.status != 200 {
			continue
		}
		lower := strings.ToLower(resp.body)
		for _, m := range cc.Markers {
			if strings.Contains(lower, strings.ToLower(m)) {
				row("console_exposed", fmt.Sprintf("konsol GraphQL di %s (marker %q)", u, m),
					map[string]any{"severity": "low", "path": cc.Path, "marker": m})
				break
			}
		}
	}

	return out
}
