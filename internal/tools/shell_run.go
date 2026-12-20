package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"agent1337/internal/nativefirst"
	"agent1337/internal/proctree"
	"agent1337/internal/registry"
	"agent1337/internal/shellrisk"
)

// Batas keras runtime (PLAN/11 §2.1). Nilai sama dengan manifest dan
// diverifikasi ulang di sini karena tool bisa dipanggil langsung (dev
// mode / test) tanpa melewati gateway.
const (
	shellTimeoutMin = 1_000
	shellTimeoutMax = 600_000
	shellTimeoutDef = 60_000

	// Batas baris yang diteruskan ke task log per stream. Output penuh
	// tetap ditulis ke artifact, jadi ini hanya melindungi RAM.
	shellLogLineLimit = 500
)

// ShellRun mengembalikan definisi tool `shell_run`: menjalankan perintah
// shell apa pun sebagai task async, dengan audit, klasifikasi risiko, dan
// confirmation gate untuk perintah berisiko tinggi (PLAN/11 §2).
//
// Tidak ada pembatasan isi perintah — itu keputusan produk (Q1). Yang ada
// adalah klasifikasi + persetujuan user, bukan larangan.
func ShellRun() *registry.Tool {
	return &registry.Tool{
		Name:        "shell_run",
		Version:     "1.0.0",
		Category:    "shell",
		Kind:        registry.KindScanner, // async: punya task, log, artifact
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNone,
		MitreID:     "T1059.004",
		MitreName:   "Command and Scripting Interpreter: Unix Shell",
		Description: "Run any shell command as an audited task. Prefer a native tool when one covers the task (native-first is enforced in the gateway). High-risk commands require explicit user approval before they run.",
		Params: []registry.Param{
			{Name: "command", Type: registry.ParamString, Required: true,
				Description: "The full command to run"},
			{Name: "shell", Type: registry.ParamEnum,
				Enum:        []string{"system", "sh", "bash", "zsh", "powershell", "cmd"},
				Default:     "system",
				Description: "Interpreter to use; 'system' resolves the platform default (/bin/sh, or ComSpec on Windows)"},
			{Name: "cwd", Type: registry.ParamFile, Default: "",
				Description: "Working directory: an attached folder/file reference (filename, \"folder/rel-path\", or \"att:<id>\") or an absolute path the user typed themselves in the chat. Empty = task workspace. Unrelated paths are rejected: the gateway only resolves registered attachments and user-typed paths"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(shellTimeoutDef), Min: i64(shellTimeoutMin), Max: i64(shellTimeoutMax),
				Description: "Kill the whole process tree after this many milliseconds"},
			{Name: "env", Type: registry.ParamString, Default: "",
				Description: "Extra environment variables as KEY=VALUE lines. Overriding PATH or HOME requires user approval"},
		},
		Gate: shellRunGate,
		// Native-first: tolak perintah yang sudah punya padanan tool
		// native dan arahkan model ke sana (PLAN/11 §2b).
		NativeFirst: shellRunNativeFirst,
		Run:         runShellRun,
	}
}

// shellRunNativeFirst menerjemahkan perintah shell menjadi saran tool
// native. Logikanya hidup di tool, bukan di gateway: gateway hanya tahu
// "kalau verdict Match, tolak dan tunjukkan tool ini".
func shellRunNativeFirst(params map[string]any) registry.NativeFirstVerdict {
	cmd, _ := params["command"].(string)
	s, ok := nativefirst.Match(cmd)
	if !ok {
		return registry.NativeFirstVerdict{}
	}
	return registry.NativeFirstVerdict{
		Match:  true,
		Tool:   s.Tool,
		Why:    s.Why,
		Binary: s.Binary,
	}
}

