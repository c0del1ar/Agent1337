package main

// Adapter gateway.ProxyProvider ↔ internal/proxy.Manager: gateway tidak
// mengimpor internal/proxy (pola SetBrowserProvider), main yang menyambung.

import (
	"context"

	"agent1337/internal/gateway"
	"agent1337/internal/proxy"
	"agent1337/internal/registry"
)

type proxyProvider struct {
	mgr *proxy.Manager
}

func newProxyProvider(mgr *proxy.Manager) *proxyProvider {
	return &proxyProvider{mgr: mgr}
}

type proxyRecorder struct {
	emit func(gateway.ProxyFlow)
}

func (r proxyRecorder) RecordFlow(_ context.Context, f proxy.Flow) error {
	if r.emit != nil {
		r.emit(gateway.ProxyFlow{
			Method: f.Method, URL: f.URL, Host: f.Host, Scheme: f.Scheme,
			ReqHeaders: f.ReqHeaders, ReqBody: f.ReqBody,
			RespStatus: f.RespStatus, RespHeaders: f.RespHeaders, RespBody: f.RespBody,
			DurationMS: f.DurationMS, StartedAt: f.StartedAt,
		})
	}
	return nil
}

func (p *proxyProvider) Start(_ context.Context, projectID, convID, addr string,
	rewrites []registry.ProxyRewrite, allow func(method, targetURL string) error,
	record func(gateway.ProxyFlow)) (registry.ProxyStartResult, error) {
	reused := p.mgr.Addr(projectID) != ""
	rules := make([]proxy.RewriteRule, 0, len(rewrites))
	for _, r := range rewrites {
		rules = append(rules, proxy.RewriteRule{Match: r.Match, Replace: r.Replace})
	}
	srv, err := p.mgr.StartAt(projectID, convID, addr, proxy.Options{
		Addr:     addr,
		Allow:    allow,
		Rewrites: rules,
		Recorder: proxyRecorder{emit: record},
	})
	if err != nil {
		return registry.ProxyStartResult{}, err
	}
	res := registry.ProxyStartResult{Addr: srv.Addr(), Reused: reused}
	if ca, err := p.mgr.CAFor(projectID); err == nil {
		res.CACert = ca.CertPath()
	}
	return res, nil
}

func (p *proxyProvider) Stop(projectID string) (string, bool) {
	return p.mgr.Stop(projectID)
}

func (p *proxyProvider) Replay(ctx context.Context, method, targetURL string,
	headers map[string][]string, body []byte) gateway.ProxyReplay {
	res := proxy.Replay(ctx, proxy.ReplayRequest{
		Method: method, URL: targetURL, Headers: headers, Body: body,
	})
	return gateway.ProxyReplay{
		Status: res.Status, Headers: res.Headers, Body: res.Body, Err: res.Err,
	}
}
