package gateway

// Jembatan traffic capture proxy (P0 core-gaps). Gateway tidak
// mengimpor internal/proxy: provider di-inject main (pola
// SetBrowserProvider) dan hanya memperlihatkan operasi primitif yang
// dibutuhkan closure Extra. Closure terikat proyek percakapan
// (WorkspaceIDFor) dirakit di projectExtrasFor.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"

	"agent1337/internal/audit"
	"agent1337/internal/proctree"
	"agent1337/internal/programs"
	"agent1337/internal/registry"
	"agent1337/internal/store"
)

// ProxyFlow satu request/response yang ditangkap provider proxy.
type ProxyFlow struct {
	Method      string
	URL         string
	Host        string
	Scheme      string
	ReqHeaders  map[string][]string
	ReqBody     []byte
	RespStatus  int
	RespHeaders map[string][]string
	RespBody    []byte
	DurationMS  int64
	StartedAt   int64
}

// ProxyReplay hasil replay request.
type ProxyReplay struct {
	Status  int
	Headers map[string][]string
	Body    []byte
	Err     string
}

// ProxyProvider diimplementasikan adapter di main yang membungkus
// internal/proxy.Manager. Start memanggil record untuk setiap flow
// selesai dan allow untuk memutuskan scope sebelum forwarding.
type ProxyProvider interface {
	Start(ctx context.Context, projectID, convID, addr string, rewrites []registry.ProxyRewrite,
		allow func(method, targetURL string) error, record func(ProxyFlow)) (registry.ProxyStartResult, error)
	Stop(projectID string) (addr string, stopped bool)
	Replay(ctx context.Context, method, targetURL string, headers map[string][]string, body []byte) ProxyReplay
}

// SetProxyProvider memasang provider traffic capture. Dipanggil main
// setelah manager proxy dibuat.
func (g *Gateway) SetProxyProvider(p ProxyProvider) { g.proxy = p }

// isEphemeralConv melapor apakah percakapan adalah sesi Private/Ephemeral.
func (g *Gateway) isEphemeralConv(ctx context.Context, convID string) bool {
	if g.db == nil || convID == "" {
		return false
	}
	conv, err := g.db.GetConversation(ctx, convID)
	return err == nil && conv.Ephemeral
}

// DropEphemeralTraffic membuang flow in-memory milik percakapan private
// yang sudah ditutup.
func (g *Gateway) DropEphemeralTraffic(convID string) {
	g.ephMu.Lock()
	delete(g.ephFlows, convID)
	g.ephMu.Unlock()
}

func (g *Gateway) appendEphemeralTraffic(convID string, f store.TrafficFlow) store.TrafficFlow {
	if f.ID == "" {
		f.ID = "tf_" + ulid.Make().String()
	}
	if f.StartedAt == 0 {
		f.StartedAt = time.Now().Unix()
	}
	g.ephMu.Lock()
	if g.ephFlows == nil {
		g.ephFlows = map[string][]store.TrafficFlow{}
	}
	g.ephFlows[convID] = append(g.ephFlows[convID], f)
	g.ephMu.Unlock()
	return f
}

// listEphemeralTraffic mengembalikan flow terbaru dulu (meniru ListTrafficFlows).
func (g *Gateway) listEphemeralTraffic(convID, wsID string, f registry.TrafficFilter) []store.TrafficFlow {
	g.ephMu.Lock()
	src := append([]store.TrafficFlow(nil), g.ephFlows[convID]...)
	g.ephMu.Unlock()
	out := make([]store.TrafficFlow, 0, len(src))
	for i := len(src) - 1; i >= 0; i-- {
		row := src[i]
		if row.ProjectID != wsID {
			continue
		}
		if f.Host != "" && !strings.EqualFold(row.Host, f.Host) {
			continue
		}
		if f.Method != "" && !strings.EqualFold(row.Method, f.Method) {
			continue
		}
		if f.Search != "" && !strings.Contains(strings.ToLower(row.URL), strings.ToLower(f.Search)) {
			continue
		}
		out = append(out, row)
		if f.Limit > 0 && len(out) >= f.Limit {
			break
		}
	}
	return out
}

