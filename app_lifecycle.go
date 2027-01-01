package main

// app_lifecycle.go — siklus hidup aplikasi Wails: startup, shutdown,
// sebelum-tutup, dan event sink backend→frontend. Binding domain tidak
// tinggal di sini.

import (
	"context"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"agent1337/internal/audit"
	"agent1337/internal/desktop"
	"agent1337/internal/housekeeping"
	"agent1337/internal/programs"
	"agent1337/internal/skills"
)

// wailsSink mengirim event hasil batching task manager ke frontend.
// Defensif: tanpa Wails context (unit test) emit dilewati — runtime
// Wails panik bila ctx tidak membawa "events".
type wailsSink struct {
	ctx context.Context
	app *App
}

func (s wailsSink) Emit(event string, payload any) {
	if s.ctx == nil || s.ctx.Value("events") == nil {
		return
	}
	wailsruntime.EventsEmit(s.ctx, event, payload)
	if s.app != nil {
		s.app.desktopEvent(event, payload)
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	sink := wailsSink{ctx: ctx, app: a}
	a.tasks.SetSink(sink)
	a.agent.SetEmitter(sink)
	a.agent.RefreshConversationLimit(ctx)
	// Multi-workspace (PLAN/08 post-MVP): task percakapan terikat proyek
	// menulis Results di folder proyeknya.
	a.tasks.SetWorkspaceResolver(a.workspaceForConversation)
	a.tasks.SetProjectWorkspaceResolver(a.projectWorkspaceFor)
	// OAuth MCP (server remote): buka URL otorisasi di browser sistem —
	// package mcp tidak bisa import wails, jadi dibungkus di sini.
	if a.mcp != nil {
		a.mcp.SetURLOpener(func(u string) {
			wailsruntime.BrowserOpenURL(ctx, u)
		})
		a.mcp.SetEmitter(sink)
	}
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
	housekeeping.Start(ctx, a.db, a.workspace, a.logger)
	// Skill bawaan (bug hunting): seed copy-once ke workspace .skills —
	// editan user tidak pernah ditimpa.
	if err := skills.Seed(a.workspace); err != nil {
		a.logger.Warn("app: seed bundled skills", "err", err)
	}
	// Watcher scope program (issue #30): sinkron berkala per proyek
	// opt-in; delta tercatat di audit (tanpa isi scope penuh).
	programs.StartWatcher(ctx, a.db, a.logger, func(wsID string, d programs.DeltaScope) {
		a.audit.Record(audit.EventProgramsDelta, "", "", audit.Detail{
			"project": wsID, "added": len(d.Added),
			"removed": len(d.Removed), "changed": len(d.Changed),
		}, audit.OutcomeOk)
		// UI (issue #30): toast + badge proyek di sidebar. Payload hanya
		// id proyek + hitungan — isi scope tidak ikut event.
		wailsruntime.EventsEmit(ctx, "programs:delta", map[string]any{
			"projectId": wsID,
			"added":     len(d.Added),
			"removed":   len(d.Removed),
			"changed":   len(d.Changed),
		})
	})
	if len(a.recovered) > 0 {
		wailsruntime.EventsEmit(ctx, "workspace:recovered", map[string]any{"taskIds": a.recovered})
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
			wailsruntime.WindowShow(a.ctx)
		})
		if settings, err := a.db.AllSettings(ctx); err == nil &&
			(unquoteSetting(settings[settingDesktopCloseToTray]) == "true" ||
				unquoteSetting(settings[settingDesktopStartAtLogin]) == "true") {
			a.startDesktopTray()
		}
	}
}

func (a *App) beforeClose(ctx context.Context) bool {
	rows, err := a.db.ListNonTerminalTasks(ctx)
	if err != nil || len(rows) == 0 {
		return false
	}
	view, err := a.DesktopGet()
	if err == nil && view.Preferences.CloseToTray && desktop.PlatformAvailable() {
		wailsruntime.WindowHide(ctx)
		return true
	}
	choice, err := wailsruntime.MessageDialog(ctx, wailsruntime.MessageDialogOptions{
		Type: wailsruntime.QuestionDialog, Title: "Work is still active",
		Message:       "Quit and stop active work, or keep Agent1337 running in the tray?",
		Buttons:       []string{"Keep running in tray", "Quit anyway", "Cancel"},
		DefaultButton: "Cancel", CancelButton: "Cancel",
	})
	if err != nil || choice == "Cancel" || choice == "" {
		return true
	}
	if choice == "Keep running in tray" && desktop.PlatformAvailable() {
		wailsruntime.WindowHide(ctx)
		return true
	}
	a.forcedQuit = true
	return false
}

func (a *App) shutdown(ctx context.Context) {
	a.logger.Info("app: shutdown")
	if a.agent != nil {
		a.agent.Shutdown()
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
	if a.forcedQuit {
		a.tasks.StopInterrupted()
	} else {
		a.tasks.Stop()
	}
	// Sesi Private tidak boleh bertahan melewati shutdown.
	a.purgeStaleEphemeralSessions(context.Background())
	if err := a.db.Close(); err != nil {
		a.logger.Error("app: close db", "err", err)
	}
}
