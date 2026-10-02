// Package shellrisk mengklasifikasi perintah shell_run menjadi level
// risiko low/medium/high (PLAN/11-SHELL-AND-MULTIAGENT.md §2.2).
//
// Batasan yang harus dinyatakan jujur: ini **heuristik statis, bukan
// sandbox**. Klasifikasi bisa dilewati (alias, variabel, base64, shell
// viewe, skrip perantara). Yang dijamin hanyalah:
//   - setiap perintah dicatat di audit, apa pun levelnya;
//   - level `high` tidak pernah berjalan tanpa persetujuan eksplisit
//     user di UI.
//
// Karena itu ambil keputusan keamanan dari audit, bukan dari classifier.
package shellrisk

import (
	"path/filepath"
	"regexp"
	"strings"
)

// Level adalah tingkat risiko perintah.
type Level string

const (
	LevelLow    Level = "low"
	LevelMedium Level = "medium"
	LevelHigh   Level = "high"
)

// Verdict adalah hasil klasifikasi beserta alasan yang bisa ditampilkan
// ke user ("kenapa inihigh?").
type Verdict struct {
	Level  Level  `json:"level"`
	Reason string `json:"reason,omitempty"`
}

// NeedsApproval melaporkan apakah verdict mewajibkan persetujuan user.
func (v Verdict) NeedsApproval() bool { return v.Level == LevelHigh }

// rule adalah satu pola statis + level + alasan.
type rule struct {
	level  Level
	reason string
	re     *regexp.Regexp
}

// highRules = destruktif / eskalasi / unduh-dan-jalankan. Satu saja sudah
// cukup untuk mewajibkan persetujuan.
var highRules = []rule{
	{LevelHigh, "recursive delete (rm -rf / rm -fr)", reOf(`\brm\b[^|;&]*\s-[a-z]*r[a-z]*f|\brm\b[^|;&]*\s-[a-z]*f[a-z]*r`)},
	{LevelHigh, "raw device write (dd)", reOf(`\bdd\b[^|;&]*\bof=`)},
	{LevelHigh, "filesystem format / partition write (mkfs|fdisk|parted|diskpart)", reOf(`\b(mkfs(\.\w+)?|fdisk|sfdisk|parted|diskpart)\b`)},
	{LevelHigh, "system shutdown / reboot (shutdown|reboot|halt|poweroff|init 0|init 6)", reOf(`\b(shutdown|reboot|halt|poweroff)\b|\binit\s+[06]\b`)},
	{LevelHigh, "pipe remote content into a shell (curl| wget | sh)", reOf(`\b(curl|wget)\b[^|]*\|\s*(sudo\s+)?(ba|z|k|da)?sh\b`)},
	{LevelHigh, "privilege escalation (sudo|su|doas|pkexec|runas)", reOf(`\b(sudo|doas|pkexec|runas)\b|(^|\s)su(\s|$)`)},
	{LevelHigh, "shell interpreter invoked directly (sh -c / bash -c)", reOf(`\b(ba|z|k|da)?sh\s+-c\b`)},
	{LevelHigh, "fork bomb", reOf(`:\(\)\s*\{\s*:\|:&\s*\}\s*;\s*:|\bwhile\s+true\s*;\s*do\b`)},
	{LevelHigh, "recursive chmod/chown on /", reOf(`\b(chmod|chown)\b[^|;&]*\s(-r)\b[^|;&]*\s/\s*$|\b(chmod|chown)\b\s+-r\s+/\s`)},
	{LevelHigh, "disk / filesystem wiped (wipefs|shred on device)", reOf(`\b(wipefs|shred)\b[^|;&]*\s/dev/`)},
	// `passwd` hanya cocok bila dipanggil dengan flag (passwd -S, passwd user).
	// Polanya harus lebih ketat dari `\bpasswd\b`, kalau tidak `cat
	// /etc/passwd` salah dikira manipulasi user database.
	{LevelHigh, "ACL / user database tampering", reOf(`\b(visudo|userdel|useradd|groupadd|groupdel|usermod)\b|\bpasswd\s+-`)},
	{LevelHigh, "iptables / firewall flush", reOf(`\biptables\b[^|;&]*\s(-f|--flush)|\bnft\b[^|;&]*\sflush`)},
	// PENTING: pola tidak boleh memuat huruf besar — Classify mencocokkan
	// terhadap string yang sudah di-lowercase. Test TestNoUppercaseInPatterns
	// mengunci aturan ini.
	{LevelHigh, "history/audit evidence tampering", reOf(`\bhistory\s+-c\b|\bunset\s+histfile\b|>\s*\S*\.bash_history|\brm\b[^|;&]*\.bash_history|>\s*\S*/var/log/|\brm\b[^|;&]*/var/log/`)},
	// Membaca store kredensial adalah motif Goal1 (account takeover):
	// shadow file, private key, cloud/registry credential, .env.
	{LevelHigh, "credential store read (shadow / private key / cloud creds / .env)", reOf(`/etc/(shadow|gshadow|sudoers)|\.ssh/(id_|authorized_)|\b(id_rsa|id_ed25519|id_ecdsa|id_dsa)\b|\.aws/credentials|\.kube/config|\.docker/config\.json|\.netrc|\.pgpass|\.git-credentials|(^|[\s=/'"'"'"])\.env(\b|$)`)},
}

