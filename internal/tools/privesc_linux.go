package tools

// privesc_linux (spec #75, ticket #76): enumerasi jalur eskalasi lokal
// Linux dengan kosakata DUA TINGKAT (GLOSSARY) — `discovered` (jalur
// plausible, mode-bit/keberadaan) dan `exploitable` (crossing terbukti
// dengan probe AMAN yang membersihkan dirinya: sudo -n, write-probe
// yang menghapus file ujinya). ADR 0003: verifikasi = proof-of-crossing
// saja — tidak ada persistence, tidak ada modifikasi state di luar
// probe. SUID/capabilities TIDAK pernah diverifikasi dengan eksekusi —
// menjalankan binary asing bukan proof yang aman.
//
// Beda dengan hardening_linux (compliance checklist pass/fail/warn):
// tool ini menjawab "apa yang akan dirantai penyerang" — setiap baris
// menyebut tekniknya (ATT&CK). Overlap (sudo NOPASSWD) dirujuk, bukan
// diduplikasi: hardening melaporkan konfigurasi, privesc membuktikan
// jalur.
//
// Batas: TANPA full-FS walk — scan terbatas ke direktori binary
// standar + cron/systemd + sudoers, dengan cap entri. Native Go: SUID
// dibaca dari mode bit, capabilities dari xattr security.capability.

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"agent1337/internal/registry"
)

// privescLimits batas enumerasi — tanpa full-FS walk.
const (
	privescEntriesMax  = 5000
	privescSudoTimeout = 10 * time.Second
)

// standardSUID binary SUID "dikenal baik" dari distro — di luar daftar
// ini = kandidat menarik.
var standardSUID = map[string]bool{
	"/usr/bin/passwd": true, "/usr/bin/sudo": true, "/usr/bin/su": true,
	"/usr/bin/chsh": true, "/usr/bin/chfn": true, "/usr/bin/newgrp": true,
	"/usr/bin/gpasswd": true, "/usr/bin/mount": true, "/usr/bin/umount": true,
	"/usr/bin/pkexec": true, "/usr/bin/crontab": true, "/usr/bin/fusermount": true,
	"/usr/bin/fusermount3": true, "/usr/bin/staprun": true,
	"/bin/mount": true, "/bin/umount": true, "/bin/su": true, "/bin/passwd": true,
	"/usr/lib/openssh/ssh-keysign": true, "/usr/lib/dbus-1.0/dbus-daemon-launch-helper": true,
}

// standardSUIDDirs direktori binary standar — SUID di luar ini lebih
// menarik (installer tertinggal, tool custom).
var standardSUIDDirs = []string{
	"/usr/bin", "/usr/sbin", "/bin", "/sbin", "/usr/local/bin", "/usr/local/sbin",
}

// privescCheck satu baris hasil: siap di-sort deterministik.
type privescCheck struct {
	Target    string
	State     string // discovered | exploitable
	Detail    string
	Technique string
	Evidence  string
}

// sudoRunner di-inject agar `sudo -n` bisa di-fixture di test; produksi
// memakai realSudoRunner.
type sudoRunner func(ctx context.Context, args ...string) (string, error)

// parseSudoersNOPasswd fungsi MURNI: ekstrak user/alias dengan
// NOPASSWD dari isi sudoers — komentar dan baris kosong dilewati.
func parseSudoersNOPasswd(content string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !strings.Contains(line, "NOPASSWD") {
			continue
		}
		// Bentuk: user host=(runas) NOPASSWD: cmds — ambil token pertama.
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		who := strings.TrimPrefix(fields[0], "%")
		if who == "" || seen[who] {
			continue
		}
		seen[who] = true
		out = append(out, who)
	}
	return out
}

// classifySUIDPath kandidat vs dikenal-baik: path di luar daftar standar
// distro = discovered.
func classifySUIDPath(path string) string {
	if standardSUID[path] {
		return "standard"
	}
	return "candidate"
}

