// Sandbox: kontainmen per-proses untuk subprocess yang dijalankan
// aplikasi (shell_run, MCP stdio server).
//
// Di Linux kontainmen diterapkan oleh proses wrapper yang di-re-exec
// dari binary aplikasi sendiri (AGENT1337_SANDBOX_SPEC): thread yang
// memanggil exec dilock, dipasang prctl(NO_NEW_PRIVS), rlimit, dan
// Landlock ruleset (FS + TCP connect/bind), lalu syscall.Exec ke target —
// pembatasan kernel terbawa melewati exec, tanpa supervisor eksternal
// dan tanpa batasan egress berbasis nama domain di dalam kernel (scope
// domain diselesaikan ke IP saat policy dibuat).
//
// Di Windows kontainmen memakai Job Object (lihat sandbox_windows.go).
// Platform lain: degradasi anggun — policy diterima tetapi tidak ada
// pembatasan kernel yang dipasang.
package proctree

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// EnvSandboxSpec adalah nama environment variable yang membawa spec
// sandbox ke proses wrapper (re-exec binary aplikasi). Name juga dipakai
// untuk mendeteksi apakah kode sedang berjalan sebagai wrapper.
const EnvSandboxSpec = "AGENT1337_SANDBOX_SPEC"

// Policy adalah kebijakan kontainmen satu task/subprocess.
type Policy struct {
	// ScopeGuard menyalakan scope guard proyek (programs.Guard). Tanpa
	// guard, allowlist egress kosong = tidak dibatasi.
	ScopeGuard bool `json:"scopeGuard,omitempty"`
	// DenyEgress menolak SEMUA koneksi TCP/UDP keluar (termasuk
	// domain) — dipasang untuk MCP standard server yang tidak terikat
	// scope program.
	DenyEgress bool `json:"denyEgress,omitempty"`
	// EgressHosts daftar host/IP yang diizinkan untuk connect keluar.
	// Didapat dari scope program (domain, wildcard satu label, URL,
	// CIDR) yang di-resolve ke IP + host lokal.
	EgressHosts []string `json:"egressHosts,omitempty"`
	// ReadOnlyPaths path yang hanya boleh dibaca (mis. /usr, /etc,
	// /lib, root workspace). Empty = hanya akses tulis default.
	ReadOnlyPaths []string `json:"readOnlyPaths,omitempty"`
	// ReadWritePaths path yang boleh ditulis (workdir, /tmp, /dev).
	ReadWritePaths []string `json:"readWritePaths,omitempty"`
	// MaxMemoryMB, MaxCPUPercent, MaxProcesses, MaxOpenFiles —
	// rlimit (Linux) / Job Object (Windows).
	MaxMemoryMB   int `json:"maxMemoryMB,omitempty"`
	MaxCPUPercent int `json:"maxCpuPercent,omitempty"`
	MaxProcesses  int `json:"maxProcesses,omitempty"`
	MaxOpenFiles  int `json:"maxOpenFiles,omitempty"`
}

// Enabled melaporkan apakah policy membawa pembatasan apa pun.
func (p Policy) Enabled() bool {
	if p.ScopeGuard || p.DenyEgress || len(p.EgressHosts) > 0 ||
		len(p.ReadOnlyPaths) > 0 || len(p.ReadWritePaths) > 0 {
		return true
	}
	return p.MaxMemoryMB > 0 || p.MaxCPUPercent > 0 || p.MaxProcesses > 0 || p.MaxOpenFiles > 0
}

// SandboxSpec adalah payload JSON EnvSandboxSpec.
type SandboxSpec struct {
	Policy         Policy   `json:"policy"`
	Command        string   `json:"command"`
	Args           []string `json:"args,omitempty"`
	Workdir        string   `json:"workdir,omitempty"`
	AllowShellExec bool     `json:"allowShellExec,omitempty"`
}

// IsSandboxWrapper melaporkan apakah proses ini adalah wrapper sandbox
// (dipanggil oleh main sebelum Wails start).
func IsSandboxWrapper() bool {
	return os.Getenv(EnvSandboxSpec) != ""
}

// init menjalankan wrapper sedini mungkin: sebelum paket lain (Wails,
// test runner, CLI) sempat menyentuh filesystem/network. Wrapper tidak
// pernah kembali (Exec/exit), jadi main() pemanggil tidak perlu tau.
func init() {
	if IsSandboxWrapper() {
		RunSandboxWrapper()
	}
}

// RunSandboxWrapper mengeksekusi spec sandbox lalu keluar. Dipanggil
// dari init() bila IsSandboxWrapper(). Tidak pernah kembali bila sukses;
// error dicetak ke stderr dan exit 126.
func RunSandboxWrapper() {
	specRaw := os.Getenv(EnvSandboxSpec)
	var spec SandboxSpec
	if err := json.Unmarshal([]byte(specRaw), &spec); err != nil {
		fmt.Fprintf(os.Stderr, "agent1337 sandbox: spec tidak valid: %v\n", err)
		os.Exit(126)
	}
	if err := runWrapper(spec); err != nil {
		fmt.Fprintf(os.Stderr, "agent1337 sandbox: %v\n", err)
		os.Exit(126)
	}
	os.Exit(0)
}

