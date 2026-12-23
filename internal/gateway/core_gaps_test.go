package gateway

// Test wiring core-gaps (P0 traffic capture + P1 asset graph/coverage +
// retest): parsing sampel recon → aset, autolink evidence traffic:,
// asset_id temuan, closure proxy (scope + audit), klasifikasi retest.

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"agent1337/internal/registry"
	"agent1337/internal/store"
	"agent1337/internal/testutil"
	"agent1337/internal/tools"
)

var (
	gapsRegOnce sync.Once
)

// registerGapsTools mendaftarkan tool utility P0/P1 sekali saja —
// registry.Register panic untuk nama duplikat.
func registerGapsTools() {
	gapsRegOnce.Do(func() {
		for _, t := range []*registry.Tool{
			tools.FindingsCreate(), tools.FindingsUpdate(), tools.FindingsList(),
			tools.ProxyListen(), tools.ProxyStop(), tools.ProxyFlows(), tools.ProxyReplay(),
			tools.AssetUpsert(), tools.AssetList(), tools.CoverageMark(),
			tools.FindingRetest(),
		} {
			if _, ok := registry.Get(t.Name); !ok {
				registry.Register(t)
			}
		}
	})
}

// fakeProxyProvider merekam pemanggilan provider supaya test bisa
// memeriksa closure yang dirakit gateway (scope allow + record flow).
type fakeProxyProvider struct {
	mu         sync.Mutex
	startCalls int
	stopCalls  int
	replayArgs []struct {
		method, url string
		body        []byte
	}
	startRes  registry.ProxyStartResult
	replayRes ProxyReplay
	allow     func(method, targetURL string) error
	record    func(ProxyFlow)
}

func (f *fakeProxyProvider) Start(ctx context.Context, projectID, convID, addr string, rewrites []registry.ProxyRewrite,
	allow func(method, targetURL string) error, record func(ProxyFlow)) (registry.ProxyStartResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.startCalls++
	f.allow = allow
	f.record = record
	res := f.startRes
	if res.Addr == "" {
		res.Addr = addr
	}
	return res, nil
}

func (f *fakeProxyProvider) Stop(projectID string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopCalls++
	return "127.0.0.1:9999", true
}

func (f *fakeProxyProvider) Replay(ctx context.Context, method, targetURL string, headers map[string][]string, body []byte) ProxyReplay {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replayArgs = append(f.replayArgs, struct {
		method, url string
		body        []byte
	}{method, targetURL, body})
	if f.replayRes.Status == 0 {
		return ProxyReplay{Status: 200, Body: []byte("replayed"), Headers: map[string][]string{"Content-Type": {"text/plain"}}}
	}
	return f.replayRes
}

func seedFlow(t *testing.T, db *store.DB, wsID, convID, method, url, host string, status int64, body string) store.TrafficFlow {
	t.Helper()
	flow, err := db.InsertTrafficFlow(context.Background(), store.TrafficFlow{
		ProjectID: wsID, ConversationID: convID, Source: "proxy",
		Method: method, URL: url, Host: host, Scheme: "https",
		ReqHeaders: `{"User-Agent":["test"]}`, ReqBody: `id=1`,
		RespStatus: status, RespHeaders: `{"Content-Type":["text/html"]}`, RespBody: body,
		StartedAt: time.Now().Unix(),
	})
	if err != nil {
		t.Fatalf("InsertTrafficFlow: %v", err)
	}
	return flow
}

