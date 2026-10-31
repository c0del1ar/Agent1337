//go:build windows

package tools

// Probe asli di host Windows: command output yang akan diparse parser
// murni bersama. Env bersih ala §5 (PATH/HOME/USERPROFILE).

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// winProbeTimeout batas per command probe.
const winProbeTimeout = 15 * time.Second

// runWinCommand jalankan command Windows dengan env bersih.
func runWinCommand(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), winProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"USERPROFILE=" + os.Getenv("USERPROFILE"),
	}
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s gagal: %w", name, err)
	}
	return string(out), nil
}

func probeServicePaths() (string, error) {
	return runWinCommand("powershell", "-NoProfile", "-Command",
		"Get-CimInstance Win32_Service | Select-Object Name,PathName,StartMode | ConvertTo-Json -Compress")
}

func probeAlwaysInstallElevated() (string, error) {
	hkcu, err := runWinCommand("reg", "query",
		"HKCU\\SOFTWARE\\Policies\\Microsoft\\Windows\\Installer", "/v", "AlwaysInstallElevated")
	if err != nil {
		hkcu = "HKCU: tidak ada nilai"
	}
	hklm, err := runWinCommand("reg", "query",
		"HKLM\\SOFTWARE\\Policies\\Microsoft\\Windows\\Installer", "/v", "AlwaysInstallElevated")
	if err != nil {
		hklm = "HKLM: tidak ada nilai"
	}
	return "HKCU query:\n" + hkcu + "\nHKLM query:\n" + hklm, nil
}

func probeSchtasksList() (string, error) {
	return runWinCommand("schtasks", "/query", "/fo", "LIST", "/v")
}

// probeServicePerms kumpulkan icacls untuk binary service dengan path
// unquoted/berisiko — hasil gabungan diparse rowsFromIcacls.
func probeServicePerms() (string, error) {
	out, err := probeServicePaths()
	if err != nil {
		return "", err
	}
	var combined strings.Builder
	for _, svc := range parseServicePathsJSON(out) {
		if svc.PathName == "" {
			continue
		}
		// Ambil path exe (sebelum argumen) — icacls butuh path file.
		exe := strings.TrimSpace(svc.PathName)
		exe = strings.Trim(exe, "\"")
		if i := strings.Index(strings.ToLower(exe), ".exe"); i >= 0 {
			exe = exe[:i+4]
		}
		if !strings.HasPrefix(strings.ToLower(exe), "c:\\") {
			continue
		}
		icaclsOut, err := runWinCommand("icacls", exe)
		if err != nil {
			continue
		}
		combined.WriteString("BINARY: " + exe + "\n" + icaclsOut + "\n")
	}
	return combined.String(), nil
}