// ApplySandbox memasang kontainmen pada cmd. Dipanggil SEBELUM
// cmd.Start() (bersama SetProcessGroup). Implementasi platform:
//   - Linux: re-exec binary aplikasi sebagai wrapper (Landlock +
//     seccomp + rlimit), lihat sandbox_linux.go.
//   - Windows: policy disimpan dan dipasang sebagai limit Job Object
//     oleh proctree.New, lihat sandbox_windows.go.
//   - Lain: degradasi anggun dengan catatan.
func ApplySandbox(cmd *exec.Cmd, policy Policy) (notes []string, applied bool) {
	if !policy.Enabled() {
		return nil, false
	}
	return applySandboxPlatform(cmd, policy)
}

// BuildScopePolicy membangun Policy dari daftar host scope (domain,
// wildcard, URL, CIDR) — memakai resolver yang disuntik supaya package
// ini tidak mengimpor programs (yang mengimpor store/registry).
type ScopeResolver func(target string) (hosts []string, cidrs []string)

// ScopePolicy merakit Policy dari target scope. domain/wildcard di-resolve
// lewat action (mis. program resolver), CIDR masuk langsung. IP loopback
// selalu diizinkan untuk komunikasi internal.
func ScopePolicy(guard bool, targets []string, resolve func(host string) []string) Policy {
	p := Policy{ScopeGuard: guard}
	if !guard {
		return p
	}
	seen := map[string]bool{}
	add := func(h string) {
		h = strings.ToLower(strings.TrimSpace(h))
		if h == "" || seen[h] {
			return
		}
		seen[h] = true
		p.EgressHosts = append(p.EgressHosts, h)
	}
	for _, t := range targets {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		// CIDR langsung. Nilai ber-'/' tanpa scheme yang bukan CIDR
		// valid (mis. path asal-asalan) dilewati — jangan sampai
		// menjadi hostname egress.
		if strings.Contains(t, "/") && !strings.Contains(t, "://") {
			if isCIDR(t) {
				add(t)
			}
			continue
		}
		if u, ok := splitURLHost(t); ok {
			add(u)
			if resolve != nil {
				for _, ip := range resolve(u) {
					add(ip)
				}
			}
			continue
		}
		// Hostname atau wildcard.
		host := strings.TrimPrefix(strings.ToLower(t), "*.")
		add(host)
		if resolve != nil {
			for _, ip := range resolve(host) {
				add(ip)
			}
		}
	}
	// Loopback selalu boleh: komunikasi internal app (proxy lokal,
	// MCP lokal, DB) bukan egress.
	add("127.0.0.1")
	add("::1")
	add("localhost")
	return p
}

func isCIDR(s string) bool {
	_, err := netip.ParsePrefix(s)
	return err == nil
}

func splitURLHost(s string) (string, bool) {
	if i := strings.Index(s, "://"); i >= 0 {
		rest := s[i+3:]
		if j := strings.IndexAny(rest, "/?#"); j >= 0 {
			rest = rest[:j]
		}
		if at := strings.LastIndex(rest, "@"); at >= 0 {
			rest = rest[at+1:]
		}
		if colon := strings.LastIndex(rest, ":"); colon >= 0 && !strings.Contains(rest[colon:], "]") {
			rest = rest[:colon]
		}
		return strings.Trim(rest, "[]"), rest != ""
	}
	return "", false
}

// DefaultReadOnlyPaths adalah daftar path sistem yang boleh dibaca
// (tanpa tulis) di dalam sandbox Linux. Ditambah root workspace.
func DefaultReadOnlyPaths() []string {
	paths := []string{"/usr", "/lib", "/lib64", "/bin", "/sbin", "/etc", "/opt", "/proc", "/sys/devices/system/cpu"}
	return filterExisting(paths)
}

// DefaultReadWritePaths adalah path yang boleh ditulis di dalam sandbox.
// Workdir task ditambahkan pemanggil; /tmp dan /dev/null-style device
// wajib untuk banyak tool.
func DefaultReadWritePaths(workdirs ...string) []string {
	paths := []string{"/tmp", "/dev/null", "/dev/zero", "/dev/random", "/dev/urandom", "/dev/tty", "/dev/stdout", "/dev/stderr", "/dev/fd"}
	paths = append(paths, workdirs...)
	return filterExisting(paths)
}

func filterExisting(paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if p == "" {
			continue
		}
		if _, err := os.Stat(p); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// SandboxTempDir mengembalikan dir sementara untuk task sandbox (di
// dalam workdir parent). Helper kecil untuk pemanggil.
func SandboxTempDir(parent string) string { return filepath.Join(parent, "sandbox-tmp") }
