package tools

// smb_share_enum (spec #87, ticket #89): enumerasi share SMB di endpoint
// in-scope dengan kredensial operator-curated — native go-smb2 (sudah
// ada di dependency tree, tanpa wrapper).
//
// Batas: kredensial via ParamFile (baris "user:pass") — tanpa
// ChainStates, kredensial tidak boleh mengalir otomatis (disiplin
// credential_exposed). Scope guard menegakkan in-scope. Kelas offensive
// (ADR 0001). go-smb2 v1.1.0 hanya menyediakan NAMA share (tanpa
// komentar) — dibatasi di kode.

import (
	"context"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"github.com/hirochachacha/go-smb2"

	"agent1337/internal/registry"
)

// smbLimits batas enumerasi.
const (
	smbShareRowsMax = 200
	smbDialTimeout  = 10 * time.Second
)

// SMBShareEnum mengembalikan definisi tool `smb_share_enum`.
func SMBShareEnum() *registry.Tool {
	return &registry.Tool{
		Name:       "smb_share_enum",
		Version:    "0.1.0",
		Category:   "network",
		Kind:       registry.KindScanner,
		RiskLevel:  registry.RiskHigh,
		Offensive:  true, // kelas offensive (ADR 0001)
		InputKind:  registry.InputNetwork,
		MaxTargets: 64,
		MitreID:    "T1135",
		MitreName:  "Network Share Discovery",
		// SENGAJA tanpa ChainStates: hasil enum tidak mengalir otomatis.
		Description: "List SMB shares on in-scope endpoints with operator-curated credentials (native go-smb2 client) — read-only share discovery (ATT&CK T1135). Rows are 'discovered' per share name; auth failures and unreachable hosts are honest rows, never fabricated. Credentials as operator-curated attachments; no ChainStates. Offensive-class: scope-required and approval-gated.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "SMB hosts, comma separated (scope-guarded)"},
			{Name: "port", Type: registry.ParamInt, Min: i64(1), Max: i64(65535), Default: int64(445),
				Description: "SMB port on every target"},
			{Name: "creds", Type: registry.ParamFile, Required: true,
				Description: "Credential list, one user:pass per line, \"att:<attachment_id>\" (max 100 lines) — operator-curated"},
			{Name: "timeout_ms", Type: registry.ParamInt, Min: i64(5000), Max: i64(300000), Default: int64(120000),
				Description: "Kill the whole run after this many milliseconds"},
		},
		Run: runSMBShareEnum,
	}
}

func runSMBShareEnum(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, _ := in.Params["targets"].([]string)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong — endpoint SMB in-scope wajib")
	}
	port, _ := in.Params["port"].(int64)
	if port == 0 {
		port = 445
	}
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
	if len(creds) > sshCredsLinesMax {
		creds = creds[:sshCredsLinesMax]
	}

	timeoutMS := int64(120000)
	if t, ok := in.Params["timeout_ms"].(int64); ok {
		timeoutMS = t
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMS)*time.Millisecond)
	defer cancel()

	shares, reachable := 0, 0
	targetsFailed, targetsOK := 0, 0
	for _, host := range targets {
		if runCtx.Err() != nil {
			break
		}
		door := fmt.Sprintf("%s:%d", host, port)
		for _, cred := range creds {
			if runCtx.Err() != nil {
				break
			}
			user, pass := cred[0], cred[1]
			names, err := smbListShares(runCtx, door, user, pass)
			if err != nil {
				ev.Row(registry.Row{
					Target: door, State: "error",
					Detail: sanitizeDetail(fmt.Sprintf("%s auth/dial gagal: %v", user, err)),
					Extra:  extraJSON(map[string]any{"user": user, "technique": "T1135"}),
				})
				targetsFailed++
				continue
			}
			reachable++
			shown := 0
			for _, name := range names {
				if shares >= smbShareRowsMax {
					break
				}
				shares++
				shown++
				hostUNC := host
				if strings.Contains(hostUNC, ":") && !strings.HasPrefix(hostUNC, "[") {
					hostUNC = "[" + hostUNC + "]"
				}
				ev.Row(registry.Row{
					Target: fmt.Sprintf("\\\\%s\\%s", hostUNC, name),
					State:  "discovered",
					Detail: sanitizeDetail(fmt.Sprintf("share %q terbaca dengan kredensial %s", name, user)),
					Extra:  extraJSON(map[string]any{"user": user, "technique": "T1135"}),
				})
			}
			ev.Counter("shares", int64(shown))
			targetsOK++
			break // satu kredensial berhasil per host — cukup untuk enum
		}
	}
	ev.Counter("shares_total", int64(shares))
	ev.Counter("reachable", int64(reachable))

	return registry.Output{Summary: registry.SummarySpec{
		Tool:   "smb_share_enum",
		Status: "ok",
		Counters: map[string]int64{
			"shares": int64(shares), "reachable": int64(reachable),
			"targets_failed": int64(targetsFailed), "targets_ok": int64(targetsOK),
		},
		Notes: []string{
			fmt.Sprintf("enum SMB: %d share di %d host reachable (komentar share tidak tersedia di go-smb2 v1.1.0)", shares, reachable),
			"enum read-only (T1135) — tidak ada mount, tidak ada modifikasi",
		},
	}}, nil
}

// smbListShares satu koneksi: dial TCP → SMB negotiate + session →
// ListSharenames → logoff. Deadline koneksi dari ctx.
func smbListShares(ctx context.Context, door, user, pass string) ([]string, error) {
	d := net.Dialer{Timeout: smbDialTimeout}
	conn, err := d.DialContext(ctx, "tcp", door)
	if err != nil {
		return nil, fmt.Errorf("dial gagal: %w", err)
	}
	dialer := &smb2.Dialer{
		Initiator: &smb2.NTLMInitiator{
			User:     user,
			Password: pass,
		},
	}
	session, err := dialer.DialContext(ctx, conn)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("SMB auth gagal: %w", err)
	}
	defer session.Logoff()
	return session.ListSharenames()
}
