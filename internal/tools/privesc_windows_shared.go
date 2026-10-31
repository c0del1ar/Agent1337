package tools

// privesc_windows (spec #75, ticket #77): enumerasi jalur eskalasi
// Windows dengan pola parser-fixture (pola hardening_windows): PROBE
// menjalankan command di host Windows (build tag), PARSER berupa fungsi
// MURNI yang dites di Linux dengan fixture output — logika analisis
// tidak pernah tertambat platform.
//
// Empat check, masing-masing menautkan teknik eskalasi yang
// diaktifkannya (kosakata dua tingkat — GLOSSARY):
//   - Unquoted service paths (T1574.009) — discovered.
//   - AlwaysInstallElevated (T1548.002) — discovered (config hadir;
//     crossing butuh operator menjalankan MSI).
//   - Scheduled task abuse (T1053.005) — discovered (task SYSTEM dengan
//     path binary).
//   - Service file permissions (T1574.010) — icacls yang memberi Users
//     hak tulis = crossing terbukti SECARA ANALITIS tanpa menyentuh
//     state → exploitable.
//
// Kelas offensive (ADR 0001); verifikasi berhenti di proof (ADR 0003);
// non-Windows = skip-state jujur (pola hardening_windows).

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"strings"

	"agent1337/internal/registry"
)

// winPrivescCheck satu check Windows: probe per-platform, parser murni
// bersama.
type winPrivescCheck struct {
	Name      string
	Technique string
	Probe     func() (string, error) // output command; error di non-Windows
	Parse     func(output string) []privescCheck
}

// PrivescWindows mengembalikan definisi tool `privesc_windows`.
func PrivescWindows() *registry.Tool {
	return &registry.Tool{
		Name:      "privesc_windows",
		Version:   "0.1.0",
		Category:  "analysis",
		Kind:      registry.KindScanner,
		RiskLevel: registry.RiskHigh,
		Offensive: true, // kelas offensive (ADR 0001)
		InputKind: registry.InputNone,
		// Dua tingkat rantai-able (GLOSSARY); skip-state di non-Windows.
		ChainStates: []string{"discovered", "exploitable"},
		MitreID:     "T1574",
		MitreName:   "Hijack Execution Flow",
		Description: "Enumerate local Windows privilege-escalation paths with two-tier evidence: unquoted service paths (T1574.009), AlwaysInstallElevated (T1548.002), scheduled tasks running as privileged accounts (T1053.005), and service binaries writable by unprivileged users (T1574.010 — an icacls write grant is an ANALYTICAL proof: crossing confirmed without touching state). Probes run on the local Windows machine; on non-Windows hosts every check yields an honest skip-state. Verification stops at proof (ADR 0003). Complements hardening_windows (compliance).",
		Params:      []registry.Param{},
		Run:         runPrivescWindows,
	}
}

// winPrivescChecks daftar check — probe diisi per-platform (build tag),
// parser murni bersama (dites di Linux dengan fixture).
var winPrivescChecks = []winPrivescCheck{
	{
		Name: "Unquoted service paths", Technique: "T1574.009",
		Probe: probeServicePaths,
		Parse: rowsFromServicePaths,
	},
	{
		Name: "AlwaysInstallElevated", Technique: "T1548.002",
		Probe: probeAlwaysInstallElevated,
		Parse: rowsFromAlwaysInstallElevated,
	},
	{
		Name: "Scheduled task abuse", Technique: "T1053.005",
		Probe: probeSchtasksList,
		Parse: rowsFromSchtasks,
	},
	{
		Name: "Service file permissions", Technique: "T1574.010",
		Probe: probeServicePerms,
		Parse: rowsFromIcacls,
	},
}

