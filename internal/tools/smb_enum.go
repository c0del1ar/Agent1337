package tools

// smb_enum — enumerasi layanan SMB (M-C, PLAN/10 §2.2: T1135).
//
// Tiga tahap:
//  1. Negotiate probe (kode sendiri): satu koneksi SMB2 Negotiate →
//     dialek yang dipilih server, signing, kapabilitas — untuk
//     mengukur konfigurasi (dialek SMB1-kelas = temuan).
//  2. Share enumeration via MSRPC srvsvc: NetrShareEnum level 1
//     (nama, tipe, komentar), lalu NetrShareGetInfo per share untuk
//     path, current/max uses, flag (1005), dan security descriptor
//     (502) — ACL butuh izin baca SD, jadi kegagalannya per-share.
//  3. Fallback nama saja via go-smb2 bila pipe srvsvc tidak bisa dibuka.
//
// Sesi guest/anonymous bila server mengizinkan (default, tanpa
// kredensial), ATAU satu set kredensial yang user sediakan. BUKAN
// password spraying: satu percobaan, bukan wordlist (§0).
//
// READ-ONLY: hanya Negotiate/Session/TreeConnect/List/GetInfo — tidak
// ada operasi file.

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

// smbMaxShareRows membatasi baris emitter per host (artifact tetap utuh).
const smbMaxShareRows = 32

