package tools

// ssh_access_verify (spec #87, ticket #88): verifikasi akses SSH —
// autentikasi ke endpoint in-scope dengan kredensial operator, lalu
// jalankan SATU perintah proof tetap: `id` (ADR 0004 — perintah proof
// adalah konstanta tool, BUKAN parameter; agen tidak pernah memilih
// apa yang dieksekusi di mesin lain).
//
// Batas struktural:
//   - Target (host:port) lewat ParamHostlist — scope guard menegakkan
//     in-scope seperti tool jaringan lain.
//   - Kredensial operator-curated via ParamFile (baris "user:pass") —
//     tanpa ChainStates: kredensial tidak boleh mengalir otomatis.
//   - Output `id` = proof (bukan rahasia — uid/username saja), tetap
//     disanitasi. Tidak ada perintah lain, tidak ada payload.
//
// Kelas offensive (ADR 0001).

import (
	"context"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"agent1337/internal/registry"
	"golang.org/x/crypto/ssh"
)

// sshProofCommand perintah proof TETAP (ADR 0004) — satu-satunya yang
// dieksekusi di host remote, dan hanya SETELAH autentikasi sukses.
const sshProofCommand = "id"

// sshLimits batas verifikasi.
const (
	sshDialTimeout    = 10 * time.Second
	sshCredsLinesMax  = 100
	sshAttemptsMax    = 200
	sshTimeoutDefault = int64(120000)
	sshTimeoutMax     = int64(300000)
)

// parseSSHCredLines fungsi MURNI: baris "user:pass" → pasangan,
// kolom terakhir = pass (password berisi ':' tetap benar).
func parseSSHCredLines(content string) [][2]string {
	var out [][2]string
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		i := strings.Index(line, ":")
		if i <= 0 {
			continue
		}
		out = append(out, [2]string{line[:i], line[i+1:]})
	}
	return out
}

// SSHAccessVerify mengembalikan definisi tool `ssh_access_verify`.
func SSHAccessVerify() *registry.Tool {
	return &registry.Tool{
		Name:       "ssh_access_verify",
		Version:    "0.1.0",
		Category:   "network",
		Kind:       registry.KindScanner,
		RiskLevel:  registry.RiskHigh,
		Offensive:  true, // kelas offensive (ADR 0001)
		InputKind:  registry.InputNetwork,
		MaxTargets: 64,
		MitreID:    "T1078.003",
		MitreName:  "Valid Accounts: Local Accounts",
		// SENGAJA tanpa ChainStates: kredensial tidak mengalir otomatis.
		Description: "Verify SSH access on in-scope endpoints with operator-curated credentials, then run the FIXED read-only proof command `id` (ADR 0004) — the crossing is proven by successful auth plus command output. The proof command is a tool constant, not a parameter: the agent never chooses what executes on another machine. Host key verification is DISABLED (lab use): operator credentials could face a MITM on hostile networks. No payload delivery, no state change. Offensive-class: scope-required and approval-gated.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "SSH hosts, comma separated (scope-guarded)"},
			{Name: "port", Type: registry.ParamInt, Min: i64(1), Max: i64(65535), Default: int64(22),
				Description: "SSH port on every target"},
			{Name: "creds", Type: registry.ParamFile, Required: true,
				Description: "Credential list, one user:pass per line, \"att:<attachment_id>\" (max 100 lines) — operator-curated"},
			{Name: "timeout_ms", Type: registry.ParamInt, Min: i64(5000), Max: i64(sshTimeoutMax), Default: sshTimeoutDefault,
				Description: "Kill the whole run after this many milliseconds"},
		},
		Run: runSSHAccessVerify,
	}
}