func runPrivescWindows(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	var rows []privescCheck
	skipped := 0
	for _, c := range winPrivescChecks {
		if ctx.Err() != nil {
			return registry.Output{}, fmt.Errorf("dibatalkan")
		}
		out, err := c.Probe()
		if err != nil {
			// Non-Windows / command tidak tersedia: skip-state jujur
			// (pola hardening_windows), bukan hasil palsu.
			skipped++
			rows = append(rows, privescCheck{
				Target: c.Name, State: "skip",
				Detail:    "butuh host Windows — " + err.Error(),
				Technique: c.Technique,
			})
			continue
		}
		rows = append(rows, c.Parse(out)...)
	}
	// Deterministik (aturan §6).
	sortPrivescRows(rows)

	discovered, exploitable := 0, 0
	for _, r := range rows {
		ev.Row(registry.Row{
			Target: r.Target, State: r.State, Detail: sanitizeDetail(r.Detail),
			Extra: extraJSON(map[string]any{"technique": r.Technique, "evidence": r.Evidence}),
		})
		switch r.State {
		case "exploitable":
			exploitable++
		case "discovered":
			discovered++
		}
	}
	ev.Counter("checks", int64(len(rows)))
	ev.Counter("discovered", int64(discovered))
	ev.Counter("exploitable", int64(exploitable))
	ev.Counter("skipped", int64(skipped))

	notes := []string{
		fmt.Sprintf("privesc Windows: %d temuan — %d discovered, %d exploitable, %d skip", len(rows), discovered, exploitable, skipped),
		"verifikasi berhenti di proof (ADR 0003): icacls write-grant = proof analitis, tanpa menyentuh state",
	}
	if runtime.GOOS != "windows" {
		notes = append(notes, "host ini "+runtime.GOOS+" — live checks skip; parser-nya dites via fixture di Linux")
	}
	return registry.Output{Summary: registry.SummarySpec{
		Tool:   "privesc_windows",
		Status: "ok",
		Counters: map[string]int64{
			"checks": int64(len(rows)), "discovered": int64(discovered),
			"exploitable": int64(exploitable), "skipped": int64(skipped),
		},
		Notes: notes,
	}}, nil
}

// ---- parser murni (dites di Linux dengan fixture) --------------------

// winServicePath satu service dari output PowerShell CIM JSON.
type winServicePath struct {
	Name      string
	PathName  string
	StartMode string
}

// parseServicePathsJSON output `Get-CimInstance ... | ConvertTo-Json` →
// daftar service (JSON array ATAU objek tunggal).
func parseServicePathsJSON(output string) []winServicePath {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return nil
	}
	var services []winServicePath
	if strings.HasPrefix(trimmed, "[") {
		_ = json.Unmarshal([]byte(trimmed), &services)
		return services
	}
	var one winServicePath
	if err := json.Unmarshal([]byte(trimmed), &one); err == nil && one.Name != "" {
		return []winServicePath{one}
	}
	return nil
}

// isUnquotedPathWithSpace fungsi MURNI: path berisi spasi dan tidak
// dibungkus kutip — bentuk klasik T1574.009.
func isUnquotedPathWithSpace(path string) bool {
	path = strings.TrimSpace(path)
	if strings.HasPrefix(path, "\"") {
		return false
	}
	// Hanya bagian sebelum argumen (spasi setelah .exe tetap dihitung
	// bila exe-nya sendiri belum tertutup kutip).
	exe := path
	if i := strings.Index(strings.ToLower(exe), ".exe"); i >= 0 {
		exe = exe[:i+4]
	}
	return strings.Contains(exe, " ")
}

// rowsFromServicePaths parser: service dengan path unquoted+space →
// discovered.
func rowsFromServicePaths(output string) []privescCheck {
	var out []privescCheck
	for _, svc := range parseServicePathsJSON(output) {
		if svc.PathName == "" {
			continue
		}
		if !isUnquotedPathWithSpace(svc.PathName) {
			continue
		}
		out = append(out, privescCheck{
			Target: svc.PathName, State: "discovered",
			Detail:    fmt.Sprintf("service %q dengan BINARY_PATH_NAME unquoted berisi spasi — service restart mengeksekusi path yang dibajak", svc.Name),
			Technique: "T1574.009",
		})
	}
	return out
}

// parseRegQueryValue output `reg query ... /v AlwaysInstallElevated` →
// nilai (0x1 dsb.), kosong bila tidak ada.
func parseRegQueryValue(output string) string {
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "REG_DWORD") {
			fields := strings.Fields(line)
			if len(fields) >= 3 {
				return fields[len(fields)-1]
			}
		}
	}
	return ""
}

// rowsFromAlwaysInstallElevated parser: blok "HKCU query:"/"HKLM query:"
// dari probe — hive diambil dari MARKER blok, bukan dari baris nilai
// (baris REG_DWORD tidak pernah menyebut hive; dulu semua dilabel HKLM).
func rowsFromAlwaysInstallElevated(output string) []privescCheck {
	var out []privescCheck
	hive := ""
	for _, line := range strings.Split(output, "\n") {
		switch {
		case strings.HasPrefix(line, "HKCU query:"):
			hive = "HKCU"
		case strings.HasPrefix(line, "HKLM query:"):
			hive = "HKLM"
		}
		if v := parseRegQueryValue(line); v == "0x1" && hive != "" {
			out = append(out, privescCheck{
				Target: "AlwaysInstallElevated (" + hive + ")", State: "discovered",
				Detail:    "AlwaysInstallElevated=1 — MSI apa pun terinstall elevated; crossing butuh operator menjalankan MSI di host",
				Technique: "T1548.002",
			})
		}
	}
	return out
}

