package main

// browser_binding.go — jembatan UI untuk sesi browser + login platform
// (ADR 0002). Ini AKSI USER (bukan panggilan model): membuka/menutup
// jendela login, menghapus cookie platform, membaca status. Pola sama
// dengan mcp_binding.go — audit di bridge, detail tanpa rahasia; tool
// browser_* milik model teraudit sebagai tool.invoke di gateway.

import (
	"fmt"

	"agent1337/internal/audit"
	"agent1337/internal/browser"
)

// BrowserStatus status profil + tiap platform untuk panel Settings.
// Probe login best-effort: "unknown" bukan kegagalan — hanya indikator.
func (a *App) BrowserStatus() (browser.StatusInfoAll, error) {
	if a.browser == nil {
		return browser.StatusInfoAll{}, fmt.Errorf("sesi browser tidak diaktifkan pada build ini")
	}
	out := a.browser.Status(a.ctx)
	return out, nil
}

// BrowserLoginStart buka jendela login headed untuk satu platform.
// User yang mengetik kredensialnya — aplikasi tidak pernah melihatnya.
func (a *App) BrowserLoginStart(platformID string) (browser.Platform, error) {
	if a.browser == nil {
		return browser.Platform{}, fmt.Errorf("sesi browser tidak diaktifkan pada build ini")
	}
	p, err := a.browser.LoginStart(a.ctx, platformID)
	a.auditBrowser(audit.EventBrowserLoginStart, platformID, err)
	return p, err
}

// BrowserLoginDone tutup jendela login — user sudah selesai (atau
// membatalkan); cookie tinggal di profil keluarga browser aktif.
func (a *App) BrowserLoginDone(platformID string) error {
	if a.browser == nil {
		return fmt.Errorf("sesi browser tidak diaktifkan pada build ini")
	}
	err := a.browser.LoginDone(a.ctx, platformID)
	a.auditBrowser(audit.EventBrowserLoginDone, platformID, err)
	return err
}

// BrowserLogout hapus cookie satu platform dari profil + tutup sesi agent.
func (a *App) BrowserLogout(platformID string) error {
	if a.browser == nil {
		return fmt.Errorf("sesi browser tidak diaktifkan pada build ini")
	}
	err := a.browser.Logout(a.ctx, platformID)
	a.auditBrowser(audit.EventBrowserLogout, platformID, err)
	return err
}

// auditBrowser catat aksi login/logout di audit — platform ID saja,
// tidak ada kredensial/cookie.
func (a *App) auditBrowser(event audit.Event, platform string, err error) {
	if a.audit == nil {
		return
	}
	outcome := audit.OutcomeOk
	if err != nil {
		outcome = audit.OutcomeError
	}
	_ = a.audit.Record(event, "browser", "", audit.Detail{"platform": platform}, outcome)
}
