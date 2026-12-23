package main

import (
	"context"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"agent1337/internal/store"
	"agent1337/internal/testutil"
)

// TestTaskExportReport: discover → export HTML → pastikan laporan
// memuat data nyata (tool, status, counter, target).
func TestTaskExportReport(t *testing.T) {
	app, db, _, _, _ := newE2EApp(t)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			c, e := ln.Accept()
			if e != nil {
				return
			}
			c.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port

	res := app.DevRunTool("discover_hosts", map[string]any{
		"targets": "127.0.0.1", "method": "tcp", "probe_port": port, "timeout_ms": 300,
	})
	if res.Status != "ok" {
		t.Fatalf("discover = %+v", res)
	}
	testutil.WaitTerminal(t, db, res.TaskID)

	path, err := app.TaskExportReport(res.TaskID)
	if err != nil {
		t.Fatalf("TaskExportReport: %v", err)
	}
	if path == "" {
		t.Fatal("path kosong (dialog tidak tersedia di test — wails runtime)")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	htmlStr := string(data)
	for _, want := range []string{"Discover Hosts", "Summary", "Parameters", "Results", "127.0.0.1", "completed"} {
		if !strings.Contains(htmlStr, want) {
			t.Fatalf("laporan tidak memuat %q", want)
		}
	}
}

// TestConversationExportReport: dua task dalam satu percakapan →
// laporan percakapan memuat keduanya + daftar isi.
func TestConversationExportReport(t *testing.T) {
	app, db, _, _, _ := newE2EApp(t)

	conv, err := app.ConversationCreate("")
	if err != nil {
		t.Fatal(err)
	}

	// Dua task disematkan ke percakapan yang sama (data sintetis cukup
	// untuk uji render; alur run nyata sudah dicover test lain).
	now := time.Now().Unix()
	for _, tool := range []string{"discover_hosts", "port_scan"} {
		if err := db.CreateTask(context.Background(), store.Task{
			ID: "t_conv_" + tool, ConversationID: &conv.ID,
			Tool: tool, ToolVersion: "1.0.0", Status: "completed",
			Params:    `{"targets":["127.0.0.1"]}`,
			Workdir:   t.TempDir(),
			CreatedAt: now, StartedAt: &now, FinishedAt: &now,
		}); err != nil {
			t.Fatal(err)
		}
		if err := db.UpsertCounters(context.Background(), "t_conv_"+tool,
			map[string]int64{"targets": 1}); err != nil {
			t.Fatal(err)
		}
	}

	path, err := app.ConversationExportReport(conv.ID)
	if err != nil {
		t.Fatalf("ConversationExportReport: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	htmlStr := string(data)
	// Purple: nilai deteksi + pastikan matriks ATT&CK muncul.
	_ = htmlStr // dipakai oleh asersi report di bawah via ulang-baca
	if err := db.SetTaskDetection(context.Background(), "t_conv_port_scan", "detected", "alert fired", "RULE-42"); err != nil {
		t.Fatal(err)
	}
	path, err = app.ConversationExportReport(conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	htmlStr = string(data)
	for _, want := range []string{"Detection coverage", "T1046", "detected", "RULE-42", "unrated"} {
		if !strings.Contains(htmlStr, want) {
			t.Fatalf("matriks ATT&CK tidak memuat %q", want)
		}
	}
	for _, want := range []string{"Tasks", "Discover Hosts", "Port Scan", "t_conv_discover_hosts", "t_conv_port_scan"} {
		if !strings.Contains(htmlStr, want) {
			t.Fatalf("laporan percakapan tidak memuat %q", want)
		}
	}
}
