package tools

// browser_close — tutup sesi browser percakapan. Sesi memory-only
// (DESIGN/TOOLS.md §9): tab ditutup, browser ditutup bila tidak ada
// sesi/jendela login lain. Cookie login TIDAK hilang — profil persisten.

import (
	"context"

	"agent1337/internal/registry"
)

// BrowserClose mengembalikan definisi tool `browser_close`.
func BrowserClose() *registry.Tool {
	return &registry.Tool{
		Name:      "browser_close",
		Version:   "1.0.0",
		Category:  "browser",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskInfo,
		InputKind: registry.InputNone,
		Description: "Close this conversation's browser session (tab). Logins persist in the app's profile — reopening with browser_open does not require re-login. " +
			"Sessions also close automatically after the idle timeout.",
		Params: []registry.Param{},
		Run:    runBrowserClose,
	}
}

func runBrowserClose(ctx context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	b, err := browserFromExtra(in)
	if err != nil {
		return registry.Output{}, err
	}
	conv, err := browserConvID(in)
	if err != nil {
		return registry.Output{}, err
	}
	if err := b.Close(ctx, conv); err != nil {
		return registry.Output{}, err
	}
	return registry.Output{Summary: browserSummarySpec("browser_close",
		map[string]any{"closed": conv}, nil,
		[]string{"Sesi ditutup; login tetap tersimpan di profil — browser_open berikutnya tidak perlu login ulang."})}, nil
}
