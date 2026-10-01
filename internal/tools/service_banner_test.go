package tools

import (
	"context"
	"fmt"
	"net"
	"testing"
	"time"

	"agent1337/internal/registry"
)

func TestGrabBannerSSH(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			fmt.Fprint(conn, "SSH-2.0-OpenSSH_8.9p1 Ubuntu-3ubuntu0.1\r\n")
			conn.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port

	em := &collectEmitter{}
	out, err := ServiceBanner().Run(context.Background(), registry.Input{
		TaskID: "t_ban",
		Params: map[string]any{
			"targets":    []string{"127.0.0.1"},
			"ports":      itoa(port),
			"timeout_ms": int64(1000),
		},
		Workdir: t.TempDir(),
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["grabbed"] != 1 {
		t.Fatalf("grabbed = %d", out.Summary.Counters["grabbed"])
	}
	if len(em.rows) != 1 || !contains(em.rows[0].Detail, "ssh") || !contains(em.rows[0].Detail, "8.9p1") {
		t.Fatalf("detail = %+v", em.rows)
	}
}

func TestGrabBannerNoService(t *testing.T) {
	closed := findClosedLoopbackPort(t)
	em := &collectEmitter{}
	out, err := ServiceBanner().Run(context.Background(), registry.Input{
		TaskID: "t_ban2",
		Params: map[string]any{
			"targets":    []string{"127.0.0.1"},
			"ports":      itoa(closed),
			"timeout_ms": int64(500),
		},
		Workdir: t.TempDir(),
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["errors"] != 1 {
		t.Fatalf("errors = %d", out.Summary.Counters["errors"])
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

var _ = time.Second
