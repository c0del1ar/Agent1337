package tools

// smb_share_enum (ticket #89): kredensial parser (reuse), dead-port
// honesty, env-gated live check terhadap samba lab container.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

func smbEnumRun(t *testing.T, door, credsContent string) (registry.Output, *wrapCollector) {
	t.Helper()
	dir := t.TempDir()
	creds := filepath.Join(dir, "creds.txt")
	if err := os.WriteFile(creds, []byte(credsContent), 0o644); err != nil {
		t.Fatal(err)
	}
	host, _, _ := strings.Cut(door, ":")
	ev := &wrapCollector{}
	out, err := SMBShareEnum().Run(context.Background(), registry.Input{
		TaskID:  "t_smb",
		Workdir: dir,
		Params: map[string]any{
			"targets":    []string{host},
			"creds":      creds,
			"timeout_ms": int64(15000),
		},
	}, ev)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return out, ev
}

func TestSMBShareEnumDeadPortHonest(t *testing.T) {
	// Port pasti kosong: row auth/dial gagal jujur, bukan fabricated.
	out, ev := smbEnumRun(t, "127.0.0.1:1", "bob:pass\n")
	if out.Summary.Counters["reachable"] != 0 {
		t.Errorf("dead port tidak boleh reachable: %v", out.Summary.Counters)
	}
	found := false
	for _, r := range ev.rows {
		if strings.Contains(r.Detail, "gagal") {
			found = true
		}
	}
	if !found {
		t.Errorf("kegagalan dial harus jujur di rows: %+v", ev.rows)
	}
}

func TestSMBShareEnumCredCap(t *testing.T) {
	// >100 baris kredensial dipotong (disiplin sama dengan ssh tool).
	dir := t.TempDir()
	creds := filepath.Join(dir, "creds.txt")
	var b strings.Builder
	for i := 0; i < 150; i++ {
		b.WriteString("user:pass\n")
	}
	os.WriteFile(creds, []byte(b.String()), 0o644)
	_ = creds
	// 150 baris × dead port: kalau cap tidak jalan, 150 attempt. Dengan
	// cap: 100. Cukup diamati dari jumlah row.
	_, ev := smbEnumRun(t, "127.0.0.1:1", b.String())
	if len(ev.rows) > 100 {
		t.Errorf("kredensial melewati cap 100: %d rows", len(ev.rows))
	}
}

func TestSMBShareEnumLiveSamba(t *testing.T) {
	// Live check env-gated (requireChromium pattern): butuh samba lab
	// container hidup. SMBTEST_HOST=user:pass@host:port (default 445).
	host := os.Getenv("SMBTEST_HOST")
	if host == "" {
		t.Skip("SMBTEST_HOST tidak diset — lewati live check samba")
	}
	credPart, target, _ := strings.Cut(host, "@")
	user, pass, _ := strings.Cut(credPart, ":")
	smbHost, smbPort, _ := strings.Cut(target, ":")

	dir := t.TempDir()
	creds := filepath.Join(dir, "creds.txt")
	os.WriteFile(creds, []byte(user+":"+pass+"\n"), 0o644)
	ev := &wrapCollector{}
	out, err := SMBShareEnum().Run(context.Background(), registry.Input{
		TaskID:  "t_smb_live",
		Workdir: dir,
		Params: map[string]any{
			"targets":    []string{smbHost},
			"port":       parsePortForTest(smbPort),
			"creds":      creds,
			"timeout_ms": int64(30000),
		},
	}, ev)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["reachable"] != 1 {
		t.Errorf("samba lab harus reachable: %v", out.Summary.Counters)
	}
}

func TestSMBShareEnumManifest(t *testing.T) {
	// T1135 + tanpa ChainStates (disiplin kredensial).
	tool := SMBShareEnum()
	if tool.MitreID != "T1135" {
		t.Errorf("MitreID = %q, ingin T1135", tool.MitreID)
	}
	if len(tool.ChainStates) != 0 {
		t.Errorf("smb_share_enum tidak boleh punya ChainStates: %v", tool.ChainStates)
	}
	if !tool.Offensive || tool.RiskLevel != registry.RiskHigh {
		t.Errorf("kelas offensive wajib: %+v", tool)
	}
}
