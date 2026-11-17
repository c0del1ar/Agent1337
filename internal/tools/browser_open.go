package tools

// browser_open — buka/pakai-ulang sesi browser percakapan dengan profil
// persisten milik user (ADR 0002). Idempoten: sesi sudah ada → dipakai
// ulang, tidak menumpuk tab. Login platform TIDAK di sini — user login
// sekali lewat jendela login app (Settings → Platform sessions), cookie
// menempel di profil dan otomatis terpakai oleh sesi ini.

import (
	"context"

	"agent1337/internal/registry"
)

// BrowserOpen mengembalikan definisi tool `browser_open`.
func BrowserOpen() *registry.Tool {
	return &registry.Tool{
		Name:      "browser_open",
		Version:   "1.0.0",
		Category:  "browser",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskMedium,
		InputKind: registry.InputNetwork,
		Description: "Open (or reuse) this conversation's browser session using the app's persistent profile — your logged-in bug-bounty platform sessions (Bugcrowd, HackerOne, ...) are available here. " +
			"The browser window is visible by default so the user can watch every action. " +
			"Call this before any other browser_* tool; it is idempotent and does not stack tabs.",
		Params: []registry.Param{
			{Name: "url", Type: registry.ParamString,
				Description: "Optional start URL (http/https only) — usually the engagement page, e.g. https://bugcrowd.com/engagements/<id>"},
			{Name: "headless", Type: registry.ParamBool,
				Description: "Force headless/headed for this session; overrides the browser.headless setting. Switching mode relaunches the browser and honestly closes other sessions"},
		},
		Run: runBrowserOpen,
	}
}

func runBrowserOpen(ctx context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	b, err := browserFromExtra(in)
	if err != nil {
		return registry.Output{}, err
	}
	conv, err := browserConvID(in)
	if err != nil {
		return registry.Output{}, err
	}
	opts := registry.BrowserOpenOpts{}
	if u := strParam(in.Params, "url", ""); u != "" {
		opts.URL = u
	}
	if h, ok := in.Params["headless"].(bool); ok {
		opts.HeadlessOverride = &h
	}
	info, err := b.Open(ctx, conv, opts)
	if err != nil {
		return registry.Output{}, err
	}
	fields := map[string]any{"url": info.URL, "title": info.Title, "reused": info.Reused}
	notes := []string{loginHintNote("")}
	if !info.Reused {
		notes = append(notes, "Sesi baru dibuka. Profil persisten membawa login platform user — jika halaman minta login, minta user lewat Settings, JANGAN isi kredensial.")
	}
	return registry.Output{Summary: browserSummarySpec("browser_open", fields, nil, notes)}, nil
}
