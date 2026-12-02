package browser

// Deteksi browser yang TERPASANG di mesin user, dua keluarga:
//
//	chromium — Chrome, Chromium, Brave, Edge, Vivaldi, Opera, …
//	           (WebDriver/CDP, dikendalikan go-rod — driver_cdp.go)
//	firefox  — Firefox, ESR, LibreWolf, Waterfox, Zen, Floorp
//	           (WebDriver BiDi — driver_bidi.go; stock Firefox TIDAK
//	           bicara CDP, itu sebabnya driver kedua diperlukan)
//
// Pola deteksi sama dengan chromium.go (offline-first: hanya binary yang
// SUDAH ada; aplikasi tidak pernah mengunduh browser). Urutan auto:
// browser default OS user → keluarga chromium → keluarga firefox
// (ADR 0003). FindChromium tetap chromium-saja karena web_crawl
// terikat go-rod/CDP.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// Family keluarga protokol browser.
type Family string

const (
	FamilyChromium Family = "chromium" // CDP via go-rod
	FamilyFirefox  Family = "firefox"  // WebDriver BiDi
)

// Detected satu browser terpasang.
type Detected struct {
	Name   string `json:"name"`   // nama binary (base)
	Path   string `json:"path"`   // path absolut
	Family Family `json:"family"` // menentukan driver
}

// firefoxNames nama binary keluarga firefox di PATH.
func firefoxNames() []string {
	switch runtime.GOOS {
	case "windows":
		return []string{"firefox.exe", "librewolf.exe", "waterfox.exe", "floorp.exe", "zen.exe"}
	case "darwin":
		return []string{"firefox", "firefox-esr", "librewolf", "waterfox", "floorp", "zen"}
	default:
		return []string{
			"firefox", "firefox-esr", "firefox-bin", "firefox-nightly",
			"librewolf", "waterfox", "waterfox-current", "floorp", "zen", "zen-browser",
		}
	}
}

// firefoxSpecificCandidates lokasi khas OS di luar PATH.
func firefoxSpecificCandidates() []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{
			"/Applications/Firefox.app/Contents/MacOS/firefox",
			"/Applications/Firefox Developer Edition.app/Contents/MacOS/firefox",
			"/Applications/Firefox Nightly.app/Contents/MacOS/firefox",
			"/Applications/LibreWolf.app/Contents/MacOS/librewolf",
			"/Applications/Waterfox.app/Contents/MacOS/waterfox",
			"/Applications/Zen Browser.app/Contents/MacOS/zen",
			"/Applications/Floorp.app/Contents/MacOS/floorp",
		}
	case "windows":
		var out []string
		for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "LocalAppData"} {
			base := os.Getenv(env)
			if base == "" {
				continue
			}
			out = append(out,
				filepath.Join(base, "Mozilla Firefox", "firefox.exe"),
				filepath.Join(base, "LibreWolf", "librewolf.exe"),
				filepath.Join(base, "Waterfox", "waterfox.exe"),
				filepath.Join(base, "Floorp Browser", "floorp.exe"),
				filepath.Join(base, "zen", "zen.exe"),
			)
		}
		return out
	}
	return nil
}

// familyOf tebak keluarga dari nama binary: penanda firefox dulu,
// sisanya diasumsikan chromium (fork chromium jauh lebih banyak; kalau
// salah, rod gagal dengan error jujur saat connect).
func familyOf(name string) Family {
	n := strings.ToLower(name)
	for _, m := range []string{"firefox", "librewolf", "waterfox", "floorp", "zen"} {
		if strings.Contains(n, m) {
			return FamilyFirefox
		}
	}
	return FamilyChromium
}