// probeWritableDir bukti lintas untuk DIREKTORI: buat+hapus file probe
// — gagal hapus = gagal klaim (tidak meninggalkan jejak sambil mengaku
// membersihkan dirinya sendiri).
func probeWritableDir(dir string) bool {
	probe, err := os.CreateTemp(dir, "a137-probe-*")
	if err != nil {
		return false
	}
	name := probe.Name()
	probe.Close()
	if err := os.Remove(name); err != nil {
		_ = os.Remove(name)
		return false
	}
	return true
}

// probeWritableFile bukti lintas untuk FILE: open O_WRONLY tanpa menulis
// — membuktikan hak tulis TANPA mengubah isi (self-cleaning trivial).
func probeWritableFile(path string) bool {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return false
	}
	return f.Close() == nil
}

// uidNotOwned sentinel: stat gagal / bukan Linux — "bukan milik root".
const uidNotOwned = 0xffffffff

// dirWritableByRootOwned keputusan MURNI: milik root DAN writable oleh
// kita — world-write, atau group-write saat kita anggota grupnya.
func dirWritableByRootOwned(mode os.FileMode, uid uint32, gid uint32) bool {
	if uid != 0 {
		return false
	}
	if mode&0002 != 0 {
		return true
	}
	return mode&0010 != 0 && userInGroup(gid)
}

// PrivescLinux mengembalikan definisi tool `privesc_linux`.
func PrivescLinux() *registry.Tool {
	return &registry.Tool{
		Name:      "privesc_linux",
		Version:   "0.1.0",
		Category:  "analysis",
		Kind:      registry.KindScanner,
		RiskLevel: registry.RiskHigh,
		Offensive: true, // kelas offensive (ADR 0001)
		InputKind: registry.InputNone,
		// Dua tingkat rantai-able: discovered → exploitable (GLOSSARY).
		ChainStates: []string{"discovered", "exploitable"},
		MitreID:     "T1548",
		MitreName:   "Abuse Elevation Control Mechanism",
		Description: "Enumerate local Linux privilege-escalation paths with two-tier evidence: SUID/SGID inventory (distro-standard vs candidates), writable root-owned PATH directories, writable cron/systemd-timer scripts, file capabilities, and sudo NOPASSWD. Rows are 'discovered' (plausible path, mode-bit/presence) or 'exploitable' (crossing PROVEN by a safe self-cleaning probe — sudo -n, write-probe). No full-filesystem walk; SUID/capabilities are never executed to verify. Verification stops at proof (ADR 0003). Complements hardening_linux (compliance) — overlap referenced, not duplicated.",
		Params: []registry.Param{
			{Name: "checks", Type: registry.ParamString,
				Description: "Optional comma-separated filter: suid | writables | capabilities | sudo (default: all)"},
			{Name: "timeout_ms", Type: registry.ParamInt, Min: i64(5000), Max: i64(300000), Default: int64(60000),
				Description: "Kill the whole run after this many milliseconds"},
		},
		Run: runPrivescLinux,
	}
}