// shellRunGate mengklasifikasi perintah untuk gateway. Dipasang di
// manifest agar logika risiko hidup di satu tempat, dan gateway tidak
// perlu tahu apa itu "perintah berbahaya".
func shellRunGate(params map[string]any) registry.GateVerdict {
	cmd, _ := params["command"].(string)
	v := shellrisk.Classify(cmd)

	// Override PATH/HOME mengubah tempat binary ditemukan dan siapa "user"
	// yang dilihat command — cukup berbahaya untuk minta persetujuan,
	// meski perintahnya biasa.
	if hasSensitiveEnvOverride(strParam(params, "env", "")) {
		reason := "mengganti PATH/HOME di environment"
		if v.Reason != "" {
			reason = v.Reason + "; " + reason
		}
		return registry.GateVerdict{Level: string(shellrisk.LevelHigh), Reason: reason, Subject: cmd}
	}
	return registry.GateVerdict{Level: string(v.Level), Reason: v.Reason, Subject: cmd}
}

// hasSensitiveEnvOverride melacak baris PATH=/HOME=/USERPROFILE= di param env.
func hasSensitiveEnvOverride(env string) bool {
	for _, line := range strings.Split(env, "\n") {
		upper := strings.ToUpper(strings.TrimSpace(line))
		for _, key := range []string{"PATH=", "HOME=", "USERPROFILE="} {
			if strings.HasPrefix(upper, key) {
				return true
			}
		}
	}
	return false
}

// shellMeta adalah isi artifact command.meta.json — jejak audit yang
// bisa dibaca ulang tanpa membuka log (PLAN/11 §2.4).
type shellMeta struct {
	Command    string `json:"command"`
	Shell      string `json:"shell"`
	Resolved   string `json:"resolvedBinary"`
	Cwd        string `json:"cwd"`
	ExitCode   int    `json:"exitCode"`
	DurationMS int64  `json:"durationMs"`
	RiskLevel  string `json:"riskLevel"`
	RiskReason string `json:"riskReason,omitempty"`
	Killed     bool   `json:"killed"`
	KilledBy   string `json:"killedBy,omitempty"` // timeout | cancel
	StdoutSize int64  `json:"stdoutBytes"`
	StderrSize int64  `json:"stderrBytes"`
	StartedAt  string `json:"startedAt"`
	EnvExtra   int    `json:"envExtraCount"`
	Sandboxed  bool   `json:"sandboxed,omitempty"`
}

