package tools

// Binary wrapper pattern (ticket #64): mekanisme untuk tool yang
// mendelegasikan eksekusi ke program eksternal milik operator. Dibuktikan
// dengan fixture fake binary — TANPA registry.Register: jumlah tool
// compiled-in dipatok test count_s16, dan pattern ini belum punya tool
// produksi (hash cracking #68, template scan #69 yang memakai).

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

// fakeBinary menulis script eksekusi-able ke folder test dan mengembalikan
// PATH yang menunjuknya lebih dulu. Di Windows dibuat .bat agar dapat
// dieksekusi oleh exec.Command/cmd.exe.
func fakeBinary(t *testing.T, name, body string) (binPath, newPATH string) {
	t.Helper()
	dir := t.TempDir()

	if runtime.GOOS == "windows" {
		useSh := !strings.Contains(body, "pwd") && (strings.Contains(body, "for ") || strings.Contains(body, "case ") || strings.Contains(body, "while ") || strings.Contains(body, "printf"))
		var b strings.Builder
		b.WriteString("@echo off\r\n")

		if useSh {
			shPath := filepath.Join(dir, name+".sh")
			_ = os.WriteFile(shPath, []byte("#!/bin/sh\n"+body), 0o755)

			b.WriteString("set \"SH_EXE=\"\r\n")
			b.WriteString("if exist \"C:\\Program Files\\Git\\bin\\sh.exe\" set \"SH_EXE=C:\\Program Files\\Git\\bin\\sh.exe\"\r\n")
			b.WriteString("if not defined SH_EXE if exist \"C:\\Program Files\\Git\\usr\\bin\\sh.exe\" set \"SH_EXE=C:\\Program Files\\Git\\usr\\bin\\sh.exe\"\r\n")
			b.WriteString("if not defined SH_EXE for %%X in (sh.exe bash.exe) do if not defined SH_EXE set \"SH_EXE=%%~$PATH:X\"\r\n")
			b.WriteString("if defined SH_EXE (\r\n")
			b.WriteString("  for %%D in (\"%SH_EXE%\") do set \"GIT_DIR=%%~dpD\"\r\n")
			b.WriteString("  set \"PATH=%GIT_DIR%;%GIT_DIR%..\\usr\\bin;%GIT_DIR%..\\bin;%PATH%\"\r\n")
			b.WriteString("  \"%SH_EXE%\" \"%~dp0" + name + ".sh\" %*\r\n")
			b.WriteString("  goto end\r\n")
			b.WriteString(")\r\n")
		}

		for _, line := range strings.Split(body, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if strings.HasPrefix(line, "pwd") {
				b.WriteString(strings.Replace(line, "pwd", "cd", 1) + "\r\n")
			} else if strings.HasPrefix(line, "exit ") {
				code := strings.TrimSpace(strings.TrimPrefix(line, "exit "))
				b.WriteString("exit /b " + code + "\r\n")
			} else if strings.HasPrefix(line, "echo ") {
				rest := strings.TrimPrefix(line, "echo ")
				if idx := strings.Index(rest, ">&2"); idx >= 0 {
					msg := strings.TrimSpace(rest[:idx])
					msg = strings.Trim(msg, "'\"")
					b.WriteString("echo " + msg + " 1>&2\r\n")
				} else {
					msg := strings.Trim(rest, "'\"")
					b.WriteString("echo " + msg + "\r\n")
				}
			} else if strings.HasPrefix(line, "cp ") {
				b.WriteString("copy /y %2 list-copy.txt >nul 2>&1\r\n")
			} else if strings.Contains(line, "args.txt") {
				b.WriteString(":arg_loop\r\n")
				b.WriteString("if \"%~1\"==\"\" goto arg_done\r\n")
				b.WriteString("echo %~1 >> args.txt\r\n")
				b.WriteString("shift\r\n")
				b.WriteString("goto arg_loop\r\n")
				b.WriteString(":arg_done\r\n")
			} else {
				b.WriteString(line + "\r\n")
			}
		}

		if useSh {
			b.WriteString(":end\r\n")
		}
		p := filepath.Join(dir, name+".bat")
		if err := os.WriteFile(p, []byte(b.String()), 0o755); err != nil {
			t.Fatalf("tulis fake binary .bat: %v", err)
		}
		_ = os.WriteFile(filepath.Join(dir, name+".cmd"), []byte(b.String()), 0o755)
		_ = os.WriteFile(filepath.Join(dir, name), []byte(b.String()), 0o755)
		return p, dir + string(os.PathListSeparator) + os.Getenv("PATH")
	}

	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatalf("tulis fake binary: %v", err)
	}
	return p, dir + string(os.PathListSeparator) + os.Getenv("PATH")
}

// wrapCollector emitter fixture: menampung Row + log untuk asersi
// (rowCollector sudah dipakai test lain dengan bentuk berbeda).
type wrapCollector struct {
	rows []registry.Row
	logs []string
}

func (c *wrapCollector) Log(level, msg string) { c.logs = append(c.logs, level+": "+msg) }
func (c *wrapCollector) Counter(string, int64) {}
func (c *wrapCollector) Progress(int64, int64) {}
func (c *wrapCollector) Row(r registry.Row)    { c.rows = append(c.rows, r) }

