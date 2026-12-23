//go:build linux

package proctree

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// wrapWithSelf mengubah cmd menjadi re-exec binary aplikasi sendiri
// dengan EnvSandboxSpec. Mengembalikan note bila gagal.
func wrapWithSelf(cmd *exec.Cmd, policy Policy) (notes []string, ok bool) {
	exe, err := os.Executable()
	if err != nil {
		return []string{"sandbox: os.Executable gagal (" + err.Error() + "); berjalan tanpa wrapper"}, false
	}
	spec := SandboxSpec{
		Policy:  policy,
		Command: cmd.Path,
		Args:    append([]string(nil), cmd.Args[1:]...),
		Workdir: cmd.Dir,
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		return []string{"sandbox: marshal spec gagal (" + err.Error() + "); berjalan tanpa wrapper"}, false
	}
	cmd.Path = exe
	cmd.Args = append([]string{exe}, cmd.Args[1:]...)
	cmd.SysProcAttr = nil
	SetProcessGroup(cmd)
	if cmd.Env == nil {
		cmd.Env = os.Environ()
	}
	cmd.Env = dedupeEnv(append(cmd.Env, EnvSandboxSpec+"="+string(raw)), EnvSandboxSpec)
	return nil, true
}

// dedupeEnv menyisakan kemunculan TERAKHIR key yang sama (nilai baru).
func dedupeEnv(env []string, key string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env))
	last := ""
	for _, kv := range env {
		if strings.HasPrefix(kv, prefix) {
			last = kv
			continue
		}
		out = append(out, kv)
	}
	if last != "" {
		out = append(out, last)
	}
	return out
}

// applySandboxPlatform di Linux membungkus command dengan re-exec
// binary aplikasi sebagai wrapper. Wrapper memasang Landlock (FS),
// rlimit, dan seccomp user-notif (egress IP allowlist) lalu exec target.
func applySandboxPlatform(cmd *exec.Cmd, policy Policy) ([]string, bool) {
	return wrapWithSelf(cmd, policy)
}

// runWrapper memasang pembatasan kernel lalu mengeksekusi target.
// Dipanggil oleh init() (lihat sandbox.go) sebelum kode aplikasi/test
// lain berjalan, jadi argv tidak pernah diparse sebagai flag.
func runWrapper(spec SandboxSpec) error {
	if spec.Command == "" {
		return errors.New("spec tidak menyebut command")
	}
	// LookPath memakai PATH proses wrapper (warisan env cmd).
	target, err := exec.LookPath(spec.Command)
	if err != nil {
		return fmt.Errorf("command %q tidak ditemukan: %w", spec.Command, err)
	}
	argv := append([]string{spec.Command}, spec.Args...)
	childEnv := withoutSandboxEnv(os.Environ())
	p := spec.Policy

	runtime.LockOSThread()
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return fmt.Errorf("prctl(NO_NEW_PRIVS): %w", err)
	}
	if err := applyRlimits(p); err != nil {
		return err
	}
	// Landlock FS wajib dipasang SEBELUM supervisor / exec.
	if err := applyLandlockFS(p); err != nil {
		// Degradasi anggun: jangan bunuh task hanya karena kernel lama.
		fmt.Fprintf(os.Stderr, "agent1337 sandbox: landlock dilewati: %v\n", err)
	}
	egress := p.DenyEgress || p.ScopeGuard || len(p.EgressHosts) > 0
	if !egress {
		return syscall.Exec(target, argv, childEnv)
	}
	return runWithEgressSupervisor(target, argv, childEnv, spec.Workdir, egressPolicy(p))
}

func withoutSandboxEnv(env []string) []string {
	prefix := EnvSandboxSpec + "="
	out := env[:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, prefix) {
			out = append(out, kv)
		}
	}
	return out
}

