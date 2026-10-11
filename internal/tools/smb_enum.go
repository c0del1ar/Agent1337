package tools

// smb_enum — enumerasi layanan SMB (M-C, PLAN/10 §2.2: T1135).
//
// Dua tahap:
//  1. Negotiate probe (kode sendiri): satu koneksi SMB2 Negotiate →
//     dialek yang dipilih server, signing, kapabilitas — untuk
//     mengukur konfigurasi (dialek SMB1-kelas = temuan).
//  2. Share enumeration via go-smb2: sesi guest/anonymous bila server
//     mengizinkan (default, tanpa kredensial), ATAU satu set kredensial
//     yang user sediakan. BUKAN password spraying: satu percobaan,
//     bukan wordlist (§0).
//
// READ-ONLY: hanya Negotiate/Session/TreeConnect/List — tidak ada
// operasi file.

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/hirochachacha/go-smb2"

	"agent1337/internal/registry"
)

// smbMaxHosts cap host per run.
const smbMaxHosts = 32

// SMBEnum membuat tool `smb_enum`.
func SMBEnum() *registry.Tool {
	return &registry.Tool{
		Name:        "smb_enum",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1135",
		MitreName:   "Network Share Discovery",
		Description: "Enumerate an SMB server: SMB2 dialect/capabilities/signing from a Negotiate probe, then share names via a guest/anonymous session (or ONE user-provided credential set — not password spraying). Read-only: list only.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "SMB host(s) to enumerate"},
			{Name: "port", Type: registry.ParamInt, Default: int64(445),
				Min: i64(1), Max: i64(65535),
				Description: "SMB port (default 445)"},
			{Name: "username", Type: registry.ParamString, Default: "",
				Description: "Optional username; empty = guest/anonymous session attempt"},
			{Name: "password", Type: registry.ParamString, Default: "",
				Description: "Optional password (single credential set; never sprayed)"},
		},
		Run: runSMBEnum,
	}
}

// smbProbe hasil Negotiate probe satu host.
type smbProbe struct {
	Dialect     string `json:"dialect"`
	Signing     bool   `json:"signingRequired"`
	Encryption  bool   `json:"encryptionCapable"`
	GuestAccess bool   `json:"guestAccess,omitempty"`
}

type smbResult struct {
	Host     string    `json:"host"`
	Probe    *smbProbe `json:"probe,omitempty"`
	Shares   []string  `json:"shares,omitempty"`
	ShareErr string    `json:"shareError,omitempty"`
	Error    string    `json:"error,omitempty"`
}

func runSMBEnum(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	hosts := targetsParam(in.Params)
	port := int(intParam(in.Params, "port", 445))
	username := strings.TrimSpace(strParam(in.Params, "username", ""))
	password := strParam(in.Params, "password", "")
	if len(hosts) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	if len(hosts) > smbMaxHosts {
		hosts = hosts[:smbMaxHosts]
	}

	results := []smbResult{}
	for i, host := range hosts {
		if err := ctx.Err(); err != nil {
			return registry.Output{}, fmt.Errorf("dibatalkan")
		}
		ev.Progress(int64(i), int64(len(hosts)))
		res := smbResult{Host: host}

		// Tahap 1: Negotiate probe (kode sendiri — bisa diuji).
		probe, perr := smbNegotiateProbe(ctx, host, port, 5*time.Second)
		if perr != nil {
			res.Error = perr.Error()
			results = append(results, res)
			ev.Row(registry.Row{Target: host, State: "error", Detail: perr.Error()})
			continue
		}
		res.Probe = probe
		state := "smb"
		if probe.Dialect == "SMB 1.0" || probe.Dialect == "2.0.2" {
			state = "outdated_dialect"
		}

		// Tahap 2: enumerasi share (guest/anonymous atau 1 kredensial).
		shares, serr := smbListShares(ctx, host, port, username, password, 8*time.Second)
		if serr != nil {
			res.ShareErr = serr.Error()
		} else {
			res.Shares = shares
		}
		detail := probe.Dialect
		if len(shares) > 0 {
			detail += fmt.Sprintf(", %d shares: %s", len(shares), strings.Join(shares, ", "))
		} else if serr != nil {
			detail += ", shares: " + serr.Error()
		}
		ev.Row(registry.Row{Target: host, State: state, Detail: detail})
		results = append(results, res)
	}
	ev.Progress(1, 1)
	// Counter lewat emitter: finalize menimpa Summary.Counters dengan snapshot
	// emitter, jadi nilai Summary saja hilang di produksi.
	ev.Counter("hosts", int64(len(hosts)))

	if b, err := json.MarshalIndent(map[string]any{"results": results}, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "smb.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "smb_enum", Status: "ok",
			Counters: map[string]int64{"hosts": int64(len(hosts))},
			Notes: []string{
				"read-only: Negotiate + Session + TreeConnect + List saja; tidak ada operasi file",
				"guest/anonymous ATAU satu kredensial — bukan password spraying (§0)",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "smb.json", Kind: "json"}},
	}, nil
}