func runShellRun(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	command := strings.TrimSpace(strParam(in.Params, "command", ""))
	if command == "" {
		return registry.Output{}, fmt.Errorf("command kosong")
	}

	// Validasi ulang batas numerik: tool bisa dipanggil tanpa gateway.
	timeoutMS := intParam(in.Params, "timeout_ms", shellTimeoutDef)
	if timeoutMS < shellTimeoutMin || timeoutMS > shellTimeoutMax {
		return registry.Output{}, fmt.Errorf("timeout_ms %d di luar rentang %d-%d",
			timeoutMS, shellTimeoutMin, shellTimeoutMax)
	}

	shellName := strParam(in.Params, "shell", "system")
	shellPath, err := resolveShell(shellName)
	if err != nil {
		return registry.Output{}, err
	}

	// cwd: default workdir; non-kosong = path attachment yang SUDAH
	// di-resolve gateway dari himpunan tertutup (nama file/folder yang
	// dilampirkan user) — path literal tidak pernah sampai ke sini.
	cwd := strings.TrimSpace(strParam(in.Params, "cwd", ""))
	if cwd == "" {
		cwd = in.Workdir
	} else if st, err := os.Stat(cwd); err != nil {
		return registry.Output{}, fmt.Errorf("cwd tidak bisa dibaca: %w", err)
	} else if !st.IsDir() {
		return registry.Output{}, fmt.Errorf("cwd %s bukan folder", filepath.Base(cwd))
	}

	// Environment bersih (PLAN/11 §2.3): shell tidak mewarisi kredensial
	// API atau token provider milik proses aplikasi.
	env, envCount, err := buildShellEnv(strParam(in.Params, "env", ""))
	if err != nil {
		return registry.Output{}, err
	}

	// Klasifikasi tetap dicatat walau tool dipanggil langsung tanpa
	// gateway (dev mode / test), sehingga jejaknya tetap ada.
	verdict := shellrisk.Classify(command)
	ev.Log("info", fmt.Sprintf("risk=%s (%s)", verdict.Level, verdict.Reason))
	if verdict.NeedsApproval() {
		ev.Log("warn", "perintah berisiko tinggi dijalankan tanpa konfirmasi gateway (direct call, bukan jalur produksi)")
	}
	ev.Log("info", "cwd: "+cwd)
	ev.Log("info", "$ "+command)

	cmd, err := newShellCommand(shellPath, shellName, command, cwd, env)
	if err != nil {
		return registry.Output{}, err
	}
	setProcessGroup(cmd)

	// Kontainmen (proctree sandbox): policy datang dari gateway sebagai
	// Extra["sandbox_policy"] (scope guard proyek) — dipasang SEBELUM
	// cmd.Start() supaya wrapper/seccomp ikut proses anak. Tanpa policy
	// (dev/test/percakapan umum) perilaku tetap seperti dulu.
	policy, sandboxRequested := in.Extra["sandbox_policy"].(proctree.Policy)
	sandboxNotes := []string{}
	sandboxed := false
	if sandboxRequested && policy.Enabled() {
		if len(policy.ReadOnlyPaths) == 0 && len(policy.ReadWritePaths) == 0 {
			policy.ReadOnlyPaths = proctree.DefaultReadOnlyPaths()
			policy.ReadWritePaths = proctree.DefaultReadWritePaths(cwd, in.Workdir)
		}
		notes, applied := proctree.ApplySandbox(cmd, policy)
		sandboxNotes = append(sandboxNotes, notes...)
		sandboxed = applied
		if applied {
			ev.Log("info", "sandbox: kontainmen aktif (scope guard proyek)")
		} else {
			ev.Log("warn", "sandbox: policy diminta tetapi tidak diterapkan")
		}
	}

	stdoutPath := filepath.Join(in.Workdir, "stdout.txt")
	stderrPath := filepath.Join(in.Workdir, "stderr.txt")
	outFile, err := os.Create(stdoutPath)
	if err != nil {
		return registry.Output{}, err
	}
	defer outFile.Close()
	errFile, err := os.Create(stderrPath)
	if err != nil {
		return registry.Output{}, err
	}
	defer errFile.Close()

	// Streaming: stdout/stderr masuk live ke task log supaya user melihat
	// progres tanpa membuka file (PLAN/11 §4).
	//
	// WAJIB dipasang SEBELUM cmd.Start(): os/exec membaca c.Stdout saat
	// Start untuk membuat pipe + goroutine salin. Kalau diisi setelah
	// Start, pipe tidak pernah dibuat dan output child hilang total
	// (langsung ke /dev/null).
	//
	// Pakai io.MultiWriter, bukan StdoutPipe: cmd.Wait() MENUNGGU
	// goroutine salin internal selesai, jadi setelah Wait file dijamin
	// lengkap tanpa race sendiri.
	//
	// Urutan penting: file dulu (artifact tidak boleh hilang), lalu
	// counter, lalu log (paling lambat).
	outCount := &countingWriter{}
	errCount := &countingWriter{}
	outLines := &lineSplitter{limit: shellLogLineLimit, onLine: func(l string) { ev.Log("info", l) }}
	errLines := &lineSplitter{limit: shellLogLineLimit, onLine: func(l string) { ev.Log("error", l) }}
	cmd.Stdout = io.MultiWriter(outFile, outCount, outLines)
	cmd.Stderr = io.MultiWriter(errFile, errCount, errLines)

	started := time.Now()
	if err := cmd.Start(); err != nil {
		return registry.Output{}, fmt.Errorf("gagal menjalankan perintah: %w", err)
	}

	// Job Object (Windows) harus dibuat SESUDAH Start; Unix sudah siap
	// karena setProcessGroup dipasang sebelum Start.
	tree, treeErr := newProcessTree(cmd)
	if treeErr != nil {
		ev.Log("warn", "process-tree management gagal: "+treeErr.Error())
	}
	defer tree.Release()

	// Cancel / timeout: bunuh SELURUH pohon proses, bukan hanya proses
	// langsung. Tanpa ini `sh -c "... &"` meninggalkan anak hidup.
	killedBy := ""
	var killOnce sync.Once
	killTree := func(why string) {
		killOnce.Do(func() {
			killedBy = why
			ev.Log("warn", "membunuh process tree ("+why+")")
			if treeErr == nil {
				if err := tree.Kill(); err != nil {
					ev.Log("error", "kill process tree: "+err.Error())
				}
			} else if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		})
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	timer := time.NewTimer(time.Duration(timeoutMS) * time.Millisecond)
	defer timer.Stop()

	var waitErr error
	select {
	case waitErr = <-done:
	case <-timer.C:
		killTree("timeout")
		waitErr = <-done // tunggu proses benar-benar selesai
	case <-ctx.Done():
		killTree("cancel")
		waitErr = <-done
	}
	duration := time.Since(started)

	// cmd.Wait() sudah menunggu goroutine salin selesai, jadi stdout.txt
	// dan stderr.txt lengkap di sini. Cukup keluarkan sisa baris parsial.
	outLines.flush()
	errLines.flush()

	exitCode := exitCodeOf(cmd, waitErr)
	ev.Progress(1, 1)
	outBytes, errBytes := outCount.n, errCount.n

	meta := shellMeta{
		Command: command, Shell: shellName, Resolved: shellPath, Cwd: cwd,
		ExitCode: exitCode, DurationMS: duration.Milliseconds(),
		RiskLevel: string(verdict.Level), RiskReason: verdict.Reason,
		Killed: killedBy != "", KilledBy: killedBy,
		StdoutSize: outBytes, StderrSize: errBytes,
		StartedAt: started.UTC().Format(time.RFC3339), EnvExtra: envCount,
		Sandboxed: sandboxed,
	}
	if b, err := json.MarshalIndent(meta, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "command.meta.json"), append(b, '\n'), 0o644); err != nil {
			ev.Log("error", "gagal menulis command.meta.json: "+err.Error())
		}
	}

	ev.Log("info", fmt.Sprintf("exit=%d duration=%dms", exitCode, duration.Milliseconds()))

	// Exit code non-nol BUKAN kegagalan tool: `grep` yang tidak menemukan
	// apa pun, atau `curl` ke host mati, adalah hasil yang sah dan harus
	// dilaporkan lewat counter — bukan lewat error tool.
	counters := map[string]int64{
		"exit_code":    int64(exitCode),
		"duration_ms":  duration.Milliseconds(),
		"stdout_bytes": outBytes,
		"stderr_bytes": errBytes,
	}
	samples := []string{
		fmt.Sprintf("exit=%d duration=%dms risk=%s", exitCode, duration.Milliseconds(), verdict.Level),
	}
	sandboxNote := "shell_run bukan sandbox: perintah berjalan dengan hak akses user yang menjalankan aplikasi"
	if sandboxed {
		sandboxNote = "shell_run berjalan di sandbox proctree (kontainmen kernel + egress allowlist scope proyek)"
	}
	notes := []string{
		sandboxNote,
		fmt.Sprintf("klasifikasi risiko=%s (%s)", verdict.Level, verdict.Reason),
	}
	notes = append(notes, sandboxNotes...)
	if killedBy != "" {
		notes = append(notes, "proses dihentikan oleh "+killedBy)
	}
	if outLines.dropped || errLines.dropped {
		notes = append(notes, fmt.Sprintf(
			"log task dipangkas pada %d baris per stream (bukan di artifact)", shellLogLineLimit))
	}
	notes = append(notes, "stdout lengkap ada di artifact stdout.txt")

	// Tail output ke summary — dulu model buta terhadap hasil perintah
	// (hanya byte count + "baca artifact", padahal artifact tidak bisa
	// dibaca model). Tail terakhir 4KB per stream, truncation diakui.
	const tailCap = 4 * 1024
	stdoutTail, outCut := tailFileForSummary(stdoutPath, tailCap)
	stderrTail, errCut := tailFileForSummary(stderrPath, tailCap)
	summary := map[string]any{
		"tool":      "shell_run",
		"exit_code": exitCode,
	}
	if stdoutTail != "" {
		summary["stdout_tail"] = stdoutTail
	}
	if stderrTail != "" {
		summary["stderr_tail"] = stderrTail
	}
	if outCut || errCut {
		summary["tail_truncated"] = true
		notes = append(notes, "tail output dipotong pada 4KB per stream — selengkapnya di artifact")
	}

	// Counter lewat emitter: finalize menimpa Summary.Counters dengan snapshot
	// emitter (taskmgr), jadi nilai Summary saja hilang di produksi. Satu task
	// = satu perintah, jadi add-satu-kali = nilai akhir.
	for k, v := range counters {
		ev.Counter(k, v)
	}
	refs := []registry.ArtifactRef{
		{Name: "stdout.txt", Kind: "text", SizeBytes: outBytes},
		{Name: "stderr.txt", Kind: "text", SizeBytes: errBytes},
		{Name: "command.meta.json", Kind: "json"},
	}
	return registry.Output{
		Summary:   registry.SummarySpec{Tool: "shell_run", Counters: counters, Samples: samples, Notes: notes, Fields: summary},
		Artifacts: refs,
	}, nil
}

