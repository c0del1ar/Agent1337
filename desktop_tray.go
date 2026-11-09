package main

import (
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"agent1337/internal/desktop"
)

func (a *App) startDesktopTray() {
	a.desktopMu.Lock()
	if a.trayStarted {
		a.desktopMu.Unlock()
		return
	}
	a.trayStarted = true
	a.desktopMu.Unlock()
	go desktop.RunTray(
		func() { wailsruntime.WindowShow(a.ctx) },
		func() { a.DesktopAction("active-tasks", "") },
		func() { a.DesktopAction("approvals", "") },
		func() { a.DesktopAction("mark-all-read", "") },
		func() { wailsruntime.Quit(a.ctx) },
	)
}