// winScheduledTask satu task dari output schtasks /query /fo LIST /v.
type winScheduledTask struct {
	TaskName  string
	RunAs     string
	TaskToRun string
}

// parseSchtasksListV fungsi MURNI: blok LIST /v → task dengan Run As
// User privileged.
func parseSchtasksListV(output string) []winScheduledTask {
	var out []winScheduledTask
	var cur *winScheduledTask
	flush := func() {
		if cur != nil && cur.TaskName != "" && cur.TaskToRun != "" && isPrivilegedRunAs(cur.RunAs) {
			out = append(out, *cur)
		}
		cur = nil
	}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimRight(line, "\r")
		switch {
		case strings.HasPrefix(line, "TaskName:"):
			flush()
			cur = &winScheduledTask{TaskName: strings.TrimSpace(strings.TrimPrefix(line, "TaskName:"))}
		case cur != nil && strings.HasPrefix(line, "Run As User:"):
			cur.RunAs = strings.TrimSpace(strings.TrimPrefix(line, "Run As User:"))
		case cur != nil && strings.HasPrefix(line, "Task To Run:"):
			cur.TaskToRun = strings.TrimSpace(strings.TrimPrefix(line, "Task To Run:"))
		}
	}
	flush()
	return out
}

// isPrivilegedRunAs akun yang eskalasinya relevan (SYSTEM/ADMIN).
func isPrivilegedRunAs(runAs string) bool {
	la := strings.ToLower(runAs)
	return strings.Contains(la, "system") || strings.Contains(la, "administrator") || strings.Contains(la, "admins")
}

// rowsFromSchtasks parser: task SYSTEM/admin dengan command path —
// discovered (modifikasi task butuh state change, di luar proof).
func rowsFromSchtasks(output string) []privescCheck {
	var out []privescCheck
	for _, t := range parseSchtasksListV(output) {
		out = append(out, privescCheck{
			Target: t.TaskToRun, State: "discovered",
			Detail:    fmt.Sprintf("scheduled task %q berjalan sebagai %s — binary yang bisa ditulis = eksekusi berikutnya elevated", t.TaskName, t.RunAs),
			Technique: "T1053.005",
		})
	}
	return out
}

// icaclsGrantsUsersWrite fungsi MURNI: output icacls memberi grup
// unprivileged (Users/Everyone/Authenticated Users) hak tulis (W) atau
// full (F) — crossing terbukti SECARA ANALITIS tanpa menyentuh state.
func icaclsGrantsUsersWrite(output string) (bool, string) {
	for _, line := range strings.Split(output, "\n") {
		la := strings.ToLower(line)
		unprivileged := strings.Contains(la, "builtin\\users") ||
			strings.Contains(la, "\\everyone") ||
			strings.Contains(la, "authenticated users")
		if !unprivileged {
			continue
		}
		if strings.Contains(la, "(w)") || strings.Contains(la, "(f)") || strings.Contains(la, "(m)") ||
			strings.Contains(la, "(wdac)") || strings.Contains(la, "(ad)") {
			return true, strings.TrimSpace(line)
		}
	}
	return false, ""
}

// rowsFromIcacls parser: probe menggabungkan blok "BINARY: <path>" +
// output icacls per binary — SATU baris per binary yang rentan, Target =
// path binary (dulu seluruh blob jadi satu Target tanpa nama binary).
func rowsFromIcacls(output string) []privescCheck {
	var out []privescCheck
	var current string
	icaclsLines := map[string][]string{}
	flush := func(bin string, block string) {
		if bin == "" {
			return
		}
		if ok, evidence := icaclsGrantsUsersWrite(block); ok {
			out = append(out, privescCheck{
				Target: sanitizeDetail(bin), State: "exploitable",
				Detail:    "binary service writable oleh grup unprivileged (icacls) — modifikasi binary = eksekusi berikutnya elevated (proof analitis)",
				Technique: "T1574.010",
				Evidence:  sanitizeDetail(evidence),
			})
		}
	}
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(line, "BINARY: ") {
			flush(current, "")
			current = strings.TrimSpace(strings.TrimPrefix(line, "BINARY: "))
			continue
		}
		if current != "" {
			// Baris ACL milik binary saat ini — kumpulkan lewat blok.
			icaclsLines[current] = append(icaclsLines[current], line)
		}
	}
	for bin, lines := range icaclsLines {
		flush(bin, strings.Join(lines, "\n"))
	}
	icaclsLines = map[string][]string{}
	return out
}