// SMBEnum membuat tool `smb_enum`.
func SMBEnum() *registry.Tool {
	return &registry.Tool{
		Name:        "smb_enum",
		Version:     "1.1.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1135",
		MitreName:   "Network Share Discovery",
		Description: "Enumerate an SMB server: SMB2 dialect/capabilities/signing from a Negotiate probe, then shares via MSRPC srvsvc (name, type, comment, path, current/max uses, flags, and security descriptor ACL when readable) using a guest/anonymous session or ONE user-provided credential set — not password spraying. Read-only: list/getinfo only.",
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

// smbShare satu share dengan detail sejauh yang bisa dibaca sesi.
type smbShare struct {
	Name           string          `json:"name"`
	Type           string          `json:"type"`
	Special        bool            `json:"special,omitempty"`
	Remark         string          `json:"remark,omitempty"`
	Path           string          `json:"path,omitempty"`
	MaxUses        int64           `json:"maxUses,omitempty"`
	CurrentUses    int64           `json:"currentUses,omitempty"`
	Flags          []string        `json:"flags,omitempty"`
	Permissions    *smbPermissions `json:"permissions,omitempty"`
	DetailError    string          `json:"detailError,omitempty"`
	PermissionsErr string          `json:"permissionsError,omitempty"`
}

type smbResult struct {
	Host     string     `json:"host"`
	Probe    *smbProbe  `json:"probe,omitempty"`
	Shares   []smbShare `json:"shares,omitempty"`
	ShareErr string     `json:"shareError,omitempty"`
	Error    string     `json:"error,omitempty"`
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
		if smbDialectOutdated(probe.Dialect) {
			state = "outdated_dialect"
		}

		// Tahap 2: enumerasi share (guest/anonymous atau 1 kredensial).
		shares, serr := smbEnumerateShares(ctx, host, port, username, password, 12*time.Second)
		if serr != nil {
			res.ShareErr = serr.Error()
		} else {
			res.Shares = shares
		}
		detail := probe.Dialect
		if len(shares) > 0 {
			detail += fmt.Sprintf(", %d shares: %s", len(shares), smbShareNames(shares, 8))
		} else if serr != nil {
			detail += ", shares: " + serr.Error()
		}
		ev.Row(registry.Row{Target: host, State: state, Detail: sanitizeDetail(detail)})
		for i, sh := range shares {
			if i >= smbMaxShareRows {
				break
			}
			ev.Row(registry.Row{
				Target: host + `\` + sh.Name,
				State:  smbShareState(sh),
				Detail: sanitizeDetail(smbShareRowDetail(sh)),
				Extra:  marshalAny(sh),
			})
		}
		results = append(results, res)
	}
	ev.Progress(1, 1)
	// Counter lewat emitter: finalize menimpa Summary.Counters dengan snapshot
	// emitter, jadi nilai Summary saja hilang di produksi.
	totalShares, withACL, anonReadable := smbShareCounters(results)
	ev.Counter("hosts", int64(len(hosts)))
	ev.Counter("shares", totalShares)
	ev.Counter("share_acls", withACL)
	ev.Counter("anonymous_readable", anonReadable)

	if b, err := json.MarshalIndent(map[string]any{"results": results}, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "smb.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "smb_enum", Status: "ok",
			Counters: map[string]int64{
				"hosts": int64(len(hosts)), "shares": totalShares,
				"share_acls": withACL, "anonymous_readable": anonReadable,
			},
			Notes: []string{
				"read-only: Negotiate + Session + TreeConnect + MSRPC srvsvc (enum/getinfo); tidak ada operasi file",
				"guest/anonymous ATAU satu kredensial — bukan password spraying (§0)",
				"ACL share hanya terbaca bila sesi punya izin membaca security descriptor",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "smb.json", Kind: "json"}},
	}, nil
}

// smbDialectOutdated menandai dialek yang sudah usang. Nama dialek SMB1
// dari smbDialectName bukan string persis "SMB 1.0", jadi pencocokan
// prefix dipakai supaya 0x0200 tidak lolos sebagai modern.
func smbDialectOutdated(dialect string) bool {
	return strings.HasPrefix(dialect, "SMB 1.0") || dialect == "2.0.2"
}

// smbShareNames merangkum nama share untuk detail baris host.
func smbShareNames(shares []smbShare, max int) string {
	names := make([]string, 0, len(shares))
	for i, sh := range shares {
		if i >= max {
			names = append(names, fmt.Sprintf("+%d", len(shares)-max))
			break
		}
		names = append(names, sh.Name)
	}
	return strings.Join(names, ", ")
}

func smbShareState(sh smbShare) string {
	if sh.Special {
		return "share_special"
	}
	return "share"
}

func smbShareRowDetail(sh smbShare) string {
	d := sh.Type
	if sh.Path != "" {
		d += ", path=" + sh.Path
	}
	if sh.Permissions != nil {
		if sh.Permissions.Everyone != "" {
			d += ", everyone=" + sh.Permissions.Everyone
		}
		if sh.Permissions.Anonymous != "" && sh.Permissions.Anonymous != sh.Permissions.Everyone {
			d += ", anonymous=" + sh.Permissions.Anonymous
		}
	}
	return d
}

func smbShareCounters(results []smbResult) (total, withACL, anonReadable int64) {
	for _, r := range results {
		for _, sh := range r.Shares {
			total++
			// withACL = security descriptor berhasil dibaca dan diurai.
			if sh.Permissions != nil && sh.Permissions.Error == "" {
				withACL++
			}
			if sh.Permissions != nil && smbAccessIsReadable(sh.Permissions.Anonymous) {
				anonReadable++
			}
		}
	}
	return total, withACL, anonReadable
}

func smbAccessIsReadable(access string) bool {
	switch access {
	case "read", "read_write", "modify", "full":
		return true
	}
	return false
}

// smbShareType memetakan STYPE_* (2 bit rendah) ke nama.
func smbShareType(t uint32) string {
	switch t & 0x3 {
	case 0:
		return "disk"
	case 1:
		return "print"
	case 2:
		return "device"
	case 3:
		return "ipc"
	}
	return fmt.Sprintf("0x%08x", t)
}

// smbShareFlagNames menamai SHARE_INFO_1005 flags yang dikenal.
func smbShareFlagNames(f uint32) []string {
	defs := []struct {
		bit  uint32
		name string
	}{
		{0x00000001, "dfs"}, {0x00000002, "dfsRoot"},
		{0x00000100, "restrictExclusiveOpens"}, {0x00000200, "forceSharedDelete"},
		{0x00000400, "allowNamespaceCaching"}, {0x00000800, "accessBasedDirectoryEnum"},
		{0x00001000, "forceLevel2Oplock"}, {0x00002000, "enableHash"},
		{0x00004000, "enableCaShare"}, {0x00008000, "encryptData"},
		{0x00010000, "identityRemote"}, {0x00020000, "identityLocal"},
		{0x00100000, "compressData"}, {0x00200000, "isolatedTransport"},
	}
	var out []string
	for _, d := range defs {
		if f&d.bit != 0 {
			out = append(out, d.name)
		}
	}
	return out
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

// smbEnumerateShares menyambung via go-smb2 dan mengumpulkan detail share.
// Jalur utama MSRPC srvsvc; bila pipe tidak bisa dibuka (server menonaktifkan
// named pipe atau sesi tidak diizinkan), fallback ke ListSharenames() supaya
// nama share tetap dilaporkan.
func smbEnumerateShares(ctx context.Context, host string, port int, username, password string, timeout time.Duration) ([]smbShare, error) {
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

	shares, rpcErr := smbSharesViaRPC(ctx, s, host)
	if rpcErr == nil {
		return shares, nil
	}
	names, listErr := s.ListSharenames()
	if listErr != nil {
		return nil, fmt.Errorf("srvsvc: %v; daftar nama: %v", rpcErr, listErr)
	}
	out := make([]smbShare, 0, len(names))
	for _, name := range names {
		out = append(out, smbShare{Name: name, Type: "unknown", Special: smbIsSpecialShare(name)})
	}
	return out, nil
}

// smbSharesViaRPC membuka pipe srvsvc dan mengumpulkan detail per share.
func smbSharesViaRPC(ctx context.Context, s *smb2.Session, host string) ([]smbShare, error) {
	pipe, err := s.Mount(`\\` + host + `\IPC$`)
	if err != nil {
		return nil, fmt.Errorf("mount IPC$: %w", err)
	}
	defer pipe.Umount()
	pipe = pipe.WithContext(ctx)

	f, err := pipe.OpenFile("srvsvc", os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("buka pipe srvsvc: %w", err)
	}
	defer f.Close()

	rpc := &smbRPC{tr: &smbPipeTransport{f: f}, server: `\\` + host}
	if err := rpc.bind(); err != nil {
		return nil, err
	}
	return smbCollectShares(ctx, rpc)
}

// smbCollectShares menjalankan enum + GetInfo per share pada klien yang
// sudah ter-bind. Dipisah dari transport supaya bisa diuji dengan
// rpcTransport palsu.
func smbCollectShares(ctx context.Context, rpc *smbRPC) ([]smbShare, error) {
	// entries sudah dibatasi smbMaxShares oleh parser; truncated hanya
	// menandai bahwa server melaporkan lebih banyak share.
	entries, _, err := rpc.shareEnum(rpc.server, srvsvcLevelEnum)
	if err != nil {
		return nil, err
	}

	shares := make([]smbShare, 0, len(entries))
	for _, e := range entries {
		shares = append(shares, smbShare{
			Name:    e.Name,
			Type:    smbShareType(e.Type),
			Special: smbIsSpecialShare(e.Name),
			Remark:  smbClampString(e.Remark),
		})
	}
	// Detail hanya untuk share non-spesial: share administratif selalu
	// menolak GetInfo untuk sesi biasa dan hanya menambah round-trip.
	detailBudget := smbMaxShareDetail
	for i := range shares {
		if err := ctx.Err(); err != nil {
			return shares, nil // hasil parsial lebih berguna daripada nol
		}
		if shares[i].Special || detailBudget == 0 {
			continue
		}
		detailBudget--
		smbEnrichShare(rpc, &shares[i])
	}
	return shares, nil
}

// smbEnrichShare mengisi path/uses/flags/ACL satu share. Level 502
// mencakup semua field level 2 plus security descriptor, jadi dicoba
// lebih dulu; level 2 hanya dipakai sebagai fallback ketika SD tidak
// boleh dibaca (sesi tanpa hak). Setiap kegagalan dicatat per-share.
func smbEnrichShare(rpc *smbRPC, sh *smbShare) {
	gotInfo := false
	if d, sd, err := rpc.shareInfo502(sh.Name); err != nil {
		sh.PermissionsErr = sanitizeDetail(err.Error())
	} else {
		gotInfo = true
		smbApplyInfo(sh, d)
		if len(sd) > 0 {
			sh.Permissions = parseSecurityDescriptor(sd)
		}
	}
	if !gotInfo {
		if d, err := rpc.shareInfo2(sh.Name); err != nil {
			sh.DetailError = sanitizeDetail(err.Error())
		} else {
			smbApplyInfo(sh, d)
		}
	}
	if flags, err := rpc.shareInfo1005(sh.Name); err != nil {
		if sh.DetailError == "" {
			sh.DetailError = sanitizeDetail(err.Error())
		}
	} else {
		sh.Flags = smbShareFlagNames(flags)
	}
}

// smbClampString membatasi string yang berasal dari server. Nilai
// disimpan utuh untuk artifact (newline di-escape JSON), tapi panjangnya
// dibatasi supaya server hostile tidak bisa menggembungkan artifact.
func smbClampString(s string) string {
	const max = 512
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

func smbApplyInfo(sh *smbShare, d *smbShareInfo) {
	sh.Path = smbClampString(d.Path)
	sh.MaxUses = int64(d.MaxUses)
	sh.CurrentUses = int64(d.CurrentUses)
	if d.Remark != "" {
		sh.Remark = smbClampString(d.Remark)
	}
}

// smbIsSpecialShare menandai share administratif/default Windows.
func smbIsSpecialShare(name string) bool {
	switch strings.ToUpper(name) {
	case "IPC$", "ADMIN$", "C$", "PRINT$", "FAX$", "SYSVOL", "NETLOGON", "HOME":
		return true
	}
	return strings.HasSuffix(name, "$")
}
