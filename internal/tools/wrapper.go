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

// stderrTailMax membatasi ekor stderr yang ikut ke error — stderr
// runaway (progress bar dll.) tidak boleh membesungkan konteks model.
const stderrTailMax = 2048

// RequireBinaries memastikan seluruh program eksternal tool ada di PATH.
// Error menyebut nama yang kurang DAN nama tool-nya — kegagalan yang
// bisa ditindaklanjuti operator, bukan tebakan model.
func RequireBinaries(tool string, names ...string) error {
	var missing []string
	for _, n := range names {
		if n == "" {
			continue
		}
		if _, err := exec.LookPath(n); err != nil {
			missing = append(missing, n)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf("binary tidak terpasang: %s — instal dulu untuk memakai %s (keputusan operator, bukan tugas model)",
		strings.Join(missing, ", "), tool)
}

// RunWrapped menjalankan binary eksternal dan menyalurkan stdout-nya
// baris-per-baris ke parse: kembalian true ditulis sebagai Row ke
// emitter. Stderr binary mengalir ke ev.Log per baris (jejak task,
// bukan konteks model) dan ekornya ikut ke error saat exit non-zero.
// Kembalian pertama = jumlah Row yang diterima; exit non-zero tetap
// mengembalikan baris yang sudah terkumpul — scan sebagian tetap
// berharga untuk wrapper yang menemukan hasil sebelum gagal.
func RunWrapped(ctx context.Context, ev registry.Emitter, name string, args []string, parse func(line string) (registry.Row, bool)) (int, error) {
	cmd := exec.CommandContext(ctx, name, args...)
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
			if len(tail) > stderrTailMax/64 {
				tail = tail[len(tail)-stderrTailMax/64:]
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

	waitErr := cmd.Wait()
	<-errDone
	if ctx.Err() != nil {
		return n, ctx.Err()
	}
	if waitErr != nil {
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			stderr := strings.Join(tail, " | ")
			if len(stderr) > stderrTailMax {
				stderr = stderr[len(stderr)-stderrTailMax:]
			}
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
