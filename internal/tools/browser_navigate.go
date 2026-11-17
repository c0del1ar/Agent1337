package tools

// browser_navigate — navigasi tab sesi browser percakapan. Skema
// http/https saja (about:blank diizinkan); file:/javascript:/data:
// ditolak oleh manager. Ref snapshot lama mati setelah navigasi.

import (
	"context"

	"agent1337/internal/registry"
)

// BrowserNavigate mengembalikan definisi tool `browser_navigate`.
func BrowserNavigate() *registry.Tool {
	return &registry.Tool{
		Name:      "browser_navigate",
		Version:   "1.0.0",
		Category:  "browser",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskMedium,
		InputKind: registry.InputNetwork,
		Description: "Navigate this conversation's browser session to a URL (http/https). " +
			"Reading pages is low-friction; state-changing follow-ups (browser_click/browser_type) require user approval. " +
			"URL comes from the user, the visible page, or the engagement brief — never guess path variants.",
		Params: []registry.Param{
			{Name: "url", Type: registry.ParamString, Required: true,
				Description: "URL to navigate to (http/https only) — e.g. the engagement page or its sub-reports form"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(15000), Min: i64(1000), Max: i64(30000),
				Description: "Navigation timeout in milliseconds"},
		},
		Run: runBrowserNavigate,
	}
}

func runBrowserNavigate(ctx context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	b, err := browserFromExtra(in)
	if err != nil {
		return registry.Output{}, err
	}
	conv, err := browserConvID(in)
	if err != nil {
		return registry.Output{}, err
	}
	u := strParam(in.Params, "url", "")
	if u == "" {
		return registry.Output{}, errParamWajib("url")
	}
	timeout := int(intParam(in.Params, "timeout_ms", 15000))
	info, err := b.Navigate(ctx, conv, u, timeout)
	if err != nil {
		return registry.Output{}, err
	}
	fields := map[string]any{"url": info.URL, "title": info.Title, "redirected": info.Redirected}
	notes := []string{"Snapshot ulang (browser_snapshot) untuk membaca isi halaman — ref lama mati setelah navigasi."}
	if info.Redirected {
		notes = append(notes, "URL final beda dari yang diminta (redirect, mis. ke halaman login). Verifikasi dulu sebelum menyimpulkan.")
		notes = append(notes, loginHintNote(""))
	}
	return registry.Output{Summary: browserSummarySpec("browser_navigate", fields, nil, notes)}, nil
}
