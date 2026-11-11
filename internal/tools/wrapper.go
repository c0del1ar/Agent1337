package tools

// Binary wrapper pattern (ticket #64): helper untuk tool yang
// mendelegasikan eksekusi ke program eksternal milik operator
// (hashcat/john di #68, template engine di #69).
//
// Kontrak wrapper (DESIGN/TOOLS.md §binary-wrapper):
//   - manifest mendeklarasikan registry.Tool.Binaries yang dibutuhkan;
//   - Run DIMULAI dengan RequireBinaries — tanpa binary, gagal dengan
//     pesan yang menyebut nama binary (operator yang instal, bukan model);
//   - output binary diparse jadi registry.Row via RunWrapped — hasil
//     terstruktur, sama dengan tool native (Q9), bukan teks terminal;
//   - wrapper yang menggantikan pemakaian shell langsung mendaftarkan
//     binary-nya via nativefirst.Register dari constructor-nya;
//   - wrapper yang punya saudara native memasang SiblingNativeFirst —
//     model diarahkan ke tool native selama itu terdaftar.
//
// Tidak ada jalur samping: wrapper tetap tool registry biasa yang
// melewati mode, gate, audit, dan scope guard gateway yang sama.

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"agent1337/internal/registry"
)

// BinaryExitError adalah error binary wrapper yang keluar non-zero.
// Stderr diikutkan (ekor, dibatasi) supaya pesan untuk model bisa
// ditindaklanjuti — "exit 1" telanjang tidak memberi tahu apa pun.
type BinaryExitError struct {
	Name     string
	ExitCode int
	Stderr   string
}

func (e *BinaryExitError) Error() string {
	msg := fmt.Sprintf("binary %s keluar dengan code %d", e.Name, e.ExitCode)
	if e.Stderr != "" {
		msg += ": " + e.Stderr
	}
	return msg
}

// stderrTailLines membatasi jumlah baris stderr yang ikut ke error —
// stderr runaway (progress bar dll.) tidak boleh membesungkan konteks
// model. Ekor juga melewati sanitizeDetail sebelum keluar dari tool.
const stderrTailLines = 32

// wrapperEnvAllowlist adalah environment yang diwarisi binary eksternal
// (kebijakan §5, senada dengan MCP stdio + shell_run):
// PATH supaya binary menemukan dependensinya, HOME untuk state
// operator (~/.hashcat, potfile), TERM untuk yang mewarnai output, serta
// variabel sistem Windows (SystemRoot, COMSPEC, PATHEXT) agar subprocess
// Windows dapat berjalan. Kredensial provider tidak bocor ke subprocess.
var wrapperEnvVars = []string{
	"PATH", "HOME", "USER", "LOGNAME", "SHELL", "TMPDIR", "TEMP", "TMP",
	"LANG", "LC_ALL", "TERM", "TZ",
	"SystemRoot", "COMSPEC", "PATHEXT", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "ProgramFiles",
}

