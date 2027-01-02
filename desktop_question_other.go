//go:build !windows

package main

// Only the Windows adapter can report a ready tray.
func trayQuestion(quitQuestion) (quitChoice, error) { return cancelQuit, errDesktopUnavailable }
