package mcp

import (
	"context"
	"runtime"
	"testing"
	"time"
)

// TestStartupReloadLoadsPersistedConfigAndSkipsDisabled covers the fresh
// process path: a persisted config written by an earlier process is loaded by
// Reload, enabled servers are probed, and disabled servers are never started.
func TestStartupReloadLoadsPersistedConfigAndSkipsDisabled(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)

	writer := New(db, nil)
	if err := writer.Save(ctx, Config{Servers: []ServerConfig{
		fakeServerConfig("healthy"),
		func() ServerConfig {
			cfg := fakeServerConfig("disabled")
			cfg.Enabled = false
			return cfg
		}(),
	}}); err != nil {
		t.Fatalf("save persisted config: %v", err)
	}
	writer.Close()

	fresh := New(db, nil)
	t.Cleanup(fresh.Close)
	if got := len(fresh.Servers()); got != 0 {
		t.Fatalf("fresh manager servers before Reload = %d, want 0", got)
	}

	if err := fresh.Reload(ctx); err != nil {
		t.Fatalf("startup Reload: %v", err)
	}

	servers := fresh.Servers()
	if len(servers) != 2 {
		t.Fatalf("Servers() = %d configs, want 2: %+v", len(servers), servers)
	}
	byName := map[string]ServerConfig{}
	for _, sc := range servers {
		byName[sc.Name] = sc
	}
	if !byName["healthy"].Enabled {
		t.Fatalf("healthy config not loaded enabled: %+v", byName["healthy"])
	}
	if byName["disabled"].Enabled {
		t.Fatalf("disabled config unexpectedly enabled: %+v", byName["disabled"])
	}

	status := map[string]ServerStatus{}
	for _, st := range fresh.Status() {
		status[st.Name] = st
	}
	if st := status["healthy"]; !st.Enabled || st.ToolCount != 4 || st.Err != "" {
		t.Fatalf("healthy status = %+v, want enabled, 4 tools, no error", st)
	}
	if st := status["disabled"]; st.Enabled || st.ToolCount != 0 || st.Err != "" {
		t.Fatalf("disabled status = %+v, want disabled, 0 tools, no error", st)
	}

	tools := fresh.Tools()
	if len(tools) != 4 {
		t.Fatalf("Tools() = %d, want 4 from enabled healthy server only", len(tools))
	}
	for _, tool := range tools {
		if tool.Name == "mcp_disabled__echo" {
			t.Fatal("disabled server was launched/probed")
		}
	}
	fresh.mu.Lock()
	_, disabledStarted := fresh.servers["disabled"]
	fresh.mu.Unlock()
	if disabledStarted {
		t.Fatal("disabled server has a live server handle after Reload")
	}
}

// TestStartupReloadIsolatesFailingServer verifies that one unreachable server
// does not stop another persisted server from loading, and that status/error
// bookkeeping distinguishes the two accurately.
func TestStartupReloadIsolatesFailingServer(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)

	writer := New(db, nil)
	broken := deadConfig("broken")
	broken.Env = map[string]string{"API_TOKEN": "startup-secret-should-stay-redacted"}
	if err := writer.Save(ctx, Config{Servers: []ServerConfig{
		broken,
		fakeServerConfig("healthy"),
	}}); err != nil {
		t.Fatalf("save persisted config: %v", err)
	}
	writer.Close()

	fresh := New(db, nil)
	t.Cleanup(fresh.Close)
	if err := fresh.Reload(ctx); err != nil {
		t.Fatalf("startup Reload: %v", err)
	}

	status := map[string]ServerStatus{}
	for _, st := range fresh.Status() {
		status[st.Name] = st
	}
	healthy := status["healthy"]
	if !healthy.Enabled || healthy.ToolCount != 4 || healthy.Err != "" {
		t.Fatalf("healthy status = %+v, want enabled, 4 tools, no error", healthy)
	}
	failed := status["broken"]
	if !failed.Enabled || failed.ToolCount != 0 || failed.Err == "" {
		t.Fatalf("broken status = %+v, want enabled, 0 tools, error", failed)
	}
	if len(fresh.Tools()) != 4 {
		t.Fatalf("Tools() = %d, want healthy tools preserved", len(fresh.Tools()))
	}
	for _, tool := range fresh.Tools() {
		if tool.Name == "mcp_broken__echo" {
			t.Fatal("failed server leaked tools into cache")
		}
	}
}