func wrapperEnvAllowlist() []string {
	env := make([]string, 0, len(wrapperEnvVars))
	for _, k := range wrapperEnvVars {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// RequireBinaries memastikan seluruh program eksternal tool ada di PATH.
// Entri Tool.Binaries boleh memuat alternatif "hashcat|john" (cukup
// satu). Error menyebut nama yang kurang DAN nama tool-nya — kegagalan
// yang bisa ditindaklanjuti operator, bukan tebakan model. Gateway juga
// menegakkan deklarasi secara terpusat dengan helper yang sama; pemanggilan
// di Run adalah pengaman kedua untuk pemakaian langsung di luar gateway.
func RequireBinaries(tool string, names ...string) error {
	var missing []string
	for _, entry := range names {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		// Entri boleh berisi alternatif "a|b" — cukup SATU yang ada.
		found := false
		for _, alt := range strings.Split(entry, "|") {
			if alt = strings.TrimSpace(alt); alt == "" {
				continue
			}
			if _, err := exec.LookPath(alt); err == nil {
				found = true
				break
			}
		}
		if !found {
			missing = append(missing, entry)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf("binary tidak terpasang: %s — instal minimal satu alternatif untuk memakai %s (keputusan operator, bukan tugas model)",
		strings.Join(missing, ", "), tool)
}

// PickBinary mengembalikan binary pertama dari entri alternatif yang
// ada di PATH — pasangan RequireBinaries untuk engine pilihan ("a|b").
// Kosong bila tidak ada yang terpasang.
func PickBinary(entry string) string {
	for _, alt := range strings.Split(entry, "|") {
		alt = strings.TrimSpace(alt)
		if alt == "" {
			continue
		}
		if _, err := exec.LookPath(alt); err == nil {
			return alt
		}
	}
	return ""
}

// RunWrapped menjalankan binary eksternal DI DALAM workdir task (dir —
// artifact wrapper tidak pernah muncul di luar task folder, senada
// kontrak §2) dan menyalurkan stdout-nya baris-per-baris ke parse:
// kembalian true ditulis sebagai Row ke emitter. Stderr binary mengalir
// ke ev.Log per baris (jejak task, bukan konteks model) dan ekornya —
// sudah disanitasi — ikut ke error saat exit non-zero. Kembalian
// pertama = jumlah Row yang diterima; exit non-zero tetap mengembalikan
// baris yang sudah terkumpul — scan sebagian tetap berharga untuk
// wrapper yang menemukan hasil sebelum gagal.
func RunWrapped(ctx context.Context, ev registry.Emitter, dir, name string, args []string, parse func(line string) (registry.Row, bool)) (int, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = wrapperEnvAllowlist()
	outPipe, err := cmd.StdoutPipe()
	if err != nil {
		return 0, err
	}
	errPipe, err := cmd.StderrPipe()
	if err != nil {
		return 0, err
	}
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("binary %s tidak bisa dijalankan: %w", name, err)
	}

	// Ekor stderr untuk error + jejak log per baris. Goroutine ditunggu
	// setelah Wait: pipe ditutup Wait, scanner goroutine keluar via EOF.
	var tail []string
	errDone := make(chan struct{})
	go func() {
		defer close(errDone)
		sc := bufio.NewScanner(errPipe)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			tail = append(tail, line)
			if len(tail) > stderrTailLines {
				tail = tail[len(tail)-stderrTailLines:]
			}
			ev.Log("warn", "binary "+name+": "+line)
		}
	}()

	n := 0
	sc := bufio.NewScanner(outPipe)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		row, ok := parse(sc.Text())
		if !ok {
			continue
		}
		ev.Row(row)
		n++
	}
	if scErr := sc.Err(); scErr != nil {
		// Jangan diabaikan: baris > buffer berarti output terpotong
		// diam-diam, dan pipe yang tak terkuras bisa menggantung Wait.
		<-errDone
		_ = cmd.Wait()
		return n, fmt.Errorf("binary %s: baca stdout: %w", name, scErr)
	}

	<-errDone
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return n, ctx.Err()
	}
	if waitErr != nil {
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			stderr := sanitizeDetail(strings.Join(tail, " | "))
			return n, &BinaryExitError{Name: name, ExitCode: ee.ExitCode(), Stderr: stderr}
		}
		return n, waitErr
	}
	return n, nil
}

// SiblingNativeFirst membangun hook NativeFirst untuk wrapper yang punya
// saudara native: selama tool native itu terdaftar, panggilan wrapper
// diarahkan ke sana oleh gateway (applyNativeFirst) — model tidak pernah
// memilih jalur hasil yang lebih buruk. Pemicunya bukan shell command,
// jadi Binary sengaja kosong.
func SiblingNativeFirst(sibling string) func(map[string]any) registry.NativeFirstVerdict {
	return func(map[string]any) registry.NativeFirstVerdict {
		if _, ok := registry.Get(sibling); !ok {
			return registry.NativeFirstVerdict{}
		}
		return registry.NativeFirstVerdict{
			Match: true,
			Tool:  sibling,
			Why:   "tool native menutupi pekerjaan yang sama dengan hasil terstruktur",
		}
	}
}
