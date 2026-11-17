package tools

// browser_screenshot — simpan PNG viewport halaman sesi sebagai bukti
// untuk USER (folder Attachments/browser/<conv>). Model tetap membaca
// lewat browser_snapshot: gambar tidak masuk konteks LLM.

import (
	"context"

	"agent1337/internal/registry"
)

// BrowserScreenshot mengembalikan definisi tool `browser_screenshot`.
func BrowserScreenshot() *registry.Tool {
	return &registry.Tool{
		Name:      "browser_screenshot",
		Version:   "1.0.0",
		Category:  "browser",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskMedium,
		InputKind: registry.InputNone,
		Description: "Save a PNG screenshot of the session page as evidence for the user (Attachments/browser/<conversation>/). " +
			"The image is not sent to the model — use browser_snapshot to read page content.",
		Params: []registry.Param{},
		Run:    runBrowserScreenshot,
	}
}

func runBrowserScreenshot(ctx context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	b, err := browserFromExtra(in)
	if err != nil {
		return registry.Output{}, err
	}
	dir, err := browserScreenshotDir(in)
	if err != nil {
		return registry.Output{}, err
	}
	conv, err := browserConvID(in)
	if err != nil {
		return registry.Output{}, err
	}
	path, err := b.Screenshot(ctx, conv, dir)
	if err != nil {
		return registry.Output{}, err
	}
	fields := map[string]any{"screenshot": path}
	counters := map[string]int64{"screenshots": 1}
	return registry.Output{Summary: browserSummarySpec("browser_screenshot", fields, counters,
		[]string{"PNG tersimpan sebagai bukti user — bukan input model."})}, nil
}
