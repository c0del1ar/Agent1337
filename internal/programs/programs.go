// Package programs menyimpan scope program bug bounty (HackerOne,
// Bugcrowd, dll.) per proyek dan mengevaluasi target terhadapnya.
//
// Konfigurasi hidup di settings key `programs.scope.<wsID>` — pola yang
// sama dengan workspaces.list / mcp.servers: satu proyek = satu blob
// JSON, tanpa tabel sendiri. Gateway memakai Evaluate() untuk scope
// guard opsional (issue #21); agent memakai GuardBlock() untuk blok
// prompt. Token platform TIDAK pernah disimpan di sini (lihat
// SettingHackerOneToken) dan tidak pernah masuk audit.
package programs

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"

	"agent1337/internal/registry"
	"agent1337/internal/store"
)

// Kind entri scope. Entri mobile_app/other tidak pernah cocok dengan
// target jaringan — ada untuk dokumentasi scope, bukan pencocokan.
const (
	KindDomain         = "domain"
	KindWildcardDomain = "wildcard_domain"
	KindURL            = "url"
	KindCIDR           = "cidr"
	KindMobileApp      = "mobile_app"
	KindOther          = "other"
)

// ValidKinds adalah himpunan tertutup kind yang diterima ScopeSave.
var ValidKinds = []string{
	KindDomain, KindWildcardDomain, KindURL, KindCIDR, KindMobileApp, KindOther,
}

// SettingHackerOneToken menyimpan token Hacker One (global, satu akun).
// Ditulis user lewat SettingsSave; tidak pernah diaudit dan tidak pernah
// model-visible.
const SettingHackerOneToken = "programs.hackerone.token"

// MaxEntries membatasi satu scope (sink H1 + manual) supaya blok prompt
// dan evaluasi guard tetap terkendala.
const MaxEntries = 1000

// ScopeEntry satu aset program: include (Excluded=false) atau exclude.
type ScopeEntry struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Value       string `json:"value"`
	Bounty      bool   `json:"bounty,omitempty"`
	Excluded    bool   `json:"excluded,omitempty"`
	MaxSeverity string `json:"maxSeverity,omitempty"`
	Instruction string `json:"instruction,omitempty"`
	Source      string `json:"source,omitempty"` // synced | manual
}

// ScopeConfig seluruh konfigurasi scope satu proyek.
type ScopeConfig struct {
	// Guard menyalakan penolakan gateway untuk target di luar scope.
	// Default MATI: tanpa opt-in eksplisit, perilaku app tidak berubah.
	Guard     bool         `json:"guard"`
	Platform  string       `json:"platform,omitempty"` // hackerone | bugcrowd | other
	Handle    string       `json:"handle,omitempty"`
	Name      string       `json:"name,omitempty"`
	PolicyURL string       `json:"policyUrl,omitempty"`
	SyncedAt  int64        `json:"syncedAt,omitempty"`
	Entries   []ScopeEntry `json:"entries"`
	// Watch (issue #30): sinkron ulang berkala + delta scope terakhir.
	Watch          bool       `json:"watch,omitempty"`
	WatchIntervalS int64      `json:"watchIntervalS,omitempty"`
	LastCheckAt    int64      `json:"lastCheckAt,omitempty"`
	LastDelta      DeltaScope `json:"lastDelta,omitempty"`
}

// Key settings untuk scope satu proyek.
func Key(wsID string) string { return "programs.scope." + wsID }

// Load membaca scope proyek. ok=false berarti belum pernah disimpan.
func Load(ctx context.Context, db *store.DB, wsID string) (ScopeConfig, bool) {
	cfg := ScopeConfig{}
	if wsID == "" {
		return cfg, false
	}
	raw, ok, err := db.GetSetting(ctx, Key(wsID))
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return cfg, false
	}
	// Settings dieja JSON-string (SettingsSave); terima keduanya.
	var s string
	if err := json.Unmarshal([]byte(raw), &s); err == nil {
		raw = s
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return ScopeConfig{}, false
	}
	return cfg, true
}

