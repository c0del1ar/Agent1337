package tools

// hardening_linux — checklist hardening kompak untuk host Linux LOKAL
// (M-D, PLAN/10 §2.3). Tool berjalan di mesin user; audit membaca state
// mesin ITU (permission file, sysctl, sshd) — bukan scan jaringan.
//
// READ-ONLY: tidak ada remediasi otomatis, tidak ada perubahan sistem.
// Row State: pass | fail | warn | skip — kontrak yang sama dengan section
// checklist hardening di laporan (M-A).

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"agent1337/internal/registry"
)

// HardeningLinux membuat tool `hardening_linux`.
func HardeningLinux() *registry.Tool {
	return &registry.Tool{
		Name:        "hardening_linux",
		Version:     "1.0.0",
		Category:    "hardening",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNone,
		Description: "Run a compact hardening checklist against the LOCAL Linux machine: file permissions (/etc/passwd, /etc/shadow), sysctl values, SSH daemon config, and firewall/auditd presence. Read-only; each check yields pass/fail/warn with remediation text. Requires Linux.",
		Params:      []registry.Param{},
		Run:         runHardeningLinux,
	}
}

type hardeningCheck struct {
	Name string
	Run  func() (state string, detail string)
}

// hardeningCounterOrder urutan tetap emisi counter. `counts` map, jadi
// `for k := range counts` mengacak urutan baris counter tiap run.
var hardeningCounterOrder = []string{"pass", "fail", "warn", "skip"}

func hardeningCounts() map[string]int64 {
	return map[string]int64{"pass": 0, "fail": 0, "warn": 0, "skip": 0}
}

func runHardeningLinux(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	if runtime.GOOS != "linux" {
		return registry.Output{}, fmt.Errorf("hardening_linux mengaudit mesin Linux lokal — host ini %s (pakai config_audit untuk file konfigurasi)", runtime.GOOS)
	}
	ev.Log("info", "hardening checklist: host Linux lokal (read-only)")

	checks := []hardeningCheck{
		{"passwd_permissions", checkFilePerm("/etc/passwd", 0o644, "root")},
		{"shadow_permissions", checkFilePerm("/etc/shadow", 0o640, "root")},
		{"sshd_permit_root_login", checkSSHDPermitRoot},
		{"sshd_password_auth", checkSSHDPasswordAuth},
		{"sysctl_dmesg_restrict", checkSysctl("kernel.dmesg_restrict", "1")},
		{"sysctl_kptr_restrict", checkSysctl("kernel.kptr_restrict", "2")},
		{"sysctl_accept_redirects", checkSysctl("net.ipv4.conf.all.accept_redirects", "0")},
		{"firewall_present", checkAnyPath([]string{"/usr/sbin/ufw", "/usr/sbin/firewalld", "/usr/sbin/iptables", "/usr/bin/nft"}, "firewall binary")},
		{"auditd_present", checkAnyPath([]string{"/usr/sbin/auditd", "/sbin/auditd"}, "auditd")},
		{"sudo_nopasswd", checkSudoNOPasswd},
	}

	counts := hardeningCounts()
	for _, c := range checks {
		if err := ctx.Err(); err != nil {
			return registry.Output{}, fmt.Errorf("dibatalkan")
		}
		state, detail := c.Run()
		counts[state]++
		ev.Row(registry.Row{Target: c.Name, State: state, Detail: detail})
	}
	ev.Progress(1, 1)
	for _, k := range hardeningCounterOrder {
		if v, ok := counts[k]; ok {
			ev.Counter(k, v)
		}
	}

	notes := []string{
		"read-only: checklist hanya MEMBACA state lokal; remediasi ada di kolom detail, dijalankan manual oleh user",
		fmt.Sprintf("hasil: %d pass, %d fail, %d warn, %d skip", counts["pass"], counts["fail"], counts["warn"], counts["skip"]),
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "hardening_linux", Status: "ok",
			Counters: counts,
			Notes:    notes,
		},
		Artifacts: []registry.ArtifactRef{}, // temuan = rows → masuk checklist report M-A
	}, nil
}