func TestAssetsFromSamples(t *testing.T) {
	cases := []struct {
		name     string
		tool     string
		samples  []string
		wantKind string
		wantVal  string
	}{
		{"discover_hosts ip", "discover_hosts", []string{"192.0.2.10"}, store.AssetIP, "192.0.2.10"},
		{"discover_hosts host", "discover_hosts", []string{"api.example.com"}, store.AssetHost, "api.example.com"},
		{"port_scan", "port_scan", []string{"192.0.2.10:443 https"}, store.AssetService, "192.0.2.10:443"},
		{"http_probe url", "http_probe", []string{"https://example.com/login 200 nginx"}, store.AssetURL, "https://example.com/login"},
		{"web_fuzz url", "web_fuzz", []string{"https://example.com/admin 403 1234"}, store.AssetURL, "https://example.com/admin"},
		{"web_crawl url", "web_crawl", []string{"https://example.com/ 200 Home"}, store.AssetURL, "https://example.com/"},
		{"dns_enum domain", "dns_enum", []string{"api.example.com → 192.0.2.1,192.0.2.2"}, store.AssetDomain, "api.example.com"},
		{"dns_records A", "dns_records", []string{"example.com A 192.0.2.5"}, store.AssetIP, "192.0.2.5"},
		{"dns_records MX domain", "dns_records", []string{"example.com. MX mail.example.com."}, store.AssetDomain, "example.com"},
		{"cert_transparency", "cert_transparency", []string{"example.com → api.example.com"}, store.AssetHost, "api.example.com"},
		{"subdomain_takeover", "subdomain_takeover", []string{"KANDIDAT sub.example.com → cname.vendor.net (githubpages)"}, store.AssetHost, "sub.example.com"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assets := assetsFromSamples(tc.tool, tc.samples)
			found := false
			for _, a := range assets {
				if a.Kind == tc.wantKind && a.Value == tc.wantVal {
					found = true
				}
			}
			if !found {
				t.Fatalf("assetsFromSamples(%q, %v) = %+v — tidak ada (%s, %s)", tc.tool, tc.samples, assets, tc.wantKind, tc.wantVal)
			}
		})
	}

	// cert_transparency error line tidak menghasilkan aset.
	if got := assetsFromSamples("cert_transparency", []string{"example.com error: timeout"}); len(got) != 0 {
		t.Fatalf("error line menghasilkan aset: %+v", got)
	}
	// dns_enum menghasilkan domain + dua IP.
	got := assetsFromSamples("dns_enum", []string{"api.example.com → 192.0.2.1,192.0.2.2"})
	if len(got) != 3 {
		t.Fatalf("dns_enum assets = %+v, mau 3 (domain + 2 ip)", got)
	}
	// http_probe menyimpan tech di field Tech.
	got = assetsFromSamples("http_probe", []string{"https://example.com/login 200 nginx php"})
	if len(got) < 1 || got[0].Tech != "nginx php" {
		t.Fatalf("http_probe tech = %+v", got)
	}
}

