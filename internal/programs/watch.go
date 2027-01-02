package programs

// Watcher perubahan scope program (issue #30): per-project opt-in,
// diff terhadap entri synced tersimpan, delta terakhir disimpan di
// config + event audit programs.delta. Tanpa notifikasi eksternal
// (webhook/email) di v1 — delta terlihat di panel Scope proyek.
// Berhenti otomatis saat proyek dilepas: settings scope-nya dihapus
// WorkspaceRemove, jadi proyek tidak lagi terlihat WatchedProjects.

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"agent1337/internal/store"
)

// WatchInterval default dan tick loop.
const (
	WatchDefaultIntervalS = int64(6 * time.Hour / time.Second)
	watchTick             = 15 * time.Minute
)

// ScopeChange satu entri yang berubah field-nya.
type ScopeChange struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
	Field string `json:"field"` // bounty | excluded | maxSeverity
	From  string `json:"from"`
	To    string `json:"to"`
}

// DeltaScope perbedaan dua set entri synced.
type DeltaScope struct {
	Added   []ScopeEntry  `json:"added,omitempty"`
	Removed []ScopeEntry  `json:"removed,omitempty"`
	Changed []ScopeChange `json:"changed,omitempty"`
	At      int64         `json:"at"`
}

// Empty melapor tidak ada perubahan.
func (d DeltaScope) Empty() bool {
	return len(d.Added) == 0 && len(d.Removed) == 0 && len(d.Changed) == 0
}

// DiffScopes membandingkan dua set entri (kunci Kind+Value, value
// lowercase). Field yang dibandingkan: bounty, excluded, maxSeverity.
// Deterministik: daftar hasil terurut (added/removed) dan field
// dibanding urut tetap.
func DiffScopes(old, cur []ScopeEntry) DeltaScope {
	key := func(e ScopeEntry) string {
		return e.Kind + "|" + strings.ToLower(strings.TrimSpace(e.Value))
	}
	oldMap := map[string]ScopeEntry{}
	for _, e := range old {
		oldMap[key(e)] = e
	}
	curMap := map[string]ScopeEntry{}
	for _, e := range cur {
		curMap[key(e)] = e
	}
	var d DeltaScope
	for k, n := range curMap {
		o, ok := oldMap[k]
		if !ok {
			d.Added = append(d.Added, n)
			continue
		}
		if o.Bounty != n.Bounty {
			d.Changed = append(d.Changed, ScopeChange{Kind: n.Kind, Value: n.Value,
				Field: "bounty", From: boolStr(o.Bounty), To: boolStr(n.Bounty)})
		}
		if o.Excluded != n.Excluded {
			d.Changed = append(d.Changed, ScopeChange{Kind: n.Kind, Value: n.Value,
				Field: "excluded", From: boolStr(o.Excluded), To: boolStr(n.Excluded)})
		}
		if o.MaxSeverity != n.MaxSeverity {
			d.Changed = append(d.Changed, ScopeChange{Kind: n.Kind, Value: n.Value,
				Field: "maxSeverity", From: o.MaxSeverity, To: n.MaxSeverity})
		}
	}
	for k, o := range oldMap {
		if _, ok := curMap[k]; !ok {
			d.Removed = append(d.Removed, o)
		}
	}
	sortScopeEntries(d.Added)
	sortScopeEntries(d.Removed)
	return d
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func sortScopeEntries(list []ScopeEntry) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && list[j-1].Kind+"|"+list[j-1].Value > list[j].Kind+"|"+list[j].Value; j-- {
			list[j-1], list[j] = list[j], list[j-1]
		}
	}
}

// WatchedProject satu proyek yang watch-nya aktif.
type WatchedProject struct {
	ID     string
	Config ScopeConfig
}

// WatchedProjects membaca registri workspaces (settings) dan mengembalikan
// proyek dengan Watch nyala. Registri diparse di sini (bukan di main)
// supaya watcher berdiri sendiri — bentuknya kecil dan stabil.
func WatchedProjects(ctx context.Context, db *store.DB) []WatchedProject {
	raw, ok, err := db.GetSetting(ctx, "workspaces.list")
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return nil
	}
	var s string
	if json.Unmarshal([]byte(raw), &s) == nil {
		raw = s
	}
	var entries []struct {
		ID string `json:"id"`
	}
	if json.Unmarshal([]byte(raw), &entries) != nil {
		return nil
	}
	var out []WatchedProject
	for _, e := range entries {
		if e.ID == "" {
			continue
		}
		cfg, ok := Load(ctx, db, e.ID)
		if !ok || !cfg.Watch {
			continue
		}
		out = append(out, WatchedProject{ID: e.ID, Config: cfg})
	}
	return out
}