// mediumRules = menulis/mengubah state di luar app, atau exfiltrasi keluar.
// Berjalan otomatis, tapi ditandai di UI.
var mediumRules = []rule{
	{LevelMedium, "recursive delete inside workspace-like path", reOf(`\brm\b[^|;&]*\s-[a-z]*r`)},
	{LevelMedium, "chmod / chown", reOf(`\b(chmod|chown)\b`)},
	// `install` sengaja TIDAK ada di sini: kata itu muncul di
	// `npm install`/`pip install` dan memicu false positive. Perubahan
	// package ditangani rule "package / system mutation".
	{LevelMedium, "file write or append redirect", reOf(`>>?\s*\S|\btee\b|\bcp\b|\bmv\b|\bdd\b|\btruncate\b`)},
	{LevelMedium, "outbound network request", reOf(`\b(curl|wget|nc|ncat|netcat|ssh|scp|sftp|ftp|telnet)\b`)},
	{LevelMedium, "package / system mutation", reOf(`\b(apt|apt-get|yum|dnf|pacman|brew|pip|pip3|npm|gem|cargo|go\s+install)\b[^|;&]*\b(install|remove|uninstall|add)\b|\b(apt|yum|dnf|pacman)\b[^|;&]*\b(update|upgrade)\b`)},
	{LevelMedium, "process or service control", reOf(`\b(kill|killall|pkill|systemctl|service|launchctl)\b`)},
	{LevelMedium, "git push / force operations", reOf(`\bgit\b[^|;&]*\b(push|reset\s+--hard|clean\s+-[a-z]*f)\b`)},
	{LevelMedium, "database client mutation", reOf(`\b(psql|mysql|mongosh|redis-cli)\b`)},
	{LevelMedium, "crontab / scheduled task edit", reOf(`\b(crontab|at\s|systemd-run)\b`)},
	{LevelMedium, "container control", reOf(`\b(docker|podman|docker-compose)\b[^|;&]*\b(run|rm|exec|compose)\b`)},
}

// readOnlyBinaries = perintah yang lazim read-only. Dipakai hanya sebagai
// petunjuk; klasifikasi tetap high kalau ada highRule yang cocok.
var readOnlyBinaries = map[string]bool{
	"ls": true, "cat": true, "head": true, "tail": true, "wc": true, "file": true,
	"stat": true, "du": true, "df": true, "find": true, "grep": true, "egrep": true,
	"fgrep": true, "rg": true, "sed": true, "awk": true, "echo": true, "pwd": true,
	"whoami": true, "id": true, "uname": true, "date": true, "which": true,
	"whereis": true, "ps": true, "top": true, "env": true, "printenv": true,
	"hostname": true, "ping": true, "dig": true, "host": true, "nslookup": true,
	"getent": true, "netstat": true, "ss": true, "ipconfig": true, "ifconfig": true,
	"curl": true, // GET-only berisiko rendah; pipe-to-sh tetap high
	"jq":   true, "sort": true, "uniq": true, "cut": true, "tr": true, "diff": true,
	"true": true, "false": true, "sleep": true, "man": true, "help": true,
	"tree": true, "basename": true, "dirname": true, "realpath": true, "md5sum": true,
	"sha256sum": true, "shasum": true, "xxd": true, "od": true, "hexdump": true,
	"less": true, "more": true, "clear": true, "seq": true, "nl": true, "tac": true,
}

