package tools

// privesc_windows (ticket #77): parser MURNI dites di Linux dengan
// fixture output Windows — logika analisis tidak tertambat platform.

import (
	"context"
	"runtime"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

const fixtureServiceJSON = `[{"Name":"VulnSvc","PathName":"C:\\Program Files\\Unquoted App\\svc.exe","StartMode":"Auto"},
{"Name":"SafeSvc","PathName":"\"C:\\Program Files\\Safe\\svc.exe\" /flag","StartMode":"Auto"},
{"Name":"NoSpaceSvc","PathName":"C:\\Tools\\svc.exe","StartMode":"Auto"}]`

const fixtureSchtasks = `Folder: \
TaskName:                                  \Rebuild
Run As User:                               SYSTEM
Task To Run:                               C:\Scripts\rebuild.cmd

TaskName:                                  \Cleanup
Run As User:                               USERSVC
Task To Run:                               C:\Tools\cleanup.exe
`

// Format probe asli: blok "BINARY: <path>" + output icacls.
const fixtureIcaclsVuln = `BINARY: C:\Program Files\Vendor App\svc.exe
BUILTIN\Users:(I)(F)
NT AUTHORITY\SYSTEM:(I)(F)
`

const fixtureIcaclsSafe = `BINARY: C:\Windows\System32\svchost.exe
NT AUTHORITY\SYSTEM:(F)
BUILTIN\Administrators:(F)
`

func TestParseServicePathsJSON(t *testing.T) {
	services := parseServicePathsJSON(fixtureServiceJSON)
	if len(services) != 3 {
		t.Fatalf("services = %d, ingin 3", len(services))
	}
	// Urutan JSON dipertahankan: UnquotedSvc, SafeSvc, NoSpaceSvc.
	if len(services) >= 2 && services[1].Name != "SafeSvc" {
		t.Errorf("nama [1] = %q, ingin SafeSvc (urutan JSON)", services[1].Name)
	}
	// Objek tunggal juga diterima.
	one := parseServicePathsJSON(`{"Name":"Solo","PathName":"C:\\x.exe","StartMode":"Auto"}`)
	if len(one) != 1 || one[0].Name != "Solo" {
		t.Errorf("objek tunggal salah: %+v", one)
	}
	if parseServicePathsJSON("garbage") != nil {
		t.Error("output sampah harus nil")
	}
}

func TestIsUnquotedPathWithSpace(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{`C:\Program Files\Unquoted App\svc.exe`, true},
		{`"C:\Program Files\Safe\svc.exe" -arg`, false},
		{`C:\Tools\svc.exe -flag`, false}, // tanpa spasi di exe
		{`C:\Program Files\App\svc.exe -config "C:\my conf.ini"`, true},
	}
	for _, c := range cases {
		if got := isUnquotedPathWithSpace(c.path); got != c.want {
			t.Errorf("isUnquotedPathWithSpace(%q) = %v, ingin %v", c.path, got, c.want)
		}
	}
}

func TestRowsFromServicePaths(t *testing.T) {
	rows := rowsFromServicePaths(fixtureServiceJSON)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, ingin 1 (hanya unquoted)", len(rows))
	}
	if rows[0].State != "discovered" || rows[0].Technique != "T1574.009" {
		t.Errorf("row salah: %+v", rows[0])
	}
	if !strings.Contains(rows[0].Target, "Unquoted App") {
		t.Errorf("target salah: %s", rows[0].Target)
	}
	// SafeSvc (quoted) dan NoSpaceSvc (tanpa spasi) tidak boleh ikut.
}

