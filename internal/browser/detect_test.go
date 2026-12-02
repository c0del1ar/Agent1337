package browser

// Unit test deteksi browser: pemetaan keluarga, urutan auto (chromium
// dulu), parsing .desktop, dan selectBrowser dengan setting binary.
// lookPath/runCmd ditukar test — tidak ada exec nyata.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func fakeBin(t *testing.T, dir, name string) string {
	t.Helper()
	bin := filepath.Join(dir, name)
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

func withFakePath(t *testing.T, dirs ...string) {
	t.Helper()
	t.Setenv("PATH", strings.Join(dirs, string(os.PathListSeparator)))
	// Playwright cache & lokasi khas OS membaca env ini — isolasi dari mesin nyata.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ProgramFiles", "")
	t.Setenv("ProgramFiles(x86)", "")
	t.Setenv("LocalAppData", "")
	oldLookPath := lookPath
	lookPath = func(name string) (string, error) {
		for _, d := range dirs {
			p := filepath.Join(d, name)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p, nil
			}
		}
		return "", os.ErrNotExist
	}
	oldSys := systemSpecificCandidates
	systemSpecificCandidates = func() []string { return nil }
	t.Cleanup(func() {
		lookPath = oldLookPath
		systemSpecificCandidates = oldSys
	})
}

func TestFamilyOf(t *testing.T) {
	firefox := []string{"firefox", "firefox-esr", "librewolf", "waterfox-current", "floorp", "zen-browser", "/usr/bin/firefox"}
	for _, n := range firefox {
		if familyOf(n) != FamilyFirefox {
			t.Errorf("familyOf(%q) = %s, want firefox", n, familyOf(n))
		}
	}
	chromium := []string{"chrome", "google-chrome-stable", "brave", "chromium", "microsoft-edge", "vivaldi", "opera", "/usr/bin/brave"}
	for _, n := range chromium {
		if familyOf(n) != FamilyChromium {
			t.Errorf("familyOf(%q) = %s, want chromium", n, familyOf(n))
		}
	}
	// Nama asing → chromium (fork chromium; rod gagal jujur bila salah).
	if familyOf("random-binary") != FamilyChromium {
		t.Error("nama asing harus diasumsikan chromium")
	}
}

func TestDetectOrderChromiumFirst(t *testing.T) {
	dir := t.TempDir()
	chromeName, firefoxName := "google-chrome", "firefox"
	if runtime.GOOS == "windows" {
		chromeName, firefoxName = "chrome.exe", "firefox.exe"
	}
	// Firefox dan chrome tersedia — chromium harus di depan.
	chrome := fakeBin(t, dir, chromeName)
	firefoxBin := fakeBin(t, dir, firefoxName)
	withFakePath(t, dir)

	list := Detect()
	if len(list) != 2 {
		t.Fatalf("detected = %v (%d), want 2", list, len(list))
	}
	wantChrome := resolveSymlink(chrome)
	wantFirefox := resolveSymlink(firefoxBin)
	if list[0].Family != FamilyChromium || list[0].Path != wantChrome {
		t.Errorf("urutan pertama = %+v, want chromium %s", list[0], wantChrome)
	}
	if list[1].Family != FamilyFirefox || list[1].Path != wantFirefox {
		t.Errorf("urutan kedua = %+v, want firefox %s", list[1], wantFirefox)
	}
}

func TestDesktopBinaryName(t *testing.T) {
	if got := desktopBinaryName("firefox.desktop"); got != "firefox" {
		t.Errorf("firefox.desktop → %q", got)
	}
	if got := desktopBinaryName("brave-browser.desktop"); got != "brave-browser" {
		t.Errorf("brave desktop → %q", got)
	}
	// Vendor-prefixed: baca Exec= dari file .desktop tiruan.
	xdg := t.TempDir()
	appDir := filepath.Join(xdg, "applications")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "org.mozilla.firefox.desktop"),
		[]byte("[Desktop Entry]\nExec=/usr/lib/firefox/firefox %u\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_DATA_HOME", xdg)
	if got := desktopBinaryName("org.mozilla.firefox.desktop"); got != "firefox" {
		t.Errorf("vendor desktop → %q, want firefox", got)
	}
}

func TestOSDefaultBrowserLinux(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("test ini untuk linux (xdg-settings)")
	}
	old := runCmd
	runCmd = func(name string, args ...string) (string, error) {
		if name != "xdg-settings" {
			return "", fmt.Errorf("unexpected %s", name)
		}
		return "firefox.desktop\n", nil
	}
	t.Cleanup(func() { runCmd = old })
	name, ok := OSDefaultBrowser()
	if !ok || name != "firefox" {
		t.Fatalf("default = %q, %v", name, ok)
	}
}

func TestSelectBrowserAutoPicksOSDefault(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("test ini untuk linux")
	}
	dir := t.TempDir()
	fakeBin(t, dir, "google-chrome")
	fakeBin(t, dir, "firefox")
	withFakePath(t, dir)
	old := runCmd
	runCmd = func(string, ...string) (string, error) { return "firefox.desktop\n", nil }
	t.Cleanup(func() { runCmd = old })

	m := newTestManager(t, nil)
	det, err := m.selectBrowser(context.Background())
	if err != nil {
		t.Fatalf("selectBrowser: %v", err)
	}
	if det.Family != FamilyFirefox {
		t.Fatalf("auto harus pilih default OS (firefox), got %+v", det)
	}
}

func TestSelectBrowserExplicitPath(t *testing.T) {
	dir := t.TempDir()
	bin := fakeBin(t, dir, "my-firefox-fork")
	m := newTestManager(t, map[string]string{SettingBinary: fmt.Sprintf("%q", bin)})
	det, err := m.selectBrowser(context.Background())
	if err != nil {
		t.Fatalf("selectBrowser: %v", err)
	}
	if det.Path != bin || det.Family != FamilyFirefox {
		t.Fatalf("explicit = %+v", det)
	}
	// Path tidak ada → error jujur.
	m2 := newTestManager(t, map[string]string{SettingBinary: `"/nonexistent/browser"`})
	if _, err := m2.selectBrowser(context.Background()); err == nil {
		t.Fatal("path bogus harus error")
	}
}

func TestSelectBrowserEmpty(t *testing.T) {
	withFakePath(t, t.TempDir()) // PATH kosong dari browser
	old := runCmd
	runCmd = func(string, ...string) (string, error) { return "", fmt.Errorf("no xdg") }
	t.Cleanup(func() { runCmd = old })

	m := newTestManager(t, nil)
	if _, err := m.selectBrowser(context.Background()); err == nil {
		t.Fatal("tidak ada browser terdeteksi harus error")
	}
}
