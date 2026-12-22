package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"agent1337/internal/audit"
	"agent1337/internal/mcp"
)

// Bridge untuk MCP (PLAN/12). Binding dipisah dari app.go karena blok ini
// berdiri sendiri: manager, config, dan status server adalah satu kesatuan,
// bukan satu bagian dari lifecycle yang sudah ada.

// MCPSettingsView adalah satu layar Settings: daftar server yang tersimpan
// PLUS status hasil probe terakhir. Dua hal itu tidak boleh dipisah — user
// perlu tahu sebuah server gagal connect di saat yang sama saat dia melihat
// command-nya, bukan harus menekan tombol test lagi untuk mencari tahu.
type MCPSettingsView struct {
	Servers []mcp.ServerConfig `json:"servers"`
	Status  []mcp.ServerStatus `json:"status"`
}

// maskKVMap menyalin map kredensial dengan nilai tersamar.
func maskKVMap(m map[string]string) map[string]string {
	if len(m) == 0 {
		return m
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = maskKey(v)
	}
	return out
}

// maskMCPServers menyalin config dengan Env/Headers tersamar — nilai
// kredensial tidak pernah keluar utuh ke UI.
func maskMCPServers(list []mcp.ServerConfig) []mcp.ServerConfig {
	out := make([]mcp.ServerConfig, len(list))
	for i, s := range list {
		s.Env = maskKVMap(s.Env)
		s.Headers = maskKVMap(s.Headers)
		s.URL = mcp.SanitizedURL(s.URL)
		out[i] = s
	}
	return out
}

// preserveMCPSecrets memulihkan Env/Headers tersimpan bila UI mengirim
// balik bentuk tersamar yang tidak berubah.
func preserveMCPSecrets(incoming, stored []mcp.ServerConfig) []mcp.ServerConfig {
	byName := make(map[string]mcp.ServerConfig, len(stored))
	for _, s := range stored {
		byName[s.Name] = s
	}
	restore := func(m, old map[string]string) map[string]string {
		if len(old) == 0 {
			return m
		}
		if m == nil {
			// Field omitted entirely: preserve stored credentials. An explicit
			// empty map/removed key clears those entries.
			out := make(map[string]string, len(old))
			for k, v := range old {
				out[k] = v
			}
			return out
		}
		out := make(map[string]string, len(m))
		for k, v := range m {
			if prev, ok := old[k]; ok && prev != "" && v == maskKey(prev) {
				v = prev
			}
			out[k] = v
		}
		return out
	}
	out := make([]mcp.ServerConfig, len(incoming))
	for i, s := range incoming {
		if old, ok := byName[s.Name]; ok {
			s.Env = restore(s.Env, old.Env)
			s.Headers = restore(s.Headers, old.Headers)
		}
		out[i] = s
	}
	return out
}

// MCPSettings mengembalikan konfigurasi server MCP beserta statusnya.
// Env/Headers dikembalikan tersamar — kredensial hanya ditampilkan
// sebagai bentuk tersamar di UI.
func (a *App) MCPSettings() (MCPSettingsView, error) {
	if a.mcp == nil {
		return MCPSettingsView{}, fmt.Errorf("MCP tidak diaktifkan pada build ini")
	}
	return MCPSettingsView{Servers: maskMCPServers(a.mcp.Servers()), Status: a.mcp.Status()}, nil
}

// MCPSettingsSave memvalidasi, mem-persist, lalu me-refresh daftar tool.
//
// Yang dikembalikan adalah error VALIDASI, bukan kegagalan konektivitas:
// config yang benar tapi server-nya mati bukan settings yang salah, dan
// menolak menyimpannya akan membuat user tidak bisa memperbaiki hal lain
// di layar ini. Server yang bermasalah muncul di Status().
func (a *App) MCPSettingsSave(servers []mcp.ServerConfig) (MCPSettingsView, error) {
	if a.mcp == nil {
		return MCPSettingsView{}, fmt.Errorf("MCP tidak diaktifkan pada build ini")
	}
	servers = preserveMCPSecrets(servers, a.mcp.Servers())
	cfg := mcp.Config{Servers: servers}
	if err := a.mcp.Save(a.ctx, cfg); err != nil {
		a.auditMCPSave(servers, err)
		return MCPSettingsView{}, err
	}
	a.auditMCPSave(servers, nil)
	return MCPSettingsView{Servers: maskMCPServers(a.mcp.Servers()), Status: a.mcp.Status()}, nil
}