func (g *Gateway) getEphemeralTraffic(convID, wsID, id string) (store.TrafficFlow, bool) {
	g.ephMu.Lock()
	defer g.ephMu.Unlock()
	for _, row := range g.ephFlows[convID] {
		if row.ID == id && row.ProjectID == wsID {
			return row, true
		}
	}
	return store.TrafficFlow{}, false
}

// projectExtrasFor merakit seluruh closure project-scoped yang dipakai
// tool utility (proxy, aset/coverage, retest). Nil bila percakapan
// bukan milik proyek — tool menolak jujur.
func (g *Gateway) projectExtrasFor(ctx context.Context, convID string) map[string]any {
	if convID == "" {
		return nil
	}
	wsID := programs.WorkspaceIDFor(ctx, g.db, convID)
	if wsID == "" {
		return nil
	}
	extra := map[string]any{}
	for k, v := range g.proxyExtras(ctx, convID, wsID) {
		extra[k] = v
	}
	for k, v := range g.graphExtras(ctx, convID, wsID) {
		extra[k] = v
	}
	extra["finding_retest"] = registry.FindingRetestFunc(g.findingRetestFor(convID, wsID))
	if p, ok := g.sandboxPolicyFor(ctx, wsID); ok {
		extra["sandbox_policy"] = p
	}
	return extra
}

// sandboxPolicyFor membangun Policy kontainmen dari scope program
// proyek. ok=false bila mode Bug Hunting MATI atau scope belum dimuat —
// tanpa opt-in eksplisit, subprocess berjalan seperti sebelumnya. Saat
// aktif, allowlist
// egress = domain/wildcard/URL/CIDR yang INCLUDED (exclusion dibuang;
// domain di-resolve dengan timeout pendek supaya task tidak tertahan
// resolusi DNS yang mati).
func (g *Gateway) sandboxPolicyFor(ctx context.Context, wsID string) (proctree.Policy, bool) {
	if !programs.BugHuntingEnabled(ctx, g.db, wsID) {
		return proctree.Policy{}, false
	}
	cfg, ok := programs.Load(ctx, g.db, wsID)
	if !ok || len(cfg.Entries) == 0 {
		return proctree.Policy{}, false
	}
	var targets []string
	seen := map[string]bool{}
	for _, e := range cfg.Entries {
		if e.Excluded {
			continue
		}
		v := strings.TrimSpace(e.Value)
		if v == "" || seen[e.Kind+"\x00"+v] {
			continue
		}
		switch e.Kind {
		case programs.KindDomain, programs.KindWildcardDomain, programs.KindURL, programs.KindCIDR:
			seen[e.Kind+"\x00"+v] = true
			targets = append(targets, v)
		}
	}
	resolve := func(host string) []string {
		rctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		defer cancel()
		ips, err := net.DefaultResolver.LookupHost(rctx, host)
		if err != nil {
			return nil
		}
		return ips
	}
	return proctree.ScopePolicy(true, targets, resolve), true
}

