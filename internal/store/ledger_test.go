package store

import (
	"context"
	"testing"
)

// TestListTaskLedgerBatchesCountersAndArtifacts memastikan ledger mengambil
// counter dan artifact untuk SEMUA task dalam satu panggilan, dengan
// pemetaan per task yang benar. Sebelumnya pemanggil melakukan 1+2N query
// (GetCounters + ListArtifacts per task) tiap giliran.
func TestListTaskLedgerBatchesCountersAndArtifacts(t *testing.T) {
	db := openRTDB(t)
	ctx := context.Background()
	convID := seedConv(t, db)

	ids := []string{"led_a", "led_b", "led_c"}
	for i, id := range ids {
		if err := db.CreateTask(ctx, Task{
			ID: id, ConversationID: strp(convID), Tool: "port_scan",
			Status: "done", CreatedAt: int64(i + 1),
		}); err != nil {
			t.Fatalf("CreateTask %s: %v", id, err)
		}
	}
	// Task percakapan lain: tidak boleh ikut terbawa.
	if err := db.CreateTask(ctx, Task{
		ID: "led_other", ConversationID: strp(seedConv(t, db)), Tool: "port_scan",
		Status: "done", CreatedAt: 99,
	}); err != nil {
		t.Fatalf("CreateTask other: %v", err)
	}

	if err := db.UpsertCounters(ctx, "led_a", map[string]int64{"hosts": 3, "open": 2}); err != nil {
		t.Fatalf("UpsertCounters: %v", err)
	}
	if err := db.UpsertCounters(ctx, "led_c", map[string]int64{"errors": 1}); err != nil {
		t.Fatalf("UpsertCounters c: %v", err)
	}
	for _, a := range []Artifact{
		{ID: "art_1", TaskID: "led_a", Name: "scan.json", Path: "/tmp/1", Kind: "json", CreatedAt: 1},
		{ID: "art_2", TaskID: "led_a", Name: "hosts.csv", Path: "/tmp/2", Kind: "csv", CreatedAt: 2},
		{ID: "art_3", TaskID: "led_b", Name: "report.md", Path: "/tmp/3", Kind: "md", CreatedAt: 3},
	} {
		if err := db.InsertArtifact(ctx, a); err != nil {
			t.Fatalf("InsertArtifact %s: %v", a.ID, err)
		}
	}

	rows, err := db.ListTaskLedger(ctx, convID, 50)
	if err != nil {
		t.Fatalf("ListTaskLedger: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("ListTaskLedger = %d rows, ingin 3 (task percakapan lain tidak ikut)", len(rows))
	}
	// Urutan: terbaru dulu.
	if rows[0].ID != "led_c" || rows[2].ID != "led_a" {
		t.Fatalf("urutan ledger = %s..%s, ingin led_c..led_a", rows[0].ID, rows[2].ID)
	}

	byID := map[string]TaskLedgerRow{}
	for _, r := range rows {
		byID[r.ID] = r
	}
	if got := byID["led_a"].Counters; got["hosts"] != 3 || got["open"] != 2 {
		t.Errorf("counter led_a = %v, ingin hosts=3 open=2", got)
	}
	// Artifact led_a: dua, urut created_at.
	if got := byID["led_a"].Artifacts; len(got) != 2 || got[0] != "scan.json" || got[1] != "hosts.csv" {
		t.Errorf("artifact led_a = %v, ingin [scan.json hosts.csv]", got)
	}
	if got := byID["led_b"].Artifacts; len(got) != 1 || got[0] != "report.md" {
		t.Errorf("artifact led_b = %v, ingin [report.md]", got)
	}
	// Task tanpa counter/artifact: map kosong (bukan nil) dan slice kosong.
	if got := byID["led_b"].Counters; got == nil || len(got) != 0 {
		t.Errorf("counter led_b = %v, ingin map kosong", got)
	}
	if got := byID["led_c"].Artifacts; len(got) != 0 {
		t.Errorf("artifact led_c = %v, ingin kosong", got)
	}
}

// TestListTaskLedgerHonorsLimit memastikan batas jumlah task tetap berlaku
// dan counter/artifact hanya diambil untuk task yang benar-benar dipilih.
func TestListTaskLedgerHonorsLimit(t *testing.T) {
	db := openRTDB(t)
	ctx := context.Background()
	convID := seedConv(t, db)

	for i := 1; i <= 5; i++ {
		id := "lim_" + string(rune('a'+i-1))
		if err := db.CreateTask(ctx, Task{
			ID: id, ConversationID: strp(convID), Tool: "x", Status: "done",
			CreatedAt: int64(i),
		}); err != nil {
			t.Fatalf("CreateTask %s: %v", id, err)
		}
		if err := db.UpsertCounters(ctx, id, map[string]int64{"n": int64(i)}); err != nil {
			t.Fatalf("UpsertCounters %s: %v", id, err)
		}
	}

	rows, err := db.ListTaskLedger(ctx, convID, 2)
	if err != nil {
		t.Fatalf("ListTaskLedger: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("ListTaskLedger(limit=2) = %d rows, ingin 2", len(rows))
	}
	if rows[0].ID != "lim_e" || rows[1].ID != "lim_d" {
		t.Errorf("ledger terbatas = %s,%s, ingin lim_e,lim_d", rows[0].ID, rows[1].ID)
	}
	if rows[0].Counters["n"] != 5 || rows[1].Counters["n"] != 4 {
		t.Errorf("counter = %v/%v, ingin 5/4", rows[0].Counters, rows[1].Counters)
	}
}

// TestListTaskLedgerEmptyConversation: percakapan tanpa task tidak error.
func TestListTaskLedgerEmptyConversation(t *testing.T) {
	db := openRTDB(t)
	rows, err := db.ListTaskLedger(context.Background(), seedConv(t, db), 50)
	if err != nil {
		t.Fatalf("ListTaskLedger: %v", err)
	}
	if len(rows) != 0 {
		t.Errorf("ListTaskLedger = %d rows, ingin 0", len(rows))
	}
}
