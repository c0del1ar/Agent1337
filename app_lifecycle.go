package main

// app_lifecycle.go — siklus hidup aplikasi: startup, shutdown,
// sebelum-tutup, dan event sink backend→frontend. Binding domain tidak
// tinggal di sini.

import (
	"context"

	"agent1337/internal/audit"
	"agent1337/internal/desktop"
	"agent1337/internal/housekeeping"
	"agent1337/internal/programs"
	"agent1337/internal/skills"
)

type desktopEventSink struct{ app *App }

func (s desktopEventSink) Emit(event string, payload any) {
	if !s.app.desktop.ready() {
		return
	}
	s.app.desktop.emit(event, payload)
	s.app.desktopEvent(event, payload)
}

func (a *App) configureDesktopEvents() {
	a.configureDesktopOnce.Do(func() {
		sink := desktopEventSink{app: a}
		a.tasks.SetSink(sink)
		a.agent.SetEmitter(sink)
		a.tasks.SetWorkspaceResolver(a.workspaceForConversation)
		a.tasks.SetProjectWorkspaceResolver(a.projectWorkspaceFor)
		if a.mcp != nil {
			a.mcp.SetURLOpener(a.desktop.openURL)
			a.mcp.SetEmitter(sink)
		}
	})
}

func (a *App) startup(parent context.Context) {
	a.configureDesktopEvents()
	a.stopParent = context.AfterFunc(parent, a.cancel)
	ctx := a.ctx
	a.agent.RefreshConversationLimit(ctx)
	a.logger.Info("app: startup", "workspace", a.workspace)
	// Sesi Private tidak boleh bertahan melewati restart — sisa crash
	// dibersihkan sebelum UI membaca daftar percakapan.
	a.purgeStaleEphemeralSessions(ctx)
	// Reconcile interrupted managed-project creation before the UI reads
	// the registry or housekeeping starts.
	if err := a.reconcileManagedProjects(); err != nil {
		a.logger.Warn("app: reconcile managed projects", "err", err)
	}
	// Retensi & kebersihan workspace (PLAN/06 §5): prune task_logs > 7
	// hari + sapu folder Results yatim, sekarang lalu tiap 24 jam.
	a.backgroundDone = append(a.backgroundDone, housekeeping.Start(ctx, a.db, a.workspace, a.logger))
	// Skill bawaan (bug hunting): seed copy-once ke workspace .skills —
	// editan user tidak pernah ditimpa.
	if err := skills.Seed(a.workspace); err != nil {
		a.logger.Warn("app: seed bundled skills", "err", err)
	}
	// Watcher scope program (issue #30): sinkron berkala per proyek
	// opt-in; delta tercatat di audit (tanpa isi scope penuh).
	a.backgroundDone = append(a.backgroundDone, programs.StartWatcher(ctx, a.db, a.logger, func(wsID string, d programs.DeltaScope) {
		a.audit.Record(audit.EventProgramsDelta, "", "", audit.Detail{
			"project": wsID, "added": len(d.Added),
			"removed": len(d.Removed), "changed": len(d.Changed),
		}, audit.OutcomeOk)
		// UI (issue #30): toast + badge proyek di sidebar. Payload hanya
		// id proyek + hitungan — isi scope tidak ikut event.
		a.desktop.emit("programs:delta", map[string]any{
			"projectId": wsID,
			"added":     len(d.Added),
			"removed":   len(d.Removed),
			"changed":   len(d.Changed),
		})
	}))
	if len(a.recovered) > 0 {
		a.desktop.emit("workspace:recovered", map[string]any{"taskIds": a.recovered})
		if desktop.PlatformAvailable() {
			if settings, err := a.db.AllSettings(ctx); err == nil && unquoteSetting(settings[settingDesktopNotifications]) == "true" {
				title, body := desktop.NotificationText(desktop.Event{Kind: "interrupted"})
				_ = desktop.Notify(title, body, "")
			}
		}
	}
	if desktop.PlatformAvailable() {
		// Klik toast Windows membawa taskID; teruskan ke frontend sebagai
		// aksi desktop:action "open-task" agar jendela fokus + drawer terbuka.
		desktop.SetActivationHandler(func(taskID string) {
			a.DesktopAction("open-task", taskID)
			a.desktop.show()
		})
		if settings, err := a.db.AllSettings(ctx); err == nil &&
			(unquoteSetting(settings[settingDesktopCloseToTray]) == "true" ||
				unquoteSetting(settings[settingDesktopStartAtLogin]) == "true") {
			a.startDesktopTray()
		}
	}
}