func (g *Gateway) proxyExtras(ctx context.Context, convID, wsID string) map[string]any {
	if g.proxy == nil {
		return nil
	}
	allow := func(method, targetURL string) error {
		if !programs.BugHuntingEnabled(ctx, g.db, wsID) {
			return nil
		}
		cfg, ok := programs.Load(ctx, g.db, wsID)
		if !ok || len(cfg.Entries) == 0 {
			return nil
		}
		inScope, excluded := programs.Evaluate(targetURL, cfg.Entries)
		if inScope {
			return nil
		}
		if excluded {
			return fmt.Errorf("%q ada di EXCLUSION scope program", targetURL)
		}
		return fmt.Errorf("%q di luar scope program proyek", targetURL)
	}
	record := func(f ProxyFlow) {
		row := store.TrafficFlow{
			ProjectID:      wsID,
			ConversationID: convID,
			Source:         "proxy",
			Method:         f.Method,
			URL:            f.URL,
			Host:           f.Host,
			Scheme:         f.Scheme,
			ReqHeaders:     headersJSON(f.ReqHeaders),
			ReqBody:        string(f.ReqBody),
			ReqBodySHA256:  bodySHA256(f.ReqBody),
			RespStatus:     int64(f.RespStatus),
			RespHeaders:    headersJSON(f.RespHeaders),
			RespBody:       string(f.RespBody),
			RespBodySHA256: bodySHA256(f.RespBody),
			DurationMS:     f.DurationMS,
			StartedAt:      f.StartedAt,
		}
		if g.isEphemeralConv(context.Background(), convID) {
			g.appendEphemeralTraffic(convID, row)
			return
		}
		if _, err := g.db.InsertTrafficFlow(context.Background(), row); err != nil {
			g.log.Warn("gateway: record traffic flow", "err", err)
		}
	}
	return map[string]any{
		"proxy_start": registry.ProxyStartFunc(func(addr string, rewrites []registry.ProxyRewrite) (registry.ProxyStartResult, error) {
			res, err := g.proxy.Start(ctx, wsID, convID, addr, rewrites, allow, record)
			if err != nil {
				g.record(audit.EventProxyStart, "proxy_listen", "", audit.Detail{"project": wsID, "addr": addr}, audit.OutcomeError)
				return res, err
			}
			g.record(audit.EventProxyStart, "proxy_listen", "", audit.Detail{
				"project": wsID, "addr": res.Addr, "rewrites": len(rewrites), "reused": res.Reused,
			}, audit.OutcomeOk)
			return res, nil
		}),
		"proxy_stop": registry.ProxyStopFunc(func() (bool, string, error) {
			addr, stopped := g.proxy.Stop(wsID)
			g.record(audit.EventProxyStop, "proxy_stop", "", audit.Detail{"project": wsID, "addr": addr, "stopped": stopped}, audit.OutcomeOk)
			return stopped, addr, nil
		}),
		"proxy_flows": registry.ProxyFlowsFunc(func(f registry.TrafficFilter) ([]registry.TrafficSummary, error) {
			var rows []store.TrafficFlow
			var err error
			if g.isEphemeralConv(ctx, convID) {
				rows = g.listEphemeralTraffic(convID, wsID, f)
			} else {
				rows, err = g.db.ListTrafficFlows(ctx, wsID, store.TrafficFilter{
					Host: f.Host, Method: f.Method, Search: f.Search, Limit: f.Limit,
				})
				if err != nil {
					return nil, err
				}
			}
			out := make([]registry.TrafficSummary, 0, len(rows))
			for _, r := range rows {
				out = append(out, trafficSummaryOf(r))
			}
			return out, nil
		}),
		"traffic_get": registry.TrafficGetFunc(func(id string) (registry.TrafficDetail, error) {
			if g.isEphemeralConv(ctx, convID) {
				row, ok := g.getEphemeralTraffic(convID, wsID, strings.TrimSpace(id))
				if !ok {
					return registry.TrafficDetail{}, fmt.Errorf("store: traffic flow %s not found", id)
				}
				return trafficDetailOf(row), nil
			}
			row, err := g.db.GetTrafficFlow(ctx, wsID, strings.TrimSpace(id))
			if err != nil {
				return registry.TrafficDetail{}, err
			}
			return trafficDetailOf(row), nil
		}),
		"proxy_replay": registry.ProxyReplayFunc(func(t registry.ReplayTarget) (registry.ProxyReplayResult, error) {
			method, targetURL, headers, body, err := g.replayTarget(ctx, wsID, convID, t)
			if err != nil {
				g.record(audit.EventProxyReplay, "proxy_replay", "", audit.Detail{"flowId": t.FlowID, "url": t.URL}, audit.OutcomeError)
				return registry.ProxyReplayResult{}, err
			}
			if programs.BugHuntingEnabled(ctx, g.db, wsID) {
				cfg, ok := programs.Load(ctx, g.db, wsID)
				if ok && len(cfg.Entries) > 0 {
					if inScope, excluded := programs.Evaluate(targetURL, cfg.Entries); !inScope {
						g.record(audit.EventProxyReplay, "proxy_replay", "", audit.Detail{
							"flowId": t.FlowID, "method": method, "url": targetURL,
						}, audit.OutcomeRejected)
						if excluded {
							return registry.ProxyReplayResult{}, fmt.Errorf("scope guard aktif: %q ada di EXCLUSION scope program — replay ditolak", targetURL)
						}
						return registry.ProxyReplayResult{}, fmt.Errorf("scope guard aktif: %q di luar scope program — replay ditolak", targetURL)
					}
				}
			}
			res := g.proxy.Replay(ctx, method, targetURL, headers, body)
			outcome := audit.OutcomeOk
			if res.Err != "" {
				outcome = audit.OutcomeError
			}
			g.record(audit.EventProxyReplay, "proxy_replay", "", audit.Detail{
				"flowId": t.FlowID, "method": method, "url": targetURL, "status": res.Status,
			}, outcome)
			out := registry.ProxyReplayResult{
				FlowID:  t.FlowID,
				Status:  res.Status,
				Headers: headersJSON(res.Headers),
				Body:    string(res.Body),
				Err:     res.Err,
			}
			if res.Err == "" {
				row := store.TrafficFlow{
					ProjectID:      wsID,
					ConversationID: convID,
					Source:         "replay",
					Method:         method,
					URL:            targetURL,
					Host:           hostOfURL(targetURL),
					Scheme:         schemeOfURL(targetURL),
					ReqHeaders:     headersJSON(headers),
					ReqBody:        string(body),
					ReqBodySHA256:  bodySHA256(body),
					RespStatus:     int64(res.Status),
					RespHeaders:    headersJSON(res.Headers),
					RespBody:       string(res.Body),
					RespBodySHA256: bodySHA256(res.Body),
					StartedAt:      time.Now().Unix(),
				}
				if g.isEphemeralConv(ctx, convID) {
					out.FlowID = g.appendEphemeralTraffic(convID, row).ID
				} else if flow, err := g.db.InsertTrafficFlow(ctx, row); err == nil {
					out.FlowID = flow.ID
				}
			}
			return out, nil
		}),
	}
}

