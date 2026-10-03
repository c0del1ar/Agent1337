package tools

// hardening_windows — checklist hardening Windows LOKAL (M-D, PLAN/10
// §2.3). Read-only. Di host non-Windows: seluruh check bernilai State
// "skip" — template yang jujur, bukan error, supaya report tetap punya
// daftar apa yang sebaiknya diperiksa.
//
// Check Windows sungguhan (registry) di-hardcode lewat build tag:
// hardening_windows_windows.go (GOOS=windows) vs hardening_windows_other.go.

import (
	"context"
	"fmt"
	"runtime"

	"agent1337/internal/registry"
)

// winCheck satu pemeriksaan Windows: name, desired state, remediasi.
// Di host Windows fungsi probe-nya membaca registry; di host lain probe
// nil → State skip.
type winCheck struct {
	Name        string
	Desired     string
	Remediation string
	Probe       func() (string, error) // return current value; nil di non-Windows
}

// HardeningWindows membuat tool `hardening_windows`.
func HardeningWindows() *registry.Tool {
	return &registry.Tool{
		Name:        "hardening_windows",
		Version:     "1.0.0",
		Category:    "hardening",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNone,
		Description: "Run a compact Windows hardening checklist against the LOCAL machine: LSA protection, SMB signing, UAC, NTLM audit policy, RDP NLA. Read-only registry checks; on non-Windows hosts yields a skip-state template. Each check includes remediation text.",
		Params:      []registry.Param{},
		Run:         runHardeningWindows,
	}
}

// windowsChecks daftar check — probe diisi per-platform (build tag).
var windowsChecks = []winCheck{
	{
		Name: "LSA RunAsPPL", Desired: "1",
		Remediation: "HKLM\\SYSTEM\\CurrentControlSet\\Control\\Lsa → RunAsPPL=1 (DWORD): melindungi kredensial LSASS",
	},
	{
		Name: "SMB signing required", Desired: "1",
		Remediation: "HKLM\\SYSTEM\\CurrentControlSet\\Services\\LanmanServer\\Parameters → RequireSecuritySignature=1",
	},
	{
		Name: "UAC enabled", Desired: "1",
		Remediation: "HKLM\\SOFTWARE\\Microsoft\\Windows\\CurrentVersion\\Policies\\System → EnableLUA=1",
	},
	{
		Name: "NTLMv2 only (LmCompatibilityLevel)", Desired: "5",
		Remediation: "HKLM\\SYSTEM\\CurrentControlSet\\Control\\Lsa → LmCompatibilityLevel=5 (NTLMv2 only, refuse LM)",
	},
	{
		Name: "RDP NLA required", Desired: "1",
		Remediation: "HKLM\\SYSTEM\\CurrentControlSet\\Control\\Terminal Server\\WinStations\\RDP-Tcp → UserAuthentication=1",
	},
	{
		Name: "WindowsUpdate service (wuauserv)", Desired: "running",
		Remediation: "sc config wuauserv start= auto; net start wuauserv — patching otomatis aktif",
	},
}

func runHardeningWindows(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	rows := make([]registry.Row, 0, len(windowsChecks))
	counts := map[string]int64{"pass": 0, "fail": 0, "warn": 0, "skip": 0}
	for _, c := range windowsChecks {
		if err := ctx.Err(); err != nil {
			return registry.Output{}, fmt.Errorf("dibatalkan")
		}
		state, detail := runWindowsCheck(c)
		counts[state]++
		rows = append(rows, registry.Row{Target: c.Name, State: state, Detail: detail})
	}
	ev.Progress(1, 1)
	for k, v := range counts {
		ev.Counter(k, v)
	}

	notes := []string{"read-only: checklist hanya membaca state lokal; remediasi di kolom detail"}
	if runtime.GOOS != "windows" {
		notes = append(notes, "host ini "+runtime.GOOS+" — semua check bernilai skip; jalankan di host Windows, atau pakai daftar ini sebagai template")
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "hardening_windows", Status: "ok",
			Counters: counts,
			Notes:    notes,
		},
		Artifacts: []registry.ArtifactRef{},
	}, nil
}

// runWindowsCheck dielegasikan ke implementasi per-platform
// (build tag windows / other) — file terpisah.
