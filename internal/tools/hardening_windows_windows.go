//go:build windows

package tools

// Implementasi check Windows asli (registry, read-only) — hanya
// terkompilasi di GOOS=windows.

import (
	"fmt"

	"golang.org/x/sys/windows/registry"
)

// windowsRegistryCheck memetakan nama check → (key path, value name).
var windowsRegistryChecks = map[string][2]string{
	"LSA RunAsPPL":                       {"SYSTEM\\CurrentControlSet\\Control\\Lsa", "RunAsPPL"},
	"SMB signing required":               {"SYSTEM\\CurrentControlSet\\Services\\LanmanServer\\Parameters", "RequireSecuritySignature"},
	"UAC enabled":                        {"SOFTWARE\\Microsoft\\Windows\\CurrentVersion\\Policies\\System", "EnableLUA"},
	"NTLMv2 only (LmCompatibilityLevel)": {"SYSTEM\\CurrentControlSet\\Control\\Lsa", "LmCompatibilityLevel"},
	"RDP NLA required":                   {"SYSTEM\\CurrentControlSet\\Control\\Terminal Server\\WinStations\\RDP-Tcp", "UserAuthentication"},
}

func runWindowsCheck(c winCheck) (string, string) {
	// Service check (wuauserv) tidak lewat registry value sederhana.
	if c.Desired == "running" {
		return checkWindowsServiceRunning(c.Name)
	}
	kv, ok := windowsRegistryChecks[c.Name]
	if !ok {
		return "skip", "check tidak terdefinisi"
	}
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, kv[0], registry.QUERY_VALUE)
	if err != nil {
		return "skip", "registry key tidak bisa dibuka: " + err.Error()
	}
	defer k.Close()
	val, _, err := k.GetIntegerValue(kv[1])
	if err != nil {
		return "warn", c.Remediation + " (value tidak disetel eksplisit)"
	}
	if fmt.Sprint(val) == c.Desired {
		return "pass", fmt.Sprintf("%s = %v", c.Name, val)
	}
	return "fail", fmt.Sprintf("current=%v — remediasi: %s", val, c.Remediation)
}

func checkWindowsServiceRunning(name string) (string, string) {
	// sc query ekuivalen via registry: Start value + CurrentStart? Cukup
	// Start type: 2 = auto, 3 = manual, 4 = disabled.
	k, err := registry.OpenKey(registry.LOCAL_MACHINE,
		"SYSTEM\\CurrentControlSet\\Services\\"+name, registry.QUERY_VALUE)
	if err != nil {
		return "skip", "service tidak ditemukan: " + err.Error()
	}
	defer k.Close()
	start, _, err := k.GetIntegerValue("Start")
	if err != nil {
		return "warn", "Start value tidak terbaca"
	}
	switch start {
	case 4:
		return "fail", "service DISABLED — " + "sc config " + name + " start= auto"
	default:
		return "pass", fmt.Sprintf("service Start=%v", start)
	}
}