func TestParseRegQueryAndAIE(t *testing.T) {
	fixture := `
HKEY_LOCAL_MACHINE\SOFTWARE\Policies\Microsoft\Windows\Installer
    AlwaysInstallElevated    REG_DWORD    0x1
`
	if v := parseRegQueryValue(fixture); v != "0x1" {
		t.Errorf("nilai = %q, ingin 0x1", v)
	}
	rows := rowsFromAlwaysInstallElevated("HKLM query:\n" + fixture)
	if len(rows) != 1 || rows[0].State != "discovered" || rows[0].Technique != "T1548.002" {
		t.Fatalf("rows AIE salah: %+v", rows)
	}
	if !strings.Contains(rows[0].Target, "HKLM") {
		t.Errorf("hive salah: %s", rows[0].Target)
	}
	// 0x0 → tidak ada row.
	rows = rowsFromAlwaysInstallElevated("HKLM query:\n    AlwaysInstallElevated    REG_DWORD    0x0\n")
	if len(rows) != 0 {
		t.Errorf("0x0 tidak boleh menghasilkan row: %+v", rows)
	}
}

func TestParseSchtasksListV(t *testing.T) {
	tasks := parseSchtasksListV(fixtureSchtasks)
	if len(tasks) != 1 {
		t.Fatalf("tasks = %d, ingin 1 (SYSTEM saja): %+v", len(tasks), tasks)
	}
	if tasks[0].TaskName != "\\Rebuild" || !strings.Contains(tasks[0].TaskToRun, "rebuild.cmd") {
		t.Errorf("task salah: %+v", tasks[0])
	}
	rows := rowsFromSchtasks(fixtureSchtasks)
	if len(rows) != 1 || rows[0].State != "discovered" || rows[0].Technique != "T1053.005" {
		t.Errorf("rows salah: %+v", rows)
	}
}

func TestIcaclsAnalyticalExploitable(t *testing.T) {
	// Users (F) → crossing terbukti SECARA ANALITIS → exploitable.
	rows := rowsFromIcacls(fixtureIcaclsVuln)
	if len(rows) != 1 || rows[0].State != "exploitable" || rows[0].Technique != "T1574.010" {
		t.Fatalf("rows icacls vuln salah: %+v", rows)
	}
	if !strings.Contains(rows[0].Evidence, "BUILTIN\\Users") {
		t.Errorf("evidence harus memuat grant: %s", rows[0].Evidence)
	}
	if !strings.Contains(rows[0].Target, "Vendor App") {
		t.Errorf("Target harus path binary yang rentan: %s", rows[0].Target)
	}
	// Administrator-only → tidak ada row (bukan crossing).
	if rows := rowsFromIcacls(fixtureIcaclsSafe); len(rows) != 0 {
		t.Errorf("icacls aman tidak boleh exploitable: %+v", rows)
	}
}

func TestPrivescWindowsSkipsOnNonWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("skipping non-Windows skip test on Windows host where live probe executes")
	}
	// Live run di host Linux test: semua check skip-state jujur (pola
	// hardening_windows) — dua tingkat tetap dipatuhi di Windows nyata.
	ev := &wrapCollector{}
	out, err := PrivescWindows().Run(context.Background(), registry.Input{
		TaskID: "t_pw", Workdir: t.TempDir(), Params: map[string]any{},
	}, ev)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["skipped"] != 4 {
		t.Fatalf("skipped = %d, ingin 4: %v", out.Summary.Counters["skipped"], out.Summary.Counters)
	}
	for _, r := range ev.rows {
		if r.State != "skip" {
			t.Errorf("state di non-Windows harus skip: %+v", r)
		}
	}
	joined := strings.Join(out.Summary.Notes, " ")
	if !strings.Contains(joined, "skip") {
		t.Errorf("Notes harus menjelaskan skip: %v", out.Summary.Notes)
	}
}

func FuzzPrivescWinParsers(f *testing.F) {
	// Checklist §6.4: output command Windows adalah teks tak terpercaya.
	f.Add(fixtureServiceJSON)
	f.Add(fixtureSchtasks)
	f.Add(fixtureIcaclsVuln)
	f.Add("TaskName:\nRun As User:\nTask To Run:")
	f.Fuzz(func(t *testing.T, output string) {
		_ = parseServicePathsJSON(output)
		_ = parseSchtasksListV(output)
		_ = rowsFromServicePaths(output)
		_ = rowsFromSchtasks(output)
		_ = rowsFromIcacls(output)
		_ = rowsFromAlwaysInstallElevated(output)
	})
}
