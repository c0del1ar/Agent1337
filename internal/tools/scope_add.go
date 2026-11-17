package tools

// scope_add — daftarkan target yang dibaca agent dari halaman
// program/engagement ke Program Scope proyek (bug-bounty flow, ADR
// 0002/0003 + §5.1). Alur yang didukung: agent browser_open halaman
// engagement → snapshot memuat tabel scope → agent mengajukan entri
// lewat tool ini → user menyetujui (RiskHigh: menulis config proyek,
// memperluas allowlist saat guard aktif) → scope tersimpan dan
// otomatis jadi konteks system prompt giliran berikutnya.
//
// Penulisan lewat closure registry.ScopeSaveFunc di Extra["scope_save"]
// (gateway yang membangunnya terikat proyek percakapan) — dedupe,
// validasi per entri, dan audit scope.change ada di closure.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"agent1337/internal/registry"
)

// scopeMaxEntries batas satu pemanggilan — halaman program bisa panjang,
// tapi konteks scope ter-bound (blockMaxEntries di prompt block).
const scopeMaxEntries = 200

// scopeKinds enum kind entri — sama dengan programs.
var scopeKinds = []string{
	"domain", "wildcard_domain", "url", "cidr", "mobile_app", "other",
}

func scopeEntriesSchema() map[string]any {
	kindEnum := append([]string{}, scopeKinds...)
	return map[string]any{
		"type": "array",
		"items": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"kind": map[string]any{
					"type":        "string",
					"enum":        kindEnum,
					"description": "Target type: domain, wildcard_domain (subdomain sweep), url (single endpoint), cidr, mobile_app, other",
				},
				"value": map[string]any{
					"type":        "string",
					"description": "The target as written on the program page (e.g. example.com, *.api.example.com, 203.0.113.0/24)",
				},
				"excluded": map[string]any{
					"type":        "boolean",
					"description": "true for out-of-scope / forbidden targets — exclusions always win",
				},
			},
			"required": []string{"kind", "value"},
		},
	}
}

// parseScopeEntries normalisasi nilai ParamJSON ([]any maupun
// []registry.ScopeEntryDraft) ke draft — pola parseTodoItems.
func parseScopeEntries(raw any) ([]registry.ScopeEntryDraft, error) {
	if raw == nil {
		return nil, errors.New("entries wajib diisi")
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("entries bukan JSON yang valid: %w", err)
	}
	var list []registry.ScopeEntryDraft
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, errors.New("entries harus berupa array objek {kind, value, excluded?}")
	}
	if len(list) == 0 {
		return nil, errors.New("entries kosong — baca dulu tabel scope dari halaman program")
	}
	if len(list) > scopeMaxEntries {
		return nil, fmt.Errorf("entries maksimal %d item (dikirim %d) — kirim yang paling relevan", scopeMaxEntries, len(list))
	}
	for i := range list {
		d := &list[i]
		d.Kind = strings.ToLower(strings.TrimSpace(d.Kind))
		d.Value = strings.TrimSpace(d.Value)
		switch d.Kind {
		case scopeKinds[0], scopeKinds[1], scopeKinds[2], scopeKinds[3], scopeKinds[4], scopeKinds[5]:
		default:
			return nil, fmt.Errorf("entries[%d].kind %q tidak dikenal — pakai: domain, wildcard_domain, url, cidr, mobile_app, other", i, d.Kind)
		}
		if d.Value == "" {
			return nil, fmt.Errorf("entries[%d].value kosong", i)
		}
	}
	return list, nil
}

// ScopeAdd mengembalikan definisi tool `scope_add`.
func ScopeAdd() *registry.Tool {
	return &registry.Tool{
		Name:      "scope_add",
		Version:   "1.0.0",
		Category:  "utility",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskHigh,
		InputKind: registry.InputNone,
		Description: "Register targets into this project's Program Scope — parsed from a program/engagement page you read with the browser tools. " +
			"Adds in-scope and excluded entries (deduplicated), optionally sets program metadata, and requires user approval since it expands the project's authorization list. " +
			"The saved scope is injected into your system prompt for this project's conversations.",
		Params: []registry.Param{
			{Name: "entries", Type: registry.ParamJSON, Required: true, Schema: scopeEntriesSchema(),
				Description: "Array of {kind, value, excluded?} parsed from the program page"},
			{Name: "platform", Type: registry.ParamString,
				Description: "Optional program platform (e.g. bugcrowd, hackerone) — sets program metadata"},
			{Name: "handle", Type: registry.ParamString,
				Description: "Optional program handle on the platform"},
			{Name: "program_name", Type: registry.ParamString,
				Description: "Optional human program name"},
			{Name: "policy_url", Type: registry.ParamString,
				Description: "Optional policy URL from the program page"},
		},
		Run: runScopeAdd,
	}
}

func runScopeAdd(_ context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	entries, err := parseScopeEntries(in.Params["entries"])
	if err != nil {
		return registry.Output{}, err
	}
	if in.Extra == nil {
		return registry.Output{}, errScopeUnavailable
	}
	fn, _ := in.Extra["scope_save"].(registry.ScopeSaveFunc)
	if fn == nil {
		return registry.Output{}, errScopeUnavailable
	}
	var meta registry.ScopeMeta
	if v := strParam(in.Params, "platform", ""); v != "" {
		meta.Platform = v
	}
	if v := strParam(in.Params, "handle", ""); v != "" {
		meta.Handle = v
	}
	if v := strParam(in.Params, "program_name", ""); v != "" {
		meta.Name = v
	}
	if v := strParam(in.Params, "policy_url", ""); v != "" {
		meta.PolicyURL = v
	}
	res, err := fn(entries, meta)
	if err != nil {
		return registry.Output{}, err
	}
	counters := map[string]int64{
		"added":      int64(res.Added),
		"duplicates": int64(res.Duplicates),
	}
	fields := map[string]any{
		"added":      res.Added,
		"duplicates": res.Duplicates,
		"total":      res.Total,
	}
	notes := []string{
		fmt.Sprintf("%d entri baru terdaftar (%d duplikat dilewati). Program Scope sekarang %d entri.",
			res.Added, res.Duplicates, res.Total),
		"Scope ini otomatis jadi konteks system prompt percakapan proyek ini — target di luar daftar tidak dianggap authorized.",
	}
	if res.Added > 0 && res.Duplicates == 0 {
		notes = append(notes, "Target baru terdaftar — konfirmasi ke user bahwa scope sudah siap sebelum mulai scanning.")
	}
	return registry.Output{Summary: browserSummarySpec("scope_add", fields, counters, notes)}, nil
}

// errScopeUnavailable pesan untuk pemanggilan di luar percakapan proyek.
var errScopeUnavailable = fmt.Errorf(
	"scope_add butuh percakapan proyek (scope disimpan per proyek) — buka/muat project scope dulu, atau jalankan di percakapan dalam project",
)
