package main

import "agent1337/internal/desktop"

func (a *App) startDesktopTray() {
	a.desktopMu.Lock()
	if a.trayStarted {
		a.desktopMu.Unlock()
		return
	}
	a.trayStarted = true
	a.desktopMu.Unlock()
	go func() {
		defer a.trayReady.Store(false)
		desktop.RunTray(
			func() { a.trayReady.Store(true) },
			a.desktop.show,
			func() { a.DesktopAction("active-tasks", "") },
			func() { a.DesktopAction("approvals", "") },
			func() { a.DesktopAction("mark-all-read", "") },
			func() {
				if !a.confirmClose(a.ctx, true) {
					a.desktop.quit()
				}
			},
		)
	}()
}
