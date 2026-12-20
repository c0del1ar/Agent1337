package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type fakeTab struct {
	closed bool
}

func (f *fakeTab) Navigate(context.Context, string, time.Duration) (string, error) {
	return "about:blank", nil
}
func (f *fakeTab) EvalJS(context.Context, string, ...any) (json.RawMessage, error) {
	return json.RawMessage(`null`), nil
}
func (f *fakeTab) Click(context.Context, string) error                     { return nil }
func (f *fakeTab) Type(context.Context, string, string, bool) error        { return nil }
func (f *fakeTab) Screenshot(context.Context) ([]byte, error)              { return nil, fmt.Errorf("no") }
func (f *fakeTab) ApplyCookies(context.Context, string, [][2]string) error { return nil }
func (f *fakeTab) URLTitle(context.Context) (string, string, error)        { return "about:blank", "", nil }
func (f *fakeTab) WatchPrompts(func(string))                               {}
func (f *fakeTab) Close(context.Context) error {
	f.closed = true
	return nil
}

type fakeDriver struct {
	closed string
	family Family
	bin    string
}

func (f *fakeDriver) NewTab(context.Context) (tabHandle, error)  { return &fakeTab{}, nil }
func (f *fakeDriver) ClearCookies(context.Context, string) error { return nil }
func (f *fakeDriver) Close(reason string)                        { f.closed = reason }
func (f *fakeDriver) Family() Family                             { return f.family }
func (f *fakeDriver) Binary() string                             { return f.bin }

func TestClosePrivateLockedIsolatesPersistentDriver(t *testing.T) {
	m := newTestManager(t, nil)
	dir := t.TempDir()
	marker := filepath.Join(dir, "profile")
	if err := os.WriteFile(marker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	persist := &fakeDriver{family: FamilyChromium, bin: "/bin/chromium"}
	priv := &fakeDriver{family: FamilyChromium, bin: "/bin/chromium"}
	persistTab := &fakeTab{}
	privTab := &fakeTab{}
	m.mu.Lock()
	m.drv = persist
	m.privateDrv = priv
	m.privateProfileDir = dir
	m.sessions = map[string]*session{
		"c_normal": {convID: "c_normal", tab: persistTab},
		"c_priv":   {convID: "c_priv", tab: privTab, private: true},
	}
	m.mu.Unlock()

	m.mu.Lock()
	m.closePrivateLocked("test")
	m.mu.Unlock()

	if priv.closed == "" || !privTab.closed {
		t.Error("private driver/tab harus ditutup")
	}
	if persist.closed != "" || persistTab.closed {
		t.Error("driver/sesi persisten tidak boleh ikut ditutup")
	}
	if _, ok := m.sessions["c_priv"]; ok {
		t.Error("sesi private harus dihapus dari map")
	}
	if _, ok := m.sessions["c_normal"]; !ok {
		t.Error("sesi persisten harus tetap ada")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("profil temp private harus dihapus: %v", err)
	}
}
