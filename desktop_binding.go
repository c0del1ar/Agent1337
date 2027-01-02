package main

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"

	"agent1337/internal/agent"
	"agent1337/internal/desktop"
	"agent1337/internal/mcp"
)

const (
	settingDesktopNotifications = "desktop.notifications"
	settingDesktopCloseToTray   = "desktop.close_to_tray"
	settingDesktopStartAtLogin  = "desktop.start_at_login"
)

type DesktopView struct {
	Preferences desktop.Preferences `json:"preferences"`
	Status      desktop.Status      `json:"status"`
}

// statusDTO dan approvalDTO mencerminkan payload event taskmgr yang sama,
// dibaca field-nya dari JSON tanpa mengimpor paket taskmgr.
type statusDTO struct {
	TaskID string `json:"taskId"`
	Status string `json:"status"`
}

type approvalDTO struct {
	TaskID string `json:"taskId"`
}

func (a *App) DesktopGet() (DesktopView, error) {
	settings, err := a.db.AllSettings(a.ctx)
	if err != nil {
		return DesktopView{}, err
	}
	prefs := desktop.Preferences{
		Notifications: unquoteSetting(settings[settingDesktopNotifications]) == "true",
		CloseToTray:   unquoteSetting(settings[settingDesktopCloseToTray]) == "true",
		StartAtLogin:  unquoteSetting(settings[settingDesktopStartAtLogin]) == "true",
	}
	status := desktop.Status{Platform: runtime.GOOS, Permission: "unsupported", Available: desktop.PlatformAvailable()}
	if runtime.GOOS == "windows" {
		status.Permission = "not_requested"
	}
	if !a.desktop.ready() {
		status.DevMode = true
	}
	return DesktopView{Preferences: prefs, Status: status}, nil
}

func (a *App) DesktopSave(prefs desktop.Preferences) (desktop.Preferences, error) {
	a.desktopPrefsMu.Lock()
	defer a.desktopPrefsMu.Unlock()
	if prefs.CloseToTray && runtime.GOOS != "windows" {
		return desktop.Preferences{}, fmt.Errorf("system tray is not available on %s", runtime.GOOS)
	}
	if prefs.StartAtLogin && runtime.GOOS != "windows" {
		return desktop.Preferences{}, fmt.Errorf("start at login is not available on %s", runtime.GOOS)
	}
	patch := map[string]string{
		settingDesktopNotifications: marshalSetting(fmt.Sprint(prefs.Notifications)),
		settingDesktopCloseToTray:   marshalSetting(fmt.Sprint(prefs.CloseToTray)),
		settingDesktopStartAtLogin:  marshalSetting(fmt.Sprint(prefs.StartAtLogin)),
	}
	var previous bool
	if desktop.PlatformAvailable() {
		view, err := a.DesktopGet()
		if err != nil {
			return desktop.Preferences{}, err
		}
		previous = view.Preferences.StartAtLogin
	}
	if err := saveLoginPreference(previous, prefs.StartAtLogin, a.applyStartAtLogin, func() error {
		_, err := a.SettingsSave(patch)
		return err
	}); err != nil {
		return desktop.Preferences{}, err
	}
	if a.desktop.ready() && (prefs.CloseToTray || prefs.StartAtLogin) {
		a.startDesktopTray()
	}
	return prefs, nil
}

// Keep the OS entry and the saved switch in sync, including disabling it.
func saveLoginPreference(previous, next bool, apply func(bool) error, save func() error) error {
	if previous == next {
		return save()
	}
	if err := apply(next); err != nil {
		return err
	}
	if err := save(); err != nil {
		if restoreErr := apply(previous); restoreErr != nil {
			return fmt.Errorf("could not restore the login preference after a settings failure: %w", restoreErr)
		}
		return err
	}
	return nil
}

func (a *App) applyStartAtLogin(enabled bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return desktop.SetStartAtLogin(enabled, exe)
}

// DesktopWindowState mencatat fokus/visibilitas jendela dari frontend.
// Notifikasi OS hanya dibunyikan saat jendela tersembunyi ATAU tidak fokus.
func (a *App) DesktopWindowState(focused, visible bool) {
	a.desktopMu.Lock()
	a.desktopFocused, a.desktopVisible = focused, visible
	a.desktopMu.Unlock()
}

func (a *App) desktopEvent(event string, payload any) {
	if event != "task:status" && event != "task:approval_required" {
		return
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	var taskID, kind string
	if event == "task:approval_required" {
		var p approvalDTO
		if json.Unmarshal(raw, &p) != nil {
			return
		}
		taskID, kind = p.TaskID, "approval"
	} else {
		var p statusDTO
		if json.Unmarshal(raw, &p) != nil {
			return
		}
		taskID = p.TaskID
		switch p.Status {
		case "completed":
			kind = "finished"
		case "completed_with_errors", "failed":
			kind = "failed"
		}
	}
	if kind == "" || taskID == "" {
		return
	}
	settings, err := a.db.AllSettings(a.ctx)
	if err != nil || unquoteSetting(settings[settingDesktopNotifications]) != "true" {
		return
	}
	a.desktopMu.RLock()
	focused, visible := a.desktopFocused, a.desktopVisible
	a.desktopMu.RUnlock()
	if desktop.ShouldNotify(true, focused, visible) {
		title, body := desktop.NotificationText(desktop.Event{Kind: kind})
		if err := desktop.Notify(title, body, taskID); err != nil {
			a.logger.Warn("desktop: notification unavailable", "err", err)
		}
	}
}

// DesktopAction meneruskan aksi tray / klik notifikasi ke frontend.
func (a *App) DesktopAction(action, taskID string) {
	a.desktop.emit("desktop:action", map[string]string{"action": action, "taskId": taskID})
}

// DesktopSnapshotView is transient. It contains no answers, approval decisions
// or saved history. TaskList and ConversationGet own those snapshots.
type DesktopSnapshotView struct {
	RecoveredTaskIDs []string               `json:"recoveredTaskIds"`
	Asks             []agent.AskUserPayload `json:"asks"`
	Elicitations     []mcp.ElicitPayload    `json:"elicitations"`
}

// DesktopSnapshot lets a newly subscribed webview recover missed startup events.
func (a *App) DesktopSnapshot() DesktopSnapshotView {
	snapshot := DesktopSnapshotView{RecoveredTaskIDs: a.recovered}
	if a.agent != nil {
		snapshot.Asks = a.agent.PendingAsks()
	}
	if a.mcp != nil {
		snapshot.Elicitations = a.mcp.PendingElicitations()
	}
	return snapshot
}
