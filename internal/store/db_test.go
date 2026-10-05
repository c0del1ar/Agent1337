package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func openTestDB(t *testing.T) *DB {
	t.Helper()
	dir := t.TempDir()
	d, err := Open(filepath.Join(dir, "app.db"), nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func TestOpenMigratesAndIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.db")

	d, err := Open(path, nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	v, err := d.userVersion()
	if err != nil {
		t.Fatalf("userVersion: %v", err)
	}
	// Versi terbaru = jumlah migrasi embedded; longgar agar tidak rapuh
	// saat migrasi baru ditambah.
	if v < 1 {
		t.Fatalf("user_version = %d, want >=1", v)
	}
	latest := v
	d.Close()

	// Buka ulang: migrasi tidak boleh jalan lagi (tidak ada error, user_version tetap).
	d2, err := Open(path, nil)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer d2.Close()
	v2, _ := d2.userVersion()
	if v2 != latest {
		t.Fatalf("user_version after reopen = %d, want %d", v2, latest)
	}
}

func TestOpenCreatesBackupBeforeMigration(t *testing.T) {
	dir := t.TempDir()
	d, err := Open(filepath.Join(dir, "app.db"), nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()
	if _, err := os.Stat(filepath.Join(dir, "app.db.bak")); err != nil {
		t.Fatalf("backup file not created: %v", err)
	}
}

func TestDetectionColumnsExist(t *testing.T) {
	d := openTestDB(t)
	for _, col := range []string{"detection", "detection_note", "detection_rule"} {
		var name string
		rows, err := d.Query(`PRAGMA table_info(tasks)`)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for rows.Next() {
			var cid int
			var cname, ctype string
			var notnull, pk int
			var dflt any
			if err := rows.Scan(&cid, &cname, &ctype, &notnull, &dflt, &pk); err != nil {
				t.Fatal(err)
			}
			if cname == col {
				found = true
				name = cname
			}
		}
		rows.Close()
		if !found {
			t.Fatalf("kolom %s tidak ada di tasks", col)
		}
		_ = name
	}
}

func TestMigrationCreatesAllTables(t *testing.T) {
	d := openTestDB(t)
	want := []string{
		"conversations", "messages", "attachments", "tasks",
		"task_counters", "task_results", "task_logs", "artifacts",
		"scope", "settings", "audit",
	}
	for _, table := range want {
		var name string
		err := d.QueryRow(
			`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&name)
		if err != nil {
			t.Fatalf("table %s missing: %v", table, err)
		}
	}
}

func TestSettingsRoundtrip(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()

	if _, ok, err := d.GetSetting(ctx, "theme"); err != nil || ok {
		t.Fatalf("GetSetting on empty = (%v, %v), want (false, nil)", ok, err)
	}
	if err := d.SetSetting(ctx, "theme", `"dark"`); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	v, ok, err := d.GetSetting(ctx, "theme")
	if err != nil || !ok || v != `"dark"` {
		t.Fatalf("GetSetting = (%q, %v, %v)", v, ok, err)
	}
	// Upsert.
	if err := d.SetSetting(ctx, "theme", `"light"`); err != nil {
		t.Fatalf("SetSetting upsert: %v", err)
	}
	all, err := d.AllSettings(ctx)
	if err != nil {
		t.Fatalf("AllSettings: %v", err)
	}
	if len(all) != 1 || all["theme"] != `"light"` {
		t.Fatalf("AllSettings = %v", all)
	}
}

func TestInsertAudit(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	if err := d.InsertAudit(ctx, nowUnix(), "settings.change", "", "", `{"theme":"dark"}`, "ok"); err != nil {
		t.Fatalf("InsertAudit: %v", err)
	}
	var n int
	if err := d.QueryRow(`SELECT COUNT(*) FROM audit`).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 1 {
		t.Fatalf("audit rows = %d, want 1", n)
	}
}

func TestForeignKeysEnforced(t *testing.T) {
	d := openTestDB(t)
	_, err := d.Exec(`INSERT INTO messages (id, conversation_id, role, content, created_at)
		VALUES ('m_1', 'c_missing', 'user', 'x', 0)`)
	if err == nil {
		t.Fatal("FK violation accepted: foreign_keys pragma not active")
	}
}

// TestAttachmentKindRoundTrip (M-A): kind lampiran ("sample"/"targets")
// tersimpan dan terbaca kembali — baris lama (sebelum kolom ada) jatuh ke
// default "targets".
func TestAttachmentKindRoundTrip(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	ctx := context.Background()
	if _, err := db.CreateConversation(ctx, "k", ""); err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}

	att := Attachment{
		ID: "a_sample1", Filename: "sample.bin", Path: "/ws/Attachments/sample.bin",
		SHA256: "abc", SizeBytes: 12, Kind: "sample", CreatedAt: 1,
	}
	if err := db.InsertAttachment(ctx, att); err != nil {
		t.Fatalf("InsertAttachment: %v", err)
	}
	got, err := db.GetAttachment(ctx, "a_sample1")
	if err != nil {
		t.Fatalf("GetAttachment: %v", err)
	}
	if got.Kind != "sample" {
		t.Errorf("kind = %q, ingin sample", got.Kind)
	}

	// Default kolom: insert tanpa kind eksplisit (baris lama) → targets.
	att2 := Attachment{ID: "a_legacy1", Filename: "t.txt", Path: "/ws/t.txt",
		SHA256: "d", SizeBytes: 3, CreatedAt: 2}
	if err := db.InsertAttachment(ctx, att2); err != nil {
		t.Fatalf("InsertAttachment legacy: %v", err)
	}
	got2, err := db.GetAttachment(ctx, "a_legacy1")
	if err != nil {
		t.Fatalf("GetAttachment legacy: %v", err)
	}
	if got2.Kind != "targets" {
		t.Errorf("kind legacy = %q, ingin targets (default kolom)", got2.Kind)
	}
}
