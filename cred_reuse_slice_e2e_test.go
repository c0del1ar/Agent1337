package main

// Vertical slice (ticket #90): bukti lateral essence — SATU kredensial,
// banyak pintu. ssh_access_verify membuktikan akses SSH (leg 1),
// cred_reuse_check membuktikan reuse di dua door HTTP (leg 2). Semua
// parkir dulu (kelas offensive) lalu disetujui. ADR 0004: proof `id`
// tetap; ADR 0003: verifikasi berhenti di proof.

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"

	"testing"

	"agent1337/internal/programs"
	"agent1337/internal/store"
	"golang.org/x/crypto/ssh"
)

// sshSliceFixture server SSH in-process: auth bob/Summer2024! saja,
// exec `id` → "uid=1000(bob)".
func sshSliceFixture(t *testing.T) string {
	t.Helper()
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if c.User() == "bob" && string(pass) == "Summer2024!" {
				return nil, nil
			}
			return nil, fmt.Errorf("denied")
		},
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, _ := ssh.NewSignerFromKey(priv)
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				sconn, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					return
				}
				defer sconn.Conn.Close()
				go ssh.DiscardRequests(reqs)
				for newCh := range chans {
					ch, chReqs, err := newCh.Accept()
					if err != nil {
						continue
					}
					for req := range chReqs {
						if req.Type != "exec" {
							req.Reply(false, nil)
							continue
						}
						req.Reply(true, nil)
						_, _ = ch.Write([]byte("uid=1000(bob) gid=1000(bob)\n"))
						_, _ = ch.SendRequest("exit-status", false, []byte{0, 0, 0, 0})
						ch.CloseWrite()
						ch.Close()
					}
				}
			}(conn)
		}
	}()
	return ln.Addr().String()
}

// fmt import guard untuk file ini.
var _ = fmt.Sprintf

func TestLateralMovementSliceSameCredentialManyDoors(t *testing.T) {
	app, db, _, _, _ := newE2EApp(t)
	ctx := context.Background()

	projRoot := t.TempDir()
	entry, err := app.workspaceAddPath(projRoot)
	if err != nil {
		t.Fatalf("workspaceAddPath: %v", err)
	}
	conv, err := app.ConversationCreate(entry.ID)
	if err != nil {
		t.Fatalf("ConversationCreate: %v", err)
	}
	// Scope memuat SSH fixture + dua reuse door (kelas offensive).
	if _, err := app.ScopeSave(entry.ID, programs.ScopeConfig{
		Guard: true, Platform: "hackerone", Handle: "lab",
		Entries: []programs.ScopeEntry{
			{Kind: programs.KindURL, Value: "http://127.0.0.1", Bounty: true},
		},
	}); err != nil {
		t.Fatalf("ScopeSave: %v", err)
	}

	runAndApprove := func(tool string, args map[string]any, atts []store.Attachment) string {
		res := app.gateway.Execute(ctx, tool, args, conv.ID, atts)
		if res.Status != "pending_confirmation" {
			t.Fatalf("%s status = %s, ingin pending_confirmation", tool, res.Status)
		}
		if err := app.tasks.Approve(res.TaskID); err != nil {
			t.Fatalf("Approve %s: %v", tool, err)
		}
		waitTerminal(t, db, res.TaskID)
		return res.TaskID
	}

	// ============ LEG 1: ssh_access_verify (door SSH) ============
	sshDoor := sshSliceFixture(t)
	useCredsPath := filepath.Join(t.TempDir(), "creds.txt")
	if err := os.WriteFile(useCredsPath, []byte("bob:Summer2024!\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sshTask := runAndApprove("ssh_access_verify", map[string]any{
		"targets": strings.Split(sshDoor, ":")[0],
		"port":    parseSlicePort(sshDoor),
		"creds":   "att:a_ssh1",
	}, []store.Attachment{{
		ID: "a_ssh1", Filename: "creds.txt",
		Path: useCredsPath, Kind: "file", CreatedAt: 1,
	}})

	sshRows, err := db.QueryContext(ctx,
		`SELECT state FROM task_results WHERE task_id = ?`, sshTask)
	if err != nil {
		t.Fatalf("query ssh rows: %v", err)
	}
	defer sshRows.Close()
	sshExploitable := 0
	for sshRows.Next() {
		var state string
		if err := sshRows.Scan(&state); err != nil {
			t.Fatal(err)
		}
		if state == "exploitable" {
			sshExploitable++
		}
	}
	sshRows.Close()
	if sshExploitable != 1 {
		t.Errorf("ssh exploitable = %d, ingin 1", sshExploitable)
	}

	// ============ LEG 2: cred_reuse_check (door HTTP) ============
	// Dua door: /admin terbuka dengan kredensial, /other tertutup.
	doors := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var creds struct {
			User string `json:"u"`
			Pass string `json:"p"`
		}
		_ = json.NewDecoder(r.Body).Decode(&creds)
		// /admin: door yang menerima kredensial; /other: SELALU 401 —
		// door tertutup (kredensial valid tidak berarti akses di sini).
		if r.URL.Path == "/admin" && creds.User == "bob" && creds.Pass == "Summer2024!" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"page":"dashboard"}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(doors.Close)

	reuseCredsPath := filepath.Join(t.TempDir(), "reuse-creds.txt")
	if err := os.WriteFile(reuseCredsPath, []byte("bob:Summer2024!\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	reuseTask := runAndApprove("cred_reuse_check", map[string]any{
		"targets":        doors.URL + "/admin," + doors.URL + "/other",
		"creds":          "att:a_rz1",
		"success_status": int64(200),
	}, []store.Attachment{{
		ID: "a_rz1", Filename: "reuse-creds.txt",
		Path: reuseCredsPath, Kind: "file", CreatedAt: 2,
	}})

	reuseRows, err := db.QueryContext(ctx,
		`SELECT state, target FROM task_results WHERE task_id = ? ORDER BY target`, reuseTask)
	if err != nil {
		t.Fatalf("query reuse rows: %v", err)
	}
	defer reuseRows.Close()
	byDoor := map[string]string{}
	for reuseRows.Next() {
		var state, target string
		if err := reuseRows.Scan(&state, &target); err != nil {
			t.Fatal(err)
		}
		byDoor[target] = state
	}
	if byDoor[doors.URL+"/admin"] != "exploitable" {
		t.Errorf("door /admin = %q, ingin exploitable", byDoor[doors.URL+"/admin"])
	}
	if byDoor[doors.URL+"/other"] != "discovered" {
		t.Errorf("door /other = %q, ingin discovered (tertutup)", byDoor[doors.URL+"/other"])
	}
	_ = filepath.Join
	_ = os.Getenv
}

func parseSlicePort(addr string) int64 {
	_, port, _ := net.SplitHostPort(addr)
	var n int64
	for _, r := range port {
		n = n*10 + int64(r-'0')
	}
	return n
}

func writeSliceCreds(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "creds.txt")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}