func runPrivescLinux(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	timeoutMS := int64(60000)
	if t, ok := in.Params["timeout_ms"].(int64); ok {
		timeoutMS = t
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMS)*time.Millisecond)
	defer cancel()

	filter := map[string]bool{}
	if f := strParam(in.Params, "checks", ""); f != "" {
		for _, c := range strings.Split(f, ",") {
			if c = strings.TrimSpace(c); c != "" {
				filter[c] = true
			}
		}
	}
	want := func(name string) bool { return len(filter) == 0 || filter[name] }

	var rows []privescCheck
	degradations := []string{}
	if want("sudo") {
		sudoRows, sudoDegrade := checkSudoNopasswdPrivesc(runCtx, realSudoRunner)
		rows = append(rows, sudoRows...)
		degradations = append(degradations, sudoDegrade...)
	}
	if want("suid") {
		var err error
		rows, err = checkSUIDPrivesc(runCtx, rows)
		if err != nil {
			return registry.Output{}, err
		}
	}
	if want("writables") {
		rows = append(rows, checkWritablePathPrivesc()...)
		rows = append(rows, checkWritableCronPrivesc()...)
	}
	if want("capabilities") {
		var err error
		rows, err = checkCapabilitiesPrivesc(runCtx, rows)
		if err != nil {
			return registry.Output{}, err
		}
	}
	// Deterministik (aturan §6): urut target+state+detail.
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Target != rows[j].Target {
			return rows[i].Target < rows[j].Target
		}
		if rows[i].State != rows[j].State {
			return rows[i].State < rows[j].State
		}
		return rows[i].Detail < rows[j].Detail
	})

	discovered, exploitable := 0, 0
	for _, r := range rows {
		ev.Row(registry.Row{
			Target: r.Target, State: r.State, Detail: sanitizeDetail(r.Detail),
			Extra: extraJSON(map[string]any{"technique": r.Technique, "evidence": r.Evidence}),
		})
		if r.State == "exploitable" {
			exploitable++
		} else {
			discovered++
		}
	}
	ev.Counter("checks", int64(len(rows)))
	ev.Counter("discovered", int64(discovered))
	ev.Counter("exploitable", int64(exploitable))

	notes := []string{
		fmt.Sprintf("privesc Linux: %d temuan — %d discovered, %d exploitable (proof-of-crossing saja, ADR 0003)", len(rows), discovered, exploitable),
		"SUID/capabilities tidak pernah dieksekusi untuk verifikasi; write-probe membersihkan dirinya sendiri",
	}
	notes = append(notes, degradations...)
	return registry.Output{Summary: registry.SummarySpec{
		Tool:   "privesc_linux",
		Status: "ok",
		Counters: map[string]int64{
			"checks": int64(len(rows)), "discovered": int64(discovered), "exploitable": int64(exploitable),
		},
		Notes: notes,
	}}, nil
}

// realSudoRunner jalankan `sudo -n -l` non-interaktif — baca saja.
// Terikat ctx run (timeout manifest membekukan sudo hang juga).
func realSudoRunner(ctx context.Context, args ...string) (string, error) {
	runCtx, cancel := context.WithTimeout(ctx, privescSudoTimeout)
	defer cancel()
	return runCommandOutput(runCtx, "sudo", args...)
}

// checkSudoNopasswdPrivesc: sudoers dianalisis (discovered), lalu
// `sudo -n -l` membuktikan non-interaktif (exploitable) bila lolos.
func checkSudoNopasswdPrivesc(ctx context.Context, run sudoRunner) ([]privescCheck, []string) {
	var out []privescCheck
	var degradations []string
	paths := append([]string{"/etc/sudoers"}, sudoersDropins()...)
	for _, p := range paths {
		if _, statErr := os.Stat(p); statErr == nil {
			if _, readErr := os.ReadFile(p); readErr != nil {
				// Ada tapi tak terbaca (0440 root): degradation jujur.
				degradations = append(degradations, "sudoers "+p+" tidak terbaca — NOPASSWD tidak dianalisis")
			}
		}
		raw, readErr := os.ReadFile(p)
		if readErr != nil {
			continue
		}
		for _, who := range parseSudoersNOPasswd(string(raw)) {
			out = append(out, privescCheck{
				Target: p, State: "discovered",
				Detail:    fmt.Sprintf("NOPASSWD untuk %q — jalur eskalasi plausible (cek hardening_linux untuk compliance)", who),
				Technique: "T1548.002",
			})
		}
	}
	// Verifikasi aman: sudo -n -l sukses tanpa password = crossing
	// terbukti (baca daftar privilege saja — bukan eksekusi bebas).
	// Evidence: 3 baris pertama daftar privilege (bukan header saja).
	if listing, err := run(ctx, "-n", "-l"); err == nil && strings.TrimSpace(listing) != "" {
		lines := strings.Split(strings.TrimSpace(listing), "\n")
		if len(lines) > 3 {
			lines = lines[:3]
		}
		out = append(out, privescCheck{
			Target: "/usr/bin/sudo", State: "exploitable",
			Detail:    "sudo -n -l sukses tanpa password — non-interactive escalation terbukti",
			Technique: "T1548.002",
			Evidence:  sanitizeDetail(strings.Join(lines, " | ")),
		})
	}
	return out, degradations
}

