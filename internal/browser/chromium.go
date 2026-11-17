package browser

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
)

// FindChromium mencari binary Chromium/Chrome yang SUDAH ADA di sistem
// user, berlapis. Aplikasi tidak pernah mengunduh browser diam-diam
// (offline-first, PLAN/07 §7): bila tidak ketemu, kembalikan error jelas.
// Dipakai dua konsumen: tool web_crawl dan session manager di paket ini
// (browser profil persisten, ADR 0002).
//
// Urutan:
//  1. env AGENT1337_CHROMIUM (override eksplisit)
//  2. PATH: chrome/chromium/brave/edge
//  3. cache Playwright (~/.cache/ms-playwright/*/chrome-linux64/chrome)
//  4. lokasi umum macOS/Windows
func FindChromium() (string, error) {
	if p := os.Getenv("AGENT1337_CHROMIUM"); p != "" {
		if isExecutable(p) {
			return p, nil
		}
		return "", fmt.Errorf("AGENT1337_CHROMIUM=%q is not an executable file", p)
	}

	for _, name := range chromiumNames() {
		if p, err := lookPath(name); err == nil {
			return resolveSymlink(p), nil
		}
	}

	for _, p := range playwrightCandidates() {
		if isExecutable(p) {
			return p, nil
		}
	}
	for _, p := range osSpecificCandidates() {
		if isExecutable(p) {
			return p, nil
		}
	}
	return "", fmt.Errorf("chromium not found — set AGENT1337_CHROMIUM to a Chrome/Chromium binary path (e.g. ~/.cache/ms-playwright/chromium-*/chrome-linux64/chrome)")
}

func chromiumNames() []string {
	switch runtime.GOOS {
	case "windows":
		return []string{"chrome.exe", "msedge.exe", "brave.exe"}
	case "darwin":
		return []string{"chromium", "google-chrome", "brave", "microsoft-edge"}
	default:
		return []string{
			"google-chrome", "google-chrome-stable", "chromium", "chromium-browser",
			"brave", "brave-browser", "microsoft-edge", "msedge",
		}
	}
}

// playwrightCandidates memindai cache Playwright (umum ada pada mesin dev).
// Versi diurutkan menurun agar build terbaru dipilih lebih dulu.
func playwrightCandidates() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	roots := []string{
		filepath.Join(home, ".cache", "ms-playwright"),            // Linux
		filepath.Join(home, "Library", "Caches", "ms-playwright"), // macOS
		filepath.Join(home, "AppData", "Local", "ms-playwright"),  // Windows
	}
	var out []string
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		var dirs []string
		for _, e := range entries {
			if e.IsDir() {
				dirs = append(dirs, e.Name())
			}
		}
		sort.Sort(sort.Reverse(sort.StringSlice(dirs)))
		for _, d := range dirs {
			out = append(out,
				filepath.Join(root, d, "chrome-linux64", "chrome"),
				filepath.Join(root, d, "chrome-linux", "chrome"),
				filepath.Join(root, d, "chrome-mac", "Chromium.app", "Contents", "MacOS", "Chromium"),
				filepath.Join(root, d, "chrome-headless-shell-linux64", "chrome-headless-shell"),
			)
		}
	}
	return out
}

func osSpecificCandidates() []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		}
	case "windows":
		var out []string
		for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "LocalAppData"} {
			base := os.Getenv(env)
			if base == "" {
				continue
			}
			out = append(out,
				filepath.Join(base, "Google", "Chrome", "Application", "chrome.exe"),
				filepath.Join(base, "Chromium", "Application", "chrome.exe"),
				filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe"),
			)
		}
		return out
	}
	return nil
}

func isExecutable(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0o111 != 0
}

// lookPath dipecah agar mudah ditukar di test.
var lookPath = defaultLookPath

// defaultLookPath memakai exec.LookPath (dipisah agar bisa ditukar test).
func defaultLookPath(name string) (string, error) {
	return exec.LookPath(name)
}

func resolveSymlink(p string) string {
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved
	}
	return p
}
