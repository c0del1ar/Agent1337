package tools

// ssh_access_verify (ticket #88): in-process SSH server fixture — auth
// bob/Summer2024! saja, exec `id` mengembalikan output tetap. Semua
// jaringan 127.0.0.1.

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
	"golang.org/x/crypto/ssh"
)

// sshFixture server SSH in-process: auth bob/Summer2024!, exec `id` →
// "uid=1000(bob) gid=1000(bob)". Kembalikan host:port.
func sshFixture(t *testing.T) string {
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
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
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
				// v0.58: NewServerConn mengembalikan 4 nilai.
				sconn, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					return
				}
				defer sconn.Conn.Close()
				go ssh.DiscardRequests(reqs)
				for newCh := range chans {
					if newCh.ChannelType() != "session" {
						newCh.Reject(ssh.UnknownChannelType, "unsupported")
						continue
					}
					ch, chReqs, err := newCh.Accept()
					if err != nil {
						continue
					}
					for req := range chReqs {
						// Payload exec: uint32 len + command string.
						if req.Type != "exec" || len(req.Payload) < 4 || string(req.Payload[4:]) != sshProofCommand {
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

func sshVerifyRun(t *testing.T, door, credsContent string) (registry.Output, *wrapCollector) {
	t.Helper()
	dir := t.TempDir()
	creds := filepath.Join(dir, "creds.txt")
	if err := os.WriteFile(creds, []byte(credsContent), 0o644); err != nil {
		t.Fatal(err)
	}
	// Fixture memberi host:port — pecah: host lewat hostlist, port lewat
	// param (konvensi port_scan).
	host, port, _ := strings.Cut(door, ":")
	ev := &wrapCollector{}
	out, err := SSHAccessVerify().Run(context.Background(), registry.Input{
		TaskID:  "t_ssh",
		Workdir: dir,
		Params: map[string]any{
			"targets":    []string{host},
			"port":       parsePortForTest(port),
			"creds":      creds,
			"timeout_ms": int64(30000),
		},
	}, ev)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return out, ev
}

func parsePortForTest(s string) int64 {
	var n int64
	for _, r := range s {
		if r < '0' || r > '9' {
			return 22
		}
		n = n*10 + int64(r-'0')
	}
	return n
}

func TestSSHAccessVerifyExploitable(t *testing.T) {
	door := sshFixture(t)
	out, ev := sshVerifyRun(t, door, "bob:Summer2024!\n")
	if out.Summary.Counters["exploitable"] != 1 {
		t.Fatalf("exploitable = %d: %v", out.Summary.Counters["exploitable"], out.Summary.Counters)
	}
	if len(ev.rows) != 1 || ev.rows[0].State != "exploitable" {
		t.Fatalf("rows salah: %+v", ev.rows)
	}
	if !strings.Contains(ev.rows[0].Detail, "uid=1000") {
		t.Errorf("proof harus memuat output id: %s", ev.rows[0].Detail)
	}
	var extra map[string]any
	_ = json.Unmarshal([]byte(ev.rows[0].Extra), &extra)
	if extra["technique"] != "T1078.003" {
		t.Errorf("technique = %v, ingin T1078.003", extra["technique"])
	}
}

func TestSSHAccessVerifyWrongPassword(t *testing.T) {
	door := sshFixture(t)
	out, ev := sshVerifyRun(t, door, "bob:WrongPass\n")
	if out.Summary.Counters["discovered"] != 1 || out.Summary.Counters["exploitable"] != 0 {
		t.Fatalf("counter salah: %v", out.Summary.Counters)
	}
	if !strings.Contains(ev.rows[0].Detail, "gagal") {
		t.Errorf("auth gagal harus jujur di detail: %s", ev.rows[0].Detail)
	}
}

func TestSSHAccessVerifyUnreachableNoHang(t *testing.T) {
	// Port pasti kosong: dial gagal cepat (timeout 10s di tool).
	out, _ := sshVerifyRun(t, "127.0.0.1:1", "bob:x\n")
	if out.Summary.Counters["discovered"] != 1 {
		t.Fatalf("unreachable harus discovered, bukan hang: %v", out.Summary.Counters)
	}
}

func TestSSHAccessVerifyProofCommandNotAParam(t *testing.T) {
	// ADR 0004: proof command konstanta — manifest tidak punya param untuknya.
	for _, p := range SSHAccessVerify().Params {
		if strings.Contains(strings.ToLower(p.Name), "command") || strings.Contains(strings.ToLower(p.Name), "proof") {
			t.Errorf("proof command tidak boleh jadi parameter: %s", p.Name)
		}
	}
}

func FuzzSSHCredLines(f *testing.F) {
	// Checklist §6.4: file kredensial adalah teks tak terpercaya.
	f.Add("bob:Summer2024!\nalice:x\n")
	f.Add(":::\n:nopass\n")
	f.Fuzz(func(t *testing.T, content string) {
		_ = parseSSHCredLines(content)
	})
}

func TestSSHAccessVerifyIPv6Loopback(t *testing.T) {
	// Checklist §6.4: target IPv6 loopback — fixture bind dual-stack.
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
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("tcp6 tidak tersedia: %v", err)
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
						_, _ = ch.Write([]byte("uid=1000(bob)\n"))
						_, _ = ch.SendRequest("exit-status", false, []byte{0, 0, 0, 0})
						ch.CloseWrite()
						ch.Close()
					}
				}
			}(conn)
		}
	}()

	dir := t.TempDir()
	creds := filepath.Join(dir, "creds.txt")
	os.WriteFile(creds, []byte("bob:Summer2024!\n"), 0o644)
	ev := &wrapCollector{}
	out, err := SSHAccessVerify().Run(context.Background(), registry.Input{
		TaskID:  "t_ssh6",
		Workdir: dir,
		Params: map[string]any{
			"targets":    []string{"::1"},
			"port":       int64(ln.Addr().(*net.TCPAddr).Port),
			"creds":      creds,
			"timeout_ms": int64(30000),
		},
	}, ev)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["exploitable"] != 1 {
		t.Errorf("IPv6 loopback harus exploitable: %v", out.Summary.Counters)
	}
}
