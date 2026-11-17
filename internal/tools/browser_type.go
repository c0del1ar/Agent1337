package tools

// browser_type — isi teks ke elemen (ref) dan opsional Enter (submit
// form). BERISIKO TINGGI bersama browser_click: teks yang diketik pada
// sesi login user tampil di kartu approval (param urutan pertama), dan
// press_enter bisa langsung mengirim form laporan.

import (
	"context"
	"fmt"

	"agent1337/internal/registry"
)

// BrowserType mengembalikan definisi tool `browser_type`.
func BrowserType() *registry.Tool {
	return &registry.Tool{
		Name:      "browser_type",
		Version:   "1.0.0",
		Category:  "browser",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskHigh,
		InputKind: registry.InputNetwork,
		Description: "Type text into an element from the latest browser_snapshot (textbox/textarea) and optionally press Enter to submit the form. " +
			"The typed text appears on the user's approval card — keep report content faithful to the finding, never invent data. " +
			"For <select> dropdowns use browser_click on the element instead.",
		Params: []registry.Param{
			{Name: "text", Type: registry.ParamString, Required: true,
				Description: "Text to type — e.g. the report title or body (markdown); shown on the user's approval card"},
			{Name: "ref", Type: registry.ParamString, Required: true,
				Description: "Element ref from the latest browser_snapshot, e.g. e7"},
			{Name: "press_enter", Type: registry.ParamBool, Default: false,
				Description: "Press Enter after typing (submits many forms) — treat as part of the same approval"},
		},
		Run: runBrowserType,
	}
}

func runBrowserType(ctx context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	b, err := browserFromExtra(in)
	if err != nil {
		return registry.Output{}, err
	}
	conv, err := browserConvID(in)
	if err != nil {
		return registry.Output{}, err
	}
	text := strParam(in.Params, "text", "")
	ref := strParam(in.Params, "ref", "")
	pressEnter := boolParam(in.Params, "press_enter", false)
	if ref == "" {
		return registry.Output{}, errParamWajib("ref")
	}
	if text == "" {
		return registry.Output{}, errParamWajib("text")
	}
	res, err := b.Type(ctx, conv, ref, text, pressEnter)
	if err != nil {
		return registry.Output{}, err
	}
	fields := map[string]any{
		"typed_into": ref,
		"typed":      res.TypedText,
		"url":        res.URL,
		"title":      res.Title,
	}
	if res.Alert != "" {
		fields["alert"] = res.Alert
	}
	notes := []string{fmt.Sprintf("Text (%d chars) delivered to %s.", len([]rune(text)), ref)}
	if pressEnter {
		notes = append(notes, "Enter pressed — if the form submitted, check the next page for confirmation.")
	}
	if res.Alert != "" {
		notes = append(notes, "A JS dialog appeared and was auto-dismissed — read the alert field (e.g. form validation).")
	}
	return registry.Output{Summary: browserSummarySpec("browser_type", fields, nil, notes)}, nil
}
