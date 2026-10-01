package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"agent1337/internal/agent"
	"agent1337/internal/audit"
	"agent1337/internal/gateway"
	"agent1337/internal/llm"
	"agent1337/internal/registry"
	"agent1337/internal/secrets"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
	"agent1337/internal/tools"
)

// TestE2EMultiToolChain menjalankan alur end-to-end terhadap server
// test lokal, memakai jalur produksi penuh (bridge → gateway → taskmgr →
// tools → store → agent) tanpa GUI. Menggantikan testcontainers:
// server HTTP/SSH dummy di loopback (PLAN/08 §5.3, scope CI = 127.0.0.0/8).
func TestE2EMultiToolChain(t *testing.T) {
	// ---- server test lokal ----
	httpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "XSRF-TOKEN", Value: "t"})
		http.SetCookie(w, &http.Cookie{Name: "laravel_session", Value: "s"})
		fmt.Fprint(w, "<html><head><title>E2E App</title></head><body>ok</body></html>")
	}))
	defer httpSrv.Close()

	sshLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen ssh: %v", err)
	}
	defer sshLn.Close()
	go func() {
		for {
			c, err := sshLn.Accept()
			if err != nil {
				return
			}
			fmt.Fprint(c, "SSH-2.0-OpenSSH_9.0 E2E\r\n")
			c.Close()
		}
	}()
	sshPort := sshLn.Addr().(*net.TCPAddr).Port
	httpPort := httpSrv.Listener.Addr().(*net.TCPAddr).Port

	// ---- aplikasi ----
	app, db, tasks, gw := newE2EApp(t)
	_ = gw

	// scope CI resmi: 127.0.0.0/8
	if _, err := app.ScopeSave([]string{"127.0.0.0/8"}); err != nil {
		t.Fatalf("ScopeSave: %v", err)
	}

	// 1) discover_hosts (chaining source).
	d1 := app.DevRunTool("discover_hosts", map[string]any{
		"targets": "127.0.0.1", "method": "tcp", "probe_port": sshPort, "timeout_ms": 300,
	})
	if d1.Status != "ok" {
		t.Fatalf("discover = %+v", d1)
	}
	waitTerminal(t, db, d1.TaskID)

	// 2) port_scan disambungkan ke hasil discover lewat task:<id>.
	d2 := app.DevRunTool("port_scan", map[string]any{
		"targets": "task:" + d1.TaskID, "ports": fmt.Sprintf("%d,%d", sshPort, httpPort),
		"timeout_ms": 300,
	})
	if d2.Status != "ok" {
		t.Fatalf("port_scan chain = %+v", d2)
	}
	waitTerminal(t, db, d2.TaskID)
	page, _ := app.TaskResultsPage(d2.TaskID, "open", "", "port", "asc", 0, 10)
	if page.Total != 2 {
		t.Fatalf("port_scan open = %d, want 2 (ssh+http)", page.Total)
	}

	// 3) service_banner pada port SSH (chaining juga).
	d3 := app.DevRunTool("service_banner", map[string]any{
		"targets": "task:" + d1.TaskID, "ports": fmt.Sprintf("%d", sshPort), "timeout_ms": 1000,
	})
	if d3.Status != "ok" {
		t.Fatalf("service_banner = %+v", d3)
	}
	waitTerminal(t, db, d3.TaskID)
	rows, _, _ := db.QueryResultsFiltered(context.Background(), d3.TaskID, store.ResultQuery{})
	if len(rows) != 1 || !strings.Contains(rows[0].Detail, "ssh") {
		t.Fatalf("banner rows = %+v", rows)
	}

	// 4) http_probe → deteksi Laravel via cookie.
	d4 := app.DevRunTool("http_probe", map[string]any{
		"targets": "127.0.0.1", "ports": fmt.Sprintf("%d", httpPort), "timeout_ms": 2000,
	})
	if d4.Status != "ok" {
		t.Fatalf("http_probe = %+v", d4)
	}
	waitTerminal(t, db, d4.TaskID)
	httpRows, _, _ := db.QueryResultsFiltered(context.Background(), d4.TaskID, store.ResultQuery{})
	if len(httpRows) != 1 {
		t.Fatalf("http rows = %+v", httpRows)
	}
	var extra map[string]any
	_ = json.Unmarshal([]byte(httpRows[0].Extra), &extra)
	if extra["framework"] != "Laravel" {
		t.Fatalf("framework = %v, want Laravel (%s)", extra["framework"], httpRows[0].Extra)
	}

	// 5) scope enforcement: target di luar scope ditolak di jalur produksi.
	bad := app.DevRunTool("port_scan", map[string]any{"targets": "8.8.8.8", "ports": "443"})
	if bad.Status != "rejected" || !strings.Contains(bad.Error, "scope") {
		t.Fatalf("out-of-scope = %+v", bad)
	}

	// 6) audit trail lengkap.
	var invokes, rejects int
	_ = db.QueryRow(`SELECT COUNT(*) FROM audit WHERE event='tool.invoke'`).Scan(&invokes)
	_ = db.QueryRow(`SELECT COUNT(*) FROM audit WHERE event='tool.reject'`).Scan(&rejects)
	if invokes < 4 || rejects < 1 {
		t.Fatalf("audit invoke=%d reject=%d", invokes, rejects)
	}
	_ = tasks
}