func (g *Gateway) replayTarget(ctx context.Context, wsID, convID string, t registry.ReplayTarget) (method, targetURL string, headers map[string][]string, body []byte, err error) {
	if t.FlowID != "" {
		var row store.TrafficFlow
		if g.isEphemeralConv(ctx, convID) {
			var ok bool
			row, ok = g.getEphemeralTraffic(convID, wsID, strings.TrimSpace(t.FlowID))
			if !ok {
				return "", "", nil, nil, fmt.Errorf("store: traffic flow %s not found", t.FlowID)
			}
		} else {
			var err2 error
			row, err2 = g.db.GetTrafficFlow(ctx, wsID, strings.TrimSpace(t.FlowID))
			if err2 != nil {
				return "", "", nil, nil, err2
			}
		}
		method = row.Method
		targetURL = row.URL
		headers = parseHeadersJSON(row.ReqHeaders)
		body = []byte(row.ReqBody)
		if method == "" {
			method = "GET"
		}
		return method, targetURL, headers, body, nil
	}
	method = strings.ToUpper(strings.TrimSpace(t.Method))
	if method == "" {
		method = "GET"
	}
	targetURL = strings.TrimSpace(t.URL)
	if targetURL == "" {
		return "", "", nil, nil, errors.New("proxy_replay butuh flow_id atau url")
	}
	headers = parseHeadersJSON(t.Headers)
	body = []byte(t.Body)
	return method, targetURL, headers, body, nil
}

func trafficSummaryOf(r store.TrafficFlow) registry.TrafficSummary {
	return registry.TrafficSummary{
		ID: r.ID, Source: r.Source, Method: r.Method, URL: r.URL,
		Host: r.Host, Status: int(r.RespStatus), DurationMS: r.DurationMS, StartedAt: r.StartedAt,
	}
}

func trafficDetailOf(r store.TrafficFlow) registry.TrafficDetail {
	return registry.TrafficDetail{
		TrafficSummary: trafficSummaryOf(r),
		ReqHeaders:     r.ReqHeaders,
		ReqBody:        r.ReqBody,
		ReqBodySHA256:  r.ReqBodySHA256,
		RespHeaders:    r.RespHeaders,
		RespBody:       r.RespBody,
		RespBodySHA256: r.RespBodySHA256,
	}
}

func headersJSON(h map[string][]string) string {
	if len(h) == 0 {
		return ""
	}
	b, err := json.Marshal(h)
	if err != nil {
		return ""
	}
	return string(b)
}

func parseHeadersJSON(raw string) map[string][]string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var h map[string][]string
	if err := json.Unmarshal([]byte(raw), &h); err != nil {
		return nil
	}
	return h
}

func bodySHA256(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func hostOfURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func schemeOfURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Scheme
}
