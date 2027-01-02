package main

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	runtime "github.com/wailsapp/wails/v2/pkg/runtime"

	"agent1337/internal/desktop"
)

// The Wails context exists only while its frontend can accept calls.
type wailsDesktop struct {
	ctx atomic.Pointer[context.Context]
}

func (h *wailsDesktop) ready() bool { return h.ctx.Load() != nil }

func (h *wailsDesktop) emit(name string, payload any) {
	if ctx := h.ctx.Load(); ctx != nil {
		runtime.EventsEmit(*ctx, name, payload)
	}
}

func (h *wailsDesktop) pickPath(kind pathDialogKind, dialog pathDialogOptions) (string, error) {
	ctx := h.ctx.Load()
	if ctx == nil {
		return "", errDesktopUnavailable
	}
	filters := make([]runtime.FileFilter, len(dialog.Filters))
	for i, filter := range dialog.Filters {
		filters[i] = runtime.FileFilter{DisplayName: filter.DisplayName, Pattern: filter.Pattern}
	}
	switch kind {
	case openDirectory:
		return runtime.OpenDirectoryDialog(*ctx, runtime.OpenDialogOptions{Title: dialog.Title})
	case saveFile:
		return runtime.SaveFileDialog(*ctx, runtime.SaveDialogOptions{
			Title: dialog.Title, DefaultFilename: dialog.DefaultFilename, Filters: filters,
		})
	default:
		return runtime.OpenFileDialog(*ctx, runtime.OpenDialogOptions{
			Title: dialog.Title, DefaultFilename: dialog.DefaultFilename, Filters: filters,
		})
	}
}

func (h *wailsDesktop) showError(title, message string) {
	if ctx := h.ctx.Load(); ctx != nil {
		_, _ = runtime.MessageDialog(*ctx, runtime.MessageDialogOptions{
			Type: runtime.ErrorDialog, Title: title, Message: message,
		})
	}
}

func (h *wailsDesktop) askQuit(question quitQuestion) (quitChoice, error) {
	ctx := h.ctx.Load()
	if ctx == nil {
		return cancelQuit, errDesktopUnavailable
	}
	if question.AllowTray {
		return trayQuestion(question)
	}
	// Linux and Windows always return Yes/No for a Wails v2 question.
	// Use those same two labels on macOS so the safe default is consistent.
	reply, err := runtime.MessageDialog(*ctx, runtime.MessageDialogOptions{
		Type: runtime.QuestionDialog, Title: question.Title, Message: question.Message,
		Buttons: []string{"Yes", "No"}, DefaultButton: "No", CancelButton: "No",
	})
	if err != nil || reply != "Yes" {
		return cancelQuit, err
	}
	return quitAnyway, nil
}

func (h *wailsDesktop) openURL(url string) {
	if ctx := h.ctx.Load(); ctx != nil {
		runtime.BrowserOpenURL(*ctx, url)
	}
}

func (h *wailsDesktop) show() {
	if ctx := h.ctx.Load(); ctx != nil {
		runtime.WindowShow(*ctx)
	}
}

func (h *wailsDesktop) hide() {
	if ctx := h.ctx.Load(); ctx != nil {
		runtime.WindowHide(*ctx)
	}
}

func (h *wailsDesktop) quit() {
	if ctx := h.ctx.Load(); ctx != nil {
		runtime.Quit(*ctx)
	}
}

func linuxOptions() *linux.Options {
	opts := &linux.Options{
		WebviewGpuPolicy: linux.WebviewGpuPolicyOnDemand,
	}
	if os.Getenv("AGENT1337_SOFTWARE_RENDER") != "" {
		opts.WebviewGpuPolicy = linux.WebviewGpuPolicyNever
	}
	return opts
}

const desktopInstanceID = "Agent1337.Desktop"

func runWailsDesktop(app *App, host *wailsDesktop, releaseLaunch func()) error {
	// Wails starts OnStartup on a goroutine. Serialize startup with
	// shutdown, including an early quit while the app is still opening.
	startHidden := desktop.PlatformAvailable() && autostartRequested()
	var lifecycle sync.Mutex
	var started atomic.Bool
	closed := false
	closeApp := func() {
		lifecycle.Lock()
		defer lifecycle.Unlock()
		if closed {
			return
		}
		closed = true
		started.Store(false)
		host.ctx.Store(nil)
		app.shutdown()
	}
	defer closeApp()
	return wails.Run(&options.App{
		Title:                    "Agent1337",
		Width:                    1180,
		Height:                   820,
		MinWidth:                 520,
		MinHeight:                580,
		StartHidden:              startHidden,
		EnableDefaultContextMenu: false,
		AssetServer: &assetserver.Options{
			Assets: assets, Middleware: assetMiddleware,
		},
		BackgroundColour: &options.RGBA{R: 17, G: 19, B: 21, A: 1},
		Linux:            linuxOptions(),
		OnStartup: func(ctx context.Context) {
			lifecycle.Lock()
			defer lifecycle.Unlock()
			if closed || started.Load() {
				return
			}
			host.ctx.Store(&ctx)
			app.startup(ctx)
			app.tasks.Start(app.ctx)
			started.Store(true)
			if startHidden {
				// A stale Run entry or a failed tray must not strand a hidden app.
				time.AfterFunc(5*time.Second, func() {
					if app.ctx.Err() == nil && !app.trayReady.Load() {
						host.show()
					}
				})
			}
		},
		// On Linux OnStartup can run before Wails registers its D-Bus name.
		OnDomReady: func(context.Context) { releaseLaunch() },
		OnBeforeClose: func(ctx context.Context) bool {
			// Never block the native UI on startup work that can itself emit UI events.
			return started.Load() && app.beforeClose(ctx)
		},
		OnShutdown: func(context.Context) { closeApp() },
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               desktopInstanceID,
			OnSecondInstanceLaunch: func(options.SecondInstanceData) { host.show() },
		},
		Bind: []interface{}{app},
	})
}

// Let the OS single-instance handler bring the owner forward. If it cannot
// contact an owner, this window shows the lock error without opening SQLite.
func showWorkspaceBusy(forward bool) error {
	var instance *options.SingleInstanceLock
	if forward {
		instance = &options.SingleInstanceLock{UniqueId: desktopInstanceID}
	}
	return wails.Run(&options.App{
		Title:              "Agent1337",
		StartHidden:        true,
		AssetServer:        &assetserver.Options{Assets: assets, Middleware: assetMiddleware},
		SingleInstanceLock: instance,
		OnDomReady: func(ctx context.Context) {
			_, _ = runtime.MessageDialog(ctx, runtime.MessageDialogOptions{
				Type: runtime.ErrorDialog, Title: "Workspace already open",
				Message: "Open the existing Agent1337 window or wait for it to close, then try again.",
			})
			runtime.Quit(ctx)
		},
	})
}
