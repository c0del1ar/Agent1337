package tools

// Helper bersama untuk keluarga tool browser_* (ADR 0002): sesi Chromium
// profil persisten milik user — login platform bug bounty dilakukan user
// lewat jendela login (Settings → Platform sessions), tool di sini hanya
// mengoperasikan sesi itu (baca halaman, isi/kirim form laporan).
//
// Aturan keluarga ini:
//   - Manager diambil dari Extra["browser"] (injeksi gateway) — tool tidak
//     pernah impor internal/browser; tanpa wiring, tolak jujur.
//   - Sesi dikunci per percakapan (Input.ConvID — diisi gateway jalur
//     utility DAN worker taskmgr untuk task ber-gate).
//   - URL param memakai ParamString SENGAJA, bukan ParamURL: tool ini
//     berinteraksi dengan PLATFORM (bugcrowd.com, hackerone.com) yang
//     bukan scope program — scope guard scanner tidak berlaku di sini
//     (disediakan ADR 0002). Aksi perubahan state (click/type) tetap
//     wajib approval lewat RiskLevel high.
//   - Semua hasil ter-bound (Snapshot.Rendered ≤ max_chars, echo ≤ 200
//     char) — isi halaman untrusted, tidak pernah dieksekusi.

import (
	"errors"
	"fmt"
	"path/filepath"

	"agent1337/internal/registry"
)

// errParamWajib pesan konsisten param wajib kosong.
func errParamWajib(name string) error {
	return fmt.Errorf("param %s is required", name)
}

// errBrowserUnavailable pesan untuk build tanpa wiring browser provider.
var errBrowserUnavailable = errors.New("browser is unavailable: the browser session provider is not wired (main.go) — restart the app")

// browserFromExtra ambil manager dari Extra yang disuntikkan gateway.
func browserFromExtra(in registry.Input) (registry.BrowserManager, error) {
	if in.Extra == nil {
		return nil, errBrowserUnavailable
	}
	b, ok := in.Extra["browser"].(registry.BrowserManager)
	if !ok || b == nil {
		return nil, errBrowserUnavailable
	}
	return b, nil
}

// browserConvID kunci sesi — wajib terisi; kosong berarti jalur eksekusi
// tidak membawa identitas percakapan (bukan sesi agent).
func browserConvID(in registry.Input) (string, error) {
	if in.ConvID == "" {
		return "", errors.New("the browser session needs an active conversation (ConvID empty) — run it from chat, not outside a turn")
	}
	return in.ConvID, nil
}

// browserScreenshotDir folder bukti PNG: <workspace>/Attachments/browser/<conv>.
// workspace_path selalu ada di Extra (injeksi gateway).
func browserScreenshotDir(in registry.Input) (string, error) {
	ws, _ := in.Extra["workspace_path"].(string)
	if ws == "" {
		return "", errors.New("workspace unknown — screenshot cancelled")
	}
	conv, err := browserConvID(in)
	if err != nil {
		return "", err
	}
	return filepath.Join(ws, "Attachments", "browser", conv), nil
}

// browserSummarySpec ringkasan seragam keluarga browser_*.
func browserSummarySpec(tool string, fields map[string]any, counters map[string]int64, notes []string) registry.SummarySpec {
	if counters == nil {
		counters = map[string]int64{}
	}
	return registry.SummarySpec{
		Tool:     tool,
		Status:   "ok",
		Counters: counters,
		Fields:   fields,
		Notes:    notes,
	}
}

// loginHintNote pengingat standar ketika sesi platform dibutuhkan: login
// bukan urusan model — user yang login lewat jendela login app.
func loginHintNote(platformHint string) string {
	if platformHint == "" {
		return "If the page indicates you are not logged in, do NOT enter credentials — ask the user to log in via Settings -> Platform sessions, then retry."
	}
	return fmt.Sprintf("If the page indicates you are not logged in to %s, do NOT enter credentials — ask the user to log in via Settings -> Platform sessions (%s), then retry.", platformHint, platformHint)
}
