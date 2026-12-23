package gateway

// Paritas binary wrapper (ticket #64): wrapper adalah tool registry
// biasa — melewati jalur yang sama dengan tool native: redirect
// native-first, scope guard proyek, gate persetujuan, audit, dan
// penegakan deklarasi Binaries di gateway (Run fixture sengaja TIDAK
// memanggil RequireBinaries — kalau penegakan terpusat bocor, test di
// sini merah). Tidak ada jalur samping.

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"agent1337/internal/registry"
	"agent1337/internal/testutil"
	"agent1337/internal/tools"
)

var wrapperOnce sync.Once

// makeWrapperRun membangun Run fixture wrapper: TANPA RequireBinaries
// (penegakan deklarasi adalah tugas gateway), parsing baris "h,state"
// menjadi Row.
func makeWrapperRun(name string) registry.RunFunc {
	return func(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
		n, err := tools.RunWrapped(ctx, ev, in.Workdir, name, nil,
			func(line string) (registry.Row, bool) {
				parts := strings.SplitN(line, ",", 2)
				if len(parts) != 2 {
					return registry.Row{}, false
				}
				return registry.Row{Target: parts[0], State: parts[1]}, true
			})
		status := "ok"
		if err != nil {
			status = "failed"
		}
		return registry.Output{Summary: registry.SummarySpec{
			Tool: name, Status: status,
			Counters: map[string]int64{"rows": int64(n)},
		}}, err
	}
}

func wrapperManifest(name, binary string, risk registry.Risk, kind registry.Kind, nf func(map[string]any) registry.NativeFirstVerdict) *registry.Tool {
	return &registry.Tool{
		Name:        name,
		Version:     "0.0.1",
		Category:    "utility",
		Kind:        kind,
		Description: "fixture binary wrapper (" + name + ")",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Description: "target"},
		},
		RiskLevel:   risk,
		Binaries:    []string{binary},
		NativeFirst: nf,
		Run:         makeWrapperRun(binary),
	}
}

// registerWrapperFixtures memasang tiga fixture wrapper.
func registerWrapperFixtures() {
	wrapperOnce.Do(func() {
		registry.Register(wrapperManifest("wrapper_probe", "wrapper_probe_bin",
			registry.RiskLow, registry.KindUtility, tools.SiblingNativeFirst("port_scan")))
		registry.Register(wrapperManifest("wrapper_raw_probe", "wrapper_raw_probe_bin",
			registry.RiskLow, registry.KindUtility, nil))
		registry.Register(wrapperManifest("wrapper_gate_probe", "wrapper_gate_probe_bin",
			registry.RiskHigh, registry.KindUtility, nil))
		registry.Register(wrapperManifest("wrapper_rows_probe", "wrapper_rows_probe_bin",
			registry.RiskLow, registry.KindScanner, nil))
	})
}

// fakeWrapperBinary menulis script eksekusi-able dan menumbuhkan PATH.
// Di Windows dibuat .bat agar dapat dieksekusi oleh exec.Command/cmd.exe.
func fakeWrapperBinary(t *testing.T, name, body string) {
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
				if idx := strings.Index(rest, ">"); idx >= 0 {
					msg := strings.TrimSpace(rest[:idx])
					redir := strings.TrimSpace(rest[idx:])
					msg = strings.Trim(msg, "'\"")
					b.WriteString("echo " + msg + " " + redir + "\r\n")
				} else {
					msg := strings.Trim(rest, "'\"")
					b.WriteString("echo " + msg + "\r\n")
				}
			} else if strings.HasPrefix(line, "cp ") {
				b.WriteString("copy /y %2 list-copy.txt >nul 2>&1\r\n")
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
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		return
	}

	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatalf("tulis fake binary: %v", err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestWrapperSteeredToNativeSibling(t *testing.T) {
	registerWrapperFixtures()
	registerPortScan()
	g, _ := newTestGatewayDir(t)
	ctx := context.Background()
	conv, err := g.db.CreateConversation(ctx, "wrapper-sibling", "ws_guard")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	saveGuardScope(t, g.db, "ws_guard", true)

	res := g.Execute(ctx, "wrapper_probe", map[string]any{"targets": "example.com"}, conv.ID, nil)
	if res.Status != "rejected" {
		t.Fatalf("status = %s, ingin rejected (diarahkan ke saudara native)", res.Status)
	}
	if !strings.Contains(res.Error, "port_scan") {
		t.Errorf("redirect harus menyebut saudara native: %s", res.Error)
	}
}

func TestWrapperScopeGuardApplies(t *testing.T) {
	registerWrapperFixtures()
	g, _ := newTestGatewayDir(t)
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "wrapper-scope", "ws_guard")
	saveGuardScope(t, g.db, "ws_guard", true)

	res := g.Execute(ctx, "wrapper_raw_probe", map[string]any{"targets": "scanme.nmap.org"}, conv.ID, nil)
	if res.Status != "rejected" || !strings.Contains(res.Error, "scope") {
		t.Fatalf("scope guard harus menjangkau wrapper: %+v", res)
	}
}

