package tools

// proxy_listen / proxy_stop / proxy_flows / proxy_replay — traffic
// capture proxy per proyek (P0 core-gaps). Tool tidak mengenal
// internal/proxy maupun store: gateway menyuntikkan closure terikat
// proyek percakapan lewat Input.Extra (proxy_start/proxy_stop/
// proxy_flows/proxy_replay). Penolakan jujur bila wiring tidak ada.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"agent1337/internal/registry"
)

var errProxyUnavailable = errors.New(
	"proxy capture is unavailable here — open a conversation inside a project (traffic is recorded per project)",
)

func parseProxyRewrites(raw any) ([]registry.ProxyRewrite, error) {
	if raw == nil {
		return nil, nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("rewrites is not valid JSON: %w", err)
	}
	var list []registry.ProxyRewrite
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, errors.New("rewrites must be an array of {match, replace} objects")
	}
	for i := range list {
		list[i].Match = strings.TrimSpace(list[i].Match)
		if list[i].Match == "" {
			return nil, fmt.Errorf("rewrites[%d].match is empty", i)
		}
	}
	return list, nil
}

// ProxyListen mengembalikan definisi tool `proxy_listen`.
func ProxyListen() *registry.Tool {
	rewriteSchema := map[string]any{
		"type": "array",
		"items": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"match":   map[string]any{"type": "string", "description": "Literal substring to replace in the request URL"},
				"replace": map[string]any{"type": "string", "description": "Replacement text"},
			},
			"required": []string{"match", "replace"},
		},
	}
	return &registry.Tool{
		Name:      "proxy_listen",
		Version:   "1.0.0",
		Category:  "utility",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskInfo,
		InputKind: registry.InputNone,
		Description: "Start a local HTTP/HTTPS intercepting proxy for this project (per-project CA, cached). " +
			"Point a browser or tool at it (HTTP_PROXY) to capture requests/responses into the project traffic archive; " +
			"requests are checked against the Program Scope guard before forwarding. " +
			"Returns the proxy address and CA cert path; idempotent while already running. Use proxy_flows to inspect traffic and proxy_replay to resend.",
		Params: []registry.Param{
			{Name: "addr", Type: registry.ParamString, Default: "127.0.0.1:8080",
				Description: "Listen address (host:port); 127.0.0.1:0 picks a free port"},
			{Name: "rewrites", Type: registry.ParamJSON, Schema: rewriteSchema,
				Description: "Optional URL rewrite rules [{match, replace}] applied before forwarding"},
		},
		Run: runProxyListen,
	}
}

func runProxyListen(_ context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	if in.Extra == nil {
		return registry.Output{}, errProxyUnavailable
	}
	fn, _ := in.Extra["proxy_start"].(registry.ProxyStartFunc)
	if fn == nil {
		return registry.Output{}, errProxyUnavailable
	}
	rewrites, err := parseProxyRewrites(in.Params["rewrites"])
	if err != nil {
		return registry.Output{}, err
	}
	addr := strings.TrimSpace(strParam(in.Params, "addr", "127.0.0.1:8080"))
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	res, err := fn(addr, rewrites)
	if err != nil {
		return registry.Output{}, err
	}
	note := "Proxy listening at " + res.Addr + ". Configure HTTP_PROXY/HTTPS_PROXY (and trust the CA cert for HTTPS) to capture traffic."
	if res.Reused {
		note = "Proxy already running for this project at " + res.Addr + " (reused)."
	}
	fields := map[string]any{
		"addr":    res.Addr,
		"ca_cert": res.CACert,
		"reused":  res.Reused,
	}
	notes := []string{note}
	if res.CACert != "" {
		notes = append(notes, "CA certificate: "+res.CACert)
	}
	return registry.Output{Summary: browserSummarySpec("proxy_listen", fields, map[string]int64{"listening": 1}, notes)}, nil
}

// ProxyStop mengembalikan definisi tool `proxy_stop`.
func ProxyStop() *registry.Tool {
	return &registry.Tool{
		Name:        "proxy_stop",
		Version:     "1.0.0",
		Category:    "utility",
		Kind:        registry.KindUtility,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNone,
		Description: "Stop this project's traffic capture proxy. Captured flows stay in the archive.",
		Params:      nil,
		Run:         runProxyStop,
	}
}

func runProxyStop(_ context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	if in.Extra == nil {
		return registry.Output{}, errProxyUnavailable
	}
	fn, _ := in.Extra["proxy_stop"].(registry.ProxyStopFunc)
	if fn == nil {
		return registry.Output{}, errProxyUnavailable
	}
	stopped, addr, err := fn()
	if err != nil {
		return registry.Output{}, err
	}
	note := "Proxy stopped."
	if !stopped {
		note = "No proxy was running for this project."
	}
	counter := map[string]int64{"stopped": 0}
	if stopped {
		counter["stopped"] = 1
	}
	fields := map[string]any{"stopped": stopped, "addr": addr}
	return registry.Output{Summary: browserSummarySpec("proxy_stop", fields, counter, []string{note})}, nil
}

