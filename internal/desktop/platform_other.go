//go:build !windows

package desktop

func PlatformAvailable() bool                                        { return false }
func Notify(string, string, string) error                            { return nil }
func SetActivationHandler(func(string))                              {}
func SetStartAtLogin(bool, string) error                             { return nil }
func GetStartAtLogin(string) (bool, error)                           { return false, nil }
func RunTray([]byte, func(), func(), func(), func(), func(), func()) {}
func QuitTray()                                                      {}