// Detect kumpulkan SEMUA browser terpasang yang didukung: PATH +
// lokasi khas OS + cache Playwright. Keluarga chromium diurutkan
// lebih dulu (paritas fitur penuh), firefox menyusul; dalam keluarga
// diurutkan nama. Duplikat path dibuang.
func Detect() []Detected {
	var out []Detected
	seen := map[string]bool{}
	add := func(name, path string) {
		if path == "" || seen[path] {
			return
		}
		if !isExecutable(path) {
			return
		}
		seen[path] = true
		if name == "" {
			name = strings.TrimSuffix(filepath.Base(path), ".exe")
		}
		out = append(out, Detected{Name: name, Path: path, Family: familyOf(name)})
	}

	names := append(append([]string{}, chromiumNames()...), firefoxNames()...)
	for _, n := range names {
		if p, err := lookPath(n); err == nil {
			add(n, resolveSymlink(p))
		}
	}
	for _, p := range playwrightCandidates() {
		add("", p)
	}
	for _, p := range systemSpecificCandidates() {
		add("", p)
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Family != out[j].Family {
			return out[i].Family == FamilyChromium
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// systemSpecificCandidates bisa ditukar test agar deteksi terisolasi dari
// browser yang terpasang di mesin host/runner.
var systemSpecificCandidates = func() []string {
	return append(osSpecificCandidates(), firefoxSpecificCandidates()...)
}

// runCmd bisa ditukar test (deteksi default OS dipanggil tanpa shell).
var runCmd = func(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).Output()
	return string(out), err
}

// OSDefaultBrowser nama binary browser default OS user — dipakai auto
// selectBrowser agar agent memakai browser yang benar-benar dipakai
// user sehari-hari. macOS sengaja tidak didukung (parsing LaunchServices
// rapuh): return false, auto jatuh ke urutan keluarga (ADR 0003).
func OSDefaultBrowser() (string, bool) {
	switch runtime.GOOS {
	case "linux":
		raw, err := runCmd("xdg-settings", "get", "default-web-browser")
		if err == nil {
			if name := desktopBinaryName(strings.TrimSpace(raw)); name != "" {
				return name, true
			}
		}
		return "", false
	case "windows":
		progID := windowsDefaultProgID()
		for prefix, bin := range map[string]string{
			"FirefoxURL":  "firefox",
			"FirefoxHTML": "firefox",
			"ChromeHTML":  "chrome",
			"BraveBHTML":  "brave",
			"BraveHTML":   "brave",
			"MSEdgeHTM":   "msedge",
			"Vivaldi":     "vivaldi",
			"OperaStable": "opera",
		} {
			if strings.HasPrefix(progID, prefix) {
				return bin, true
			}
		}
		return "", false
	default:
		return "", false
	}
}

// desktopBinaryName turunkan nama binary dari nama file .desktop:
// "firefox.desktop" → "firefox"; "org.mozilla.firefox.desktop" dicari
// file .desktop-nya dan dibaca Exec= (token pertama) bila ada.
func desktopBinaryName(desktopID string) string {
	if desktopID == "" {
		return ""
	}
	base := strings.TrimSuffix(filepath.Base(desktopID), ".desktop")
	// Nama vendor (org.mozilla.firefox) bukan nama binary — coba baca
	// Exec= dari file .desktop bila ketemu di lokasi standar.
	if strings.Contains(base, ".") {
		for _, dir := range []string{
			filepath.Join(xdgDataHome(), "applications"),
			"/usr/share/applications",
			"/usr/local/share/applications",
			"/var/lib/flatpak/exports/share/applications",
		} {
			if bin := execLine(filepath.Join(dir, filepath.Base(desktopID))); bin != "" {
				return bin
			}
		}
	}
	return base
}

func xdgDataHome() string {
	if v := os.Getenv("XDG_DATA_HOME"); v != "" {
		return v
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share")
}

// execLine baca token pertama field Exec= dari file .desktop.
func execLine(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "Exec=") {
			fields := strings.Fields(strings.TrimPrefix(line, "Exec="))
			if len(fields) > 0 {
				return strings.TrimSuffix(filepath.Base(fields[0]), ".exe")
			}
		}
	}
	return ""
}

// selectBrowser pilih browser untuk manager: setting browser.binary
// ("auto" | path absolut) → auto: default OS bila termasuk terdeteksi →
// urutan Detect (chromium dulu). Error menyebut opsi yang ada supaya
// user tahu harus apa.
func (m *Manager) selectBrowser(ctx context.Context) (Detected, error) {
	raw, _ := m.opts.SettingsFn(ctx, SettingBinary)
	v := strings.TrimSpace(settingStr(raw))
	if v != "" && v != "auto" {
		if !isExecutable(v) {
			return Detected{}, fmt.Errorf("browser.binary points to a missing/non-executable file: %q — clear it or pick another in Settings", v)
		}
		return Detected{
			Name:   strings.TrimSuffix(filepath.Base(v), ".exe"),
			Path:   v,
			Family: familyOf(v),
		}, nil
	}

	// Auto: default OS dulu (browser yang user pakai sehari-hari).
	if name, ok := OSDefaultBrowser(); ok {
		for _, d := range Detect() {
			if strings.EqualFold(d.Name, name) {
				return d, nil
			}
		}
		// Default OS bukan browser terdeteksi/lokal (mis. web app) —
		// jatuh ke urutan keluarga di bawah.
		_ = name
	}
	list := Detect()
	if len(list) == 0 {
		return Detected{}, fmt.Errorf("no supported browser detected — install Chrome/Chromium/Brave/Edge (CDP) or Firefox/LibreWolf/Waterfox/Zen/Floorp (BiDi), or set AGENT1337_CHROMIUM")
	}
	return list[0], nil
}
