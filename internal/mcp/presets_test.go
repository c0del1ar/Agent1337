package mcp

import (
	"context"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

// Katalog preset adalah kebijakan gate yang dikompilasi ke binary —
// invariant-nya dijaga di sini supaya preset baru tidak bisa masuk
// dengan bentuk yang salah: nama tidak valid, terpasang aktif, atau
// risk key yang tidak akan pernah dicocokkan RiskLevel.
func TestCatalogInvariants(t *testing.T) {
	ps := Catalog()
	if len(ps) < 3 {
		t.Fatalf("katalog = %d preset, minimal 3 (burp, semgrep, playwright)", len(ps))
	}
	seen := map[string]bool{}
	for _, p := range ps {
		if seen[p.ID] {
			t.Errorf("preset duplikat: %q", p.ID)
		}
		seen[p.ID] = true
		if p.Server.Name != p.ID {
			t.Errorf("preset %q: nama server %q, ingin sama dengan id", p.ID, p.Server.Name)
		}
		if p.Server.Enabled {
			t.Errorf("preset %q terpasang aktif — preset harus disabled sampai probe lolos", p.ID)
		}
		if err := p.Server.Validate(); err != nil {
			t.Errorf("preset %q tidak valid: %v", p.ID, err)
		}
		if p.Title == "" || p.Description == "" || p.Requires == "" {
			t.Errorf("preset %q: title/description/requires wajib terisi", p.ID)
		}
		prefix := ToolName(p.Server.Name, "")
		for tool := range p.Server.Risk {
			if !strings.HasPrefix(tool, prefix) {
				t.Errorf("preset %q: risk key %q tidak berawalan %q — tidak akan pernah dicocokkan RiskLevel", p.ID, tool, prefix)
			}
		}
	}
}

func TestCatalogReturnsCopy(t *testing.T) {
	orig, ok := PresetByID("burp_suite")
	if !ok {
		t.Fatal("burp_suite hilang dari katalog")
	}
	ps := Catalog()
	for i := range ps {
		ps[i].Title = "tampered"
	}
	now, _ := PresetByID("burp_suite")
	if now.Title != orig.Title {
		t.Fatal("Catalog() membagi state dengan katalog internal")
	}
	if _, ok := PresetByID("tidak-ada"); ok {
		t.Fatal("PresetByID mengembalikan preset untuk id yang tidak ada")
	}
}

// Preset Burp membawa kebijakan gate: aksi aktif ke target = high
// (wajib lewat confirmation gate), pembacaan = low, sisanya default
// medium. Inilah alasan preset ada — bukan cuma kemudahan isi config.
func TestBurpPresetRiskOverrides(t *testing.T) {
	p, ok := PresetByID("burp_suite")
	if !ok {
		t.Fatal("burp_suite hilang dari katalog")
	}
	for _, tool := range []string{"send_http1_request", "send_http2_request", "send_to_intruder", "create_repeater_tab"} {
		if got := p.Server.RiskLevel(tool); got != registry.RiskHigh {
			t.Errorf("RiskLevel(%q) = %v, ingin high", tool, got)
		}
	}
	for _, tool := range []string{"get_proxy_http_history", "get_scanner_issues", "url_encode"} {
		if got := p.Server.RiskLevel(tool); got != registry.RiskLow {
			t.Errorf("RiskLevel(%q) = %v, ingin low", tool, got)
		}
	}
	if got := p.Server.RiskLevel("set_proxy_intercept_state"); got != registry.RiskMedium {
		t.Errorf("RiskLevel(set_proxy_intercept_state) = %v, ingin medium (tanpa override)", got)
	}
	if got := p.Server.RiskLevel("tool_tak_dikenal"); got != registry.RiskMedium {
		t.Errorf("tool di luar override harus default medium, dapat %v", got)
	}
}

// Instalasi preset adalah Save config biasa: disabled → probe → enabled.
// Uji alur dua-langkah itu end-to-end dengan fake server, termasuk nama
// yang dihasilkan preset tidak bentrok dengan config yang sudah ada.
func TestPresetInstallFlowSavesDisabledThenEnabled(t *testing.T) {
	ctx := context.Background()
	m := New(testDB(t), nil)
	t.Cleanup(m.Close)

	p, ok := PresetByID("semgrep")
	if !ok {
		t.Fatal("semgrep hilang dari katalog")
	}
	// Simulasi frontend: template preset dipasang disabled dulu, dengan
	// penanda preset seperti yang dipasang UI (installPreset).
	tmpl := p.Server
	tmpl.Command = "does-not-exist" // server yang tidak bisa dihubungi
	tmpl.Preset = p.ID
	if err := m.Save(ctx, Config{Servers: []ServerConfig{tmpl}}); err != nil {
		t.Fatalf("Save (disabled): %v", err)
	}
	// Server disabled TIDAK di-probe (Refresh melewatkan) — preset yang
	// baru dipasang harus bisu total: tanpa tool, tanpa error berisik.
	if st := m.Status(); len(st) != 1 || st[0].Enabled || st[0].ToolCount != 0 {
		t.Fatalf("status = %+v, ingin preset disabled yang bisu", st)
	}
	if tools := m.Tools(); len(tools) != 0 {
		t.Fatalf("server mati menawarkan %d tool — preset disabled harus bisu", len(tools))
	}

	// User mengaktifkan sebelum prasyarat beres: kegagalan koneksi
	// muncul di Status, dan tetap tidak menawarkan tool apa pun.
	tmpl.Enabled = true
	if err := m.Save(ctx, Config{Servers: []ServerConfig{tmpl}}); err != nil {
		t.Fatalf("Save (enabled): %v", err)
	}
	if st := m.Status(); len(st) != 1 || st[0].Err == "" || st[0].ToolCount != 0 {
		t.Fatalf("status = %+v, ingin server unreachable tercatat di Status", st)
	}
	if tools := m.Tools(); len(tools) != 0 {
		t.Fatalf("server unreachable menawarkan %d tool", len(tools))
	}

	// Config tersimpan utuh: penanda preset ikut ke blob settings, jadi
	// UI tahu server ini berasal dari katalog setelah app restart.
	saved, err := LoadConfig(ctx, m.db)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	sc, ok := saved.Get(p.ID)
	if !ok || !sc.Enabled || sc.Preset != p.ID {
		t.Fatalf("server preset tersimpan salah: %+v (ok=%v)", sc, ok)
	}
	raw, _, err := m.db.GetSetting(ctx, SettingMCP)
	if err != nil {
		t.Fatalf("GetSetting: %v", err)
	}
	// EncodeConfig memakai MarshalIndent, jadi bentuknya "key": value.
	if !strings.Contains(raw, `"preset": "semgrep"`) {
		t.Fatalf("blob settings tidak membawa penanda preset: %s", raw)
	}
}

// TestIntelPresetInvariants (issue #29): dua preset intel host — Shodan
// (npm, pin versi) dan Censys Platform (hosted HTTP resmi) — valid sebagai
// ServerConfig, ter-install disabled, risk map memakai nama tool penuh,
// dan TIDAK membawa nilai kredensial apa pun (kredensial diisi user di
// env/headers setelah install — jalur yang sudah dikecualikan dari audit).
func TestIntelPresetInvariants(t *testing.T) {
	shodan, ok := PresetByID("shodan")
	if !ok {
		t.Fatal("preset shodan hilang")
	}
	censys, ok := PresetByID("censys_platform")
	if !ok {
		t.Fatal("preset censys_platform hilang")
	}
	for _, p := range []Preset{shodan, censys} {
		if err := p.Server.Validate(); err != nil {
			t.Errorf("preset %s: Validate: %v", p.ID, err)
		}
		if p.Server.Enabled {
			t.Errorf("preset %s harus install-disabled", p.ID)
		}
		if p.Server.Name == "" || p.Server.TimeoutS == 0 {
			t.Errorf("preset %s: name/timeout kosong", p.ID)
		}
		for k, v := range p.Server.Risk {
			if !strings.HasPrefix(k, "mcp_"+p.Server.Name+"__") {
				t.Errorf("preset %s: risk key %q bukan nama tool penuh mcp_%s__<tool>", p.ID, k, p.Server.Name)
			}
			if v != "low" && v != "medium" && v != "high" {
				t.Errorf("preset %s: level risk %q tidak dikenal", p.ID, v)
			}
		}
		// Kredensial TIDAK pernah ikut preset.
		for _, ev := range p.Server.Env {
			if ev != "" {
				t.Errorf("preset %s membawa env terisi (%q) — kredensial diisi user", p.ID, ev)
			}
		}
		for hk, hv := range p.Server.Headers {
			if strings.Contains(strings.ToLower(hv), "bearer ") || strings.Contains(strings.ToLower(hk), "auth") {
				if hv != "" {
					t.Errorf("preset %s membawa header kredensial terisi", p.ID)
				}
			}
		}
	}
	// Shodan: npx + pin versi eksak (bukan @latest).
	if shodan.Server.Command != "npx" {
		t.Errorf("shodan command = %q, ingin npx", shodan.Server.Command)
	}
	pinned := false
	for _, a := range shodan.Server.Args {
		if strings.Contains(a, "@") && !strings.HasSuffix(a, "@latest") && !strings.HasSuffix(a, "@0") {
			pinned = strings.Contains(a, "@iflow-mcp/mcp-shodan-server@")
		}
	}
	if !pinned {
		t.Errorf("shodan args harus pin versi eksak: %v", shodan.Server.Args)
	}
	// Censys: hosted streamable-HTTP resmi.
	if censys.Server.Transport != TransportHTTP || !strings.Contains(censys.Server.URL, "censys.io") {
		t.Errorf("censys preset bukan hosted HTTP: %+v", censys.Server)
	}
	// Risk map shodan menaikkan/menurunkan tool yang nyata ada di README
	// upstream (search_shodan, get_host_info wajib terpetakan).
	if _, ok := shodan.Server.Risk["mcp_shodan__search_shodan"]; !ok {
		t.Error("risk map shodan kehilangan search_shodan")
	}
	if _, ok := shodan.Server.Risk["mcp_shodan__get_host_info"]; !ok {
		t.Error("risk map shodan kehilangan get_host_info")
	}
}
