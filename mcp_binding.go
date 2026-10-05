package main

import (
	"fmt"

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

// MCPSettings mengembalikan konfigurasi server MCP beserta statusnya.
func (a *App) MCPSettings() (MCPSettingsView, error) {
	if a.mcp == nil {
		return MCPSettingsView{}, fmt.Errorf("MCP tidak diaktifkan pada build ini")
	}
	return MCPSettingsView{Servers: a.mcp.Servers(), Status: a.mcp.Status()}, nil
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
	cfg := mcp.Config{Servers: servers}
	if err := a.mcp.Save(a.ctx, cfg); err != nil {
		a.auditMCPSave(servers, err)
		return MCPSettingsView{}, err
	}
	a.auditMCPSave(servers, nil)
	return MCPSettingsView{Servers: a.mcp.Servers(), Status: a.mcp.Status()}, nil
}

// MCPServerTest mem-probe satu server: jalankan handshake, ambil tools/list,
// lalu TUTUP sesinya. Hasilnya hanya untuk ditampilkan di Settings — sesi
// yang dibuat di sini tidak disimpan, jadi user bisa mengetes tanpa
// meninggalkan proses menggantung setelah app ditutup.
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

// auditMCPSave merekam server yang berubah. Env SENGAJA tidak ikut: isinya
// token milik server pihak ketiga, dan audit tidak boleh jadi tempat
// penyimpanan kredensial.
func (a *App) auditMCPSave(servers []mcp.ServerConfig, saveErr error) {
	detail := audit.Detail{}
	names := make([]string, 0, len(servers))
	commands := make([]string, 0, len(servers))
	urls := make([]string, 0, len(servers))
	for _, s := range servers {
		names = append(names, s.Name)
		commands = append(commands, s.Command)
		if s.TransportKind() == mcp.TransportHTTP {
			urls = append(urls, s.URL)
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
		detail["err"] = saveErr.Error()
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
		detail["err"] = testErr.Error()
	}
	if err := a.audit.Record(audit.EventMCPServerSaved, "", "", detail, outcome); err != nil {
		a.logger.Error("app: audit mcp server test", "err", err)
	}
}
