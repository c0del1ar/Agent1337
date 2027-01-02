//go:build windows

package desktop

import (
	"git.sr.ht/~jackmordaunt/go-toast/v2"
	"github.com/getlantern/systray"
	"golang.org/x/sys/windows/registry"
)

const (
	runKeyPath   = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValueName = "Agent1337"
)

func PlatformAvailable() bool { return true }

func Notify(title, body, argument string) error {
	return (&toast.Notification{AppID: "Agent1337", Title: title, Body: body, ActivationArguments: argument}).Push()
}

// SetActivationHandler menyambungkan klik toast Windows ke pemanggil —
// argumennya taskID yang disisipkan saat Notify dipanggil.
func SetActivationHandler(handler func(argument string)) {
	toast.SetActivationCallback(func(args string, _ []toast.UserData) {
		handler(args)
	})
}

// SetStartAtLogin menulis/menghapus entri Run key. --autostart membuat
// main mulai tersembunyi di tray saat Windows menjalankan entri ini.
func SetStartAtLogin(enabled bool, exePath string) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	if enabled {
		return key.SetStringValue(runValueName, `"`+exePath+`" --autostart`)
	}
	return key.DeleteValue(runValueName)
}

// GetStartAtLogin mengembalikan apakah Run key menunjuk aplikasi ini.
func GetStartAtLogin(_ string) (bool, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return false, nil // belum pernah diset = tidak aktif
	}
	defer key.Close()
	_, _, err = key.GetStringValue(runValueName)
	if err == registry.ErrNotExist {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func RunTray(onReady, onShow, onTasks, onApprovals, onMarkRead, onQuit func()) {
	systray.Run(func() {
		systray.SetTitle("Agent1337")
		systray.SetTooltip("Agent1337")
		show := systray.AddMenuItem("Show / Hide", "Toggle Agent1337")
		tasks := systray.AddMenuItem("Active Tasks", "Show active tasks")
		approvals := systray.AddMenuItem("Approval Inbox", "Review approvals")
		read := systray.AddMenuItem("Mark All Read", "Clear unread attention")
		quit := systray.AddMenuItem("Quit", "Quit Agent1337")
		onReady()
		go func() {
			for {
				select {
				case <-show.ClickedCh:
					onShow()
				case <-tasks.ClickedCh:
					onTasks()
				case <-approvals.ClickedCh:
					onApprovals()
				case <-read.ClickedCh:
					onMarkRead()
				case <-quit.ClickedCh:
					onQuit()
				}
			}
		}()
	}, func() {})
}

func QuitTray() { systray.Quit() }