// SyncAndDiff sinkron H1 satu proyek dan menghitung delta terhadap
// entri synced yang tersimpan, lalu MENYIMPAN config hasil (entri manual
// dipertahankan; LastCheckAt maju; delta kosong TIDAK menimpa delta
// lama yang mungkin belum dibaca user). Sync PERTAMA (belum ada entri
// synced) menghasilkan delta kosong — impor awal bukan "perubahan".
func SyncAndDiff(ctx context.Context, db *store.DB, wsID, token string, client *http.Client) (ScopeConfig, DeltaScope, error) {
	old, _ := Load(ctx, db, wsID)
	var oldSynced []ScopeEntry
	for _, e := range old.Entries {
		if e.Source == "synced" {
			oldSynced = append(oldSynced, e)
		}
	}
	synced, err := SyncHackerOne(ctx, client, token, old.Handle)
	if err != nil {
		return old, DeltaScope{}, err
	}
	now := time.Now().Unix()
	merged := ScopeConfig{
		Guard: old.Guard, BugHunting: old.BugHunting, Watch: old.Watch, Platform: synced.Platform,
		Handle: synced.Handle, Name: synced.Name, PolicyURL: synced.PolicyURL,
		SyncedAt: synced.SyncedAt, WatchIntervalS: old.WatchIntervalS,
		LastCheckAt: now, LastDelta: old.LastDelta,
	}
	for _, e := range old.Entries {
		if e.Source != "synced" {
			merged.Entries = append(merged.Entries, e)
		}
	}
	merged.Entries = append(merged.Entries, synced.Entries...)

	var d DeltaScope
	if len(oldSynced) > 0 {
		d = DiffScopes(oldSynced, synced.Entries)
		d.At = now
		if !d.Empty() {
			merged.LastDelta = d
		}
	}
	if err := Save(ctx, db, wsID, merged); err != nil {
		return merged, d, err
	}
	return merged, d, nil
}

// MarkChecked maju LastCheckAt tanpa menyentuh delta (dipakai saat
// sync GAGAL supaya error tidak diulang tiap tick — dan saat delta
// kosong, yang sudah ditangani SyncAndDiff).
func MarkChecked(ctx context.Context, db *store.DB, wsID string, at int64) error {
	cfg, ok := Load(ctx, db, wsID)
	if !ok {
		return nil
	}
	cfg.LastCheckAt = at
	return Save(ctx, db, wsID, cfg)
}

// WatchOnce satu putaran untuk semua proyek watch yang sudah jatuh
// tempo. Mengembalikan jumlah proyek dengan delta. audit di-inject
// pemanggil (main) supaya package bebas dependensi audit.
func WatchOnce(ctx context.Context, db *store.DB, token string, client *http.Client, audit func(wsID string, d DeltaScope)) int {
	n := 0
	for _, w := range WatchedProjects(ctx, db) {
		interval := time.Duration(w.Config.WatchIntervalS) * time.Second
		if interval <= 0 {
			interval = time.Duration(WatchDefaultIntervalS) * time.Second
		}
		if time.Since(time.Unix(w.Config.LastCheckAt, 0)) < interval {
			continue
		}
		_, d, err := SyncAndDiff(ctx, db, w.ID, token, client)
		if err != nil {
			_ = MarkChecked(ctx, db, w.ID, time.Now().Unix())
			continue
		}
		if !d.Empty() {
			n++
			if audit != nil {
				audit(w.ID, d)
			}
		}
	}
	return n
}

// StartWatcher menjalankan WatchOnce tiap watchTick sampai ctx selesai.
// Token dibaca ulang tiap putaran supaya rotasi berlaku tanpa restart.
func StartWatcher(ctx context.Context, db *store.DB, _ *slog.Logger, audit func(wsID string, d DeltaScope)) <-chan struct{} {
	client := &http.Client{Timeout: syncTimeout}
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(watchTick)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				token := readHackerOneToken(ctx, db)
				if token == "" {
					continue // tanpa token watch menunggu, bukan spam error
				}
				WatchOnce(ctx, db, token, client, audit)
			}
		}
	}()
	return done
}

// readHackerOneToken membaca token H1 dari settings (JSON string).
func readHackerOneToken(ctx context.Context, db *store.DB) string {
	raw, ok, err := db.GetSetting(ctx, SettingHackerOneToken)
	if err != nil || !ok {
		return ""
	}
	var s string
	if json.Unmarshal([]byte(raw), &s) != nil {
		return raw
	}
	return s
}