// MCPPresets mengembalikan katalog server MCP populer (Burp Suite,
// Semgrep, Playwright, ...) untuk dipasang satu klik di Settings.
// Stateless: katalog dikompilasi ke dalam binary, tidak menyentuh
// config maupun proses. Instalasi TIDAK lewat binding khusus — frontend
// menambahkan template preset ke draf lalu memakai MCPSettingsSave
// seperti edit manual, supaya draf yang belum disimpan tidak tertimpa
// dan audit tetap mencatat lewat jalur yang sama.
func (a *App) MCPPresets() ([]mcp.Preset, error) {
	if a.mcp == nil {
		return nil, fmt.Errorf("MCP tidak diaktifkan pada build ini")
	}
	return mcp.Catalog(), nil
}

// MCPImportParse mengubah JSON config MCP dari tool lain (Claude
// Desktop, file .mcp.json proyek, peta polos) atau ekspor aplikasi ini
// menjadi kandidat server. TIDAK menyimpan apa pun: frontend
// menampilkan kandidatnya, user review, lalu simpan lewat
// MCPSettingsSave seperti edit manual (validasi + audit jalur sama).
func (a *App) MCPImportParse(raw string) (mcp.ImportResult, error) {
	if a.mcp == nil {
		return mcp.ImportResult{}, fmt.Errorf("MCP tidak diaktifkan pada build ini")
	}
	return mcp.ParseImportResult(raw)
}

// OAuthStatusView kondisi kredensial OAuth satu server untuk panel.
type OAuthStatusView struct {
	Connected bool  `json:"connected"`
	ExpiresAt int64 `json:"expiresAt,omitempty"`
}

// MCPOAuthConnect menjalankan alur otorisasi OAuth penuh untuk server
// remote: discovery, registrasi dinamis, buka browser (user
// menyetujui), callback localhost, tukar token, simpan, lalu probe
// ulang daftar tool. Bisa memakan menit — batas 10 menit.
func (a *App) MCPOAuthConnect(server string) error {
	if a.mcp == nil {
		return fmt.Errorf("MCP tidak diaktifkan pada build ini")
	}
	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Minute)
	defer cancel()
	return a.sanitizeMCPError(server, a.mcp.OAuthConnect(ctx, server))
}

// MCPOAuthDisconnect menghapus token OAuth tersimpan satu server.
func (a *App) MCPOAuthDisconnect(server string) error {
	if a.mcp == nil {
		return fmt.Errorf("MCP tidak diaktifkan pada build ini")
	}
	return a.sanitizeMCPError(server, a.mcp.OAuthDisconnect(server))
}

// MCPOAuthStatus melaporkan ada/tidaknya token OAuth + expiry-nya.
func (a *App) MCPOAuthStatus(server string) (OAuthStatusView, error) {
	if a.mcp == nil {
		return OAuthStatusView{}, fmt.Errorf("MCP tidak diaktifkan pada build ini")
	}
	connected, expiresAt := a.mcp.OAuthStatus(a.ctx, server)
	return OAuthStatusView{Connected: connected, ExpiresAt: expiresAt}, nil
}

// MCPServerTools melaporkan daftar tool server + risiko efektifnya
// (asal: override/annotasi/heuristik/default) untuk editor Settings.
func (a *App) MCPServerTools(name string) ([]mcp.ServerToolInfo, error) {
	if a.mcp == nil {
		return nil, fmt.Errorf("MCP tidak diaktifkan pada build ini")
	}
	list, err := a.mcp.ServerToolInfo(name)
	return list, a.sanitizeMCPError(name, err)
}

// MCPServerDiag melaporkan kondisi operasional satu server: target,
// error probe terakhir, ekor stderr subprocess, jumlah tool hidup.
func (a *App) MCPServerDiag(name string) (mcp.ServerDiag, error) {
	if a.mcp == nil {
		return mcp.ServerDiag{}, fmt.Errorf("MCP tidak diaktifkan pada build ini")
	}
	return a.mcp.ServerDiag(name)
}

// MCPServerRestart menutup sesi (dan subprocess) lalu me-probe ulang
// satu server — obat server yang menggantung.
func (a *App) MCPServerRestart(name string) error {
	if a.mcp == nil {
		return fmt.Errorf("MCP tidak diaktifkan pada build ini")
	}
	ctx, cancel := context.WithTimeout(a.ctx, 60*time.Second)
	defer cancel()
	return a.sanitizeMCPError(name, a.mcp.RestartServer(ctx, name))
}

// MCPElicitRespond menyampaikan jawaban user atas satu form elicitation
// (accept + content, atau decline/cancel). Hanya jawaban pertama yang
// berlaku; form yang sudah basi ditolak dengan pesan jelas.
func (a *App) MCPElicitRespond(id, action string, content map[string]any) error {
	if a.mcp == nil {
		return fmt.Errorf("MCP tidak diaktifkan pada build ini")
	}
	return a.mcp.ElicitRespond(id, action, content)
}