// Save menyimpan scope proyek (upsert settings).
func Save(ctx context.Context, db *store.DB, wsID string, cfg ScopeConfig) error {
	b, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return db.SetSetting(ctx, Key(wsID), string(b))
}

// Validate memastikan kind dikenal dan value terisi. Value TIDAK
// diparse ketat di sini (entry `other` bebas bentuk) — kecuali cidr,
// yang harus bisa diparse supaya guard tidak pernah salah loloskan.
func Validate(cfg ScopeConfig) error {
	if len(cfg.Entries) > MaxEntries {
		return fmt.Errorf("scope: maksimum %d entri", MaxEntries)
	}
	for _, e := range cfg.Entries {
		if !validKind(e.Kind) {
			return fmt.Errorf("scope: kind %q tidak dikenal", e.Kind)
		}
		if strings.TrimSpace(e.Value) == "" {
			return fmt.Errorf("scope: entri kind %s tidak boleh kosong", e.Kind)
		}
		if e.Kind == KindCIDR {
			if _, err := netip.ParsePrefix(e.Value); err != nil {
				return fmt.Errorf("scope: cidr %q tidak valid", e.Value)
			}
		}
	}
	return nil
}

func validKind(k string) bool {
	for _, v := range ValidKinds {
		if v == k {
			return true
		}
	}
	return false
}

// WorkspaceIDFor me-resolve proyek percakapan. "" = percakapan umum /
// proyek tidak dikenal — guard tidak berlaku.
func WorkspaceIDFor(ctx context.Context, db *store.DB, convID string) string {
	if convID == "" {
		return ""
	}
	conv, err := db.GetConversation(ctx, convID)
	if err != nil || conv.WorkspaceID == "" {
		return ""
	}
	return conv.WorkspaceID
}

// Evaluate memeriksa satu target (host, IP, CIDR, atau URL) terhadap
// entri scope. Exclusion selalu menang atas include. Entri tanpa
// kecocokan apa pun = di luar scope. Kind mobile_app/other tidak pernah
// cocok.
func Evaluate(target string, entries []ScopeEntry) (inScope, excluded bool) {
	t := parseTarget(target)
	for _, e := range entries {
		if e.Excluded && entryMatches(e, t) {
			return false, true
		}
	}
	for _, e := range entries {
		if !e.Excluded && entryMatches(e, t) {
			return true, false
		}
	}
	return false, false
}

// target bentuk ternormalisasi satu target.
type target struct {
	host     string // hostname/IP tanpa port dan kurung, lowercase
	path     string // "/" bila target URL, "" bila host-only
	addr     netip.Addr
	isAddr   bool
	prefix   netip.Prefix
	isPrefix bool
}

func parseTarget(s string) target {
	s = strings.TrimSpace(s)
	var t target
	if u, err := url.Parse(s); err == nil && u.Scheme != "" && u.Host != "" {
		t.host = strings.ToLower(u.Hostname())
		t.path = u.EscapedPath()
		if t.path == "" {
			t.path = "/"
		}
	} else {
		h := s
		// Host boleh membawa port ("example.com:443", "[::1]:80") —
		// buang; scope menyatakan aset, bukan port.
		if hp, p, err := net.SplitHostPort(s); err == nil && p != "" {
			h = hp
		}
		t.host = strings.ToLower(strings.Trim(h, "[]"))
	}
	if pfx, err := netip.ParsePrefix(t.host); err == nil {
		t.prefix, t.isPrefix = pfx, true
	} else if addr, err := netip.ParseAddr(t.host); err == nil {
		t.addr, t.isAddr = addr, true
	}
	return t
}

