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
	"strings"
	"testing"

	"agent1337/internal/registry"
)

// fakeBinary menulis script eksekusi-able ke folder test dan mengembalikan
// PATH yang menunjuknya lebih dulu.
func fakeBinary(t *testing.T, name, body string) (binPath, newPATH string) {
	t.Helper()
	dir := t.TempDir()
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
	if err := RequireBinaries("wrapper_probe", "sh"); err != nil {
		t.Errorf("sh pasti ada di PATH: %v", err)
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
	if len(ev.rows) != 1 || ev.rows[0].Target != dir {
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