// MCPServerTest mem-probe satu server: jalankan handshake, ambil tools/list,
// lalu TUTUP sesinya. Hasilnya hanya untuk ditampilkan di Settings — sesi
// yang dibuat di sini tidak disimpan, jadi user bisa mengetes tanpa
// meninggalkan proses menggantung setelah app ditutup.
func (a *App) mcpConfig(name string) (mcp.ServerConfig, bool) {
	if a.mcp == nil {
		return mcp.ServerConfig{}, false
	}
	for _, cfg := range a.mcp.Servers() {
		if cfg.Name == name {
			return cfg, true
		}
	}
	return mcp.ServerConfig{}, false
}

func (a *App) sanitizeMCPError(server string, err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if cfg, ok := a.mcpConfig(server); ok {
		msg = mcp.RedactConfigText(msg, cfg)
	} else {
		msg = redactSecretText(msg)
	}
	return fmt.Errorf("%s", msg)
}

func (a *App) MCPServerTest(name string) (MCPServerTestView, error) {
	if a.mcp == nil {
		return MCPServerTestView{}, fmt.Errorf("MCP tidak diaktifkan pada build ini")
	}
	tools, err := a.mcp.Test(a.ctx, name)
	view := MCPServerTestView{Tools: []string{}}
	for _, t := range tools {
		view.Tools = append(view.Tools, t.Name)
	}
	if err != nil {
		err = a.sanitizeMCPError(name, err)
		view.Error = err.Error()
		a.auditMCPTest(name, err)
		return view, nil
	}
	a.auditMCPTest(name, nil)
	return view, nil
}

// MCPServerTestView adalah hasil test satu server.
type MCPServerTestView struct {
	Tools []string `json:"tools"`
	Error string   `json:"error,omitempty"`
}

// MCPResources mengembalikan resource dari semua server yang sesinya
// hidup (cache; tidak men-spawn server).
func (a *App) MCPResources() ([]mcp.MCPResource, error) {
	if a.mcp == nil {
		return nil, fmt.Errorf("MCP tidak diaktifkan pada build ini")
	}
	return a.mcp.Resources(), nil
}

// MCPPrompts mengembalikan prompt template dari semua server yang
// sesinya hidup (cache; tidak men-spawn server).
func (a *App) MCPPrompts() ([]mcp.MCPPrompt, error) {
	if a.mcp == nil {
		return nil, fmt.Errorf("MCP tidak diaktifkan pada build ini")
	}
	return a.mcp.Prompts(), nil
}

// maxResourceAttachmentBytes membatasi resource yang dijadikan
// attachment: resource dibaca utuh ke memori sebelum ditulis ke disk.
const maxResourceAttachmentBytes = 64 << 20

// MCPResourceRead membaca satu resource dan menyimpan isinya sebagai
// attachment workspace (kind "resource") — jalur konteks yang SAMA
// dengan attachment biasa: chip di composer, "att:<id>" untuk file
// tool, isi tidak pernah dikirim ke model tanpa keputusan user.
func (a *App) MCPResourceRead(server, uri string) (*AttachmentInfo, error) {
	if a.mcp == nil {
		return nil, fmt.Errorf("MCP tidak diaktifkan pada build ini")
	}
	data, _, err := a.mcp.ReadResource(a.ctx, server, uri)
	if err != nil {
		err = a.sanitizeMCPError(server, err)
		a.auditMCPResourceRead(server, uri, 0, err)
		return nil, err
	}
	if len(data) == 0 {
		a.auditMCPResourceRead(server, uri, 0, fmt.Errorf("resource kosong"))
		return nil, fmt.Errorf("resource %q kosong", uri)
	}
	if int64(len(data)) > maxResourceAttachmentBytes {
		a.auditMCPResourceRead(server, uri, len(data), fmt.Errorf("resource terlalu besar"))
		return nil, fmt.Errorf("resource %q terlalu besar (%d MB, maksimal %d MB)",
			uri, len(data)>>20, maxResourceAttachmentBytes>>20)
	}

	// Nama file: server + base URI yang sudah disanitasi — attachment
	// dari server berbeda tidak saling menimpa. Resource MCP memang
	// data unduhan (bukan file milik user di path aslinya), jadi satu
	// kasus di mana persistensi ke workspace tetap dibutuhkan: lampiran
	// live-reference menunjuk file yang harus tetap ada.
	dir := filepath.Join(a.workspace, "Attachments", "mcp", server)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	p := filepath.Join(dir, resourceFilename(server, uri))
	if err := os.WriteFile(p, data, 0o644); err != nil {
		return nil, err
	}
	info, err := a.registerAttachment(p, "resource")
	a.auditMCPResourceRead(server, uri, len(data), err)
	return info, err
}