func TestWrapperMissingBinaryRejectedByGateway(t *testing.T) {
	registerWrapperFixtures()
	g, dir := newTestGatewayDir(t)
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "wrapper-binary", "")

	// Run fixture tidak memanggil RequireBinaries — gateway yang
	// menegakkan deklarasi Binaries, dan penolakannya teraudit.
	res := g.Execute(ctx, "wrapper_raw_probe", map[string]any{"targets": "127.0.0.1"}, conv.ID, nil)
	if res.Status != "rejected" {
		t.Fatalf("status = %s, ingin rejected (binary tidak terpasang)", res.Status)
	}
	if !strings.Contains(res.Error, "wrapper_raw_probe_bin") {
		t.Errorf("penolakan harus menyebut binary yang kurang: %s", res.Error)
	}
	if res.TaskID != "" {
		t.Errorf("tidak boleh ada task untuk panggilan ditolak: %s", res.TaskID)
	}
	if !testutil.AuditHasEvent(t, dir, "tool.reject") {
		t.Error("penolakan missing-binary harus teraudit (tool.reject)")
	}
}

func TestWrapperParksForApprovalLikeNativeTools(t *testing.T) {
	registerWrapperFixtures()
	// Binary harus ADA untuk sampai ke gate: presence adalah precondition
	// (tidak ada minta persetujuan untuk run yang mustahil), gate adalah
	// keputusan. Yang dibuktikan di sini: wrapper ber-gate persis seperti
	// tool native berisiko tinggi.
	fakeWrapperBinary(t, "wrapper_gate_probe_bin", "echo ignored\n")
	g, _ := newTestGatewayDir(t)
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "wrapper-gate", "")

	res := g.Execute(ctx, "wrapper_gate_probe", nil, conv.ID, nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %s, ingin pending_confirmation — wrapper ber-gate seperti tool native", res.Status)
	}
}

func TestWrapperRowsLandInTaskResults(t *testing.T) {
	registerWrapperFixtures()
	// Binary fixture: tulis marker berisi CWD-nya ke folder kerja, lalu
	// cetak satu baris hasil — bukti rows masuk task_results DAN binary
	// jalan di dalam workdir task, bukan CWD aplikasi.
	fakeWrapperBinary(t, "wrapper_rows_probe_bin", `pwd > marker.txt
echo "host9,open"
`)
	g, _ := newTestGatewayDir(t)
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "wrapper-rows", "")

	res := g.Execute(ctx, "wrapper_rows_probe", map[string]any{"targets": "127.0.0.1"}, conv.ID, nil)
	if res.Status != "ok" || res.TaskID == "" {
		t.Fatalf("task wrapper gagal dibuat: %+v", res)
	}
	deadline := time.Now().Add(20 * time.Second)
	terminal := false
	for time.Now().Before(deadline) {
		task, ok := g.tasks.Get(res.TaskID)
		if ok && task.GetStatus().Terminal() {
			terminal = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !terminal {
		t.Fatal("task wrapper tidak terminal")
	}

	rows, err := g.db.QueryContext(ctx,
		`SELECT target, state FROM task_results WHERE task_id = ?`, res.TaskID)
	if err != nil {
		t.Fatalf("query task_results: %v", err)
	}
	defer rows.Close()
	var sawResult bool
	for rows.Next() {
		var target, state string
		if err := rows.Scan(&target, &state); err != nil {
			t.Fatalf("scan: %v", err)
		}
		if target == "host9" && state == "open" {
			sawResult = true
		}
	}
	if !sawResult {
		t.Error("baris hasil binary tidak masuk task_results")
	}

	// Workdir: marker ditulis binary via CWD-nya — harus berada di dalam
	// folder task (bukan CWD aplikasi; kebocoran crawl-report.jsonl adalah
	// pelajaran yang sama). Workdir DB bisa masih bentuk .tmp (finalize
	// me-rename setelahnya) — kedua bentuk diterima, CWD lain bocor.
	task, err := g.db.GetTask(ctx, res.TaskID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	final := strings.TrimSuffix(task.Workdir, ".tmp")
	marker := filepath.Join(final, "marker.txt")
	raw, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("marker tidak ada di workdir task (%s): %v", marker, err)
	}
	cwd := strings.TrimSpace(string(raw))
	cwdFinal := strings.TrimSuffix(cwd, ".tmp")
	evalCwd, err := filepath.EvalSymlinks(cwdFinal)
	if err != nil {
		evalCwd = cwdFinal
	}
	evalFinal, err := filepath.EvalSymlinks(final)
	if err != nil {
		evalFinal = final
	}
	evalTemp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		evalTemp = os.TempDir()
	}

	matched := strings.EqualFold(filepath.Clean(evalCwd), filepath.Clean(evalFinal))

	if !strings.HasPrefix(strings.ToLower(evalCwd), strings.ToLower(evalTemp)) || !matched {
		t.Errorf("binary jalan di %q (eval %q), workdir task %q (eval %q)", cwd, evalCwd, task.Workdir, evalFinal)
	}
}