// tailFileForSummary membaca TAIL terakhir file (maks cap byte) tanpa
// memuat seluruh file; dipakai untuk mengekspos stdout/stderr ke model.
// Mengembalikan isi ("" bila kosong) + apakah terpotong.
func tailFileForSummary(path string, cap int) (string, bool) {
	st, err := os.Stat(path)
	if err != nil || st.Size() == 0 {
		return "", false
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	offset := int64(0)
	cut := st.Size() > int64(cap)
	if cut {
		offset = st.Size() - int64(cap)
	}
	buf := make([]byte, cap)
	n, _ := f.ReadAt(buf, offset)
	buf = buf[:n]
	// Buang baris pertama yang mungkin terpotong di tengah.
	if cut {
		if i := bytes.IndexByte(buf, '\n'); i >= 0 && i < len(buf)-1 {
			buf = buf[i+1:]
		}
	}
	out := strings.TrimRight(string(buf), "\n")
	if len(out) == 0 {
		return "", cut
	}
	return out, cut
}

// newShellCommand merakit *exec.Cmd sesuai dialek shell. Cancel ditangani
// manual (bukan CommandContext) supaya kita bisa membunuh process tree.
//
// Dialek ditentukan dari nama binary yang BENAR-BENAR dijalankan (basename
// path), bukan hanya enum `name`: shell="system" di Windows me-resolve ke
// ComSpec (cmd.exe) — kalau dialeknya dari enum, cmd.exe menerima `-c`
// dan jatuh ke mode interaktif (command diabaikan). Nama binary lebih
// otoritatif; enum dipakai sebagai fallback untuk path tak lazim.
func newShellCommand(path, name, command, cwd string, env []string) (*exec.Cmd, error) {
	var args []string
	switch shellDialect(path, name) {
	case "powershell":
		args = []string{"-NoProfile", "-NonInteractive", "-Command", command}
	case "cmd":
		args = []string{"/c", command}
	default: // system | sh | bash | zsh
		args = []string{"-c", command}
	}
	cmd := exec.Command(path, args...)
	cmd.Dir = cwd
	cmd.Env = env
	return cmd, nil
}

// shellDialect menentukan dialek dari basename binary (cmd.exe → cmd,
// powershell.exe/pwsh.exe → powershell), fallback ke enum name.
func shellDialect(path, name string) string {
	switch strings.ToLower(shellBase(path)) {
	case "cmd.exe", "cmd":
		return "cmd"
	case "powershell.exe", "powershell", "pwsh.exe", "pwsh":
		return "powershell"
	}
	switch name {
	case "powershell":
		return "powershell"
	case "cmd":
		return "cmd"
	}
	return "sh"
}

// shellBase mengambil komponen terakhir path dengan pemisah '/' maupun
// '\' — path Windows bisa muncul di platform mana pun (test lintas-OS,
// ComSpec yang di-set aneh), dan filepath.Base hanya mengenal pemisah
// platform-nya sendiri.
func shellBase(path string) string {
	if i := strings.LastIndexAny(path, `/\`); i >= 0 {
		return path[i+1:]
	}
	return path
}

// countingWriter menghitung byte asli yang ditulis child process.
type countingWriter struct{ n int64 }

func (c *countingWriter) Write(p []byte) (int, error) {
	c.n += int64(len(p))
	return len(p), nil
}

// lineSplitter memecah stream byte menjadi baris lengkap lalu memanggil
// onLine. Partial line ditahan di buffer sampai baris berikutnya atau
// flush() dipanggil.
//
// limit membatasi berapa baris yang diteruskan ke task log. Command yang
// menambah 1 juta baris tidak boleh menghabiskan RAM untuk log — output
// penuhnya tetap ada di artifact, yang dicatat sebagai catatan.
type lineSplitter struct {
	buf     []byte
	limit   int
	count   int
	dropped bool
	onLine  func(string)
}

func (l *lineSplitter) Write(p []byte) (int, error) {
	l.buf = append(l.buf, p...)
	for {
		i := bytes.IndexByte(l.buf, '\n')
		if i < 0 {
			break
		}
		l.emit(l.buf[:i])
		l.buf = l.buf[i+1:]
	}
	return len(p), nil
}

// flush mengeluarkan sisa buffer sebagai satu baris terakhir.
func (l *lineSplitter) flush() {
	if len(l.buf) > 0 {
		l.emit(l.buf)
		l.buf = nil
	}
}

func (l *lineSplitter) emit(b []byte) {
	if l.limit > 0 && l.count >= l.limit {
		l.dropped = true
		return
	}
	l.count++
	// Batas 2048 juga 적용 di emitter; tapi potong di sini supaya string
	// tidak dialokasikan besar hanya untuk dibuang lagi.
	if len(b) > 2048 {
		b = b[:2048]
	}
	l.onLine(string(b))
}

// exitCodeOf mengekstrak exit code; -1 bila proses tidak pernah selesai
// normal (mis. dibunuh sinyal).
func exitCodeOf(cmd *exec.Cmd, _ error) int {
	if cmd != nil && cmd.ProcessState != nil {
		return cmd.ProcessState.ExitCode()
	}
	return -1
}

// resolveShell memetakan enum shell → path binary yang dijalankan.
func resolveShell(name string) (string, error) {
	switch name {
	case "", "system":
		if runtime.GOOS == "windows" {
			if comspec := os.Getenv("ComSpec"); comspec != "" {
				return comspec, nil
			}
			return "cmd.exe", nil
		}
		return "/bin/sh", nil
	case "sh", "bash", "zsh":
		return defaultLookPath(name)
	case "powershell":
		return defaultLookPath("powershell")
	case "cmd":
		return defaultLookPath("cmd")
	default:
		return "", fmt.Errorf("shell %q tidak dikenal", name)
	}
}

// envAllowlist = variabel yang boleh diwarisi ke shell. Sengaja sedikit:
// shell tidak boleh mewarisi kredensial API atau token provider milik
// proses aplikasi (PLAN/11 §2.3).
var envAllowlist = []string{
	"PATH", "HOME", "USER", "LOGNAME", "SHELL", "TMPDIR", "TEMP", "TMP",
	"LANG", "LC_ALL", "TERM", "TZ", "HOSTNAME",
	"SystemRoot", "COMSPEC", "PATHEXT", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "ProgramFiles",
}

// buildShellEnv menyusun environment bersih + variabel tambahan dari
// param `env` (format KEY=VALUE per baris).
func buildShellEnv(extra string) ([]string, int, error) {
	env := make([]string, 0, len(envAllowlist)+8)
	for _, k := range envAllowlist {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	count := 0
	for _, line := range strings.Split(extra, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, _, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			return nil, 0, fmt.Errorf("baris env %q harus format KEY=VALUE", line)
		}
		if strings.ContainsAny(key, " \t") {
			return nil, 0, fmt.Errorf("nama variabel env tidak valid: %q", key)
		}
		env = append(env, line)
		count++
	}
	return env, count, nil
}
