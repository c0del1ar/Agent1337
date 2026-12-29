package store

// Round-trip migrasi (target PLAN/08 §5.2: "store migration round-trip 100%"):
// buka DB kosong → semua migrasi terterap → buka lagi → tidak ada yang
// berubah. Selain itu: tabel hasil migrasi benar-benar ada, backup pra-migrasi
// dibuat hanya saat ada migrasi pending, dan penomoran/nama file migration
// dibaca dengan benar.

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const latestMigrationVersion = 22

func openAtPath(t *testing.T, path string) *DB {
	t.Helper()
	db, err := Open(path, nil)
	if err != nil {
		t.Fatalf("Open(%s): %v", path, err)
	}
	return db
}

func TestMigrationFreshOpenAppliesEverything(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.db")
	db := openAtPath(t, path)
	defer db.Close()

	v, err := db.userVersion()
	if err != nil {
		t.Fatalf("userVersion: %v", err)
	}
	if v != latestMigrationVersion {
		t.Errorf("user_version = %d, ingin %d (semua migrasi harus terterap)", v, latestMigrationVersion)
	}

	// Tabel inti hasil migrasi harus benar-benar ada.
	for _, table := range []string{"tasks", "messages", "agents", "task_logs", "artifacts", "task_results", "compaction", "reports", "traffic_flows", "finding_traffic", "assets", "asset_edges", "exploration_nodes", "coverage_entries", "finding_retests", "runs", "run_events", "asset_observations", "finding_assets"} {
		var n int
		err := db.QueryRow(
			`SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&n)
		if err != nil {
			t.Fatalf("cek tabel %s: %v", table, err)
		}
		if n != 1 {
			t.Errorf("tabel %q tidak ada setelah migrasi", table)
		}
	}

	// Migrasi fresh SELALU membuat backup pra-migrasi.
	bak := path + ".bak"
	info, err := os.Stat(bak)
	if err != nil {
		t.Fatalf("backup pra-migrasi tidak dibuat: %v", err)
	}
	if info.Size() == 0 {
		t.Error("backup pra-migrasi kosong")
	}
	head, err := os.ReadFile(bak)
	if err != nil || len(head) < 16 || string(head[:15]) != "SQLite format 3" {
		t.Errorf("backup bukan file SQLite yang sah: %v %q", err, string(head[:min(16, len(head))]))
	}
}

// TestMigrationReopenIsNoOp: membuka ulang DB yang sudah termigrasi tidak
// boleh menjalankan migrasi lagi — termasuk tidak menimpa backup.
func TestMigrationReopenIsNoOp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.db")

	first := openAtPath(t, path)
	if _, err := first.Exec(`INSERT INTO conversations (id, title, created_at, updated_at) VALUES ('c1','t',1,1)`); err != nil {
		t.Fatalf("seed: %v", err)
	}
	first.Close()

	bak := path + ".bak"
	before, err := os.Stat(bak)
	if err != nil {
		t.Fatalf("backup pertama: %v", err)
	}
	beforeHead, err := os.ReadFile(bak)
	if err != nil {
		t.Fatal(err)
	}

	second := openAtPath(t, path)
	defer second.Close()

	v, err := second.userVersion()
	if err != nil {
		t.Fatal(err)
	}
	if v != latestMigrationVersion {
		t.Errorf("user_version berubah saat reopen: %d", v)
	}
	// Data harus selamat.
	var title string
	if err := second.QueryRow(`SELECT title FROM conversations WHERE id='c1'`).Scan(&title); err != nil {
		t.Fatalf("data hilang setelah reopen: %v", err)
	}
	if title != "t" {
		t.Errorf("title = %q, ingin t", title)
	}
	// Backup TIDAK boleh ditimpa saat tidak ada migrasi pending.
	after, err := os.Stat(bak)
	if err != nil {
		t.Fatalf("backup hilang: %v", err)
	}
	afterHead, err := os.ReadFile(bak)
	if err != nil {
		t.Fatal(err)
	}
	if len(beforeHead) != len(afterHead) || before.ModTime() != after.ModTime() {
		t.Error("backup ditimpa saat reopen padahal tidak ada migrasi pending")
	}
}

func TestMigration22VersionsExistingCompaction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.db")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { legacy.Close() })
	migrations, err := pendingMigrations(0)
	if err != nil {
		t.Fatal(err)
	}
	db := &DB{DB: legacy}
	for _, migration := range migrations {
		if migration.version >= 22 {
			break
		}
		if err := db.apply(migration); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := legacy.Exec(`
		INSERT INTO compaction (conversation_id, summary, covered_until, message_count, updated_at)
		VALUES ('workshop', 'Keep the notes.', 'm_old', 3, 100)`); err != nil {
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}

	upgraded := openAtPath(t, path)
	defer upgraded.Close()
	row, ok, err := upgraded.GetCompaction(t.Context(), "workshop")
	want := CompactionRow{
		ConversationID: "workshop", Summary: "Keep the notes.", CoveredUntil: "m_old",
		MessageCount: 3, UpdatedAt: 100, FormatVersion: 1,
	}
	if err != nil || !ok || row != want {
		t.Fatalf("migrated compaction = %+v, found %t, error %v; want %+v", row, ok, err, want)
	}
}

func TestPendingMigrationsOrderingAndNames(t *testing.T) {
	all, err := pendingMigrations(0)
	if err != nil {
		t.Fatalf("pendingMigrations(0): %v", err)
	}
	if len(all) != latestMigrationVersion {
		t.Fatalf("jumlah migrasi = %d, ingin %d", len(all), latestMigrationVersion)
	}
	wantNames := []string{"init", "detection", "gate", "agents", "samples", "compaction", "workspaces", "reasoning", "reports", "findings", "findings_lifecycle", "traffic", "graph", "findings_retest", "private_sessions", "message_error_kind", "runs", "evidence_lookup", "investigation_links", "run_runtime", "chat_submissions", "compaction_format_version"}
	for i, m := range all {
		if m.version != i+1 {
			t.Errorf("migrasi[%d].version = %d, ingin %d (harus terurut naik)", i, m.version, i+1)
		}
		if m.name != wantNames[i] {
			t.Errorf("migrasi[%d].name = %q, ingin %q", i, m.name, wantNames[i])
		}
		if m.script == "" {
			t.Errorf("migrasi %d kosong skripnya", m.version)
		}
	}
}

func TestPendingMigrationsFromMidpoint(t *testing.T) {
	got, err := pendingMigrations(3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != latestMigrationVersion-3 {
		t.Fatalf("pendingMigrations(3) = %d migrasi, ingin %d", len(got), latestMigrationVersion-3)
	}
	for i, m := range got {
		if m.version != i+4 {
			t.Fatalf("pendingMigrations(3)[%d].version = %d, ingin %d", i, m.version, i+4)
		}
	}
	none, err := pendingMigrations(latestMigrationVersion)
	if err != nil {
		t.Fatal(err)
	}
	if len(none) != 0 {
		t.Errorf("pendingMigrations(%d) = %+v, ingin kosong", latestMigrationVersion, none)
	}
	beyond, err := pendingMigrations(999)
	if err != nil {
		t.Fatal(err)
	}
	if len(beyond) != 0 {
		t.Errorf("current > version terakhir = %+v, ingin kosong", beyond)
	}
}

func TestParseVersion(t *testing.T) {
	ok := map[string]int{
		"0001_init.sql":       1,
		"0005_samples.sql":    5,
		"0006_compaction.sql": 6,
		"12_x.sql":            12,
		"9_a.sql":             9,
	}
	for name, want := range ok {
		got, err := parseVersion(name)
		if err != nil || got != want {
			t.Errorf("parseVersion(%q) = %d, %v; ingin %d", name, got, err, want)
		}
	}
	for _, bad := range []string{"", "noseparator.sql", "_leading.sql", "abc_x.sql", "-1_x.sql"} {
		if _, err := parseVersion(bad); err == nil {
			t.Errorf("parseVersion(%q) diterima, ingin error", bad)
		}
	}
}

// TestMigrationBackupFailureAbortsOpen: kalau backup pra-migrasi gagal,
// migrasi HARUS berhenti — bukan lanjut menerapkan skrip di atas DB yang
// tanpa backup. Jalur backup dikepung dengan direktori non-empty supaya
// os.Remove pada target backup gagal.
func TestMigrationBackupFailureAbortsOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.db")
	if err := os.MkdirAll(path+".bak", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path+".bak", "blocker"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	db, err := Open(path, nil)
	if err == nil {
		db.Close()
		t.Fatal("Open berhasil padahal backup pra-migrasi gagal")
	}
	if !strings.Contains(err.Error(), "pre-migration backup") {
		t.Errorf("err = %v, ingin gagal pre-migration backup", err)
	}
}