func applyRlimits(p Policy) error {
	lim := func(res int, cur uint64) error {
		if cur == 0 {
			return nil
		}
		return unix.Prlimit(0, res, &unix.Rlimit{Cur: cur, Max: cur}, nil)
	}
	if p.MaxMemoryMB > 0 {
		if err := lim(unix.RLIMIT_AS, uint64(p.MaxMemoryMB)<<20); err != nil {
			return fmt.Errorf("prlimit(RLIMIT_AS): %w", err)
		}
	}
	if p.MaxOpenFiles > 0 {
		if err := lim(unix.RLIMIT_NOFILE, uint64(p.MaxOpenFiles)); err != nil {
			return fmt.Errorf("prlimit(RLIMIT_NOFILE): %w", err)
		}
	}
	if p.MaxProcesses > 0 {
		// RLIMIT_NPROC dihitung per-UID, bukan per-proses — hanya
		// dipasang bila caller memintanya eksplisit.
		if err := lim(unix.RLIMIT_NPROC, uint64(p.MaxProcesses)); err != nil {
			return fmt.Errorf("prlimit(RLIMIT_NPROC): %w", err)
		}
	}
	return nil
}

// ---------------------------------------------------------------------
// Landlock (filesystem)

const (
	llFSv1 = unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_WRITE_FILE |
		unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_READ_DIR |
		unix.LANDLOCK_ACCESS_FS_REMOVE_DIR | unix.LANDLOCK_ACCESS_FS_REMOVE_FILE |
		unix.LANDLOCK_ACCESS_FS_MAKE_CHAR | unix.LANDLOCK_ACCESS_FS_MAKE_DIR |
		unix.LANDLOCK_ACCESS_FS_MAKE_REG | unix.LANDLOCK_ACCESS_FS_MAKE_SOCK |
		unix.LANDLOCK_ACCESS_FS_MAKE_FIFO | unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK |
		unix.LANDLOCK_ACCESS_FS_MAKE_SYM
	llFSv2 = llFSv1 | unix.LANDLOCK_ACCESS_FS_REFER
	llFSv3 = llFSv2 | unix.LANDLOCK_ACCESS_FS_TRUNCATE
	// IOCTL_DEV was added in Landlock ABI v5; including it on ABI v4
	// makes landlock_create_ruleset fail with EINVAL.
	llFSv5 = llFSv3 | unix.LANDLOCK_ACCESS_FS_IOCTL_DEV
)

// landlockFSAccess memilih bit handled_access_fs yang didukung ABI kernel.
func landlockFSAccess(abi int) uint64 {
	switch {
	case abi >= 5:
		return llFSv5
	case abi >= 3:
		return llFSv3
	case abi == 2:
		return llFSv2
	case abi == 1:
		return llFSv1
	default:
		return 0
	}
}

// landlockABI mengembalikan versi ABI Landlock kernel (0 = tidak ada).
func landlockABI() int {
	r1, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0,
		unix.LANDLOCK_CREATE_RULESET_VERSION)
	if errno != 0 {
		return 0
	}
	return int(r1)
}

func applyLandlockFS(p Policy) error {
	if len(p.ReadOnlyPaths) == 0 && len(p.ReadWritePaths) == 0 {
		return nil
	}
	abi := landlockABI()
	handled := landlockFSAccess(abi)
	if handled == 0 {
		return errors.New("landlock tidak tersedia di kernel ini")
	}
	// Atribut minimal sesuai ABI yang dikenal kernel: ukuran struct
	// yang lebih besar dari milik kernel ditolak E2BIG.
	var attrSize uintptr = 8
	if abi >= 4 {
		attrSize = 16
	}
	type attrPrefix struct {
		FS  uint64
		Net uint64
	}
	attr := attrPrefix{FS: handled}
	r1, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET,
		uintptr(unsafe.Pointer(&attr)), attrSize, 0)
	if errno != 0 {
		return fmt.Errorf("landlock_create_ruleset: %w", errno)
	}
	rulesetFD := int(r1)
	defer unix.Close(rulesetFD)

	var roMask uint64 = unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_READ_FILE |
		unix.LANDLOCK_ACCESS_FS_READ_DIR
	rwMask := handled
	addRule := func(path string, access uint64) {
		fd, err := unix.Open(path, unix.O_PATH|unix.O_CLOEXEC, 0)
		if err != nil {
			return // path hilang/tidak bisa dibuka: aturan dilewati
		}
		defer unix.Close(fd)
		var st unix.Stat_t
		if err := unix.Fstat(fd, &st); err != nil {
			return
		}
		allow := access & handled
		if st.Mode&unix.S_IFMT != unix.S_IFDIR {
			// Aturan PATH_BENEATH pada file non-direktori menolak bit
			// direktori (READ_DIR, MAKE_*, REMOVE_*, REFER) dengan EINVAL.
			allow &= unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_READ_FILE |
				unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_TRUNCATE |
				unix.LANDLOCK_ACCESS_FS_IOCTL_DEV
		}
		rule := unix.LandlockPathBeneathAttr{
			Allowed_access: allow,
			Parent_fd:      int32(fd),
		}
		_, _, _ = unix.Syscall(unix.SYS_LANDLOCK_ADD_RULE,
			uintptr(rulesetFD), unix.LANDLOCK_RULE_PATH_BENEATH,
			uintptr(unsafe.Pointer(&rule)))
	}
	for _, pth := range p.ReadOnlyPaths {
		addRule(pth, roMask)
	}
	for _, pth := range p.ReadWritePaths {
		addRule(pth, rwMask)
	}
	_, _, errno = unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, uintptr(rulesetFD), 0, 0)
	if errno != 0 {
		return fmt.Errorf("landlock_restrict_self: %w", errno)
	}
	return nil
}