func TestTaskSummaryIngestsReconAssets(t *testing.T) {
	g, db := newBareGateway(t)
	registerChainTools()
	ctx := context.Background()

	conv, err := db.CreateConversation(ctx, "ingest", "ws_ingest")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	convID := conv.ID
	taskID := "t_ingest_assets"
	if err := db.CreateTask(ctx, store.Task{
		ID: taskID, ConversationID: &convID, Tool: "web_fuzz", ToolVersion: "1", Status: "completed",
		Params: "{}", Workdir: "/nowhere/" + taskID + ".tmp", CreatedAt: time.Now().Unix(),
	}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	final := filepath.Join(t.TempDir(), taskID)
	if err := os.MkdirAll(final, 0o755); err != nil {
		t.Fatal(err)
	}
	spec := registry.SummarySpec{
		Tool: "web_fuzz", Status: "completed",
		Samples: []string{
			"https://example.com/admin 200 123",
			"https://example.com/.env 403 10",
		},
	}
	raw, _ := json.Marshal(spec)
	if err := os.WriteFile(filepath.Join(final, "summary.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE tasks SET workdir = ? WHERE id = ?`, final+".tmp", taskID); err != nil {
		t.Fatal(err)
	}

	if _, _, err := g.TaskSummary(ctx, taskID); err != nil {
		t.Fatalf("TaskSummary: %v", err)
	}
	assets, err := db.ListAssets(ctx, "ws_ingest", 100)
	if err != nil {
		t.Fatalf("ListAssets: %v", err)
	}
	seen := map[string]bool{}
	for _, a := range assets {
		seen[a.Kind+"|"+a.Value] = true
	}
	if !seen["url|https://example.com/admin"] || !seen["url|https://example.com/.env"] {
		t.Fatalf("asset hasil ingest = %+v", assets)
	}
	if !seen["domain|example.com"] {
		t.Fatalf("domain host tidak ikut ter-upsert: %+v", assets)
	}

	// Percakapan tanpa proyek tidak meng-ingest apa pun.
	taskID2 := "t_ingest_noProject"
	if err := db.CreateTask(ctx, store.Task{
		ID: taskID2, Tool: "web_fuzz", ToolVersion: "1", Status: "completed",
		Params: "{}", Workdir: "/nowhere/" + taskID2 + ".tmp", CreatedAt: time.Now().Unix(),
	}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	final2 := filepath.Join(t.TempDir(), taskID2)
	if err := os.MkdirAll(final2, 0o755); err != nil {
		t.Fatal(err)
	}
	raw2, _ := json.Marshal(registry.SummarySpec{Tool: "web_fuzz", Status: "completed",
		Samples: []string{"https://other.example.net/x 200 1"}})
	if err := os.WriteFile(filepath.Join(final2, "summary.json"), raw2, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE tasks SET workdir = ? WHERE id = ?`, final2+".tmp", taskID2); err != nil {
		t.Fatal(err)
	}
	if _, _, err := g.TaskSummary(ctx, taskID2); err != nil {
		t.Fatalf("TaskSummary(no project): %v", err)
	}
	assets, _ = db.ListAssets(ctx, "ws_ingest", 100)
	for _, a := range assets {
		if a.Value == "https://other.example.net/x" {
			t.Fatalf("task tanpa proyek meng-ingest ke ws_ingest: %+v", a)
		}
	}
}

func TestFindingCreateLinksTrafficAndAsset(t *testing.T) {
	g, db := newBareGateway(t)
	registerGapsTools()
	ctx := context.Background()

	conv, err := db.CreateConversation(ctx, "f", "ws_finding")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	flow := seedFlow(t, db, "ws_finding", conv.ID, "POST", "https://example.com/login", "example.com", 500, "SQL syntax error")
	flow2 := seedFlow(t, db, "ws_finding", conv.ID, "GET", "https://example.com/health", "example.com", 200, "ok")

	res := g.Execute(ctx, "finding_create", map[string]any{
		"title":       "SQL injection on login",
		"severity":    "high",
		"asset":       "https://example.com/login",
		"body_md":     "Payload ' OR 1=1-- triggers a SQL syntax error.",
		"evidence":    "traffic:" + flow.ID + ",traffic:" + flow2.ID,
		"source_tool": "web_vuln_probe",
	}, conv.ID, nil)
	if res.Status != "ok" || res.Summary == nil {
		t.Fatalf("finding_create: status=%s err=%s", res.Status, res.Error)
	}
	id, _ := res.Summary.Fields["id"].(string)
	if id == "" {
		t.Fatalf("finding id kosong: %+v", res.Summary.Fields)
	}
	linked, err := db.FindingTrafficFlows(ctx, "ws_finding", id)
	if err != nil {
		t.Fatalf("FindingTrafficFlows: %v", err)
	}
	if len(linked) != 2 {
		t.Fatalf("traffic tertaut = %d, mau 2: %+v", len(linked), linked)
	}
	f, err := db.GetFinding(ctx, "ws_finding", id)
	if err != nil {
		t.Fatalf("GetFinding: %v", err)
	}
	if f.AssetID == "" {
		t.Fatalf("asset_id kosong setelah finding_create")
	}
	assets, _ := db.ListAssets(ctx, "ws_finding", 20)
	found := false
	for _, a := range assets {
		if a.ID == f.AssetID && a.Kind == store.AssetURL && a.Value == "https://example.com/login" {
			found = true
		}
	}
	if !found {
		t.Fatalf("aset temuan tidak ada di graf: asset_id=%q assets=%+v", f.AssetID, assets)
	}

	// finding_update ganti asset → asset_id ikut diperbarui; evidence
	// baru menambah link traffic.
	res = g.Execute(ctx, "finding_update", map[string]any{
		"id": id, "asset": "192.0.2.77",
	}, conv.ID, nil)
	if res.Status != "ok" {
		t.Fatalf("finding_update: status=%s err=%s", res.Status, res.Error)
	}
	f, _ = db.GetFinding(ctx, "ws_finding", id)
	if f.Asset != "192.0.2.77" || f.AssetID == "" {
		t.Fatalf("asset update = %q asset_id=%q", f.Asset, f.AssetID)
	}
	assets, _ = db.ListAssets(ctx, "ws_finding", 20)
	foundIP := false
	for _, a := range assets {
		if a.ID == f.AssetID && a.Kind == store.AssetIP && a.Value == "192.0.2.77" {
			foundIP = true
		}
	}
	if !foundIP {
		t.Fatalf("aset IP hasil update tidak ada: %+v", assets)
	}

	// Percakapan umum ditolak (tool menolak jujur).
	other, _ := db.CreateConversation(ctx, "umum", "")
	res = g.Execute(ctx, "finding_create", map[string]any{
		"title": "x", "severity": "low", "asset": "example.com", "body_md": "y",
	}, other.ID, nil)
	if res.Status != "error" {
		t.Fatalf("finding_create tanpa proyek: status=%s", res.Status)
	}
}

func TestProxyExtrasAuditAndScope(t *testing.T) {
	g, dir := newTestGatewayDir(t)
	registerGapsTools()
	fake := &fakeProxyProvider{startRes: registry.ProxyStartResult{Addr: "127.0.0.1:18080", CACert: "/tmp/ca.pem"}}
	g.SetProxyProvider(fake)
	ctx := context.Background()

	conv, err := g.db.CreateConversation(ctx, "p", "ws_proxy")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	saveGuardScope(t, g.db, "ws_proxy", true)

	// proxy_listen
	res := g.Execute(ctx, "proxy_listen", map[string]any{
		"addr":     "127.0.0.1:0",
		"rewrites": []map[string]any{{"match": "http://", "replace": "https://"}},
	}, conv.ID, nil)
	if res.Status != "ok" || res.Summary == nil {
		t.Fatalf("proxy_listen: status=%s err=%s", res.Status, res.Error)
	}
	if addr, _ := res.Summary.Fields["addr"].(string); addr != "127.0.0.1:18080" {
		t.Fatalf("addr = %q", addr)
	}
	if fake.startCalls != 1 {
		t.Fatalf("startCalls = %d", fake.startCalls)
	}
	if !testutil.AuditHasEvent(t, dir, "proxy.start") {
		t.Fatalf("audit proxy.start tidak tertulis")
	}

	// allow closure: scope guard aktif — in-scope lolos, exclusion ditolak.
	if err := fake.allow("GET", "https://example.com/x"); err != nil {
		t.Fatalf("in-scope ditolak: %v", err)
	}
	if err := fake.allow("GET", "https://forbidden.example.com/x"); err == nil {
		t.Fatalf("exclusion lolos dari scope guard")
	}
	if err := fake.allow("GET", "https://evil.net/x"); err == nil {
		t.Fatalf("di luar scope lolos dari scope guard")
	}

	// record closure menulis flow ke arsip proyek.
	fake.record(ProxyFlow{
		Method: "GET", URL: "https://example.com/a", Host: "example.com", Scheme: "https",
		ReqHeaders: http.Header{"User-Agent": {"ua"}}, ReqBody: []byte("q=1"),
		RespStatus: 200, RespHeaders: http.Header{"Content-Type": {"text/html"}}, RespBody: []byte("hello"),
		DurationMS: 42, StartedAt: time.Now().Unix(),
	})
	flows, err := g.db.ListTrafficFlows(ctx, "ws_proxy", store.TrafficFilter{Limit: 10})
	if err != nil || len(flows) != 1 {
		t.Fatalf("flow terekam = %d err=%v", len(flows), err)
	}
	if flows[0].Source != "proxy" || flows[0].URL != "https://example.com/a" || flows[0].RespBody != "hello" {
		t.Fatalf("flow = %+v", flows[0])
	}

	// proxy_flows
	res = g.Execute(ctx, "proxy_flows", map[string]any{"host": "example.com"}, conv.ID, nil)
	if res.Status != "ok" || res.Summary == nil {
		t.Fatalf("proxy_flows: status=%s err=%s", res.Status, res.Error)
	}
	if len(res.Summary.Samples) != 1 || res.Summary.Samples[0] == "" {
		t.Fatalf("proxy_flows samples = %v", res.Summary.Samples)
	}

	// proxy_replay by flow_id: target dibaca dari arsip, flow replay baru
	// tercatat dengan source "replay", audit proxy.replay.
	orig := seedFlow(t, g.db, "ws_proxy", conv.ID, "POST", "https://example.com/api", "example.com", 200, "orig")
	res = g.Execute(ctx, "proxy_replay", map[string]any{"flow_id": orig.ID}, conv.ID, nil)
	if res.Status != "ok" || res.Summary == nil {
		t.Fatalf("proxy_replay: status=%s err=%s", res.Status, res.Error)
	}
	if len(fake.replayArgs) != 1 || fake.replayArgs[0].method != "POST" ||
		fake.replayArgs[0].url != "https://example.com/api" || string(fake.replayArgs[0].body) != "id=1" {
		t.Fatalf("replayArgs = %+v", fake.replayArgs)
	}
	savedID, _ := res.Summary.Fields["saved_flow_id"].(string)
	if savedID == "" || savedID == orig.ID {
		t.Fatalf("saved_flow_id = %q (orig %q)", savedID, orig.ID)
	}
	replayed, err := g.db.GetTrafficFlow(ctx, "ws_proxy", savedID)
	if err != nil {
		t.Fatalf("GetTrafficFlow(replay): %v", err)
	}
	if replayed.Source != "replay" || replayed.RespBody != "replayed" {
		t.Fatalf("replayed flow = %+v", replayed)
	}
	if !testutil.AuditHasEvent(t, dir, "proxy.replay") {
		t.Fatalf("audit proxy.replay tidak tertulis")
	}

	// proxy_replay ke URL di luar scope ditolak scope guard (outcome rejected).
	res = g.Execute(ctx, "proxy_replay", map[string]any{"url": "https://evil.net/z"}, conv.ID, nil)
	if res.Status != "error" {
		t.Fatalf("replay di luar scope: status=%s err=%s", res.Status, res.Error)
	}
	if len(fake.replayArgs) != 1 {
		t.Fatalf("provider Replay dipanggil untuk URL di luar scope")
	}

	// proxy_stop
	res = g.Execute(ctx, "proxy_stop", map[string]any{}, conv.ID, nil)
	if res.Status != "ok" || res.Summary == nil {
		t.Fatalf("proxy_stop: status=%s err=%s", res.Status, res.Error)
	}
	if fake.stopCalls != 1 || !testutil.AuditHasEvent(t, dir, "proxy.stop") {
		t.Fatalf("stopCalls=%d audit proxy.stop=%v", fake.stopCalls, testutil.AuditHasEvent(t, dir, "proxy.stop"))
	}

	// proxy_listen tanpa provider → errProxyUnavailable (error jujur).
	g.SetProxyProvider(nil)
	res = g.Execute(ctx, "proxy_listen", map[string]any{}, conv.ID, nil)
	if res.Status != "error" {
		t.Fatalf("proxy_listen tanpa provider: status=%s", res.Status)
	}
}

func TestAssetAndCoverageTools(t *testing.T) {
	g, dir := newTestGatewayDir(t)
	registerGapsTools()
	ctx := context.Background()

	conv, err := g.db.CreateConversation(ctx, "g", "ws_graph")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}

	res := g.Execute(ctx, "asset_upsert", map[string]any{
		"kind": "host", "value": "API.Example.com", "host": "api.example.com", "ip": "192.0.2.9", "tech": "nginx",
	}, conv.ID, nil)
	if res.Status != "ok" || res.Summary == nil {
		t.Fatalf("asset_upsert: status=%s err=%s", res.Status, res.Error)
	}
	if v, _ := res.Summary.Fields["value"].(string); v != "api.example.com" {
		t.Fatalf("value dinormalisasi = %q", v)
	}
	if !testutil.AuditHasEvent(t, dir, "asset.upsert") {
		t.Fatalf("audit asset.upsert tidak tertulis")
	}

	res = g.Execute(ctx, "asset_list", map[string]any{"kind": "host"}, conv.ID, nil)
	if res.Status != "ok" || res.Summary == nil {
		t.Fatalf("asset_list: status=%s err=%s", res.Status, res.Error)
	}
	if cnt, _ := res.Summary.Counters["assets"]; cnt != 1 {
		t.Fatalf("asset_list count = %d (%+v)", cnt, res.Summary.Counters)
	}

	res = g.Execute(ctx, "coverage_mark", map[string]any{
		"asset": "api.example.com", "technique": "sqli", "status": "tested", "note": "no injectable params",
	}, conv.ID, nil)
	if res.Status != "ok" || res.Summary == nil {
		t.Fatalf("coverage_mark: status=%s err=%s", res.Status, res.Error)
	}
	if !testutil.AuditHasEvent(t, dir, "coverage.mark") {
		t.Fatalf("audit coverage.mark tidak tertulis")
	}
	counts, err := g.db.CoverageCounts(ctx, "ws_graph")
	if err != nil || counts["tested"] != 1 {
		t.Fatalf("coverage counts = %+v err=%v", counts, err)
	}

	// Percakapan umum → penolakan jujur untuk kedua tool.
	other, _ := g.db.CreateConversation(ctx, "umum", "")
	denied := []struct {
		name string
		args map[string]any
	}{
		{"asset_upsert", map[string]any{"kind": "host", "value": "x.example.com"}},
		{"coverage_mark", map[string]any{"asset": "x", "technique": "y"}},
	}
	for _, d := range denied {
		res = g.Execute(ctx, d.name, d.args, other.ID, nil)
		if res.Status != "error" {
			t.Fatalf("%s tanpa proyek: status=%s", d.name, res.Status)
		}
	}
}

var (
	retestToolOnce sync.Once
)

// registerRetestFixture mendaftarkan tool scanner fixture untuk retest:
// mengembalikan counter "hits" dari param hits (1 = verified, 0 = not
// reproduced), status selalu ok.
func registerRetestFixture() {
	retestToolOnce.Do(func() {
		registry.Register(&registry.Tool{
			Name:     "gaps_retest_fixture",
			Version:  "0.0.1",
			Category: "scanner",
			Kind:     registry.KindScanner,
			Params: []registry.Param{
				{Name: "target", Type: registry.ParamString, Required: true},
				{Name: "hits", Type: registry.ParamInt, Default: int64(0)},
			},
			RiskLevel: registry.RiskMedium,
			Run: func(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
				var hits int64
				switch v := in.Params["hits"].(type) {
				case int64:
					hits = v
				case int:
					hits = int64(v)
				case float64:
					hits = int64(v)
				}
				if hits > 0 {
					ev.Counter("hits", hits)
				}
				return registry.Output{Summary: registry.SummarySpec{
					Tool: "gaps_retest_fixture", Status: "ok",
					Counters: map[string]int64{"hits": hits},
				}}, nil
			},
		})
	})
}

func TestFindingRetestOutcome(t *testing.T) {
	g, dir := newTestGatewayDir(t)
	registerGapsTools()
	registerRetestFixture()
	ctx := context.Background()

	conv, err := g.db.CreateConversation(ctx, "r", "ws_retest")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	convID := conv.ID
	taskID := "t_retest_orig"
	if err := g.db.CreateTask(ctx, store.Task{
		ID: taskID, ConversationID: &convID, Tool: "gaps_retest_fixture", ToolVersion: "0.0.1",
		Status: "completed", Params: `{"target":"https://example.com","hits":1}`,
		Workdir: "/nowhere/" + taskID, CreatedAt: time.Now().Unix(),
	}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	finding, err := g.db.InsertFinding(ctx, store.Finding{
		ProjectID: "ws_retest", ConversationID: convID,
		Title: "Fixture finding", Severity: "high", Asset: "example.com",
		BodyMD: "x", SourceTool: "gaps_retest_fixture",
		Evidence: `["task:` + taskID + `"]`,
	})
	if err != nil {
		t.Fatalf("InsertFinding: %v", err)
	}

	res := g.Execute(ctx, "finding_retest", map[string]any{
		"finding_id": finding.ID, "note": "re-verified", "to_state": "submitted",
	}, convID, nil)
	if res.Status != "ok" || res.Summary == nil {
		t.Fatalf("finding_retest: status=%s err=%s", res.Status, res.Error)
	}
	if res.Summary.Fields["result"] != store.RetestVerified {
		t.Fatalf("result = %v (%+v)", res.Summary.Fields["result"], res.Summary.Fields)
	}
	if res.Summary.Fields["state"] != store.FindingSubmitted {
		t.Fatalf("state = %v", res.Summary.Fields["state"])
	}
	retests, err := g.db.ListFindingRetests(ctx, "ws_retest", finding.ID)
	if err != nil || len(retests) != 1 {
		t.Fatalf("retests = %+v err=%v", retests, err)
	}
	if retests[0].Result != store.RetestVerified || retests[0].Tool != "gaps_retest_fixture" || retests[0].Note != "re-verified" {
		t.Fatalf("retest row = %+v", retests[0])
	}
	if retests[0].TaskID == "" || retests[0].TaskID == taskID {
		t.Fatalf("retest task id = %q", retests[0].TaskID)
	}
	f, err := g.db.GetFinding(ctx, "ws_retest", finding.ID)
	if err != nil || f.State != store.FindingSubmitted {
		t.Fatalf("finding state = %q err=%v", f.State, err)
	}
	events, err := g.db.FindingEvents(ctx, "ws_retest", finding.ID)
	if err != nil || len(events) != 1 || events[0].ToState != store.FindingSubmitted {
		t.Fatalf("finding events = %+v err=%v", events, err)
	}
	if !testutil.AuditHasEvent(t, dir, "finding.retest") {
		t.Fatalf("audit finding.retest tidak tertulis")
	}

	// to_state tidak sah (submitted → draft) → state tetap.
	res = g.Execute(ctx, "finding_retest", map[string]any{
		"finding_id": finding.ID, "to_state": "resolved",
	}, convID, nil)
	if res.Status != "ok" || res.Summary == nil {
		t.Fatalf("finding_retest ke-2: status=%s err=%s", res.Status, res.Error)
	}
	if res.Summary.Fields["state"] != store.FindingSubmitted {
		t.Fatalf("state berubah lewat edge tidak sah: %v", res.Summary.Fields["state"])
	}
	// source_tool tak punya task asal → error jujur dari closure.
	other, _ := g.db.InsertFinding(ctx, store.Finding{
		ProjectID: "ws_retest", ConversationID: convID,
		Title: "No tool", Severity: "low", Asset: "example.com",
		BodyMD: "x", SourceTool: "gaps_missing_tool",
	})
	res = g.Execute(ctx, "finding_retest", map[string]any{"finding_id": other.ID}, convID, nil)
	if res.Status != "error" {
		t.Fatalf("finding_retest source_tool hilang: status=%s err=%s", res.Status, res.Error)
	}
	if !strings.Contains(res.Error, "task asal") {
		t.Fatalf("error message = %q", res.Error)
	}
}

func TestClassifyRetestStates(t *testing.T) {
	cases := []struct {
		name string
		spec *registry.SummarySpec
		want string
	}{
		{"nil", nil, store.RetestInconclusive},
		{"verified hits", &registry.SummarySpec{Status: "completed", Counters: map[string]int64{"hits": 2}}, store.RetestVerified},
		{"verified findings", &registry.SummarySpec{Status: "completed", Counters: map[string]int64{"findings": 1}}, store.RetestVerified},
		{"not reproduced", &registry.SummarySpec{Status: "completed", Counters: map[string]int64{"hits": 0}}, store.RetestNotReproduced},
		{"failed", &registry.SummarySpec{Status: "failed", Counters: map[string]int64{"hits": 1}}, store.RetestInconclusive},
		{"canceled", &registry.SummarySpec{Status: "canceled"}, store.RetestInconclusive},
		{"paused", &registry.SummarySpec{Status: "paused"}, store.RetestInconclusive},
		{"errors only", &registry.SummarySpec{Status: "completed_with_errors", Counters: map[string]int64{"errors": 1}}, store.RetestInconclusive},
		{"errors with progress", &registry.SummarySpec{Status: "completed_with_errors", Counters: map[string]int64{"errors": 1, "targets": 5}}, store.RetestInconclusive},
		{"errors beyond cap", &registry.SummarySpec{Status: "completed_with_errors", Counters: map[string]int64{"errors": 1, "a": 1, "b": 1}}, store.RetestNotReproduced},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyRetest(tc.spec, nil); got != tc.want {
				t.Fatalf("classifyRetest = %q, mau %q", got, tc.want)
			}
		})
	}
}

func TestFindingCreateRequiresProjectForExtraParams(t *testing.T) {
	// Sanity: proxy_replay butuh flow_id atau url (validasi param tool).
	g := newTestGateway(t)
	registerGapsTools()
	ctx := context.Background()
	conv, err := g.db.CreateConversation(ctx, "p", "ws_validate")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	res := g.Execute(ctx, "proxy_replay", map[string]any{}, conv.ID, nil)
	if res.Status != "error" {
		t.Fatalf("proxy_replay kosong: status=%s err=%s", res.Status, res.Error)
	}
	// Rewrites malformed ditolak validasi tool.
	res = g.Execute(ctx, "proxy_listen", map[string]any{"rewrites": []map[string]any{{"match": ""}}}, conv.ID, nil)
	if res.Status != "error" {
		t.Fatalf("rewrites match kosong: status=%s err=%s", res.Status, res.Error)
	}
}
