package main

import (
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"agent1337/internal/desktop"
)

const desktopInstanceID = "Agent1337.Desktop"

type wailsDesktop struct {
	native       *application.App
	window       atomic.Pointer[application.WebviewWindow]
	focusPending atomic.Bool
	quitApproved atomic.Bool
	bridge       *App // set before Run, read only during the event loop
}

func desktopAssets() application.AssetOptions {
	return application.AssetOptions{
		Handler:    application.AssetFileServerFS(assets),
		Middleware: assetMiddleware,
	}
}

func newWailsDesktop() *wailsDesktop {
	h := &wailsDesktop{}
	// Wails acquires its native instance ID in New, before any recovery or
	// SQLite access. The workspace lock also works across separate session buses.
	h.native = application.New(application.Options{
		Name:   "Agent1337",
		Assets: desktopAssets(),
		Mac:    application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID:               desktopInstanceID,
			OnSecondInstanceLaunch: func(application.SecondInstanceData) { h.show() },
		},
		ShouldQuit: func() bool {
			if h.bridge == nil || h.quitApproved.Load() {
				return true
			}
			go h.requestQuit(true)
			return false
		},
	})
	return h
}

func (h *wailsDesktop) ready() bool { return h.window.Load() != nil && h.native.Context().Err() == nil }

func (h *wailsDesktop) emit(name string, payload any) {
	if h.ready() {
		h.native.Event.Emit(name, payload)
	}
}

func (h *wailsDesktop) pickPath(kind pathDialogKind, options pathDialogOptions) (string, error) {
	window := h.window.Load()
	if window == nil || h.native.Context().Err() != nil {
		return "", errDesktopUnavailable
	}
	if kind == saveFile {
		d := h.native.Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{
			Window: window, Title: options.Title, Filename: options.DefaultFilename, CanCreateDirectories: true,
		})
		for _, filter := range options.Filters {
			d.AddFilter(filter.DisplayName, filter.Pattern)
		}
		return d.PromptForSingleSelection()
	}
	d := h.native.Dialog.OpenFile().AttachToWindow(window).SetTitle(options.Title).
		CanChooseDirectories(kind == openDirectory).CanChooseFiles(kind == openFile)
	for _, filter := range options.Filters {
		d.AddFilter(filter.DisplayName, filter.Pattern)
	}
	return d.PromptForSingleSelection()
}

func (h *wailsDesktop) showError(title, message string) {
	if window := h.window.Load(); window != nil {
		h.native.Dialog.Error().AttachToWindow(window).SetTitle(title).SetMessage(message).Show()
	}
}

func (h *wailsDesktop) askQuit(q quitQuestion) (quitChoice, error) {
	window := h.window.Load()
	if window == nil {
		return cancelQuit, errDesktopUnavailable
	}
	result := make(chan quitChoice, 1)
	d := h.native.Dialog.Question().AttachToWindow(window).SetTitle(q.Title).SetMessage(q.Message)
	d.AddButton("Cancel").SetAsDefault().SetAsCancel().OnClick(func() { result <- cancelQuit })
	if q.AllowTray {
		d.AddButton("Keep running in tray").OnClick(func() { result <- keepInTray })
	}
	d.AddButton("Quit anyway").OnClick(func() { result <- quitAnyway })
	d.Show()
	select {
	case choice := <-result:
		return choice, nil
	case <-h.native.Context().Done():
		return cancelQuit, errDesktopUnavailable
	}
}

func (h *wailsDesktop) openURL(url string) {
	if h.ready() {
		_ = h.native.Browser.OpenURL(url)
	}
}

func (h *wailsDesktop) show() {
	h.focusPending.Store(true)
	h.flushFocus()
}

func (h *wailsDesktop) flushFocus() {
	if w := h.window.Load(); w != nil && h.focusPending.Swap(false) {
		w.Show()
		if w.IsMinimised() {
			w.UnMinimise()
		}
		w.Focus()
	}
}

func (h *wailsDesktop) hide() {
	if w := h.window.Load(); w != nil {
		w.Hide()
	}
}

func (h *wailsDesktop) requestQuit(explicit bool) {
	if !h.quitApproved.Load() && !h.bridge.confirmClose(h.bridge.ctx, explicit) {
		h.quit()
	}
}

func (h *wailsDesktop) quit() {
	if h.quitApproved.CompareAndSwap(false, true) {
		h.native.Quit()
	}
}

func linuxOptions() application.LinuxWindow {
	opts := application.LinuxWindow{WebviewGpuPolicy: application.WebviewGpuPolicyOnDemand}
	if os.Getenv("AGENT1337_SOFTWARE_RENDER") != "" {
		opts.WebviewGpuPolicy = application.WebviewGpuPolicyNever
	}
	return opts
}

func (h *wailsDesktop) run(app *App) error {
	h.bridge = app
	h.native.RegisterService(application.NewServiceWithOptions(app, application.ServiceOptions{MarshalError: marshalDesktopError}))
	closeApp := sync.OnceFunc(func() {
		h.window.Store(nil)
		app.shutdown()
	})
	h.native.OnShutdown(closeApp)
	defer closeApp()

	hidden := desktop.PlatformAvailable() && autostartRequested()
	win := h.native.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "Agent1337", URL: "/",
		Width: 1180, Height: 820, MinWidth: 520, MinHeight: 580,
		DefaultContextMenuDisabled: true, Hidden: hidden,
		BackgroundColour: application.NewRGB(17, 19, 21), Linux: linuxOptions(),
	})
	win.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		if !h.quitApproved.Load() {
			event.Cancel()
			// Native dialogs require a live UI thread while a choice is pending.
			go h.requestQuit(false)
		}
	})
	win.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		if h.native.Context().Err() == nil {
			h.window.Store(win)
			h.flushFocus()
		}
	})
	app.startup(h.native.Context())
	app.tasks.Start(app.ctx)
	if hidden {
		time.AfterFunc(5*time.Second, func() {
			if app.ctx.Err() == nil && !app.trayReady.Load() {
				h.show()
			}
		})
	}
	return h.native.Run()
}

// No service is registered when the workspace is owned by a different process.
func (h *wailsDesktop) showWorkspaceBusy() error {
	h.native.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "Workspace already open", Width: 460, Height: 160,
		HTML: "<main><h2>Workspace already open</h2><p>Open the existing Agent1337 window or wait for it to close, then try again.</p></main>",
	})
	return h.native.Run()
}