// ---------------------------------------------------------------------
// Seccomp user-notif supervisor (egress allowlist IP)

type egressRule struct {
	addrs    map[netip.Addr]bool
	prefixes []netip.Prefix
}

func egressPolicy(p Policy) egressRule {
	r := egressRule{addrs: map[netip.Addr]bool{}}
	for _, h := range p.EgressHosts {
		h = strings.TrimSpace(h)
		if a, err := netip.ParseAddr(h); err == nil {
			r.addrs[a.Unmap()] = true
			continue
		}
		if pfx, err := netip.ParsePrefix(h); err == nil {
			r.prefixes = append(r.prefixes, pfx)
		}
	}
	return r
}

func (r egressRule) allows(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()
	if addr.IsLoopback() {
		return true
	}
	if r.addrs[addr] {
		return true
	}
	for _, pfx := range r.prefixes {
		if pfx.Contains(addr) {
			return true
		}
	}
	return false
}

// seccomp_data / notif / resp layout (linux/seccomp.h).
type seccompData struct {
	Nr                 int32
	Arch               uint32
	InstructionPointer uint64
	Args               [6]uint64
}

type seccompNotif struct {
	ID    uint64
	Pid   uint32
	Flags uint32
	Data  seccompData
}

type seccompNotifResp struct {
	ID    uint64
	Val   int64
	Error int32
	Flags uint32
}

type sockFprog struct {
	Len    uint16
	_      [6]byte
	Filter uintptr
}

const (
	secRetUserNotif = 0x7fc00000
	secRetAllow     = 0x7fff0000
	secContinue     = 0x1
	secIoctlRecv    = 0xc0502100
	secIoctlSend    = 0xc0182101
)

// installConnectFilter memasang BPF filter yang membelokkan connect()
// ke user-notif dan mengembalikan fd listener.
func installConnectFilter() (int, error) {
	filter := []unix.SockFilter{
		{Code: unix.BPF_LD | unix.BPF_W | unix.BPF_ABS, K: 0}, // nr
		{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, Jt: 0, Jf: 1, K: uint32(unix.SYS_CONNECT)},
		{Code: unix.BPF_RET | unix.BPF_K, K: secRetUserNotif},
		{Code: unix.BPF_RET | unix.BPF_K, K: secRetAllow},
	}
	prog := sockFprog{Len: uint16(len(filter)), Filter: uintptr(unsafe.Pointer(&filter[0]))}
	r1, _, errno := unix.Syscall(unix.SYS_SECCOMP, unix.SECCOMP_SET_MODE_FILTER,
		unix.SECCOMP_FILTER_FLAG_NEW_LISTENER, uintptr(unsafe.Pointer(&prog)))
	if errno != 0 {
		return -1, errno
	}
	return int(r1), nil
}