// smbNegotiateProbe kirim SMB2 NEGOTIATE dan parse balasan (kode sendiri,
// testable dengan fake server): dialek terpilih, signing, encryption.
func smbNegotiateProbe(ctx context.Context, host string, port int, timeout time.Duration) (*smbProbe, error) {
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	// NetBIOS session header (4 byte, length) + SMB2 Negotiate.
	// SMB2 header 64 byte: ServerComponent(0xFE534D42), StructureSize=64,
	// Command=NEGOTIATE(0), MessageID=1, ProcessID=0, TreeID=0, SessionID=0,
	// Signature=0. Negotiate request (StructureSize=36) dengan 3 dialek.
	dialects := []uint16{
		0x0202, // SMB 2.0.2
		0x0210, // SMB 2.1
		0x0300, // SMB 3.0
		0x0302, // SMB 3.0.2
		0x0311, // SMB 3.1.1
	}
	neg := make([]byte, 0, 64+68)
	hdr := make([]byte, 64)
	binary.LittleEndian.PutUint32(hdr[0:], 0xFE534D42) // ProtocolId
	hdr[4] = 64                                        // StructureSize
	hdr[6] = 0                                         // Command = NEGOTIATE
	binary.LittleEndian.PutUint32(hdr[20:], 1)         // MessageID
	neg = append(neg, hdr...)
	// Negotiate fixed part: StructureSize(2)=36, DialectCount(2),
	// SecurityMode(2), Reserved(2), Capabilities(4), ClientGUID(16),
	// NegotiateContextOffset(4)/Count(2)/Reserved(2) [untuk 3.1.1], + buffer.
	body := make([]byte, 36)
	binary.LittleEndian.PutUint16(body[0:], 36)
	binary.LittleEndian.PutUint16(body[2:], uint16(len(dialects)))
	for _, d := range dialects {
		body = append(body, byte(d), byte(d>>8))
	}
	neg = append(neg, body...)

	nbss := make([]byte, 4)
	binary.BigEndian.PutUint32(nbss, uint32(len(neg)))
	nbss = append(nbss, neg...)
	if _, err := conn.Write(nbss); err != nil {
		return nil, fmt.Errorf("write negotiate: %w", err)
	}

	// Baca NetBIOS + header + negotiate response (cukup: 4+64+72).
	buf := make([]byte, 4+64+72)
	if _, err := ioReadFullSSH(conn, buf); err != nil {
		return nil, fmt.Errorf("read negotiate response: %w", err)
	}
	if binary.LittleEndian.Uint32(buf[4:8]) != 0xFE534D42 {
		return nil, fmt.Errorf("bukan SMB2 (bukan SMB-over-TCP / port bukan SMB?)")
	}
	// NEGOTIATE Response (MS-SMB2 §2.2.3). Body mulai di buf[68] —
	// 4 byte NBS + 64 byte header SMB2 — jadi offset relatif terhadap buf:
	//   +68 StructureSize(2)   +70 SecurityMode(2)   +72 DialectRevision(2)
	//   +74 NegotiateContextCount(2)   +76 ServerGuid(16)   +92 Capabilities(4)
	//
	// Ketiga offset sebelumnya SALAH: "dialect" dibaca dari SecurityMode,
	// "securityMode" dibaca dari DialectRevision, dan Capabilities dibaca dari
	// 4 byte pertama ServerGuid. Ketiga field yang dilaporkan jadi selalu
	// salah untuk setiap host, dan karena nilainya tetap terlihat masuk akal
	// (hex dialect, bool signing) tidak pernah gagal dengan suara keras.
	dialectRaw := binary.LittleEndian.Uint16(buf[72:74])
	securityMode := binary.LittleEndian.Uint16(buf[70:72])
	caps := binary.LittleEndian.Uint32(buf[92:96])

	probe := &smbProbe{
		Dialect:    smbDialectName(dialectRaw),
		Signing:    securityMode&0x02 != 0, // SMB2_NEGOTIATE_SIGNING_REQUIRED
		Encryption: caps&0x1 != 0,          // SMB2_GLOBAL_CAP_ENCRYPTION
	}
	return probe, nil
}

func smbDialectName(d uint16) string {
	switch d {
	case 0x0200:
		return "SMB 1.0 (via 2.0.2 probe? dokumen SMB1)"
	case 0x0202:
		return "2.0.2"
	case 0x0210:
		return "2.1"
	case 0x0300:
		return "3.0"
	case 0x0302:
		return "3.0.2"
	case 0x0311:
		return "3.1.1"
	}
	return fmt.Sprintf("0x%04x", d)
}

// smbListShares menyambung via go-smb2: guest/anonymous bila kredensial
// kosong, atau SATU kredensial yang user beri.
func smbListShares(ctx context.Context, host string, port int, username, password string, timeout time.Duration) ([]string, error) {
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	dialer := &smb2.Dialer{
		Initiator: &smb2.NTLMInitiator{
			User:     username,
			Password: password,
		},
	}
	s, err := dialer.Dial(conn)
	if err != nil {
		return nil, fmt.Errorf("session (guest/anonymous ditolak server?): %w", err)
	}
	defer s.Logoff()

	shares, err := s.ListSharenames()
	if err != nil {
		return nil, fmt.Errorf("list shares: %w", err)
	}
	return shares, nil
}