// reOf mengcompile regex; pola di atas konstanta dan sudah divalidasi unit
// test, jadi panic di sini adalah bug developer, bukan kondisi runtime.
func reOf(expr string) *regexp.Regexp { return regexp.MustCompile(expr) }

// Classify mengembalikan level risiko tertinggi yang cocok untuk command.
//
// Urutan evaluasi: high → medium → low(read-only) → medium(unknown).
//
// Default TIDAK boleh `low`. `low` berarti "utilitas baca-saja yang kita
// kenal" (PLAN/11 §2.2); perintah yang tidak kita kenal bisa saja
// _archive_, menjalankan binary yang tidak dikenal, atau membaca hal lain
// yang tidak tercakup daftar. Menandainya `low` berarti user tidak pernah
// melihatnya disorot di UI — dan gate `high` adalah satu-satunya batas,
// jadi default harus konservatif. `medium` tetap berjalan otomatis, jadi
// tidak ada penalti kegunaan, hanya penandaan.
func Classify(command string) Verdict {
	cmd := strings.TrimSpace(command)
	if cmd == "" {
		return Verdict{Level: LevelLow, Reason: "perintah kosong"}
	}
	lower := strings.ToLower(cmd)

	for _, r := range highRules {
		if r.re.MatchString(lower) {
			return Verdict{Level: LevelHigh, Reason: r.reason}
		}
	}
	for _, r := range mediumRules {
		if r.re.MatchString(lower) {
			return Verdict{Level: LevelMedium, Reason: r.reason}
		}
	}
	if onlyReadOnly(lower) {
		return Verdict{Level: LevelLow, Reason: "perintah baca-saja"}
	}
	return Verdict{Level: LevelMedium, Reason: "perintah tidak dikenal (bukan utilitas baca-saja yang dikenali)"}
}

// onlyReadOnly Reports whether every line of the command invokes only
// known read-only utilities, with no chaining and no mutating flags.
//
// Only the FIRST token of each line is the command — the rest are
// arguments. (An earlier version checked every token against the
// read-only list, so `wc -l file.txt` was rejected because "file.txt"
// isn't a command. That bug was invisible while the unknown-command
// fallback was also `low`.)
//
// Every line is checked, not just the first, so a script can't be
// classified as read-only by hiding a write on line 2.
func onlyReadOnly(lower string) bool {
	sawCommand := false
	for _, line := range strings.Split(lower, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// Chaining / redirection / substitution / backgrounding all mean
		// "something else is running too".
		for _, op := range []string{"&&", "||", "|", ";", ">", ">>", "$(", "`", "&"} {
			if strings.Contains(line, op) {
				return false
			}
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			return false
		}
		name := filepath.Base(fields[0])
		if !readOnlyBinaries[name] {
			return false
		}
		if hasMutatingArg(name, fields) {
			return false
		}
		sawCommand = true
	}
	return sawCommand
}

// hasMutatingArg menangkap flag yang membuat utilitas "baca-saja"
// menulis atau menjalankan perintah lain.
func hasMutatingArg(name string, fields []string) bool {
	for _, a := range fields[1:] {
		switch name {
		case "sed", "tr", "sort":
			// GNU in-place edits: sed -i, tr -i, sort -o.
			if a == "-i" || strings.HasPrefix(a, "-i.") || strings.HasPrefix(a, "--in-place") {
				return true
			}
			if a == "-o" || a == "--output" {
				return true
			}
		case "find":
			switch a {
			case "-delete", "-exec", "-execdir", "-ok", "-okdir",
				"-fprint", "-fprintf", "-fls":
				return true
			}
		case "grep", "egrep", "fgrep", "rg":
			// Ripgrep berjalan dalam-place kalau diberi nama file output
			// eksplisit lewat -o/--replace-preflight; flag paling jelas
			// yang berbasis eksplisit sudah ditangkap rule redirect.
		}
	}
	return false
}