func runWithEgressSupervisor(target string, argv, env []string, workdir string, rules egressRule) error {
	listenerFD, err := installConnectFilter()
	if err != nil {
		// Seccomp listener tidak tersedia: jangan blokir total (task
		// tetap harus jalan) — catat di stderr supaya terlihat.
		fmt.Fprintf(os.Stderr, "agent1337 sandbox: seccomp user-notif tidak tersedia (%v); egress tidak dibatasi\n", err)
		return syscall.Exec(target, argv, env)
	}
	defer unix.Close(listenerFD)
	_ = unix.SetNonblock(listenerFD, true)

	pid, err := syscall.ForkExec(target, argv, &syscall.ProcAttr{
		Dir:   workdir,
		Env:   env,
		Files: []uintptr{0, 1, 2},
	})
	if err != nil {
		return fmt.Errorf("fork/exec %q: %w", target, err)
	}
	// Supervisor loop: layani notif connect + reaping anak.
	for {
		if n, _ := unix.Poll([]unix.PollFd{{Fd: int32(listenerFD), Events: unix.POLLIN}}, 50); n > 0 {
			handleSeccompNotif(listenerFD, rules)
		}
		var ws unix.WaitStatus
		wpid, werr := unix.Wait4(pid, &ws, unix.WNOHANG, nil)
		if wpid == pid {
			return exitLike(ws)
		}
		if werr != nil && !errors.Is(werr, unix.EINTR) {
			return fmt.Errorf("wait4: %w", werr)
		}
	}
}

func exitLike(ws unix.WaitStatus) error {
	if ws.Exited() {
		os.Exit(ws.ExitStatus())
	}
	if ws.Signaled() {
		os.Exit(128 + int(ws.Signal()))
	}
	os.Exit(0)
	return nil
}

func handleSeccompNotif(fd int, rules egressRule) {
	var req seccompNotif
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), secIoctlRecv,
		uintptr(unsafe.Pointer(&req)))
	if errno != 0 {
		return
	}
	resp := seccompNotifResp{ID: req.ID, Flags: secContinue}
	allowed := false
	switch req.Data.Nr {
	case unix.SYS_CONNECT:
		allowed = connectAllowed(req.Pid, req.Data.Args[1], req.Data.Args[2], rules)
	default:
		allowed = true
	}
	if allowed {
		resp.Flags = secContinue
	} else {
		resp.Flags = 0
		resp.Error = -int32(syscall.EACCES)
	}
	_, _, _ = unix.Syscall(unix.SYS_IOCTL, uintptr(fd), secIoctlSend,
		uintptr(unsafe.Pointer(&resp)))
}

// connectAllowed membaca sockaddr dari memori tracee lalu memutuskan.
func connectAllowed(pid uint32, addrPtr, addrLen uint64, rules egressRule) bool {
	if addrPtr == 0 || addrLen < 2 {
		return false
	}
	n := addrLen
	if n > 128 {
		n = 128
	}
	buf := make([]byte, n)
	local := []unix.Iovec{{Base: &buf[0], Len: uint64(n)}}
	remote := []unix.RemoteIovec{{Base: uintptr(addrPtr), Len: int(n)}}
	got, err := unix.ProcessVMReadv(int(pid), local, remote, 0)
	if err != nil || got < 2 {
		return false
	}
	family := binary.LittleEndian.Uint16(buf[0:2])
	switch family {
	case unix.AF_INET:
		if got < 8 {
			return false
		}
		port := binary.BigEndian.Uint16(buf[2:4])
		if port == 53 {
			return true // DNS lookups diizinkan (dokumentasi)
		}
		var a [4]byte
		copy(a[:], buf[4:8])
		return rules.allows(netip.AddrFrom4(a))
	case unix.AF_INET6:
		if got < 24 {
			return false
		}
		port := binary.BigEndian.Uint16(buf[2:4])
		if port == 53 {
			return true
		}
		var a [16]byte
		copy(a[:], buf[8:24])
		return rules.allows(netip.AddrFrom16(a))
	default:
		// AF_UNIX / netlink / packet: lokal, bukan egress.
		return true
	}
}
