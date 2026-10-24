package programs

// Profil autentikasi per proyek (issue #28): alias + header sesi
// (cookie/bearer/pasangan header bebas). Disimpan di settings
// `programs.auth.<wsID>` — nilai TIDAK pernah diaudit, tidak pernah
// model-visible (model hanya melihat alias lewat param auth_profile;
// gateway yang me-resolve). Hapus profil = langsung tidak bisa dipakai.

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"agent1337/internal/store"
)

// Kind profil.
const (
	AuthKindCookie = "cookie"
	AuthKindBearer = "bearer"
	AuthKindHeader = "header"
)

// AuthProfile satu profil sesi.
type AuthProfile struct {
	Alias string `json:"alias"`
	Kind  string `json:"kind"` // cookie | bearer | header
	// Name hanya untuk kind=header (nama header bebas, mis. X-API-Key).
	Name  string `json:"name,omitempty"`
	Value string `json:"value"`
}

// authKey settings untuk satu proyek.
func authKey(wsID string) string { return "programs.auth." + wsID }

// LoadAuthProfiles membaca profil proyek. Config rusak = kosong.
func LoadAuthProfiles(ctx context.Context, db *store.DB, wsID string) []AuthProfile {
	raw, ok, err := db.GetSetting(ctx, authKey(wsID))
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return nil
	}
	var s string
	if json.Unmarshal([]byte(raw), &s) == nil {
		raw = s
	}
	var out []AuthProfile
	if json.Unmarshal([]byte(raw), &out) != nil {
		return nil
	}
	return out
}

// SaveAuthProfiles menulis profil proyek (validasi kind/alias).
func SaveAuthProfiles(ctx context.Context, db *store.DB, wsID string, profiles []AuthProfile) error {
	seen := map[string]bool{}
	for _, p := range profiles {
		p.Alias = strings.TrimSpace(p.Alias)
		switch p.Kind {
		case AuthKindCookie, AuthKindBearer, AuthKindHeader:
		default:
			return fmt.Errorf("auth: kind %q tidak dikenal (cookie|bearer|header)", p.Kind)
		}
		if p.Alias == "" || strings.ContainsAny(p.Alias, " \t\"") {
			return fmt.Errorf("auth: alias kosong/berisi spasi tidak sah")
		}
		if seen[p.Alias] {
			return fmt.Errorf("auth: alias %q dobel", p.Alias)
		}
		seen[p.Alias] = true
		if strings.TrimSpace(p.Value) == "" {
			return fmt.Errorf("auth: nilai profil %q kosong", p.Alias)
		}
		if p.Kind == AuthKindHeader && strings.TrimSpace(p.Name) == "" {
			return fmt.Errorf("auth: kind header butuh nama header")
		}
	}
	sort.Slice(profiles, func(i, j int) bool { return profiles[i].Alias < profiles[j].Alias })
	b, err := json.Marshal(profiles)
	if err != nil {
		return err
	}
	return db.SetSetting(ctx, authKey(wsID), string(b))
}

// ResolveAuthProfile mencari alias dan mengembalikan nama+nilai header
// jadi. ok=false: alias tidak ada (atau proyek tanpa profil).
func ResolveAuthProfile(ctx context.Context, db *store.DB, wsID, alias string) (name, value string, ok bool) {
	alias = strings.TrimSpace(alias)
	if alias == "" {
		return "", "", false
	}
	for _, p := range LoadAuthProfiles(ctx, db, wsID) {
		if p.Alias != alias {
			continue
		}
		switch p.Kind {
		case AuthKindCookie:
			return "Cookie", p.Value, true
		case AuthKindBearer:
			if strings.HasPrefix(strings.ToLower(p.Value), "bearer ") {
				return "Authorization", p.Value, true
			}
			return "Authorization", "Bearer " + p.Value, true
		default:
			return p.Name, p.Value, true
		}
	}
	return "", "", false
}

// AuthAliases daftar alias profil (untuk deskripsi/diagnostik — nilai
// tidak ikut).
func AuthAliases(ctx context.Context, db *store.DB, wsID string) []string {
	out := []string{}
	for _, p := range LoadAuthProfiles(ctx, db, wsID) {
		out = append(out, p.Alias)
	}
	return out
}
