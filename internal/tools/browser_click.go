package tools

// browser_click — klik elemen berdasarkan ref snapshot. BERISIKO TINGGI:
// pada sesi login user, satu klik bisa mengirim form / submit laporan —
// task diparkir pending_confirmation dan hanya jalan setelah user
// menyetujui (mode full melewati gate; audit tetap penuh).
//
// Param `expect` sengaja di urutan pertama: gateSubject kartu approval
// mengambil param string pertama — user membaca "Submit report button",
// bukan "e12".

import (
	"context"

	"agent1337/internal/registry"
)

// BrowserClick mengembalikan definisi tool `browser_click`.
func BrowserClick() *registry.Tool {
	return &registry.Tool{
		Name:      "browser_click",
		Version:   "1.0.0",
		Category:  "browser",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskHigh,
		InputKind: registry.InputNetwork,
		Description: "Click an element from the latest browser_snapshot by its ref. " +
			"On a logged-in session a click can submit forms (e.g. post a report) — every click requires user approval unless the conversation runs in full mode. " +
			"Always pass `expect` as a plain-language description of the element; after clicking, re-snapshot before further actions (refs may die on navigation).",
		Params: []registry.Param{
			{Name: "expect", Type: registry.ParamString, Required: true,
				Description: "Plain-language description of what you expect this element to be (e.g. \"Submit report button\") — shown on the user's approval card"},
			{Name: "ref", Type: registry.ParamString, Required: true,
				Description: "Element ref from the latest browser_snapshot, e.g. e12"},
		},
		Run: runBrowserClick,
	}
}

func runBrowserClick(ctx context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	b, err := browserFromExtra(in)
	if err != nil {
		return registry.Output{}, err
	}
	conv, err := browserConvID(in)
	if err != nil {
		return registry.Output{}, err
	}
	ref := strParam(in.Params, "ref", "")
	expect := strParam(in.Params, "expect", "")
	if ref == "" {
		return registry.Output{}, errParamWajib("ref")
	}
	if expect == "" {
		return registry.Output{}, errParamWajib("expect")
	}
	res, err := b.Click(ctx, conv, ref)
	if err != nil {
		return registry.Output{}, err
	}
	fields := map[string]any{
		"clicked":    ref + " (" + expect + ")",
		"url":        res.URL,
		"title":      res.Title,
		"redirected": res.Redirected,
	}
	if res.Alert != "" {
		fields["alert"] = res.Alert
	}
	notes := []string{"One action done — cheap observation above; re-snapshot for page detail."}
	if res.Redirected {
		notes = append(notes, "The click triggered navigation (URL changed) — old refs died, re-snapshot.")
	}
	if res.Alert != "" {
		notes = append(notes, "A JS dialog (alert/confirm) appeared and was auto-dismissed — read the alert field.")
	}
	return registry.Output{Summary: browserSummarySpec("browser_click", fields, nil, notes)}, nil
}
