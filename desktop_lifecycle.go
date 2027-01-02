package main

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"agent1337/internal/desktop"
)

var errDesktopClosing = errors.New("the application is shutting down")
var errDialogBusy = errors.New("finish the open desktop dialog first")
var errShutdownTimeout = errors.New("desktop cleanup timed out, pending work will be recovered at next launch")

// desktopActivity spans both synchronous runtime calls and work that survives
// their return. No Add is possible after seal, so Wait cannot miss a writer.
type desktopActivity struct {
	mu         sync.Mutex
	closed     bool
	generation uint64
	active     int
	wg         sync.WaitGroup
}

func (d *desktopActivity) enter() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return false
	}
	d.generation++
	d.active++
	d.wg.Add(1)
	return true
}

func (d *desktopActivity) leave() {
	d.mu.Lock()
	d.active--
	d.mu.Unlock()
	d.wg.Done()
}

func (d *desktopActivity) snapshot() (uint64, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.generation, d.closed
}

// An idle decision is valid only when no new call started during the check.
// Explicit Quit anyway and OS shutdown seal admission unconditionally.
func (d *desktopActivity) seal(idleGeneration *uint64) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if idleGeneration != nil && (d.active != 0 || d.generation != *idleGeneration) {
		return false
	}
	d.closed = true
	return true
}

func (h *wailsDesktop) guardRuntime(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wails/runtime" {
			if h.bridge == nil || !h.bridge.activity.enter() {
				http.Error(w, errDesktopClosing.Error(), http.StatusServiceUnavailable)
				return
			}
			defer h.bridge.activity.leave()
		}
		next.ServeHTTP(w, r)
	})
}

func (a *App) pickPath(kind pathDialogKind, opts pathDialogOptions) (string, error) {
	if !a.dialogOpen.CompareAndSwap(false, true) {
		return "", errDialogBusy
	}
	defer a.dialogOpen.Store(false)
	if _, closing := a.activity.snapshot(); closing {
		return "", errDesktopClosing
	}
	path, err := a.desktop.pickPath(kind, opts)
	if _, closing := a.activity.snapshot(); closing {
		return "", errDesktopClosing
	}
	return path, err
}

// Wails invokes shutdown hooks on its UI thread. Only start cleanup there.
// The normal Quit path joins it off-thread before asking Wails to destroy the window.
func (a *App) beginShutdown() {
	a.shutdownOnce.Do(func() {
		_, sealed := a.activity.snapshot()
		if !sealed {
			a.forcedQuit.Store(true)
		}
		a.activity.seal(nil)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		a.shutdownDeadline = ctx
		go func() {
			defer cancel()
			a.shutdown()
			close(a.shutdownDone)
		}()
	})
}

func (a *App) waitShutdown() error {
	a.beginShutdown()
	return a.awaitCleanup(a.shutdownDeadline)
}

func (a *App) awaitCleanup(deadline context.Context) error {
	select {
	case <-a.shutdownDone:
		return nil
	case <-deadline.Done():
		select {
		case <-a.shutdownDone:
			return nil
		default:
			return errShutdownTimeout
		}
	}
}

func (a *App) stopTray() {
	if a.trayReady.Swap(false) {
		desktop.QuitTray()
	}
}