// resourceFilename membuat nama file yang aman dari server + URI.
func resourceFilename(server, uri string) string {
	u, err := url.Parse(uri)
	base := "resource"
	if err == nil && u.Path != "" && strings.TrimPrefix(u.Path, "/") != "" {
		base = path.Base(u.Path)
	} else {
		base = strings.TrimPrefix(uri, "urn:")
		if base == "" || base == "." {
			base = "resource"
		}
	}
	base = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			return r
		default:
			return '_'
		}
	}, base)
	return server + "_" + base
}

// auditMCPResourceRead merekam pembacaan resource: server mana, uri
// apa, seberapa besar, dengan outcome apa.
func (a *App) auditMCPResourceRead(server, uri string, size int, readErr error) {
	detail := audit.Detail{"server": server, "uri": uri, "bytes": size}
	outcome := audit.OutcomeOk
	if readErr != nil {
		outcome = audit.OutcomeError
		msg := readErr.Error()
		if cfg, ok := a.mcpConfig(server); ok {
			msg = mcp.RedactConfigText(msg, cfg)
		}
		detail["err"] = msg
	}
	if err := a.audit.Record(audit.EventMCPResourceRead, "", "", detail, outcome); err != nil {
		a.logger.Error("app: audit mcp resource read", "err", err)
	}
}

// MCPPromptGet merender satu prompt template menjadi teks. Template
// adalah data milik user yang diketik ke composer — TIDAK pernah
// dikirim langsung ke provider dari binding ini.
func (a *App) MCPPromptGet(server, name string, args map[string]string) (string, error) {
	if a.mcp == nil {
		return "", fmt.Errorf("MCP tidak diaktifkan pada build ini")
	}
	text, err := a.mcp.GetPrompt(a.ctx, server, name, args)
	if err != nil {
		err = a.sanitizeMCPError(server, err)
	}
	outcome := audit.OutcomeOk
	detail := audit.Detail{"server": server, "prompt": name, "chars": len(text)}
	if err != nil {
		outcome = audit.OutcomeError
		msg := err.Error()
		if cfg, ok := a.mcpConfig(server); ok {
			msg = mcp.RedactConfigText(msg, cfg)
		}
		detail["err"] = msg
	}
	if err := a.audit.Record(audit.EventMCPPromptGet, "", "", detail, outcome); err != nil {
		a.logger.Error("app: audit mcp prompt get", "err", err)
	}
	return text, err
}

// auditMCPSave merekam server yang berubah. Env dan Headers SENGAJA
// tidak ikut: isinya kredensial (token server pihak ketiga / bearer
// token server remote), dan audit tidak boleh jadi tempat penyimpanan
// kredensial.
func (a *App) auditMCPSave(servers []mcp.ServerConfig, saveErr error) {
	detail := audit.Detail{}
	names := make([]string, 0, len(servers))
	commands := make([]string, 0, len(servers))
	urls := make([]string, 0, len(servers))
	for _, s := range servers {
		names = append(names, s.Name)
		commands = append(commands, s.Command)
		if s.TransportKind() == mcp.TransportHTTP {
			urls = append(urls, mcp.SanitizedURL(s.URL))
		}
	}
	detail["servers"] = names
	detail["commands"] = commands
	if len(urls) > 0 {
		// Server remote (streamable-HTTP): endpoint-nya adalah informasi
		// keamanan yang penting — kita memanggil host mana yang user
		// daftarkan, dan itu harus bisa direkonstruksi.
		detail["urls"] = urls
	}
	outcome := audit.OutcomeOk
	if saveErr != nil {
		outcome = audit.OutcomeError
		msg := saveErr.Error()
		for _, s := range servers {
			msg = mcp.RedactConfigText(msg, s)
		}
		detail["err"] = msg
	}
	if err := a.audit.Record(audit.EventMCPServerSaved, "", "", detail, outcome); err != nil {
		a.logger.Error("app: audit mcp server save", "err", err)
	}
}

// auditMCPTest merekam hasil test konektivitas — satu-satunya tempat di mana
// proses server dijalankan di luar giliran chat.
func (a *App) auditMCPTest(name string, testErr error) {
	outcome := audit.OutcomeOk
	detail := audit.Detail{"server": name}
	if testErr != nil {
		outcome = audit.OutcomeError
		msg := testErr.Error()
		if cfg, ok := a.mcpConfig(name); ok {
			msg = mcp.RedactConfigText(msg, cfg)
		}
		detail["err"] = msg
	}
	if err := a.audit.Record(audit.EventMCPServerSaved, "", "", detail, outcome); err != nil {
		a.logger.Error("app: audit mcp server test", "err", err)
	}
}
