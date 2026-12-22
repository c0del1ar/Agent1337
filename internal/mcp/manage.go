package mcp

// Perangkat manajemen server MCP di Settings: daftar tool per server
// (risiko efektif + asalnya + status allowlist), diagnostik, dan
// restart. Semua bersifat inspeksi/aksi operasional — tidak menyimpan
// apa pun sendiri; perubahan risk/allowed tetap lewat config + Save.

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ServerToolInfo satu baris editor tool: nama, risiko efektif, asal
// risiko (override user / annotasi / heuristik nama / default), dan
// apakah tool diizinkan allowlist.
type ServerToolInfo struct {
	Name     string `json:"name"`
	FullName string `json:"fullName"`
	Risk     string `json:"risk"`
	Origin   string `json:"origin,omitempty"`
	Allowed  bool   `json:"allowed"`
}

// ServerToolInfo membaca daftar tool dari tools/list terakhir. Server
// yang belum pernah connect (lazy spawn) tidak punya daftar — errornya
// mengarahkan ke Test dulu, bukan diam-diam kosong.
func (m *Manager) ServerToolInfo(name string) ([]ServerToolInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sc, ok := m.cfg.Get(name)
	if !ok {
		return nil, fmt.Errorf("server MCP %q tidak terdaftar", name)
	}
	s, ok := m.servers[name]
	if !ok || s == nil {
		return nil, fmt.Errorf("server belum pernah connect — tekan Test untuk probe dulu")
	}
	s.mu.Lock()
	tools := append([]*mcp.Tool(nil), s.tools...)
	s.mu.Unlock()

	out := make([]ServerToolInfo, 0, len(tools))
	for _, t := range tools {
		if t == nil {
			continue
		}
		full := ToolName(name, t.Name)
		risk, origin := s.riskFor(t)
		if _, overridden := sc.Risk[full]; overridden {
			origin = "override"
		}
		out = append(out, ServerToolInfo{
			Name:     t.Name,
			FullName: full,
			Risk:     string(risk),
			Origin:   origin,
			Allowed:  sc.AllowsTool(t.Name),
		})
	}
	return out, nil
}

// ServerDiag kondisi operasional satu server untuk panel: target,
// error probe terakhir, ekor stderr subprocess, dan jumlah tool hidup.
type ServerDiag struct {
	Name      string `json:"name"`
	Transport string `json:"transport"`
	Target    string `json:"target"`
	LastError string `json:"lastError,omitempty"`
	Stderr    string `json:"stderr,omitempty"`
	ToolCount int    `json:"toolCount"`
	Connected bool   `json:"connected"`
}

// ServerDiag membaca state operasional tanpa men-spawn server.
func (m *Manager) ServerDiag(name string) (ServerDiag, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sc, ok := m.cfg.Get(name)
	if !ok {
		return ServerDiag{}, fmt.Errorf("server MCP %q tidak terdaftar", name)
	}
	d := ServerDiag{Name: name, Transport: sc.TransportKind()}
	if d.Transport == TransportStdio {
		d.Target = RedactConfigText(strings.TrimSpace(sc.Command+" "+strings.Join(sc.Args, " ")), sc)
	} else {
		d.Target = SanitizedURL(sc.URL)
	}
	if err := m.errs[name]; err != nil {
		d.LastError = RedactConfigText(err.Error(), sc)
	}
	if s, ok := m.servers[name]; ok {
		s.mu.Lock()
		d.Connected = s.sess != nil && !s.dead
		if s.stderr != nil {
			d.Stderr = RedactConfigText(s.stderr.tail(), sc)
		}
		s.mu.Unlock()
	}
	d.ToolCount = len(m.cache[name])
	return d, nil
}

// RestartServer menutup sesi (dan subprocess) satu server lalu
// me-probe ulang — obat untuk server yang menggantung, tanpa menyentuh
// server lain. Kegagalan probe dilaporkan lewat Status, bukan error
// return: config-nya benar, kondisi servernya yang salah.
func (m *Manager) RestartServer(ctx context.Context, name string) error {
	m.mu.Lock()
	if s, ok := m.servers[name]; ok {
		s.close()
		delete(m.servers, name)
	}
	delete(m.cache, name)
	delete(m.errs, name)
	sc, ok := m.cfg.Get(name)
	m.mu.Unlock()
	if !ok {
		return fmt.Errorf("server MCP %q tidak terdaftar", name)
	}

	tools, err := m.probe(ctx, sc)
	m.mu.Lock()
	if err != nil {
		m.errs[name] = err
		delete(m.cache, name)
	} else {
		m.cache[name] = tools
		delete(m.errs, name)
	}
	m.mu.Unlock()
	return nil
}