func waitTerminal(t *testing.T, db *store.DB, taskID string) string {
	t.Helper()
	deadline := time.After(15 * time.Second)
	for {
		row, err := db.GetTask(context.Background(), taskID)
		if err != nil {
			t.Fatalf("GetTask: %v", err)
		}
		switch row.Status {
		case "completed", "completed_with_errors":
			return row.Status
		case "failed", "canceled":
			t.Fatalf("task %s berakhir %s", taskID, row.Status)
		}
		select {
		case <-deadline:
			t.Fatalf("task %s timeout (status %s)", taskID, row.Status)
		case <-time.After(25 * time.Millisecond):
		}
	}
}

var registerAllOnce sync.Once

func registerAllToolsOnce() {
	registerAllOnce.Do(func() {
		registry.Register(tools.DiscoverHosts())
		registry.Register(tools.PortScan())
		registry.Register(tools.HTTPProbe())
		registry.Register(tools.TLSInspect())
		registry.Register(tools.ServiceBanner())
		registry.Register(tools.DNSEnum())
		registry.Register(tools.ReadInput())
		registry.Register(tools.ListResults())
		registry.Register(tools.WorkspaceInfo())
	})
}

func newE2EApp(t *testing.T) (*App, *store.DB, *taskmgr.Manager, *gateway.Gateway) {
	t.Helper()
	workspace := t.TempDir()
	db, err := store.Open(filepath.Join(workspace, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	aud, err := audit.Open(workspace, db, nil)
	if err != nil {
		t.Fatalf("audit.Open: %v", err)
	}
	registerAllToolsOnce()
	tasks := taskmgr.New(db, workspace, nil)
	tasks.Recover()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	tasks.Start(ctx)

	gw := gateway.New(db, aud, tasks, nil)
	gw.SetContext(gateway.ContextProvider{
		WorkspacePath: workspace,
		ScopeList: func() []string {
			entries, _ := db.ListScope(context.Background())
			out := make([]string, 0, len(entries))
			for _, e := range entries {
				out = append(out, e.CIDR)
			}
			return out
		},
	})
	agentRT := agent.New(gw, db, func(context.Context) (*llm.Client, error) {
		return nil, fmt.Errorf("no provider in e2e")
	}, nil, nil)
	app := NewApp(Deps{
		DB: db, Audit: aud, Keychain: secrets.OpenStub(), Workspace: workspace,
		Tasks: tasks, Gateway: gw, Agent: agentRT,
	})
	app.startup(context.Background())
	t.Cleanup(func() {
		cancel()
		tasks.Stop()
		db.Close()
	})
	return app, db, tasks, gw
}
