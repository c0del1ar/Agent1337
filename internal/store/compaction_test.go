package store

// Round-trip kompaksi: baca saat kosong, simpan, baca ulang, timpa.
// covered_until dipakai agent untuk komparasi ULID, jadi nilainya harus
// pulih apa adanya.

import (
	"context"
	"path/filepath"
	"testing"
)

func openCompactionDB(t *testing.T) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "app.db"), nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestCompactionRoundTrip(t *testing.T) {
	db := openCompactionDB(t)
	ctx := context.Background()

	if _, ok, err := db.GetCompaction(ctx, "c_missing"); err != nil || ok {
		t.Fatalf("GetCompaction kosong = %v/%v, ingin false/nil", ok, err)
	}

	row := CompactionRow{
		ConversationID: "c_1",
		Summary:        "ringkasan percakapan awal",
		CoveredUntil:   "m_01J",
		MessageCount:   12,
		UpdatedAt:      1000,
	}
	if err := db.SaveCompaction(ctx, row); err != nil {
		t.Fatalf("SaveCompaction: %v", err)
	}

	got, ok, err := db.GetCompaction(ctx, "c_1")
	if err != nil || !ok {
		t.Fatalf("GetCompaction = %v/%v, ingin true/nil", ok, err)
	}
	if got != row {
		t.Errorf("round-trip = %+v, ingin %+v", got, row)
	}
}

// Kompaksi kedua HARUS menimpa, bukan menambah baris: ringkasan lama
// sudah tergabung di dalam ringkasan baru.
func TestCompactionUpsertReplaces(t *testing.T) {
	db := openCompactionDB(t)
	ctx := context.Background()

	first := CompactionRow{ConversationID: "c_1", Summary: "v1", CoveredUntil: "m_01A", MessageCount: 5, UpdatedAt: 1}
	if err := db.SaveCompaction(ctx, first); err != nil {
		t.Fatalf("SaveCompaction v1: %v", err)
	}
	second := CompactionRow{ConversationID: "c_1", Summary: "v1 + tambahan", CoveredUntil: "m_01Z", MessageCount: 9, UpdatedAt: 2}
	if err := db.SaveCompaction(ctx, second); err != nil {
		t.Fatalf("SaveCompaction v2: %v", err)
	}

	got, ok, err := db.GetCompaction(ctx, "c_1")
	if err != nil || !ok {
		t.Fatalf("GetCompaction = %v/%v", ok, err)
	}
	if got != second {
		t.Errorf("setelah upsert = %+v, ingin %+v", got, second)
	}

	var rows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM compaction WHERE conversation_id = ?`, "c_1").Scan(&rows); err != nil {
		t.Fatalf("count: %v", err)
	}
	if rows != 1 {
		t.Errorf("baris untuk c_1 = %d, ingin 1 (upsert, bukan append)", rows)
	}
}
