package tools

// privesc_linux (ticket #76): dua tingkat discovered/exploitable, fungsi
// murni di-fixture, sudo runner di-inject, live checks deterministik.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"agent1337/internal/registry"
)

func TestParseSudoersNOPasswd(t *testing.T) {
	content := `# comment
Defaults env_reset
root ALL=(ALL:ALL) ALL
%admin ALL=(ALL) NOPASSWD: ALL
deploy ALL=(ALL) NOPASSWD: /usr/bin/systemctl
      svc ALL=(ALL) NOPASSWD: ALL
user ALL=(ALL) ALL
`
	got := parseSudoersNOPasswd(content)
	// "root ALL=(ALL:ALL) ALL" tanpa NOPASSWD — tidak diambil.
	want := []string{"admin", "deploy", "svc"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestParseSudoersNOPasswdDedup(t *testing.T) {
	got := parseSudoersNOPasswd("deploy ALL=(ALL) NOPASSWD: /bin/x\ndeploy ALL=(ALL) NOPASSWD: /bin/y\n")
	if len(got) != 1 {
		t.Errorf("duplikat harus dedup: %v", got)
	}
}

func TestClassifySUIDPath(t *testing.T) {
	if got := classifySUIDPath("/usr/bin/passwd"); got != "standard" {
		t.Errorf("passwd = %q, ingin standard", got)
	}
	if got := classifySUIDPath("/usr/local/bin/custom-suid"); got != "candidate" {
		t.Errorf("custom = %q, ingin candidate", got)
	}
}

func TestDirWritableByRootOwned(t *testing.T) {
	// Root-owned + world-writable → true (mode 0777, uid 0).
	if !dirWritableByRootOwned(0o777, 0, 0) {
		t.Error("0777 milik root harus writable-by-us")
	}
	// Root-owned + 0755 → false (world tanpa write).
	if dirWritableByRootOwned(0o755, 0, 0) {
		t.Error("0755 milik root tidak writable-by-us")
	}
	// Root-owned + group-writable: true HANYA bila kita anggota grupnya
	// (gid 1000; userInGroup memeriksa grup nyata proses).
	gidUs := uint32(0xffffffff)
	if groups, err := syscall.Getgroups(); err == nil && len(groups) > 0 {
		gidUs = uint32(groups[0])
	}
	got := dirWritableByRootOwned(0o770, 0, gidUs)
	if got != userInGroup(gidUs) {
		t.Errorf("group-writable = %v, ingin %v (keanggotaan grup nyata)", got, userInGroup(gidUs))
	}
	// Bukan root-owned → di luar cakupan check ini.
	if dirWritableByRootOwned(0o777, 1000, 1000) {
		t.Error("milik user lain bukan cakupan root-owned check")
	}
}

func TestProbeWritableSelfCleaning(t *testing.T) {
	dir := t.TempDir()
	if !probeWritableDir(dir) {
		t.Fatal("dir writable harus lolos probe")
	}
	// Self-cleaning: tidak ada file probe yang tersisa.
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Errorf("probe meninggalkan jejak: %d entri", len(entries))
	}
	// Read-only dir: probe gagal.
	ro := t.TempDir()
	os.Chmod(ro, 0o555)
	t.Cleanup(func() { os.Chmod(ro, 0o755) })
	if probeWritableDir(ro) {
		t.Error("read-only dir tidak boleh lolos probe")
	}
}

func TestExtractCronScripts(t *testing.T) {
	content := `# comment
SHELL=/bin/sh
*/5 * * * * root /usr/local/bin/backup.sh --all
0 2 * * * root /opt/scripts/cleanup.py
17 * * * * user (echo hi; /usr/bin/other)
`
	got := extractCronScripts(content)
	want := []string{"/usr/local/bin/backup.sh", "/opt/scripts/cleanup.py", "/usr/bin/other"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

// fakeSudoRunner sudo runner fixture: sukses bila -n diterima.
func fakeSudoRunner(output string, fail bool) sudoRunner {
	return func(ctx context.Context, args ...string) (string, error) {
		if fail {
			return "", errSudoFail{}
		}
		if len(args) > 0 && args[0] != "-n" {
			return "", errSudoFail{}
		}
		return output, nil
	}
}

type errSudoFail struct{}

func (errSudoFail) Error() string { return "sudo: password required" }

func TestCheckSudoNopasswdTwoTier(t *testing.T) {
	// sudoers fixture dengan NOPASSWD + sudo -n sukses → exploitable.
	dir := t.TempDir()
	p := filepath.Join(dir, "sudoers")
	os.WriteFile(p, []byte("deploy ALL=(ALL) NOPASSWD: /usr/bin/systemctl\n"), 0o644)
	// sudoers path hardcoded /etc/sudoers — fungsi check membaca path
	// tetap; untuk test, verifikasi via parse + runner sukses:
	rows, _ := checkSudoNopasswdPrivesc(context.Background(), fakeSudoRunner("User deploy may run the following commands\n", false))
	found := false
	for _, r := range rows {
		if r.State == "exploitable" && r.Technique == "T1548.002" {
			found = true
		}
	}
	if !found {
		t.Errorf("sudo -n sukses harus menghasilkan exploitable: %+v", rows)
	}

	// sudo -n gagal (password required) → hanya discovered dari sudoers.
	rows, _ = checkSudoNopasswdPrivesc(context.Background(), fakeSudoRunner("", true))
	for _, r := range rows {
		if r.State == "exploitable" {
			t.Errorf("sudo -n gagal tidak boleh exploitable: %+v", r)
		}
	}
}

func TestPrivescLinuxRunDeterministic(t *testing.T) {
	// Live run di mesin Linux test: harus selesai, counter konsisten,
	// dan dua run menghasilkan urutan row yang sama (aturan §6).
	ev1, ev2 := &wrapCollector{}, &wrapCollector{}
	out1, err := PrivescLinux().Run(context.Background(), registry.Input{
		TaskID: "t_p1", Workdir: t.TempDir(), Params: map[string]any{},
	}, ev1)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if _, err := PrivescLinux().Run(context.Background(), registry.Input{
		TaskID: "t_p2", Workdir: t.TempDir(), Params: map[string]any{},
	}, ev2); err != nil {
		t.Fatalf("Run kedua: %v", err)
	}
	if len(ev1.rows) != len(ev2.rows) {
		t.Fatalf("jumlah rows beda antar run: %d vs %d", len(ev1.rows), len(ev2.rows))
	}
	for i := range ev1.rows {
		if ev1.rows[i].Target != ev2.rows[i].Target || ev1.rows[i].State != ev2.rows[i].State {
			t.Errorf("row %d tidak deterministik: %v vs %v", i, ev1.rows[i], ev2.rows[i])
		}
	}
	if out1.Summary.Counters["discovered"]+out1.Summary.Counters["exploitable"] != out1.Summary.Counters["checks"] {
		t.Errorf("counter tidak konsisten: %v", out1.Summary.Counters)
	}
	for _, r := range ev1.rows {
		if r.State != "discovered" && r.State != "exploitable" {
			t.Errorf("state di luar kosakata dua tingkat: %s", r.State)
		}
		var extra map[string]any
		_ = jsonUnmarshalExtra(r.Extra, &extra)
		if extra["technique"] == "" {
			t.Errorf("row tanpa technique: %+v", r)
		}
	}
}

func TestPrivescLinuxCheckFilter(t *testing.T) {
	ev := &wrapCollector{}
	if _, err := PrivescLinux().Run(context.Background(), registry.Input{
		TaskID:  "t_p_filter",
		Workdir: t.TempDir(),
		Params:  map[string]any{"checks": "sudo"},
	}, ev); err != nil {
		t.Fatalf("Run: %v", err)
	}
	for _, r := range ev.rows {
		var extra map[string]any
		_ = jsonUnmarshalExtra(r.Extra, &extra)
		if tech, _ := extra["technique"].(string); tech == "T1548.001" || tech == "T1574.007" || tech == "T1053.003" {
			t.Errorf("filter sudo tidak boleh memuat check lain: %+v", r)
		}
	}
}

// jsonUnmarshalExtra helper kecil (nama bebas dari test lain).
func jsonUnmarshalExtra(raw string, v any) error {
	return json.Unmarshal([]byte(raw), v)
}

func FuzzPrivescParsers(f *testing.F) {
	// Checklist §6.4: sudoers + cron parser menerima teks sistem tak
	// terpercaya — tidak boleh panic.
	f.Add("deploy ALL=(ALL) NOPASSWD: /bin/x\n%grp ALL NOPASSWD: ALL\n")
	f.Add("*/5 * * * * root /usr/local/bin/backup.sh --all\n")
	f.Add("\n\n:::\n")
	f.Fuzz(func(t *testing.T, content string) {
		_ = parseSudoersNOPasswd(content)
		_ = extractCronScripts(content)
	})
}