// ProxyFlows mengembalikan definisi tool `proxy_flows`.
func ProxyFlows() *registry.Tool {
	return &registry.Tool{
		Name:      "proxy_flows",
		Version:   "1.0.0",
		Category:  "utility",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskInfo,
		InputKind: registry.InputNone,
		Description: "List captured traffic flows for this project (newest first): id, method, url, host, status, duration. " +
			"Filter by host/method/substring search; use a flow id with proxy_replay or as evidence ref \"traffic:<flow_id>\" in finding_create.",
		Params: []registry.Param{
			{Name: "host", Type: registry.ParamString, Description: "Filter by host (exact match)"},
			{Name: "method", Type: registry.ParamEnum, Enum: []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"},
				Description: "Filter by HTTP method"},
			{Name: "search", Type: registry.ParamString, Description: "Substring match on URL"},
			{Name: "limit", Type: registry.ParamInt, Default: int64(50), Min: i64(1), Max: i64(500),
				Description: "Max flows to return"},
		},
		Run: runProxyFlows,
	}
}

func runProxyFlows(_ context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	if in.Extra == nil {
		return registry.Output{}, errProxyUnavailable
	}
	fn, _ := in.Extra["proxy_flows"].(registry.ProxyFlowsFunc)
	if fn == nil {
		return registry.Output{}, errProxyUnavailable
	}
	filter := registry.TrafficFilter{
		Host:   strings.TrimSpace(strParam(in.Params, "host", "")),
		Method: strings.ToUpper(strings.TrimSpace(strParam(in.Params, "method", ""))),
		Search: strings.TrimSpace(strParam(in.Params, "search", "")),
		Limit:  int(intParam(in.Params, "limit", 50)),
	}
	flows, err := fn(filter)
	if err != nil {
		return registry.Output{}, err
	}
	samples := make([]string, 0, len(flows))
	for _, f := range flows {
		samples = append(samples, fmt.Sprintf("%s %s %s %d (%dms) id=%s", f.Method, f.URL, f.Host, f.Status, f.DurationMS, f.ID))
	}
	fields := map[string]any{"count": len(flows), "flows": flows}
	notes := []string{fmt.Sprintf("%d flow(s) found.", len(flows))}
	if len(flows) == 0 {
		notes = append(notes, "No captured traffic yet — start proxy_listen and route the target through it.")
	}
	spec := browserSummarySpec("proxy_flows", fields, map[string]int64{"flows": int64(len(flows))}, notes)
	spec.Samples = samples
	return registry.Output{Summary: spec}, nil
}

// ProxyReplay mengembalikan definisi tool `proxy_replay`.
func ProxyReplay() *registry.Tool {
	return &registry.Tool{
		Name:      "proxy_replay",
		Version:   "1.0.0",
		Category:  "utility",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskInfo,
		InputKind: registry.InputNone,
		Description: "Resend a captured request (by flow_id) or a custom method+url+headers+body. " +
			"The target is checked against the Program Scope guard when active; the replay is archived as a new flow and recorded in audit.",
		Params: []registry.Param{
			{Name: "flow_id", Type: registry.ParamString, Description: "Captured flow id to replay (method/url/headers/body taken from archive)"},
			{Name: "method", Type: registry.ParamEnum, Enum: []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"},
				Description: "HTTP method (when not using flow_id)"},
			{Name: "url", Type: registry.ParamString, Description: "Target URL (when not using flow_id)"},
			{Name: "headers", Type: registry.ParamString, Description: "Optional JSON object of request headers, e.g. {\"Authorization\":\"Bearer …\"}"},
			{Name: "body", Type: registry.ParamString, Description: "Optional request body"},
		},
		Run: runProxyReplay,
	}
}

func runProxyReplay(_ context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	if in.Extra == nil {
		return registry.Output{}, errProxyUnavailable
	}
	fn, _ := in.Extra["proxy_replay"].(registry.ProxyReplayFunc)
	if fn == nil {
		return registry.Output{}, errProxyUnavailable
	}
	t := registry.ReplayTarget{
		FlowID:  strings.TrimSpace(strParam(in.Params, "flow_id", "")),
		Method:  strings.ToUpper(strings.TrimSpace(strParam(in.Params, "method", ""))),
		URL:     strings.TrimSpace(strParam(in.Params, "url", "")),
		Headers: rawStringParam(in.Params, "headers"),
		Body:    rawStringParam(in.Params, "body"),
	}
	if t.FlowID == "" && t.URL == "" {
		return registry.Output{}, errors.New("proxy_replay needs flow_id or url")
	}
	res, err := fn(t)
	if err != nil {
		return registry.Output{}, err
	}
	fields := map[string]any{
		"flow_id": res.FlowID,
		"status":  res.Status,
		"headers": res.Headers,
		"body":    res.Body,
		"err":     res.Err,
	}
	if res.FlowID != "" {
		fields["saved_flow_id"] = res.FlowID
	}
	notes := []string{fmt.Sprintf("Replay completed: HTTP %d.", res.Status)}
	if res.Err != "" {
		notes = []string{"Replay failed: " + res.Err}
	}
	return registry.Output{Summary: browserSummarySpec("proxy_replay", fields, map[string]int64{"replays": 1}, notes)}, nil
}
