package gateway

// Gerbang file-harness vs mode otonomi: kontrak mode harus diikuti —
//   plan     → edit/write DITOLAK (tool eksekusi non-info),
//   cautious → selalu diparkir untuk persetujuan,
//   standard → diparkir (RiskHigh manifest) + diff preview di params,
//   full     → langsung dieksekusi tanpa persetujuan (audit tetap).

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"agent1337/internal/registry"
	"agent1337/internal/store"
	"agent1337/internal/tools"
)

// fsHarnessRegOnce menjaga helper tetap idempoten. Registry tool bersifat
// fixed dan Register memancarkan panic pada nama duplikat, jadi helper yang
// dipakai lebih dari satu test harus cukup dieksekusi sekali — pola yang sama
// dengan registerDiscoverHosts/chainRegOnce/cov2Once.
var fsHarnessRegOnce sync.Once

func registerFSHarnessTools() {
	fsHarnessRegOnce.Do(func() {
		registry.Register(tools.ListFiles())
		registry.Register(tools.ReadFile())
		registry.Register(tools.WriteFile())
		registry.Register(tools.EditFile())
	})
}

func TestFileToolGateFollowsMode(t *testing.T) {
	registerFSHarnessTools()
	g, db := newBareGateway(t)
	ctx := context.Background()

	// convID kosong → ModeFor membaca setting global "agent.mode", yang
	// diganti antar-fase test. Tanpa setting = standard.
	setMode := func(m string) {
		v := `"` + m + `"`
		if m == "standard" {
			if err := db.SetSetting(ctx, "agent.mode", ""); err != nil {
				t.Fatal(err)
			}
			return
		}
		if err := db.SetSetting(ctx, "agent.mode", v); err != nil {
			t.Fatal(err)
		}
	}

	dir := t.TempDir()
	folder := store.Attachment{
		ID: "a_chal", Filename: "chal", Path: dir, Kind: "folder", CreatedAt: 1,
	}
	// Target edit harus ada sebelum resolveSampleRef (stat saat resolve).
	if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte("alpha"), 0o644); err != nil {
		t.Fatal(err)
	}

	// --- standard: diparkir + diff preview di params ---
	res := g.Execute(ctx, "edit_file", map[string]any{
		"file":       "chal/note.txt",
		"old_string": "alpha",
		"new_string": "beta",
	}, "", []store.Attachment{folder})
	if res.Status != "pending_confirmation" {
		t.Fatalf("standard: status = %s (%s), ingin pending_confirmation", res.Status, res.Error)
	}
	// Task params membawa diff — sumber kartu persetujuan.
	tk, err := db.GetTask(ctx, res.TaskID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	var params map[string]any
	if err := json.Unmarshal([]byte(tk.Params), &params); err != nil {
		t.Fatalf("unmarshal params: %v", err)
	}
	d, _ := params["diff"].(string)
	if !strings.Contains(d, "-alpha") || !strings.Contains(d, "+beta") {
		t.Errorf("diff di params = %q", d)
	}

	// --- cautious: tetap diparkir ---
	setMode("cautious")
	res = g.Execute(ctx, "write_file", map[string]any{
		"root": "chal", "rel_path": "new.txt", "content": "hi",
	}, "", []store.Attachment{folder})
	if res.Status != "pending_confirmation" {
		t.Fatalf("cautious: status = %s, ingin pending_confirmation", res.Status)
	}

	// --- plan: ditolak (tool eksekusi non-info) ---
	setMode("plan")
	res = g.Execute(ctx, "write_file", map[string]any{
		"root": "chal", "rel_path": "new.txt", "content": "hi",
	}, "", []store.Attachment{folder})
	if res.Status != "rejected" {
		t.Fatalf("plan: status = %s, ingin rejected", res.Status)
	}

	// --- full: langsung dieksekusi, file benar-benar tertulis ---
	setMode("full")
	res = g.Execute(ctx, "edit_file", map[string]any{
		"file":       "chal/note.txt",
		"old_string": "alpha",
		"new_string": "beta",
	}, "", []store.Attachment{folder})
	if res.Status != "ok" {
		t.Fatalf("full: status = %s (%s), ingin eksekusi langsung", res.Status, res.Error)
	}
	b, err := os.ReadFile(filepath.Join(dir, "note.txt"))
	if err != nil || string(b) != "beta" {
		t.Errorf("full: isi file = %q, %v; ingin diubah tanpa approval", b, err)
	}
}
