package tools

// config_audit — audit file konfigurasi umum (sshd/nginx/apache) terhadap
// aturan remediasi (M-D, PLAN/10 §2.3). READ-ONLY.
//
// Input: file konfigurasi via param file (att:<id> — sampel yang
// dilampirkan user, M-A). Deteksi jenis dari konten, bukan nama file.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"agent1337/internal/registry"
)

// configRule satu aturan audit: directive → nilai yang bermasalah.
type configRule struct {
	Key       string
	Condition string // "is" | "not" | "contains" | "absent"
	Value     string
	State     string // fail | warn
	Advice    string
}

// sshdRules / nginxRules / apacheRules: aturan kompak berbasis CIS &
// panduan vendor. Deteksi jenis dari directive yang khas.
var (
	sshdRules = []configRule{
		{Key: "PermitRootLogin", Condition: "is", Value: "yes", State: "fail",
			Advice: "set PermitRootLogin no — login root langsung via SSH harus dimatikan"},
		{Key: "PermitEmptyPasswords", Condition: "is", Value: "yes", State: "fail",
			Advice: "set PermitEmptyPasswords no"},
		{Key: "Protocol", Condition: "contains", Value: "1", State: "fail",
			Advice: "SSH protocol 1 tidak aman — pakai 2 (atau hapus directive di OpenSSH modern)"},
		{Key: "PasswordAuthentication", Condition: "is", Value: "yes", State: "warn",
			Advice: "pertimbangkan PasswordAuthentication no (key-only)"},
		{Key: "X11Forwarding", Condition: "is", Value: "yes", State: "warn",
			Advice: "matikan X11Forwarding bila tidak dipakai"},
		{Key: "ClientAliveInterval", Condition: "absent", Value: "", State: "warn",
			Advice: "set ClientAliveInterval + ClientAliveCountMax untuk idle timeout"},
	}
	nginxRules = []configRule{
		{Key: "server_tokens", Condition: "is", Value: "on", State: "warn",
			Advice: "set server_tokens off — jangan bocorkan versi"},
		{Key: "ssl_protocols", Condition: "contains", Value: "SSLv3", State: "fail",
			Advice: "hapus SSLv3 (POODLE); pakai TLSv1.2+ TLSv1.3"},
		{Key: "ssl_protocols", Condition: "contains", Value: "TLSv1", State: "fail",
			Advice: "TLSv1.0 tidak memadai — pakai TLSv1.2+ TLSv1.3"},
		{Key: "autoindex", Condition: "is", Value: "on", State: "warn",
			Advice: "autoindex on membuka listing direktori — matikan bila tidak perlu"},
		{Key: "add_header", Condition: "contains", Value: "Content-Security-Policy", State: "warn",
			Advice: "tambahkan header Content-Security-Policy"},
	}
	apacheRules = []configRule{
		{Key: "ServerTokens", Condition: "is", Value: "Full", State: "warn",
			Advice: "set ServerTokens Prod — jangan bocorkan versi"},
		{Key: "ServerSignature", Condition: "is", Value: "On", State: "warn",
			Advice: "set ServerSignature Off"},
		{Key: "TraceEnable", Condition: "is", Value: "On", State: "fail",
			Advice: "set TraceEnable Off — matikan HTTP TRACE"},
	}
)

// ConfigAudit membuat tool `config_audit`.
func ConfigAudit() *registry.Tool {
	return &registry.Tool{
		Name:        "config_audit",
		Version:     "1.0.0",
		Category:    "hardening",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Audit a configuration file (sshd_config, nginx.conf, or apache) against hardening rules: dangerous directives, weak protocols, missing security settings — each with remediation advice. Read-only. Pass the config as \"att:<attachment_id>\".",
		Params: []registry.Param{
			{Name: "sample", Type: registry.ParamFile, Required: true,
				Description: "Config file reference, \"att:<attachment_id>\""},
		},
		Run: runConfigAudit,
	}
}