// --- checks ---

func checkFilePerm(path string, want os.FileMode, owner string) func() (string, string) {
	return func() (string, string) {
		fi, err := os.Stat(path)
		if err != nil {
			return "skip", path + ": " + err.Error()
		}
		perm := fi.Mode().Perm()
		if perm&^want != 0 {
			return "fail", fmt.Sprintf("%s: perm %o, sebaiknya <= %o (group/other terlalu terbuka)", path, perm, want)
		}
		return "pass", fmt.Sprintf("%s: perm %o", path, perm)
	}
}

// readConfiguredFile membaca file konfigurasi dengan fallback path umum.
func readFirst(paths ...string) (string, string, bool) {
	for _, p := range paths {
		if b, err := os.ReadFile(p); err == nil {
			return p, string(b), true
		}
	}
	return "", "", false
}

func configValue(config, key string) string {
	sc := bufio.NewScanner(strings.NewReader(config))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	val := ""
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "#") {
			continue
		}
		// sshd: "Key value"; sysctl-ish: "key = value".
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.EqualFold(fields[0], key) {
			val = fields[1]
		}
	}
	return val
}

func checkSSHDPermitRoot() (string, string) {
	_, config, ok := readFirst("/etc/ssh/sshd_config", "/etc/ssh/sshd_config.d/*.conf")
	if !ok {
		if matches, _ := filepath.Glob("/etc/ssh/sshd_config.d/*.conf"); len(matches) > 0 {
			for _, m := range matches {
				if b, err := os.ReadFile(m); err == nil {
					config = string(b)
					ok = true
					break
				}
			}
		}
	}
	if !ok {
		return "skip", "sshd_config tidak ditemukan (server SSH tidak terinstal?)"
	}
	v := configValue(config, "PermitRootLogin")
	switch strings.ToLower(v) {
	case "no":
		return "pass", "PermitRootLogin no"
	case "":
		return "warn", "PermitRootLogin tidak disetel eksplisit (default vendor) — set 'no'"
	default:
		return "fail", "PermitRootLogin " + v + " — set 'no'"
	}
}

func checkSSHDPasswordAuth() (string, string) {
	_, config, ok := readFirst("/etc/ssh/sshd_config")
	if !ok {
		return "skip", "sshd_config tidak ditemukan"
	}
	v := strings.ToLower(configValue(config, "PasswordAuthentication"))
	switch v {
	case "no":
		return "pass", "PasswordAuthentication no (key-only)"
	case "":
		return "warn", "PasswordAuthentication tidak disetel eksplisit"
	default:
		return "warn", "PasswordAuthentication " + v + " — pertimbangkan key-only bila operasional"
	}
}

// checkSysctl membaca nilai live dari /proc/sys.
func checkSysctl(key, want string) func() (string, string) {
	return func() (string, string) {
		path := "/proc/sys/" + strings.ReplaceAll(key, ".", "/")
		b, err := os.ReadFile(path)
		if err != nil {
			return "skip", key + ": " + err.Error()
		}
		got := strings.TrimSpace(string(b))
		if got == want {
			return "pass", key + " = " + got
		}
		return "fail", fmt.Sprintf("%s = %s (sebaiknya %s) — sysctl -w %s=%s", key, got, want, key, want)
	}
}

func checkAnyPath(paths []string, what string) func() (string, string) {
	return func() (string, string) {
		for _, p := range paths {
			if _, err := os.Stat(p); err == nil {
				return "pass", what + " ditemukan: " + p
			}
		}
		return "warn", what + " tidak ditemukan — pertimbangkan instalasi"
	}
}

func checkSudoNOPasswd() (string, string) {
	matches, _ := filepath.Glob("/etc/sudoers.d/*")
	paths := append([]string{"/etc/sudoers"}, matches...)
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if strings.Contains(line, "NOPASSWD") && !strings.HasPrefix(line, "#") {
				return "warn", p + ": ada NOPASSWD (" + strings.Fields(line)[0] + ") — tinjau kebutuhannya"
			}
		}
	}
	return "pass", "tidak ada NOPASSWD di sudoers"
}