// sudoersDropins daftar dropin sudoers (terurut deterministik).
func sudoersDropins() []string {
	matches, _ := filepath.Glob("/etc/sudoers.d/*")
	sort.Strings(matches)
	return matches
}

// checkSUIDPrivesc inventaris SUID/SGID di direktori binary standar —
// cap entri, tanpa full-FS walk. Semua baris `discovered`: menjalankan
// binary asing bukan proof yang aman (ADR 0003).
func checkSUIDPrivesc(ctx context.Context, rows []privescCheck) ([]privescCheck, error) {
	n := 0
	for _, dir := range standardSUIDDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if n >= privescEntriesMax {
				return rows, nil
			}
			if ctx.Err() != nil {
				return rows, ctx.Err()
			}
			info, err := e.Info()
			if err != nil || e.IsDir() {
				continue
			}
			mode := info.Mode()
			if mode&os.ModeSetuid == 0 && mode&os.ModeSetgid == 0 {
				continue
			}
			n++
			p := filepath.Join(dir, e.Name())
			if class := classifySUIDPath(p); class == "candidate" {
				tag := "SUID"
				if mode&os.ModeSetgid != 0 && mode&os.ModeSetuid == 0 {
					tag = "SGID"
				}
				rows = append(rows, privescCheck{
					Target: p, State: "discovered",
					Detail:    fmt.Sprintf("%s di luar set standar distro — kandidat eskalasi (verifikasi eksekusi tidak dilakukan: bukan proof aman)", tag),
					Technique: "T1548.001",
				})
			}
		}
	}
	return rows, nil
}

// checkWritablePathPrivesc direktori di $PATH milik root dan world/
// group-writable: discovered (mode-bit); probe tulis (self-cleaning)
// menaikkan ke exploitable.
func checkWritablePathPrivesc() []privescCheck {
	var out []privescCheck
	seen := map[string]bool{}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		st, err := os.Stat(dir)
		if err != nil || !st.IsDir() {
			continue
		}
		stSys := st.Sys()
		gid := uint32(0xffffffff)
		if t, ok := stSys.(interface{ Gid() uint32 }); ok {
			gid = t.Gid()
		}
		if !dirWritableByRootOwned(st.Mode().Perm(), fileUID(dir), gid) {
			continue
		}
		state := "discovered"
		ev := ""
		if probeWritableDir(dir) {
			state = "exploitable"
			ev = "write-probe create+delete sukses (membersihkan dirinya)"
		}
		out = append(out, privescCheck{
			Target: dir, State: state,
			Detail:    "direktori PATH milik root, writable oleh user saat ini — hijaukan jalur eskalasi via penempatan binary",
			Technique: "T1574.007",
			Evidence:  ev,
		})
	}
	return out
}

// checkWritableCronPrivesc skrip yang direferensikan cron DAN
// systemd-timer/service (unit Exec*) dan writable: discovered dari
// mode-bit + parse; probe file (open O_WRONLY tanpa menulis) menaikkan
// ke exploitable.
func checkWritableCronPrivesc() []privescCheck {
	var out []privescCheck
	sources := []struct {
		path    string
		hasUser bool
	}{
		{"/etc/crontab", true}, // /etc/crontab punya kolom user
	}
	for _, p := range cronDropins() {
		sources = append(sources, struct {
			path    string
			hasUser bool
		}{p, true})
	}
	for _, p := range systemdUnitFiles() {
		sources = append(sources, struct {
			path    string
			hasUser bool
		}{p, false})
	}
	for _, src := range sources {
		raw, err := os.ReadFile(src.path)
		if err != nil {
			continue
		}
		var scripts []string
		if src.hasUser {
			scripts = extractCronScripts(string(raw))
		} else {
			scripts = extractSystemdUnitScripts(string(raw))
		}
		for _, script := range scripts {
			st, err := os.Stat(script)
			if err != nil || !st.Mode().IsRegular() {
				continue
			}
			if !dirWritableByRootOwned(st.Mode().Perm(), fileUID(script), fileGID(script)) {
				continue
			}
			state := "discovered"
			evTxt := ""
			if probeWritableFile(script) {
				state = "exploitable"
				evTxt = "open-for-write probe sukses tanpa mengubah isi (self-cleaning trivial)"
			}
			out = append(out, privescCheck{
				Target: script, State: state,
				Detail:    fmt.Sprintf("skrip cron/systemd writable (dirujuk %s) — modifikasi = eksekusi root berikutnya", src.path),
				Technique: "T1053.003",
				Evidence:  evTxt,
			})
		}
	}
	return out
}