func entryMatches(e ScopeEntry, t target) bool {
	switch e.Kind {
	case KindDomain:
		if t.host == "" {
			return false
		}
		return strings.EqualFold(t.host, strings.ToLower(strings.TrimSpace(e.Value)))
	case KindWildcardDomain:
		// "*.example.com" = tepat satu label: api.example.com cocok,
		// a.b.example.com dan apex example.com tidak.
		suffix := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(e.Value), "*."))
		if suffix == "" || t.host == "" || t.host == suffix {
			return false
		}
		if !strings.HasSuffix(t.host, "."+suffix) {
			return false
		}
		label := strings.TrimSuffix(t.host, "."+suffix)
		return label != "" && !strings.Contains(label, ".")
	case KindURL:
		u, err := url.Parse(strings.TrimSpace(e.Value))
		if err != nil || u.Host == "" {
			return false
		}
		if !hostMatches(u.Hostname(), t.host) {
			return false
		}
		ep := u.EscapedPath()
		if ep == "" || ep == "/" {
			return true // scope level host
		}
		// Target host-only tidak bisa dibuktikan di dalam path prefix.
		return t.path != "" && strings.HasPrefix(t.path, ep)
	case KindCIDR:
		pfx, err := netip.ParsePrefix(strings.TrimSpace(e.Value))
		if err != nil || t.host == "" {
			return false
		}
		if t.isAddr {
			return pfx.Contains(t.addr)
		}
		// Target CIDR harus SUBSET scope (bukan sekadar overlap).
		return t.isPrefix && t.prefix.Bits() >= pfx.Bits() &&
			pfx.Contains(t.prefix.Masked().Addr())
	default:
		return false
	}
}

// hostMatches membandingkan host target dengan host entri URL — entri
// boleh berupa wildcard (*.example.com).
func hostMatches(entryHost, host string) bool {
	entryHost = strings.ToLower(entryHost)
	host = strings.ToLower(host)
	if strings.HasPrefix(entryHost, "*.") {
		suffix := strings.TrimPrefix(entryHost, "*.")
		return host != suffix && strings.HasSuffix(host, "."+suffix)
	}
	return host == entryHost
}

// Batas render blok prompt: daftar entri dan instruksi eligibility
// tidak boleh memakan budget konteks.
const (
	blockMaxEntries = 40
	blockInstrMax   = 2
	blockInstrChars = 250
)

// GuardBlock merender blok SCOPE GUARD untuk system prompt percakapan.
// Kosong berarti guard tidak aktif (proyek tanpa scope / guard mati /
// percakapan umum) — pemanggil tidak menambahkan apa pun.
func GuardBlock(ctx context.Context, db *store.DB, convID string) string {
	wsID := WorkspaceIDFor(ctx, db, convID)
	if wsID == "" {
		return ""
	}
	cfg, ok := Load(ctx, db, wsID)
	if !ok || !cfg.Guard {
		return ""
	}
	var b strings.Builder
	b.WriteString("SCOPE GUARD ACTIVE for this project — rule 9 is superseded: only targets inside the program scope below may be scanned.\n")
	b.WriteString("The gateway REJECTS any tool call whose target falls outside this scope (error: out of scope). Do not retry the same target;\n")
	b.WriteString("use ask_user to let the user widen the scope or pick another target. Exclusions always win over inclusions.\n")
	if cfg.Name != "" || cfg.Handle != "" {
		b.WriteString("Program: ")
		b.WriteString(cfg.Name)
		if cfg.Handle != "" {
			b.WriteString(" (handle: " + cfg.Handle + ")")
		}
		b.WriteString("\n")
	}
	if cfg.PolicyURL != "" {
		b.WriteString("Policy: " + cfg.PolicyURL + "\n")
	}
	incl, excl := 0, 0
	for _, e := range cfg.Entries {
		if e.Excluded {
			excl++
		} else {
			incl++
		}
	}
	fmt.Fprintf(&b, "In scope (%d entries, %d exclusions):\n", incl, excl)
	listed := 0
	for _, e := range cfg.Entries {
		if listed >= blockMaxEntries {
			fmt.Fprintf(&b, "- … and %d more (see the project Scope panel)\n", incl+excl-listed)
			break
		}
		if e.Excluded {
			continue
		}
		line := "- " + e.Kind + " " + e.Value
		if !e.Bounty {
			line += " (no bounty)"
		}
		if e.MaxSeverity != "" {
			line += " (max severity: " + e.MaxSeverity + ")"
		}
		b.WriteString(line + "\n")
		listed++
	}
	shown := 0
	for _, e := range cfg.Entries {
		if e.Excluded && shown < blockMaxEntries {
			b.WriteString("- EXCLUDED " + e.Kind + " " + e.Value + "\n")
			shown++
		}
	}
	n := 0
	for _, e := range cfg.Entries {
		if e.Instruction == "" || n >= blockInstrMax {
			continue
		}
		ins := e.Instruction
		if len(ins) > blockInstrChars {
			ins = ins[:blockInstrChars] + "…"
		}
		fmt.Fprintf(&b, "Eligibility note (%s %s): %s\n", e.Kind, e.Value, ins)
		n++
	}
	return strings.TrimRight(b.String(), "\n")
}