// TestRepeatedReloadReusesAndReapsSessions verifies startup/reload does not
// accumulate subprocesses and does not keep stale sessions after config
// changes or a fresh Manager restart.
func TestRepeatedReloadReusesAndReapsSessions(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	cfg := fakeServerConfig("healthy")

	writer := New(db, nil)
	if err := writer.Save(ctx, Config{Servers: []ServerConfig{cfg}}); err != nil {
		t.Fatalf("save persisted config: %v", err)
	}
	writer.Close()

	fresh := New(db, nil)
	t.Cleanup(fresh.Close)
	if err := fresh.Reload(ctx); err != nil {
		t.Fatalf("initial Reload: %v", err)
	}
	firstHandle, firstPID := liveServer(t, fresh, "healthy")

	// A repeated startup reload with unchanged config must reuse the session.
	if err := fresh.Reload(ctx); err != nil {
		t.Fatalf("second Reload: %v", err)
	}
	againHandle, againPID := liveServer(t, fresh, "healthy")
	if againHandle != firstHandle || againPID != firstPID {
		t.Fatalf("unchanged Reload replaced session: handle %p/%p pid %d/%d",
			firstHandle, againHandle, firstPID, againPID)
	}

	// Changing process config must close the old subprocess and create one
	// fresh session, not leave the previous process running.
	changed := cfg
	changed.Env = map[string]string{fakeEnv: "1", "CHANGED": "1"}
	if err := fresh.Save(ctx, Config{Servers: []ServerConfig{changed}}); err != nil {
		t.Fatalf("Save changed config: %v", err)
	}
	secondHandle, secondPID := liveServer(t, fresh, "healthy")
	if secondHandle == firstHandle {
		t.Fatal("changed config reused stale server handle")
	}
	if secondPID == firstPID {
		t.Fatal("changed config reused stale subprocess PID")
	}
	waitProcessDead(t, firstPID)

	// A fresh Manager against the same DB (clean restart) loads persisted
	// config again; closing the previous manager must have reaped its process.
	if err := fresh.Reload(ctx); err != nil {
		t.Fatalf("third Reload: %v", err)
	}
	thirdPID := serverPID(t, fresh, "healthy")
	if thirdPID != secondPID {
		t.Fatalf("unchanged third Reload spawned new PID %d, want %d", thirdPID, secondPID)
	}
	fresh.Close()
	waitProcessDead(t, thirdPID)

	restarted := New(db, nil)
	t.Cleanup(restarted.Close)
	if err := restarted.Reload(ctx); err != nil {
		t.Fatalf("restarted Reload: %v", err)
	}
	if len(restarted.Servers()) != 1 || len(restarted.Tools()) != 4 {
		t.Fatalf("restarted manager not hydrated: servers=%v tools=%d",
			restarted.Servers(), len(restarted.Tools()))
	}
	restartedPID := serverPID(t, restarted, "healthy")
	if restartedPID == thirdPID {
		t.Fatalf("restarted Manager reused dead PID %d", restartedPID)
	}
}

func liveServer(t *testing.T, m *Manager, name string) (*server, int) {
	t.Helper()
	m.mu.Lock()
	s, ok := m.servers[name]
	m.mu.Unlock()
	if !ok {
		t.Fatalf("server %q missing after Reload", name)
	}
	return s, serverPID(t, m, name)
}

func serverPID(t *testing.T, m *Manager, name string) int {
	t.Helper()
	m.mu.Lock()
	s, ok := m.servers[name]
	m.mu.Unlock()
	if !ok {
		t.Fatalf("server %q missing", name)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cmd == nil || s.cmd.Process == nil {
		t.Fatalf("server %q has no live subprocess", name)
	}
	return s.cmd.Process.Pid
}

func waitProcessDead(t *testing.T, pid int) {
	t.Helper()
	if runtime.GOOS == "windows" {
		// processAlive is a no-op on Windows; Job Objects own the process
		// lifecycle there. The handle/PID assertions above still apply.
		return
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("subprocess pid %d still alive after close/reload", pid)
}