func TestRequireBinariesNamesMissingBinary(t *testing.T) {
	err := RequireBinaries("wrapper_probe", "definitely_not_installed_xyz")
	if err == nil {
		t.Fatal("binary yang tidak ada harus error")
	}
	if !strings.Contains(err.Error(), "definitely_not_installed_xyz") {
		t.Errorf("error harus menyebut nama binary: %v", err)
	}
	if !strings.Contains(err.Error(), "wrapper_probe") {
		t.Errorf("error harus menyebut nama tool: %v", err)
	}
}

func TestRequireBinariesPassesForExistingBinary(t *testing.T) {
	bin := "sh"
	if runtime.GOOS == "windows" {
		bin = "cmd"
	}
	if err := RequireBinaries("wrapper_probe", bin); err != nil {
		t.Errorf("%s pasti ada di PATH: %v", bin, err)
	}
}

func TestRunWrappedParsesRowsFromBinary(t *testing.T) {
	_, path := fakeBinary(t, "wrapper_probe_bin", `
echo "host1,open"
echo "host2,closed"
echo "SKIP ME" >&2
`)
	t.Setenv("PATH", path)

	ev := &wrapCollector{}
	n, err := RunWrapped(context.Background(), ev, "", "wrapper_probe_bin",
		[]string{"--json"},
		func(line string) (registry.Row, bool) {
			parts := strings.SplitN(line, ",", 2)
			if len(parts) != 2 {
				return registry.Row{}, false
			}
			return registry.Row{Target: parts[0], State: parts[1]}, true
		})
	if err != nil {
		t.Fatalf("RunWrapped: %v", err)
	}
	if n != 2 {
		t.Fatalf("rows = %d, ingin 2", n)
	}
	if len(ev.rows) != 2 || ev.rows[0].Target != "host1" || ev.rows[0].State != "open" {
		t.Errorf("rows salah: %+v", ev.rows)
	}
	// Stderr binary tetap sampai ke log, tidak hilang diam-diam.
	found := false
	for _, l := range ev.logs {
		if strings.Contains(l, "SKIP ME") {
			found = true
		}
	}
	if !found {
		t.Errorf("stderr binary harus ke log: %v", ev.logs)
	}
}

func TestRunWrappedRunsInWorkdir(t *testing.T) {
	dir := t.TempDir()
	_, path := fakeBinary(t, "wrapper_probe_bin", "pwd\n")
	t.Setenv("PATH", path)

	ev := &wrapCollector{}
	_, err := RunWrapped(context.Background(), ev, dir, "wrapper_probe_bin", nil,
		func(line string) (registry.Row, bool) {
			return registry.Row{Target: strings.TrimSpace(line)}, true
		})
	if err != nil {
		t.Fatalf("RunWrapped: %v", err)
	}
	// CWD binary = workdir task — artifact tidak pernah muncul di CWD
	// aplikasi (kebocoran crawl-report.jsonl adalah pelajaran di sini).
	if len(ev.rows) != 1 {
		t.Fatalf("binary harus emit 1 row: %+v", ev.rows)
	}
	// Di macOS /var adalah symlink ke /private/var. Evaluasi symlinks sebelum membandingkan path.
	expected, _ := filepath.EvalSymlinks(dir)
	actual, _ := filepath.EvalSymlinks(ev.rows[0].Target)
	if !strings.EqualFold(filepath.Clean(actual), filepath.Clean(expected)) {
		t.Errorf("binary harus jalan di dalam workdir %s: %+v", dir, ev.rows)
	}
}

func TestRunWrappedReportsNonZeroExit(t *testing.T) {
	_, path := fakeBinary(t, "wrapper_probe_bin", `
echo "host1,open"
echo "boom" >&2
exit 3
`)
	t.Setenv("PATH", path)

	ev := &wrapCollector{}
	_, err := RunWrapped(context.Background(), ev, "", "wrapper_probe_bin", nil,
		func(string) (registry.Row, bool) { return registry.Row{}, false })
	if err == nil {
		t.Fatal("exit non-zero harus error")
	}
	var exitErr *BinaryExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("error harus BinaryExitError: %v", err)
	}
	if exitErr.Name != "wrapper_probe_bin" || exitErr.ExitCode != 3 {
		t.Errorf("exit error salah: %+v", exitErr)
	}
	if !strings.Contains(exitErr.Error(), "boom") {
		t.Errorf("error harus memuat stderr binary: %v", exitErr)
	}
}

func TestSiblingNativeFirstRedirectsOnlyWhenRegistered(t *testing.T) {
	hook := SiblingNativeFirst("definitely_not_a_native_tool_xyz")
	if v := hook(nil); v.Match {
		t.Errorf("saudara native yang tidak terdaftar tidak boleh match: %+v", v)
	}

	// Daftarkan saudara untuk skenario positif — registry global test
	// package tools sudah berisi seluruh tool produksi (RegisterAll di
	// nativefirst_wiring_test), jadi port_scan aman dipakai di sini.
	registerAllOnce.Do(RegisterAll)
	hook = SiblingNativeFirst("port_scan")
	v := hook(map[string]any{})
	if !v.Match || v.Tool != "port_scan" {
		t.Fatalf("saudara terdaftar harus diarahkan: %+v", v)
	}
	if v.Binary != "" {
		t.Errorf("pemicu sibling bukan shell command — Binary kosong: %+v", v)
	}
}