// offensiveBlockMaxTools membatasi daftar nama tool di blok prompt —
// daftar kelas akan tumbuh mengikuti waves toolset-extension, dan blok
// prompt tidak boleh memakan budget konteks tanpa batas.
const offensiveBlockMaxTools = 20

// ScopeLoaded melapor apakah proyek punya program scope yang benar-benar
// dimuat: config ada DAN ada entri. Config tanpa entri (proyek baru,
// sinkronisasi kosong) dianggap belum dimuat — tidak ada dasar
// otorisasi yang bisa diklaim darinya. Satu definisi "dimuat" dipakai
// gateway (kelas offensive, ADR 0001) dan prompt block di sini supaya
// keduanya tidak menyimpang.
func ScopeLoaded(ctx context.Context, db *store.DB, wsID string) bool {
	if wsID == "" {
		return false
	}
	cfg, ok := Load(ctx, db, wsID)
	return ok && len(cfg.Entries) > 0
}

// offensiveToolNames mengembalikan nama seluruh tool offensive-class
// yang terdaftar, terurut (registry.All() sudah terurut nama).
func offensiveToolNames() []string {
	var out []string
	for _, t := range registry.All() {
		if t.Offensive {
			out = append(out, t.Name)
		}
	}
	return out
}

// OffensiveBlock merender blok OFFENSIVE TOOLS OFFLINE untuk system
// prompt (ADR 0001): percakapan ini belum punya program scope dimuat,
// jadi gateway akan MENOLAK setiap tool offensive-class. Kosong bila
// tidak ada tool kelas yang terdaftar, atau scope proyek sudah dimuat —
// pemanggil tidak menambahkan apa pun. Berbeda dari GuardBlock, blok
// ini juga muncul untuk percakapan umum (tanpa proyek): tidak ada
// proyek berarti tidak ada tempat memuat scope.
func OffensiveBlock(ctx context.Context, db *store.DB, convID string) string {
	names := offensiveToolNames()
	if len(names) == 0 {
		return ""
	}
	if wsID := WorkspaceIDFor(ctx, db, convID); wsID != "" && ScopeLoaded(ctx, db, wsID) {
		return ""
	}
	var b strings.Builder
	b.WriteString("OFFENSIVE TOOLS OFFLINE — no loaded program scope for this conversation.\n")
	b.WriteString("The gateway REJECTS every offensive-class tool call until the user loads program scope (Scope panel / program sync). Do not retry these tools; use ask_user to offer loading a program scope first.\n")
	listed := 0
	for _, name := range names {
		if listed >= offensiveBlockMaxTools {
			fmt.Fprintf(&b, "- … and %d more\n", len(names)-listed)
			break
		}
		b.WriteString("- " + name + "\n")
		listed++
	}
	return strings.TrimRight(b.String(), "\n")
}

