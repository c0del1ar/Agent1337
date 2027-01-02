package main

import (
	_ "embed"

	"agent1337/internal/desktop"
)

//go:embed build/windows/icon.ico
var trayIcon []byte

func (a *App) startDesktopTray() {
	a.desktopMu.Lock()
	if a.trayStarted || a.ctx.Err() != nil {
		a.desktopMu.Unlock()
		return
	}
	a.trayStarted = true
	a.desktopMu.Unlock()
	go func() {
		defer a.trayExited()
		desktop.RunTray(trayIcon,
			func() {
				a.trayReady.Store(true)
				if a.ctx.Err() != nil {
					a.stopTray()
				}
			},
			a.toggleFromTray,
			func() { a.openFromTray("active-tasks") },
			func() { a.openFromTray("approvals") },
			func() { a.DesktopAction("mark-all-read", "") },
			func() {
				if !a.confirmClose(a.ctx, true) {
					a.desktop.quit()
				}
			},
		)
	}()
}

func (a *App) toggleFromTray() {
	if a.ctx.Err() != nil {
		return
	}
	// A hidden webview may not have delivered its visibility event yet.
	if a.desktop.isVisible() {
		a.hideToTray()
	} else {
		a.desktop.show()
	}
}

func (a *App) hideToTray() {
	if !a.trayReady.Load() {
		return
	}
	a.desktop.hide()
	// The tray can exit during the native hide call.
	if !a.trayReady.Load() && a.ctx.Err() == nil {
		a.desktop.show()
	}
}

func (a *App) openFromTray(action string) {
	a.desktop.show()
	a.DesktopAction(action, "")
}

// Even after a successful startup, a failed tray must not strand a hidden app.
func (a *App) trayExited() {
	a.trayReady.Store(false)
	if a.ctx.Err() == nil {
		a.desktop.show()
	}
}