func (a *App) beforeClose(ctx context.Context) bool {
	return a.confirmClose(ctx, false)
}

func (a *App) confirmClose(ctx context.Context, fromTray bool) bool {
	generation, closing := a.activity.snapshot()
	if closing {
		return true
	}
	if !a.dialogOpen.CompareAndSwap(false, true) {
		return true
	}
	defer a.dialogOpen.Store(false)

	rows, err := a.db.ListNonTerminalTasks(ctx)
	if err != nil {
		a.logger.Warn("desktop: cannot check active tasks before closing", "err", err)
		a.desktop.showError("Unable to close", "Could not check for active work. The window will stay open. Please retry.")
		return true
	}
	hasChatWork := a.agent != nil && a.agent.HasConversationWork()
	if len(rows) == 0 && !hasChatWork && a.activity.seal(&generation) {
		return false
	}

	canHide := a.trayReady.Load()
	if canHide && !fromTray {
		if view, err := a.DesktopGet(); err == nil && view.Preferences.CloseToTray && a.trayReady.Load() {
			a.hideToTray()
			return true
		}
	}

	question := quitQuestion{
		Title: "Work is still active", Message: "Quit and stop active work?",
		AllowTray: canHide,
	}
	choice, err := a.desktop.askQuit(question)
	if err != nil {
		a.logger.Warn("desktop: quit prompt failed", "err", err)
		a.desktop.showError("Unable to close", "Could not confirm whether to stop active work. Please retry.")
		return true
	}
	switch choice {
	case keepInTray:
		if canHide && a.trayReady.Load() {
			a.hideToTray()
		}
	case quitAnyway:
		a.forcedQuit.Store(true)
		a.activity.seal(nil)
		return false
	}
	return true
}

func (a *App) shutdown() {
	a.logger.Info("app: shutdown")
	a.playbookMu.Lock()
	a.closingPlaybooks = true
	a.playbookMu.Unlock()
	if a.stopParent != nil {
		a.stopParent()
	}
	a.cancel()
	a.stopTray()
	// Unblock queued submissions and cancel task I/O before joining callers.
	// A worker may be waiting on a gate or on a child process.
	if a.tasks != nil {
		a.tasks.BeginStop(a.forcedQuit.Load())
	}
	if a.agent != nil {
		a.agent.Shutdown()
	}
	for _, done := range a.backgroundDone {
		<-done
	}
	a.activity.wg.Wait()
	a.playbookWG.Wait()
	if a.tasks != nil {
		if a.forcedQuit.Load() {
			a.tasks.StopInterrupted()
		} else {
			a.tasks.Stop()
		}
	}
	// Server MCP adalah proses milik aplikasi: harus ditutup saat
	// shutdown, kalau tidak ia ikut mati bersama parent — atau lebih
	// buruk, selamat sebagai proses yatim yang masih memegang stdio.
	if a.mcp != nil {
		a.mcp.Close()
	}
	// Chromium milik app (profil persisten) ikut ditutup — cookie login
	// TIDAK hilang (di disk), hanya proses & sesi memory-only.
	if a.browser != nil {
		a.browser.Shutdown()
	}
	if a.proxy != nil {
		a.proxy.StopAll()
	}
	// Sesi Private tidak boleh bertahan melewati shutdown.
	a.purgeStaleEphemeralSessions(a.shutdownDeadline)
	if err := a.db.Close(); err != nil {
		a.logger.Error("app: close db", "err", err)
	}
}
