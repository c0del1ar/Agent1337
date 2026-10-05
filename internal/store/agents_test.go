package store

import (
	"context"
	"path/filepath"
	"testing"
)

func openAgentDB(t *testing.T) *DB {
	t.Helper()
	d := t.TempDir()
	db, err := Open(filepath.Join(d, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func seedConv(t *testing.T, db *DB) string {
	t.Helper()
	c, err := db.CreateConversation(context.Background(), "t", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	return c.ID
}

func TestAgentInsertAndGet(t *testing.T) {
	db := openAgentDB(t)
	ctx := context.Background()
	convID := seedConv(t, db)

	a := Agent{
		ID: "ag_1", ConversationID: convID, Role: AgentRoleOrchestrator,
		Objective: "orchestrator", Status: AgentStatusRunning, CreatedAt: 100,
	}
	if err := db.InsertAgent(ctx, a); err != nil {
		t.Fatalf("InsertAgent: %v", err)
	}
	got, err := db.GetAgent(ctx, "ag_1")
	if err != nil {
		t.Fatalf("GetAgent: %v", err)
	}
	if got.Role != AgentRoleOrchestrator || got.Status != AgentStatusRunning {
		t.Errorf("agent = %+v", got)
	}
	if got.ParentID != nil {
		t.Errorf("ParentID = %v, ingin nil untuk orchestrator", *got.ParentID)
	}
	if got.Finished != nil {
		t.Errorf("Finished = %v, ingin nil saat masih jalan", *got.Finished)
	}
}

func TestAgentGetMissing(t *testing.T) {
	db := openAgentDB(t)
	if _, err := db.GetAgent(context.Background(), "ag_nope"); err == nil {
		t.Fatal("GetAgent untuk id yang tidak ada harus error")
	}
}

func TestSetAgentStatusFillsFinishedOnce(t *testing.T) {
	db := openAgentDB(t)
	ctx := context.Background()
	convID := seedConv(t, db)
	if err := db.InsertAgent(ctx, Agent{
		ID: "ag_1", ConversationID: convID, Role: AgentRoleWorker,
		Objective: "x", Status: AgentStatusRunning, CreatedAt: 1,
	}); err != nil {
		t.Fatalf("InsertAgent: %v", err)
	}
	done := int64(500)
	if err := db.SetAgentStatus(ctx, "ag_1", AgentStatusDone, &done); err != nil {
		t.Fatalf("SetAgentStatus: %v", err)
	}
	a, err := db.GetAgent(ctx, "ag_1")
	if err != nil {
		t.Fatalf("GetAgent: %v", err)
	}
	if a.Status != AgentStatusDone || a.Finished == nil || *a.Finished != 500 {
		t.Fatalf("set status: %+v", a)
	}
	// Panggilan kedua dengan finished_at berbeda harus TIDAK menimpa waktu
	// selesai yang sudah tercatat.
	other := int64(999)
	if err := db.SetAgentStatus(ctx, "ag_1", AgentStatusCanceled, &other); err != nil {
		t.Fatalf("SetAgentStatus 2: %v", err)
	}
	a, _ = db.GetAgent(ctx, "ag_1")
	if a.Finished == nil || *a.Finished != 500 {
		t.Errorf("finished_at tertimpa: %v, ingin 500", a.Finished)
	}
}

func TestCountActiveAgents(t *testing.T) {
	db := openAgentDB(t)
	ctx := context.Background()
	convID := seedConv(t, db)

	for i, st := range []string{
		AgentStatusRunning, AgentStatusRunning, AgentStatusIdle,
		AgentStatusWaiting, AgentStatusDone, AgentStatusFailed, AgentStatusCanceled,
	} {
		role := AgentRoleWorker
		if i == 0 {
			role = AgentRoleOrchestrator
		}
		if err := db.InsertAgent(ctx, Agent{
			ID: string(rune('a'+i)) + "ag", ConversationID: convID, Role: role,
			Objective: "x", Status: st, CreatedAt: int64(i),
		}); err != nil {
			t.Fatalf("InsertAgent %d: %v", i, err)
		}
	}
	n, err := db.CountActiveAgents(ctx, convID)
	if err != nil {
		t.Fatalf("CountActiveAgents: %v", err)
	}
	// running, running, idle, waiting = 4
	if n != 4 {
		t.Errorf("CountActiveAgents = %d, ingin 4", n)
	}
}

func TestAgentDepth(t *testing.T) {
	db := openAgentDB(t)
	ctx := context.Background()
	convID := seedConv(t, db)

	// orchestrator → w1 → w2 → w3
	ids := []string{"ag_root", "ag_w1", "ag_w2", "ag_w3"}
	for i, id := range ids {
		role := AgentRoleWorker
		if i == 0 {
			role = AgentRoleOrchestrator
		}
		a := Agent{
			ID: id, ConversationID: convID, Role: role,
			Objective: "x", Status: AgentStatusDone, CreatedAt: int64(i),
		}
		if i > 0 {
			p := ids[i-1]
			a.ParentID = &p
		}
		if err := db.InsertAgent(ctx, a); err != nil {
			t.Fatalf("InsertAgent %s: %v", id, err)
		}
	}
	for i, id := range ids {
		d, err := db.AgentDepth(ctx, id)
		if err != nil {
			t.Fatalf("AgentDepth(%s): %v", id, err)
		}
		if d != i+1 {
			t.Errorf("AgentDepth(%s) = %d, ingin %d", id, d, i+1)
		}
	}
}

// Pohon yang rusak (parent menunjuk diri sendiri) tidak boleh membuat
// AgentDepth berputar tanpa henti.
func TestAgentDepthCycleTerminates(t *testing.T) {
	db := openAgentDB(t)
	ctx := context.Background()
	convID := seedConv(t, db)

	self := "ag_self"
	if err := db.InsertAgent(ctx, Agent{
		ID: "ag_self", ConversationID: convID, Role: AgentRoleWorker,
		Objective: "x", Status: AgentStatusDone, CreatedAt: 1, ParentID: &self,
	}); err != nil {
		t.Fatalf("InsertAgent: %v", err)
	}
	d, err := db.AgentDepth(ctx, "ag_self")
	if err != nil {
		t.Fatalf("AgentDepth: %v", err)
	}
	if d < 1 || d > 64 {
		t.Errorf("AgentDepth pada siklus = %d, ingin 1..64", d)
	}
}

func TestAgentDepthMissing(t *testing.T) {
	db := openAgentDB(t)
	d, err := db.AgentDepth(context.Background(), "ag_nope")
	if err != nil {
		t.Fatalf("AgentDepth: %v", err)
	}
	if d != 1 {
		t.Errorf("AgentDepth(missing) = %d, ingin 1", d)
	}
}

func TestListChildAgentsOrder(t *testing.T) {
	db := openAgentDB(t)
	ctx := context.Background()
	convID := seedConv(t, db)
	if err := db.InsertAgent(ctx, Agent{
		ID: "ag_root", ConversationID: convID, Role: AgentRoleOrchestrator,
		Objective: "x", Status: AgentStatusRunning, CreatedAt: 0,
	}); err != nil {
		t.Fatalf("InsertAgent root: %v", err)
	}
	for i := 1; i <= 3; i++ {
		p := "ag_root"
		if err := db.InsertAgent(ctx, Agent{
			ID: string(rune('a'+i)) + "g", ConversationID: convID, Role: AgentRoleWorker,
			Objective: "x", Status: AgentStatusDone, CreatedAt: int64(i), ParentID: &p,
		}); err != nil {
			t.Fatalf("InsertAgent child %d: %v", i, err)
		}
	}
	kids, err := db.ListChildAgents(ctx, "ag_root")
	if err != nil {
		t.Fatalf("ListChildAgents: %v", err)
	}
	if len(kids) != 3 {
		t.Fatalf("jumlah anak = %d, ingin 3", len(kids))
	}
	// Urutan kronologis itu bagian dari makna mailbox.
	if kids[0].CreatedAt > kids[2].CreatedAt {
		t.Errorf("anak tidak terurut lama ke baru: %v %v %v",
			kids[0].CreatedAt, kids[1].CreatedAt, kids[2].CreatedAt)
	}
}

func TestAgentMessagesChronological(t *testing.T) {
	db := openAgentDB(t)
	ctx := context.Background()
	convID := seedConv(t, db)
	for _, id := range []string{"ag_a", "ag_b"} {
		if err := db.InsertAgent(ctx, Agent{
			ID: id, ConversationID: convID, Role: AgentRoleWorker,
			Objective: "x", Status: AgentStatusRunning, CreatedAt: 1,
		}); err != nil {
			t.Fatalf("InsertAgent %s: %v", id, err)
		}
	}
	for i, txt := range []string{"satu", "dua", "tiga"} {
		if err := db.InsertAgentMessage(ctx, AgentMessage{
			ID: string(rune('A'+i)) + "m", FromAgent: "ag_a", ToAgent: "ag_b",
			Kind: AgentMsgMessage, Content: txt, CreatedAt: int64(i + 1),
		}); err != nil {
			t.Fatalf("InsertAgentMessage: %v", err)
		}
	}
	msgs, err := db.ListAgentMessages(ctx, "ag_b", 100)
	if err != nil {
		t.Fatalf("ListAgentMessages: %v", err)
	}
	if len(msgs) != 3 {
		t.Fatalf("jumlah pesan = %d, ingin 3", len(msgs))
	}
	for i, want := range []string{"satu", "dua", "tiga"} {
		if msgs[i].Content != want {
			t.Errorf("pesan %d = %q, ingin %q", i, msgs[i].Content, want)
		}
	}
}

func TestAgentMessagesLimit(t *testing.T) {
	db := openAgentDB(t)
	ctx := context.Background()
	convID := seedConv(t, db)
	for _, id := range []string{"ag_a", "ag_b"} {
		if err := db.InsertAgent(ctx, Agent{
			ID: id, ConversationID: convID, Role: AgentRoleWorker,
			Objective: "x", Status: AgentStatusRunning, CreatedAt: 1,
		}); err != nil {
			t.Fatalf("InsertAgent %s: %v", id, err)
		}
	}
	for i := 0; i < 10; i++ {
		if err := db.InsertAgentMessage(ctx, AgentMessage{
			ID: string(rune('a'+i)) + "msg", FromAgent: "ag_a", ToAgent: "ag_b",
			Kind: AgentMsgMessage, Content: "x", CreatedAt: int64(i),
		}); err != nil {
			t.Fatalf("InsertAgentMessage: %v", err)
		}
	}
	msgs, err := db.ListAgentMessages(ctx, "ag_b", 3)
	if err != nil {
		t.Fatalf("ListAgentMessages: %v", err)
	}
	if len(msgs) != 3 {
		t.Errorf("limit tidak diterapkan: dapat %d", len(msgs))
	}
}

// WorkerResult harus mencari pesan yang DIKIRIM worker (from_agent),
// bukan yang dikirim kepadanya.
func TestWorkerResultFromAgent(t *testing.T) {
	db := openAgentDB(t)
	ctx := context.Background()
	convID := seedConv(t, db)
	for _, id := range []string{"ag_root", "ag_w"} {
		if err := db.InsertAgent(ctx, Agent{
			ID: id, ConversationID: convID, Role: AgentRoleWorker,
			Objective: "x", Status: AgentStatusDone, CreatedAt: 1,
		}); err != nil {
			t.Fatalf("InsertAgent %s: %v", id, err)
		}
	}
	// Pesan biasa: root → w (ini yang dibaca mailbox worker).
	if err := db.InsertAgentMessage(ctx, AgentMessage{
		ID: "am_in", FromAgent: "ag_root", ToAgent: "ag_w",
		Kind: AgentMsgMessage, Content: "pesan masuk", CreatedAt: 1,
	}); err != nil {
		t.Fatalf("InsertAgentMessage: %v", err)
	}
	// Hasil: w → root (alamat INDUK, bukan worker).
	if err := db.InsertAgentMessage(ctx, AgentMessage{
		ID: "am_res", FromAgent: "ag_w", ToAgent: "ag_root",
		Kind: AgentMsgResult, Content: "hasil worker", CreatedAt: 2,
	}); err != nil {
		t.Fatalf("InsertAgentMessage result: %v", err)
	}

	res, has, err := db.WorkerResult(ctx, "ag_w")
	if err != nil {
		t.Fatalf("WorkerResult: %v", err)
	}
	if !has || res != "hasil worker" {
		t.Errorf("WorkerResult = %q has=%v, ingin 'hasil worker'", res, has)
	}

	// Worker yang belum menulis hasil.
	if _, has, _ := db.WorkerResult(ctx, "ag_root"); has {
		t.Error("WorkerResult untuk agen tanpa hasil harus false")
	}
}

// Mailbox harus terisolasi per penerima.
func TestAgentMessagesIsolation(t *testing.T) {
	db := openAgentDB(t)
	ctx := context.Background()
	convID := seedConv(t, db)
	for _, id := range []string{"ag_a", "ag_b", "ag_c"} {
		if err := db.InsertAgent(ctx, Agent{
			ID: id, ConversationID: convID, Role: AgentRoleWorker,
			Objective: "x", Status: AgentStatusRunning, CreatedAt: 1,
		}); err != nil {
			t.Fatalf("InsertAgent %s: %v", id, err)
		}
	}
	if err := db.InsertAgentMessage(ctx, AgentMessage{
		ID: "am_1", FromAgent: "ag_a", ToAgent: "ag_b",
		Kind: AgentMsgMessage, Content: "untuk b", CreatedAt: 1,
	}); err != nil {
		t.Fatalf("InsertAgentMessage: %v", err)
	}
	msgs, _ := db.ListAgentMessages(ctx, "ag_c", 10)
	if len(msgs) != 0 {
		t.Errorf("agen c melihat %d pesan yang bukan miliknya", len(msgs))
	}
}

func TestListUnfinishedAgents(t *testing.T) {
	db := openAgentDB(t)
	ctx := context.Background()
	convID := seedConv(t, db)
	want := map[string]bool{
		"ag_running": true, "ag_idle": true, "ag_waiting": true,
		"ag_done": false, "ag_failed": false, "ag_canceled": false,
	}
	for id := range want {
		st := "running"
		switch id {
		case "ag_idle":
			st = AgentStatusIdle
		case "ag_waiting":
			st = AgentStatusWaiting
		case "ag_done":
			st = AgentStatusDone
		case "ag_failed":
			st = AgentStatusFailed
		case "ag_canceled":
			st = AgentStatusCanceled
		}
		if err := db.InsertAgent(ctx, Agent{
			ID: id, ConversationID: convID, Role: AgentRoleWorker,
			Objective: "x", Status: st, CreatedAt: 1,
		}); err != nil {
			t.Fatalf("InsertAgent %s: %v", id, err)
		}
	}
	got, err := db.ListUnfinishedAgents(ctx)
	if err != nil {
		t.Fatalf("ListUnfinishedAgents: %v", err)
	}
	seen := map[string]bool{}
	for _, a := range got {
		seen[a.ID] = true
	}
	for id, shouldBe := range want {
		if seen[id] != shouldBe {
			t.Errorf("ListUnfinishedAgents memuat %s = %v, ingin %v", id, seen[id], shouldBe)
		}
	}
}

func TestListAgentsByConversation(t *testing.T) {
	db := openAgentDB(t)
	ctx := context.Background()
	convID := seedConv(t, db)
	other := seedConv(t, db)
	if err := db.InsertAgent(ctx, Agent{
		ID: "ag_1", ConversationID: convID, Role: AgentRoleOrchestrator,
		Objective: "x", Status: AgentStatusDone, CreatedAt: 1,
	}); err != nil {
		t.Fatalf("InsertAgent: %v", err)
	}
	if err := db.InsertAgent(ctx, Agent{
		ID: "ag_other", ConversationID: other, Role: AgentRoleWorker,
		Objective: "x", Status: AgentStatusDone, CreatedAt: 2,
	}); err != nil {
		t.Fatalf("InsertAgent other: %v", err)
	}
	got, err := db.ListAgentsByConversation(ctx, convID)
	if err != nil {
		t.Fatalf("ListAgentsByConversation: %v", err)
	}
	if len(got) != 1 || got[0].ID != "ag_1" {
		t.Errorf("ListAgentsByConversation = %+v, ingin hanya ag_1", got)
	}
}

// Agent harus terhapus bersama conversation-nya (CASCADE) — kalau tidak,
// tabel agents akan menumpuk baris yatim setiap kali user menghapus chat.
func TestAgentsCascadeWithConversation(t *testing.T) {
	db := openAgentDB(t)
	ctx := context.Background()
	convID := seedConv(t, db)
	if err := db.InsertAgent(ctx, Agent{
		ID: "ag_1", ConversationID: convID, Role: AgentRoleWorker,
		Objective: "x", Status: AgentStatusDone, CreatedAt: 1,
	}); err != nil {
		t.Fatalf("InsertAgent: %v", err)
	}
	if err := db.DeleteConversation(ctx, convID); err != nil {
		t.Fatalf("DeleteConversation: %v", err)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agents`).Scan(&n); err != nil {
		t.Fatalf("count agents: %v", err)
	}
	if n != 0 {
		t.Errorf("sisa %d baris agents setelah conversation dihapus", n)
	}
}
