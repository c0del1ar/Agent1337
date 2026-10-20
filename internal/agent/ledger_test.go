package agent

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/store"
)

// TestTaskLedgerBatchesAndCarriesCounters memastikan ledger memuat counter
// dan artifact tiap task lewat satu panggilan store, dan bentuknya tetap
// sama seperti yang diharapkan prompt (satu entri per task).
func TestTaskLedgerBatchesAndCarriesCounters(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()
	ctx := context.Background()

	conv, err := db.CreateConversation(ctx, "", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	for i, id := range []string{"t1", "t2"} {
		convID := conv.ID
		if err := db.CreateTask(ctx, store.Task{
			ID: id, ConversationID: &convID, Tool: "port_scan", Status: "done",
			CreatedAt: int64(i + 1),
		}); err != nil {
			t.Fatalf("CreateTask %s: %v", id, err)
		}
	}
	if err := db.UpsertCounters(ctx, "t1", map[string]int64{"hosts": 4}); err != nil {
		t.Fatalf("UpsertCounters: %v", err)
	}
	if err := db.InsertArtifact(ctx, store.Artifact{
		ID: "a1", TaskID: "t1", Name: "out.json", Path: "/tmp/out.json",
		Kind: "json", CreatedAt: 1,
	}); err != nil {
		t.Fatalf("InsertArtifact: %v", err)
	}

	ledger := TaskLedger(ctx, db, conv.ID)
	if len(ledger) != 2 {
		t.Fatalf("ledger = %d entri, ingin 2", len(ledger))
	}
	// Terbaru dulu.
	if ledger[0].ID != "t2" || ledger[1].ID != "t1" {
		t.Fatalf("urutan ledger = %s,%s, ingin t2,t1", ledger[0].ID, ledger[1].ID)
	}
	if ledger[1].Counters["hosts"] != 4 {
		t.Errorf("counter t1 = %v, ingin hosts=4", ledger[1].Counters)
	}
	if len(ledger[1].Artifacts) != 1 || ledger[1].Artifacts[0] != "out.json" {
		t.Errorf("artifact t1 = %v, ingin [out.json]", ledger[1].Artifacts)
	}
	if len(ledger[0].Artifacts) != 0 {
		t.Errorf("artifact t2 = %v, ingin kosong", ledger[0].Artifacts)
	}
}

// TestTaskLedgerHonorsContext: ledger berjalan di jalur giliran, jadi
// pembatalan harus menghentikan query alih-alih tetap menunggu DB.
func TestTaskLedgerHonorsContext(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if got := TaskLedger(canceled, db, conv.ID); got != nil {
		t.Errorf("TaskLedger dengan ctx batal = %v, ingin nil", got)
	}
}

// TestBuildContextInjectsBatchedLedger memastikan ledger yang dirakit dari
// query batch tetap sampai ke prompt dalam bentuk JSON yang bisa dibaca.
func TestBuildContextInjectsBatchedLedger(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	convID := conv.ID
	if err := db.CreateTask(ctx, store.Task{
		ID: "t1", ConversationID: &convID, Tool: "dns_enum", Status: "done", CreatedAt: 1,
	}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if err := db.UpsertCounters(ctx, "t1", map[string]int64{"hosts": 7}); err != nil {
		t.Fatalf("UpsertCounters: %v", err)
	}

	msgs, err := BuildContext(ctx, db, conv.ID, "berapa host?", nil, nil)
	if err != nil {
		t.Fatalf("BuildContext: %v", err)
	}
	var ledgerMsg string
	for _, m := range msgs {
		if strings.HasPrefix(m.Content, "TASK LEDGER") {
			ledgerMsg = m.Content
			break
		}
	}
	if ledgerMsg == "" {
		t.Fatal("BuildContext tidak menyuntik TASK LEDGER")
	}
	if !strings.Contains(ledgerMsg, "dns_enum") || !strings.Contains(ledgerMsg, `"hosts": 7`) {
		t.Errorf("ledger tidak memuat tool/counter yang diharapkan:\n%s", ledgerMsg)
	}
}