func runConfigAudit(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	path, _ := in.Params["sample"].(string)
	if path == "" {
		return registry.Output{}, fmt.Errorf("sample kosong — isi param sample dengan att:<id>")
	}
	f, err := os.Open(path)
	if err != nil {
		return registry.Output{}, fmt.Errorf("buka sampel: %w", err)
	}
	defer f.Close()
	name := filepath.Base(path)

	// Baca directive efektif (skip komentar + blank).
	lines := []string{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		lines = append(lines, line)
	}

	rules, kind := pickRules(lines)
	if rules == nil {
		return registry.Output{}, fmt.Errorf("jenis konfigurasi tidak dikenali (didukung: sshd, nginx, apache)")
	}
	ev.Log("info", fmt.Sprintf("audit %s: %s (%d baris efektif, jenis=%s)", name, path, len(lines), kind))

	var findings []configRule
	values := map[string]string{} // key → nilai terakhir (untuk absent check)
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			values[strings.ToLower(fields[0])] = strings.Join(fields[1:], " ")
		}
	}
	for _, r := range rules {
		got := ""
		for k, v := range values {
			if strings.EqualFold(k, r.Key) {
				got = strings.ToLower(v)
			}
		}
		triggered := false
		switch r.Condition {
		case "is":
			triggered = strings.EqualFold(got, r.Value)
		case "contains":
			triggered = got != "" && strings.Contains(got, strings.ToLower(r.Value))
		case "absent":
			triggered = got == ""
		}
		if triggered {
			findings = append(findings, r)
		}
	}

	if b, err := json.MarshalIndent(map[string]any{
		"file": name, "kind": kind, "effectiveLines": len(lines),
		"findings": findings, "values": values,
	}, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "config_audit.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	fail, warn := 0, 0
	for _, fd := range findings {
		if fd.State == "fail" {
			fail++
		} else {
			warn++
		}
	}
	ev.Counter("fail", int64(fail))
	ev.Counter("warn", int64(warn))

	rows := make([]registry.Row, 0, len(findings))
	for _, fd := range findings {
		state := fd.State
		detail := fd.Advice
		if fd.Condition == "absent" {
			detail = fmt.Sprintf("directive %s tidak disetel — %s", fd.Key, fd.Advice)
		} else {
			detail = fmt.Sprintf("%s = %s — %s", fd.Key, gotForKey(values, fd.Key), fd.Advice)
		}
		rows = append(rows, registry.Row{Target: name, State: state, Detail: detail})
	}

	notes := []string{"read-only: file dibaca, tidak ada perubahan"}
	if len(findings) == 0 {
		notes = append(notes, "tidak ada temuan pada aturan yang tersedia (aturan kompak, bukan CIS penuh)")
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "config_audit", Status: "ok",
			Counters: map[string]int64{"fail": int64(fail), "warn": int64(warn), "effective_lines": int64(len(lines))},
			Notes:    notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "config_audit.json", Kind: "json"}},
	}, nil
}

func gotForKey(values map[string]string, key string) string {
	for k, v := range values {
		if strings.EqualFold(k, key) {
			return v
		}
	}
	return "(absent)"
}

// pickRules mendeteksi jenis konfigurasi dari directive khas.
func pickRules(lines []string) ([]configRule, string) {
	keys := map[string]bool{}
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) > 0 {
			keys[strings.ToLower(fields[0])] = true
		}
	}
	switch {
	case keys["permitrootlogin"] || keys["passwordauthentication"] || keys["x11forwarding"]:
		return sshdRules, "sshd"
	case keys["server_tokens"] || keys["ssl_protocols"] || keys["autoindex"]:
		return nginxRules, "nginx"
	case keys["servertokens"] || keys["serversignature"] || keys["traceenable"]:
		return apacheRules, "apache"
	}
	return nil, ""
}
