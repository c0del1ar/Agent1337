package main

import "errors"

type pathDialogKind int

const (
	openFile pathDialogKind = iota
	openDirectory
	saveFile
)

type fileFilter struct {
	DisplayName string
	Pattern     string
}

type pathDialogOptions struct {
	Title           string
	DefaultFilename string
	Filters         []fileFilter
}

type quitQuestion struct {
	Title, Message string
	AllowTray      bool
}

type quitChoice uint8

const (
	cancelQuit quitChoice = iota
	quitAnyway
	keepInTray
)

// desktopHost is supplied by the desktop framework. Binding methods can
// also run headlessly, including tests and report rendering.
type desktopHost interface {
	ready() bool
	emit(name string, payload any)
	pickPath(pathDialogKind, pathDialogOptions) (string, error)
	showError(title, message string)
	askQuit(quitQuestion) (quitChoice, error)
	openURL(string)
	show()
	isVisible() bool
	hide()
	quit()
}

var errDesktopUnavailable = errors.New("the desktop window is unavailable")

type headlessDesktop struct{}

func (headlessDesktop) showError(string, string) {}
func (headlessDesktop) ready() bool              { return false }
func (headlessDesktop) emit(string, any)         {}
func (headlessDesktop) openURL(string)           {}
func (headlessDesktop) show()                    {}
func (headlessDesktop) isVisible() bool          { return false }
func (headlessDesktop) hide()                    {}
func (headlessDesktop) quit()                    {}
func (headlessDesktop) pickPath(pathDialogKind, pathDialogOptions) (string, error) {
	return "", errDesktopUnavailable
}
func (headlessDesktop) askQuit(quitQuestion) (quitChoice, error) {
	return cancelQuit, errDesktopUnavailable
}
