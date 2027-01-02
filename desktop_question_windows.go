//go:build windows

package main

import "golang.org/x/sys/windows"

// Wails v2 maps every Windows question to MB_YESNO and discards custom
// labels. Use the native three-way prompt when keeping the tray is possible.
func trayQuestion(q quitQuestion) (quitChoice, error) {
	title, err := windows.UTF16PtrFromString(q.Title)
	if err != nil {
		return cancelQuit, err
	}
	message, err := windows.UTF16PtrFromString(q.Message + "\n\nYes — Quit anyway\nNo — Keep running in tray\nCancel — Leave the window as it is")
	if err != nil {
		return cancelQuit, err
	}
	button, err := windows.MessageBox(0, message, title, windows.MB_YESNOCANCEL|windows.MB_DEFBUTTON3|windows.MB_ICONQUESTION|windows.MB_SETFOREGROUND)
	switch button {
	case 6: // IDYES
		return quitAnyway, nil
	case 7: // IDNO
		return keepInTray, nil
	default:
		return cancelQuit, err
	}
}