// ScopeBriefBlock merender blok KONTEKS PROGRAM SCOPE untuk system
// prompt (keluhan lapangan: guard mati → agent tidak tahu scope sama
// sekali, lalu mengira butuh API HackerOne). Berbeda dari GuardBlock:
// blok ini muncul SETIAP proyek dengan scope dimuat — guard aktif atau
// tidak. Bila guard aktif, GuardBlock sudah membawa informasi yang sama
// plus kalimat enforcement, jadi blok ini sengaja kosong untuk
// menghindari duplikasi.
//
// Isinya: identitas program, entri scope (in/excluded), eligibility
// notes, dan cara memakainya (browser session + auth profile). Bound
// sama dengan GuardBlock (blockMaxEntries/blockInstrChars).
func ScopeBriefBlock(ctx context.Context, db *store.DB, convID string) string {
	wsID := WorkspaceIDFor(ctx, db, convID)
	if wsID == "" {
		return ""
	}
	cfg, ok := Load(ctx, db, wsID)
	if !ok || !cfg.Guard {
		// guard mati: blok ini yang membawa konteks. Tanpa entri = tanpa
		// konteks (ScopeLoaded = false).
		if !ok || len(cfg.Entries) == 0 {
			return ""
		}
	} else {
		// guard aktif: GuardBlock sudah membawa scope + enforcement.
		return ""
	}

	var b strings.Builder
	b.WriteString("PROGRAM SCOPE for this project (context — the scope guard is NOT enforcing; these are the targets the user registered for bug hunting):\n")
	if cfg.Platform != "" {
		b.WriteString("Platform: " + cfg.Platform + "\n")
	}
	if cfg.Name != "" || cfg.Handle != "" {
		b.WriteString("Program: ")
		b.WriteString(cfg.Name)
		if cfg.Handle != "" {
			b.WriteString(" (handle: " + cfg.Handle + ")")
		}
		b.WriteString("\n")
	}
	if cfg.PolicyURL != "" {
		b.WriteString("Policy: " + cfg.PolicyURL + "\n")
	}
	incl, excl := 0, 0
	for _, e := range cfg.Entries {
		if e.Excluded {
			excl++
		} else {
			incl++
		}
	}
	fmt.Fprintf(&b, "In scope (%d entries, %d exclusions):\n", incl, excl)
	listed := 0
	for _, e := range cfg.Entries {
		if listed >= blockMaxEntries {
			fmt.Fprintf(&b, "- … and %d more (see the project Scope panel)\n", incl+excl-listed)
			break
		}
		if e.Excluded {
			continue
		}
		line := "- " + e.Kind + " " + e.Value
		if !e.Bounty {
			line += " (no bounty)"
		}
		b.WriteString(line + "\n")
		listed++
	}
	shown := 0
	for _, e := range cfg.Entries {
		if e.Excluded && shown < blockMaxEntries {
			b.WriteString("- EXCLUDED " + e.Kind + " " + e.Value + "\n")
			shown++
		}
	}
	n := 0
	for _, e := range cfg.Entries {
		if e.Instruction == "" || n >= blockInstrMax {
			continue
		}
		ins := e.Instruction
		if len(ins) > blockInstrChars {
			ins = ins[:blockInstrChars] + "…"
		}
		fmt.Fprintf(&b, "Eligibility note (%s %s): %s\n", e.Kind, e.Value, ins)
		n++
	}
	b.WriteString("Using this scope: read the engagement page and authenticate with the browser_* tools (the user's platform session lives in the app browser; a project auth profile can be attached via browser_open auth_profile). The HackerOne API token — when set — only powers scope sync and disclosed-report search; manual scope entries above work without it. Register targets you discover on a program page with scope_add (the write parks for user approval).\n")
	return strings.TrimRight(b.String(), "\n")
}