func runSSHAccessVerify(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, _ := in.Params["targets"].([]string)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong — endpoint SSH in-scope wajib")
	}
	port, _ := in.Params["port"].(int64)
	credPath, _ := in.Params["creds"].(string)
	if credPath == "" {
		return registry.Output{}, fmt.Errorf("creds wajib — lampirkan file kredensial (att:<attachment_id>)")
	}
	raw, err := os.ReadFile(credPath)
	if err != nil {
		return registry.Output{}, fmt.Errorf("baca kredensial: %w", err)
	}
	creds := parseSSHCredLines(string(raw))
	if len(creds) == 0 {
		return registry.Output{}, fmt.Errorf("file kredensial tidak berisi pasangan user:pass")
	}
	credsTruncated := false
	if len(creds) > sshCredsLinesMax {
		creds = creds[:sshCredsLinesMax]
		credsTruncated = true
	}

	timeoutMS := int64(sshTimeoutDefault)
	if t, ok := in.Params["timeout_ms"].(int64); ok {
		timeoutMS = t
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMS)*time.Millisecond)
	defer cancel()

	// Budget koneksi = sisa deadline run (loop-invariant) — CombinedOutput
	// tidak menerima ctx, jadi deadline koneksi satu-satunya pengaman hang.
	budget := time.Duration(timeoutMS) * time.Millisecond
	if dl, ok := runCtx.Deadline(); ok {
		budget = time.Until(dl)
	}

	// Kombinasi door × credential dibatasi; urutan door-major.
	attempts, exploitable, discovered := 0, 0, 0
	attemptsTruncated := false
	for _, host := range targets {
		// IPv6 literal butuh bracket di host:port ("[::1]:22").
		if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
			host = "[" + host + "]"
		}
		door := fmt.Sprintf("%s:%d", host, port)
		for _, cred := range creds {
			if attempts >= sshAttemptsMax {
				attemptsTruncated = true
				break
			}
			if runCtx.Err() != nil {
				break
			}
			attempts++
			user, pass := cred[0], cred[1]
			state, detail := sshProbeDoor(runCtx, door, user, pass, budget)
			ev.Row(registry.Row{
				Target: fmt.Sprintf("%s (%s)", door, user),
				State:  state,
				Detail: detail,
				Extra: extraJSON(map[string]any{
					"user": user, "technique": "T1078.003", "attempt": attempts,
				}),
			})
			if state == "exploitable" {
				exploitable++
			} else {
				discovered++
			}
			ev.Counter("attempts", 1)
			if state == "exploitable" {
				ev.Counter("exploitable", 1)
			} else {
				ev.Counter("discovered", 1)
			}
		}
		if attempts >= sshAttemptsMax {
			attemptsTruncated = true
			break
		}
		if runCtx.Err() != nil {
			break
		}
	}

	notes := []string{
		fmt.Sprintf("verifikasi SSH: %d attempt, %d exploitable, %d discovered", attempts, exploitable, discovered),
		"proof command tetap `id` (ADR 0004) — agen tidak pernah memilih eksekusi di host lain",
	}
	if credsTruncated {
		notes = append(notes, fmt.Sprintf("daftar kredensial dipotong di %d baris", sshCredsLinesMax))
	}
	if attemptsTruncated {
		notes = append(notes, fmt.Sprintf("attempt dihentikan di cap %d", sshAttemptsMax))
	}

	return registry.Output{Summary: registry.SummarySpec{
		Tool:   "ssh_access_verify",
		Status: "ok",
		Counters: map[string]int64{
			"attempts": int64(attempts), "exploitable": int64(exploitable), "discovered": int64(discovered),
		},
		Notes: notes,
	}}, nil
}

// sshProbeDoor satu percobaan: dial → auth → proof `id`. State:
// exploitable (auth + output), discovered (auth gagal / unreachable).
// Koneksi diberi deadline (dial + seluruh sesi) — CombinedOutput tidak
// menerima ctx, jadi tanpa deadline ini verifikasi bisa hang selamanya.
func sshProbeDoor(ctx context.Context, door, user, pass string, budget time.Duration) (string, string) {
	d := net.Dialer{Timeout: sshDialTimeout}
	conn, err := d.DialContext(ctx, "tcp", door)
	if err != nil {
		return "discovered", fmt.Sprintf("%s dial gagal: %v — tidak bisa membuktikan", door, err)
	}
	deadline := time.Now().Add(budget)
	_ = conn.SetDeadline(deadline)

	cfg := &ssh.ClientConfig{
		User: user,
		Auth: []ssh.AuthMethod{ssh.Password(pass)},
		HostKeyCallback: func(string, net.Addr, ssh.PublicKey) error {
			return nil // lab: host key tidak diverifikasi (disebut di manifest)
		},
	}
	sconn, chans, reqs, err := ssh.NewClientConn(conn, door, cfg)
	if err != nil {
		conn.Close()
		return "discovered", fmt.Sprintf("%s auth/handshake gagal: %v — tidak bisa membuktikan", door, err)
	}
	client := ssh.NewClient(sconn, chans, reqs)
	defer client.Close()

	sess, err := client.NewSession()
	if err != nil {
		return "discovered", fmt.Sprintf("%s session gagal: %v", door, err)
	}
	defer sess.Close()
	out, err := sess.CombinedOutput(sshProofCommand)
	if err != nil {
		return "discovered", fmt.Sprintf("%s proof command gagal: %v", door, err)
	}
	return "exploitable", fmt.Sprintf("%s auth sukses, `%s` → %s", door, sshProofCommand, sanitizeDetail(strings.TrimSpace(string(out))))
}