// systemdUnitFiles unit service/timer standar (terurut deterministik).
func systemdUnitFiles() []string {
	matches, _ := filepath.Glob("/etc/systemd/system/*.service")
	timers, _ := filepath.Glob("/etc/systemd/system/*.timer")
	matches = append(matches, timers...)
	sort.Strings(matches)
	return matches
}

// extractSystemdUnitScripts fungsi MURNI: path dari Exec*= di unit
// systemd (ExecStart, ExecStartPre/Post, ExecOnFailure...).
func extractSystemdUnitScripts(content string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "Exec") || !strings.Contains(trimmed, "=") {
			continue
		}
		val := strings.TrimSpace(strings.SplitN(trimmed, "=", 2)[1])
		fields := strings.Fields(val)
		for _, tok := range fields {
			tok = strings.TrimPrefix(tok, "+") // prefix "+/path" = privileged
			if !strings.HasPrefix(tok, "/") || seen[tok] {
				continue
			}
			if strings.Contains(tok, "%") || strings.Contains(tok, "$") {
				continue // specifier/env — bukan path stat-able
			}
			seen[tok] = true
			out = append(out, tok)
			break
		}
	}
	return out
}

// cronDropins dropin cron standar (terurut deterministik).
func cronDropins() []string {
	matches, _ := filepath.Glob("/etc/cron.d/*")
	sort.Strings(matches)
	return matches
}

// extractCronScripts fungsi MURNI: ambil path skrip dari baris cron
// (kolom ke-7+ untuk cron.d, bukan baris env/komentar).
func extractCronScripts(content string) []string {
	var out []string
	seen := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(content))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		// /etc/crontab dan /etc/cron.d SAMA: 5 kolom waktu + user +
		// command (min 7). User crontab (crontab -l) tidak discan di sini.
		if len(fields) < 7 {
			continue
		}
		cmd := strings.Join(fields[6:], " ")
		// Token pertama command yang menyerupai path file.
		for _, tok := range strings.FieldsFunc(cmd, func(r rune) bool {
			return r == ' ' || r == '|' || r == ';' || r == '&' || r == '>' || r == '(' || r == ')'
		}) {
			if !strings.HasPrefix(tok, "/") || seen[tok] {
				continue
			}
			if ext := filepath.Ext(tok); ext != "" && ext != ".sh" && ext != ".py" && ext != ".pl" {
				continue
			}
			seen[tok] = true
			out = append(out, tok)
			break
		}
	}
	return out
}

// checkCapabilitiesPrivesc xattr security.capability di direktori binary
// standar — discovered saja (mengeksekusi capability bukan proof aman).
func checkCapabilitiesPrivesc(ctx context.Context, rows []privescCheck) ([]privescCheck, error) {
	n := 0
	for _, dir := range standardSUIDDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if n >= privescEntriesMax {
				return rows, nil
			}
			if ctx.Err() != nil {
				return rows, ctx.Err()
			}
			p := filepath.Join(dir, e.Name())
			if hasCapabilityXattr(p) {
				n++
				rows = append(rows, privescCheck{
					Target: p, State: "discovered",
					Detail:    "file capability terpasang (security.capability) — kandidat eskalasi via capability abuse",
					Technique: "T1548.001",
				})
			}
		}
	}
	return rows, nil
}
